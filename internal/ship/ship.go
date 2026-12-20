package ship

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/conversation"
	"github.com/Abraxas-365/seaport/internal/dock"
	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/text"
)

// Direction says whether a ship arrived at the port or left it.
type Direction string

const (
	DirectionIn  Direction = "in"
	DirectionOut Direction = "out"
)

// Status is where a ship is in its journey.
//
//	inbound:  held (customs) | queued → claimed → handled
//	outbound: pending → sent | failed
type Status string

const (
	StatusHeld    Status = "held"
	StatusQueued  Status = "queued"
	StatusClaimed Status = "claimed"
	StatusHandled Status = "handled"
	StatusPending Status = "pending"
	StatusSent    Status = "sent"
	StatusFailed  Status = "failed"
)

// Router picks the agent of a dock's team an inbound ship is for, given
// the agent the conversation's last routed ship went to (agent.Route
// bound to the message); a hold reason when nobody takes it.
type Router func(team []agent.Member, previous identity.AgentID) (identity.AgentID, string)

const (
	// MaxSenderID bounds a channel's sender identifier.
	MaxSenderID = 256
	// MaxHistory is the most ships History returns per page.
	MaxHistory = 100
	// ReleaseWindow: allowing a chat delivers what it sent while pending
	// in this window, and assigning an agent to a dock what it held for
	// routing (older messages stay held: answering them late would
	// surprise more than help; the agent can read them with history).
	ReleaseWindow = 24 * time.Hour
	// MaxRelease bounds the ships one release delivers per conversation
	// (the newest).
	MaxRelease = 50
	// MaxRerouteChats bounds the conversations one assignment releases
	// (those with the newest held ships).
	MaxRerouteChats = 50
	// MirrorWithin bounds the opening of a dock's mirror when a message
	// arrives (a post to another channel): past it the message is stored
	// without one.
	MirrorWithin = 30 * time.Second
	// MaxEarlier bounds Delivery.Earlier (the thread's newest messages).
	MaxEarlier = 30
	// MaxEarlierShip is the most characters of one message in
	// Delivery.Earlier (longer ones are cut, ending in "…").
	MaxEarlierShip = 2000
	// MaxEarlierText bounds the characters of Delivery.Earlier together
	// (the oldest are left out first).
	MaxEarlierText = 24000
)

// EarlierHolds are the hold reasons of the held messages a delivery shows
// as context (Delivery.Earlier): group chatter that didn't call the agent,
// messages from before the chat was allowed or while no agent was on the
// dock. A denied sender's or chat's messages stay out.
var EarlierHolds = []string{conversation.HoldNotMentioned, conversation.HoldPending,
	agent.HoldNoAgent, agent.HoldNotCalled, agent.HoldAgentGone}

// Release says which held ships of a conversation Repository.ReleaseHeld
// routes again: held with one of Reasons since Since; with Fresh, only
// those newer than the thread's last routed or outbound message (what the
// chat already moved past stays held, and the thread keeps its order).
type Release struct {
	Reasons []string
	Since   time.Time
	Fresh   bool
}

// Ship is one message, inbound or outbound.
type Ship struct {
	ID           identity.ShipID         `db:"id" json:"id"`
	Organization identity.OrganizationID `db:"organization_id" json:"-"`
	Conversation identity.ConversationID `db:"conversation_id" json:"conversation_id"`
	Direction    Direction               `db:"direction" json:"direction"`
	ExternalID   string                  `db:"external_id" json:"external_id"`
	SenderID     string                  `db:"sender_id" json:"sender_id"`
	SenderName   string                  `db:"sender_name" json:"sender_name"`
	Text         string                  `db:"text" json:"text"`
	Status       Status                  `db:"status" json:"status"`
	// Agent: inbound, the agent it is (or was) for; outbound, the agent
	// that sent it (nil: sent by a person).
	Agent *identity.AgentID `db:"agent_id" json:"agent_id,omitempty"`
	// HoldReason says why a held ship was held (customs or routing).
	HoldReason string `db:"hold_reason" json:"hold_reason,omitempty"`
	// Delivery: inbound, the delivery that holds (or handled) it;
	// outbound, the delivery its agent was working when it sent it (nil:
	// sent outside a delivery, or by a person).
	Delivery     *identity.DeliveryID `db:"delivery_id" json:"delivery_id,omitempty"`
	ClaimedUntil *time.Time           `db:"claimed_until" json:"-"`
	// Attempts counts the deliveries an inbound ship was handed to an
	// agent in (a dropped connection or a failed turn gives it back; ships
	// that joined a delivery but never reached the agent don't count).
	Attempts  int       `db:"attempts" json:"attempts,omitempty"`
	Error     string    `db:"error" json:"error,omitempty"`
	SentAt    time.Time `db:"sent_at" json:"sent_at"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
	// Attachments: the files that came with it, in order (metadata only).
	Attachments []Attachment `db:"-" json:"attachments,omitempty"`
	// Mirrored: Receive opened the dock's mirror for this message (never
	// stored nor sent; only the result of that call).
	Mirrored bool `db:"-" json:"-"`
}

// Summary is the inbox preview of one conversation's ships.
type Summary struct {
	Last *Ship `json:"last_ship"`
	// Held: inbound ships customs kept (never delivered).
	Held   int `json:"held"`
	Queued int `json:"queued"`
	// InFlight: a delivery of this conversation is open (agent working).
	InFlight bool `json:"in_flight"`
}

// InboxItem is a conversation with its preview.
type InboxItem struct {
	conversation.Conversation
	Summary
}

// Inbound is a message that arrived at a dock.
type Inbound struct {
	Dock       identity.DockID
	Channel    dock.Channel
	ChatID     string
	ChatKind   conversation.Kind
	ChatTitle  string
	ExternalID string
	SenderID   string
	SenderName string
	Text       string
	SentAt     time.Time
	// ChatHandles / SenderHandles are the identities customs rules match
	// (see conversation/customs.go); ChatID is always a chat handle.
	ChatHandles   []string
	SenderHandles []string
	// Addressed: the message mentions the account or replies to it
	// (groups in mentions mode only wake the crew then).
	Addressed bool
	// Media: files that came with the message (images, documents),
	// downloaded at arrival; Text is then the caption (may be empty).
	Media []Media
	// Own: the dock's own account sent it, not through Seaport (an agent
	// commenting with gh as the GitHub App): it is recorded as an
	// outbound ship already sent, wakes nobody and carries no media. Its
	// ExternalID matches the outbound ship Seaport stored when it was
	// Seaport's own send, so that echo is a duplicate.
	Own bool
}

func (in Inbound) Validate() error {
	if err := in.Arrival().Validate(); err != nil {
		return err
	}
	if err := text.Required("external_id", in.ExternalID, conversation.MaxExternalID); err != nil {
		return err
	}
	if err := text.Optional("sender_id", in.SenderID, MaxSenderID); err != nil {
		return err
	}
	if err := text.Optional("sender_name", in.SenderName, text.MaxName); err != nil {
		return err
	}
	// Media may come without a caption.
	if len(in.Media) > 0 {
		if err := text.Optional("text", in.Text, text.MaxMessage); err != nil {
			return err
		}
	} else if err := text.Required("text", in.Text, text.MaxMessage); err != nil {
		return err
	}
	if in.Own && len(in.Media) > 0 {
		return errx.InvalidField("media", "the dock's own messages carry no media")
	}
	if len(in.Media) > MaxAttachments {
		return errx.InvalidField("media", "too many attachments (max "+strconv.Itoa(MaxAttachments)+")")
	}
	for _, m := range in.Media {
		if err := m.Validate(); err != nil {
			return err
		}
	}
	if in.SentAt.IsZero() {
		return errx.InvalidField("sent_at", "sent_at is required")
	}
	return nil
}

// Conversation returns the conversation the inbound ship belongs to.
// Arrival is what customs needs to know about this message.
func (in Inbound) Arrival() conversation.Arrive {
	senders := in.SenderHandles
	if len(senders) == 0 && in.SenderID != "" {
		senders = []string{in.SenderID}
	}
	return conversation.Arrive{
		Chat: conversation.Ensure{Dock: in.Dock, Channel: in.Channel, ExternalID: in.ChatID,
			Kind: in.ChatKind, Title: in.ChatTitle, Handles: in.ChatHandles},
		Senders: senders, Addressed: in.Addressed,
	}
}

// Outbound is a reply the crew sends to a conversation.
type Outbound struct {
	Conversation identity.ConversationID
	// Text may be empty when the reply carries files.
	Text string
	// Agent is the agent replying (nil: a person, from the admin).
	Agent *identity.AgentID
	// Files go with the reply: kept (sealed) as its attachments and sent
	// the channel's way (GitHub: committed and linked; WhatsApp: image or
	// document messages; api: read from the API).
	Files []File
	// Conceal is a secret in Text (a takeover link's token) the channel
	// gets but the stored ship doesn't: it is kept, published and read
	// back (history, the agent's tools) as ConcealedMark. Not on an api
	// dock, whose app reads its messages from the API.
	Conceal string
}

// ConcealedMark stands for an Outbound's Conceal in the stored ship.
const ConcealedMark = "…"

func (o Outbound) Validate() error {
	if o.Conversation.IsZero() {
		return errx.InvalidField("conversation_id", "conversation_id is required")
	}
	if o.Conceal != "" && !strings.Contains(o.Text, o.Conceal) {
		return errx.InvalidField("conceal", "what to conceal must be in the text")
	}
	if len(o.Files) > 0 {
		if err := ValidateFiles(o.Files); err != nil {
			return err
		}
		return text.Optional("text", o.Text, text.MaxMessage)
	}
	return text.Required("text", o.Text, text.MaxMessage)
}

// Open is a new conversation the crew opens at a destination of a dock
// (dock.Destination): the first message goes out there, the conversation
// the channel made is stored allowed and, when ThreadOf is set, linked to
// that conversation's thread. The owner named the place; the agent picks
// it by name.
type Open struct {
	Dock        identity.DockID
	Destination string
	Text        string
	// Agent is the agent opening (nil: a person, from the admin).
	Agent *identity.AgentID
	Files []File
	// ThreadOf is a door of the thread the new conversation joins (zero:
	// a thread of its own).
	ThreadOf identity.ConversationID
}

func (o Open) Validate() error {
	if o.Dock.IsZero() {
		return errx.InvalidField("dock_id", "dock_id is required")
	}
	if err := dock.ValidDestinationName(o.Destination); err != nil {
		return errx.InvalidField("destination", "destination must be a destination name of the dock")
	}
	if len(o.Files) > 0 {
		if err := ValidateFiles(o.Files); err != nil {
			return err
		}
		return text.Optional("text", o.Text, text.MaxMessage)
	}
	return text.Required("text", o.Text, text.MaxMessage)
}

// Delivery is a batch of queued ships of one conversation handed to a crew
// member. Its ID is the claim token.
type Delivery struct {
	ID identity.DeliveryID `json:"id"`
	// Conversation is the door the oldest ship arrived at.
	Conversation conversation.Conversation `json:"conversation"`
	// Thread lists the doors of the conversation's thread, oldest first
	// (the conversation itself included; one door when linked to none).
	// Ships of any door may be in the delivery; each names its own.
	Thread []conversation.Conversation `json:"thread,omitempty"`
	// ReadOnly names the doors (of Thread, or Conversation itself) whose
	// dock takes no replies: the channel only triggers, or the owner
	// turned replies off. A reply there is refused; the agent answers on
	// another door or stays silent.
	ReadOnly []identity.ConversationID `json:"read_only,omitempty"`
	// NoHistory names the doors whose dock keeps earlier messages from
	// agents (dock.Tools.History off): history there is refused. Files of
	// a dock that keeps them from agents come Withheld in Ships.
	NoHistory []identity.ConversationID `json:"no_history,omitempty"`
	// Approvals are the agent's approvals of the thread that are still
	// pending, and those answered by a ship of this delivery (see
	// approval.go).
	Approvals []Approval `json:"approvals,omitempty"`
	Ships     []Ship     `json:"ships"`
	// Earlier are the thread's newest other messages, oldest first (at
	// most MaxEarlier, MaxEarlierText; a person's reply sent while the
	// agent was away may be newer than Ships): handled or held inbound
	// ones and sent outbound ones, of the doors with history only, so a
	// session that never saw part of the thread (another slot worked it,
	// a resume failed, people replied from the web) can catch up. Only on
	// a claim; a steer's session is already working the thread.
	Earlier []Ship `json:"earlier,omitempty"`
}

// Retried: some ship of the delivery was handed to an agent before, in a
// turn that didn't finish (the connection dropped or the turn failed).
func (d Delivery) Retried() bool {
	return slices.ContainsFunc(d.Ships, func(s Ship) bool { return s.Attempts > 1 })
}

// CanReply: the crew may answer on this door of the delivery.
func (d Delivery) CanReply(door identity.ConversationID) bool {
	for _, id := range d.ReadOnly {
		if id == door {
			return false
		}
	}
	return true
}

// HasHistory: the agent may read earlier messages of this door.
func (d Delivery) HasHistory(door identity.ConversationID) bool {
	return !slices.Contains(d.NoHistory, door)
}

// Claim asks for the next delivery of an agent: a conversation whose
// oldest queued ship is routed to it.
type Claim struct {
	Agent identity.AgentID
	// Owner names the claimer (logs, debugging).
	Owner string
	// Session is the claiming connection; ReleaseSession puts back what it
	// holds once it is gone.
	Session string
	Lease   time.Duration
}

func (c Claim) Validate() error {
	if c.Agent.IsZero() {
		return errx.InvalidField("agent_id", "agent_id is required")
	}
	if c.Lease < time.Second {
		return errx.InvalidField("lease", "lease must be at least one second")
	}
	if err := text.Required("session", c.Session, text.MaxName); err != nil {
		return err
	}
	return text.Optional("owner", c.Owner, text.MaxName)
}

// Join asks for the ships queued in a delivery's conversation after it was
// claimed, so a crew member still working on it can take them mid-turn
// (steering) instead of in a later delivery.
type Join struct {
	Delivery identity.DeliveryID
	Lease    time.Duration
}

func (j Join) Validate() error {
	if j.Delivery.IsZero() {
		return errx.InvalidField("delivery_id", "delivery_id is required")
	}
	if j.Lease < time.Second {
		return errx.InvalidField("lease", "lease must be at least one second")
	}
	return nil
}

// MaxAckShips bounds the ships one ack names.
const MaxAckShips = 10_000

// Ack closes a delivery: Ships are the ships the crew actually worked on
// (handled); any other ship still claimed by the delivery — joined after the
// agent's turn ended — goes back to the queue.
type Ack struct {
	Delivery identity.DeliveryID
	Ships    []identity.ShipID
}

func (a Ack) Validate() error {
	if a.Delivery.IsZero() {
		return errx.InvalidField("delivery_id", "delivery_id is required")
	}
	if len(a.Ships) == 0 || len(a.Ships) > MaxAckShips {
		return errx.InvalidField("ship_ids", "ship_ids must name the handled ships (1 to 10000)")
	}
	for _, id := range a.Ships {
		if id.IsZero() {
			return errx.InvalidField("ship_ids", "ship_ids must not contain empty ids")
		}
	}
	return nil
}

// Limits cap outbound messages (WhatsApp bans numbers that send in bursts
// or to many fresh chats; a hosted port also caps each organization).
// Zero disables a limit.
type Limits struct {
	// PerMinute and PerHour count all of a dock's outbound messages.
	PerMinute int
	PerHour   int
	// ConversationPerMinute caps one chat (a looping agent).
	ConversationPerMinute int
	// OrganizationPerHour counts the organization's outbound messages
	// across all its docks.
	OrganizationPerHour int
}

// DefaultLimits are conservative for a personal WhatsApp number.
var DefaultLimits = Limits{PerMinute: 20, PerHour: 300, ConversationPerMinute: 8, OrganizationPerHour: 1000}

// OutboundCounts are the outbound messages already sent (or being sent)
// in each window, for one dock, one conversation and the organization.
type OutboundCounts struct {
	DockLastMinute         int
	DockLastHour           int
	ConversationLastMinute int
	OrganizationLastHour   int
	// Oldest* are when the oldest message inside each window went out:
	// the window frees a slot at Oldest + window.
	OldestDockMinute         time.Time
	OldestDockHour           time.Time
	OldestConversationMinute time.Time
	OldestOrganizationHour   time.Time
	// At is when the counts were taken, on the same clock as Oldest*.
	At time.Time
}

// Check refuses one more message when a window is full, saying when to
// retry: the longest wait among the full windows (after a limit is
// lowered below the current count it may take more than one retry).
func (l Limits) Check(c OutboundCounts) error {
	type window struct {
		limit, used int
		oldest      time.Time
		span        time.Duration
		what        string
	}
	worst, what := 0, ""
	for _, w := range []window{
		{l.ConversationPerMinute, c.ConversationLastMinute, c.OldestConversationMinute, time.Minute, "this conversation (per minute)"},
		{l.PerMinute, c.DockLastMinute, c.OldestDockMinute, time.Minute, "this dock (per minute)"},
		{l.PerHour, c.DockLastHour, c.OldestDockHour, time.Hour, "this dock (per hour)"},
		{l.OrganizationPerHour, c.OrganizationLastHour, c.OldestOrganizationHour, time.Hour, "this organization (per hour)"},
	} {
		if w.limit <= 0 || w.used < w.limit {
			continue
		}
		retry := max(int(w.oldest.Add(w.span).Sub(c.At).Seconds())+1, 1)
		if retry > worst {
			worst, what = retry, w.what
		}
	}
	if worst == 0 {
		return nil
	}
	return errx.TooManyRequests("outbound limit reached for "+what+"; retry in "+
		strconv.Itoa(worst)+"s").WithDetail("retry_after_seconds", worst)
}
