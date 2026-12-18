package bootstrap_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Abraxas-365/seaport/internal/bootstrap"
	"github.com/Abraxas-365/seaport/internal/config"
	"github.com/Abraxas-365/seaport/internal/conversation"
	"github.com/Abraxas-365/seaport/internal/crew"
	"github.com/Abraxas-365/seaport/internal/dock"
	"github.com/Abraxas-365/seaport/internal/dock/adapters/docknotion"
	"github.com/Abraxas-365/seaport/internal/query"
	"github.com/Abraxas-365/seaport/internal/ship"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	ntToken = "ntn_fake_connection_token"
	ntBot   = "432889f7-b4d8-815b-93c7-00276ea7120a"
	ntAna   = "c7c11cca-1d73-471d-9b6e-bdef51470190"
	ntOther = "1edc05f6-2702-81b5-8408-00279347f034"
	ntWS    = "13950b26-c203-4f3b-b97d-93ec06319565"
	ntPage  = "0ef104cd-477e-80e1-8571-cfd10e92339a"
	ntDisc  = "9d6d26bd-2b1f-4a81-a62f-71e13cbdb99b"
	ntDisc2 = "9d6d26bd-2b1f-4a81-a62f-71e13cbdb9aa"
)

// fakeNotion plays Notion's API for one connection (bot ntBot in
// workspace "Acme"): the comments it knows are served by id, posted ones
// are kept.
type fakeNotion struct {
	t   *testing.T
	srv *httptest.Server

	mu       sync.Mutex
	calls    []string
	comments map[string]map[string]any // id → comment object
	posted   []map[string]any          // POST /v1/comments bodies
	revoked  bool
	nextID   int
}

func newFakeNotion(t *testing.T) *fakeNotion {
	f := &fakeNotion{t: t, comments: map[string]map[string]any{}, nextID: 1}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeNotion) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	w.Header().Set("Content-Type", "application/json")
	if r.Header.Get("Notion-Version") == "" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"object":"error","code":"missing_version","message":"Notion-Version header failed validation"}`))
		return
	}
	if f.revoked || r.Header.Get("Authorization") != "Bearer "+ntToken {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"object":"error","status":401,"code":"unauthorized","message":"API token is invalid."}`))
		return
	}
	write := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/users/me":
		write(map[string]any{"object": "user", "id": ntBot, "name": "Seaport", "type": "bot",
			"bot": map[string]any{"owner": map[string]any{"type": "workspace"}, "workspace_id": ntWS, "workspace_name": "Acme"}})
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/comments/"):
		c, ok := f.comments[strings.TrimPrefix(r.URL.Path, "/v1/comments/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"object":"error","code":"object_not_found","message":"Could not find comment"}`))
			return
		}
		write(c)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/comments":
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.t.Errorf("comment body: %v", err)
		}
		f.posted = append(f.posted, body)
		id := "aaaaaaaa-0000-4000-8000-" + strings.Repeat("0", 12-len(strconv.Itoa(f.nextID))) + strconv.Itoa(f.nextID)
		f.nextID++
		disc, _ := body["discussion_id"].(string)
		f.comments[id] = ntComment(id, disc, ntBot, "Seaport", body["rich_text"].([]any)...)
		write(map[string]any{"object": "comment", "id": id, "discussion_id": disc})
	case r.Method == http.MethodGet && r.URL.Path == "/v1/pages/"+ntPage:
		write(map[string]any{"object": "page", "id": ntPage, "properties": map[string]any{
			"Name": map[string]any{"id": "title", "type": "title", "title": []any{map[string]any{"type": "text", "plain_text": "Q3 roadmap"}}}}})
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"object":"error","code":"object_not_found","message":"not found"}`))
	}
}

func (f *fakeNotion) add(c map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.comments[c["id"].(string)] = c
}

func (f *fakeNotion) postedBodies() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.posted...)
}

func ntText(s string) any {
	return map[string]any{"type": "text", "text": map[string]any{"content": s}, "plain_text": s}
}

func ntMention(id, name string) any {
	return map[string]any{"type": "mention", "mention": map[string]any{"type": "user", "user": map[string]any{"object": "user", "id": id}}, "plain_text": "@" + name}
}

func ntComment(id, disc, author, name string, rt ...any) map[string]any {
	return map[string]any{"object": "comment", "id": id, "discussion_id": disc,
		"parent": map[string]any{"type": "page_id", "page_id": ntPage}, "created_time": "2026-12-15T10:00:00.000Z",
		"created_by": map[string]any{"object": "user", "id": author}, "rich_text": rt,
		"display_name": map[string]any{"type": "user", "resolved_name": name}}
}

func ntEvent(id, disc, author, authorType string) map[string]any {
	return map[string]any{"id": "ev-" + id, "type": "comment.created", "timestamp": "2026-12-15T10:00:01.000Z",
		"workspace_id": ntWS, "workspace_name": "Acme", "api_version": "2026-12-01", "attempt_number": 1,
		"authors": []any{map[string]any{"id": author, "type": authorType}},
		"entity":  map[string]any{"id": id, "type": "comment"},
		"data":    map[string]any{"page_id": ntPage, "discussion_id": disc, "parent": map[string]any{"id": ntPage, "type": "page"}}}
}

func ntID(n int) string {
	return "bbbbbbbb-0000-4000-8000-" + strings.Repeat("0", 12-len(strconv.Itoa(n))) + strconv.Itoa(n)
}

type notionInfo struct {
	Workspace *struct {
		WorkspaceID   string `json:"workspace_id"`
		WorkspaceName string `json:"workspace_name"`
		BotID         string `json:"bot_id"`
		BotName       string `json:"bot_name"`
	} `json:"workspace"`
	WebhookURL   string `json:"webhook_url"`
	Verification struct {
		State  string `json:"state"`
		Token  string `json:"token"`
		Offers int    `json:"offers"`
	} `json:"verification"`
}

// notionWebhook posts a payload, signed with secret ("" sends no signature).
func (p *port) notionWebhook(d dock.Dock, secret string, payload any) (int, map[string]any) {
	p.t.Helper()
	raw, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, p.srv.URL+"/notion/webhook/"+d.ID.String(), strings.NewReader(string(raw)))
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(raw)
		req.Header.Set("X-Notion-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// A Notion dock: linked with a connection token checked with Notion; the
// webhook's verification token is only trusted once an admin confirms it;
// signed comment events that mention the connection (a real mention) or
// an agent (@name typed) reach the team, follow-ups in a discussion it
// answers in too; the reply is a rich text comment in that discussion,
// whose own webhook is the stored reply; a refused token logs the dock
// out and unlinking forgets the connection.
func TestNotionDock(t *testing.T) {
	nt := newFakeNotion(t)
	p := startPortWith(t, func(c *config.Server) {
		c.SecretKey = "notion-test-secret-key-0123456789abcdef"
		c.NotionAPIURL = nt.srv.URL
	}, bootstrap.Options{})

	var d dock.Dock
	if code := p.admin(http.MethodPost, "/api/v1/docks", map[string]string{"channel": "notion", "name": "Docs"}, &d); code != http.StatusCreated {
		t.Fatalf("create notion dock: %d", code)
	}
	if d.Status != dock.StatusLinking {
		t.Fatalf("new notion dock is %s", d.Status)
	}
	path := "/api/v1/docks/" + d.ID.String() + "/notion"
	var info notionInfo
	if code := p.admin(http.MethodGet, path, nil, &info); code != http.StatusOK || info.Workspace != nil ||
		info.WebhookURL != p.srv.URL+"/notion/webhook/"+d.ID.String() || info.Verification.State != "none" {
		t.Fatalf("notion info: %d %+v", code, info)
	}
	api := p.apiDock("api")
	if code := p.admin(http.MethodGet, "/api/v1/docks/"+api.ID.String()+"/notion", nil, nil); code != http.StatusUnprocessableEntity {
		t.Fatalf("notion info of an api dock: %d", code)
	}
	// No connection yet: the webhook knows no such dock.
	if code, _ := p.notionWebhook(d, "", map[string]string{"verification_token": "secret_early"}); code != http.StatusNotFound {
		t.Fatalf("webhook before linking: %d", code)
	}

	// Link: a refused token and a malformed one store nothing.
	if code := p.admin(http.MethodPut, path, map[string]string{"token": "ntn_wrong"}, nil); code != http.StatusUnprocessableEntity {
		t.Fatalf("wrong token: %d", code)
	}
	if code := p.admin(http.MethodPut, path, map[string]string{"token": "ntn a b"}, nil); code != http.StatusBadRequest {
		t.Fatalf("malformed token: %d", code)
	}
	if code := p.admin(http.MethodPut, path, map[string]string{"token": ntToken}, &info); code != http.StatusOK {
		t.Fatalf("link: %d", code)
	}
	if info.Workspace == nil || info.Workspace.BotID != ntBot || info.Workspace.WorkspaceName != "Acme" || info.Verification.State != "none" {
		t.Fatalf("linked = %+v", info)
	}
	p.admin(http.MethodGet, "/api/v1/docks/"+d.ID.String(), nil, &d)
	if d.Status != dock.StatusLinked || d.Address != "Acme" {
		t.Fatalf("linked dock: %s %q", d.Status, d.Address)
	}
	if strings.Contains(fmtJSON(info), ntToken) {
		t.Fatal("notion info leaks the token")
	}

	p.assignAs(adminToken, d.ID, p.agent(testAgent).ID, true)
	p.letIn(d)
	nt.add(ntComment(ntID(1), ntDisc, ntAna, "Ana", ntMention(ntBot, "Seaport"), ntText(" summarize this page")))
	mention := ntEvent(ntID(1), ntDisc, ntAna, "person")

	// Events before the verification is confirmed are refused (Notion
	// delivers them again later).
	if code, _ := p.notionWebhook(d, "", mention); code != http.StatusUnauthorized {
		t.Fatalf("event before verifying: %d", code)
	}
	// Verification: a token anyone posts is only pending; confirming needs
	// the same value.
	const verification = "secret_notion_verification_token"
	if code, out := p.notionWebhook(d, "", map[string]string{"verification_token": "secret_attacker"}); code != http.StatusOK || out["status"] != "pending" {
		t.Fatalf("first verification request: %d %v", code, out)
	}
	if code, out := p.notionWebhook(d, "", map[string]string{"verification_token": verification}); code != http.StatusOK || out["status"] != "pending" {
		t.Fatalf("verification request: %d %v", code, out)
	}
	p.admin(http.MethodGet, path, nil, &info)
	if info.Verification.State != "pending" || info.Verification.Token != verification || info.Verification.Offers != 2 {
		t.Fatalf("pending verification: %+v", info.Verification)
	}
	if code, _ := p.notionWebhook(d, verification, mention); code != http.StatusUnauthorized {
		t.Fatalf("event signed with a pending token: %d", code)
	}
	if code := p.admin(http.MethodPost, path+"/verification", map[string]string{"verification_token": "secret_attacker"}, nil); code != http.StatusUnprocessableEntity {
		t.Fatalf("confirming another token: %d", code)
	}
	info = notionInfo{}
	if code := p.admin(http.MethodPost, path+"/verification", map[string]string{"verification_token": verification}, &info); code != http.StatusOK ||
		info.Verification.State != "verified" || info.Verification.Token != "" {
		t.Fatalf("confirm: %d %+v", code, info.Verification)
	}
	// Once verified, a new verification request changes nothing.
	if code, _ := p.notionWebhook(d, "", map[string]string{"verification_token": "secret_late"}); code != http.StatusConflict {
		t.Fatalf("verification request after verifying: %d", code)
	}
	// Verification requests are rate limited per dock (the URL is public),
	// checked before anything else.
	limited := false
	for range docknotion.VerificationsPerMinute + 2 {
		if code, _ := p.notionWebhook(d, "", map[string]string{"verification_token": "secret_spam"}); code == http.StatusTooManyRequests {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("verification requests are not rate limited")
	}
	if code, _ := p.notionWebhook(d, "wrong", mention); code != http.StatusUnauthorized {
		t.Fatalf("bad signature: %d", code)
	}

	// Not for the crew: other bots, comments calling no one, mentions of
	// someone else, other event types, other workspaces.
	nt.add(ntComment(ntID(2), ntDisc2, ntAna, "Ana", ntText("looks good")))
	nt.add(ntComment(ntID(3), ntDisc2, ntAna, "Ana", ntMention(ntOther, "Other"), ntText(" can you check?")))
	otherWS := ntEvent(ntID(1), ntDisc, ntAna, "person")
	otherWS["workspace_id"] = "8d29eccb-156c-4e80-98eb-128139610165"
	pageEvent := ntEvent(ntID(1), ntDisc, ntAna, "person")
	pageEvent["type"] = "page.content_updated"
	for _, e := range []map[string]any{ntEvent(ntID(1), ntDisc, ntOther, "bot"), ntEvent(ntID(2), ntDisc2, ntAna, "person"),
		ntEvent(ntID(3), ntDisc2, ntAna, "person"), otherWS, pageEvent} {
		if code, out := p.notionWebhook(d, verification, e); code != http.StatusOK || out["status"] != "ignored" {
			t.Fatalf("ignored event %v: %d %v", e["entity"], code, out)
		}
	}
	// A comment Notion won't show (deleted, or no access): ignored, not retried.
	if code, out := p.notionWebhook(d, verification, ntEvent(ntID(99), ntDisc, ntAna, "person")); code != http.StatusOK || out["status"] != "ignored" {
		t.Fatalf("unreadable comment: %d %v", code, out)
	}

	// 1. A mention of the connection (picked in Notion's @ menu).
	if code, out := p.notionWebhook(d, verification, mention); code != http.StatusOK || out["status"] != "received" || out["created"] != true {
		t.Fatalf("mention: %d %v", code, out)
	}
	// A redelivery is the same ship.
	if code, out := p.notionWebhook(d, verification, mention); code != http.StatusOK || out["status"] != "received" || out["created"] != false {
		t.Fatalf("redelivery: %d %v", code, out)
	}
	c := p.dialCrew(1)
	f := c.read()
	if f.Type != crew.FrameDelivery || len(f.Delivery.Ships) != 1 || f.Delivery.Ships[0].Text != "summarize this page" ||
		f.Delivery.Ships[0].ExternalID != "comment-"+ntID(1) || f.Delivery.Ships[0].SenderID != ntAna || f.Delivery.Ships[0].SenderName != "Ana" {
		t.Fatalf("delivery = %+v", f)
	}
	ack(c, f)
	var convs query.Paginated[conversation.Conversation]
	p.admin(http.MethodGet, "/api/v1/conversations?dock_id="+d.ID.String(), nil, &convs)
	if len(convs.Items) != 1 || convs.Items[0].ExternalID != ntPage+"/"+ntDisc || convs.Items[0].Title != "Q3 roadmap" ||
		convs.Items[0].Kind != conversation.KindGroup {
		t.Fatalf("conversations = %+v", convs.Items)
	}
	conv := convs.Items[0]

	// 2. An agent named as text, in another discussion: its own conversation.
	nt.add(ntComment(ntID(4), ntDisc2, ntAna, "Ana", ntText("@"+testAgent+" what is blocking Q3?")))
	if code, out := p.notionWebhook(d, verification, ntEvent(ntID(4), ntDisc2, ntAna, "person")); code != http.StatusOK || out["status"] != "received" {
		t.Fatalf("agent mention: %d %v", code, out)
	}
	f = c.read()
	if f.Type != crew.FrameDelivery || f.Delivery.Ships[0].Text != "@"+testAgent+" what is blocking Q3?" ||
		f.Delivery.Conversation.ExternalID != ntPage+"/"+ntDisc2 {
		t.Fatalf("agent mention delivery = %+v", f.Delivery)
	}
	ack(c, f)

	// A follow-up in a discussion Seaport answers in needs no mention.
	nt.add(ntComment(ntID(5), ntDisc, ntAna, "Ana", ntText("and the risks too")))
	if code, out := p.notionWebhook(d, verification, ntEvent(ntID(5), ntDisc, ntAna, "person")); code != http.StatusOK || out["status"] != "received" {
		t.Fatalf("follow-up: %d %v", code, out)
	}
	f = c.read()
	if f.Type != crew.FrameDelivery || f.Delivery.Ships[0].Text != "and the risks too" || f.Delivery.Conversation.ID != conv.ID {
		t.Fatalf("follow-up delivery = %+v", f.Delivery)
	}
	ack(c, f)

	// The reply: a rich text comment in the discussion.
	session := mcpSession(t, p, p.crewToken())
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "reply",
		Arguments: map[string]any{"conversation_id": conv.ID.String(), "text": "## Summary\n\nShip **Q3** on time:\n\n- one\n- two\n\nSee [docs](https://example.com/d)."}})
	if err != nil || res.IsError {
		t.Fatalf("reply: %v %+v", err, res)
	}
	posted := nt.postedBodies()
	if len(posted) != 1 || posted[0]["discussion_id"] != ntDisc || posted[0]["markdown"] != nil {
		t.Fatalf("posted = %v", posted)
	}
	body := fmtJSON(posted[0]["rich_text"])
	for _, want := range []string{`"content":"Summary"`, `"bold":true`, `• one\n• two`, `"url":"https://example.com/d"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("rich text lacks %s: %s", want, body)
		}
	}

	// Notion tells us about our own comments: Seaport's reply is the
	// stored message (no second one); a comment posted with the token some
	// other way is recorded as sent and wakes nobody.
	replyID := "aaaaaaaa-0000-4000-8000-000000000001"
	if code, out := p.notionWebhook(d, verification, ntEvent(replyID, ntDisc, ntBot, "bot")); code != http.StatusOK || out["status"] != "recorded" || out["created"] != false {
		t.Fatalf("echo of our reply: %d %v", code, out)
	}
	// The same echo with no authors and the id undashed: the comment's
	// created_by says it is ours, and ids match whatever their spelling.
	bare := ntEvent(strings.ReplaceAll(replyID, "-", ""), ntDisc, ntBot, "bot")
	bare["authors"] = []any{}
	if code, out := p.notionWebhook(d, verification, bare); code != http.StatusOK || out["status"] != "recorded" || out["created"] != false {
		t.Fatalf("echo of our reply without authors: %d %v", code, out)
	}
	nt.add(ntComment(ntID(6), ntDisc, ntBot, "Seaport", ntText("Posted by the agent with the API")))
	if code, out := p.notionWebhook(d, verification, ntEvent(ntID(6), ntDisc, ntBot, "bot")); code != http.StatusOK || out["status"] != "recorded" || out["created"] != true {
		t.Fatalf("agent's own comment: %d %v", code, out)
	}
	history := p.history(conv.ID)
	if len(history) != 4 { // 2 inbound, the reply, the agent's own comment
		t.Fatalf("history = %+v", history)
	}
	byID := map[string]ship.Ship{}
	for _, h := range history {
		byID[h.ExternalID] = h
	}
	if own := byID["comment-"+ntID(6)]; own.Direction != ship.DirectionOut || own.Status != ship.StatusSent || own.SenderID != ntBot {
		t.Fatalf("recorded comment = %+v", own)
	}
	var reply ship.Ship
	for _, h := range history {
		if h.Direction == ship.DirectionOut && strings.HasPrefix(h.ExternalID, "notion-") {
			reply = h
		}
	}
	if !strings.HasPrefix(reply.Text, "## Summary") {
		t.Fatalf("reply = %+v (history %+v)", reply, history)
	}
	c.quiet(300 * time.Millisecond)

	// Files are refused (nothing is posted).
	if res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "reply",
		Arguments: map[string]any{"conversation_id": conv.ID.String(), "text": "see file",
			"files": []map[string]any{{"name": "a.txt", "data": "aGVsbG8="}}}}); err == nil && !res.IsError {
		t.Fatal("a Notion dock sent a file")
	}
	if n := len(nt.postedBodies()); n != 1 {
		t.Fatalf("a refused file reply posted %d comments", n)
	}

	// A token Notion refuses logs the dock out.
	nt.mu.Lock()
	nt.revoked = true
	nt.mu.Unlock()
	if res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "reply",
		Arguments: map[string]any{"conversation_id": conv.ID.String(), "text": "anybody there?"}}); err == nil && !res.IsError {
		t.Fatal("reply with a revoked token succeeded")
	}
	p.admin(http.MethodGet, "/api/v1/docks/"+d.ID.String(), nil, &d)
	if d.Status != dock.StatusLoggedOut {
		t.Fatalf("dock with a revoked token is %s", d.Status)
	}
	nt.mu.Lock()
	nt.revoked = false
	nt.mu.Unlock()

	// Linking the same connection again keeps the verification.
	info = notionInfo{}
	if code := p.admin(http.MethodPut, path, map[string]string{"token": ntToken}, &info); code != http.StatusOK || info.Verification.State != "verified" {
		t.Fatalf("link again: %d %+v", code, info.Verification)
	}
	// Forgetting the verification takes a new subscription's token.
	info = notionInfo{}
	if code := p.admin(http.MethodDelete, path+"/verification", nil, &info); code != http.StatusOK || info.Verification.State != "none" {
		t.Fatalf("forget: %d %+v", code, info.Verification)
	}
	if code, _ := p.notionWebhook(d, verification, mention); code != http.StatusUnauthorized {
		t.Fatalf("event after forgetting: %d", code)
	}

	// Unlinking forgets the connection; Notion is not called.
	nt.mu.Lock()
	before := len(nt.calls)
	nt.mu.Unlock()
	if code := p.admin(http.MethodPost, "/api/v1/docks/"+d.ID.String()+"/unlink", nil, &d); code != http.StatusOK || d.Status != dock.StatusLoggedOut {
		t.Fatalf("unlink: %d %s", code, d.Status)
	}
	nt.mu.Lock()
	after := len(nt.calls)
	nt.mu.Unlock()
	if after != before {
		t.Fatalf("unlinking called Notion (%d calls)", after-before)
	}
	if code, _ := p.notionWebhook(d, verification, mention); code != http.StatusNotFound {
		t.Fatalf("webhook of an unlinked dock: %d", code)
	}
	info = notionInfo{}
	p.admin(http.MethodGet, path, nil, &info)
	if info.Workspace != nil {
		t.Fatalf("workspace after unlinking: %+v", info.Workspace)
	}
}
