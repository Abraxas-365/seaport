package agent

import (
	"time"

	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/identity"
)

// Takeover links (the profile's BrowserLink): a takeover's notice may
// carry a one-time link to the agent's browser, so the person told opens
// it from the chat (a phone) without signing in to Seaport. The link's
// token is 256 random bits, kept hashed, opens once before it expires
// (LinkTTL, SEAPORT_TAKEOVER_LINK_TTL) and only while the takeover is
// open. Opening it trades it for a session secret (an HttpOnly cookie)
// that reaches that takeover's browser viewer and its Listo, nothing else,
// until the takeover ends or LinkSessionTTL passes. A second open is
// refused, and the conversation the notice went to is told it was opened
// (Assistant.Opened), so a link someone else got to first doesn't pass
// unnoticed.

const (
	// LinkTTL is how long a link waits to be opened by default.
	LinkTTL = 15 * time.Minute
	// MinLinkTTL and MaxLinkTTL bound SEAPORT_TAKEOVER_LINK_TTL (a link
	// never outlives the takeover it opens).
	MinLinkTTL = time.Minute
	MaxLinkTTL = TakeoverTTL
	// LinkSessionTTL bounds the session an opened link gives (the takeover
	// ends sooner, normally: Listo or the sweep).
	LinkSessionTTL = TakeoverTTL
	// LinkBy is who ends a takeover from a link's session (the audit
	// trail's ended_by): the person has no Seaport identity.
	LinkBy = "enlace"
)

// Link is a takeover link offered to the notice: the token (the URL's
// secret), when it expires, and whether it may go to a group chat
// (LinkAlways). The zero Link offers none.
type Link struct {
	Token   string
	Expires time.Time
	Groups  bool
}

// Notice is where Assistant.Notify told a person, and whether the notice
// carried the link (the profile allows the chat's kind and the port has a
// public URL).
type Notice struct {
	Conversation identity.ConversationID
	Linked       bool
}

// LinkRecord is a takeover link as the repository keeps it (hashes only).
type LinkRecord struct {
	Organization identity.OrganizationID `db:"organization_id"`
	Agent        identity.AgentID        `db:"agent_id"`
	Host         string                  `db:"host"`
	TokenHash    string                  `db:"token_hash"`
	Expires      time.Time               `db:"expires_at"`
	OpenedAt     *time.Time              `db:"opened_at"`
}

// LinkSession is what opening a link gives: the session secret (the
// cookie's value, never stored) and the access it is good for.
type LinkSession struct {
	Secret string
	Access TakeoverAccess
}

// TakeoverAccess is what a link's session reaches: one takeover of one
// agent. GET /takeover/session answers it (no secret, no organization).
type TakeoverAccess struct {
	Organization identity.OrganizationID `json:"-"`
	Agent        identity.AgentID        `json:"agent_id"`
	AgentName    string                  `json:"agent_name"`
	// Takeover is the open takeover (host, kind, note, who asked, when).
	Takeover Takeover `json:"takeover"`
	// Expires is when the session ends at the latest.
	Expires time.Time `json:"expires_at"`
}

// ValidLinkSecret checks the shape of a link's token or a session's
// secret (base64url of 32 bytes) before it is looked up.
func ValidLinkSecret(field, s string) error {
	if len(s) != 43 {
		return errx.InvalidField(field, field+" is not a takeover link's")
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return errx.InvalidField(field, field+" is not a takeover link's")
		}
	}
	return nil
}
