package bootstrap_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/bootstrap"
	"github.com/Abraxas-365/seaport/internal/config"
	"github.com/Abraxas-365/seaport/internal/conversation"
	"github.com/Abraxas-365/seaport/internal/crew"
	"github.com/Abraxas-365/seaport/internal/dock"
	"github.com/Abraxas-365/seaport/internal/hosting"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/query"
	"github.com/Abraxas-365/seaport/internal/ship"
	"github.com/Abraxas-365/seaport/internal/testdb"
	"github.com/coder/websocket"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	adminToken = "admin-token-0123456789"
	// testAgent is the agent dialCrew works as (crewToken).
	testAgent = "test"
)

// testDatabaseURL is this package's own throwaway database (internal/testdb:
// `<base>_bootstrap` on SEAPORT_TEST_DATABASE_URL's server, or a Docker
// Postgres). Tests skip without a server, except in CI, where a missing
// database must fail rather than pass quietly.
func testDatabaseURL(t *testing.T) string {
	t.Helper()
	return testdb.URL(t)
}

// testServer is where a port listens.
type testServer struct{ URL string }

type port struct {
	t   *testing.T
	srv *testServer
	// stop shuts the process down (also at cleanup; idempotent).
	stop func()
	// token is testAgent's crew token on this process (crewToken).
	token string
}

func startPort(t *testing.T) *port {
	t.Helper()
	return startPortWith(t, func(*config.Server) {}, bootstrap.Options{})
}

// startPortWith starts a port on a wiped test database; edit adjusts the
// config and opts the build (WhatsApp is always off).
func startPortWith(t *testing.T, edit func(*config.Server), opts bootstrap.Options) *port {
	t.Helper()
	url := testDatabaseURL(t)
	db, err := bootstrap.OpenDB(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(context.Background(), `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	return joinPort(t, edit, opts)
}

// joinPort starts another port process on the test database as it is
// (no wipe): several replicas of one deployment.
func joinPort(t *testing.T, edit func(*config.Server), opts bootstrap.Options) *port {
	t.Helper()
	url := testDatabaseURL(t)
	ctx := context.Background()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	cfg := config.Server{Addr: addr, DatabaseURL: url, PublicURL: "http://" + addr, AdminToken: adminToken}
	edit(&cfg)
	opts.DisableWhatsApp, opts.Lease = true, 2*time.Second
	if opts.DockLease == 0 {
		opts.DockLease = 3 * time.Second
	}
	app, err := bootstrap.Build(ctx, cfg, opts)
	if err != nil {
		_ = ln.Close()
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	app.Start(runCtx)
	// The real server, on a random port (what `seaport serve` runs).
	served := make(chan error, 1)
	go func() { served <- app.ServeListener(runCtx, ln) }()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			<-served    // streams end, in-flight requests finish
			app.Close() // connections release their deliveries
		})
	}
	t.Cleanup(stop)
	return &port{t: t, srv: &testServer{URL: "http://" + addr}, stop: stop}
}

func (p *port) call(method, path, token string, body, out any) int {
	p.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, p.srv.URL+path, rd)
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		_ = json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

func (p *port) admin(method, path string, body, out any) int {
	return p.call(method, path, adminToken, body, out)
}

// agentAs makes (or finds, by name) an agent with the given admin
// credential.
func (p *port) agentAs(token, name string) agent.Agent {
	p.t.Helper()
	var a agent.Agent
	switch code := p.call(http.MethodPost, "/api/v1/agents", token, map[string]string{"name": name}, &a); code {
	case http.StatusCreated:
		return a
	case http.StatusConflict:
		var list query.Paginated[agent.Agent]
		p.call(http.MethodGet, "/api/v1/agents?limit=100", token, nil, &list)
		for _, a := range list.Items {
			if a.Name == name {
				return a
			}
		}
	}
	p.t.Fatalf("agent %s: not created", name)
	return a
}

// agent makes (or finds) an agent of the admin token's organization.
func (p *port) agent(name string) agent.Agent { return p.agentAs(adminToken, name) }

// configOf reads an agent's current config (Version 0: none).
func (p *port) configOf(a identity.AgentID) agent.Profile {
	p.t.Helper()
	var c agent.Profile
	if code := p.admin(http.MethodGet, "/api/v1/agents/"+a.String()+"/config", nil, &c); code != http.StatusOK {
		p.t.Fatalf("config of %s: %d", a, code)
	}
	return c
}

// saveConfig saves the agent's config over its current version with
// edit's changes (the body is the current config's fields; edit sets
// "harness", "machine", "browser"…) and answers the status and config.
func (p *port) saveConfig(a identity.AgentID, edit func(body map[string]any)) (int, agent.Profile) {
	p.t.Helper()
	c := p.configOf(a)
	hosts := c.BrowserIgnoreHosts
	if hosts == nil {
		hosts = []string{}
	}
	var machine any
	if len(c.Machine) > 0 {
		machine = c.Machine
	}
	body := map[string]any{"base": c.Version, "instructions": c.Instructions, "skills": c.Skills,
		"mcp_servers": c.MCPServers, "approve": c.Approve, "model": c.Model, "effort": c.Effort, "browser": c.Browser,
		"browser_assist": c.BrowserAssist, "browser_link": c.BrowserLink, "browser_detect": c.BrowserDetect, "browser_ignore_hosts": hosts, "package_requests": c.PackageRequests,
		"harness": c.Harness, "machine": machine}
	edit(body)
	var out agent.Profile
	code := p.admin(http.MethodPut, "/api/v1/agents/"+a.String()+"/config", body, &out)
	return code, out
}

// setMachine gives the agent a harness and machine (the test fails
// unless it saves).
func (p *port) setMachine(a identity.AgentID, harness string, machine map[string]any) agent.Profile {
	p.t.Helper()
	code, out := p.saveConfig(a, func(b map[string]any) { b["harness"], b["machine"] = harness, machine })
	if code != http.StatusOK {
		p.t.Fatalf("set machine of %s: %d", a, code)
	}
	return out
}

// machineOf decodes a config's machine.
func machineOf(t *testing.T, c agent.Profile) hosting.Machine {
	t.Helper()
	var m hosting.Machine
	if err := json.Unmarshal(c.Machine, &m); err != nil {
		t.Fatalf("machine: %v (%s)", err, c.Machine)
	}
	return m
}

// assignAs puts an agent on a dock.
func (p *port) assignAs(token string, d identity.DockID, a identity.AgentID, isDefault bool) {
	p.t.Helper()
	if code := p.call(http.MethodPut, "/api/v1/docks/"+d.String()+"/agents/"+a.String(), token,
		map[string]bool{"default": isDefault}, nil); code != http.StatusOK {
		p.t.Fatalf("assign agent: %d", code)
	}
}

// issueAs creates a crew token for an agent.
func (p *port) issueAs(token string, a identity.AgentID, name string) crew.Issued {
	p.t.Helper()
	var issued crew.Issued
	if code := p.call(http.MethodPost, "/api/v1/crew/tokens", token,
		map[string]any{"name": name, "agent_id": a}, &issued); code != http.StatusCreated {
		p.t.Fatalf("issue crew token: %d", code)
	}
	return issued
}

// crewToken is testAgent's crew token (made on first use).
func (p *port) crewToken() string {
	p.t.Helper()
	if p.token == "" {
		p.token = p.issueAs(adminToken, p.agent(testAgent).ID, "test").Value
	}
	return p.token
}

// apiDock creates an api dock worked by testAgent.
func (p *port) apiDock(name string) dock.Dock {
	p.t.Helper()
	var d dock.Dock
	if code := p.admin(http.MethodPost, "/api/v1/docks", map[string]string{"channel": "api", "name": name}, &d); code != http.StatusCreated {
		p.t.Fatalf("create dock: %d", code)
	}
	p.assignAs(adminToken, d.ID, p.agent(testAgent).ID, true)
	return d
}

// letIn lets every chat of the dock in (customs policy allow).
func (p *port) letIn(d dock.Dock) {
	p.t.Helper()
	if code := p.admin(http.MethodPatch, "/api/v1/docks/"+d.ID.String()+"/customs/policy", map[string]string{"default": "allow"}, nil); code != http.StatusOK {
		p.t.Fatalf("open dock: %d", code)
	}
}

func (p *port) inject(d dock.Dock, chat, msgID, text string) ship.Ship {
	p.t.Helper()
	var s ship.Ship
	if code := p.admin(http.MethodPost, "/api/v1/docks/"+d.ID.String()+"/ships",
		map[string]any{"chat_id": chat, "chat_title": "Chat " + chat, "message_id": msgID, "sender_id": chat, "sender_name": "Ana", "text": text}, &s); code != http.StatusCreated {
		p.t.Fatalf("inject: status %d", code)
	}
	return s
}

// crewConn reads frames in the background: a websocket Read whose context
// expires closes the connection, so timeouts are applied on the channel.
type crewConn struct {
	t      *testing.T
	ws     *websocket.Conn
	frames chan crew.Frame
}

func (p *port) dialCrew(concurrency int) *crewConn {
	p.t.Helper()
	return p.dialCrewWith(crew.Frame{Type: crew.FrameHello, Agent: "test", Concurrency: concurrency})
}

// dialCrewWith connects as testAgent.
func (p *port) dialCrewWith(hello crew.Frame) *crewConn {
	p.t.Helper()
	return p.dialCrewAs(p.crewToken(), hello)
}

// dialCrewAs connects a connector with the given crew token.
func (p *port) dialCrewAs(token string, hello crew.Frame) *crewConn {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(p.srv.URL, "http")+"/crew/ws",
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() { ws.CloseNow() })
	c := &crewConn{t: p.t, ws: ws, frames: make(chan crew.Frame, 16)}
	go func() {
		defer close(c.frames)
		for {
			_, raw, err := ws.Read(context.Background())
			if err != nil {
				return
			}
			if f, err := crew.Decode(raw); err == nil {
				c.frames <- f
			}
		}
	}()
	c.send(hello)
	if f := c.read(); f.Type != crew.FrameWelcome || !strings.HasSuffix(f.MCPURL, "/mcp") {
		p.t.Fatalf("welcome: %+v", f)
	}
	return c
}

// dialRefused connects with token and hello and returns why the port
// closed the connection (it must close it before a welcome).
func (p *port) dialRefused(token string, hello crew.Frame) string {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(p.srv.URL, "http")+"/crew/ws",
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
	if err != nil {
		p.t.Fatal(err)
	}
	defer ws.CloseNow()
	raw, _ := json.Marshal(hello)
	if err := ws.Write(ctx, websocket.MessageText, raw); err != nil {
		p.t.Fatal(err)
	}
	if _, frame, err := ws.Read(ctx); err == nil {
		p.t.Fatalf("connection accepted: %s", frame)
	} else if websocket.CloseStatus(err) == -1 {
		p.t.Fatalf("connection not closed by the port: %v", err)
	} else {
		var ce websocket.CloseError
		if errors.As(err, &ce) {
			return ce.Reason
		}
	}
	return ""
}

func (c *crewConn) send(f crew.Frame) {
	c.t.Helper()
	raw, _ := json.Marshal(f)
	if err := c.ws.Write(context.Background(), websocket.MessageText, raw); err != nil {
		c.t.Fatal(err)
	}
}

func (c *crewConn) read() crew.Frame {
	c.t.Helper()
	select {
	case f, ok := <-c.frames:
		if !ok {
			c.t.Fatal("crew connection closed")
		}
		return f
	case <-time.After(5 * time.Second):
		c.t.Fatal("timed out waiting for a frame")
	}
	return crew.Frame{}
}

// quiet asserts no frame arrives within d.
func (c *crewConn) quiet(d time.Duration) {
	c.t.Helper()
	select {
	case f, ok := <-c.frames:
		if ok {
			c.t.Fatalf("unexpected frame: %+v", f)
		}
	case <-time.After(d):
	}
}

func TestPortEndToEnd(t *testing.T) {
	p := startPort(t)

	// auth
	if code := p.call(http.MethodGet, "/api/v1/docks", p.crewToken(), nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("crew token on admin api: %d", code)
	}
	if code := p.call(http.MethodGet, "/mcp", adminToken, nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("admin token on mcp: %d", code)
	}

	d := p.apiDock("test")
	if d.Status != dock.StatusLinked {
		t.Fatalf("api dock status %s", d.Status)
	}

	// A new direct chat is held at customs: stored, not delivered.
	held := p.inject(d, "111", "m1", "hola, estás?")
	if held.Status != ship.StatusHeld {
		t.Fatalf("first ship of unknown chat: %s", held.Status)
	}
	var dup struct {
		Duplicate bool `json:"duplicate"`
	}
	if code := p.admin(http.MethodPost, "/api/v1/docks/"+d.ID.String()+"/ships",
		map[string]any{"chat_id": "111", "message_id": "m1", "sender_id": "111", "text": "hola, estás?"}, &dup); code != http.StatusOK || !dup.Duplicate {
		t.Fatalf("duplicate inject: %d %+v", code, dup)
	}

	c := p.dialCrew(2)
	c.quiet(300 * time.Millisecond)

	// Allow it: what waited at customs goes to the crew, then new ships.
	var conv conversation.Conversation
	if code := p.admin(http.MethodPatch, "/api/v1/conversations/"+held.Conversation.String(),
		map[string]string{"access": "allow"}, &conv); code != http.StatusOK || !conv.Allowed() {
		t.Fatalf("allow: %d %+v", code, conv)
	}
	if f := c.read(); f.Type != crew.FrameDelivery || len(f.Delivery.Ships) != 1 || f.Delivery.Ships[0].ID != held.ID {
		t.Fatalf("released delivery: %+v", f)
	} else {
		c.send(crew.Frame{Type: crew.FrameAck, DeliveryID: &f.Delivery.ID})
	}
	p.inject(d, "111", "m2", "me ayudas con algo?")
	p.inject(d, "111", "m3", "es urgente")

	f := c.read()
	if f.Type != crew.FrameDelivery || f.Delivery == nil {
		t.Fatalf("expected delivery, got %+v", f)
	}
	del := f.Delivery
	if del.Conversation.ID != conv.ID {
		t.Fatalf("delivery of conversation %s", del.Conversation.ID)
	}
	// m2 and m3 may arrive in one delivery or two; collect both.
	texts := []string{}
	for _, s := range del.Ships {
		texts = append(texts, s.Text)
	}
	if len(texts) == 1 {
		// one in flight per conversation: m3 waits for the ack
		c.quiet(300 * time.Millisecond)
	}

	// The agent replies through MCP.
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: p.srv.URL + "/mcp",
		HTTPClient: &http.Client{Transport: bearer{p.crewToken()}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "reply",
		Arguments: map[string]any{"conversation_id": conv.ID.String(), "text": "Claro, dime."}})
	if err != nil || res.IsError {
		t.Fatalf("reply tool: %v %+v", err, res)
	}
	res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "history",
		Arguments: map[string]any{"conversation_id": conv.ID.String(), "limit": 10}})
	if err != nil || res.IsError {
		t.Fatalf("history tool: %v %+v", err, res)
	}
	if raw, _ := json.Marshal(res.StructuredContent); !strings.Contains(string(raw), "Claro, dime.") {
		t.Fatalf("history misses the reply: %s", raw)
	}

	// Replying to a held conversation is refused.
	var other conversation.Conversation
	otherShip := p.inject(d, "222", "x1", "spam")
	p.admin(http.MethodGet, "/api/v1/conversations/"+otherShip.Conversation.String(), nil, &other)
	res, _ = session.CallTool(ctx, &mcp.CallToolParams{Name: "reply",
		Arguments: map[string]any{"conversation_id": other.ID.String(), "text": "hi"}})
	if res == nil || !res.IsError {
		t.Fatalf("reply to held conversation should fail: %+v", res)
	}

	c.send(crew.Frame{Type: crew.FrameAck, DeliveryID: &del.ID})
	if len(texts) == 1 {
		f = c.read()
		if f.Type != crew.FrameDelivery || len(f.Delivery.Ships) != 1 {
			t.Fatalf("expected second delivery: %+v", f)
		}
		c.send(crew.Frame{Type: crew.FrameAck, DeliveryID: &f.Delivery.ID})
	}

	var hist query.Paginated[ship.Ship]
	p.admin(http.MethodGet, "/api/v1/conversations/"+conv.ID.String()+"/ships", nil, &hist)
	if hist.Page.Total != 4 {
		t.Fatalf("history total %d, want 4 (3 handled, reply)", hist.Page.Total)
	}
	statuses := map[ship.Status]int{}
	for _, s := range hist.Items {
		statuses[s.Status]++
	}
	deadline := time.Now().Add(3 * time.Second)
	for statuses[ship.StatusHandled] != 3 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		p.admin(http.MethodGet, "/api/v1/conversations/"+conv.ID.String()+"/ships", nil, &hist)
		statuses = map[ship.Status]int{}
		for _, s := range hist.Items {
			statuses[s.Status]++
		}
	}
	if statuses[ship.StatusHeld] != 0 || statuses[ship.StatusHandled] != 3 || statuses[ship.StatusSent] != 1 {
		t.Fatalf("statuses %v", statuses)
	}
}

// A connector that disconnects (or stops renewing) gives its delivery back.
func TestDeliveryReleasedOnDisconnect(t *testing.T) {
	p := startPort(t)
	d := p.apiDock("t")
	p.letIn(d)
	p.inject(d, "333", "a2", "sigues ahí?")

	first := p.dialCrew(1)
	f := first.read()
	if f.Type != crew.FrameDelivery {
		t.Fatalf("first: %+v", f)
	}
	second := p.dialCrew(1)
	second.quiet(300 * time.Millisecond) // one in flight per conversation
	first.ws.CloseNow()

	f2 := second.read()
	if f2.Type != crew.FrameDelivery || f2.Delivery.Ships[0].Text != "sigues ahí?" {
		t.Fatalf("redelivery: %+v", f2)
	}
	if f2.Delivery.ID == f.Delivery.ID {
		t.Fatal("redelivery must use a new delivery id")
	}
	// The stale delivery id cannot be acked by anyone.
	second.send(crew.Frame{Type: crew.FrameAck, DeliveryID: &f.Delivery.ID})
	if e := second.read(); e.Type != crew.FrameError {
		t.Fatalf("stale ack: %+v", e)
	}
	second.send(crew.Frame{Type: crew.FrameAck, DeliveryID: &f2.Delivery.ID})
	second.quiet(300 * time.Millisecond)
}

// A steering connector gets ships that arrive mid-turn as steer frames of
// the delivery in flight; the ack names what the agent saw and the rest is
// queued again.
func TestSteerJoinsShipsToTheDeliveryInFlight(t *testing.T) {
	p := startPort(t)
	d := p.apiDock("t")
	p.letIn(d)

	c := p.dialCrewWith(crew.Frame{Type: crew.FrameHello, Agent: "rness", Concurrency: 1, Steer: true})
	first := p.inject(d, "444", "s1", "necesito un reporte")
	s := first
	f := c.read()
	if f.Type != crew.FrameDelivery || len(f.Delivery.Ships) != 1 || f.Delivery.Ships[0].ID != first.ID {
		t.Fatalf("delivery: %+v", f)
	}
	del := f.Delivery.ID

	second := p.inject(d, "444", "s2", "en pdf porfa")
	f = c.read()
	if f.Type != crew.FrameSteer || f.Delivery.ID != del || len(f.Delivery.Ships) != 1 || f.Delivery.Ships[0].ID != second.ID {
		t.Fatalf("steer: %+v", f)
	}
	if f.Delivery.Conversation.ID != s.Conversation {
		t.Fatalf("steer conversation %s", f.Delivery.Conversation.ID)
	}
	// Pushed after the agent's turn ended: the connector won't name it.
	late := p.inject(d, "444", "s3", "gracias!")
	if f = c.read(); f.Type != crew.FrameSteer || f.Delivery.Ships[0].ID != late.ID {
		t.Fatalf("late steer: %+v", f)
	}

	// Steering connectors must say what was handled.
	c.send(crew.Frame{Type: crew.FrameAck, DeliveryID: &del})
	if e := c.read(); e.Type != crew.FrameError {
		t.Fatalf("ack without ship_ids: %+v", e)
	}
	c.send(crew.Frame{Type: crew.FrameAck, DeliveryID: &del, ShipIDs: []identity.ShipID{first.ID, second.ID}})
	f = c.read()
	if f.Type != crew.FrameDelivery || f.Delivery.ID == del || len(f.Delivery.Ships) != 1 || f.Delivery.Ships[0].ID != late.ID {
		t.Fatalf("unhandled ship must come back as a new delivery: %+v", f)
	}
	c.send(crew.Frame{Type: crew.FrameAck, DeliveryID: &f.Delivery.ID, ShipIDs: []identity.ShipID{late.ID}})

	var hist query.Paginated[ship.Ship]
	deadline := time.Now().Add(3 * time.Second)
	for {
		p.admin(http.MethodGet, "/api/v1/conversations/"+s.Conversation.String()+"/ships", nil, &hist)
		handled := 0
		for _, sh := range hist.Items {
			if sh.Status == ship.StatusHandled {
				handled++
			}
		}
		if handled == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("handled %d of 3: %+v", handled, hist.Items)
		}
		time.Sleep(50 * time.Millisecond)
	}
	c.quiet(300 * time.Millisecond)
}

// A connector that doesn't steer keeps one delivery per turn.
func TestNoSteerKeepsLaterShipsQueued(t *testing.T) {
	p := startPort(t)
	d := p.apiDock("t")
	p.letIn(d)
	c := p.dialCrew(1)
	p.inject(d, "555", "q1", "uno")
	f := c.read()
	p.inject(d, "555", "q2", "dos")
	c.quiet(400 * time.Millisecond)
	c.send(crew.Frame{Type: crew.FrameAck, DeliveryID: &f.Delivery.ID})
	if f2 := c.read(); f2.Type != crew.FrameDelivery || f2.Delivery.Ships[0].Text != "dos" {
		t.Fatalf("second delivery: %+v", f2)
	}
}

func (p *port) injectWith(d dock.Dock, body map[string]any) ship.Ship {
	p.t.Helper()
	var s ship.Ship
	if code := p.admin(http.MethodPost, "/api/v1/docks/"+d.ID.String()+"/ships", body, &s); code != http.StatusCreated {
		p.t.Fatalf("inject: status %d", code)
	}
	return s
}

func (p *port) conversation(id identity.ConversationID) conversation.Conversation {
	p.t.Helper()
	var c conversation.Conversation
	if code := p.admin(http.MethodGet, "/api/v1/conversations/"+id.String(), nil, &c); code != http.StatusOK {
		p.t.Fatalf("conversation: %d", code)
	}
	return c
}

// Customs rules decide per dock which chats and messages wake the crew;
// held messages are stored, and rule changes re-decide existing chats.
func TestCustomsRules(t *testing.T) {
	p := startPort(t)
	d := p.apiDock("t")
	base := "/api/v1/docks/" + d.ID.String() + "/customs"

	var c conversation.Customs
	p.admin(http.MethodGet, base, nil, &c)
	if c.Policy.Default != conversation.DefaultAsk || c.Policy.GroupMode != conversation.GroupMentions {
		t.Fatalf("default policy: %+v", c.Policy)
	}
	var allowPeru, denySpam conversation.Rule
	if code := p.admin(http.MethodPost, base+"/rules", map[string]string{"effect": "allow", "pattern": "51*"}, &allowPeru); code != http.StatusCreated || allowPeru.Pattern != "+51*" {
		t.Fatalf("allow rule: %d %+v", code, allowPeru)
	}
	p.admin(http.MethodPost, base+"/rules", map[string]string{"effect": "deny", "pattern": "+51 999 888 777"}, &denySpam)
	if code := p.admin(http.MethodPost, base+"/rules", map[string]string{"effect": "allow", "pattern": "51*"}, nil); code != http.StatusConflict {
		t.Fatalf("duplicate rule: %d", code)
	}
	if code := p.admin(http.MethodPost, base+"/rules", map[string]string{"effect": "allow", "pattern": "*"}, nil); code != http.StatusBadRequest {
		t.Fatalf("catch-all rule: %d", code)
	}

	c1 := p.dialCrew(4)
	// Chat handles come from the adapter: a LID chat known to be +51….
	friend := p.injectWith(d, map[string]any{"chat_id": "2314@lid", "chat_handles": []string{"+51999123436"},
		"message_id": "f1", "sender_id": "2314@lid", "text": "hola"})
	spam := p.inject(d, "+51999888777", "s1", "oferta!!")
	spain := p.inject(d, "+34600000000", "e1", "hola desde España")
	if friend.Status != ship.StatusQueued || spam.Status != ship.StatusHeld || spain.Status != ship.StatusHeld {
		t.Fatalf("statuses: friend=%s spam=%s spain=%s", friend.Status, spam.Status, spain.Status)
	}
	if f := c1.read(); f.Type != crew.FrameDelivery || f.Delivery.Ships[0].ID != friend.ID {
		t.Fatalf("friend delivery: %+v", f)
	} else {
		c1.send(crew.Frame{Type: crew.FrameAck, DeliveryID: &f.Delivery.ID})
	}
	if st := p.conversation(spam.Conversation).Status; st != conversation.StatusDenied {
		t.Fatalf("spam chat: %s", st)
	}
	if st := p.conversation(spain.Conversation).Status; st != conversation.StatusPending {
		t.Fatalf("spain chat: %s", st)
	}
	// Replies follow customs.
	if code := p.call(http.MethodPost, "/api/v1/conversations/"+spam.Conversation.String()+"/ships", adminToken,
		map[string]string{"text": "no"}, nil); code != http.StatusForbidden {
		t.Fatalf("reply to denied chat: %d", code)
	}

	// Groups: allowed by id, only mentions wake the crew.
	p.admin(http.MethodPost, base+"/rules", map[string]string{"effect": "allow", "pattern": "999@g.us"}, nil)
	g1 := p.injectWith(d, map[string]any{"chat_id": "999@g.us", "chat_kind": "group", "chat_title": "Familia",
		"message_id": "g1", "sender_id": "+34600000000", "text": "qué tal todos"})
	g2 := p.injectWith(d, map[string]any{"chat_id": "999@g.us", "chat_kind": "group",
		"message_id": "g2", "sender_id": "+34600000000", "text": "@seaport ayuda", "addressed": true})
	g3 := p.injectWith(d, map[string]any{"chat_id": "999@g.us", "chat_kind": "group",
		"message_id": "g3", "sender_id": "+51999888777", "text": "@seaport compra ya", "addressed": true})
	if g1.Status != ship.StatusHeld || g2.Status != ship.StatusQueued || g3.Status != ship.StatusHeld {
		t.Fatalf("group: unmentioned=%s mentioned=%s denied member=%s", g1.Status, g2.Status, g3.Status)
	}
	f := c1.read()
	if f.Type != crew.FrameDelivery || len(f.Delivery.Ships) != 1 || f.Delivery.Ships[0].ID != g2.ID {
		t.Fatalf("group delivery: %+v", f)
	}
	c1.send(crew.Frame{Type: crew.FrameAck, DeliveryID: &f.Delivery.ID})
	// This group: everything.
	var gc conversation.Conversation
	if code := p.admin(http.MethodPatch, "/api/v1/conversations/"+g1.Conversation.String(),
		map[string]string{"group_mode": "all"}, &gc); code != http.StatusOK || gc.GroupMode != conversation.GroupAll {
		t.Fatalf("group mode: %d %+v", code, gc)
	}
	if g4 := p.injectWith(d, map[string]any{"chat_id": "999@g.us", "chat_kind": "group",
		"message_id": "g4", "sender_id": "+34600000000", "text": "y ahora?"}); g4.Status != ship.StatusQueued {
		t.Fatalf("group in all mode: %s", g4.Status)
	}
	if f := c1.read(); f.Type == crew.FrameDelivery {
		c1.send(crew.Frame{Type: crew.FrameAck, DeliveryID: &f.Delivery.ID})
	}
	if code := p.admin(http.MethodPatch, "/api/v1/conversations/"+spain.Conversation.String(),
		map[string]string{"group_mode": "all"}, nil); code != http.StatusBadRequest {
		t.Fatalf("group mode on a direct chat: %d", code)
	}

	// Rule changes re-decide existing chats; what a denied chat sent stays held.
	if code := p.admin(http.MethodDelete, "/api/v1/customs/rules/"+denySpam.ID.String(), nil, nil); code != http.StatusNoContent {
		t.Fatalf("remove rule: %d", code)
	}
	if st := p.conversation(spam.Conversation).Status; st != conversation.StatusAllowed {
		t.Fatalf("spam chat after removing the deny rule: %s", st)
	}
	p.admin(http.MethodPatch, base+"/policy", map[string]string{"default": "deny"}, &c)
	if st := p.conversation(spain.Conversation).Status; st != conversation.StatusDenied {
		t.Fatalf("spain chat with default deny: %s", st)
	}
	// The owner's override beats the default.
	p.admin(http.MethodPatch, "/api/v1/conversations/"+spain.Conversation.String(), map[string]string{"access": "allow"}, nil)
	if st := p.conversation(spain.Conversation).Status; st != conversation.StatusAllowed {
		t.Fatalf("spain chat allowed by owner: %s", st)
	}
	if hist := p.history(spam.Conversation); len(hist) != 1 || hist[0].Status != ship.StatusHeld || hist[0].HoldReason != conversation.HoldDenied {
		t.Fatalf("a denied chat's message must stay held: %+v", hist)
	}
	// What the Spain chat sent while pending waited for the owner: allowing
	// it delivers it.
	if f := c1.read(); f.Type != crew.FrameDelivery || len(f.Delivery.Ships) != 1 || f.Delivery.Ships[0].ID != spain.ID {
		t.Fatalf("released delivery: %+v", f)
	} else {
		c1.send(crew.Frame{Type: crew.FrameAck, DeliveryID: &f.Delivery.ID})
	}
	c1.quiet(300 * time.Millisecond)
}

func (p *port) history(conv identity.ConversationID) []ship.Ship {
	p.t.Helper()
	var hist query.Paginated[ship.Ship]
	if code := p.admin(http.MethodGet, "/api/v1/conversations/"+conv.String()+"/ships", nil, &hist); code != http.StatusOK {
		p.t.Fatalf("history: %d", code)
	}
	return hist.Items
}

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}
