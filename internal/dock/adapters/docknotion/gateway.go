// Package docknotion is the gateway of Notion docks: a dock is one Notion
// connection (an internal integration) reached with its token (sealed).
// Page comments arrive by the connection's webhook subscription; one that
// mentions the connection (a real mention of its bot) or an agent of the
// dock's team (@name typed as text), or that follows up in a discussion
// Seaport answers in, is a message for the crew. Replies are comments in
// the same discussion, as rich text converted from the agent's Markdown.
// Stateless: any process serves any Notion dock.
package docknotion

import (
	"context"
	"log/slog"
	"strconv"
	"sync"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/dock"
	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/seal"
	"github.com/Abraxas-365/seaport/internal/ship"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

// Receiver takes inbound messages (the ship domain, bound late).
type Receiver interface {
	Receive(ctx context.Context, organization identity.OrganizationID, input ship.Inbound) (ship.Ship, bool, error)
}

// Teams tells which agents work on a dock (the agent domain, bound late):
// a comment mentioning one of them is for the crew.
type Teams interface {
	Team(ctx context.Context, organization identity.OrganizationID, dock identity.DockID) ([]agent.Member, error)
}

// LinkSink records link state (the dock domain).
type LinkSink interface {
	SetLinked(ctx context.Context, dock identity.DockID, address string) error
	SetStatus(ctx context.Context, dock identity.DockID, status dock.Status) error
}

// Config says where this port is and where Notion's API is.
type Config struct {
	// PublicURL is this port as Notion reaches it (the webhook URL).
	PublicURL string
	// APIURL is Notion's API (SEAPORT_NOTION_API_URL; "": DefaultAPIURL).
	APIURL string
}

type Gateway struct {
	store  *Store
	client *client
	cfg    Config

	mu       sync.Mutex
	receiver Receiver
	teams    Teams
	links    LinkSink
}

// Open opens the sealed connection store (secretKey: SEAPORT_SECRET_KEY).
func Open(ctx context.Context, db *sqlx.DB, secretKey string, cfg Config) (*Gateway, error) {
	sealer, err := seal.New(secretKey, SealInfo)
	if err != nil {
		return nil, err
	}
	store := NewStore(db, sealer)
	if err := store.CheckKey(ctx); err != nil {
		return nil, err
	}
	return &Gateway{store: store, cfg: cfg, client: newClient(cfg.APIURL)}, nil
}

// Bind sets the domain callbacks (built after the gateway).
func (g *Gateway) Bind(links LinkSink, receiver Receiver, teams Teams) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if links != nil {
		g.links = links
	}
	if receiver != nil {
		g.receiver = receiver
	}
	if teams != nil {
		g.teams = teams
	}
}

func (g *Gateway) bound() (LinkSink, Receiver, Teams) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.links, g.receiver, g.teams
}

var _ dock.Gateway = (*Gateway)(nil)

func (*Gateway) Channel() dock.Channel { return dock.ChannelNotion }

// Exclusive: webhooks and REST calls need no connection; any process
// serves a Notion dock.
func (*Gateway) Exclusive() bool { return false }

// Link: a dock without a connection is linking (the web asks for the
// token); with one, the stored token is checked again, so linking a
// logged-out dock tells whether it works now.
func (g *Gateway) Link(ctx context.Context, d dock.Dock) (dock.Status, error) {
	w, err := g.store.Workspace(ctx, d.ID)
	if errx.IsType(err, errx.TypeNotFound) {
		return dock.StatusLinking, nil
	}
	if err != nil {
		return dock.StatusLinking, err
	}
	if _, err := g.client.me(ctx, w.token); err != nil {
		if refusedCredentials(err) {
			return dock.StatusLoggedOut, nil
		}
		return dock.StatusLinking, wrapped(err, "check the notion connection")
	}
	return dock.StatusLinked, nil
}

func (*Gateway) QR(context.Context, identity.DockID) (string, error) { return "", nil }

func (*Gateway) Restore(context.Context, dock.Dock) error { return nil }

func (*Gateway) Running(identity.DockID) bool { return false }

func (*Gateway) RunningDocks() []identity.DockID { return nil }

func (*Gateway) Stop(identity.DockID) {}

// Unlink forgets the connection and its token. Nothing is revoked in
// Notion: the workspace owner deletes the connection (or its token) there.
func (g *Gateway) Unlink(ctx context.Context, d dock.Dock) error {
	return g.store.Delete(ctx, d.ID)
}

// NewMessageID: Notion picks comment ids; ours names the stored ship, and
// the comments a send posts are remembered with it so their webhook is
// recognized (notion_comments).
func (*Gateway) NewMessageID(identity.DockID) (string, error) {
	return "notion-" + uuid.NewString(), nil
}

// Open: Notion conversations start from a comment people write; opening
// one from the crew is not supported yet.
func (*Gateway) Open(context.Context, dock.Opening) (dock.Opened, error) {
	return dock.Opened{}, errx.Business("Notion docks have no destinations yet: open the conversation on another channel")
}

// Send posts the text as comments in the conversation's discussion, as
// rich text converted from Markdown (a long reply is several comments,
// each remembered with the message id).
func (g *Gateway) Send(ctx context.Context, msg dock.Outgoing) error {
	if len(msg.Files) > 0 {
		return errx.Business("Notion docks don't send files yet: reply with text (link to files with full URLs)")
	}
	_, discussion, ok := splitChat(msg.ChatID)
	if !ok {
		return errx.Validation("not a Notion conversation: " + msg.ChatID)
	}
	comments := toComments(msg.Text, MaxComment)
	if len(comments) == 0 {
		return errx.Validation("a Notion comment needs text")
	}
	w, err := g.store.Workspace(ctx, msg.Dock)
	if err != nil {
		return err
	}
	for i, rt := range comments {
		id, err := g.client.reply(ctx, w.token, discussion, rt)
		if err != nil {
			what := "post the notion comment"
			if i > 0 {
				// The first comments are out: a retry would post them again.
				what = "post notion comment " + strconv.Itoa(i+1) + " of " + strconv.Itoa(len(comments)) + " (the first " + strconv.Itoa(i) + " went out)"
			}
			return g.failed(ctx, w, err, what)
		}
		if err := g.store.RememberComment(ctx, w.Dock, id, msg.MessageID); err != nil {
			// The comment is out: its webhook is then recorded as the
			// connection's own message, a second copy of this one.
			slog.Warn("remember notion comment", "dock", w.Dock, "comment", id, "err", err)
		}
	}
	return nil
}

// failed reports a Notion failure; a token Notion refuses (the connection
// was deleted or its token refreshed) logs the dock out so the web says so.
func (g *Gateway) failed(ctx context.Context, w Workspace, err error, what string) error {
	if refusedCredentials(err) {
		if links, _, _ := g.bound(); links != nil {
			if lerr := links.SetStatus(ctx, w.Dock, dock.StatusLoggedOut); lerr != nil {
				slog.Warn("log out notion dock", "dock", w.Dock, "err", lerr)
			}
		}
		return errx.External("Notion refused the dock's token (the connection was deleted or its token refreshed): link the dock again with the new token")
	}
	if forbidden(err) {
		return errx.External(what + ": Notion refused it (turn on the connection's comment capabilities and share the page with it): " + err.Error())
	}
	return wrapped(err, what)
}
