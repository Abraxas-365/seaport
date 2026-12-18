package docknotion

import (
	"context"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/dock"
	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/httpx"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/permission"
	"github.com/Abraxas-365/seaport/internal/ship"
	"github.com/Abraxas-365/seaport/internal/text"
	"github.com/gofiber/fiber/v3"
)

// WebhookPath is where Notion's webhook subscription calls this port;
// the dock id follows.
const WebhookPath = "/notion/webhook/"

// MaxWebhook bounds a webhook body (Notion's events are ids, under 2 KiB).
const MaxWebhook = 1 << 20

// maxToken bounds a connection token (Notion's are ~50 characters).
const maxToken = 2048

// ownGrace is how long the reading of the connection's own comment waits
// for the send that posted it to remember it (its webhook can outrun it).
const ownGrace = 3 * time.Second

// titleWithin bounds the reading of a page's title (the conversation's
// name, cosmetic): the webhook answers Notion after it.
const titleWithin = 5 * time.Second

// VerificationsPerMinute is how many verification requests a dock takes a
// minute (Notion sends one per subscription or "Resend token"): the URL is
// public, so this keeps a stranger from churning the pending token.
const VerificationsPerMinute = 5

// Handler serves the Notion routes: the admin API of a Notion dock and
// the public webhook.
type Handler struct {
	g     *Gateway
	docks dock.Queries
	// wait sleeps ownGrace (tests make it instant).
	wait func(context.Context, time.Duration) error
	// offers limits verification requests per dock.
	offers *httpx.RateLimit
}

func NewHandler(g *Gateway, docks dock.Queries) *Handler {
	// One token every minute/VerificationsPerMinute, a burst of
	// VerificationsPerMinute: what a stranger gets before waiting.
	return &Handler{g: g, docks: docks, wait: sleepCtx,
		offers: httpx.NewRateLimitEvery(time.Minute/VerificationsPerMinute, VerificationsPerMinute)}
}

// Register mounts the admin routes (behind admin auth).
func (h *Handler) Register(r httpx.Router) {
	r.Get("/api/v1/docks/:id/notion", httpx.RequireFunc(permission.DocksRead, h.info))
	r.Put("/api/v1/docks/:id/notion", httpx.RequireFunc(permission.DocksWrite, h.link))
	r.Post("/api/v1/docks/:id/notion/verification", httpx.RequireFunc(permission.DocksWrite, h.confirm))
	r.Delete("/api/v1/docks/:id/notion/verification", httpx.RequireFunc(permission.DocksWrite, h.forget))
}

// RegisterPublic mounts the webhook Notion reaches without a Seaport
// credential: it checks the subscription's signature.
func (h *Handler) RegisterPublic(r httpx.Router) {
	r.Post("/notion/webhook/:dock", h.webhook)
}

// notionDock finds the caller's dock and checks it is a Notion one.
func (h *Handler) notionDock(c fiber.Ctx) (dock.Dock, error) {
	org, err := httpx.Organization(c)
	if err != nil {
		return dock.Dock{}, err
	}
	id, err := identity.ParseDockID(httpx.Param(c, "id"))
	if err != nil {
		return dock.Dock{}, err
	}
	d, err := h.docks.Find(c.Context(), org, id)
	if err != nil {
		return dock.Dock{}, err
	}
	if d.Channel != dock.ChannelNotion {
		return dock.Dock{}, errx.Business("not a Notion dock")
	}
	return d, nil
}

// WorkspaceInfo is a Notion dock's connection as the admin API shows it
// (no token).
type WorkspaceInfo struct {
	WorkspaceID   string    `json:"workspace_id"`
	WorkspaceName string    `json:"workspace_name"`
	BotID         string    `json:"bot_id"`
	BotName       string    `json:"bot_name"`
	CreatedAt     time.Time `json:"created_at"`
}

// The states of a webhook subscription's verification token.
const (
	// VerificationNone: Notion sent none yet.
	VerificationNone = "none"
	// VerificationPending: Token is the one Notion sent; paste it in
	// Notion, then confirm it here.
	VerificationPending = "pending"
	// VerificationVerified: it checks every event; never shown again.
	VerificationVerified = "verified"
)

// Verification is the state of the webhook subscription's verification
// token (one of the Verification* states).
type Verification struct {
	State string `json:"state"`
	// Token is the pending token, shown only to callers who may confirm it
	// (docks:write): once confirmed it signs events.
	Token      string     `json:"token,omitempty"`
	ReceivedAt *time.Time `json:"received_at,omitempty"`
	VerifiedAt *time.Time `json:"verified_at,omitempty"`
	// Offers is how many tokens reached the webhook since the last reset:
	// Notion sends one per subscription or "Resend token", so more warns
	// that someone else posted one.
	Offers int `json:"offers"`
}

// Info is the Notion side of a dock.
type Info struct {
	Workspace *WorkspaceInfo `json:"workspace"`
	// WebhookURL is where Notion must reach this port; Reachable is false
	// when it can't be on the internet (loopback, plain http).
	WebhookURL   string       `json:"webhook_url"`
	Reachable    bool         `json:"reachable"`
	Verification Verification `json:"verification"`
}

func (h *Handler) info(c fiber.Ctx) error {
	d, err := h.notionDock(c)
	if err != nil {
		return err
	}
	w, err := h.g.store.Workspace(c.Context(), d.ID)
	switch {
	case errx.IsType(err, errx.TypeNotFound):
		return httpx.JSON(c, http.StatusOK, h.base(d.ID))
	case err != nil:
		return err
	}
	return httpx.JSON(c, http.StatusOK, h.of(c, w))
}

func (h *Handler) base(id identity.DockID) Info {
	return Info{WebhookURL: h.g.cfg.PublicURL + WebhookPath + id.String(), Reachable: reachable(h.g.cfg.PublicURL),
		Verification: Verification{State: VerificationNone}}
}

// of is the dock's Notion side for the caller: the pending verification
// token only for one who may confirm it (it becomes the signing key).
func (h *Handler) of(c fiber.Ctx, w Workspace) Info {
	out := h.base(w.Dock)
	out.Workspace = &WorkspaceInfo{WorkspaceID: w.WorkspaceID, WorkspaceName: w.WorkspaceName, BotID: w.BotID, BotName: w.BotName, CreatedAt: w.CreatedAt}
	switch {
	case w.Verified():
		out.Verification = Verification{State: VerificationVerified, ReceivedAt: w.VerificationAt, VerifiedAt: w.VerifiedAt}
	case w.verification != "":
		out.Verification = Verification{State: VerificationPending, ReceivedAt: w.VerificationAt, Offers: w.VerificationOffers}
		if p, err := httpx.Caller(c); err == nil && p.Can(permission.DocksWrite) {
			out.Verification.Token = w.verification
		}
	}
	return out
}

// reachable: Notion can call this URL (https, not loopback).
func reachable(public string) bool {
	u, err := url.Parse(public)
	if err != nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host != "localhost" && !strings.HasPrefix(host, "127.") && host != "::1"
}

type linkRequest struct {
	Token string `json:"token"`
}

// link checks the token with Notion and stores it: the dock is linked.
func (h *Handler) link(c fiber.Ctx) error {
	d, err := h.notionDock(c)
	if err != nil {
		return err
	}
	var req linkRequest
	if err := httpx.DecodeJSON(c, &req); err != nil {
		return err
	}
	req.Token = strings.TrimSpace(req.Token)
	if err := text.Required("token", req.Token, maxToken); err != nil {
		return err
	}
	if strings.ContainsAny(req.Token, " \t\r\n") {
		return errx.InvalidField("token", "token must be the connection's token (ntn_…)")
	}
	me, err := h.g.client.me(c.Context(), req.Token)
	if err != nil {
		if refusedCredentials(err) {
			return errx.Business("Notion refused this token: copy the connection's API token again (Developer portal → your connection → Configuration)")
		}
		slog.Warn("check notion connection", "dock", d.ID, "err", err)
		return wrapped(err, "check the notion connection")
	}
	if err := h.g.store.Save(c.Context(), d.Organization, d.ID, me, req.Token); err != nil {
		return err
	}
	if links, _, _ := h.g.bound(); links != nil {
		address := me.WorkspaceName
		if address == "" {
			address = me.WorkspaceID
		}
		if err := links.SetLinked(c.Context(), d.ID, clip(address, dock.MaxAddress)); err != nil {
			return err
		}
	}
	w, err := h.g.store.Workspace(c.Context(), d.ID)
	if err != nil {
		return err
	}
	slog.Info("notion dock linked", "dock", d.ID, "workspace", me.WorkspaceID)
	return httpx.JSON(c, http.StatusOK, h.of(c, w))
}

type confirmRequest struct {
	Token string `json:"verification_token"`
}

// confirm makes the pending verification token the one that checks
// events: the admin pasted it in Notion and Notion accepted it.
func (h *Handler) confirm(c fiber.Ctx) error {
	d, err := h.notionDock(c)
	if err != nil {
		return err
	}
	var req confirmRequest
	if err := httpx.DecodeJSON(c, &req); err != nil {
		return err
	}
	req.Token = strings.TrimSpace(req.Token)
	if err := text.Required("verification_token", req.Token, maxVerification); err != nil {
		return err
	}
	if err := h.g.store.ConfirmVerification(c.Context(), d.Organization, d.ID, req.Token); err != nil {
		return err
	}
	w, err := h.g.store.Workspace(c.Context(), d.ID)
	if err != nil {
		return err
	}
	slog.Info("notion webhook verified", "dock", d.ID)
	return httpx.JSON(c, http.StatusOK, h.of(c, w))
}

// forget drops the verification token (a new subscription sends another;
// until it is confirmed no event is taken).
func (h *Handler) forget(c fiber.Ctx) error {
	d, err := h.notionDock(c)
	if err != nil {
		return err
	}
	if err := h.g.store.ForgetVerification(c.Context(), d.Organization, d.ID); err != nil {
		return err
	}
	w, err := h.g.store.Workspace(c.Context(), d.ID)
	if err != nil {
		return err
	}
	return httpx.JSON(c, http.StatusOK, h.of(c, w))
}

// webhook takes the subscription's requests for one dock: the one-time
// verification request (its token kept as pending for an admin to
// confirm) and events signed with the confirmed token. Everything happens
// before the answer, like Jira's: a failure lets Notion deliver the event
// again (for a day), and a delivery repeated after a slow answer is the
// same ship (its ExternalID).
func (h *Handler) webhook(c fiber.Ctx) error {
	id, err := identity.ParseDockID(httpx.Param(c, "dock"))
	if err != nil {
		return errx.NotFound("unknown webhook")
	}
	w, err := h.g.store.Workspace(c.Context(), id)
	if errx.IsType(err, errx.TypeNotFound) {
		return errx.NotFound("unknown webhook")
	}
	if err != nil {
		return err
	}
	body := c.Body()
	if len(body) > MaxWebhook {
		return errx.PayloadTooLarge("webhook body is too large")
	}
	e, ok := decode(body)
	if !ok {
		return errx.Validation("not a Notion webhook")
	}
	if e.VerificationToken != "" {
		return h.verification(c, w, e.VerificationToken)
	}
	if !w.Verified() {
		// Notion delivers it again later (with backoff, for a day).
		return errx.Unauthorized("this webhook is not verified yet: confirm its verification token in Seaport")
	}
	if !validSignature(w.verification, body, c.Get("X-Notion-Signature")) {
		return errx.Unauthorized("bad webhook signature")
	}
	n, ok := screen(e, w)
	if !ok {
		return httpx.JSON(c, http.StatusOK, map[string]string{"status": "ignored"})
	}
	_, receiver, teams := h.g.bound()
	if receiver == nil {
		return errx.External("this port is starting; try again")
	}
	cm, err := h.g.client.comment(c.Context(), w.token, n.comment)
	switch {
	case err == nil:
	case refusedCredentials(err):
		return h.g.failed(c.Context(), w, err, "read the notion comment")
	case forbidden(err):
		// No "Read comments" capability, or the page isn't shared with the
		// connection: delivering it again changes nothing.
		slog.Warn("read notion comment", "dock", w.Dock, "comment", n.comment, "err", err)
		return httpx.JSON(c, http.StatusOK, map[string]string{"status": "ignored"})
	default:
		slog.Warn("read notion comment", "dock", w.Dock, "comment", n.comment, "err", err)
		return wrapped(err, "read the notion comment")
	}
	var team []agent.Member
	if teams != nil {
		if team, err = teams.Team(c.Context(), w.Organization, w.Dock); err != nil {
			return err
		}
	}
	followUp := false
	if !n.own {
		if followUp, err = h.g.store.KnownDiscussion(c.Context(), w.Dock, n.discussion); err != nil {
			return err
		}
	}
	at, ok := build(n, cm, w.Dock, w, team, followUp)
	if !ok {
		return httpx.JSON(c, http.StatusOK, map[string]string{"status": "ignored"})
	}
	st, created, err := h.forward(c.Context(), w, at, receiver)
	if err != nil {
		return err
	}
	status := "received"
	if at.in.Own {
		status = "recorded"
	}
	// 200, not Jira's 202: Notion's documentation asks for a 200.
	return httpx.JSON(c, http.StatusOK, map[string]any{"status": status, "ship_id": st.ID, "created": created})
}

// verification keeps the token of the subscription's verification request
// as pending (shown to admins, who paste it in Notion and confirm it).
func (h *Handler) verification(c fiber.Ctx, w Workspace, token string) error {
	token = strings.TrimSpace(token)
	if len(token) > maxVerification || text.HasForbiddenControl(token) {
		return errx.Validation("not a Notion verification token")
	}
	if wait := h.offers.Take(w.Dock.String()); wait > 0 {
		s := int(math.Ceil(wait.Seconds()))
		return errx.TooManyRequests("too many verification requests to this webhook; retry in "+strconv.Itoa(s)+"s").
			WithDetail("retry_after_seconds", s)
	}
	kept, err := h.g.store.OfferVerification(c.Context(), w.Dock, token)
	if err != nil {
		return err
	}
	if !kept {
		slog.Warn("notion verification token refused: the dock's webhook is verified already", "dock", w.Dock)
		return errx.Conflict("this webhook is verified already: forget its verification token in Seaport first")
	}
	slog.Info("notion verification token received", "dock", w.Dock)
	return httpx.JSON(c, http.StatusOK, map[string]string{"status": "pending"})
}

// forward recognizes the connection's own comments that Seaport posted,
// names the conversation (the page's title) and hands the message to the
// ship domain. An error lets Notion deliver the event again.
func (h *Handler) forward(ctx context.Context, w Workspace, at arrival, receiver Receiver) (ship.Ship, bool, error) {
	if at.in.Own {
		msg, err := h.sent(ctx, w.Dock, strings.TrimPrefix(at.in.ExternalID, "comment-"))
		if err != nil {
			return ship.Ship{}, false, err
		}
		if msg != "" {
			// A comment Seaport posted: the stored reply (a duplicate).
			at.in.ExternalID = msg
		}
	}
	tctx, cancel := context.WithTimeout(ctx, titleWithin)
	title, err := h.g.client.pageTitle(tctx, w.token, at.page)
	cancel()
	if err == nil && title != "" {
		at.in.ChatTitle = clip(title, text.MaxName)
	} else if err != nil {
		slog.Debug("read notion page title", "dock", w.Dock, "page", at.page, "err", err)
	}
	st, created, err := receiver.Receive(ctx, w.Organization, at.in)
	if err != nil {
		slog.Error("receive notion message", "dock", w.Dock, "chat", at.in.ChatID, "err", err)
		return ship.Ship{}, false, err
	}
	// A message customs or routing holds is not a conversation Seaport
	// answers in: its discussion is remembered once something is queued.
	if !at.in.Own && st.Status != ship.StatusHeld {
		if err := h.g.store.RememberDiscussion(ctx, w.Organization, w.Dock, at.discussion); err != nil {
			// The ship is stored: a redelivery finds it, so only the
			// follow-ups without a mention are lost.
			slog.Error("remember notion discussion", "dock", w.Dock, "err", err)
		}
	}
	return st, created, nil
}

// sent is the message a comment of the connection carried when Seaport
// posted it ("" otherwise), waiting ownGrace once for a send still
// remembering it.
func (h *Handler) sent(ctx context.Context, d identity.DockID, comment string) (string, error) {
	msg, err := h.g.store.SentComment(ctx, d, comment)
	if err != nil || msg != "" {
		return msg, err
	}
	if err := h.wait(ctx, ownGrace); err != nil {
		return "", err
	}
	return h.g.store.SentComment(ctx, d, comment)
}
