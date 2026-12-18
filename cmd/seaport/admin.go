package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Abraxas-365/seaport/internal/conversation"
	"github.com/Abraxas-365/seaport/internal/crew"
	"github.com/Abraxas-365/seaport/internal/dock"
	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/query"
	"github.com/Abraxas-365/seaport/internal/ship"
	"github.com/mdp/qrterminal/v3"
)

// admin is a tiny client of the port's /api/v1.
type admin struct {
	base  string
	token string
	http  *http.Client
}

func newAdmin() (*admin, error) {
	// No token talks to a SEAPORT_AUTH=none port; a token port answers 401.
	token := os.Getenv("SEAPORT_ADMIN_TOKEN")
	return &admin{base: strings.TrimRight(envOr("SEAPORT_URL", "http://127.0.0.1:8740"), "/"),
		token: token, http: &http.Client{Timeout: 30 * time.Second}}, nil
}

func (a *admin) do(ctx context.Context, method, path string, body, out any) error {
	var raw []byte
	ct := ""
	if body != nil {
		raw, _ = json.Marshal(body)
		ct = "application/json"
	}
	resp, err := a.send(ctx, method, path, ct, raw)
	if err != nil {
		return err
	}
	if out != nil {
		if err := json.Unmarshal(resp, out); err != nil {
			return errx.Wrap(err, "decode response", errx.TypeInternal)
		}
	}
	return nil
}

// send makes one request with a raw body of type contentType (none when
// "") and answers the response body (at most 32 MiB), the port's error
// message as a typed error.
func (a *admin) send(ctx context.Context, method, path, contentType string, body []byte) ([]byte, error) {
	var rd io.Reader
	if contentType != "" {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, rd)
	if err != nil {
		return nil, errx.Wrap(err, "build request", errx.TypeInternal)
	}
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, errx.External("cannot reach the port at " + a.base + ": " + err.Error())
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode == http.StatusUnauthorized && a.token == "" {
		return nil, errx.Unauthorized("the port requires SEAPORT_ADMIN_TOKEN (token mode: the admin token; iam mode: an IAMKit API key ik_key_… of your organization)")
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && e.Error.Message != "" {
			return nil, errx.FromStatus(resp.StatusCode, e.Error.Message)
		}
		return nil, errx.FromStatus(resp.StatusCode, resp.Status)
	}
	return raw, nil
}

func dockAdd(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errx.Validation("usage: seaport dock add whatsapp|api|github|jira|slack|webhook|email|datadog|notion [-name N]")
	}
	channel := args[0]
	fs := flag.NewFlagSet("dock add", flag.ContinueOnError)
	name := fs.String("name", channel, "dock name")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	var d dock.Dock
	if err := a.do(ctx, http.MethodPost, "/api/v1/docks", map[string]string{"channel": channel, "name": *name}, &d); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "dock %s created (%s)\n", d.ID, d.Channel)
	switch d.Channel {
	case dock.ChannelWhatsApp:
		return waitLinked(ctx, a, d)
	case dock.ChannelSlack:
		// The Slack App is created or pasted in the web.
		fmt.Fprintf(stdout, "Connect its Slack App in the web: %s/docks/%s\n", a.base, d.ID)
	case dock.ChannelGitHub:
		// The manifest flow runs in the browser (GitHub's forms and redirects).
		fmt.Fprintf(stdout, "Create and install its GitHub App in the web: %s/docks/%s\n", a.base, d.ID)
	case dock.ChannelEmail:
		fmt.Fprintf(stdout, "Connect its mailbox: seaport dock email %s -address you@example.com -provider gmail (or in the web: %s/docks/%s)\n", d.ID, a.base, d.ID)
	case dock.ChannelJira:
		// The site, account email and API token are entered in the web (or PUT /api/v1/docks/{id}/jira).
		fmt.Fprintf(stdout, "Connect its Jira site in the web: %s/docks/%s\n", a.base, d.ID)
	case dock.ChannelWebhook:
		fmt.Fprintf(stdout, "Make its secret and set its template with: seaport dock webhook %s -rotate\n", d.ID)
	case dock.ChannelDatadog:
		fmt.Fprintf(stdout, "Make its secret and read the payload for Datadog with: seaport dock datadog %s -rotate\n", d.ID)
	case dock.ChannelNotion:
		// The connection's token and the webhook's verification token are entered in the web (or PUT /api/v1/docks/{id}/notion).
		fmt.Fprintf(stdout, "Connect its Notion connection in the web: %s/docks/%s\n", a.base, d.ID)
	}
	return nil
}

func dockRelink(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errx.Validation("usage: seaport dock relink <dock-id>")
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	var d dock.Dock
	if err := a.do(ctx, http.MethodPost, "/api/v1/docks/"+url.PathEscape(args[0])+"/relink", nil, &d); err != nil {
		return err
	}
	return waitLinked(ctx, a, d)
}

func dockRename(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errx.Validation("usage: seaport dock rename <dock-id> <name>")
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	var d dock.Dock
	name := strings.Join(args[1:], " ")
	if err := a.do(ctx, http.MethodPatch, "/api/v1/docks/"+url.PathEscape(args[0]), map[string]string{"name": name}, &d); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "dock %s is now %q\n", d.ID, d.Name)
	return nil
}

func dockReplies(ctx context.Context, args []string) error {
	if len(args) != 2 || (args[1] != "on" && args[1] != "off") {
		return errx.Validation("usage: seaport dock replies <dock-id> on|off")
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	var d dock.Dock
	if err := a.do(ctx, http.MethodPatch, "/api/v1/docks/"+url.PathEscape(args[0]), map[string]bool{"replies": args[1] == "on"}, &d); err != nil {
		return err
	}
	if d.Replies {
		fmt.Fprintf(stdout, "dock %s (%s) takes replies again\n", d.ID, d.Name)
	} else {
		fmt.Fprintf(stdout, "dock %s (%s) is a trigger now: its messages wake the crew, nothing is posted there\n", d.ID, d.Name)
	}
	return nil
}

const dockMirrorUsage = "usage: seaport dock mirror <dock-id> [<mirror dock-id>:<destination> | off]"

// dockMirror shows a dock's mirror, sets it (a destination of another dock
// that replies) or clears it. Only a dock that doesn't reply can have one.
func dockMirror(ctx context.Context, args []string) error {
	if len(args) < 1 || len(args) > 2 {
		return errx.Validation(dockMirrorUsage)
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	path := "/api/v1/docks/" + url.PathEscape(args[0])
	var d dock.Dock
	if len(args) == 1 {
		if err := a.do(ctx, http.MethodGet, path, nil, &d); err != nil {
			return err
		}
	} else {
		req := map[string]any{"mirror": nil}
		if args[1] != "off" {
			target, dest, ok := strings.Cut(args[1], ":")
			if !ok || target == "" || dest == "" {
				return errx.Validation(dockMirrorUsage)
			}
			req["mirror"] = map[string]string{"dock_id": target, "destination": dest}
		}
		if err := a.do(ctx, http.MethodPut, path+"/mirror", req, &d); err != nil {
			return err
		}
	}
	if d.Mirror == nil {
		fmt.Fprintf(stdout, "dock %s (%s) has no mirror\n", d.ID, d.Name)
		return nil
	}
	fmt.Fprintf(stdout, "dock %s (%s) mirrors new threads to %s:%s\n", d.ID, d.Name, d.Mirror.Dock, d.Mirror.Destination)
	return nil
}

const dockToolsUsage = "usage: seaport dock tools <dock-id> [history|conversations|attachments on|off ...]"

// dockTools shows a dock's agent tool switches, or flips some
// (`history off attachments off`) and shows the result.
func dockTools(ctx context.Context, args []string) error {
	if len(args) == 0 || len(args)%2 == 0 {
		return errx.Validation(dockToolsUsage)
	}
	patch := map[string]bool{}
	for i := 1; i < len(args); i += 2 {
		name, v := args[i], args[i+1]
		if (name != "history" && name != "conversations" && name != "attachments") || (v != "on" && v != "off") {
			return errx.Validation(dockToolsUsage)
		}
		patch[name] = v == "on"
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	var d dock.Dock
	path := "/api/v1/docks/" + url.PathEscape(args[0])
	if len(patch) == 0 {
		err = a.do(ctx, http.MethodGet, path, nil, &d)
	} else {
		err = a.do(ctx, http.MethodPatch, path, map[string]any{"tools": patch}, &d)
	}
	if err != nil {
		return err
	}
	onOff := func(b bool) string {
		if b {
			return "on"
		}
		return "off"
	}
	fmt.Fprintf(stdout, "dock %s (%s), what agents may read:\n", d.ID, d.Name)
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintf(w, "  history\t%s\tearlier messages of its conversations\n", onOff(d.Tools.History))
	fmt.Fprintf(w, "  conversations\t%s\tthe list of its chats\n", onOff(d.Tools.Conversations))
	fmt.Fprintf(w, "  attachments\t%s\tthe files people send there\n", onOff(d.Tools.Attachments))
	return w.Flush()
}

func dockDestinations(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errx.Validation("usage: seaport dock destinations <dock-id>")
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	var list []dock.Destination
	if err := a.do(ctx, http.MethodGet, "/api/v1/docks/"+url.PathEscape(args[0])+"/destinations", nil, &list); err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Fprintln(stdout, "no destinations: seaport dock destination set <dock-id> <name> <target>")
		return nil
	}
	for _, d := range list {
		fmt.Fprintf(stdout, "%-20s %-10s %s", d.Name, d.Channel, d.Target)
		if d.Title != "" {
			fmt.Fprintf(stdout, "  (%s)", d.Title)
		}
		fmt.Fprintln(stdout)
	}
	return nil
}

func dockDestination(ctx context.Context, args []string) error {
	const usage = "usage: seaport dock destination set <dock-id> <name> <target> [-title T] | rm <dock-id> <name>"
	if len(args) < 3 {
		return errx.Validation(usage)
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	path := "/api/v1/docks/" + url.PathEscape(args[1]) + "/destinations/" + url.PathEscape(args[2])
	switch args[0] {
	case "set":
		if len(args) < 4 {
			return errx.Validation(usage)
		}
		fs := flag.NewFlagSet("destination set", flag.ContinueOnError)
		title := fs.String("title", "", "what the place is for (shown to agents)")
		if err := fs.Parse(args[4:]); err != nil {
			return err
		}
		var d dock.Destination
		if err := a.do(ctx, http.MethodPut, path, map[string]string{"target": args[3], "title": *title}, &d); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "destination %s of dock %s → %s (%s)\n", d.Name, d.Dock, d.Target, d.Channel)
		return nil
	case "rm", "remove":
		if err := a.do(ctx, http.MethodDelete, path, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "destination %s removed\n", args[2])
		return nil
	}
	return errx.Validation(usage)
}

func dockOpen(ctx context.Context, args []string) error {
	const usage = "usage: seaport dock open <dock-id> <name> [-thread-of CONV] <text>"
	if len(args) < 3 {
		return errx.Validation(usage)
	}
	fs := flag.NewFlagSet("dock open", flag.ContinueOnError)
	threadOf := fs.String("thread-of", "", "a conversation whose thread the new one joins")
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}
	text := strings.Join(fs.Args(), " ")
	if text == "" {
		return errx.Validation(usage)
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	body := map[string]string{"text": text}
	if *threadOf != "" {
		body["thread_of"] = *threadOf
	}
	var s ship.Ship
	if err := a.do(ctx, http.MethodPost, "/api/v1/docks/"+url.PathEscape(args[0])+"/destinations/"+url.PathEscape(args[1])+"/ships", body, &s); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "opened conversation %s: ship %s %s\n", s.Conversation, s.ID, s.Status)
	return nil
}

func dockUnlink(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errx.Validation("usage: seaport dock unlink <dock-id>")
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	var d dock.Dock
	if err := a.do(ctx, http.MethodPost, "/api/v1/docks/"+url.PathEscape(args[0])+"/unlink", nil, &d); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "dock %s unlinked (%s); pair again with: seaport dock relink %s\n", d.ID, d.Status, d.ID)
	return nil
}

func dockDelete(ctx context.Context, args []string) error {
	if len(args) != 2 || args[1] != "-yes" {
		return errx.Validation("usage: seaport dock delete <dock-id> -yes (deletes its conversations and ships too)")
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	if err := a.do(ctx, http.MethodDelete, "/api/v1/docks/"+url.PathEscape(args[0]), nil, nil); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "dock deleted")
	return nil
}

func crewStatus(ctx context.Context) error {
	a, err := newAdmin()
	if err != nil {
		return err
	}
	var s crew.Status
	if err := a.do(ctx, http.MethodGet, "/api/v1/crew", nil, &s); err != nil {
		return err
	}
	if len(s.Agents) == 0 {
		fmt.Fprintln(stdout, "no agents connected (start one with: seaport connect -- <agent>)")
		return nil
	}
	for _, ag := range s.Agents {
		steer := ""
		if ag.Steer {
			steer = ", steer"
		}
		fmt.Fprintf(stdout, "%s  %s (%s)  concurrency %d%s  since %s  from %s\n", ag.Session, ag.AgentName, ag.Name, ag.Concurrency, steer,
			ag.ConnectedAt.Local().Format("Jan 2 15:04"), ag.Remote)
		for _, d := range ag.Deliveries {
			fmt.Fprintf(stdout, "    working on %s (%d ships, %s)\n", d.Conversation, d.Ships, time.Since(d.Since).Round(time.Second))
		}
	}
	return nil
}

// waitLinked shows each new QR until the phone links the dock.
func waitLinked(ctx context.Context, a *admin, d dock.Dock) error {
	fmt.Fprintln(stdout, "On your phone: WhatsApp → Settings → Linked devices → Link a device, then scan:")
	shown := ""
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		switch d.Status {
		case dock.StatusLinked:
			fmt.Fprintf(stdout, "\nlinked as %s ✓\nMessages to this number now arrive at the port. Allow chats with: seaport conversations / seaport allow <id>\n", d.Address)
			return nil
		case dock.StatusFailed, dock.StatusLoggedOut:
			return errx.Business("linking failed (" + string(d.Status) + "); retry with: seaport dock relink " + d.ID.String())
		}
		if d.QRCode != "" && d.QRCode != shown {
			shown = d.QRCode
			qrterminal.GenerateWithConfig(d.QRCode, qrterminal.Config{Level: qrterminal.L, Writer: stdout,
				HalfBlocks: true, BlackChar: qrterminal.BLACK_BLACK, WhiteBlackChar: qrterminal.WHITE_BLACK,
				WhiteChar: qrterminal.WHITE_WHITE, BlackWhiteChar: qrterminal.BLACK_WHITE, QuietZone: 1})
			fmt.Fprintln(stdout, "(the code refreshes every ~20s; waiting...)")
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(2 * time.Second):
		}
		if err := a.do(ctx, http.MethodGet, "/api/v1/docks/"+d.ID.String(), nil, &d); err != nil {
			return err
		}
	}
	return errx.Business("timed out waiting for the QR scan; retry with: seaport dock relink " + d.ID.String())
}

func dockList(ctx context.Context) error {
	a, err := newAdmin()
	if err != nil {
		return err
	}
	var page query.Paginated[dock.Dock]
	if err := a.do(ctx, http.MethodGet, "/api/v1/docks?limit=100", nil, &page); err != nil {
		return err
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tCHANNEL\tNAME\tSTATUS\tREPLIES\tADDRESS")
	for _, d := range page.Items {
		replies := "on"
		if !d.CanReply() {
			replies = "off"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", d.ID, d.Channel, d.Name, d.Status, replies, d.Address)
	}
	return w.Flush()
}

func conversations(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("conversations", flag.ContinueOnError)
	allowed := fs.Bool("allowed", false, "only allowed")
	pending := fs.Bool("pending", false, "only waiting for a decision")
	denied := fs.Bool("denied", false, "only denied")
	if err := fs.Parse(args); err != nil {
		return err
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	path := "/api/v1/conversations?limit=100"
	switch {
	case *allowed:
		path += "&status=allowed"
	case *pending:
		path += "&status=pending"
	case *denied:
		path += "&status=denied"
	}
	var page query.Paginated[conversation.Conversation]
	if err := a.do(ctx, http.MethodGet, path, nil, &page); err != nil {
		return err
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tSTATUS\tACCESS\tKIND\tTITLE\tHANDLES")
	for _, c := range page.Items {
		access := string(c.Access)
		if c.Kind == conversation.KindGroup && c.GroupMode != conversation.GroupInherit {
			access += "/" + string(c.GroupMode)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", c.ID, c.Status, access, c.Kind, c.Title, strings.Join(c.Handles, " "))
	}
	return w.Flush()
}

// setAccess sets the owner's override of a conversation (allow|deny|auto).
func setAccess(ctx context.Context, args []string, access conversation.Access) error {
	if len(args) != 1 {
		return errx.Validation("usage: seaport allow|deny|auto <conversation-id>")
	}
	return patchConversation(ctx, args[0], map[string]any{"access": access})
}

// setGroupMode overrides a group's mode (mentions|all|default).
func setGroupMode(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errx.Validation("usage: seaport mode <conversation-id> mentions|all|default")
	}
	mode := args[1]
	if mode == "default" {
		mode = ""
	}
	return patchConversation(ctx, args[0], map[string]any{"group_mode": mode})
}

func patchConversation(ctx context.Context, id string, body map[string]any) error {
	a, err := newAdmin()
	if err != nil {
		return err
	}
	var c conversation.Conversation
	if err := a.do(ctx, http.MethodPatch, "/api/v1/conversations/"+url.PathEscape(id), body, &c); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s %q status=%s access=%s", c.ID, c.Title, c.Status, c.Access)
	if c.Kind == conversation.KindGroup {
		mode := string(c.GroupMode)
		if mode == "" {
			mode = "dock default"
		}
		fmt.Fprintf(stdout, " groups=%s", mode)
	}
	fmt.Fprintln(stdout)
	return nil
}

const customsUsage = `usage: seaport customs [-dock ID] [command]
  (no command)               show the dock's policy and rules
  default ask|allow|deny     what to do with conversations no rule covers (ask = hold until you allow)
  groups mentions|all        which messages of allowed groups wake the agent
  allow <pattern>            allow conversations/senders matching the pattern
  deny <pattern>             deny them (deny wins over allow; denied group members are ignored)
  rm <rule-id>               remove a rule
patterns: the channel's handles: numbers (+34600000001, +34*), WhatsApp ids (…@g.us), Slack ids (C0123ABCD),
  GitHub (owner/repo, owner/repo#12, @login, github:outsider), Jira (PROJ, PROJ-123); * matches anything`

func customs(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("customs", flag.ContinueOnError)
	dockID := fs.String("dock", "", "dock id (default: the only dock)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	rest := fs.Args()
	if len(rest) > 0 && rest[0] == "rm" {
		if len(rest) != 2 {
			return errx.Validation(customsUsage)
		}
		if err := a.do(ctx, http.MethodDelete, "/api/v1/customs/rules/"+url.PathEscape(rest[1]), nil, nil); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "rule removed")
		return nil
	}
	d, err := pickDock(ctx, a, *dockID)
	if err != nil {
		return err
	}
	base := "/api/v1/docks/" + url.PathEscape(d.ID.String()) + "/customs"
	switch {
	case len(rest) == 0:
	case len(rest) == 2 && rest[0] == "default":
		if rest[1] == string(conversation.DefaultAllow) {
			fmt.Fprintln(stderr, "warning: every conversation that reaches this dock will wake the agent and get answers from it")
		}
		if err := a.do(ctx, http.MethodPatch, base+"/policy", map[string]string{"default": rest[1]}, nil); err != nil {
			return err
		}
	case len(rest) == 2 && rest[0] == "groups":
		if err := a.do(ctx, http.MethodPatch, base+"/policy", map[string]string{"group_mode": rest[1]}, nil); err != nil {
			return err
		}
	case len(rest) == 2 && (rest[0] == "allow" || rest[0] == "deny"):
		if err := a.do(ctx, http.MethodPost, base+"/rules", map[string]string{"effect": rest[0], "pattern": rest[1]}, nil); err != nil {
			return err
		}
	default:
		return errx.Validation(customsUsage)
	}
	var c conversation.Customs
	if err := a.do(ctx, http.MethodGet, base, nil, &c); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "dock %s (%s %s)\ndefault: %s   groups: %s\n", d.ID, d.Channel, d.Name, c.Policy.Default, c.Policy.GroupMode)
	if len(c.Rules) == 0 {
		fmt.Fprintln(stdout, "no rules")
		return nil
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "RULE\tEFFECT\tPATTERN")
	for _, r := range c.Rules {
		fmt.Fprintf(w, "%s\t%s\t%s\n", r.ID, r.Effect, r.Pattern)
	}
	return w.Flush()
}

func pickDock(ctx context.Context, a *admin, id string) (dock.Dock, error) {
	var d dock.Dock
	if id != "" {
		return d, a.do(ctx, http.MethodGet, "/api/v1/docks/"+url.PathEscape(id), nil, &d)
	}
	var page query.Paginated[dock.Dock]
	if err := a.do(ctx, http.MethodGet, "/api/v1/docks?limit=100", nil, &page); err != nil {
		return d, err
	}
	switch len(page.Items) {
	case 0:
		return d, errx.Validation("no docks yet: seaport dock add slack|github|jira|notion|whatsapp|api")
	case 1:
		return page.Items[0], nil
	}
	return d, errx.Validation("several docks: pick one with -dock ID (seaport dock list)")
}

func history(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errx.Validation("usage: seaport history <conversation-id> [-limit N] [-thread]")
	}
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	limit := fs.Int("limit", 20, "messages")
	whole := fs.Bool("thread", false, "every conversation of its thread")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/api/v1/conversations/%s/ships?limit=%d", url.PathEscape(args[0]), *limit)
	if *whole {
		path += "&thread=1"
	}
	var page query.Paginated[ship.Ship]
	if err := a.do(ctx, http.MethodGet, path, nil, &page); err != nil {
		return err
	}
	for i := len(page.Items) - 1; i >= 0; i-- {
		s := page.Items[i]
		from := s.SenderName
		if s.Direction == ship.DirectionOut {
			from = "agent"
		} else if from == "" {
			from = s.SenderID
		}
		if *whole {
			fmt.Fprintf(stdout, "%s  %-8s %s  %s: %s\n", s.SentAt.Local().Format("01-02 15:04"), s.Status, s.Conversation, from, s.Text)
			continue
		}
		fmt.Fprintf(stdout, "%s  %-8s %s: %s\n", s.SentAt.Local().Format("01-02 15:04"), s.Status, from, s.Text)
	}
	return nil
}

// thread shows, links or unlinks the conversations of a thread.
func thread(ctx context.Context, args []string) error {
	usage := errx.Validation("usage: seaport thread <conversation-id> | thread link <conversation-id> <conversation-id> | thread unlink <conversation-id>")
	if len(args) == 0 {
		return usage
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	var doors []conversation.Conversation
	switch args[0] {
	case "link":
		if len(args) != 3 {
			return usage
		}
		if err := a.do(ctx, http.MethodPost, "/api/v1/conversations/"+url.PathEscape(args[1])+"/links",
			map[string]string{"conversation_id": args[2]}, &doors); err != nil {
			return err
		}
	case "unlink":
		if len(args) != 2 {
			return usage
		}
		var c conversation.Conversation
		if err := a.do(ctx, http.MethodDelete, "/api/v1/conversations/"+url.PathEscape(args[1])+"/links", nil, &c); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s %q is on its own again\n", c.ID, c.Title)
		return nil
	default:
		if len(args) != 1 {
			return usage
		}
		if err := a.do(ctx, http.MethodGet, "/api/v1/conversations/"+url.PathEscape(args[0])+"/thread", nil, &doors); err != nil {
			return err
		}
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tCHANNEL\tSTATUS\tKIND\tTITLE")
	for _, c := range doors {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", c.ID, c.Channel, c.Status, c.Kind, c.Title)
	}
	return w.Flush()
}

func send(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errx.Validation("usage: seaport send <conversation-id> <text>")
	}
	a, err := newAdmin()
	if err != nil {
		return err
	}
	var s ship.Ship
	if err := a.do(ctx, http.MethodPost, "/api/v1/conversations/"+url.PathEscape(args[0])+"/ships",
		map[string]string{"text": strings.Join(args[1:], " ")}, &s); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "ship %s %s\n", s.ID, s.Status)
	return nil
}
