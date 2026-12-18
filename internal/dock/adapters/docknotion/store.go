package docknotion

import (
	"context"
	"time"

	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/pgerr"
	"github.com/Abraxas-365/seaport/internal/seal"
	"github.com/jmoiron/sqlx"
)

// SealInfo derives the key of Notion credentials (migration 00054).
const SealInfo = "seaport notion v1"

// keepComments is how long the comments Seaport posted are remembered:
// their webhook arrives within seconds (retries within a day).
const keepComments = 7 * 24 * time.Hour

// Workspace is a dock's Notion connection, its secrets opened.
type Workspace struct {
	Dock         identity.DockID
	Organization identity.OrganizationID
	// WorkspaceID and WorkspaceName are the workspace the token belongs to.
	WorkspaceID   string
	WorkspaceName string
	// BotID is the connection's bot user (a mention of it calls the crew;
	// its comments are Seaport's own); BotName its name.
	BotID     string
	BotName   string
	CreatedAt time.Time
	// VerificationAt is when the subscription's verification token came
	// (nil: none yet); VerifiedAt when an admin confirmed it.
	VerificationAt *time.Time
	VerifiedAt     *time.Time
	// VerificationOffers counts the verification tokens received since
	// the last reset: Notion sends one per subscription or "Resend token",
	// so more than the admin asked for means someone else posted to the
	// public URL.
	VerificationOffers int

	token string
	// verification is the webhook subscription's verification token ("":
	// none arrived yet); once confirmed (VerifiedAt) it signs every event.
	verification string
}

// Verified: an admin confirmed the verification token (it checks every
// event; a new one is refused until the admin forgets this one).
func (w Workspace) Verified() bool { return w.VerifiedAt != nil }

// Store keeps the connections (token and verification token sealed,
// bound to their dock and field), the discussions Seaport answers in and
// the comments it posted.
type Store struct {
	db   *sqlx.DB
	seal seal.Sealer
}

func NewStore(db *sqlx.DB, sealer seal.Sealer) *Store { return &Store{db: db, seal: sealer} }

func purpose(dock identity.DockID, field string) string {
	return "notion\x00" + dock.String() + "\x00" + field
}

type workspaceRow struct {
	Dock           identity.DockID         `db:"dock_id"`
	Organization   identity.OrganizationID `db:"organization_id"`
	WorkspaceID    string                  `db:"workspace_id"`
	WorkspaceName  string                  `db:"workspace_name"`
	BotID          string                  `db:"bot_id"`
	BotName        string                  `db:"bot_name"`
	Token          []byte                  `db:"token"`
	Verification   []byte                  `db:"verification_token"`
	VerificationAt *time.Time              `db:"verification_at"`
	VerifiedAt     *time.Time              `db:"verified_at"`
	Offers         int                     `db:"verification_offers"`
	CreatedAt      time.Time               `db:"created_at"`
}

const workspaceColumns = `dock_id, organization_id, workspace_id, workspace_name, bot_id, bot_name, token, verification_token, verification_at, verified_at, verification_offers, created_at`

var workspaceMessages = pgerr.Messages{NotFound: "this dock has no Notion connection yet"}

// Save stores the connection a link checked (replacing one the dock had).
// The same connection again keeps the webhook's verification; another
// workspace or bot drops it with the discussions and comments of the old
// one (they belong to another subscription).
func (s *Store) Save(ctx context.Context, org identity.OrganizationID, dock identity.DockID, me Me, token string) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return pgerr.Map(err, "store notion connection")
	}
	defer func() { _ = tx.Rollback() }()
	var before string
	err = tx.GetContext(ctx, &before, `SELECT bot_id FROM notion_workspaces WHERE dock_id = $1 FOR UPDATE`, dock)
	if err != nil && !pgerr.IsNoRows(err) {
		return pgerr.Map(err, "store notion connection")
	}
	changed := before != "" && before != me.BotID
	res, err := tx.ExecContext(ctx, `INSERT INTO notion_workspaces (dock_id, organization_id, workspace_id, workspace_name, bot_id, bot_name, token)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (dock_id) DO UPDATE SET workspace_id = EXCLUDED.workspace_id, workspace_name = EXCLUDED.workspace_name,
		    bot_id = EXCLUDED.bot_id, bot_name = EXCLUDED.bot_name, token = EXCLUDED.token,
		    verification_token = CASE WHEN notion_workspaces.bot_id = EXCLUDED.bot_id THEN notion_workspaces.verification_token END,
		    verification_at = CASE WHEN notion_workspaces.bot_id = EXCLUDED.bot_id THEN notion_workspaces.verification_at END,
		    verified_at = CASE WHEN notion_workspaces.bot_id = EXCLUDED.bot_id THEN notion_workspaces.verified_at END,
		    verification_offers = CASE WHEN notion_workspaces.bot_id = EXCLUDED.bot_id THEN notion_workspaces.verification_offers ELSE 0 END,
		    updated_at = now()
		WHERE notion_workspaces.organization_id = EXCLUDED.organization_id`,
		dock, org, me.WorkspaceID, me.WorkspaceName, me.BotID, me.BotName, s.seal.Seal(purpose(dock, "token"), []byte(token)))
	if err != nil {
		return pgerr.Map(err, "store notion connection")
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errx.NotFound(workspaceMessages.NotFound)
	}
	if changed {
		if _, err := tx.ExecContext(ctx, `DELETE FROM notion_discussions WHERE dock_id = $1`, dock); err != nil {
			return pgerr.Map(err, "reset notion discussions")
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM notion_comments WHERE dock_id = $1`, dock); err != nil {
			return pgerr.Map(err, "reset notion comments")
		}
	}
	return pgerr.Map(tx.Commit(), "store notion connection")
}

// Workspace reads and opens the dock's connection (system: webhooks name
// the dock).
func (s *Store) Workspace(ctx context.Context, dock identity.DockID) (Workspace, error) {
	var r workspaceRow
	if err := s.db.GetContext(ctx, &r, `SELECT `+workspaceColumns+` FROM notion_workspaces WHERE dock_id = $1`, dock); err != nil {
		return Workspace{}, pgerr.MapWith(err, "find notion connection", workspaceMessages)
	}
	token, err := s.seal.Open(purpose(dock, "token"), r.Token)
	if err != nil {
		return Workspace{}, errx.Internal("notion credentials can't be opened (SEAPORT_SECRET_KEY changed?)")
	}
	w := Workspace{Dock: r.Dock, Organization: r.Organization, WorkspaceID: r.WorkspaceID, WorkspaceName: r.WorkspaceName,
		BotID: r.BotID, BotName: r.BotName, CreatedAt: r.CreatedAt, VerificationAt: r.VerificationAt, VerifiedAt: r.VerifiedAt, VerificationOffers: r.Offers, token: string(token)}
	if r.Verification != nil {
		v, err := s.seal.Open(purpose(dock, "verification_token"), r.Verification)
		if err != nil {
			return Workspace{}, errx.Internal("notion credentials can't be opened (SEAPORT_SECRET_KEY changed?)")
		}
		w.verification = string(v)
	}
	return w, nil
}

// OfferVerification keeps the verification token a subscription sent as
// pending, replacing a pending one (Notion's "Resend token" sends a new
// one) and counting it; false when the dock's token is confirmed already
// (a new one needs the admin to forget it first). The webhook is public,
// so a pending token signs nothing until an admin confirms it
// (ConfirmVerification).
func (s *Store) OfferVerification(ctx context.Context, dock identity.DockID, token string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE notion_workspaces SET verification_token = $2, verification_at = now(),
		verification_offers = verification_offers + 1, updated_at = now()
		WHERE dock_id = $1 AND verified_at IS NULL`, dock, s.seal.Seal(purpose(dock, "verification_token"), []byte(token)))
	if err != nil {
		return false, pgerr.Map(err, "store notion verification token")
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// ConfirmVerification makes the pending verification token the one that
// signs events. Confirming is the admin's word that Notion accepted the
// token they pasted there (Notion only accepts the one it sent): token is
// the value they saw, so a token that replaced it since (someone else
// posting to the public URL) is not confirmed by mistake.
func (s *Store) ConfirmVerification(ctx context.Context, org identity.OrganizationID, dock identity.DockID, token string) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return pgerr.Map(err, "confirm notion verification token")
	}
	defer func() { _ = tx.Rollback() }()
	var r workspaceRow
	if err := tx.GetContext(ctx, &r, `SELECT `+workspaceColumns+` FROM notion_workspaces WHERE dock_id = $1 AND organization_id = $2 FOR UPDATE`,
		dock, org); err != nil {
		return pgerr.MapWith(err, "confirm notion verification token", workspaceMessages)
	}
	if r.VerifiedAt != nil {
		return errx.Conflict("the webhook is verified already: forget its token first to verify another subscription")
	}
	if r.Verification == nil {
		return errx.Business("Notion has not sent a verification token yet: create the webhook subscription (or press Resend token in Notion)")
	}
	pending, err := s.seal.Open(purpose(dock, "verification_token"), r.Verification)
	if err != nil {
		return errx.Internal("notion credentials can't be opened (SEAPORT_SECRET_KEY changed?)")
	}
	if !sameSecret(string(pending), token) {
		return errx.Business("that is not the verification token Notion sent last: reload the dock and copy it again")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE notion_workspaces SET verified_at = now(), updated_at = now() WHERE dock_id = $1`, dock); err != nil {
		return pgerr.Map(err, "confirm notion verification token")
	}
	return pgerr.Map(tx.Commit(), "confirm notion verification token")
}

// ForgetVerification drops the verification token (a new subscription
// sends another).
func (s *Store) ForgetVerification(ctx context.Context, org identity.OrganizationID, dock identity.DockID) error {
	res, err := s.db.ExecContext(ctx, `UPDATE notion_workspaces SET verification_token = NULL, verification_at = NULL, verified_at = NULL,
		verification_offers = 0, updated_at = now()
		WHERE dock_id = $1 AND organization_id = $2`, dock, org)
	if err != nil {
		return pgerr.Map(err, "forget notion verification token")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errx.NotFound(workspaceMessages.NotFound)
	}
	return nil
}

// Delete forgets the dock's connection (its discussions and comments go
// with it).
func (s *Store) Delete(ctx context.Context, dock identity.DockID) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM notion_workspaces WHERE dock_id = $1`, dock)
	return pgerr.Map(err, "delete notion connection")
}

// RememberDiscussion records a discussion Seaport answers in.
func (s *Store) RememberDiscussion(ctx context.Context, org identity.OrganizationID, dock identity.DockID, discussion string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO notion_discussions (dock_id, organization_id, discussion_id)
		VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, dock, org, discussion)
	return pgerr.Map(err, "remember notion discussion")
}

// KnownDiscussion: Seaport answers in this discussion.
func (s *Store) KnownDiscussion(ctx context.Context, dock identity.DockID, discussion string) (bool, error) {
	var ok bool
	err := s.db.GetContext(ctx, &ok, `SELECT EXISTS (SELECT 1 FROM notion_discussions WHERE dock_id = $1 AND discussion_id = $2)`, dock, discussion)
	return ok, pgerr.Map(err, "find notion discussion")
}

// RememberComment records a comment Seaport posted and the message it
// carried (and forgets the ones past keepComments).
func (s *Store) RememberComment(ctx context.Context, dock identity.DockID, comment, message string) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO notion_comments (dock_id, comment_id, message_id) VALUES ($1, $2, $3)
		ON CONFLICT DO NOTHING`, dock, comment, message); err != nil {
		return pgerr.Map(err, "remember notion comment")
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM notion_comments WHERE dock_id = $1 AND created_at < $2`, dock, time.Now().Add(-keepComments))
	return pgerr.Map(err, "forget old notion comments")
}

// SentComment is the message a comment Seaport posted carried ("" when
// Seaport didn't post it).
func (s *Store) SentComment(ctx context.Context, dock identity.DockID, comment string) (string, error) {
	var msg string
	err := s.db.GetContext(ctx, &msg, `SELECT message_id FROM notion_comments WHERE dock_id = $1 AND comment_id = $2`, dock, comment)
	if pgerr.IsNoRows(err) {
		return "", nil
	}
	return msg, pgerr.Map(err, "find notion comment")
}

// CheckKey opens one connection, if any: a changed SEAPORT_SECRET_KEY
// stops the start instead of failing every Notion dock later.
func (s *Store) CheckKey(ctx context.Context) error {
	var dock identity.DockID
	err := s.db.GetContext(ctx, &dock, `SELECT dock_id FROM notion_workspaces LIMIT 1`)
	if pgerr.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return pgerr.Map(err, "check notion connection key")
	}
	if _, err := s.Workspace(ctx, dock); err != nil {
		return errx.Validation("the Notion credentials were sealed with another SEAPORT_SECRET_KEY: restore that key")
	}
	return nil
}
