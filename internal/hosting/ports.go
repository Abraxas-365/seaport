package hosting

import (
	"context"
	"io"
	"time"

	"github.com/Abraxas-365/seaport/internal/crew"
	"github.com/Abraxas-365/seaport/internal/identity"
)

// Every method takes the organization right after ctx; another
// organization's agent is NotFound (TestTenantFirstPorts). What a hosted
// agent runs is its current config's harness and machine (agent.Queries
// Profile; Spec).
type Commands interface {
	// Host hosts the agent, or changes its slot count (slots beyond it
	// must be stopped: Conflict). Its config must have a harness and a
	// machine (Business), and it must have no live people's tokens: a
	// hosted agent works only through its slots (Conflict; revoke them).
	Host(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input Host) (Hosted, error)
	// Unhost stops hosting it (Conflict while a slot is not stopped).
	Unhost(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) error
	// UpdateHosting changes how the hosted agent is run (autoscale, where
	// its alerts go: the destination must exist on a dock that opens
	// conversations, Alerter.Check); NotFound when it isn't hosted.
	UpdateHosting(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input HostingPatch) (Hosted, error)
	// StartBuild starts building the image of the agent's current config
	// in the background (agent.build events follow) and answers the build.
	// An image already built or building is answered as it is unless
	// input.Force (a failed or stale one is built again). Business error
	// while the runtime is off or the config has no machine.
	StartBuild(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input BuildAgent) (Build, error)
	// RequestPackages asks people to install Debian packages in the hosted
	// agent's machine (the agent itself, MCP request_packages): in Seaport
	// and, when its config says so, in the conversation; or, when its config
	// approves them by itself, starts installing them. Business when its
	// config doesn't let it ask, it isn't hosted, it has them already or an
	// earlier request is still open.
	RequestPackages(ctx context.Context, organization identity.OrganizationID, input RequestPackages) (PackageRequest, error)
	// DecidePackages answers a pending request in Seaport (Business when it
	// was decided or expired). Approved, the supervisor builds the image,
	// then saves the config, restarts the slots once idle and tells the
	// agent; the config isn't touched before the image is built.
	DecidePackages(ctx context.Context, organization identity.OrganizationID, id identity.PackageRequestID, decision PackageDecision) (PackageRequest, error)
	// RetryPackages tries a failed request again (Business otherwise).
	RetryPackages(ctx context.Context, organization identity.OrganizationID, id identity.PackageRequestID, input RetryPackages) (PackageRequest, error)
	// UploadHome validates a harness home (ReadHome) and stores it sealed
	// (Business when blob storage is off); the same files again answer the
	// home already there. A machine names it by its Digest.
	UploadHome(ctx context.Context, organization identity.OrganizationID, input UploadHome) (Home, error)
	// SweepHomes deletes homes no agent config names, uploaded or named
	// more than HomeGrace before now, in every organization (system:
	// sweeper; their blobs go to the trash), and says how many.
	SweepHomes(ctx context.Context, now time.Time) (int, error)
	// StartSlot starts a stopped or failed slot in the background (it
	// builds the config's image first when needed; slot.updated events
	// follow) and answers the hosting. A slot already starting or running
	// is answered as it is. Business error while the runtime is off.
	StartSlot(ctx context.Context, organization identity.OrganizationID, input SlotAction) (Hosted, error)
	// StopSlot stops a slot in the background (its agent gets
	// StopTimeout to finish) and answers the hosting.
	StopSlot(ctx context.Context, organization identity.OrganizationID, input SlotAction) (Hosted, error)
	// OpenWorkspace is a running slot's workspace plan, repo credentials
	// resolved (the agent's secrets): only for the slot's own token
	// (hostinghttp, GET /crew/workspace; TestOnlyTheCrewEquips).
	OpenWorkspace(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, slot int) (Workspace, error)
	// ModelKey is the provider key the gateway forwards a slot's model
	// calls with (the machine's models: the agent's secret): only for the
	// slot's own token (hostinggateway; TestOnlyTheCrewEquips). NotFound
	// when the machine names no key for the provider.
	ModelKey(ctx context.Context, organization identity.OrganizationID, input KeyRequest) (ModelKey, error)
	// RecordUsage adds one model response's tokens to the agent's day.
	RecordUsage(ctx context.Context, organization identity.OrganizationID, input Usage) error
	// Egress is the hosts a slot may reach through the egress proxy (its
	// machine's egress and repo hosts; NotFound when the slot is gone).
	Egress(ctx context.Context, organization identity.OrganizationID, caller SlotCaller) ([]string, error)
	// RecordDenial notes a host the egress proxy refused a slot.
	RecordDenial(ctx context.Context, organization identity.OrganizationID, input Denied) error

	// StartLogin starts signing a running slot's harness in to the
	// person's subscription (experimental; Claude Code and rness when
	// Machine.SignsIn, Business otherwise): the harness's login runs in the
	// slot's container,
	// relayed by this process, and the answer is the sign-in (poll Login
	// for its URL). One already going for the slot's run is answered as
	// it is.
	StartLogin(ctx context.Context, organization identity.OrganizationID, input SlotAction) (Login, error)
	// SubmitLoginCode hands the code the sign-in page showed to the
	// waiting sign-in (any process; Conflict when none waits).
	SubmitLoginCode(ctx context.Context, organization identity.OrganizationID, input LoginCode) (Login, error)
	// OpenBrowser opens a viewer on a running slot's managed browser
	// (Business when its machine has none or the slot isn't running;
	// Conflict while this process has one open on the slot). The relay
	// runs in the slot (BrowserRelayCommand) until the connection is
	// closed, idle for BrowserIdle or open for BrowserMax. Publishes
	// EventSlotBrowser on open and close.
	OpenBrowser(ctx context.Context, organization identity.OrganizationID, input SlotAction) (BrowserConn, error)
}

type Queries interface {
	// PackageRequest reads one request; PackageRequests lists them, newest
	// first (at most MaxPackageRequests).
	PackageRequest(ctx context.Context, organization identity.OrganizationID, id identity.PackageRequestID) (PackageRequest, error)
	PackageRequests(ctx context.Context, organization identity.OrganizationID, filter PackageFilter) ([]PackageRequest, error)
	// Hosted is the agent's hosting (NotFound when it is not hosted).
	Hosted(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) (Hosted, error)
	// HostedAgents are the organization's hosted agents.
	HostedAgents(ctx context.Context, organization identity.OrganizationID) ([]Hosted, error)
	// Build is the build of the image the agent's current config runs,
	// with its log (NotFound when it was never built; Business when the
	// config has no machine).
	Build(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) (Build, error)
	// Usage is the agent's model use per day and model, newest first.
	Usage(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input UsageQuery) ([]UsageDay, error)
	// Denials are the hosts the egress proxy refused the agent's slots,
	// most recent first (at most MaxDenials).
	Denials(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) ([]Denial, error)
	// SlotLog is the tail of a slot's container output (NotFound when the
	// agent isn't hosted, has no such slot, or the slot has no container:
	// a stopped slot's went with it).
	SlotLog(ctx context.Context, organization identity.OrganizationID, input LogQuery) (SlotLog, error)
	// Login is the slot's latest sign-in (NotFound when it never had one;
	// a stale live one reads as failed).
	Login(ctx context.Context, organization identity.OrganizationID, input SlotAction) (Login, error)
	// Home is an uploaded home's manifest (NotFound when unknown).
	Home(ctx context.Context, organization identity.OrganizationID, digest string) (Home, error)
	// HomeFile is one file of a home.
	HomeFile(ctx context.Context, organization identity.OrganizationID, digest, path string) ([]byte, error)
	// HomeArchive is a home's normalized tar (seaport agents home pull).
	HomeArchive(ctx context.Context, organization identity.OrganizationID, digest string) ([]byte, error)
	// Account is how the slot's harness is signed in, asked of the harness
	// in its container (Business when the slot isn't running).
	Account(ctx context.Context, organization identity.OrganizationID, input SlotAction) (Account, error)
}

// Runtime is the container engine hosted agents run on (hostingdocker).
// It knows images and containers, not organizations: requests carry what
// it labels them with.
type Runtime interface {
	// Build builds req's image (named req.Tag(); an image already there is
	// answered at once), writing the build output to log, and answers its
	// id. It pulls a missing base and refuses one that isn't Seaport's base
	// for the spec's harness (LabelBase, LabelHarness).
	Build(ctx context.Context, req BuildRequest, log io.Writer) (string, error)
	// HasImage says whether the engine still has image (an id Build
	// answered): a start may run on a slot's previous image only while it
	// is there (it may have been pruned).
	HasImage(ctx context.Context, image string) (bool, error)
	// Images lists the images carrying LabelBase: Seaport's base images
	// and every image built FROM them.
	Images(ctx context.Context) ([]Image, error)
	// RemoveImage removes an image by id, or one repo:tag of it, never
	// forcing, with its untagged parents: Conflict while a container or a
	// child image uses it, no error when it is already gone. deleted is
	// false when only a tag went (another tag or a child keeps it).
	RemoveImage(ctx context.Context, ref string) (deleted bool, err error)
	// Start runs a slot's container (replacing a leftover one) with
	// Seaport's fixed rules: uid 1000, read-only root, no capabilities,
	// no new privileges, resource limits; its state volume (and workspace
	// and home volumes when persistent) created on first use.
	Start(ctx context.Context, slot StartSlot) error
	// Stop stops a slot's container (StopTimeout, then killed) and
	// removes it; its volumes stay. With run set, only a container of
	// that run. A slot with no container is no error.
	Stop(ctx context.Context, slot SlotRef, run string) error
	// Remove removes whatever the runtime has of a slot: its container
	// and its volumes (state, workspace and home).
	Remove(ctx context.Context, slot SlotRef) error
	// Slots lists the slots of port (LabelPort) the runtime has a
	// container or volumes of.
	Slots(ctx context.Context, port string) ([]RuntimeSlot, error)
	// Logs is the last lines of a slot container's output, stdout and
	// stderr interleaved, each line timestamped (NotFound with no
	// container).
	Logs(ctx context.Context, slot SlotRef, lines int) (string, error)
	// Exec runs cmd in a slot's running container (of run, when set) as
	// uid 1000, stdin fed from stdin (nil: none), stdout and stderr to
	// out, until it exits or ctx ends, and answers its exit code
	// (NotFound with no container; Business when it isn't running run).
	Exec(ctx context.Context, slot SlotRef, run string, cmd []string, stdin io.Reader, out io.Writer) (int, error)
}

// Credentials mint and revoke slot tokens (the crew's tokens).
type Credentials interface {
	Create(ctx context.Context, organization identity.OrganizationID, input crew.CreateToken) (crew.Issued, error)
	Revoke(ctx context.Context, organization identity.OrganizationID, token identity.CrewTokenID) error
}

// Viewers tells a hosted slot's live connection, in every process (the
// crew hub), that a person opened or closed the viewer of its browser
// (crew.FrameBrowser; viewer is crew.ViewerOn or crew.ViewerOff), so the
// connector can tell the agent to wait, or go on.
type Viewers interface {
	ViewerChanged(organization identity.OrganizationID, agent identity.AgentID, slot int, viewer string)
}

// Alerter sends hosted agents' alerts to people through a dock (bootstrap:
// the ship and dock services), as the port (no agent): what people answer
// there reaches the dock's agents like any message.
type Alerter interface {
	// Check: the dock has the destination, takes replies and its channel
	// opens conversations (NotFound, Business). A dock that is unlinked
	// for now passes: sends fail until it links again (Alerts.Error).
	Check(ctx context.Context, organization identity.OrganizationID, dock identity.DockID, destination string) error
	// Open posts text at the destination as a new conversation and
	// answers it.
	Open(ctx context.Context, organization identity.OrganizationID, dock identity.DockID, destination, text string) (identity.ConversationID, error)
	// Reply posts text in a conversation an alert opened.
	Reply(ctx context.Context, organization identity.OrganizationID, conversation identity.ConversationID, text string) error
}

// PackageChat is the conversation side of package requests (the ship
// service): the question in the chat and telling the agent how it ended.
type PackageChat interface {
	// Check: the conversation exists and the agent works its dock.
	Check(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, conversation identity.ConversationID) error
	// Ask puts the question in the request's conversation as request.Approval
	// (an error leaves nothing asked: the dock takes no replies, or another
	// question of the agent waits there).
	Ask(ctx context.Context, organization identity.OrganizationID, request PackageRequest) error
	// Answer records a choice made in Seaport on the question, so the chat
	// can't answer it too; mine is false when it was already over, and the
	// answer says how.
	Answer(ctx context.Context, organization identity.OrganizationID, request PackageRequest, decision PackageDecision) (answer PackageAnswer, mine bool, err error)
	// Question reads where the question stands (NotFound: never asked).
	Question(ctx context.Context, organization identity.OrganizationID, approval identity.ApprovalID) (PackageAnswer, error)
	// Withdraw closes the question if it is still open: the chat no longer
	// decides it.
	Withdraw(ctx context.Context, organization identity.OrganizationID, approval identity.ApprovalID) error
	// Tell wakes the agent in the request's conversation with how it ended
	// (once per attempt); an agent that left the dock is not woken.
	Tell(ctx context.Context, organization identity.OrganizationID, request PackageRequest, text string) error
}

type Repository interface {
	// CreatePackageRequest stores a pending request, or one already building
	// when it is Automatic (Conflict while the agent has an open one;
	// NotFound when it isn't hosted).
	CreatePackageRequest(ctx context.Context, organization identity.OrganizationID, request PackageRequest) (PackageRequest, error)
	PackageRequest(ctx context.Context, organization identity.OrganizationID, id identity.PackageRequestID) (PackageRequest, error)
	// PackageRequests lists requests newest first (at most MaxPackageRequests).
	PackageRequests(ctx context.Context, organization identity.OrganizationID, filter PackageFilter) ([]PackageRequest, error)
	// MovePackageRequest applies the move, or answers moved = false when the
	// request is no longer where the move starts. Moving to building counts
	// an attempt (Conflict while the agent has another open one).
	MovePackageRequest(ctx context.Context, organization identity.OrganizationID, move PackageMove) (request PackageRequest, moved bool, err error)
	// UnlinkPackageApproval: the question couldn't be asked in the chat, or
	// was withdrawn; the request is decided in Seaport only.
	UnlinkPackageApproval(ctx context.Context, organization identity.OrganizationID, id identity.PackageRequestID) (PackageRequest, error)
	// PackageRequestTold: the agent knows how that attempt ended.
	PackageRequestTold(ctx context.Context, organization identity.OrganizationID, id identity.PackageRequestID, attempt int) error
	// UnfinishedPackageRequests are the open requests, and those ended since
	// since whose agent wasn't told, of every organization (system:
	// supervisor), with their Organization.
	UnfinishedPackageRequests(ctx context.Context, since time.Time) ([]PackageRequest, error)

	// Host upserts the agent's hosting and makes its slots 1..input.Slots,
	// atomically, under the organization's hosting lock and the agent's
	// row: at most maxSlots slots across the organization
	// (errx.QuotaExceeded; 0 = no limit), slots it drops must be stopped
	// (Conflict), the agent must be live, its current config must have a
	// harness and a machine (Business), and it must have no live people's
	// tokens (Conflict: modes are exclusive).
	Host(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input Host, maxSlots int) (Hosted, error)
	// Unhost deletes the hosting and its slots (Conflict while one is not
	// stopped; NotFound when it is not hosted).
	Unhost(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) error
	// UpdateHosting stores a HostingPatch (NotFound when not hosted).
	UpdateHosting(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, input HostingPatch) (Hosted, error)
	Hosted(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID) (Hosted, error)
	HostedAgents(ctx context.Context, organization identity.OrganizationID) ([]Hosted, error)

	// ClaimBuild makes this caller the builder of the image with this
	// content digest (BuildRequest.Digest) FROM base, for agent: it
	// inserts the build, or restarts one that failed, went stale (no
	// progress for BuildStale: its process died) or is forced, and
	// answers claimed = true; else the build as it is and false.
	ClaimBuild(ctx context.Context, organization identity.OrganizationID, digest string, agent identity.AgentID, base string, force bool) (build Build, claimed bool, err error)
	// BuildProgress stores the log so far of a build in progress and keeps
	// it fresh (not stale).
	BuildProgress(ctx context.Context, organization identity.OrganizationID, digest, log string) error
	// FinishBuild ends a build in progress: ready with image, or failed
	// with detail (image empty).
	FinishBuild(ctx context.Context, organization identity.OrganizationID, digest, image, detail, log string) (Build, error)
	Build(ctx context.Context, organization identity.OrganizationID, digest string) (Build, error)
	// KeptImages is what the database still needs of the engine's images
	// (system: the image collector): the last images of slots that are up
	// (starting, running, stopping), a down slot's last image while its
	// agent's wanted build isn't ready (a start's fallback), the ready
	// builds hosted agents want, every build it knows and the images
	// agents' current machines name.
	KeptImages(ctx context.Context) (KeptImages, error)
	// ForgetBuild deletes the ready build digest whose image is image
	// before that image is removed, so no start takes it for built.
	// remove = false when the image is needed again (KeptImages has it),
	// a slot of the organization is starting (it may have read the build)
	// or the build is building again; true, deleting nothing, when the
	// database has no such build or the build's image is another one
	// (rebuilt).
	ForgetBuild(ctx context.Context, organization identity.OrganizationID, digest, image string) (remove bool, err error)

	// Alerts raises, resolves and claims the hosted agents' alerts (system:
	// the supervisor, every organization; see alert.go): it opens an alert
	// for each condition of an agent with alerts on that has none open,
	// resolves open ones whose condition cleared (or whose agent's alerts
	// went off: those, and alerts resolved before their notice went, are
	// never told), deletes resolved ones older than AlertKeep, and answers
	// the notices due (not sent, AlertRetry after the last try), each
	// claimed for AlertRetry so one process sends it.
	Alerts(ctx context.Context) ([]Alert, error)
	// AlertSent records a notice's outcome (sent: where it went; failed:
	// the error, kept on the agent's hosting as Alerts.Error until one
	// goes) and answers whether the hosting's Alerts.Error changed.
	AlertSent(ctx context.Context, organization identity.OrganizationID, sent AlertSent) (changed bool, err error)

	// BeginStart makes the caller a slot's starter: stopped or failed (or
	// starting but stale: no progress for StartStale) → starting, in one
	// statement, so only one process starts it. StartWake claims it only
	// when no other slot of the agent is starting or running, StartScale
	// only when none is starting. Answers what the start needs and
	// claimed = false when another caller has it.
	BeginStart(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, slot int, mode StartMode) (start SlotStart, claimed bool, err error)
	// StartProgress records a start's progress (detail; the run's token
	// when not zero) and keeps it fresh; Conflict once the slot is no
	// longer starting run (stopped meanwhile).
	StartProgress(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, slot int, run, detail string, token identity.CrewTokenID) error
	// StartDone: starting run → running it (Conflict once the slot is no
	// longer starting run).
	StartDone(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, slot int, run string, started SlotRun) (Hosted, error)
	// BeginStop: starting, running, failed or stopping → stopping, its run
	// forgotten (claimed = false when it is already stopped). With run
	// set, only a slot running that run (the supervisor's idle stop).
	BeginStop(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, slot int, run string) (hosted Hosted, claimed bool, err error)
	// EndRun ends a slot's run when its state is one of end.From (and,
	// with end.StaleFor, unchanged for that long): state end.State with
	// end.Detail, its token forgotten and answered (to revoke).
	EndRun(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, slot int, end EndRun) (hosted Hosted, token identity.CrewTokenID, ended bool, err error)
	// Supervise marks the running slots of agents with work active and
	// lists every slot of every organization with its agent's work
	// (system: the supervisor).
	Supervise(ctx context.Context) ([]Supervised, error)
	// HostedMachines lists every organization's hosted agents (live, with
	// a machine) with their current harness and machine and the build last
	// recorded as theirs (system: the supervisor builds ahead of work).
	HostedMachines(ctx context.Context) ([]HostedMachine, error)
	// WantBuild records digest (BuildRequest.Digest) as the build the
	// agent's config of machine (Spec.Digest) needs on this port: a
	// running slot of that machine whose image isn't that build's, once
	// ready, is outdated (no error when the agent is no longer hosted).
	WantBuild(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, digest, machine string) error
	// MarkViewer records that a person has the running slot's browser
	// viewer open (open, refreshed every ViewerBeat) or left it (no error
	// when the slot is gone or not running).
	MarkViewer(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, slot int, open bool) error
	// PortID is this deployment's id (system: LabelPort).
	PortID(ctx context.Context) (string, error)

	// AddUsage upserts one response's tokens into the agent's day (UTC).
	AddUsage(ctx context.Context, organization identity.OrganizationID, input Usage) error
	Usage(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, days int) ([]UsageDay, error)
	// AddDenial counts a refused host for a slot (no error when the slot
	// is gone).
	AddDenial(ctx context.Context, organization identity.OrganizationID, input Denied) error
	Denials(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, limit int) ([]Denial, error)

	// AddHome records an uploaded home (its blob already stored): created
	// = false and the one there when its digest is known (touched). At
	// most limit homes per organization (QuotaExceeded).
	AddHome(ctx context.Context, organization identity.OrganizationID, home Home, limit int) (stored Home, created bool, err error)
	// StageHomeBlob puts a home's blob key in the trash, due at due,
	// before the blob is written (AddHome takes it out).
	StageHomeBlob(ctx context.Context, organization identity.OrganizationID, key string, due time.Time) error
	Home(ctx context.Context, organization identity.OrganizationID, digest string) (Home, error)
	// TouchHome marks a home named again (a config saving it), under the
	// organization's hosting lock, so the sweep doesn't delete it
	// meanwhile; NotFound when the organization has no such home.
	TouchHome(ctx context.Context, organization identity.OrganizationID, digest string) error
	// StaleHomes lists homes of every organization that no agent config
	// names, last touched before before (system: sweeper).
	StaleHomes(ctx context.Context, before time.Time, limit int) ([]Home, error)
	// DeleteHome deletes a home if still unnamed and untouched since
	// before (its blob goes to the trash by trigger).
	DeleteHome(ctx context.Context, organization identity.OrganizationID, digest string, before time.Time) error

	// BeginLogin starts sign-in id of a running slot (its run): claimed =
	// false and that one when one is live for the run and fresh (reported
	// within LoginStale). Business when the slot isn't running.
	BeginLogin(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, slot int, id, by string) (login Login, claimed bool, err error)
	// LoginProgress updates live sign-in id (empty fields stay; done or
	// failed drop a code not taken) and keeps it fresh; Conflict once it
	// is over or replaced.
	LoginProgress(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, slot int, id string, update LoginUpdate) (Login, error)
	// TakeLoginCode takes the code submitted to waiting sign-in id (""
	// when none yet), clearing it and making it verifying.
	TakeLoginCode(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, slot int, id string) (string, error)
	// SubmitLoginCode stores a code for the slot's fresh waiting sign-in
	// (Conflict when none waits or one was submitted).
	SubmitLoginCode(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, slot int, code string) (Login, error)
	Login(ctx context.Context, organization identity.OrganizationID, agent identity.AgentID, slot int) (Login, error)
}
