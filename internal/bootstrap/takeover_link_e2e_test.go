package bootstrap_test

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/bootstrap"
	"github.com/Abraxas-365/seaport/internal/config"
	"github.com/Abraxas-365/seaport/internal/crew"
	"github.com/Abraxas-365/seaport/internal/dock"
	"github.com/Abraxas-365/seaport/internal/hosting"
	"github.com/Abraxas-365/seaport/internal/query"
	"github.com/Abraxas-365/seaport/internal/ship"
	"github.com/coder/websocket"
)

var linkToken = regexp.MustCompile(`/takeover#([A-Za-z0-9_-]{43})\b`)

// linkCall is a request to the takeover link's routes as the page makes
// them: same origin, the session cookie only (no Seaport credential).
func linkCall(t *testing.T, p *port, method, path, cookie string, body, out any) (int, *http.Response) {
	t.Helper()
	var rd *strings.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = strings.NewReader(string(raw))
	} else {
		rd = strings.NewReader("")
	}
	req, _ := http.NewRequest(method, p.srv.URL+path, rd)
	req.Header.Set("Origin", p.srv.URL)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "seaport_takeover", Value: cookie})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		_ = json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode, resp
}

// TestTakeoverLink: the profile's browser_link puts a one-time link in a
// takeover's notice to a one-to-one chat (never a group, by default). The
// link's token opens once, for a cookie that reaches that takeover's view,
// its browser and its Listo only; the conversation is told it was opened;
// a second open is refused; Listo by the link ends the takeover and wakes
// the agent.
func TestTakeoverLink(t *testing.T) {
	rt := &fakeRuntime{results: make(chan string, 4)}
	w := newWorld(t)
	p := startPortWith(t, func(c *config.Server) {
		c.SecretKey = "e2e-takeover-link-key-0123456789abcdefXYZ"
		c.ImageRness = "registry.test/seaport-rness:1"
		c.AgentURL = "http://port.test:8740"
	}, bootstrap.Options{Runtime: rt, SupervisePeriod: time.Hour, Gateways: []dock.Gateway{exclusiveGateway{w: w, name: "a"}}})
	events := p.openEvents("")
	ag := p.agent("relay")
	d := p.openDock("relay-d")
	p.assignAs(adminToken, d.ID, ag.ID, true)
	p.setMachine(ag.ID, "rness", map[string]any{"browser": map[string]any{"engine": "chromium"}})
	agentPath := "/api/v1/agents/" + ag.ID.String()

	// browser_link needs browser_assist; a bad value is refused.
	if code, _ := p.saveConfig(ag.ID, func(b map[string]any) { b["browser"], b["browser_link"] = true, "direct" }); code != http.StatusBadRequest {
		t.Fatalf("link without assist: %d", code)
	}
	if code, _ := p.saveConfig(ag.ID, func(b map[string]any) {
		b["browser"], b["browser_assist"], b["browser_link"] = true, "conversation", "sometimes"
	}); code != http.StatusBadRequest {
		t.Fatalf("bad link: %d", code)
	}
	if code, prof := p.saveConfig(ag.ID, func(b map[string]any) {
		b["browser"], b["browser_assist"], b["browser_link"] = true, "conversation", "direct"
	}); code != http.StatusOK || prof.BrowserLink != agent.LinkDirect {
		t.Fatalf("profile: %d %+v", code, prof)
	}

	hostPath := agentPath + "/hosting"
	if code := p.admin(http.MethodPut, hostPath, map[string]any{"slots": 1}, nil); code != http.StatusOK {
		t.Fatalf("host: %d", code)
	}
	rt.results <- "sha256:link1"
	if code := p.admin(http.MethodPost, hostPath+"/slots/1/start", nil, nil); code != http.StatusAccepted {
		t.Fatalf("start: %d", code)
	}
	next(t, events, hosting.EventSlotsUpdated, slotState(1, hosting.SlotRunning))
	slotToken := rt.lastStart().Env[hosting.EnvToken]
	conn := p.dialCrewAs(slotToken, crew.Frame{Type: crew.FrameHello, Agent: "slot", Concurrency: 1})
	nextDelivery := func() crew.Frame {
		t.Helper()
		for {
			if f := conn.read(); f.Type == crew.FrameDelivery {
				return f
			}
		}
	}
	first := p.inject(d, "1", "m1", "hi")
	ack(conn, nextDelivery())
	conv := first.Conversation
	s := mcpSession(t, p, slotToken)

	// A one-to-one chat: the notice carries the link (fragment), not the web app's.
	if failed, msg, out := tool(t, s, "ask_takeover", map[string]any{"host": "app.example.com", "kind": "2fa", "note": "paying", "conversation_id": conv.String()}); failed || out["notified"] != true {
		t.Fatalf("ask: %v %s %v", failed, msg, out)
	}
	notice := p.history(conv)[0]
	m := linkToken.FindStringSubmatch(notice.Text)
	if m == nil || !strings.Contains(notice.Text, p.srv.URL+"/takeover#") || strings.Contains(notice.Text, "/agents/") ||
		!strings.Contains(notice.Text, "una sola vez") {
		t.Fatalf("notice: %q", notice.Text)
	}
	token := m[1]
	// Only the hash is stored.
	db := testDB(t)
	var stored int
	if err := db.QueryRow(`SELECT count(*) FROM takeover_links WHERE token_hash = $1 OR session_hash = $1`, token).Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("the token is stored: %d %v", stored, err)
	}

	// Guards before the trade: a malformed token, an unknown one, another site.
	if code, _ := linkCall(t, p, http.MethodPost, "/takeover/session", "", map[string]string{"token": "short"}, nil); code != http.StatusBadRequest {
		t.Fatalf("malformed token: %d", code)
	}
	if code, _ := linkCall(t, p, http.MethodPost, "/takeover/session", "", map[string]string{"token": strings.Repeat("x", 43)}, nil); code != http.StatusNotFound {
		t.Fatalf("unknown token: %d", code)
	}
	req, _ := http.NewRequest(http.MethodPost, p.srv.URL+"/takeover/session", strings.NewReader(`{"token":"`+token+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin open: %v %v", resp, err)
	}
	if code, _ := linkCall(t, p, http.MethodGet, "/takeover/session", "", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("session without a cookie: %d", code)
	}

	// The trade: the takeover's view and the cookie.
	var view hosting.TakeoverView
	code, resp := linkCall(t, p, http.MethodPost, "/takeover/session", "", map[string]string{"token": token}, &view)
	if code != http.StatusOK || view.Agent != "relay" || view.Host != "app.example.com" || view.Kind != agent.Kind2FA ||
		view.Note != "paying" || view.By != agent.TakeoverByAgent || len(view.Slots) != 1 || view.Slots[0] != 1 || !view.ExpiresAt.After(time.Now()) {
		t.Fatalf("open: %d %+v", code, view)
	}
	var cookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "seaport_takeover" {
			cookie = c
		}
	}
	if cookie == nil || !cookie.HttpOnly || cookie.Path != "/takeover" || cookie.SameSite != http.SameSiteStrictMode || cookie.Secure || len(cookie.Value) != 43 {
		t.Fatalf("cookie: %+v", cookie)
	}
	secret := cookie.Value
	// Whoever asked is told, and the trail says opened.
	// (told in the background: the page doesn't wait for the channel).
	waitFor(t, func() bool {
		return strings.Contains(p.history(conv)[0].Text, "Alguien abrió el enlace al navegador del agente *relay* (app.example.com)")
	})
	next(t, events, agent.EventTakeover, func(raw json.RawMessage) bool {
		var e agent.TakeoverEvent
		return json.Unmarshal(raw, &e) == nil && e.State == agent.TakeoverStateOpened && e.Host == "app.example.com"
	})
	// Once: a second open is refused, whoever tries.
	if code, _ := linkCall(t, p, http.MethodPost, "/takeover/session", "", map[string]string{"token": token}, nil); code != http.StatusConflict {
		t.Fatalf("second open: %d", code)
	}
	// The cookie reads the takeover again (a reload) and reaches nothing else.
	if code, _ := linkCall(t, p, http.MethodGet, "/takeover/session", secret, nil, &view); code != http.StatusOK || view.Host != "app.example.com" {
		t.Fatalf("session: %d %+v", code, view)
	}
	for _, path := range []string{agentPath, "/api/v1/conversations"} {
		if code, _ := linkCall(t, p, http.MethodGet, path, secret, nil, nil); code != http.StatusUnauthorized {
			t.Fatalf("the cookie reached %s: %d", path, code)
		}
	}

	// The viewer: CDP through, by the link in the audit trail.
	dial := func(path, cookie string) (*websocket.Conn, int, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		h := http.Header{"Origin": {p.srv.URL}}
		if cookie != "" {
			h.Set("Cookie", "seaport_takeover="+cookie)
		}
		ws, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(p.srv.URL, "http")+path, &websocket.DialOptions{HTTPHeader: h})
		code := 0
		if resp != nil {
			code = resp.StatusCode
		}
		return ws, code, err
	}
	if _, code, _ := dial("/takeover/browser", ""); code != http.StatusUnauthorized {
		t.Fatalf("viewer without a cookie: %d", code)
	}
	if _, code, _ := dial("/takeover/browser?slot=2", secret); code != http.StatusBadRequest {
		t.Fatalf("viewer of a slot not running: %d", code)
	}
	ws, code, err := dial("/takeover/browser", secret)
	if err != nil {
		t.Fatalf("viewer: %d %v", code, err)
	}
	next(t, events, hosting.EventSlotBrowser, func(raw json.RawMessage) bool {
		var e hosting.BrowserEvent
		return json.Unmarshal(raw, &e) == nil && e.State == hosting.BrowserOpened && e.Slot == 1 && e.By == agent.LinkBy
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := ws.Write(ctx, websocket.MessageText, []byte(`{"id":3,"method":"Target.getTargets"}`)); err != nil {
		t.Fatal(err)
	}
	if _, msg, err := ws.Read(ctx); err != nil || !strings.Contains(string(msg), `"id":3`) {
		t.Fatalf("CDP answer: %s %v", msg, err)
	}
	// Only what the page does: the profile's cookies are out of reach (the
	// port answers; the browser never sees it).
	if err := ws.Write(ctx, websocket.MessageText, []byte(`{"id":4,"method":"Storage.getCookies"}`)); err != nil {
		t.Fatal(err)
	}
	if _, msg, err := ws.Read(ctx); err != nil || !strings.Contains(string(msg), `"id":4`) || !strings.Contains(string(msg), "not available from a takeover link") {
		t.Fatalf("cookies through the link: %s %v", msg, err)
	}
	ws.Close(websocket.StatusNormalClosure, "")

	// Listo by the link: the takeover ends, the agent is woken, the cookie goes.
	code, resp = linkCall(t, p, http.MethodPost, "/takeover/done", secret, nil, nil)
	if code != http.StatusNoContent {
		t.Fatalf("done: %d", code)
	}
	if c := resp.Cookies(); len(c) != 1 || c[0].Name != "seaport_takeover" || c[0].MaxAge >= 0 {
		t.Fatalf("done cookie: %+v", c)
	}
	next(t, events, agent.EventTakeover, func(raw json.RawMessage) bool {
		var e agent.TakeoverEvent
		return json.Unmarshal(raw, &e) == nil && e.State == agent.TakeoverStateDone && e.Host == "app.example.com" && e.EndedBy == agent.LinkBy
	})
	f := nextDelivery()
	if len(f.Delivery.Ships) != 1 || f.Delivery.Ships[0].SenderID != ship.SystemBrowser ||
		!strings.Contains(f.Delivery.Ships[0].Text, "@relay [takeover app.example.com] a person is done (2fa)") {
		t.Fatalf("wake: %+v", f)
	}
	ack(conn, f)
	var a agent.Agent
	if code := p.admin(http.MethodGet, agentPath, nil, &a); code != http.StatusOK || len(a.Takeovers) != 0 {
		t.Fatalf("takeovers after Listo: %d %+v", code, a.Takeovers)
	}
	// The session ended with the takeover (its row went too).
	if code, _ := linkCall(t, p, http.MethodGet, "/takeover/session", secret, nil, nil); code != http.StatusNotFound {
		t.Fatalf("session after Listo: %d", code)
	}
	if err := db.QueryRow(`SELECT count(*) FROM takeover_links WHERE agent_id = $1`, ag.ID).Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("link rows after Listo: %d %v", stored, err)
	}

	// An expired link opens nothing.
	if failed, _, _ := tool(t, s, "ask_takeover", map[string]any{"host": "late.example.com", "conversation_id": conv.String()}); failed {
		t.Fatal("ask late")
	}
	late := linkToken.FindStringSubmatch(p.history(conv)[0].Text)
	if late == nil {
		t.Fatalf("late notice: %q", p.history(conv)[0].Text)
	}
	if _, err := db.Exec(`UPDATE takeover_links SET expires_at = now() - interval '1 second' WHERE agent_id = $1`, ag.ID); err != nil {
		t.Fatal(err)
	}
	if code, _ := linkCall(t, p, http.MethodPost, "/takeover/session", "", map[string]string{"token": late[1]}, nil); code != http.StatusNotFound {
		t.Fatalf("expired link: %d", code)
	}

	// A group: no link (direct only), the notice points at the web app.
	group := p.injectWith(d, map[string]any{"chat_id": "555@g.us", "chat_kind": "group", "chat_title": "Equipo",
		"message_id": "g1", "sender_id": "+34600000001", "sender_name": "Ana", "text": "@relay hola"})
	if failed, msg, out := tool(t, s, "ask_takeover", map[string]any{"host": "crm.example.com", "conversation_id": group.Conversation.String()}); failed || out["notified"] != true {
		t.Fatalf("ask in group: %v %s %v", failed, msg, out)
	}
	gn := p.history(group.Conversation)[0]
	if gn.Direction != ship.DirectionOut || linkToken.MatchString(gn.Text) || !strings.Contains(gn.Text, "/agents/"+ag.ID.String()+"#navegador") {
		t.Fatalf("group notice: %q", gn.Text)
	}
	if err := db.QueryRow(`SELECT count(*) FROM takeover_links WHERE agent_id = $1 AND host = 'crm.example.com'`, ag.ID).Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("an unsent link stays: %d %v", stored, err)
	}

	// A chat channel (WhatsApp): the chat gets the token, the stored notice
	// doesn't (people reading the conversation, the agent's history).
	var wa dock.Dock
	if code := p.admin(http.MethodPost, "/api/v1/docks", map[string]string{"channel": "whatsapp", "name": "wa"}, &wa); code != http.StatusCreated {
		t.Fatalf("whatsapp dock: %d", code)
	}
	p.letIn(wa)
	p.assignAs(adminToken, wa.ID, ag.ID, true)
	chat := w.arrive(wa, "w1", "hola")
	if failed, msg, out := tool(t, s, "ask_takeover", map[string]any{"host": "wa.example.com", "conversation_id": chat.Conversation.String()}); failed || out["notified"] != true {
		t.Fatalf("ask on whatsapp: %v %s %v", failed, msg, out)
	}
	w.mu.Lock()
	sent := w.texts[len(w.texts)-1]
	w.mu.Unlock()
	waToken := linkToken.FindStringSubmatch(sent)
	if waToken == nil {
		t.Fatalf("whatsapp notice without the link: %q", sent)
	}
	kept := p.history(chat.Conversation)[0]
	if strings.Contains(kept.Text, waToken[1]) || !strings.Contains(kept.Text, "/takeover#"+ship.ConcealedMark) {
		t.Fatalf("stored notice: %q", kept.Text)
	}
	var agentView query.Paginated[ship.Ship]
	if code := p.admin(http.MethodGet, "/api/v1/conversations/"+chat.Conversation.String()+"/ships", nil, &agentView); code != http.StatusOK ||
		strings.Contains(fmtJSON(agentView.Items), waToken[1]) {
		t.Fatalf("the token is readable: %d", code)
	}
	if failed, msg, _ := tool(t, s, "history", map[string]any{"conversation_id": chat.Conversation.String()}); failed || strings.Contains(msg, waToken[1]) {
		t.Fatalf("the agent's history has the token: %v", failed)
	}
	// The link in the chat still opens.
	code, resp = linkCall(t, p, http.MethodPost, "/takeover/session", "", map[string]string{"token": waToken[1]}, nil)
	if code != http.StatusOK || len(resp.Cookies()) != 1 {
		t.Fatalf("whatsapp link: %d", code)
	}
	waSecret := resp.Cookies()[0].Value
	// A session past its time ends there, sweeper or not.
	if _, err := db.Exec(`UPDATE takeover_links SET opened_at = now() - $2::interval WHERE agent_id = $1 AND host = 'wa.example.com'`,
		ag.ID, agent.LinkSessionTTL.String()); err != nil {
		t.Fatal(err)
	}
	if code, _ := linkCall(t, p, http.MethodGet, "/takeover/session", waSecret, nil, nil); code != http.StatusNotFound {
		t.Fatalf("an old session: %d", code)
	}
}
