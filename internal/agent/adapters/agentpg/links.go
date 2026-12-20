package agentpg

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/pgerr"
)

// Takeover links (migration 00055): one row per open takeover with a link,
// hashes only. SetTakeovers deletes the rows of hosts it drops.

const linkColumns = `organization_id, agent_id, host, token_hash, expires_at, opened_at`

func (r *Repository) SaveLink(ctx context.Context, org identity.OrganizationID, id identity.AgentID, host, tokenHash string, expires time.Time) error {
	// Only for a host the agent has open (read under the row's share lock,
	// so a Listo racing it either sees the row or isn't seen by it).
	res, err := r.db.ExecContext(ctx, `INSERT INTO takeover_links (organization_id, agent_id, host, token_hash, expires_at)
		SELECT a.organization_id, a.id, $3, $4, $5 FROM agents a
		WHERE a.organization_id = $1 AND a.id = $2 AND a.deleted_at IS NULL
		  AND EXISTS (SELECT 1 FROM jsonb_array_elements(a.takeovers) t WHERE t->>'host' = $3)
		FOR SHARE OF a
		ON CONFLICT (organization_id, agent_id, host) DO UPDATE
		SET token_hash = EXCLUDED.token_hash, expires_at = EXCLUDED.expires_at,
		    session_hash = NULL, opened_at = NULL, created_at = now()
		WHERE takeover_links.opened_at IS NULL AND takeover_links.expires_at <= now()`, org, id, host, tokenHash, expires)
	if err != nil {
		return pgerr.Map(err, "save takeover link")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// The host has no takeover, or a link that is (or may be) in use.
		var taken bool
		if err := r.db.GetContext(ctx, &taken, `SELECT EXISTS (SELECT 1 FROM takeover_links
			WHERE organization_id = $1 AND agent_id = $2 AND host = $3)`, org, id, host); err != nil {
			return pgerr.Map(err, "find takeover link")
		}
		if taken {
			return errx.Conflict("the takeover at " + host + " has a link already")
		}
		return errx.NotFound("the agent has no open takeover at " + host)
	}
	return nil
}

func (r *Repository) DropLink(ctx context.Context, org identity.OrganizationID, id identity.AgentID, host, tokenHash string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM takeover_links
		WHERE organization_id = $1 AND agent_id = $2 AND host = $3 AND token_hash = $4`, org, id, host, tokenHash); err != nil {
		return pgerr.Map(err, "drop takeover link")
	}
	return nil
}

// OpenLink: one conditional UPDATE, so two opens of the same token never
// both win; a miss is then told apart (opened already, else unknown or
// expired: the same NotFound, a stranger learns nothing).
func (r *Repository) OpenLink(ctx context.Context, tokenHash, sessionHash string, now time.Time) (agent.LinkRecord, error) {
	var rec agent.LinkRecord
	err := r.db.GetContext(ctx, &rec, `UPDATE takeover_links SET opened_at = $3, session_hash = $2
		WHERE token_hash = $1 AND opened_at IS NULL AND expires_at > $3
		RETURNING `+linkColumns, tokenHash, sessionHash, now)
	if err == nil {
		return rec, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return rec, pgerr.Map(err, "open takeover link")
	}
	var opened bool
	switch err := r.db.GetContext(ctx, &opened, `SELECT opened_at IS NOT NULL FROM takeover_links WHERE token_hash = $1`, tokenHash); {
	case err == nil && opened:
		return rec, errx.Conflict("this link was opened already")
	case err == nil, errors.Is(err, sql.ErrNoRows):
		return rec, errx.NotFound("the link expired or its takeover ended")
	default:
		return rec, pgerr.Map(err, "find takeover link")
	}
}

func (r *Repository) LinkBySession(ctx context.Context, sessionHash string, since time.Time) (agent.LinkRecord, error) {
	var rec agent.LinkRecord
	err := r.db.GetContext(ctx, &rec, `SELECT `+linkColumns+` FROM takeover_links
		WHERE session_hash = $1 AND opened_at > $2`, sessionHash, since)
	if errors.Is(err, sql.ErrNoRows) {
		return rec, errx.NotFound("the takeover session ended")
	}
	if err != nil {
		return rec, pgerr.Map(err, "find takeover session")
	}
	return rec, nil
}
