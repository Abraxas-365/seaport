package connector

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Abraxas-365/seaport/internal/agent"
	"github.com/Abraxas-365/seaport/internal/connector/acptest"
)

// The relay reaches the profile's MCP servers through the slot's proxy, at
// exactly the address the profile gives, with the harness's headers and
// streaming the answer; a server that can't be reached is a 502 and an
// unknown name a 404.
func TestRelayReachesTheProfilesServersThroughTheProxy(t *testing.T) {
	more := make(chan struct{})
	var proxied atomic.Int32
	// The proxy resolves the names the slot can't.
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied.Add(1)
		if user, pass, _ := (&http.Request{Header: http.Header{"Authorization": r.Header["Proxy-Authorization"]}}).BasicAuth(); user != "slot" || pass != "token" {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		if r.URL.Host != "tracker.example.com" {
			panic(http.ErrAbortHandler)
		}
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Mcp-Session-Id", "s1")
		_, _ = io.WriteString(w, strings.Join([]string{r.Method, r.Host, r.URL.RequestURI(), r.Header.Get("X-Key"), string(body)}, " ")+"\n")
		_ = http.NewResponseController(w).Flush()
		<-more
		_, _ = io.WriteString(w, "end\n")
	}))
	t.Cleanup(proxy.Close)
	at, _ := url.Parse(proxy.URL)
	at.User = url.UserPassword("slot", "token")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	relay, err := startRelay(ctx, "http://127.0.0.1:1", http.ProxyURL(at))
	if err != nil {
		t.Fatal(err)
	}

	post := func(u string) *http.Response {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(`{"id":1}`))
		req.Header.Set("X-Key", "k")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}
	u := relay.serverURL("tracker", "http://tracker.example.com/v1/mcp?team=a")
	if u != relay.base+"/servers/tracker" {
		t.Fatalf("url: %s", u)
	}
	resp := post(u)
	lines := bufio.NewReader(resp.Body)
	if first, _ := lines.ReadString('\n'); first != "POST tracker.example.com /v1/mcp?team=a k {\"id\":1}\n" {
		t.Fatalf("first line, before the answer ended: %q", first)
	}
	close(more)
	if last, _ := lines.ReadString('\n'); last != "end\n" || resp.Header.Get("Mcp-Session-Id") != "s1" {
		t.Fatalf("rest: %q %v", last, resp.Header)
	}

	if resp := post(relay.serverURL("gone", "http://gone.example.com/mcp")); resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("a server that can't be reached: %d", resp.StatusCode)
	}
	n := proxied.Load()
	if resp := post(relay.base + "/servers/other"); resp.StatusCode != http.StatusNotFound || proxied.Load() != n {
		t.Fatalf("a server the profile doesn't name: %d", resp.StatusCode)
	}
}

// An MCP server of the profile that doesn't start costs the session its
// tools, not the conversation: new and resumed sessions open without it,
// and the agent is told once.
func TestADeadMCPServerDoesNotSilenceTheAgent(t *testing.T) {
	kit := &agent.Kit{Name: "pm", MCPServers: []agent.MCPServer{
		{Name: "down", URL: "https://down.example.com/mcp"},
		{Name: "docs", URL: "https://docs.example.com/mcp"},
		{Name: "gone", URL: "https://gone.example.com/mcp"},
	}}
	cfg, log := echoConfig(t, "http,resume", acptest.EnvDeadMCP+"=down,gone")
	cfg.RelayMCP = func(name, _ string) string { return "http://127.0.0.1:1/servers/" + name }
	d := deliveryOf("x")
	turn := func(a *Agent) {
		t.Helper()
		if got, err := a.Prompt(context.Background(), d.Conversation.Thread, "[2026-01-02 15:04] Ana: x", nil, nil); err != nil || got != "echo: x" {
			t.Fatalf("turn: %q %v", got, err)
		}
	}
	a := startEcho(t, cfg, kit)
	a.SetMCPURL("http://127.0.0.1:1/mcp")
	if s := a.mcpServers(); s[1].Http.Url != "http://127.0.0.1:1/servers/down" {
		t.Fatalf("not relayed: %+v", s[1].Http)
	}
	turn(a)
	turn(a)
	a.Stop()
	b := startEcho(t, cfg, kit)
	b.SetMCPURL("http://127.0.0.1:1/mcp")
	turn(b)

	records := acptest.ReadLog(log)
	if n := acptest.Of(records, "new"); len(n) != 1 {
		t.Fatalf("new sessions: %+v", n)
	}
	if r := acptest.Of(records, "resume"); len(r) != 1 {
		t.Fatalf("the saved session was not resumed: %+v", r)
	}
	setups := acptest.Of(records, "setup")
	if len(setups) != 6 || strings.Join(setups[2].MCP, ",") != "seaport,docs" || strings.Join(setups[5].MCP, ",") != "seaport,docs" {
		t.Fatalf("setups: %+v", setups)
	}
	var told []bool
	for _, p := range acptest.Of(records, "prompt") {
		told = append(told, strings.Contains(p.Text, "did not start, so their tools are missing for now: down, gone."))
	}
	if len(told) != 3 || !told[0] || told[1] || !told[2] {
		t.Fatalf("told: %v", told)
	}
}

// Seaport's own server is not optional: a session refused for it fails.
func TestASessionNeedsSeaportsServer(t *testing.T) {
	cfg, _ := echoConfig(t, "http", acptest.EnvDeadMCP+"=seaport")
	a := startEcho(t, cfg, &agent.Kit{Name: "pm"})
	a.SetMCPURL("http://127.0.0.1:1/mcp")
	if _, err := a.Prompt(context.Background(), deliveryOf("x").Conversation.Thread, "x", nil, nil); err == nil {
		t.Fatal("the session opened without Seaport's server")
	}
	if _, err := os.Stat(filepath.Dir(cfg.SessionsFile)); err == nil {
		t.Fatal("a session was saved")
	}
}
