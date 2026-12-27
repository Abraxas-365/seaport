package bootstrap_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/bootstrap"
	"github.com/Abraxas-365/seaport/internal/config"
	"github.com/Abraxas-365/seaport/internal/crew"
	"github.com/Abraxas-365/seaport/internal/dock"
	"github.com/Abraxas-365/seaport/internal/hosting"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/Abraxas-365/seaport/internal/query"
	"github.com/Abraxas-365/seaport/internal/ship"
)

// packagesRig is a port with a hosted agent whose slot runs, connected and
// idle, in a conversation it works.
type packagesRig struct {
	*port
	rt    *fakeRuntime
	agent agent.Agent
	dock  dock.Dock
	conv  identity.ConversationID
	conn  *crewConn
	mcp   *mcp.ClientSession
	// seen: the ships the agent was handed (reads).
	seen []ship.Ship
}

func packagesConfig(c *config.Server) {
	c.SecretKey = "e2e-packages-secrets-key-0123456789abcdefXYZ"
	c.ImageRness = "registry.test/seaport-rness:1"
	c.AgentURL = "http://port.test:8740"
}

func startPackages(t *testing.T, mode string) *packagesRig {
	t.Helper()
	rt := &fakeRuntime{results: make(chan string, 16)}
	p := startPortWith(t, packagesConfig, bootstrap.Options{Runtime: rt, SupervisePeriod: 100 * time.Millisecond})
	r := &packagesRig{port: p, rt: rt, agent: p.agent("worker"), dock: p.openDock("chat")}
	p.assignAs(adminToken, r.dock.ID, r.agent.ID, true)
	if code, c := p.saveConfig(r.agent.ID, func(b map[string]any) {
		b["harness"], b["machine"], b["package_requests"] = "rness", map[string]any{"packages": []string{"jq"}}, mode
	}); code != http.StatusOK || string(c.PackageRequests) != mode {
		t.Fatalf("config: %d %+v", code, c)
	}
	rt.results <- "sha256:img1"
	hostPath := "/api/v1/agents/" + r.agent.ID.String() + "/hosting"
	if code := p.admin(http.MethodPut, hostPath, map[string]any{"slots": 1}, nil); code != http.StatusOK {
		t.Fatalf("host: %d", code)
	}
	if code := p.admin(http.MethodPost, hostPath+"/slots/1/start", nil, nil); code != http.StatusAccepted {
		t.Fatalf("start: %d", code)
	}
	r.eventually("the slot to run", func() bool { return p.slot(r.agent.ID, 1).State == hosting.SlotRunning })
	r.connect(p)
	first := p.inject(r.dock, "100", "m1", "convierte este video")
	r.conv = first.Conversation
	ack(r.conn, delivered(t, r.conn, first))
	return r
}

// connect is the slot's connector coming up on port p, with the token of
// the run it was started with.
func (r *packagesRig) connect(p *port) {
	r.t.Helper()
	token := r.rt.lastStart().Env[hosting.EnvToken]
	r.conn = p.dialCrewAs(token, crew.Frame{Type: crew.FrameHello, Agent: "worker-1", Concurrency: 1})
	r.mcp = mcpSession(r.t, p, token)
}

func (r *packagesRig) eventually(what string, ok func() bool) {
	r.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	r.t.Fatalf("timed out waiting for %s", what)
}

func (r *packagesRig) request(reason string, packages ...string) hosting.PackageRequest {
	r.t.Helper()
	failed, msg, out := tool(r.t, r.mcp, "request_packages", map[string]any{"conversation_id": r.conv.String(), "packages": packages, "reason": reason})
	if failed {
		r.t.Fatalf("request_packages: %s", msg)
	}
	id, err := identity.ParsePackageRequestID(out["id"].(string))
	if err != nil {
		r.t.Fatal(err)
	}
	return r.get(id)
}

func (r *packagesRig) get(id identity.PackageRequestID) hosting.PackageRequest {
	r.t.Helper()
	var out hosting.PackageRequest
	if code := r.admin(http.MethodGet, "/api/v1/package-requests/"+id.String(), nil, &out); code != http.StatusOK {
		r.t.Fatalf("package request: %d", code)
	}
	return out
}

func (r *packagesRig) reaches(id identity.PackageRequestID, state hosting.PackageState) hosting.PackageRequest {
	r.t.Helper()
	var out hosting.PackageRequest
	r.eventually("the request to be "+string(state), func() bool { out = r.get(id); return out.State == state })
	return out
}

func (r *packagesRig) answer(id identity.PackageRequestID, install bool) int {
	return r.admin(http.MethodPost, "/api/v1/package-requests/"+id.String()+"/answer", map[string]bool{"install": install}, nil)
}

// machinePackages are those of the agent's current config, and its version.
func (r *packagesRig) machinePackages() ([]string, int) {
	r.t.Helper()
	c := r.configOf(r.agent.ID)
	return machineOf(r.t, c).Packages, c.Version
}

func (r *packagesRig) starts() int {
	r.rt.mu.Lock()
	defer r.rt.mu.Unlock()
	return len(r.rt.starts)
}

// builds counts the builds of a machine with pkg.
func (r *packagesRig) builds(pkg string) int {
	r.rt.mu.Lock()
	defer r.rt.mu.Unlock()
	n := 0
	for _, b := range r.rt.requests {
		if slices.Contains(b.Spec.Packages, pkg) {
			n++
		}
	}
	return n
}

// next is the connection's next frame but the "profile" ones (a saved
// config sends one); a zero frame when none comes within d.
func (r *packagesRig) next(d time.Duration) crew.Frame {
	r.t.Helper()
	for deadline := time.Now().Add(d); ; {
		f, ok := r.conn.try(time.Until(deadline))
		if !ok || f.Type != crew.FrameProfile {
			return f
		}
	}
}

// takes reads the delivery of s.
func (r *packagesRig) takes(s ship.Ship) crew.Frame {
	r.t.Helper()
	f := r.next(5 * time.Second)
	if f.Type != crew.FrameDelivery || len(f.Delivery.Ships) != 1 || f.Delivery.Ships[0].ID != s.ID {
		r.t.Fatalf("expected delivery of %q, got %+v", s.Text, f)
	}
	return f
}

// reads takes deliveries (ships that wait together come in one) until one
// has a ship matching ok, handling each.
func (r *packagesRig) reads(what string, ok func(ship.Ship) bool) {
	r.t.Helper()
	for !slices.ContainsFunc(r.seen, ok) {
		f := r.next(5 * time.Second)
		if f.Type != crew.FrameDelivery {
			r.t.Fatalf("expected %s, got %+v", what, f)
		}
		r.seen = append(r.seen, f.Delivery.Ships...)
		ack(r.conn, f)
		last := f.Delivery.Ships[len(f.Delivery.Ships)-1].ID
		r.eventually("the delivery to be handled", func() bool {
			return slices.ContainsFunc(r.history(), func(s ship.Ship) bool { return s.ID == last && s.Status == ship.StatusHandled })
		})
	}
}

// says is a person writing in the chat, and the agent handling it.
func (r *packagesRig) says(id, text string) {
	r.t.Helper()
	sent := r.inject(r.dock, "100", id, text)
	r.reads("the message "+text, func(s ship.Ship) bool { return s.ID == sent.ID })
}

// told is the agent reading how the request ended.
func (r *packagesRig) told(want string) {
	r.t.Helper()
	r.reads("the outcome "+want, func(s ship.Ship) bool {
		return s.SenderID == ship.SystemPackages && s.Conversation == r.conv && strings.Contains(s.Text, want)
	})
}

// restarted waits for the slot's n-th start and connects as its connector.
func (r *packagesRig) restarted(n int, image string) {
	r.t.Helper()
	r.eventually("the restart", func() bool { return r.starts() == n && r.slot(r.agent.ID, 1).State == hosting.SlotRunning })
	if got := r.rt.lastStart().Image; got != image {
		r.t.Fatalf("restarted on %s, want %s", got, image)
	}
	r.connect(r.port)
}

func (r *packagesRig) history() []ship.Ship {
	r.t.Helper()
	var out query.Paginated[ship.Ship]
	if code := r.admin(http.MethodGet, "/api/v1/conversations/"+r.conv.String()+"/ships", nil, &out); code != http.StatusOK {
		r.t.Fatalf("history: %d", code)
	}
	return out.Items
}

// Decided in Seaport only: the tool exists while the config says so, a "1"
// in the chat approves nothing, the config changes only once the image is
// built, the slot moves to it once idle, and the agent is told on the new one.
func TestPackageRequestPlatform(t *testing.T) {
	r := startPackages(t, "")
	if toolNames(t, r.mcp)["request_packages"] {
		t.Fatal("request_packages with package_requests off")
	}
	if code, _ := r.saveConfig(r.agent.ID, func(b map[string]any) { b["package_requests"] = "sometimes" }); code != http.StatusBadRequest {
		t.Fatalf("unknown mode: %d", code)
	}
	if code, _ := r.saveConfig(r.agent.ID, func(b map[string]any) { b["package_requests"] = "platform" }); code != http.StatusOK {
		t.Fatalf("mode on: %d", code)
	}
	if !toolNames(t, r.mcp)["request_packages"] {
		t.Fatal("no request_packages with package_requests on")
	}
	for name, args := range map[string]map[string]any{
		"none":                 {"packages": []string{}, "reason": "x"},
		"no reason":            {"packages": []string{"ffmpeg"}, "reason": " "},
		"an option":            {"packages": []string{"--allow-unauthenticated"}, "reason": "x"},
		"a removal":            {"packages": []string{"apt-"}, "reason": "x"},
		"a shell command":      {"packages": []string{"ffmpeg; id"}, "reason": "x"},
		"there already":        {"packages": []string{"jq"}, "reason": "x"},
		"unknown conversation": {"packages": []string{"ffmpeg"}, "reason": "x", "conversation_id": identity.NewConversationID().String()},
	} {
		if args["conversation_id"] == nil {
			args["conversation_id"] = r.conv.String()
		}
		if failed, msg, _ := tool(t, r.mcp, "request_packages", args); !failed {
			t.Errorf("%s: accepted (%s)", name, msg)
		}
	}

	events := r.openEvents("")
	before, version := r.machinePackages()
	q := r.request("Convertir los videos", "ffmpeg", "ffmpeg")
	next(t, events, hosting.EventPackages, nil)
	if q.State != hosting.PackagesPending || q.Approval != nil || !slices.Equal(q.Packages, []string{"ffmpeg"}) || q.AgentName != "worker" {
		t.Fatalf("request: %+v", q)
	}
	if failed, msg, _ := tool(t, r.mcp, "request_packages", map[string]any{"conversation_id": r.conv.String(), "packages": []string{"tree"}, "reason": "x"}); !failed || !strings.Contains(msg, "still open") {
		t.Fatalf("a second open request: %v %s", failed, msg)
	}

	// Nothing was asked in the chat, and nobody answers it there.
	for _, s := range r.history() {
		if s.Direction == ship.DirectionOut {
			t.Fatalf("asked in the chat: %q", s.Text)
		}
	}
	one := r.inject(r.dock, "100", "m2", "1")
	busy := r.takes(one)
	time.Sleep(300 * time.Millisecond)
	if got := r.get(q.ID); got.State != hosting.PackagesPending {
		t.Fatalf("a chat message decided it: %+v", got)
	}

	// Approved while the agent works: the image first, config untouched.
	if code := r.answer(q.ID, true); code != http.StatusOK {
		t.Fatalf("answer: %d", code)
	}
	r.eventually("the build", func() bool { return r.builds("ffmpeg") == 1 })
	if got, v := r.machinePackages(); !slices.Equal(got, before) || v != version {
		t.Fatalf("config changed before the image was built: v%d %v", v, got)
	}
	if code := r.answer(q.ID, false); code != http.StatusUnprocessableEntity {
		t.Fatalf("deciding twice: %d", code)
	}
	r.rt.results <- "sha256:img2"
	got := r.reaches(q.ID, hosting.PackagesRestarting)
	pkgs, v := r.machinePackages()
	if v != version+1 || got.ConfigVersion != v || !slices.Equal(pkgs, []string{"jq", "ffmpeg"}) {
		t.Fatalf("saved config: v%d %v, request %+v", v, pkgs, got)
	}
	if by := r.configOf(r.agent.ID).CreatedBy; !strings.Contains(by, "worker") || got.DecidedBy == "" || !strings.Contains(by, got.DecidedBy) || got.DecidedInChat {
		t.Fatalf("who decided: config %q, request %+v", by, got)
	}

	// It is working: the slot stays, and the agent isn't told yet.
	if f := r.next(400 * time.Millisecond); f.Type != "" {
		t.Fatalf("told before the restart: %+v", f)
	}
	if n := r.starts(); n != 1 || r.get(q.ID).State != hosting.PackagesRestarting {
		t.Fatalf("restarted a busy slot (%d starts)", n)
	}
	ack(r.conn, busy)
	r.reaches(q.ID, hosting.PackagesDone)
	r.restarted(2, "sha256:img2")
	r.told("installed: ffmpeg")

	var list struct {
		Items []hosting.PackageRequest `json:"items"`
	}
	base := "/api/v1/package-requests?agent_id=" + r.agent.ID.String()
	if code := r.admin(http.MethodGet, base, nil, &list); code != http.StatusOK || len(list.Items) != 1 || list.Items[0].EndedAt == nil {
		t.Fatalf("list: %d %+v", code, list)
	}
	list.Items = nil
	if code := r.admin(http.MethodGet, base+"&open=true", nil, &list); code != http.StatusOK || len(list.Items) != 0 {
		t.Fatalf("open: %d %+v", code, list)
	}
}

// Asked in the chat too: the answer there counts, once; the approvals
// routes (ships:write) never decide it, and Seaport's own answer closes the
// chat's question.
func TestPackageRequestInChat(t *testing.T) {
	r := startPackages(t, "conversation")
	q := r.request("Convertir los videos", "ffmpeg")
	if q.Approval == nil {
		t.Fatalf("not asked in the chat: %+v", q)
	}
	if card := r.history()[0]; card.Direction != ship.DirectionOut || !strings.Contains(card.Text, "ffmpeg") ||
		!strings.Contains(card.Text, "1. "+ship.PackagesInstall) || !strings.Contains(card.Text, "Convertir los videos") {
		t.Fatalf("card: %+v", card)
	}
	approval := "/api/v1/approvals/" + q.Approval.String()
	if code := r.admin(http.MethodPost, approval+"/answer", map[string]string{"option": ship.PackagesInstall}, nil); code != http.StatusForbidden {
		t.Fatalf("answered through the approvals route: %d", code)
	}
	if code := r.admin(http.MethodPost, approval+"/cancel", nil, nil); code != http.StatusForbidden {
		t.Fatalf("cancelled through the approvals route: %d", code)
	}

	// No, in the chat: the config stays and the agent hears it.
	_, version := r.machinePackages()
	r.says("m2", "2")
	got := r.reaches(q.ID, hosting.PackagesDenied)
	if !got.DecidedInChat || !strings.Contains(got.DecidedBy, "Ana") {
		t.Fatalf("denied by: %+v", got)
	}
	r.told("denied by")
	if _, v := r.machinePackages(); v != version || r.builds("ffmpeg") != 0 {
		t.Fatalf("denied, but config v%d and %d builds", v, r.builds("ffmpeg"))
	}

	// Yes in Seaport: the chat's question is answered with it.
	q = r.request("Ver la carpeta", "tree")
	if code := r.answer(q.ID, true); code != http.StatusOK {
		t.Fatalf("answer: %d", code)
	}
	if a := r.approval(*q.Approval); a.Status != ship.ApprovalAnswered || a.Answer == nil || *a.Answer != ship.PackagesInstall {
		t.Fatalf("the chat's question: %+v", a)
	}
	r.says("m3", "2")
	r.rt.results <- "sha256:img2"
	if got := r.reaches(q.ID, hosting.PackagesDone); got.DecidedInChat {
		t.Fatalf("decided in Seaport: %+v", got)
	}
	r.restarted(2, "sha256:img2")
	r.told("installed: tree")

	// Yes in the chat.
	q = r.request("Convertir los videos", "ffmpeg")
	r.says("m4", "1")
	r.rt.results <- "sha256:img3"
	if got := r.reaches(q.ID, hosting.PackagesDone); !got.DecidedInChat {
		t.Fatalf("decided in the chat: %+v", got)
	}
	if pkgs, _ := r.machinePackages(); !slices.Equal(pkgs, []string{"jq", "tree", "ffmpeg"}) {
		t.Fatalf("packages: %v", pkgs)
	}
}

// The owner takes the decision back from the chat while a request waits: its
// question closes, a "1" there installs nothing and Seaport still decides.
func TestPackageRequestChatNoLongerDecides(t *testing.T) {
	r := startPackages(t, "conversation")
	q := r.request("Convertir los videos", "ffmpeg")
	// One question of the agent at a time: "1" must mean one thing.
	if _, refused := ask(t, r.mcp, r.conv, "¿Publico?", 0, "Sí", "No"); !refused {
		t.Fatal("a second question while the packages wait")
	}
	// A conversation of a dock the agent isn't on is not its to ask in.
	other := r.inject(r.openDock("other"), "200", "o1", "hola")
	if failed, msg, _ := tool(t, r.mcp, "request_packages", map[string]any{"conversation_id": other.Conversation.String(),
		"packages": []string{"tree"}, "reason": "x"}); !failed || !strings.Contains(msg, "not found") {
		t.Fatalf("asked in another dock's conversation: %v %s", failed, msg)
	}

	if code, _ := r.saveConfig(r.agent.ID, func(b map[string]any) { b["package_requests"] = "platform" }); code != http.StatusOK {
		t.Fatalf("mode: %d", code)
	}
	r.eventually("the question to close", func() bool {
		return r.approval(*q.Approval).Status == ship.ApprovalCancelled && r.get(q.ID).Approval == nil
	})
	r.says("m2", "1")
	time.Sleep(300 * time.Millisecond)
	if got := r.get(q.ID); got.State != hosting.PackagesPending || r.builds("ffmpeg") != 0 {
		t.Fatalf("the chat still decided: %+v", got)
	}
	if code := r.answer(q.ID, false); code != http.StatusOK {
		t.Fatalf("answer in Seaport: %d", code)
	}
	if got := r.reaches(q.ID, hosting.PackagesDenied); got.DecidedInChat {
		t.Fatalf("decided: %+v", got)
	}
	r.told("denied by")
}

// Two people answer at once: one wins, the other hears it was decided.
func TestPackageRequestAnswersRace(t *testing.T) {
	for _, mode := range []string{"platform", "conversation"} {
		t.Run(mode, func(t *testing.T) {
			r := startPackages(t, mode)
			q := r.request("Convertir los videos", "ffmpeg")
			codes := make(chan [2]int, 2)
			for i, install := range []bool{true, false} {
				go func() {
					codes <- [2]int{i, r.answer(q.ID, install)}
				}()
			}
			won := -1
			for range 2 {
				switch c := <-codes; {
				case c[1] == http.StatusOK && won < 0:
					won = c[0]
				case c[1] != http.StatusUnprocessableEntity:
					t.Fatalf("answer %d: %d", c[0], c[1])
				}
			}
			want := hosting.PackagesBuilding
			if won == 1 {
				want = hosting.PackagesDenied
			}
			if got := r.get(q.ID); won < 0 || got.State != want {
				t.Fatalf("answer %d won, but %+v", won, got)
			}
			r.rt.results <- "sha256:img2" // lets a build end
		})
	}
}

// Nobody decides: what the agent asks for is built and installed at once,
// and the config says it was automatic. A build that fails is told and
// changes nothing.
func TestPackageRequestAuto(t *testing.T) {
	r := startPackages(t, "auto")
	_, version := r.machinePackages()
	failed, msg, out := tool(t, r.mcp, "request_packages", map[string]any{"conversation_id": r.conv.String(), "packages": []string{"ffmpeg"}, "reason": "Convertir los videos"})
	if failed || out["status"] != "building" || out["asked_in_chat"] != false || out["expires_at"] != nil {
		t.Fatalf("request_packages: %s %+v", msg, out)
	}
	id, err := identity.ParsePackageRequestID(out["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	r.eventually("the build", func() bool { return r.builds("ffmpeg") == 1 })
	if q := r.get(id); !q.Automatic || q.DecidedBy != "" || q.DecidedAt == nil || q.Approval != nil || q.State != hosting.PackagesBuilding {
		t.Fatalf("request: %+v", q)
	}
	if code := r.answer(id, false); code != http.StatusUnprocessableEntity {
		t.Fatalf("denying an automatic one: %d", code)
	}
	if _, v := r.machinePackages(); v != version {
		t.Fatalf("config changed before the image was built: v%d", v)
	}
	r.rt.results <- "sha256:img2"
	r.reaches(id, hosting.PackagesDone)
	r.restarted(2, "sha256:img2")
	r.told("installed: ffmpeg")
	pkgs, v := r.machinePackages()
	if by := r.configOf(r.agent.ID).CreatedBy; v != version+1 || !slices.Equal(pkgs, []string{"jq", "ffmpeg"}) || by != "worker (instalación automática)" {
		t.Fatalf("saved config: v%d %v by %q", v, pkgs, by)
	}
	for _, s := range r.history() {
		if s.Direction == ship.DirectionOut {
			t.Fatalf("asked in the chat: %q", s.Text)
		}
	}

	r.rt.results <- "fail:E: Unable to locate package ffmpegg"
	q := r.request("Convertir los videos", "ffmpegg")
	r.reaches(q.ID, hosting.PackagesFailed)
	r.told(`no package "ffmpegg"`)
	if _, now := r.machinePackages(); now != v {
		t.Fatalf("a failed build changed the config: v%d", now)
	}
}

// The mode is what approves: turned off while the image is built, nothing is
// installed until a person retries it (then it is theirs); turned on while a
// request waits for a person, it needs nobody any more and its question in
// the chat closes.
func TestPackageRequestAutoSwitched(t *testing.T) {
	r := startPackages(t, "auto")
	mode := func(m string) {
		t.Helper()
		if code, _ := r.saveConfig(r.agent.ID, func(b map[string]any) { b["package_requests"] = m }); code != http.StatusOK {
			t.Fatalf("mode %q: %d", m, code)
		}
	}
	q := r.request("Convertir los videos", "ffmpeg")
	r.eventually("the build", func() bool { return r.builds("ffmpeg") == 1 })
	mode("")
	r.rt.results <- "sha256:img2"
	got := r.reaches(q.ID, hosting.PackagesFailed)
	if pkgs, _ := r.machinePackages(); !slices.Equal(pkgs, []string{"jq"}) || !strings.Contains(got.Detail, "without approval") {
		t.Fatalf("installed with the mode off: %v, %+v", pkgs, got)
	}
	r.told("without approval")
	if code := r.admin(http.MethodPost, "/api/v1/package-requests/"+q.ID.String()+"/retry", nil, nil); code != http.StatusOK {
		t.Fatalf("retry: %d", code)
	}
	if got = r.reaches(q.ID, hosting.PackagesDone); got.Automatic || got.DecidedBy == "" {
		t.Fatalf("a person's retry: %+v", got)
	}
	r.restarted(2, "sha256:img2")
	r.told("[packages] installed: ffmpeg") // not "could not be installed: ffmpeg", read before

	mode("conversation")
	q = r.request("Ver la carpeta", "tree")
	if q.State != hosting.PackagesPending || q.Approval == nil {
		t.Fatalf("not asked in the chat: %+v", q)
	}
	mode("auto")
	r.rt.results <- "sha256:img3"
	if got = r.reaches(q.ID, hosting.PackagesDone); !got.Automatic || got.Approval != nil {
		t.Fatalf("after the mode was turned on: %+v", got)
	}
}

// A build that fails changes nothing and says which package doesn't exist;
// retried, a config someone saves meanwhile keeps both changes.
func TestPackageRequestFailsAndRetries(t *testing.T) {
	r := startPackages(t, "platform")
	_, version := r.machinePackages()
	q := r.request("Convertir los videos", "ffmpegg")
	if code := r.admin(http.MethodPost, "/api/v1/package-requests/"+q.ID.String()+"/retry", nil, nil); code != http.StatusUnprocessableEntity {
		t.Fatalf("retry of a pending one: %d", code)
	}
	r.rt.results <- "fail:E: Unable to locate package ffmpegg"
	if code := r.answer(q.ID, true); code != http.StatusOK {
		t.Fatalf("answer: %d", code)
	}
	got := r.reaches(q.ID, hosting.PackagesFailed)
	if got.UnknownPackage != "ffmpegg" || !strings.Contains(got.Log, "Unable to locate") {
		t.Fatalf("failed: %+v", got)
	}
	r.told(`no package "ffmpegg"`)
	if pkgs, v := r.machinePackages(); v != version || !slices.Equal(pkgs, []string{"jq"}) || r.starts() != 1 {
		t.Fatalf("a failed build changed something: v%d %v, %d starts", v, pkgs, r.starts())
	}

	// Not while the agent has a newer one open.
	newer := r.request("Ver la carpeta", "tree")
	if code := r.admin(http.MethodPost, "/api/v1/package-requests/"+q.ID.String()+"/retry", nil, nil); code != http.StatusUnprocessableEntity {
		t.Fatalf("retry with a newer one open: %d", code)
	}
	if code := r.answer(newer.ID, false); code != http.StatusOK {
		t.Fatalf("deny the newer one: %d", code)
	}
	r.told("denied by")

	n := r.builds("ffmpegg")
	if code := r.admin(http.MethodPost, "/api/v1/package-requests/"+q.ID.String()+"/retry", nil, nil); code != http.StatusOK {
		t.Fatalf("retry: %d", code)
	}
	r.eventually("the build again", func() bool { return r.builds("ffmpegg") == n+1 })
	if code, _ := r.saveConfig(r.agent.ID, func(b map[string]any) {
		b["instructions"], b["machine"] = "Sé breve.", map[string]any{"packages": []string{"jq", "tree"}}
	}); code != http.StatusOK {
		t.Fatalf("save meanwhile: %d", code)
	}
	for _, img := range []string{"sha256:a", "sha256:b", "sha256:c"} { // the first, the one of both, the edited config's own
		r.rt.results <- img
	}
	r.reaches(q.ID, hosting.PackagesDone)
	c := r.configOf(r.agent.ID)
	if pkgs := machineOf(t, c).Packages; c.Instructions != "Sé breve." || !slices.Equal(pkgs, []string{"jq", "tree", "ffmpegg"}) {
		t.Fatalf("both changes: %q %v", c.Instructions, pkgs)
	}
}

// The port stops with the request pending, then building: the next one goes
// on from there, and the agent is told once. A request nobody decides
// expires.
func TestPackageRequestSurvivesRestart(t *testing.T) {
	r := startPackages(t, "platform")
	again := func() {
		t.Helper()
		r.stop()
		r.port = joinPort(t, packagesConfig, bootstrap.Options{Runtime: r.rt, SupervisePeriod: 100 * time.Millisecond})
		r.connect(r.port)
	}
	q := r.request("Convertir los videos", "ffmpeg")
	again()
	if code := r.answer(q.ID, true); code != http.StatusOK {
		t.Fatalf("answer: %d", code)
	}
	r.eventually("the build", func() bool { return r.builds("ffmpeg") == 1 })
	again() // the build is interrupted, not failed
	r.eventually("the build on the new port", func() bool { return r.builds("ffmpeg") == 2 })
	r.rt.results <- "sha256:img2"
	r.reaches(q.ID, hosting.PackagesDone)
	r.restarted(2, "sha256:img2")
	r.told("installed: ffmpeg")
	again()
	if f := r.next(500 * time.Millisecond); f.Type != "" {
		t.Fatalf("told twice: %+v", f)
	}

	q = r.request("Ver la carpeta", "tree")
	db, err := bootstrap.OpenDB(context.Background(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(context.Background(), `UPDATE package_requests SET expires_at = now() - interval '1 second' WHERE id = $1`, q.ID); err != nil {
		t.Fatal(err)
	}
	r.reaches(q.ID, hosting.PackagesExpired)
	r.told("nobody decided in time")
	if code := r.answer(q.ID, true); code != http.StatusUnprocessableEntity {
		t.Fatalf("answering an expired one: %d", code)
	}
}
