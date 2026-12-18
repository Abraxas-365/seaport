package docknotion

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/httpx"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/permission"
	"github.com/gofiber/fiber/v3"
)

const (
	bot     = "432889f7-b4d8-815b-93c7-00276ea7120a"
	person  = "c7c11cca-1d73-471d-9b6e-bdef51470190"
	page    = "0ef104cd-477e-80e1-8571-cfd10e92339a"
	disc    = "9d6d26bd-2b1f-4a81-a62f-71e13cbdb99b"
	cmt     = "153104cd-477e-8071-b16a-001d9a35ad84"
	wsID    = "13950b26-c203-4f3b-b97d-93ec06319565"
	otherWS = "8d29eccb-156c-4e80-98eb-128139610165"
)

func sign(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

func TestSignature(t *testing.T) {
	body := []byte(`{"type":"comment.created"}`)
	good := sign("secret_abc", body)
	for _, c := range []struct {
		name, secret, header string
		want                 bool
	}{
		{"valid", "secret_abc", good, true},
		{"spaces", "secret_abc", " " + good + " ", true},
		{"wrong secret", "secret_xyz", good, false},
		{"no prefix", "secret_abc", strings.TrimPrefix(good, "sha256="), false},
		{"sha1 prefix", "secret_abc", "sha1=" + strings.TrimPrefix(good, "sha256="), false},
		{"not hex", "secret_abc", "sha256=zz", false},
		{"empty header", "secret_abc", "", false},
		{"no secret", "", sign("", body), false},
	} {
		if got := validSignature(c.secret, body, c.header); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
	if validSignature("secret_abc", []byte(`{"type":"comment.created" }`), good) {
		t.Error("a changed body passed")
	}
}

func TestSameSecret(t *testing.T) {
	if !sameSecret("a", "a") || sameSecret("a", "b") || sameSecret("a", "") || sameSecret("ab", "a") {
		t.Fatal("sameSecret")
	}
}

func ev() event {
	var e event
	e.Type, e.WorkspaceID = "comment.created", wsID
	e.Entity.ID, e.Entity.Type = cmt, "comment"
	e.Data.PageID, e.Data.DiscussionID = page, disc
	e.Authors = append(e.Authors, struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}{person, "person"})
	return e
}

func TestScreen(t *testing.T) {
	w := Workspace{BotID: bot, WorkspaceID: wsID}
	if n, ok := screen(ev(), w); !ok || n.own || n.comment != cmt || n.page != page || n.discussion != disc {
		t.Fatalf("person's comment: %+v %v", n, ok)
	}
	own := ev()
	own.Authors[0].ID, own.Authors[0].Type = strings.ReplaceAll(strings.ToUpper(bot), "-", ""), "bot"
	if n, ok := screen(own, w); !ok || !n.own {
		t.Fatalf("own comment (id without dashes, upper case): %+v %v", n, ok)
	}
	for name, mut := range map[string]func(*event){
		"other type":        func(e *event) { e.Type = "page.created" },
		"comment.updated":   func(e *event) { e.Type = "comment.updated" },
		"entity not a cmt":  func(e *event) { e.Entity.Type = "page" },
		"bad comment id":    func(e *event) { e.Entity.ID = "../../v1/users" },
		"bad page":          func(e *event) { e.Data.PageID = "x/y" },
		"no discussion":     func(e *event) { e.Data.DiscussionID = "" },
		"other workspace":   func(e *event) { e.WorkspaceID = otherWS },
		"another bot wrote": func(e *event) { e.Authors[0].Type = "bot" },
	} {
		e := ev()
		mut(&e)
		if _, ok := screen(e, w); ok {
			t.Errorf("%s: screened in", name)
		}
	}
}

func userMention(id, name string) richText {
	m := richText{Type: "mention", PlainText: name, Mention: &mention{Type: "user"}}
	m.Mention.User = &struct {
		ID string `json:"id"`
	}{id}
	return m
}

func txt(s string) richText {
	return richText{Type: "text", PlainText: s, Text: &textContent{Content: s}}
}

func TestReadText(t *testing.T) {
	bold := txt("urgent")
	bold.Annotations = &annotations{Bold: true}
	code := txt("go test ")
	code.Annotations = &annotations{Code: true}
	linked := txt("the doc")
	linked.Href = "https://example.com/doc"
	evil := txt("click")
	evil.Href = "javascript:alert(1)"
	md, called := readText([]richText{userMention(bot, "@Seaport"), txt(" please check "), bold, txt(", run "), code,
		txt("and read "), linked, txt(" "), evil, txt(" cc "), userMention(person, "Ana")}, bot)
	if !called {
		t.Fatal("the bot's mention was not seen")
	}
	want := "please check **urgent**, run `go test` and read [the doc](https://example.com/doc) click cc @Ana"
	if md != want {
		t.Fatalf("got  %q\nwant %q", md, want)
	}
	if _, called := readText([]richText{txt("@Seaport hi")}, bot); called {
		t.Fatal("typed text is not a mention of the bot")
	}
	if _, called := readText([]richText{userMention(person, "@Ana")}, bot); called {
		t.Fatal("a person's mention called the crew")
	}
}

func comm(items ...richText) comment {
	var c comment
	c.ID, c.DiscussionID, c.CreatedTime = cmt, disc, "2026-12-15T10:00:00.000Z"
	c.Parent.Type, c.Parent.PageID = "page_id", page
	c.CreatedBy.ID = person
	c.DisplayName.ResolvedName = "Ana Pérez"
	c.RichText = items
	return c
}

func TestBuild(t *testing.T) {
	d := identity.NewDockID()
	w := Workspace{BotID: bot, WorkspaceID: wsID}
	team := []agent.Member{{Name: "pm"}}
	n := notice{comment: cmt, page: page, discussion: disc}

	// 1. The bot mentioned (Notion's @ menu).
	at, ok := build(n, comm(userMention(bot, "@Seaport"), txt(" summarize this")), d, w, team, false)
	if !ok || at.in.Text != "summarize this" || !at.in.Addressed || at.in.Own {
		t.Fatalf("bot mention: %+v %v", at.in, ok)
	}
	if at.in.ChatID != page+"/"+disc || at.in.ExternalID != "comment-"+cmt || at.in.SenderName != "Ana Pérez" ||
		at.in.SenderID != person || at.discussion != disc || at.page != page || at.in.SentAt.Year() != 2026 {
		t.Fatalf("bot mention fields: %+v", at)
	}
	// A bare mention still reaches the crew.
	if at, ok := build(n, comm(userMention(bot, "@Seaport")), d, w, team, false); !ok || at.in.Text != "(mentioned you)" {
		t.Fatalf("bare mention: %+v %v", at.in, ok)
	}
	// 2. An agent named as text.
	if at, ok := build(n, comm(txt("@PM can you look?")), d, w, team, false); !ok || at.in.Text != "@PM can you look?" {
		t.Fatalf("agent called: %+v %v", at.in, ok)
	}
	// Neither: ignored, unless it follows up a discussion Seaport answers in.
	if _, ok := build(n, comm(txt("looks good to me")), d, w, team, false); ok {
		t.Fatal("an uncalled comment reached the crew")
	}
	if _, ok := build(n, comm(txt("email pm@x.com")), d, w, team, false); ok {
		t.Fatal("an address called the agent")
	}
	if at, ok := build(n, comm(txt("and the other one?")), d, w, team, true); !ok || at.in.Text != "and the other one?" {
		t.Fatalf("follow-up: %+v %v", at.in, ok)
	}
	if _, ok := build(n, comm(), d, w, team, true); ok {
		t.Fatal("an empty follow-up reached the crew")
	}
	// Attachments are named.
	c := comm(txt("@pm see"))
	c.Attachments = append(c.Attachments, struct {
		Category string `json:"category"`
	}{"image"})
	if at, _ := build(n, c, d, w, team, false); at.in.Text != "@pm see\n[image attached in Notion]" {
		t.Fatalf("attachment: %q", at.in.Text)
	}
	// The connection's own comment: recorded, whatever it says.
	n.own = true
	c = comm(txt("done"))
	c.CreatedBy.ID = bot
	if at, ok := build(n, c, d, w, team, false); !ok || !at.in.Own || at.in.SenderID != bot {
		t.Fatalf("own: %+v %v", at.in, ok)
	}
	// Own by the comment's created_by alone (the event named no author):
	// the connection's reply that names an agent wakes nobody.
	n.own = false
	c = comm(txt("@pm done"))
	c.CreatedBy.ID = strings.ToUpper(strings.ReplaceAll(bot, "-", ""))
	if at, ok := build(n, c, d, w, team, false); !ok || !at.in.Own || at.in.SenderID != bot {
		t.Fatalf("own by created_by: %+v %v", at.in, ok)
	}
	// Another bot's comment the event didn't flag: dropped.
	c = comm(txt("@pm hi"))
	c.CreatedBy.ID, c.CreatedBy.Type = otherWS, "bot"
	if _, ok := build(n, c, d, w, team, false); ok {
		t.Fatal("another bot's comment reached the crew")
	}
	// A person named like an agent, picked from the @ menu, calls nobody.
	if _, ok := build(n, comm(userMention(person, "@pm"), txt(" is on holiday")), d, w, team, false); ok {
		t.Fatal("a user mention called the agent")
	}
	// Ids are stored in one spelling whatever Notion's (dashes, case).
	c = comm(txt("@pm hi"))
	c.Parent.PageID = strings.ToUpper(strings.ReplaceAll(page, "-", ""))
	c.DiscussionID = strings.ReplaceAll(disc, "-", "")
	if at, _ := build(n, c, d, w, team, false); at.in.ChatID != page+"/"+disc || at.discussion != disc || at.page != page {
		t.Fatalf("undashed ids: %q %q %q", at.in.ChatID, at.page, at.discussion)
	}
	// No created_by: the event's author is the sender; none at all is dropped.
	c = comm(txt("@pm hi"))
	c.CreatedBy.ID = ""
	if _, ok := build(n, c, d, w, team, false); ok {
		t.Fatal("a comment with no sender reached the crew")
	}
	n.authors = []string{person}
	if at, ok := build(n, c, d, w, team, false); !ok || at.in.SenderID != person || at.in.SenderName != "Ana Pérez" {
		t.Fatalf("sender from the event: %+v %v", at.in, ok)
	}
	n.authors = nil
	// A comment on a block names its page from the event.
	n.own = false
	c = comm(txt("@pm hi"))
	c.Parent.Type, c.Parent.PageID = "block_id", ""
	if at, _ := build(n, c, d, w, team, false); at.in.ChatID != page+"/"+disc {
		t.Fatalf("block comment chat: %q", at.in.ChatID)
	}
}

func TestCanonical(t *testing.T) {
	up := strings.ToUpper(strings.ReplaceAll(page, "-", ""))
	if canonical(up) != page || canonical(page) != page || canonical("x/y") != "x/y" {
		t.Fatalf("canonical: %q %q", canonical(up), canonical("x/y"))
	}
	if !sameID(up, page) || sameID("", "") || sameID(page, "") || sameID("x", "x") {
		t.Fatal("sameID")
	}
	if chatOf(up, strings.ReplaceAll(disc, "-", "")) != page+"/"+disc {
		t.Fatal("chatOf")
	}
}

func TestSplitChat(t *testing.T) {
	if p, d, ok := splitChat(page + "/" + disc); !ok || p != page || d != disc {
		t.Fatal("valid chat")
	}
	for _, bad := range []string{page, page + "/", "/" + disc, page + "/../x", "a/b", page + "/" + disc + "/x"} {
		if _, _, ok := splitChat(bad); ok {
			t.Errorf("%q split", bad)
		}
	}
}

// joined is a comment's text as Notion shows it.
func joined(items []richText) string {
	var b strings.Builder
	for _, it := range items {
		b.WriteString(it.Text.Content)
	}
	return b.String()
}

func TestToComments(t *testing.T) {
	md := "# Plan\n\nRun **go test** and *read* [docs](https://go.dev) or ~~not~~.\n\n" +
		"- one\n- two\n  1. nested\n\n```go\nfmt.Println(1)\n```\n\n> quoted\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n---\n\nlink <https://x.dev> [bad](javascript:x)"
	out := toComments(md, MaxComment)
	if len(out) != 1 {
		t.Fatalf("%d comments", len(out))
	}
	got := joined(out[0])
	want := "Plan\n\nRun go test and read docs or not.\n\n• one\n• two\n    1. nested\n\nfmt.Println(1)\n\n│ quoted\n\na | b\n1 | 2\n\n———\n\nlink https://x.dev bad"
	if got != want {
		t.Fatalf("text\ngot  %q\nwant %q", got, want)
	}
	find := func(s string) richText {
		for _, it := range out[0] {
			if it.Text.Content == s {
				return it
			}
		}
		t.Fatalf("no item %q in %+v", s, out[0])
		return richText{}
	}
	if a := find("Plan").Annotations; a == nil || !a.Bold {
		t.Error("heading not bold")
	}
	if a := find("go test").Annotations; a == nil || !a.Bold {
		t.Error("bold lost")
	}
	if a := find("read").Annotations; a == nil || !a.Italic {
		t.Error("italic lost")
	}
	if a := find("not").Annotations; a == nil || !a.Strikethrough {
		t.Error("strike lost")
	}
	if it := find("docs"); it.Text.Link == nil || it.Text.Link.URL != "https://go.dev" {
		t.Error("link lost")
	}
	if it := find("https://x.dev"); it.Text.Link == nil {
		t.Error("autolink lost")
	}
	for _, it := range out[0] {
		if it.Text.Link != nil && !strings.HasPrefix(it.Text.Link.URL, "https://") {
			t.Errorf("a non-https link went out: %q", it.Text.Link.URL)
		}
	}
	if a := find("fmt.Println(1)").Annotations; a == nil || !a.Code {
		t.Error("code block not code")
	}
	if toComments("  \n\n ", MaxComment) != nil {
		t.Error("blank text made a comment")
	}
}

func TestToCommentsLimits(t *testing.T) {
	// One paragraph past an item's 2000 characters: several items.
	long := strings.Repeat("é", 4500)
	out := toComments(long, MaxComment)
	if len(out) != 1 || len(out[0]) != 3 || joined(out[0]) != long {
		t.Fatalf("long paragraph: %d comments", len(out))
	}
	// Emoji are two UTF-16 units: an item holds 1000 of them, never a
	// half surrogate pair.
	emoji := strings.Repeat("😀", 2500)
	out = toComments(emoji, MaxComment)
	if len(out) != 1 || len(out[0]) != 3 || joined(out[0]) != emoji || units(out[0][0].Text.Content) != maxContent {
		t.Fatalf("emoji: %d comments", len(out))
	}
	check(t, out[0])
	if got := prefixUnits("a😀b", 2); got != "a" {
		t.Errorf("prefix cut a pair: %q", got)
	}
	// Many paragraphs: split between them, every comment within bounds.
	var paras []string
	for i := range 40 {
		paras = append(paras, strings.Repeat(string(rune('a'+i%26)), 900))
	}
	out = toComments(strings.Join(paras, "\n\n"), 5000)
	if len(out) < 7 {
		t.Fatalf("%d comments", len(out))
	}
	var all []string
	for _, c := range out {
		if n := length(c); n > 5000 {
			t.Errorf("comment of %d characters", n)
		}
		check(t, c)
		all = append(all, joined(c))
	}
	if strings.Join(all, "\n\n") != strings.Join(paras, "\n\n") {
		t.Error("text lost in the split")
	}
	// Many styled words: at most 100 items a comment.
	var words []string
	for i := range 300 {
		if i%2 == 0 {
			words = append(words, "**b**")
		} else {
			words = append(words, "x")
		}
	}
	for _, c := range toComments(strings.Join(words, " "), MaxComment) {
		check(t, c)
	}
}

// check holds a comment to Notion's request limits.
func check(t *testing.T, c []richText) {
	t.Helper()
	if len(c) == 0 || len(c) > maxItems {
		t.Errorf("%d items", len(c))
	}
	for _, it := range c {
		if it.Type != "text" || it.Text == nil || it.Text.Content == "" || units(it.Text.Content) > maxContent ||
			!utf8.ValidString(it.Text.Content) {
			t.Errorf("bad item %+v", it)
		}
		if it.Text.Link != nil && !safeURL(it.Text.Link.URL) {
			t.Errorf("bad link %q", it.Text.Link.URL)
		}
	}
	if _, err := json.Marshal(c); err != nil {
		t.Error(err)
	}
}

// fakeNotion answers the four endpoints the client calls.
func fakeNotion(t *testing.T, limited, overloaded, busy *atomic.Int32) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Notion-Version") != APIVersion {
			t.Errorf("Notion-Version %q", r.Header.Get("Notion-Version"))
		}
		if r.Header.Get("Authorization") != "Bearer ntn_good" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"object":"error","status":401,"code":"unauthorized","message":"API token is invalid."}`))
			return
		}
		if overloaded != nil && overloaded.Add(-1) >= 0 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"object":"error","code":"service_unavailable","message":"busy"}`))
			return
		}
		if busy != nil && busy.Add(-1) >= 0 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(529)
			_, _ = w.Write([]byte(`{"object":"error","code":"service_overload","message":"overloaded"}`))
			return
		}
		if limited != nil && limited.Add(-1) >= 0 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"object":"error","code":"rate_limited","message":"slow down"}`))
			return
		}
		switch {
		case r.URL.Path == "/v1/users/me":
			_, _ = w.Write([]byte(`{"object":"user","id":"` + bot + `","name":"Seaport","type":"bot","bot":{"workspace_id":"` + wsID + `","workspace_name":"Acme","new_field":1}}`))
		case r.URL.Path == "/v1/comments/"+cmt:
			_, _ = w.Write([]byte(`{"object":"comment","id":"` + cmt + `","discussion_id":"` + disc + `","parent":{"type":"page_id","page_id":"` + page + `"},"created_by":{"object":"user","id":"` + person + `"},"rich_text":[{"type":"mention","mention":{"type":"user","user":{"object":"user","id":"` + bot + `"}},"plain_text":"@Seaport"},{"type":"text","text":{"content":" hi"},"plain_text":" hi"}],"display_name":{"type":"user","resolved_name":"Ana"}}`))
		case r.URL.Path == "/v1/comments/"+disc:
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"object":"error","code":"restricted_resource","message":"Insufficient permissions"}`))
		case r.URL.Path == "/v1/comments" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["discussion_id"] != disc || body["rich_text"] == nil || body["markdown"] != nil {
				t.Errorf("comment body %v", body)
			}
			_, _ = w.Write([]byte(`{"object":"comment","id":"` + cmt + `"}`))
		case r.URL.Path == "/v1/pages/"+page && r.URL.Query().Get("filter_properties") == "title":
			_, _ = w.Write([]byte(`{"object":"page","properties":{"Status":{"type":"select"},"Name":{"type":"title","title":[{"plain_text":"Q3 "},{"plain_text":"plan"}]}}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestClient(t *testing.T) {
	ctx := context.Background()
	var limited, overloaded, busy atomic.Int32
	srv := fakeNotion(t, &limited, &overloaded, &busy)
	c := newClient(srv.URL)
	var slept []time.Duration
	c.sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }

	me, err := c.me(ctx, "ntn_good")
	if err != nil || me.BotID != bot || me.BotName != "Seaport" || me.WorkspaceID != wsID || me.WorkspaceName != "Acme" {
		t.Fatalf("me: %+v %v", me, err)
	}
	if _, err := c.me(ctx, "ntn_bad"); !refusedCredentials(err) {
		t.Fatalf("bad token: %v", err)
	}
	cm, err := c.comment(ctx, "ntn_good", cmt)
	if err != nil {
		t.Fatal(err)
	}
	if body, called := readText(cm.RichText, bot); !called || body != "hi" || cm.DisplayName.ResolvedName != "Ana" {
		t.Fatalf("comment: %+v", cm)
	}
	if _, err := c.comment(ctx, "ntn_good", disc); !forbidden(err) || refusedCredentials(err) {
		t.Fatalf("forbidden: %v", err)
	}
	if title, err := c.pageTitle(ctx, "ntn_good", page); err != nil || title != "Q3 plan" {
		t.Fatalf("title %q %v", title, err)
	}
	// Rate limited twice: retried after Retry-After.
	limited.Store(2)
	if id, err := c.reply(ctx, "ntn_good", disc, toComments("hi", MaxComment)[0]); err != nil || id != cmt {
		t.Fatalf("reply: %q %v", id, err)
	}
	if len(slept) != 2 || slept[0] != time.Second {
		t.Fatalf("slept %v", slept)
	}
	// An overloaded Notion may have posted the comment: a POST is not
	// retried after a 503 (a GET is).
	overloaded.Store(1)
	slept = nil
	if _, err := c.reply(ctx, "ntn_good", disc, toComments("hi", MaxComment)[0]); err == nil || len(slept) != 0 {
		t.Fatalf("POST after a 503: %v (slept %v)", err, slept)
	}
	overloaded.Store(1)
	if title, err := c.pageTitle(ctx, "ntn_good", page); err != nil || title != "Q3 plan" || len(slept) != 1 {
		t.Fatalf("GET after a 503: %q %v (slept %v)", title, err, slept)
	}
	// A 529 (service_overload) never took the request: a POST is retried.
	busy.Store(1)
	slept = nil
	if id, err := c.reply(ctx, "ntn_good", disc, toComments("hi", MaxComment)[0]); err != nil || id != cmt || len(slept) != 1 {
		t.Fatalf("POST after a 529: %q %v (slept %v)", id, err, slept)
	}
	// Past the retries: the 429 is the error.
	limited.Store(5)
	if _, err := c.reply(ctx, "ntn_good", disc, toComments("hi", MaxComment)[0]); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("still limited: %v", err)
	}
}

func TestRetryAfter(t *testing.T) {
	for in, want := range map[string]time.Duration{"": time.Second, "x": time.Second, "0": time.Second, "3": 3 * time.Second, "600": maxWait} {
		if got := retryAfter(in); got != want {
			t.Errorf("%q: %v", in, got)
		}
	}
}

func TestReachable(t *testing.T) {
	for u, want := range map[string]bool{"https://port.example.com": true, "http://port.example.com": false,
		"https://localhost:8080": false, "https://127.0.0.1": false, "": false} {
		if reachable(u) != want {
			t.Errorf("%q", u)
		}
	}
}

// TestPendingTokenNeedsWrite: the pending verification token becomes the
// signing key once confirmed, so only callers who may confirm it see it.
func TestPendingTokenNeedsWrite(t *testing.T) {
	h := &Handler{g: &Gateway{cfg: Config{PublicURL: "https://port.example.com"}}}
	at := time.Now()
	w := Workspace{Dock: identity.NewDockID(), VerificationAt: &at, VerificationOffers: 3, verification: "secret_pending"}
	for perms, want := range map[string]string{permission.DocksRead: "", permission.DocksRead + "," + permission.DocksWrite: "secret_pending"} {
		app := fiber.New()
		app.Get("/", func(c fiber.Ctx) error {
			httpx.SetPrincipal(c, httpx.Principal{Organization: identity.MustParseOrganizationID("00000000-0000-4000-8000-000000000001"),
				Role: httpx.RoleAdmin, Permissions: strings.Split(perms, ",")})
			return c.JSON(h.of(c, w))
		})
		res, err := app.Test(httptest.NewRequest(http.MethodGet, "/", nil))
		if err != nil {
			t.Fatal(err)
		}
		var info Info
		if err := json.NewDecoder(res.Body).Decode(&info); err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if v := info.Verification; v.State != VerificationPending || v.Token != want || v.Offers != 3 {
			t.Errorf("%s: %+v", perms, v)
		}
	}
}
