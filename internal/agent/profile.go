package agent

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/text"
)

// Profile limits.
const (
	MaxInstructions  = 32768
	MaxSkills        = 50
	MaxSkillBody     = 65536
	MaxMCPServers    = 20
	MaxHeaders       = 20
	MaxHeaderValue   = 4096
	MaxSecrets       = 50
	MaxSecretValue   = 16384
	MaxOptionValue   = 100
	maxSkillDescribe = 1024
	// MaxIgnoreHosts bounds a profile's browser_ignore_hosts.
	MaxIgnoreHosts = 32
	// MaxMachine bounds a config's machine as JSON (its setup script is
	// the big part: hosting.MaxSetup).
	MaxMachine = 256 << 10
)

// Approve policies: how the connector answers the harness's permission
// requests ("" = the connector's own flag, reject by default).
const (
	ApproveAllow  = "allow"
	ApproveReject = "reject"
)

var (
	skillName  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	serverName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	secretName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)
	headerName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]{1,100}$")
	// secretRef is how an MCP header names a secret: ${NAME}.
	secretRef = regexp.MustCompile(`\$\{([A-Z_][A-Z0-9_]{0,63})\}`)
)

// Profile is one version of an agent's configuration: what the harness it
// runs in is told and given. Versions are immutable; an agent runs its
// current one (Agent.ProfileVersion, 0 = none yet).
type Profile struct {
	Agent   identity.AgentID `json:"agent_id"`
	Version int              `json:"version"`
	// Instructions reach the harness as system-level instructions (ACP
	// systemPrompt, append) or, when it can't take them, ahead of a new
	// session's first prompt.
	Instructions string `json:"instructions"`
	// Skills are served by the port's MCP (`skill` tool): the harness sees
	// their names and descriptions and reads a body when it needs it.
	Skills []Skill `json:"skills"`
	// MCPServers are added to every session next to the port's own.
	MCPServers []MCPServer `json:"mcp_servers"`
	Approve    string      `json:"approve"`
	// Model and Effort are picked among the harness's session config
	// options (ACP categories model / thought_level), when it has them.
	Model  string `json:"model"`
	Effort string `json:"effort"`
	// Browser: the agent uses the managed browser (a hosted agent's slot
	// runs the engine of its environment with the agent's profile and
	// hands the harness the browser tooling; the web shows the viewer).
	Browser bool `json:"browser"`
	// BrowserAssist says whom to tell when the agent asks for a takeover
	// (ask_takeover): nobody (empty), the conversation the agent is
	// working (AssistConversation), or a destination of one of its docks,
	// by name. The takeover's notice goes there as a message; when a
	// person ends it from the web, the agent is woken in the same place.
	BrowserAssist string `json:"browser_assist"`
	// BrowserLink puts a one-time link in the takeover's notice (a person
	// opens the agent's browser from their phone without signing in to
	// Seaport): "" never (the notice links the web app), LinkDirect only
	// when the notice goes to a one-to-one chat, LinkAlways in groups too
	// (anyone in the group could open it first). Needs BrowserAssist.
	BrowserLink string `json:"browser_link"`
	// BrowserDetect: the connector watches the browser's pages and asks
	// for a takeover itself when one needs a sign-in, a captcha or a code
	// (the model doesn't have to notice). Needs Browser.
	BrowserDetect bool `json:"browser_detect"`
	// BrowserIgnoreHosts are sites (and their subdomains) the detector
	// never asks a takeover for: a password field the agent never needs.
	BrowserIgnoreHosts []string `json:"browser_ignore_hosts"`
	// Alarms: the agent may set alarms for itself (MCP set_alarm, alarms,
	// cancel_alarm): schedules that wake it later in a conversation it
	// works. Off by default; an alarm already set does not fire while off.
	Alarms bool `json:"alarms"`
	// PackageRequests: a hosted agent may ask for Debian packages in its
	// machine (MCP request_packages): "" never, PackagesPlatform a person
	// decides in Seaport only, PackagesConversation also whoever answers in
	// the chat it asked in, PackagesAuto installed with nobody deciding.
	PackageRequests string `json:"package_requests"`
	// Harness is the agent program (rness | claude-code; "" = not set):
	// a hosted agent's base image, a remote one's suggested command (the
	// connector warns when hello.agent doesn't match).
	Harness string `json:"harness"`
	// Machine is where and how the agent runs when hosted (hosting.Machine,
	// normalized; null = none yet): opaque here, checked by MachineCheck.
	Machine json.RawMessage `json:"machine"`
	// MachineDigest names what its slots run (harness + machine): a
	// running slot started on another digest is outdated. "" without a
	// machine.
	MachineDigest string `json:"machine_digest"`
	// MachineSecrets are the secrets the machine names (model keys, repo
	// credentials): they must be the agent's and can't be deleted while
	// named.
	MachineSecrets []string  `json:"machine_secrets"`
	CreatedBy      string    `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
}

// AssistConversation is BrowserAssist's "the conversation the agent is
// working" (the call's conversation_id).
const AssistConversation = "conversation"

// BrowserLink values: the notice's one-time link goes to one-to-one chats
// only (LinkDirect), or to groups too (LinkAlways).
const (
	LinkDirect = "direct"
	LinkAlways = "always"
)

// PackageRequests values: who may approve the packages the agent asks for
// (PackagesAuto: nobody has to).
const (
	PackagesPlatform     = "platform"
	PackagesConversation = "conversation"
	PackagesAuto         = "auto"
)

// Skill is a SKILL.md: a name, when to use it, and its instructions.
type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Body        string `json:"body,omitempty"`
}

// MCPServer is a streamable-HTTP MCP server the agent uses. Header values
// may name secrets as ${NAME}; the port resolves them for the agent only.
type MCPServer struct {
	Name    string   `json:"name"`
	URL     string   `json:"url"`
	Headers []Header `json:"headers"`
}

type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Version is a profile version in the history (no content).
type Version struct {
	Version   int       `db:"version" json:"version"`
	CreatedBy string    `db:"created_by" json:"created_by"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
}

// Secret is what the admin sees of a secret: never its value.
type Secret struct {
	Name string `db:"name" json:"name"`
	// Env: also given to the harness as an environment variable.
	Env       bool      `db:"env" json:"env"`
	UpdatedAt time.Time `db:"updated_at" json:"updated_at"`
}

// SecretValue is a secret opened for the agent (Kits.Equip).
type SecretValue struct {
	Name  string
	Value string
	Env   bool
}

// SaveProfile stores a new version. Base is the version it was edited
// from (the current one), so two editors don't overwrite each other.
type SaveProfile struct {
	Base         int
	Instructions string
	Skills       []Skill
	MCPServers   []MCPServer
	Approve      string
	Model        string
	Effort       string
	Browser      bool
	// BrowserAssist: "", AssistConversation or a destination name.
	BrowserAssist string
	// BrowserLink: "", LinkDirect or LinkAlways; needs BrowserAssist.
	BrowserLink string
	// BrowserDetect and BrowserIgnoreHosts need Browser; hosts are
	// lowercased and must be unique.
	BrowserDetect      bool
	BrowserIgnoreHosts []string
	// Alarms lets the agent set alarms for itself.
	Alarms bool
	// PackageRequests: "", PackagesPlatform, PackagesConversation or
	// PackagesAuto.
	PackageRequests string
	// Harness is "" (not set), rness or claude-code.
	Harness string
	// Machine is the hosting.Machine as JSON (nil: none; needs Harness).
	// The service hands it to MachineCheck and stores what it answers.
	Machine json.RawMessage
	// Checked is filled by the service from MachineCheck (not client
	// input): the normalized machine replaces Machine.
	Checked CheckedMachine
	// CreatedBy is filled from the caller (not client input).
	CreatedBy string
}

// Edit is the input that saves p again as it is, on top of it: what a
// change of one field starts from.
func (p Profile) Edit(by string) SaveProfile {
	return SaveProfile{Base: p.Version, Instructions: p.Instructions, Skills: p.Skills, MCPServers: p.MCPServers,
		Approve: p.Approve, Model: p.Model, Effort: p.Effort, Browser: p.Browser, BrowserAssist: p.BrowserAssist,
		BrowserLink: p.BrowserLink, BrowserDetect: p.BrowserDetect, BrowserIgnoreHosts: p.BrowserIgnoreHosts,
		Alarms: p.Alarms, PackageRequests: p.PackageRequests, Harness: p.Harness, Machine: p.Machine, CreatedBy: by}
}

// MachineInput is what MachineCheck checks: the config's harness, its
// machine and the profile's browser switch.
type MachineInput struct {
	Harness string
	Machine json.RawMessage
	// Browser is the profile's browser switch.
	Browser bool
}

// CheckedMachine is MachineCheck's answer: the normalized machine, its
// digest (what slots run), the secrets it names, the home it bakes in
// ("" = none) and whether it has a browser engine.
type CheckedMachine struct {
	Machine json.RawMessage
	Digest  string
	Secrets []string
	Home    string
	Browser bool
}

func (p SaveProfile) Validate() error {
	if p.Base < 0 {
		return errx.InvalidField("base", "base must be the current profile version")
	}
	if err := text.Optional("instructions", p.Instructions, MaxInstructions); err != nil {
		return err
	}
	if len(p.Skills) > MaxSkills {
		return errx.InvalidField("skills", "an agent can have at most "+strconv.Itoa(MaxSkills)+" skills")
	}
	seen := map[string]bool{}
	for _, s := range p.Skills {
		if !skillName.MatchString(s.Name) {
			return errx.InvalidField("skills", "skill name "+strconv.Quote(s.Name)+" must be 1-64 lowercase letters, digits, - or _")
		}
		if seen[s.Name] {
			return errx.InvalidField("skills", "two skills are named "+s.Name)
		}
		seen[s.Name] = true
		if err := text.Required("skills."+s.Name+".description", s.Description, maxSkillDescribe); err != nil {
			return err
		}
		if err := text.Required("skills."+s.Name+".body", s.Body, MaxSkillBody); err != nil {
			return err
		}
	}
	if len(p.MCPServers) > MaxMCPServers {
		return errx.InvalidField("mcp_servers", "an agent can have at most "+strconv.Itoa(MaxMCPServers)+" MCP servers")
	}
	clear(seen)
	for _, s := range p.MCPServers {
		if err := s.validate(); err != nil {
			return err
		}
		if seen[s.Name] {
			return errx.InvalidField("mcp_servers", "two MCP servers are named "+s.Name)
		}
		seen[s.Name] = true
	}
	if p.Approve != "" && p.Approve != ApproveAllow && p.Approve != ApproveReject {
		return errx.InvalidField("approve", "approve must be allow, reject or empty (the connector decides)")
	}
	if err := optionValue("model", p.Model); err != nil {
		return err
	}
	if err := optionValue("effort", p.Effort); err != nil {
		return err
	}
	if p.BrowserAssist != "" && !p.Browser {
		return errx.InvalidField("browser_assist", "browser_assist needs the browser on")
	}
	if p.BrowserAssist != "" && p.BrowserAssist != AssistConversation && !assistDestination.MatchString(p.BrowserAssist) {
		return errx.InvalidField("browser_assist", "browser_assist must be empty, \"conversation\" or a destination name (1-64 lowercase letters, digits, - or _)")
	}
	if p.BrowserLink != "" && p.BrowserLink != LinkDirect && p.BrowserLink != LinkAlways {
		return errx.InvalidField("browser_link", "browser_link must be empty, \"direct\" or \"always\"")
	}
	if p.BrowserLink != "" && p.BrowserAssist == "" {
		return errx.InvalidField("browser_link", "browser_link needs browser_assist (the link goes in the takeover's notice)")
	}
	if p.BrowserDetect && !p.Browser {
		return errx.InvalidField("browser_detect", "browser_detect needs the browser on")
	}
	if len(p.BrowserIgnoreHosts) > 0 && !p.Browser {
		return errx.InvalidField("browser_ignore_hosts", "browser_ignore_hosts needs the browser on")
	}
	if len(p.BrowserIgnoreHosts) > MaxIgnoreHosts {
		return errx.InvalidField("browser_ignore_hosts", "at most "+strconv.Itoa(MaxIgnoreHosts)+" hosts can be ignored")
	}
	switch p.PackageRequests {
	case "", PackagesPlatform, PackagesConversation, PackagesAuto:
	default:
		return errx.InvalidField("package_requests", "package_requests must be empty, \"platform\", \"conversation\" or \"auto\"")
	}
	if err := optionValue("harness", p.Harness); err != nil {
		return err
	}
	if len(p.Machine) > MaxMachine {
		return errx.InvalidField("machine", "the machine is larger than "+strconv.Itoa(MaxMachine)+" bytes")
	}
	if m := strings.TrimSpace(string(p.Machine)); m != "" && m != "null" {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(p.Machine, &obj); err != nil {
			return errx.InvalidField("machine", "machine must be an object")
		}
		if p.Harness == "" {
			return errx.InvalidField("harness", "a machine needs a harness (rness or claude-code)")
		}
	}
	clear(seen)
	for _, h := range p.BrowserIgnoreHosts {
		if err := ValidHost(h); err != nil {
			return errx.InvalidField("browser_ignore_hosts", strconv.Quote(h)+" is not a site's DNS name (app.example.com)")
		}
		h = strings.ToLower(strings.TrimSpace(h))
		if seen[h] {
			return errx.InvalidField("browser_ignore_hosts", h+" is listed twice")
		}
		seen[h] = true
	}
	return text.Optional("created_by", p.CreatedBy, text.MaxName)
}

// IgnoreHosts normalizes the profile's ignore list (lowercase, trimmed;
// never nil, so it stores and renders as an array).
func (p SaveProfile) IgnoreHosts() []string {
	out := make([]string, 0, len(p.BrowserIgnoreHosts))
	for _, h := range p.BrowserIgnoreHosts {
		out = append(out, strings.ToLower(strings.TrimSpace(h)))
	}
	return out
}

// HostIgnored says whether host is one of hosts or a subdomain of one.
func HostIgnored(host string, hosts []string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	for _, h := range hosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// assistDestination is a destination name (dock.ValidDestinationName's
// rule; the dock domain isn't imported here).
var assistDestination = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func (s MCPServer) validate() error {
	if !serverName.MatchString(s.Name) || s.Name == "seaport" {
		return errx.InvalidField("mcp_servers", "MCP server name "+strconv.Quote(s.Name)+
			" must be 1-32 lowercase letters, digits, - or _ (and not seaport)")
	}
	u, err := url.Parse(s.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || len(s.URL) > 2048 {
		return errx.InvalidField("mcp_servers", "MCP server "+s.Name+" needs an http(s) URL (streamable HTTP)")
	}
	if len(s.Headers) > MaxHeaders {
		return errx.InvalidField("mcp_servers", "MCP server "+s.Name+" has more than "+strconv.Itoa(MaxHeaders)+" headers")
	}
	for _, h := range s.Headers {
		if !headerName.MatchString(h.Name) {
			return errx.InvalidField("mcp_servers", "MCP server "+s.Name+": invalid header name "+strconv.Quote(h.Name))
		}
		if len(h.Value) > MaxHeaderValue || strings.ContainsAny(h.Value, "\r\n\x00") || text.HasForbiddenControl(h.Value) {
			return errx.InvalidField("mcp_servers", "MCP server "+s.Name+": header "+h.Name+" has an invalid value")
		}
	}
	return nil
}

func optionValue(field, v string) error {
	if len(v) > MaxOptionValue || strings.ContainsFunc(v, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return errx.InvalidField(field, field+" must be a single word of at most "+strconv.Itoa(MaxOptionValue)+" characters")
	}
	return nil
}

// SecretRefs are the secret names the profile's MCP headers use.
func (p SaveProfile) SecretRefs() []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range p.MCPServers {
		for _, h := range s.Headers {
			for _, m := range secretRef.FindAllStringSubmatch(h.Value, -1) {
				if !seen[m[1]] {
					seen[m[1]] = true
					out = append(out, m[1])
				}
			}
		}
	}
	return out
}

// SecretRefs are the secret names the profile's MCP headers use.
func (p Profile) SecretRefs() []string {
	return SaveProfile{MCPServers: p.MCPServers}.SecretRefs()
}

// SetSecret creates or replaces a secret.
type SetSecret struct {
	Name  string
	Value string
	Env   bool
}

func (s SetSecret) Validate() error {
	if err := ValidSecretName(s.Name); err != nil {
		return err
	}
	if s.Value == "" || len(s.Value) > MaxSecretValue || strings.ContainsRune(s.Value, 0) {
		return errx.InvalidField("value", "value must be 1-"+strconv.Itoa(MaxSecretValue)+" bytes without NUL")
	}
	return nil
}

// ValidSecretName checks a secret name (an environment variable name; the
// SEAPORT_ ones are the connector's).
func ValidSecretName(name string) error {
	if !secretName.MatchString(name) || strings.HasPrefix(name, "SEAPORT_") {
		return errx.InvalidField("name", "name must be an environment variable name (A-Z, 0-9, _; not SEAPORT_…)")
	}
	return nil
}

// Kit is what a connection working as the agent needs: its current
// profile with the secrets resolved. Only the agent's own credential gets
// it (GET /crew/profile).
type Kit struct {
	Agent        identity.AgentID `json:"agent_id"`
	Name         string           `json:"name"`
	Version      int              `json:"version"`
	Instructions string           `json:"instructions"`
	// Skills carry no body: the port's MCP serves it.
	Skills     []Skill     `json:"skills"`
	MCPServers []MCPServer `json:"mcp_servers"`
	Approve    string      `json:"approve"`
	Model      string      `json:"model"`
	Effort     string      `json:"effort"`
	// Browser asks the connector for the managed browser (a hosted slot
	// starts its environment's engine and adds the browser MCP).
	Browser bool `json:"browser"`
	// BrowserDetect asks the connector to watch the browser's pages and
	// ask for takeovers itself; BrowserIgnoreHosts are the sites (and
	// subdomains) it leaves alone.
	BrowserDetect      bool     `json:"browser_detect"`
	BrowserIgnoreHosts []string `json:"browser_ignore_hosts"`
	// Env is given to the harness process (secrets marked env).
	Env map[string]string `json:"env"`
	// Revision changes whenever anything above does (profile or secrets):
	// a connector runs one revision and restarts its harness for another.
	Revision string `json:"revision"`
}

// Resolve fills ${NAME} references in v from secrets; an unknown name is
// an error (SaveProfile refuses them, but a secret may have been
// deleted since).
func Resolve(v string, secrets map[string]string) (string, error) {
	var missing string
	out := secretRef.ReplaceAllStringFunc(v, func(m string) string {
		name := m[2 : len(m)-1]
		val, ok := secrets[name]
		if !ok && missing == "" {
			missing = name
		}
		return val
	})
	if missing != "" {
		return "", errx.Business("the profile uses secret " + missing + ", which is not set")
	}
	return out, nil
}
