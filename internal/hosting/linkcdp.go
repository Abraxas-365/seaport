package hosting

import (
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"strings"
)

// A takeover link's viewer (GET /takeover/browser) is driven by whoever
// holds the link, with no Seaport identity, so it doesn't get raw CDP like
// the admin viewer: LinkCDP lets through only what the link's page does
// (screencast, input, tabs, navigation to web pages and the one script
// that asks whether the focus takes typing). Cookies, storage, arbitrary
// scripts and file:// or chrome:// pages stay out of reach.

// EditableFocus is the one expression a link's viewer may evaluate:
// whether the page's focused element takes typing (the web's
// editableFocus, web/src/lib/touch.ts, the same text:
// TestLinkViewerScriptMatchesWeb).
const EditableFocus = `(() => {
  let e = document.activeElement
  while (e && e.shadowRoot && e.shadowRoot.activeElement) e = e.shadowRoot.activeElement
  if (!e) return false
  if (e.isContentEditable) return true
  const t = e.tagName
  if (t === "TEXTAREA" || t === "IFRAME" || t === "SELECT") return t !== "SELECT"
  if (t !== "INPUT") return false
  return !["button", "checkbox", "radio", "submit", "reset", "file", "image", "color", "range", "hidden"].includes(e.type)
})()`

// linkParam checks one parameter's raw JSON value (nil: any value).
type linkParam func(raw json.RawMessage) bool

// linkMethods are the CDP methods a link's viewer may call and, for each,
// the parameters it may pass.
var linkMethods = map[string]map[string]linkParam{
	"Target.getTargets":           {},
	"Target.setDiscoverTargets":   {"discover": nil},
	"Target.attachToTarget":       {"targetId": nil, "flatten": nil},
	"Target.detachFromTarget":     {"sessionId": nil},
	"Target.activateTarget":       {"targetId": nil},
	"Target.getTargetInfo":        {"targetId": nil},
	"Target.createTarget":         {"url": webURL(true)},
	"Page.enable":                 {},
	"Page.startScreencast":        {"format": nil, "quality": nil, "maxWidth": nil, "maxHeight": nil, "everyNthFrame": nil},
	"Page.stopScreencast":         {},
	"Page.screencastFrameAck":     {"sessionId": nil},
	"Page.navigate":               {"url": webURL(false)},
	"Page.reload":                 {"ignoreCache": nil},
	"Page.getNavigationHistory":   {},
	"Page.navigateToHistoryEntry": {"entryId": nil},
	"Input.dispatchMouseEvent": {"type": nil, "x": nil, "y": nil, "modifiers": nil, "button": nil, "buttons": nil,
		"clickCount": nil, "deltaX": nil, "deltaY": nil, "pointerType": nil},
	"Input.dispatchKeyEvent": {"type": nil, "modifiers": nil, "text": nil, "unmodifiedText": nil, "key": nil, "code": nil,
		"windowsVirtualKeyCode": nil, "nativeVirtualKeyCode": nil, "autoRepeat": nil, "isKeypad": nil, "location": nil},
	"Input.insertText": {"text": nil},
	"Runtime.evaluate": {"expression": exactly(EditableFocus), "returnByValue": nil},
}

// webURL: an http(s) address of a site (or about:blank, a new tab, when
// blank); never the slot itself (localhost, loopback, private or
// link-local addresses: the browser's own CDP port listens on loopback).
func webURL(blank bool) linkParam {
	return func(raw json.RawMessage) bool {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return false
		}
		if blank && s == "about:blank" {
			return true
		}
		u, err := url.Parse(s)
		if err != nil || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) || u.Hostname() == "" {
			return false
		}
		host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
		if host == "localhost" || strings.HasSuffix(host, ".localhost") {
			return false
		}
		if ip, err := netip.ParseAddr(host); err == nil {
			ip = ip.Unmap()
			return !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsUnspecified() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast()
		}
		// A host ending in a number is an IPv4 address to the browser in
		// forms netip doesn't take (127.1, 2130706433, 0x7f.0.0.1): refused.
		last := host[strings.LastIndex(host, ".")+1:]
		return last != "" && strings.ContainsFunc(last, func(r rune) bool { return r < '0' || r > '9' }) && !strings.HasPrefix(last, "0x")
	}
}

func exactly(want string) linkParam {
	return func(raw json.RawMessage) bool {
		var s string
		return json.Unmarshal(raw, &s) == nil && s == want
	}
}

// linkMessage is a CDP command from the web; it is forwarded re-encoded
// from these fields, so what the browser reads is what was checked
// (duplicate keys, unknown fields).
type linkMessage struct {
	ID        int64                      `json:"id"`
	Method    string                     `json:"method"`
	Params    map[string]json.RawMessage `json:"params,omitempty"`
	SessionID string                     `json:"sessionId,omitempty"`
}

// ErrLinkCDP is a message that isn't a CDP command: the viewer closes.
var ErrLinkCDP = errors.New("the link's viewer sent something that isn't a CDP command")

// LinkCDP checks one message a link's viewer sends to the browser: the
// command to forward, or the CDP error to answer it with (a method or
// parameter the link may not use); ErrLinkCDP when it isn't a command.
func LinkCDP(msg []byte) (forward, answer []byte, err error) {
	var m linkMessage
	if err := json.Unmarshal(msg, &m); err != nil || m.Method == "" {
		return nil, nil, ErrLinkCDP
	}
	refuse := func(why string) ([]byte, []byte, error) {
		out, _ := json.Marshal(struct {
			ID        int64  `json:"id"`
			SessionID string `json:"sessionId,omitempty"`
			Error     struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}{ID: m.ID, SessionID: m.SessionID, Error: struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}{Code: -32601, Message: why}})
		return nil, out, nil
	}
	allowed, ok := linkMethods[m.Method]
	if !ok {
		return refuse("not available from a takeover link: " + m.Method)
	}
	for k, v := range m.Params {
		check, ok := allowed[k]
		if !ok {
			return refuse("not available from a takeover link: " + m.Method + " " + k)
		}
		if check != nil && !check(v) {
			return refuse("not available from a takeover link: this " + k)
		}
	}
	// A checked parameter (a URL, the script) is required.
	for k, check := range allowed {
		if _, ok := m.Params[k]; check != nil && !ok {
			return refuse("missing " + k)
		}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return nil, nil, ErrLinkCDP
	}
	return out, nil, nil
}
