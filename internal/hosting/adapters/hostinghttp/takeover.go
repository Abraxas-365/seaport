package hostinghttp

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/hosting"
	"github.com/Abraxas-365/seaport/internal/httpx"
	"github.com/gofiber/contrib/v3/websocket"
	"github.com/gofiber/fiber/v3"
)

// Takeover links (agent/link.go): the public routes a person reaches from
// a takeover's notice, with no Seaport identity. POST /takeover/session
// trades the link's token (the URL's fragment, posted by the page) for
// the takeover cookie; that cookie, and nothing else, opens the
// takeover's browser viewer (GET /takeover/browser) and its Listo (POST
// /takeover/done), while the takeover is open. The cookie's path is
// /takeover, so it never reaches the admin API, and the admin session's
// cookie never reaches these routes' checks: they read only their own.

const (
	// TakeoverCookie carries a link's session secret.
	TakeoverCookie = "seaport_takeover"
	// TakeoverBrowserPath is the link's viewer, a stream bootstrap
	// exempts from Deadline (isStream).
	TakeoverBrowserPath = "/takeover/browser"
	// takeoverWatch is how often an open link viewer checks that its
	// takeover is still open (Listo elsewhere, the sweep) and closes.
	takeoverWatch = 15 * time.Second
)

// Takeover serves the takeover link's routes.
type Takeover struct {
	agents   agent.Commands
	commands hosting.Commands
	queries  hosting.Queries
	// secure marks the cookie HTTPS-only (SEAPORT_PUBLIC_URL is https).
	secure bool
	csrf   fiber.Handler
}

// NewTakeover builds the link routes over the agent library (the
// takeover) and hosting (its browser).
func NewTakeover(agents agent.Commands, c hosting.Commands, q hosting.Queries, secure bool) *Takeover {
	// No rate limit, like the other public routes: a token is 256 bits
	// (nothing to guess), and one bucket for every caller (behind a proxy
	// all share its address) would let anyone lock out real links.
	return &Takeover{agents: agents, commands: c, queries: q, secure: secure, csrf: httpx.CrossOrigin()}
}

// RegisterPublic mounts the link's routes (outside /api/: they carry
// their own proof, the link's token or its session's cookie).
func (t *Takeover) RegisterPublic(r httpx.Router) {
	r.Post("/takeover/session", t.csrf, t.open)
	r.Get("/takeover/session", t.session)
	r.Get("/takeover/browser", t.browser)
	r.Post("/takeover/done", t.csrf, t.done)
}

type openRequest struct {
	Token string `json:"token"`
}

func (t *Takeover) view(ctx context.Context, a agent.TakeoverAccess) hosting.TakeoverView {
	v := hosting.TakeoverView{Agent: a.AgentName, Host: a.Takeover.Host, Kind: a.Takeover.Kind, Note: a.Takeover.Note,
		By: a.Takeover.Asker(), Path: a.Takeover.Path, AskedAt: a.Takeover.At, ExpiresAt: a.Expires, Slots: []int{}}
	if h, err := t.queries.Hosted(ctx, a.Organization, a.Agent); err == nil {
		for _, s := range h.Slots {
			if s.State == hosting.SlotRunning {
				v.Slots = append(v.Slots, s.Index)
			}
		}
		slices.Sort(v.Slots)
	}
	return v
}

func (t *Takeover) open(c fiber.Ctx) error {
	var req openRequest
	if err := httpx.DecodeJSON(c, &req); err != nil {
		return err
	}
	s, err := t.agents.OpenTakeoverLink(c.Context(), req.Token)
	if err != nil {
		return err
	}
	c.Cookie(t.cookie(s.Secret, time.Until(s.Access.Expires)))
	return httpx.JSON(c, http.StatusOK, t.view(c.Context(), s.Access))
}

func (t *Takeover) session(c fiber.Ctx) error {
	a, err := t.access(c)
	if err != nil {
		return err
	}
	return httpx.JSON(c, http.StatusOK, t.view(c.Context(), a))
}

// done is the link's Listo: it ends the takeover (EndTakeover, by
// agent.LinkBy) and the session with it.
func (t *Takeover) done(c fiber.Ctx) error {
	a, err := t.access(c)
	if err != nil {
		return err
	}
	if _, err := t.agents.EndTakeover(c.Context(), a.Organization, a.Agent, agent.EndTakeover{Host: a.Takeover.Host, By: agent.LinkBy}); err != nil {
		return err
	}
	c.Cookie(t.cookie("", -time.Second))
	return c.SendStatus(http.StatusNoContent)
}

// browser is the link's viewer: the agent's lowest running slot (or the
// one ?slot= names), as the admin viewer, until the takeover ends.
func (t *Takeover) browser(c fiber.Ctx) error {
	a, err := t.access(c)
	if err != nil {
		return err
	}
	if !sameOrigin(c.Get(fiber.HeaderOrigin), string(c.RequestCtx().Host())) {
		return errx.Forbidden("the WebSocket origin is not allowed")
	}
	if !websocket.IsWebSocketUpgrade(c) {
		return errx.Validation("the browser viewer is a WebSocket")
	}
	slots := t.view(c.Context(), a).Slots
	if len(slots) == 0 {
		return errx.Business("the agent has no slot running: its browser is off")
	}
	idx := slots[0]
	if q := c.Query("slot"); q != "" {
		n, err := strconv.Atoi(q)
		if err != nil || !slices.Contains(slots, n) {
			return errx.InvalidField("slot", "slot must be one of the agent's running slots")
		}
		idx = n
	}
	conn, err := t.commands.OpenBrowser(c.Context(), a.Organization, hosting.SlotAction{Agent: a.Agent, Index: idx, By: agent.LinkBy})
	if err != nil {
		return err
	}
	secret := c.Cookies(TakeoverCookie) // a copy: Immutable
	upgrade := websocket.New(func(ws *websocket.Conn) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go t.watch(ctx, secret, conn)
		serveBrowser(ws, conn, hosting.LinkCDP)
	}, websocket.Config{AllowEmptyOrigin: true})
	if err := upgrade(c); err != nil {
		conn.Close()
		return err
	}
	return nil
}

// watch closes the link's viewer once its session no longer reaches the
// takeover (ended by Listo anywhere, or by the sweep).
func (t *Takeover) watch(ctx context.Context, secret string, conn hosting.BrowserConn) {
	tick := time.NewTicker(takeoverWatch)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if _, err := t.agents.TakeoverSession(ctx, secret); err != nil {
				if ctx.Err() == nil && (errx.IsType(err, errx.TypeNotFound) || errx.IsType(err, errx.TypeAuthorization)) {
					slog.Debug("takeover ended: closing its link viewer")
					conn.Close()
					return
				}
			}
		}
	}
}

// access is the takeover the request's cookie reaches (401 without one).
func (t *Takeover) access(c fiber.Ctx) (agent.TakeoverAccess, error) {
	secret := c.Cookies(TakeoverCookie)
	if secret == "" {
		return agent.TakeoverAccess{}, errx.Unauthorized("no takeover session: open the link from its message")
	}
	return t.agents.TakeoverSession(c.Context(), secret)
}

func (t *Takeover) cookie(value string, ttl time.Duration) *fiber.Cookie {
	return &fiber.Cookie{Name: TakeoverCookie, Value: value, Path: "/takeover", MaxAge: int(ttl.Seconds()),
		HTTPOnly: true, Secure: t.secure, SameSite: fiber.CookieSameSiteStrictMode}
}
