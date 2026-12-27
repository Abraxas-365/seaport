package hosting

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/text"
)

// Package request limits and timing.
const (
	// MaxRequestPackages bounds one request (the machine's total is
	// MaxPackages).
	MaxRequestPackages = 10
	// MaxPackageReason bounds why the agent asks, in runes.
	MaxPackageReason = 500
	// PackageRequestTTL: a request nobody decided expires after this.
	PackageRequestTTL = 24 * time.Hour
	// PackageWakeWindow: how long telling the agent how its request ended
	// is retried.
	PackageWakeWindow = time.Hour
	// MaxPackageLog bounds the end of a failed build's log a request keeps.
	MaxPackageLog = 2000
	// MaxPackageRequests bounds a list of requests.
	MaxPackageRequests = 100
)

// EventPackages: a package request was asked, decided or moved on. Data:
// PackageRequest.
const EventPackages = "agent.packages"

// PackageState is where a package request stands.
type PackageState string

const (
	// PackagesPending: a person has to decide.
	PackagesPending PackageState = "pending"
	// PackagesBuilding: approved; the image with the packages is being
	// built and the agent's config is still as it was.
	PackagesBuilding PackageState = "building"
	// PackagesRestarting: the config has the packages; the agent's slots
	// move to the new image once idle.
	PackagesRestarting PackageState = "restarting"
	// PackagesDone: the agent runs with them.
	PackagesDone PackageState = "done"
	// PackagesDenied: a person said no.
	PackagesDenied PackageState = "denied"
	// PackagesExpired: nobody decided within PackageRequestTTL.
	PackagesExpired PackageState = "expired"
	// PackagesFailed: approved, but they couldn't be installed (Detail);
	// the config is as it was. A person may retry it.
	PackagesFailed PackageState = "failed"
)

// Valid says whether s is one of the states.
func (s PackageState) Valid() bool {
	switch s {
	case PackagesPending, PackagesBuilding, PackagesRestarting, PackagesDone, PackagesDenied, PackagesExpired, PackagesFailed:
		return true
	}
	return false
}

// Open: the request isn't over (an agent has at most one open).
func (s PackageState) Open() bool {
	return s == PackagesPending || s == PackagesBuilding || s == PackagesRestarting
}

// PackageRequest is a hosted agent asking for Debian packages in its
// machine. The row is the source of truth; the question in the chat, when
// the agent's config allows it, is one more way to answer it.
type PackageRequest struct {
	ID           identity.PackageRequestID `db:"id" json:"id"`
	Organization identity.OrganizationID   `db:"organization_id" json:"-"`
	Agent        identity.AgentID          `db:"agent_id" json:"agent_id"`
	AgentName    string                    `db:"agent_name" json:"agent_name"`
	// Conversation is where the agent was working when it asked (it is
	// told there how the request ended).
	Conversation identity.ConversationID `db:"conversation_id" json:"conversation_id"`
	Packages     []string                `db:"-" json:"packages"`
	Reason       string                  `db:"reason" json:"reason"`
	State        PackageState            `db:"state" json:"state"`
	// Detail says why it failed.
	Detail string `db:"detail" json:"detail"`
	// UnknownPackage is the package that doesn't exist, when that is why.
	UnknownPackage string `db:"unknown_package" json:"unknown_package"`
	// Log is the end of the failed build's output (MaxPackageLog).
	Log string `db:"log" json:"log"`
	// Approval is the question in the chat (nil: decided only in Seaport).
	Approval *identity.ApprovalID `db:"approval_id" json:"approval_id,omitempty"`
	// DecidedBy is the web user or, with DecidedInChat, the chat's sender.
	DecidedBy     string `db:"decided_by" json:"decided_by"`
	DecidedInChat bool   `db:"decided_in_chat" json:"decided_in_chat"`
	// Automatic: the agent's config approved it, no person did (DecidedBy
	// is empty). A person's retry makes it theirs.
	Automatic bool       `db:"automatic" json:"automatic"`
	DecidedAt *time.Time `db:"decided_at" json:"decided_at,omitempty"`
	// Attempt counts the approvals and retries; AttemptedAt is the last
	// one's time (a build that failed before it isn't this attempt's).
	Attempt     int        `db:"attempt" json:"-"`
	AttemptedAt *time.Time `db:"attempted_at" json:"-"`
	// ConfigVersion is the config version that has the packages (0: none).
	ConfigVersion int        `db:"config_version" json:"config_version"`
	ExpiresAt     time.Time  `db:"expires_at" json:"expires_at"`
	CreatedAt     time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt     time.Time  `db:"updated_at" json:"updated_at"`
	EndedAt       *time.Time `db:"ended_at" json:"ended_at,omitempty"`
	WokenAt       *time.Time `db:"woken_at" json:"-"`
}

// RequestPackages is an agent asking for packages.
type RequestPackages struct {
	Agent        identity.AgentID
	Conversation identity.ConversationID
	Packages     []string
	Reason       string
}

func (r RequestPackages) Validate() error {
	if r.Agent.IsZero() {
		return errx.InvalidField("agent_id", "packages are requested by an agent (use its crew token)")
	}
	if r.Conversation.IsZero() {
		return errx.InvalidField("conversation_id", "conversation_id is required")
	}
	if len(r.Packages) == 0 || len(r.Packages) > MaxRequestPackages {
		return errx.InvalidField("packages", "packages must be between 1 and "+strconv.Itoa(MaxRequestPackages))
	}
	for _, p := range r.Packages {
		if !packageName.MatchString(strings.TrimSpace(p)) {
			return errx.InvalidField("packages", "package "+strconv.Quote(p)+" must be a Debian package name (optionally name=version)")
		}
	}
	return text.Required("reason", r.Reason, MaxPackageReason)
}

// PackageDecision is a person's answer to a request in Seaport.
type PackageDecision struct {
	// Install approves it; false denies it.
	Install bool
	// By is filled from the caller (not client input).
	By string
}

func (d PackageDecision) Validate() error { return text.Optional("by", d.By, text.MaxName) }

// RetryPackages is a person trying a failed request again.
type RetryPackages struct {
	// By is filled from the caller (not client input).
	By string
}

func (r RetryPackages) Validate() error { return text.Optional("by", r.By, text.MaxName) }

// PackageFilter narrows a list of requests.
type PackageFilter struct {
	// Agent keeps one agent's (nil: every agent's).
	Agent *identity.AgentID
	// Conversation keeps those asked in it (nil: in any).
	Conversation *identity.ConversationID
	// Open keeps those not over yet.
	Open bool
}

func (f PackageFilter) Validate() error { return nil }

// PackageMove takes a request from one state to another; it applies only
// while the request is in From on that Attempt (two ports, or a person and
// the supervisor, never both move it).
type PackageMove struct {
	ID      identity.PackageRequestID
	From    PackageState
	Attempt int
	To      PackageState
	// By and InChat are who decided (To building or denied).
	By     string
	InChat bool
	// Automatic: the agent's config decided, not a person (To building).
	Automatic bool
	// Detail and UnknownPackage say why it failed.
	Detail         string
	UnknownPackage string
	Log            string
	// ConfigVersion is the config that has the packages (To restarting).
	ConfigVersion int
}

// PackageAnswer is where a request's question in the chat stands.
type PackageAnswer struct {
	// Pending: nobody answered and there is still time.
	Pending bool
	// Answered: a person chose; By is who, InChat whether in the chat (else
	// in Seaport), Install what they chose. Neither: it expired.
	Answered bool
	Install  bool
	By       string
	InChat   bool
}

// packageBase is a package's name without its pinned version.
func packageBase(p string) string {
	name, _, _ := strings.Cut(p, "=")
	return name
}

// AddPackages is have plus want: a package already there keeps its place,
// and takes want's version when want pins one. changed is false when have
// already covers want.
func AddPackages(have, want []string) (out []string, changed bool) {
	out = slices.Clone(have)
	for _, w := range want {
		w = strings.TrimSpace(w)
		at := slices.IndexFunc(out, func(h string) bool { return packageBase(h) == packageBase(w) })
		switch {
		case at < 0:
			out, changed = append(out, w), true
		case out[at] != w && strings.Contains(w, "="):
			out[at], changed = w, true
		}
	}
	return out, changed
}

// apt's lines that name a package it can't install.
var (
	aptUnknown     = regexp.MustCompile(`E: Unable to locate package (\S+)`)
	aptNoCandidate = regexp.MustCompile(`E: Package '([^']+)' has no installation candidate`)
	aptNoVersion   = regexp.MustCompile(`E: Version '([^']+)' for '([^']+)' was not found`)
)

// UnknownPackage reads a failed build's log for the package (name or
// name=version) that doesn't exist: what a person can act on. "" when the
// build failed for another reason, or apt couldn't fetch its lists (every
// package looks unknown then).
func UnknownPackage(log string) string {
	if strings.Contains(log, "Failed to fetch") {
		return ""
	}
	name := ""
	if m := aptUnknown.FindStringSubmatch(log); m != nil {
		name = m[1]
	} else if m := aptNoCandidate.FindStringSubmatch(log); m != nil {
		name = m[1]
	} else if m := aptNoVersion.FindStringSubmatch(log); m != nil {
		name = m[2] + "=" + m[1]
	}
	if !packageName.MatchString(name) { // the log is the build's output: untrusted
		return ""
	}
	return name
}
