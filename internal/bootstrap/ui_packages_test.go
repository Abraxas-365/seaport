package bootstrap_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Abraxas-365/seaport/internal/crew"
	"github.com/Abraxas-365/seaport/internal/hosting"
	"github.com/Abraxas-365/seaport/internal/ship"
)

// TestUIPackages drives a hosted agent's package requests in a real browser
// (web/e2e/tests/packages.spec.ts): the port with a fake container engine,
// whose builds and connector the spec steers through a control server.
// Opt-in like TestUI.
func TestUIPackages(t *testing.T) {
	if os.Getenv("SEAPORT_TEST_UI") != "1" {
		t.Skip("set SEAPORT_TEST_UI=1 to run the browser tests (needs Node, Chromium and `cd web && pnpm build`)")
	}
	ci := os.Getenv("CI") != ""
	npx, err := exec.LookPath("npx")
	if err != nil {
		if ci {
			t.Fatal("npx not found")
		}
		t.Skip("npx not found: install Node to run the browser tests")
	}
	webDir, err := filepath.Abs(filepath.Join("..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(webDir, "dist", "index.html")); err != nil {
		t.Fatal("web/dist/index.html is missing: run `cd web && pnpm build` first (the port embeds the build)")
	}

	r := startPackages(t, "platform")
	var working *ship.Ship
	var held crew.Frame
	steps := map[string]func(body []byte){
		// The agent asks for packages.
		"/ask": func(body []byte) {
			var in struct {
				Packages []string `json:"packages"`
				Reason   string   `json:"reason"`
			}
			if err := json.Unmarshal(body, &in); err != nil {
				t.Fatal(err)
			}
			r.request(in.Reason, in.Packages...)
		},
		// The agent takes a message and keeps working on it.
		"/work": func([]byte) {
			s := r.inject(r.dock, "100", "busy", "¿cómo va el video?")
			held, working = r.takes(s), &s
		},
		// It finishes that message.
		"/finish": func([]byte) {
			if working == nil {
				t.Fatal("finish without work")
			}
			ack(r.conn, held)
			working = nil
		},
		// The build going on ends as the body says ("sha256:…" or "fail:…").
		"/build": func(body []byte) { r.rt.results <- string(body) },
		// The restarted slot's connector comes up.
		"/connect": func([]byte) {
			r.eventually("the restart", func() bool { return r.slot(r.agent.ID, 1).State == hosting.SlotRunning })
			r.connect(r.port)
		},
	}
	// Steps run here, on the test's goroutine: they may fail the test.
	type step struct {
		run  func([]byte)
		body []byte
		done chan struct{}
	}
	queue := make(chan step)
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		run, ok := steps[req.URL.Path]
		if !ok {
			http.NotFound(w, req)
			return
		}
		body, _ := io.ReadAll(req.Body)
		s := step{run, body, make(chan struct{})}
		select {
		case queue <- s:
		case <-req.Context().Done():
			return
		}
		select {
		case <-s.done:
		case <-req.Context().Done():
		}
	}))
	t.Cleanup(control.Close)

	cmd := exec.CommandContext(t.Context(), npx, "playwright", "test", "tests/packages.spec.ts")
	cmd.Dir = filepath.Join(webDir, "e2e")
	cmd.Env = append(os.Environ(), "SEAPORT_UI_URL="+r.srv.URL, "SEAPORT_UI_TOKEN="+adminToken,
		"SEAPORT_UI_PACKAGES_CONTROL="+control.URL, "SEAPORT_UI_PACKAGES_AGENT="+r.agent.ID.String(),
		"SEAPORT_UI_PACKAGES_CONVERSATION="+r.conv.String())
	cmd.WaitDelay = 5 * time.Second
	var out bytes.Buffer
	w := io.MultiWriter(lineLog{t}, &out)
	cmd.Stdout, cmd.Stderr = w, w
	ended := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { ended <- cmd.Wait() }()
	for {
		select {
		case s := <-queue:
			s.run(s.body)
			close(s.done)
		case err := <-ended:
			if err == nil {
				return
			}
			if !ci && strings.Contains(out.String(), "Executable doesn't exist") {
				t.Skip("Chromium is not installed: run `cd web && npx playwright install chromium`")
			}
			t.Fatalf("playwright failed: %v (traces of failures are in web/e2e/test-results)", err)
		}
	}
}
