package docknotion

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Abraxas-365/seaport/internal/errx"
)

// APIVersion is the Notion-Version every request names: the shapes this
// package reads and writes are that version's.
const APIVersion = "2026-12-01"

// DefaultAPIURL is Notion's API (SEAPORT_NOTION_API_URL overrides it:
// tests, proxies).
const DefaultAPIURL = "https://api.notion.com"

// Retries of a rate-limited or overloaded call (429, 503, 529), each after
// Retry-After (at most maxWait). Notion's guidance: 429 and 529
// ("service_overload", the request was not taken) are retried for any
// method; a 503 only for an idempotent one, since Notion may have made the
// comment before failing and a retry would post it twice.
const (
	retries = 2
	maxWait = 20 * time.Second
)

// client speaks Notion's REST API (no SDK: a bearer token, four
// endpoints).
type client struct {
	base string
	http *http.Client
	// sleep waits between retries (tests make it instant).
	sleep func(ctx context.Context, d time.Duration) error
}

func newClient(base string) *client {
	if base == "" {
		base = DefaultAPIURL
	}
	return &client{base: strings.TrimRight(base, "/"), sleep: sleepCtx, http: &http.Client{
		Timeout: 30 * time.Second,
		// The token goes to the API host and nowhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// apiError is Notion's refusal: its status, code and message.
type apiError struct {
	Status  int
	Code    string
	Message string
}

func (e *apiError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("notion answered %d %s: %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("notion answered %d: %s", e.Status, e.Message)
}

// refusedCredentials: Notion rejected the token (revoked, or the
// connection was deleted).
func refusedCredentials(err error) bool {
	e, ok := err.(*apiError)
	return ok && e.Status == http.StatusUnauthorized
}

// forbidden: the token works but lacks a capability or access to the page
// (403: "Read comments" / "Insert comments" off; 404: the page is not
// shared with the connection).
func forbidden(err error) bool {
	e, ok := err.(*apiError)
	return ok && (e.Status == http.StatusForbidden || e.Status == http.StatusNotFound)
}

const maxAnswer = 1 << 20

// do calls the API and decodes a JSON answer into out (nil: ignored).
func (c *client) do(ctx context.Context, token, method, path string, body, out any) error {
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return errx.Wrap(err, "encode notion request", errx.TypeInternal)
		}
	}
	for attempt := 0; ; attempt++ {
		wait, status, err := c.once(ctx, token, method, path, raw, out)
		if wait == 0 || attempt == retries || (method == http.MethodPost && status == http.StatusServiceUnavailable) {
			return err
		}
		if serr := c.sleep(ctx, wait); serr != nil {
			return err
		}
	}
}

// once makes one call; wait > 0 asks for another after it (rate limited,
// overloaded, the status saying which).
func (c *client) once(ctx context.Context, token, method, path string, body []byte, out any) (wait time.Duration, status int, err error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return 0, 0, errx.Wrap(err, "build notion request", errx.TypeInternal)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Notion-Version", APIVersion)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, 0, errx.Wrap(err, "call notion", errx.TypeExternal)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		return 0, res.StatusCode, errx.Wrap(err, "read notion answer", errx.TypeExternal)
	}
	if res.StatusCode >= 300 {
		e := failure(res.StatusCode, raw)
		switch res.StatusCode {
		case http.StatusTooManyRequests, http.StatusServiceUnavailable, 529:
			return retryAfter(res.Header.Get("Retry-After")), res.StatusCode, e
		}
		return 0, res.StatusCode, e
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return 0, res.StatusCode, errx.Wrap(err, "decode notion answer", errx.TypeExternal)
		}
	}
	return 0, res.StatusCode, nil
}

// retryAfter reads Retry-After (seconds), bounded; 1 s when absent.
func retryAfter(h string) time.Duration {
	s, err := strconv.Atoi(strings.TrimSpace(h))
	if err != nil || s < 1 {
		return time.Second
	}
	return min(time.Duration(s)*time.Second, maxWait)
}

// failure reads Notion's error object ({"object":"error","code","message"}).
func failure(status int, raw []byte) *apiError {
	var e struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &e) == nil && (e.Code != "" || e.Message != "") {
		return &apiError{Status: status, Code: e.Code, Message: clip(e.Message, 500)}
	}
	return &apiError{Status: status, Message: http.StatusText(status)}
}

// wrapped turns a Notion failure into the error callers show: external
// (502) with Notion's message.
func wrapped(err error, what string) error {
	if err == nil {
		return nil
	}
	if e, ok := err.(*apiError); ok {
		return errx.External(what + ": " + e.Error())
	}
	return err
}

// Me is the connection a token belongs to: its bot user and workspace.
type Me struct {
	BotID         string
	BotName       string
	WorkspaceID   string
	WorkspaceName string
}

// me checks a token and returns its bot user (GET /v1/users/me).
func (c *client) me(ctx context.Context, token string) (Me, error) {
	var out struct {
		ID   string  `json:"id"`
		Name *string `json:"name"`
		Type string  `json:"type"`
		Bot  struct {
			WorkspaceID   string `json:"workspace_id"`
			WorkspaceName string `json:"workspace_name"`
		} `json:"bot"`
	}
	if err := c.do(ctx, token, http.MethodGet, "/v1/users/me", nil, &out); err != nil {
		return Me{}, err
	}
	if out.ID == "" || out.Type != "bot" {
		return Me{}, errx.External("notion did not say which connection this token belongs to")
	}
	me := Me{BotID: out.ID, WorkspaceID: out.Bot.WorkspaceID, WorkspaceName: out.Bot.WorkspaceName}
	if out.Name != nil {
		me.BotName = *out.Name
	}
	return me, nil
}

// comment is a Notion comment as Seaport reads it.
type comment struct {
	ID     string `json:"id"`
	Parent struct {
		Type    string `json:"type"`
		PageID  string `json:"page_id"`
		BlockID string `json:"block_id"`
	} `json:"parent"`
	DiscussionID string `json:"discussion_id"`
	CreatedTime  string `json:"created_time"`
	CreatedBy    struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	} `json:"created_by"`
	RichText    []richText `json:"rich_text"`
	DisplayName struct {
		Type         string `json:"type"`
		ResolvedName string `json:"resolved_name"`
	} `json:"display_name"`
	Attachments []struct {
		Category string `json:"category"`
	} `json:"attachments"`
}

// comment reads one comment (GET /v1/comments/{id}; "Read comments").
func (c *client) comment(ctx context.Context, token, id string) (comment, error) {
	var out comment
	err := c.do(ctx, token, http.MethodGet, "/v1/comments/"+url.PathEscape(id), nil, &out)
	return out, err
}

// reply posts rich text in a discussion (POST /v1/comments; "Insert
// comments") and returns the new comment's id.
func (c *client) reply(ctx context.Context, token, discussion string, rt []richText) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.do(ctx, token, http.MethodPost, "/v1/comments", map[string]any{"discussion_id": discussion, "rich_text": rt}, &out)
	if err == nil && out.ID == "" {
		return "", errx.External("notion did not answer the comment it made")
	}
	return canonical(out.ID), err
}

// pageTitle reads a page's title (GET /v1/pages/{id}?filter_properties=
// title: a page's relations and rollups can be big; "Read content"). ""
// when the page has none.
func (c *client) pageTitle(ctx context.Context, token, page string) (string, error) {
	var out struct {
		Properties map[string]struct {
			Type  string     `json:"type"`
			Title []richText `json:"title"`
		} `json:"properties"`
	}
	if err := c.do(ctx, token, http.MethodGet, "/v1/pages/"+url.PathEscape(page)+"?filter_properties=title", nil, &out); err != nil {
		return "", err
	}
	for _, p := range out.Properties {
		if p.Type == "title" {
			var b strings.Builder
			for _, t := range p.Title {
				b.WriteString(t.PlainText)
			}
			return strings.TrimSpace(b.String()), nil
		}
	}
	return "", nil
}
