package docknotion_test

import (
	"context"
	"testing"

	"github.com/Abraxas-365/seaport/internal/bootstrap"
	"github.com/Abraxas-365/seaport/internal/dock"
	"github.com/Abraxas-365/seaport/internal/dock/adapters/docknotion"
	"github.com/Abraxas-365/seaport/internal/dock/adapters/dockpg"
	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/seal"
	"github.com/Abraxas-365/seaport/internal/testdb"
	"github.com/jmoiron/sqlx"
)

var (
	org   = identity.MustParseOrganizationID("00000000-0000-4000-8000-000000000001")
	other = identity.MustParseOrganizationID("00000000-0000-4000-8000-000000000002")
)

const key = "store-test-secret-key-0123456789abcdef"

var bot = docknotion.Me{BotID: "11111111-1111-4111-8111-111111111111", BotName: "Seaport",
	WorkspaceID: "22222222-2222-4222-8222-222222222222", WorkspaceName: "Acme"}

func freshStore(t *testing.T) (*docknotion.Store, *sqlx.DB, dock.Dock) {
	t.Helper()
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
	d, err := dockpg.New(db).Create(ctx, org, identity.NewDockID(), dock.Create{Channel: dock.ChannelNotion, Name: "docs"}, dock.StatusLinking, 0)
	if err != nil {
		t.Fatal(err)
	}
	return storeWith(t, db, key), db, d
}

func storeWith(t *testing.T, db *sqlx.DB, secret string) *docknotion.Store {
	t.Helper()
	sealer, err := seal.New(secret, docknotion.SealInfo)
	if err != nil {
		t.Fatal(err)
	}
	return docknotion.NewStore(db, sealer)
}

func wantType(t *testing.T, err error, typ errx.Type, what string) {
	t.Helper()
	if !errx.IsType(err, typ) {
		t.Fatalf("%s: want %s, got %v", what, typ, err)
	}
}

// A verification token posted to the public webhook is only pending: it
// is trusted after an admin confirms the same value, and once verified no
// later request replaces it until the admin forgets it.
func TestVerificationNeedsTheAdmin(t *testing.T) {
	s, _, d := freshStore(t)
	ctx := context.Background()
	if kept, err := s.OfferVerification(ctx, d.ID, "secret_early"); err != nil || kept {
		t.Fatalf("a token was kept for a dock with no connection: %v %v", kept, err)
	}
	if err := s.Save(ctx, org, d.ID, bot, "ntn_one"); err != nil {
		t.Fatal(err)
	}
	wantType(t, s.ConfirmVerification(ctx, org, d.ID, "secret_x"), errx.TypeBusiness, "confirm before any token")

	for _, tok := range []string{"secret_a", "secret_b"} { // Notion's "Resend token" replaces it
		if kept, err := s.OfferVerification(ctx, d.ID, tok); err != nil || !kept {
			t.Fatalf("offer %s: %v %v", tok, kept, err)
		}
	}
	w, err := s.Workspace(ctx, d.ID)
	if err != nil || w.Verified() || w.VerificationAt == nil {
		t.Fatalf("pending token: %+v %v", w, err)
	}
	if w.VerificationOffers != 2 {
		t.Fatalf("offers = %d, want 2", w.VerificationOffers)
	}
	if pending, ok := docknotion.PendingToken(w); !ok || pending != "secret_b" {
		t.Fatalf("pending token is %q (%v)", pending, ok)
	}
	wantType(t, s.ConfirmVerification(ctx, org, d.ID, "secret_a"), errx.TypeBusiness, "confirm a replaced token")
	wantType(t, s.ConfirmVerification(ctx, other, d.ID, "secret_b"), errx.TypeNotFound, "confirm from another organization")
	if err := s.ConfirmVerification(ctx, org, d.ID, "secret_b"); err != nil {
		t.Fatal(err)
	}
	if w, _ = s.Workspace(ctx, d.ID); !w.Verified() {
		t.Fatal("not verified after confirming")
	}
	if kept, err := s.OfferVerification(ctx, d.ID, "secret_evil"); err != nil || kept {
		t.Fatalf("a verified webhook took a new token: %v %v", kept, err)
	}
	wantType(t, s.ConfirmVerification(ctx, org, d.ID, "secret_b"), errx.TypeConflict, "confirm twice")

	wantType(t, s.ForgetVerification(ctx, other, d.ID), errx.TypeNotFound, "forget from another organization")
	if w, _ = s.Workspace(ctx, d.ID); !w.Verified() {
		t.Fatal("another organization forgot the verification")
	}
	if err := s.ForgetVerification(ctx, org, d.ID); err != nil {
		t.Fatal(err)
	}
	if w, _ = s.Workspace(ctx, d.ID); w.Verified() || w.VerificationAt != nil || w.VerificationOffers != 0 {
		t.Fatalf("verification kept after forgetting: %+v", w)
	}
	if kept, _ := s.OfferVerification(ctx, d.ID, "secret_c"); !kept {
		t.Fatal("a forgotten verification refuses a new token")
	}
}

// Linking the same connection again keeps its verification and memory;
// another connection resets them; another organization can't overwrite it.
func TestRelink(t *testing.T) {
	s, _, d := freshStore(t)
	ctx := context.Background()
	if err := s.Save(ctx, org, d.ID, bot, "ntn_one"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OfferVerification(ctx, d.ID, "secret_a"); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfirmVerification(ctx, org, d.ID, "secret_a"); err != nil {
		t.Fatal(err)
	}
	const disc = "33333333-3333-4333-8333-333333333333"
	if err := s.RememberDiscussion(ctx, org, d.ID, disc); err != nil {
		t.Fatal(err)
	}
	if err := s.RememberComment(ctx, d.ID, "c1", "m1"); err != nil {
		t.Fatal(err)
	}

	if err := s.Save(ctx, org, d.ID, bot, "ntn_two"); err != nil {
		t.Fatal(err)
	}
	w, err := s.Workspace(ctx, d.ID)
	if err != nil || !w.Verified() || docknotion.TokenOf(w) != "ntn_two" {
		t.Fatalf("same connection: %+v %v", w, err)
	}
	if ok, _ := s.KnownDiscussion(ctx, d.ID, disc); !ok {
		t.Fatal("same connection forgot its discussions")
	}

	wantType(t, s.Save(ctx, other, d.ID, docknotion.Me{BotID: "44444444-4444-4444-8444-444444444444"}, "ntn_evil"), errx.TypeNotFound, "save from another organization")
	if w, _ = s.Workspace(ctx, d.ID); docknotion.TokenOf(w) != "ntn_two" || w.Organization != org {
		t.Fatal("another organization overwrote the connection")
	}

	next := bot
	next.BotID = "55555555-5555-4555-8555-555555555555"
	if err := s.Save(ctx, org, d.ID, next, "ntn_three"); err != nil {
		t.Fatal(err)
	}
	if w, _ = s.Workspace(ctx, d.ID); w.Verified() || w.VerificationAt != nil || w.BotID != next.BotID {
		t.Fatalf("another connection kept the verification: %+v", w)
	}
	if ok, _ := s.KnownDiscussion(ctx, d.ID, disc); ok {
		t.Fatal("another connection kept the old discussions")
	}
	if msg, _ := s.SentComment(ctx, d.ID, "c1"); msg != "" {
		t.Fatal("another connection kept the old comments")
	}
}

// Posted comments map back to their message; deleting the connection
// forgets everything of the dock.
func TestCommentsAndDelete(t *testing.T) {
	s, db, d := freshStore(t)
	ctx := context.Background()
	if err := s.Save(ctx, org, d.ID, bot, "ntn_one"); err != nil {
		t.Fatal(err)
	}
	if msg, err := s.SentComment(ctx, d.ID, "c1"); err != nil || msg != "" {
		t.Fatalf("unknown comment: %q %v", msg, err)
	}
	if err := s.RememberComment(ctx, d.ID, "c1", "m1"); err != nil {
		t.Fatal(err)
	}
	if err := s.RememberComment(ctx, d.ID, "c1", "m2"); err != nil { // first wins
		t.Fatal(err)
	}
	if msg, _ := s.SentComment(ctx, d.ID, "c1"); msg != "m1" {
		t.Fatalf("comment maps to %q", msg)
	}
	if _, err := db.ExecContext(ctx, `UPDATE notion_comments SET created_at = now() - interval '8 days' WHERE comment_id = 'c1'`); err != nil {
		t.Fatal(err)
	}
	if err := s.RememberComment(ctx, d.ID, "c2", "m3"); err != nil {
		t.Fatal(err)
	}
	if msg, _ := s.SentComment(ctx, d.ID, "c1"); msg != "" {
		t.Fatal("an old comment was kept")
	}
	if err := s.RememberDiscussion(ctx, org, d.ID, "d1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	wantType(t, func() error { _, err := s.Workspace(ctx, d.ID); return err }(), errx.TypeNotFound, "deleted connection")
	if ok, _ := s.KnownDiscussion(ctx, d.ID, "d1"); ok {
		t.Fatal("a deleted connection kept its discussions")
	}
	if msg, _ := s.SentComment(ctx, d.ID, "c2"); msg != "" {
		t.Fatal("a deleted connection kept its comments")
	}
}

// Secrets are sealed for their dock: another key fails the start check,
// and a row copied onto another dock doesn't open.
func TestSealedSecrets(t *testing.T) {
	s, db, d := freshStore(t)
	ctx := context.Background()
	if err := storeWith(t, db, key).CheckKey(ctx); err != nil {
		t.Fatalf("empty table: %v", err)
	}
	if err := s.Save(ctx, org, d.ID, bot, "ntn_one"); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := db.GetContext(ctx, &raw, `SELECT token FROM notion_workspaces WHERE dock_id = $1`, d.ID); err != nil {
		t.Fatal(err)
	}
	if string(raw) == "ntn_one" || len(raw) == 0 {
		t.Fatal("the token is stored in clear")
	}
	if err := s.CheckKey(ctx); err != nil {
		t.Fatal(err)
	}
	wantType(t, storeWith(t, db, "another-secret-key-0123456789abcdef!!").CheckKey(ctx), errx.TypeValidation, "another key")

	d2, err := dockpg.New(db).Create(ctx, org, identity.NewDockID(), dock.Create{Channel: dock.ChannelNotion, Name: "copy"}, dock.StatusLinking, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO notion_workspaces (dock_id, organization_id, workspace_id, workspace_name, bot_id, bot_name, token)
		SELECT $2, organization_id, workspace_id, workspace_name, bot_id, bot_name, token FROM notion_workspaces WHERE dock_id = $1`, d.ID, d2.ID); err != nil {
		t.Fatal(err)
	}
	wantType(t, func() error { _, err := s.Workspace(ctx, d2.ID); return err }(), errx.TypeInternal, "copied token")
}
