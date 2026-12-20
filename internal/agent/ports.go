package agent

import (
	"context"
	"time"

	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/query"
)

// Every method takes the organization right after ctx; another
// organization's agent or dock is NotFound (TestTenantFirstPorts).
type Commands interface {
	Create(ctx context.Context, organization identity.OrganizationID, input Create) (Agent, error)
	Update(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input Update) (Agent, error)
	// Clone creates an agent from the source's current config (profile,
	// harness, machine and its home) as the new agent's version 1, and,
	// with input.Secrets, the source's secrets resealed for it. A hosted
	// source makes a hosted clone with the same number of slots, all
	// stopped (HostingClone); if that fails the clone is removed and the
	// error answered. Never copied: docks and team membership, vault
	// grants, crew tokens, takeovers, sessions, the browser's profile or
	// usage. A config that names secrets the clone lacks is copied as it
	// is: Equip and the hosting paths answer a Business error naming the
	// missing secret.
	Clone(ctx context.Context, organization identity.OrganizationID, source identity.AgentID, input Clone) (Agent, error)
	// Delete removes the agent from the library: its crew tokens are
	// revoked (live connections closed), it leaves every dock, and the
	// ships waiting for it are held. Tokens and ships keep naming it.
	Delete(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) error
	// Assign puts the agent on a dock (idempotent; sets Default), then
	// routes again the dock's recent messages held for routing that their
	// chat hasn't moved past (Releaser).
	Assign(ctx context.Context, organization identity.OrganizationID, input Assign) (Agent, error)
	// Unassign takes it off a dock; the ships of that dock waiting for it
	// are held.
	Unassign(ctx context.Context, organization identity.OrganizationID, dock identity.DockID, agent identity.AgentID) (Agent, error)
	// SaveProfile stores the next profile version and makes it current
	// (Conflict when input.Base is not the current one). Its connections
	// are told to pick it up.
	SaveProfile(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input SaveProfile) (Profile, error)
	// SetSecret creates or replaces a secret (sealed; never read back).
	SetSecret(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input SetSecret) (Secret, error)
	// DeleteSecret removes one (Conflict while the current profile uses it).
	DeleteSecret(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, name string) error
	// RequestTakeover records that the agent needs a person to take over
	// its browser at a site (MCP ask_takeover), tells a person where the
	// profile's browser_assist says (once per host) and, with Wait, blocks
	// until the takeover ends or the wait is up (Takeover.Done says which).
	// EndTakeover drops the host's takeover once done and wakes the agent
	// where it was told. Both publish agent.updated, and agent.takeover
	// (a new host asked; one ended, naming who) as the audit trail.
	RequestTakeover(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input AskTakeover) (Agent, error)
	EndTakeover(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input EndTakeover) (Agent, error)
	// SweepTakeovers drops every organization's takeovers older than
	// TakeoverTTL and wakes their agents once (TakeoverExpired, with an
	// agent.takeover per host); it answers how many ended. The claim
	// sweeper runs it.
	SweepTakeovers(ctx context.Context, now time.Time) (int, error)
	// OpenTakeoverLink trades a takeover link's token (the notice's URL,
	// see link.go) for a session: once, before the link expires, while the
	// takeover is open (NotFound otherwise; Conflict when it was opened
	// already). It publishes agent.takeover (opened) and tells the
	// conversation the notice went to. System-wide: the token names its
	// organization.
	OpenTakeoverLink(ctx context.Context, token string) (LinkSession, error)
	// TakeoverSession is what a link's session secret reaches: its
	// takeover, while it is open and the session lasts (NotFound
	// otherwise). System-wide, like OpenTakeoverLink.
	TakeoverSession(ctx context.Context, secret string) (TakeoverAccess, error)
}

// Assistant tells a person about a takeover and wakes the agent when it
// ends, through messages (the ship service; bound late, it is built after
// this domain). Both are best effort for the caller: a notice that can't
// go out leaves the takeover open in the web; a wake that fails is logged.
type Assistant interface {
	// Notify tells a person: on the takeover's conversation
	// (AssistConversation) or by opening one at the named destination of
	// one of the agent's docks. With a link (the profile's BrowserLink),
	// the notice carries it when the conversation's kind allows (groups
	// only with Link.Groups) and the port has a public URL. It answers
	// where the notice went and whether the link did.
	Notify(ctx context.Context, organization identity.OrganizationID, agent Agent, t Takeover, where string, link Link) (Notice, error)
	// Opened tells the conversation the notice went to that its link was
	// opened (an audit note: a link someone else opened first is seen).
	Opened(ctx context.Context, organization identity.OrganizationID, agent Agent, t Takeover, in identity.ConversationID) error
	// Wake posts a system message in the conversation, addressed to the
	// agent, saying the takeover at the host ended: a person is done, or
	// nobody came (end).
	Wake(ctx context.Context, organization identity.OrganizationID, agent Agent, t Takeover, end TakeoverEnd, in identity.ConversationID) error
}

// Releaser routes again what a dock held for routing (RoutingHolds) after
// its team changed (the ship service; bound late, like Assistant) and
// says how many it queued. A failure leaves them held: the assignment
// stands.
type Releaser interface {
	ReleaseRouted(ctx context.Context, organization identity.OrganizationID, dock identity.DockID) (int, error)
}

// MachineCheck validates and normalizes an agent config's harness and
// machine (the hosting service; the agent domain keeps the machine
// opaque; bound late, like Assistant). It refuses what the agent can't
// run: an unknown harness, an invalid machine, a machine without a
// harness, a home that wasn't uploaded or is another harness's, the
// browser on in a hosted agent whose machine has no engine. A named home
// is touched (the sweep keeps it).
type MachineCheck interface {
	CheckMachine(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input MachineInput) (CheckedMachine, error)
}

// HostingClone hosts a cloned agent like its source (the hosting service;
// bound late, like MachineCheck: hosting imports this domain). A source
// that is not hosted is not an error: nothing is done.
type HostingClone interface {
	CloneHosting(ctx context.Context, organization identity.OrganizationID, source, clone identity.AgentID, by string) error
}

type Queries interface {
	// Profile is a version of the agent's profile (0: the current one; an
	// agent with none has an empty version 0).
	Profile(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, version int) (Profile, error)
	Versions(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) ([]Version, error)
	Secrets(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) ([]Secret, error)
	Find(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) (Agent, error)
	// FindByName finds an agent by its name (NotFound if none).
	FindByName(ctx context.Context, organization identity.OrganizationID, name string) (Agent, error)
	List(ctx context.Context, organization identity.OrganizationID, page query.Pagination) (query.Paginated[Agent], error)
	// Team is the agents assigned to a dock (Route's input).
	Team(ctx context.Context, organization identity.OrganizationID, dock identity.DockID) ([]Member, error)
}

// Revoker closes every live connection working as an agent, in every
// process (the crew hub): a deleted agent's, whatever their credential.
type Revoker interface {
	DisconnectAgent(organization identity.OrganizationID, agent identity.AgentID)
	// ProfileChanged tells the agent's live connections, in every
	// process, that its kit changed (profile or secrets).
	ProfileChanged(organization identity.OrganizationID, agent identity.AgentID)
}

// Kits hands an agent's connections what they run with, secrets included:
// only the crew side (the agent's own credential) may call it
// (TestOnlyTheCrewEquips).
type Kits interface {
	// Equip is the agent's current kit (Kit.Revision names it).
	Equip(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) (Kit, error)
	// Reveal opens the named secrets of the agent (name → value; a name
	// it doesn't have is missing from the answer): a hosted slot's repo
	// credentials (hostingsvc.OpenWorkspace; TestOnlyTheCrewEquips).
	Reveal(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, names []string) (map[string]string, error)
}

type Repository interface {
	// Create stores an agent unless the organization already has limit;
	// count and insert are atomic (errx.QuotaExceeded when full).
	Create(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input Create, limit int) (Agent, error)
	Find(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) (Agent, error)
	FindByName(ctx context.Context, organization identity.OrganizationID, name string) (Agent, error)
	List(ctx context.Context, organization identity.OrganizationID, page query.Pagination) (query.Paginated[Agent], error)
	Update(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input Update) (Agent, error)
	// Clone stores agent id as a copy of the source (same organization):
	// its current config as version 1 (an explicit copy: the secrets the
	// config names are not required to exist, unlike SaveProfile) and, when
	// secrets, every secret resealed under id's purpose, in one
	// transaction, under Create's limit and lock. The source is NotFound
	// when not live.
	Clone(ctx context.Context, organization identity.OrganizationID, source, agent identity.AgentID, input Clone, limit int) (Agent, error)
	// Delete marks the agent deleted, drops its assignments, revokes its
	// crew tokens and holds its waiting ships, in one transaction.
	Delete(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) error
	Assign(ctx context.Context, organization identity.OrganizationID, input Assign) error
	// Unassign drops the assignment and holds the dock's ships waiting for
	// the agent, in one transaction (NotFound if it was not assigned).
	Unassign(ctx context.Context, organization identity.OrganizationID, dock identity.DockID, agent identity.AgentID) error
	Team(ctx context.Context, organization identity.OrganizationID, dock identity.DockID) ([]Member, error)

	// SaveProfile inserts version input.Base+1 and points the agent at it,
	// atomically; Conflict when the current version is not input.Base, or
	// when a ${NAME} the profile uses (MCP headers, input.Checked.Secrets)
	// is not a secret of the agent.
	SaveProfile(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input SaveProfile) (Profile, error)
	Profile(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, version int) (Profile, error)
	Versions(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) ([]Version, error)
	// SetSecret seals and upserts a secret, at most limit per agent.
	SetSecret(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input SetSecret, limit int) (Secret, error)
	// DeleteSecret removes one; Conflict while the current profile uses it
	// (an MCP header or its machine's secrets).
	DeleteSecret(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, name string) error
	Secrets(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) ([]Secret, error)
	// OpenSecrets are the agent's secrets with their values.
	OpenSecrets(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) ([]SecretValue, error)
	// SetTakeovers replaces the agent's takeovers under its row lock,
	// through change (the current list in, the new one out); the links of
	// hosts no longer listed are deleted with it.
	SetTakeovers(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, change func(Takeovers) Takeovers) (Agent, error)
	// StaleTakeovers lists, across organizations, the live agents with a
	// takeover asked at or before cutoff (the sweeper's input).
	StaleTakeovers(ctx context.Context, cutoff time.Time) ([]AgentRef, error)
	// SaveLink stores the link of the agent's open takeover at host,
	// replacing only an older link that expired unopened: NotFound when
	// the host has no takeover open, Conflict when its link was opened or
	// may still be (a notice sent meanwhile carries it).
	SaveLink(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, host, tokenHash string, expires time.Time) error
	// DropLink deletes the host's link if it is still tokenHash's (a
	// notice that went out without it), never a link sent since.
	DropLink(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, host, tokenHash string) error
	// OpenLink marks the link with tokenHash opened now with the session's
	// hash, once, before it expires: NotFound for an unknown or expired
	// link, Conflict for one opened already. System-wide (the token
	// names its organization).
	OpenLink(ctx context.Context, tokenHash, sessionHash string, now time.Time) (LinkRecord, error)
	// LinkBySession is the opened link whose session has sessionHash,
	// opened after since (NotFound otherwise). System-wide, like OpenLink.
	LinkBySession(ctx context.Context, sessionHash string, since time.Time) (LinkRecord, error)
}
