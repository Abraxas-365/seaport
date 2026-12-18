package docknotion

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/identity"
)

// FuzzToComments: any Markdown becomes comments Notion accepts: at most
// 100 items, each non-empty text of at most 2000 characters, links only
// to safe URLs, and comments within the length asked (but for a comment
// of one item: it is cut at 2000 characters only).
func FuzzToComments(f *testing.F) {
	f.Add("# T\n\n**b** *i* `c` [l](https://x.dev) ~~s~~\n\n- a\n  - b\n\n```\ncode\n```", 300)
	f.Add(strings.Repeat("**x** ", 400), MaxComment)
	f.Add(strings.Repeat("é", 5000), 2500)
	f.Add(strings.Repeat("😀", 3000), 2001)
	f.Add("> q\n>\n> > nested\n\n| a | b |\n|-|-|\n| 1 | 2 |", 20)
	f.Add("[a](javascript:alert(1)) <mailto:a@b.c> ![img](http://x/y.png)", 100)
	f.Add("<div>html</div>\n\n<b>x</b>", 50)
	f.Fuzz(func(t *testing.T, md string, max int) {
		if max < 1 || max > MaxComment || !utf8.ValidString(md) {
			return
		}
		for _, c := range toComments(md, max) {
			if len(c) == 0 || len(c) > maxItems {
				t.Fatalf("%d items", len(c))
			}
			n := 0
			for _, it := range c {
				if it.Type != "text" || it.Text == nil || it.Text.Content == "" {
					t.Fatalf("bad item %+v", it)
				}
				l := units(it.Text.Content)
				if l > maxContent || !utf8.ValidString(it.Text.Content) {
					t.Fatalf("item of %d characters", l)
				}
				if it.Text.Link != nil && !safeURL(it.Text.Link.URL) {
					t.Fatalf("unsafe link %q", it.Text.Link.URL)
				}
				n += l
			}
			if n > max && len(c) > 1 {
				t.Fatalf("comment of %d characters for max %d", n, max)
			}
			if _, err := json.Marshal(c); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// FuzzWebhook: any body is decoded, screened and built without panicking;
// what is built has a chat id Send accepts and stays within the message
// bounds.
func FuzzWebhook(f *testing.F) {
	f.Add([]byte(`{"type":"comment.created","workspace_id":"`+wsID+`","entity":{"id":"`+cmt+`","type":"comment"},"data":{"page_id":"`+page+`","discussion_id":"`+disc+`"},"authors":[{"id":"`+person+`","type":"person"}]}`), "@pm hi")
	f.Add([]byte(`{"verification_token":"secret_x"}`), "")
	f.Add([]byte(`{"type":"comment.created","entity":{"id":"x"}}`), "")
	f.Add([]byte(`[]`), "@")
	f.Fuzz(func(t *testing.T, body []byte, text string) {
		e, ok := decode(body)
		if !ok {
			return
		}
		w := Workspace{BotID: bot, WorkspaceID: wsID}
		n, ok := screen(e, w)
		if !ok {
			return
		}
		at, ok := build(n, comm(txt(text), userMention(bot, "@Seaport")), identity.NewDockID(), w, []agent.Member{{Name: "pm"}}, false)
		if !ok {
			return
		}
		if _, _, ok := splitChat(at.in.ChatID); !ok {
			t.Fatalf("chat %q", at.in.ChatID)
		}
		if err := at.in.Validate(); err != nil {
			t.Fatalf("inbound: %v", err)
		}
	})
}

// FuzzNotionSignature: with a fixed secret, only "sha256=<hex HMAC of the
// body>" (trimmed, hex of any case) passes.
func FuzzNotionSignature(f *testing.F) {
	const secret = "secret_fuzz"
	body := []byte(`{"type":"comment.created"}`)
	f.Add(body, sign(secret, body))
	f.Add(body, " "+sign(secret, body)+"\n")
	f.Add(body, "sha256=")
	f.Add(body, "")
	f.Fuzz(func(t *testing.T, body []byte, header string) {
		got, ok := strings.CutPrefix(strings.TrimSpace(header), "sha256=")
		want := ok && strings.ToLower(got) == strings.TrimPrefix(sign(secret, body), "sha256=")
		if got := validSignature(secret, body, header); got != want {
			t.Fatalf("header %q: got %v, want %v", header, got, want)
		}
	})
}
