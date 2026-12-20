package agentpg_test

import (
	"context"
	"testing"
	"time"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/agent/adapters/agentpg"
	"github.com/Abraxas-365/seaport/internal/bootstrap"
	"github.com/Abraxas-365/seaport/internal/config"
	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/testdb"
)

// A takeover's link is replaced only once it expired unopened: two
// notices racing for a host never take each other's link away (the
// second is a Conflict and goes without one), an opened link is never
// reset, and DropLink deletes only the link it names.
func TestTakeoverLinkRows(t *testing.T) {
	ctx := context.Background()
	db, err := bootstrap.OpenDB(ctx, testdb.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	if err := bootstrap.Migrate(ctx, db.DB); err != nil {
		t.Fatal(err)
	}
	r := agentpg.New(db, nil)
	org := config.DefaultOrganization
	a, err := r.Create(ctx, org, identity.NewAgentID(), agent.Create{Name: "relay"}, 10)
	if err != nil {
		t.Fatal(err)
	}
	soon := time.Now().Add(time.Hour)
	if err := r.SaveLink(ctx, org, a.ID, "app.example.com", "h1", soon); !errx.IsType(err, errx.TypeNotFound) {
		t.Fatalf("a host with no takeover: %v", err)
	}
	if _, err := r.SetTakeovers(ctx, org, a.ID, func(agent.Takeovers) agent.Takeovers {
		return agent.Takeovers{{Host: "app.example.com", Kind: agent.KindLogin, At: time.Now()}}
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveLink(ctx, org, a.ID, "app.example.com", "h1", soon); err != nil {
		t.Fatal(err)
	}
	// A second notice meanwhile: the first link stays.
	if err := r.SaveLink(ctx, org, a.ID, "app.example.com", "h2", soon); !errx.IsType(err, errx.TypeConflict) {
		t.Fatalf("second link: %v", err)
	}
	// Its DropLink (sent without it) leaves the first alone.
	if err := r.DropLink(ctx, org, a.ID, "app.example.com", "h2"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.OpenLink(ctx, "h1", "s1", time.Now()); err != nil {
		t.Fatalf("the first link: %v", err)
	}
	// Opened, even past its time, it isn't replaced.
	if _, err := db.ExecContext(ctx, `UPDATE takeover_links SET expires_at = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveLink(ctx, org, a.ID, "app.example.com", "h3", soon); !errx.IsType(err, errx.TypeConflict) {
		t.Fatalf("over an opened link: %v", err)
	}
	// Expired unopened, it is.
	if _, err := db.ExecContext(ctx, `UPDATE takeover_links SET opened_at = NULL, session_hash = NULL`); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveLink(ctx, org, a.ID, "app.example.com", "h3", soon); err != nil {
		t.Fatalf("over an expired link: %v", err)
	}
	if err := r.DropLink(ctx, org, a.ID, "app.example.com", "h3"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.GetContext(ctx, &n, `SELECT count(*) FROM takeover_links`); err != nil || n != 0 {
		t.Fatalf("rows after DropLink: %d %v", n, err)
	}
}
