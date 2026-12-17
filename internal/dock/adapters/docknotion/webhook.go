package docknotion

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/conversation"
	"github.com/Abraxas-365/seaport/internal/dock"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/ship"
	"github.com/Abraxas-365/seaport/internal/text"
)

// validSignature checks Notion's X-Notion-Signature: "sha256=" and the hex
// HMAC-SHA256 of the body with the subscription's verification token.
func validSignature(secret string, body []byte, header string) bool {
	if secret == "" {
		return false
	}
	got, ok := strings.CutPrefix(strings.TrimSpace(header), "sha256=")
	if !ok {
		return false
	}
	sig, err := hex.DecodeString(got)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(sig, mac.Sum(nil))
}

// sameSecret compares two secrets in constant time.
func sameSecret(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

// maxVerification bounds a verification token (Notion's are ~70 chars).
const maxVerification = 512

// event is a webhook request (the fields Seaport reads): an event, or the
// subscription's one-time verification request ({"verification_token"}).
type event struct {
	VerificationToken string `json:"verification_token"`

	ID          string `json:"id"`
	Type        string `json:"type"`
	Timestamp   string `json:"timestamp"`
	WorkspaceID string `json:"workspace_id"`
	Authors     []struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	} `json:"authors"`
	Entity struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	} `json:"entity"`
	Data struct {
		PageID       string `json:"page_id"`
		DiscussionID string `json:"discussion_id"`
	} `json:"data"`
}

// notionID is the shape of a Notion id (a UUID, with or without dashes):
// what goes in chat ids and API paths is checked against it.
var notionID = regexp.MustCompile(`^[0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12}$`)

func validID(s string) bool { return notionID.MatchString(s) }

// sameID compares Notion ids whatever their dashes and case.
func sameID(a, b string) bool {
	norm := func(s string) string { return strings.ToLower(strings.ReplaceAll(s, "-", "")) }
	return a != "" && norm(a) == norm(b)
}

// chatOf is a conversation's chat id: the page and the discussion,
// "<page>/<discussion>" (one conversation per comment thread).
func chatOf(page, discussion string) string { return page + "/" + discussion }

// splitChat reads a chat id chatOf made.
func splitChat(chat string) (page, discussion string, ok bool) {
	page, discussion, ok = strings.Cut(chat, "/")
	return page, discussion, ok && validID(page) && validID(discussion)
}

// notice is a comment.created event worth reading: the comment, where it
// is, and whether the dock's own connection wrote it.
type notice struct {
	comment, page, discussion string
	own                       bool
}

// screen reads an event cheaply (no call to Notion): ok=false for what
// carries no comment for the crew: other types, another workspace's
// events, other connections' comments (bots), malformed ids. The dock's
// own comments are notices with own set (recorded, waking nobody).
func screen(e event, w Workspace) (notice, bool) {
	if e.Type != "comment.created" || e.Entity.Type != "comment" || !validID(e.Entity.ID) {
		return notice{}, false
	}
	if e.WorkspaceID != "" && w.WorkspaceID != "" && !sameID(e.WorkspaceID, w.WorkspaceID) {
		return notice{}, false
	}
	n := notice{comment: e.Entity.ID, page: e.Data.PageID, discussion: e.Data.DiscussionID}
	if !validID(n.page) || !validID(n.discussion) {
		return notice{}, false
	}
	for _, a := range e.Authors {
		switch {
		case sameID(a.ID, w.BotID):
			n.own = true
		case a.Type == "bot":
			// Other connections (automations, other integrations): a
			// reply between two bots would never end.
			return notice{}, false
		}
	}
	return n, true
}

// arrival is one comment turned into a message (its ChatTitle a
// placeholder until the page's title is read).
type arrival struct {
	in ship.Inbound
	// page and discussion are where the comment is: the page names the
	// conversation, the discussion is the thread Seaport answers in.
	page, discussion string
}

// verdict is why a comment reaches the crew.
type verdict struct {
	body         string
	botMentioned bool
	agentCalled  bool
}

// called reads a comment's text and tells whether it calls the crew: a
// mention of the connection's bot (picked in Notion's @ menu) or
// "@name" of an agent of the dock's team, typed as text.
func called(c comment, botID string, team []agent.Member) verdict {
	body, bot := readText(c.RichText, botID)
	_, agentCalled := agent.Mentioned(team, body)
	return verdict{body: body, botMentioned: bot, agentCalled: agentCalled}
}

// build turns a comment into an arrival, or ok=false for one that carries
// nothing for the crew: it calls neither the connection nor an agent and
// is not a follow-up in a discussion Seaport answers in (followUp), or it
// is empty. own comments (the connection's own, posted some other way
// than a Seaport reply: an agent writing with the token) are recorded.
func build(n notice, c comment, d identity.DockID, w Workspace, team []agent.Member, followUp bool) (arrival, bool) {
	v := called(c, w.BotID, team)
	// Notion keeps any character a person pastes; Seaport stores text
	// without control characters.
	body := strings.TrimSpace(text.StripControl(v.body))
	if !n.own && !v.botMentioned && !v.agentCalled && !followUp {
		return arrival{}, false
	}
	for _, a := range c.Attachments {
		kind := a.Category
		if kind == "" {
			kind = "file"
		}
		if body != "" {
			body += "\n"
		}
		body += "[" + kind + " attached in Notion]"
	}
	if strings.TrimSpace(body) == "" {
		if !v.botMentioned || n.own {
			return arrival{}, false
		}
		body = "(mentioned you)"
	}
	page := n.page
	if c.Parent.Type == "page_id" && validID(c.Parent.PageID) {
		page = c.Parent.PageID
	}
	discussion := n.discussion
	if validID(c.DiscussionID) {
		discussion = c.DiscussionID
	}
	senderID := c.CreatedBy.ID
	if !validID(senderID) {
		senderID = "unknown"
	}
	name := strings.TrimSpace(text.StripControl(c.DisplayName.ResolvedName))
	if name == "" {
		name = senderID
	}
	chat := chatOf(page, discussion)
	in := ship.Inbound{
		Dock: d, Channel: dock.ChannelNotion,
		ChatID: chat, ChatKind: conversation.KindGroup, ChatTitle: "Notion page",
		ExternalID: "comment-" + n.comment, SenderID: senderID, SenderName: clip(name, text.MaxName),
		Text: clip(body, text.MaxMessage), SentAt: sentAt(c.CreatedTime),
		ChatHandles:   []string{chat, page},
		SenderHandles: []string{senderID},
		Addressed:     true,
		Own:           n.own,
	}
	return arrival{in: in, page: page, discussion: discussion}, true
}

// sentAt reads Notion's timestamp; now when it has none.
func sentAt(s string) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	return time.Now()
}

// decode reads a webhook body (false: not JSON).
func decode(raw []byte) (event, bool) {
	var e event
	if err := json.Unmarshal(raw, &e); err != nil {
		return event{}, false
	}
	return e, true
}

// clip cuts s to at most max runes.
func clip(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max])
}
