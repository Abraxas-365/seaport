package hostingpg

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/hosting"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/pgerr"
)

var packageMessages = pgerr.Messages{
	Unique:     "the agent already has an open package request",
	ForeignKey: "the agent is not hosted, or the conversation doesn't exist",
	NotFound:   "package request not found",
}

// packageColumns reads a request (r) with its agent's name (a).
const packageColumns = `r.id, r.organization_id, r.agent_id, a.name AS agent_name, r.conversation_id, r.packages, r.reason,
	r.state, r.detail, r.unknown_package, r.log, r.approval_id, r.decided_by, r.decided_in_chat, r.automatic, r.decided_at, r.attempt,
	r.attempted_at, r.config_version, r.expires_at, r.created_at, r.updated_at, r.ended_at, r.woken_at`

const packageAgent = ` JOIN agents a ON a.organization_id = r.organization_id AND a.id = r.agent_id AND a.deleted_at IS NULL`

type packageRow struct {
	hosting.PackageRequest
	Raw []byte `db:"packages"`
}

func (row packageRow) request() (hosting.PackageRequest, error) {
	out := row.PackageRequest
	if err := json.Unmarshal(row.Raw, &out.Packages); err != nil {
		return out, errx.Wrap(err, "decode requested packages", errx.TypeInternal)
	}
	return out, nil
}

func packageRequests(rows []packageRow) ([]hosting.PackageRequest, error) {
	out := make([]hosting.PackageRequest, 0, len(rows))
	for _, row := range rows {
		r, err := row.request()
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func (r *Repository) CreatePackageRequest(ctx context.Context, org identity.OrganizationID, in hosting.PackageRequest) (hosting.PackageRequest, error) {
	raw, err := json.Marshal(in.Packages)
	if err != nil {
		return in, errx.Wrap(err, "encode requested packages", errx.TypeInternal)
	}
	var row packageRow
	if err := r.db.GetContext(ctx, &row, `WITH r AS (
			INSERT INTO package_requests (organization_id, id, agent_id, conversation_id, packages, reason, approval_id, expires_at,
			  automatic, state, attempt, decided_at, attempted_at)
			SELECT $1, $2, $3, $4, $5::jsonb, $6, $7, $8, auto,
			  CASE WHEN auto THEN 'building' ELSE 'pending' END, CASE WHEN auto THEN 1 ELSE 0 END,
			  CASE WHEN auto THEN now() END, CASE WHEN auto THEN now() END
			FROM (SELECT $9::bool AS auto) m RETURNING *)
		SELECT `+packageColumns+` FROM r`+packageAgent,
		org, in.ID, in.Agent, in.Conversation, string(raw), in.Reason, in.Approval, in.ExpiresAt, in.Automatic); err != nil {
		return in, pgerr.MapWith(err, "create package request", packageMessages)
	}
	return row.request()
}

func (r *Repository) PackageRequest(ctx context.Context, org identity.OrganizationID, id identity.PackageRequestID) (hosting.PackageRequest, error) {
	var row packageRow
	if err := r.db.GetContext(ctx, &row, `SELECT `+packageColumns+` FROM package_requests r`+packageAgent+`
		WHERE r.organization_id = $1 AND r.id = $2`, org, id); err != nil {
		return hosting.PackageRequest{}, pgerr.MapWith(err, "find package request", packageMessages)
	}
	return row.request()
}

func (r *Repository) PackageRequests(ctx context.Context, org identity.OrganizationID, f hosting.PackageFilter) ([]hosting.PackageRequest, error) {
	var rows []packageRow
	if err := r.db.SelectContext(ctx, &rows, `SELECT `+packageColumns+` FROM package_requests r`+packageAgent+`
		WHERE r.organization_id = $1 AND ($2::uuid IS NULL OR r.agent_id = $2) AND ($3::uuid IS NULL OR r.conversation_id = $3)
		  AND (NOT $4::bool OR r.ended_at IS NULL)
		ORDER BY r.created_at DESC, r.id LIMIT $5`, org, f.Agent, f.Conversation, f.Open, hosting.MaxPackageRequests); err != nil {
		return nil, pgerr.Map(err, "list package requests")
	}
	return packageRequests(rows)
}

func (r *Repository) MovePackageRequest(ctx context.Context, org identity.OrganizationID, m hosting.PackageMove) (hosting.PackageRequest, bool, error) {
	decided := m.To == hosting.PackagesBuilding || m.To == hosting.PackagesDenied
	var row packageRow
	// now() is the database's, like a build's finished_at: attempted_at is
	// compared with it.
	err := r.db.GetContext(ctx, &row, `WITH r AS (
			UPDATE package_requests SET state = $5, updated_at = now(), woken_at = NULL,
			  decided_by = CASE WHEN $6::bool THEN $7 ELSE decided_by END,
			  decided_in_chat = CASE WHEN $6::bool THEN $8 ELSE decided_in_chat END,
			  automatic = CASE WHEN $6::bool THEN $14 ELSE automatic END,
			  decided_at = CASE WHEN $6::bool THEN now() ELSE decided_at END,
			  attempt = attempt + CASE WHEN $5 = 'building' THEN 1 ELSE 0 END,
			  attempted_at = CASE WHEN $5 = 'building' THEN now() ELSE attempted_at END,
			  detail = $9, unknown_package = $10, log = $11,
			  config_version = CASE WHEN $5 = 'restarting' THEN $12 ELSE config_version END,
			  ended_at = CASE WHEN $13::bool THEN NULL ELSE now() END
			WHERE organization_id = $1 AND id = $2 AND state = $3 AND attempt = $4 RETURNING *)
		SELECT `+packageColumns+` FROM r`+packageAgent,
		org, m.ID, string(m.From), m.Attempt, string(m.To), decided, m.By, m.InChat, m.Detail, m.UnknownPackage,
		tail(m.Log), m.ConfigVersion, m.To.Open(), m.Automatic)
	if pgerr.IsNoRows(err) {
		return hosting.PackageRequest{}, false, nil
	}
	if err != nil {
		return hosting.PackageRequest{}, false, pgerr.MapWith(err, "move package request", packageMessages)
	}
	out, err := row.request()
	return out, true, err
}

func (r *Repository) UnlinkPackageApproval(ctx context.Context, org identity.OrganizationID, id identity.PackageRequestID) (hosting.PackageRequest, error) {
	var row packageRow
	if err := r.db.GetContext(ctx, &row, `WITH r AS (
			UPDATE package_requests SET approval_id = NULL, updated_at = now() WHERE organization_id = $1 AND id = $2 RETURNING *)
		SELECT `+packageColumns+` FROM r`+packageAgent, org, id); err != nil {
		return hosting.PackageRequest{}, pgerr.MapWith(err, "unlink package approval", packageMessages)
	}
	return row.request()
}

func (r *Repository) PackageRequestTold(ctx context.Context, org identity.OrganizationID, id identity.PackageRequestID, attempt int) error {
	_, err := r.db.ExecContext(ctx, `UPDATE package_requests SET woken_at = now()
		WHERE organization_id = $1 AND id = $2 AND attempt = $3 AND ended_at IS NOT NULL AND woken_at IS NULL`, org, id, attempt)
	return pgerr.Map(err, "record package request told")
}

func (r *Repository) UnfinishedPackageRequests(ctx context.Context, since time.Time) ([]hosting.PackageRequest, error) {
	var rows []packageRow
	if err := r.db.SelectContext(ctx, &rows, `SELECT `+packageColumns+` FROM package_requests r`+packageAgent+`
		WHERE r.ended_at IS NULL OR (r.woken_at IS NULL AND r.ended_at > $1)
		ORDER BY r.created_at, r.id`, since); err != nil {
		return nil, pgerr.Map(err, "unfinished package requests")
	}
	return packageRequests(rows)
}
