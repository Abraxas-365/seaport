package hosting

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func linkCall(t *testing.T, method string, params map[string]any) (forward, answer []byte) {
	t.Helper()
	msg, _ := json.Marshal(map[string]any{"id": 7, "method": method, "params": params, "sessionId": "S1"})
	f, a, err := LinkCDP(msg)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return f, a
}

// TestLinkCDP: a takeover link's viewer reaches what its page does and
// nothing that reads the profile (cookies, storage, scripts) or leaves
// the web (file://, chrome://, the slot's own loopback).
func TestLinkCDP(t *testing.T) {
	allowed := []struct {
		method string
		params map[string]any
	}{
		{"Target.getTargets", nil},
		{"Target.attachToTarget", map[string]any{"targetId": "T", "flatten": true}},
		{"Target.createTarget", map[string]any{"url": "about:blank"}},
		{"Target.createTarget", map[string]any{"url": "https://app.example.com/login"}},
		{"Page.startScreencast", map[string]any{"format": "jpeg", "quality": 70, "maxWidth": 800, "maxHeight": 600, "everyNthFrame": 1}},
		{"Page.navigate", map[string]any{"url": "https://app.example.com/"}},
		{"Page.navigate", map[string]any{"url": "http://example.com:8080/x"}},
		{"Page.reload", map[string]any{}},
		{"Input.dispatchMouseEvent", map[string]any{"type": "mouseWheel", "x": 1, "y": 2, "deltaX": 0, "deltaY": 30}},
		{"Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": "a", "code": "KeyA", "text": "a", "windowsVirtualKeyCode": 65}},
		{"Input.insertText", map[string]any{"text": "hola"}},
		{"Runtime.evaluate", map[string]any{"expression": EditableFocus, "returnByValue": true}},
	}
	for _, c := range allowed {
		f, a := linkCall(t, c.method, c.params)
		if a != nil || f == nil {
			t.Errorf("%s %v refused: %s", c.method, c.params, a)
			continue
		}
		var m linkMessage
		if err := json.Unmarshal(f, &m); err != nil || m.ID != 7 || m.Method != c.method || m.SessionID != "S1" || len(m.Params) != len(c.params) {
			t.Errorf("%s forwarded as %s", c.method, f)
		}
	}
	refused := []struct {
		method string
		params map[string]any
	}{
		{"Storage.getCookies", nil},
		{"Network.getAllCookies", nil},
		{"Network.deleteCookies", map[string]any{"name": "sid"}},
		{"Runtime.evaluate", map[string]any{"expression": "document.cookie"}},
		{"Runtime.evaluate", map[string]any{"expression": EditableFocus, "returnByValue": true, "contextId": 2}},
		{"Runtime.evaluate", map[string]any{"returnByValue": true}},
		{"Page.navigate", map[string]any{"url": "file:///proc/self/environ"}},
		{"Page.navigate", map[string]any{"url": "chrome://settings"}},
		{"Page.navigate", map[string]any{"url": "javascript:alert(1)"}},
		{"Page.navigate", map[string]any{"url": "http://127.0.0.1:9222/json"}},
		{"Page.navigate", map[string]any{"url": "http://localhost:9222/"}},
		{"Page.navigate", map[string]any{"url": "http://[::1]/"}},
		{"Page.navigate", map[string]any{"url": "http://[::ffff:127.0.0.1]/"}},
		{"Page.navigate", map[string]any{"url": "http://127.1/"}},
		{"Page.navigate", map[string]any{"url": "http://2130706433/"}},
		{"Page.navigate", map[string]any{"url": "http://0x7f.0.0.1/"}},
		{"Page.navigate", map[string]any{"url": "http://10.0.0.5/"}},
		{"Page.navigate", map[string]any{"url": "http://169.254.169.254/latest/meta-data"}},
		{"Page.navigate", map[string]any{"url": "https://app.example.com/", "frameId": "F"}},
		{"Page.navigate", map[string]any{}},
		{"Target.createTarget", map[string]any{"url": "file:///etc/passwd"}},
		{"Target.createTarget", map[string]any{"url": "https://example.com", "browserContextId": "C"}},
		{"Target.createTarget", nil},
		{"Browser.close", nil},
		{"Page.captureScreenshot", nil},
		{"DOM.getDocument", nil},
		{"Fetch.enable", nil},
	}
	for _, c := range refused {
		f, a := linkCall(t, c.method, c.params)
		if f != nil || a == nil {
			t.Errorf("%s %v went through: %s", c.method, c.params, f)
			continue
		}
		var e struct {
			ID        int64  `json:"id"`
			SessionID string `json:"sessionId"`
			Error     struct {
				Code int `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(a, &e); err != nil || e.ID != 7 || e.SessionID != "S1" || e.Error.Code == 0 {
			t.Errorf("%s answered %s", c.method, a)
		}
	}
	for _, bad := range []string{``, `[]`, `{"id":1}`, `{"method":3}`, `not json`} {
		if _, _, err := LinkCDP([]byte(bad)); err == nil {
			t.Errorf("%q is a command", bad)
		}
	}
	// The re-encoding drops what wasn't checked: a duplicate key read
	// differently downstream never reaches the browser.
	f, _, err := LinkCDP([]byte(`{"id":1,"method":"Page.navigate","params":{"url":"file:///x","url":"https://example.com/"},"extra":1}`))
	if err != nil || f == nil || strings.Contains(string(f), "file:") || strings.Contains(string(f), "extra") {
		t.Fatalf("duplicate key: %s %v", f, err)
	}
}

// TestLinkViewerScriptMatchesWeb: the one script a link's viewer may run
// is the web's editableFocus (web/src/lib/touch.ts), character for
// character.
func TestLinkViewerScriptMatchesWeb(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "lib", "touch.ts"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	const decl = "export const editableFocus = `"
	i := strings.Index(src, decl)
	if i < 0 {
		t.Fatal("touch.ts has no editableFocus")
	}
	rest := src[i+len(decl):]
	if web := rest[:strings.Index(rest, "`")]; web != EditableFocus {
		t.Fatalf("web/src/lib/touch.ts editableFocus differs from hosting.EditableFocus:\n%s\n---\n%s", web, EditableFocus)
	}
}

// FuzzLinkCDP: whatever the web sends, LinkCDP forwards only an allowed
// method with allowed parameters, re-encoded, or answers it, or refuses
// the message; never both, never a panic.
func FuzzLinkCDP(f *testing.F) {
	for _, s := range []string{
		`{"id":1,"method":"Page.navigate","params":{"url":"https://example.com/"}}`,
		`{"id":2,"method":"Storage.getCookies"}`,
		`{"id":3,"method":"Runtime.evaluate","params":{"expression":"1"}}`,
		`{"id":4,"method":"Page.navigate","params":{"url":"file:///x","url":"https://a.example/"}}`,
		`{"id":5,"method":"Input.insertText","params":{"text":"x"},"sessionId":"S"}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, msg []byte) {
		forward, answer, err := LinkCDP(msg)
		if err != nil {
			if forward != nil || answer != nil {
				t.Fatal("an error with a message")
			}
			return
		}
		if (forward == nil) == (answer == nil) {
			t.Fatalf("forward %q and answer %q", forward, answer)
		}
		if forward == nil {
			return
		}
		var m linkMessage
		if err := json.Unmarshal(forward, &m); err != nil {
			t.Fatalf("forwarded bad JSON %q", forward)
		}
		allowed, ok := linkMethods[m.Method]
		if !ok {
			t.Fatalf("forwarded %s", m.Method)
		}
		for k, v := range m.Params {
			check, ok := allowed[k]
			if !ok || (check != nil && !check(v)) {
				t.Fatalf("forwarded %s %s=%s", m.Method, k, v)
			}
		}
		// What is forwarded reads the same again.
		again, ans, err := LinkCDP(forward)
		if err != nil || ans != nil || string(again) != string(forward) {
			t.Fatalf("forward isn't stable: %q → %q", forward, again)
		}
	})
}
