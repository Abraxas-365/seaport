# HTTP API

Every route of the port: method, path, the permission it needs, and a sketch of its body and response, with authentication, errors and pagination.

The web app uses this same API. Everything it can do, you can do with any HTTP client. Examples use `http://127.0.0.1:8740`; a real port is at `https://port.example.com`.

## Conventions

### Authentication

Admin routes (`/api/…`) take one of these, depending on `SEAPORT_AUTH`:

| Mode | Credentials |
| :--- | :--- |
| `none` | None. Only loopback callers reach the port: a foreign `Host` or a forwarding header (`X-Forwarded-*`, `Forwarded`) gets `403`. Every write is also checked against cross-origin requests. |
| `token` | `Authorization: Bearer <admin token>`, or the `seaport_session` cookie from `POST /api/v1/session`. |
| `iam` | `Authorization: Bearer ik_key_…` (an IAMKit API key) or a bearer access token, or the `seaport_session` cookie of a browser sign-in. A bearer wins over the cookie. |

- The `seaport_session` cookie in `token` mode is stateless: `<expiry>.<hmac>`, signed with the admin token. It is `HttpOnly`, `SameSite=Strict`, lasts 7 days (`config.SessionTTL`) and stops working when you rotate the admin token. In `iam` mode it is a random id that keys a server-side session.
- Unsafe requests (`POST`, `PUT`, `PATCH`, `DELETE`) that authenticate with a cookie go through cross-origin protection and answer `403` (`cross-origin request rejected`) when they come from another origin. Bearer requests aren't affected.
- A request with no valid credential gets `401` and `WWW-Authenticate: Bearer`.
- `Authorization: Bearer` with a crew token isn't an admin credential. Crew tokens only open the [crew routes](#crew-routes).
- Permissions: in `none` and `token` modes the caller holds every permission. In `iam` mode a route needs the permission listed here, or the port answers `403 FORBIDDEN` (`missing permission seaport:…`). See [Permissions](permissions.md).

### Requests

- Bodies are JSON objects with `Content-Type: application/json`. Another type gets `415 UNSUPPORTED_MEDIA_TYPE`.
- The body may be at most 1 MiB (`httpx.MaxJSONBody`), else `413 PAYLOAD_TOO_LARGE`. An empty body where one is required gets `400` (`request body is required`).
- Unknown fields are rejected with `400` and `details.field`. Send exactly one JSON value.
- A request with a `Content-Encoding` other than identity gets `415`.
- Ids are opaque strings. `X-Request-ID` is echoed back when it matches `^[A-Za-z0-9_-]{1,64}$`, else the port makes one.
- Creating routes answer `201` with a `Location` header: the request path plus `/` plus the new id.
- A route that doesn't exist under `/api/` answers `404` (`route not found`), and so does a wrong method (only `/healthz` answers `405`, `METHOD_NOT_ALLOWED`), in the same error shape.
- Every response carries `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` and `Cache-Control: no-store`. Files add a sandbox `Content-Security-Policy`. `Strict-Transport-Security` is added over TLS or behind `X-Forwarded-Proto: https`.

### Errors

Every error has the same shape:

```json
{
  "error": {
    "type": "VALIDATION",
    "code": "VALIDATION",
    "message": "name must be 1-32 lowercase letters, digits, - or _, starting with a letter or digit",
    "status_code": 400,
    "details": { "field": "name" },
    "request_id": "7c1e0d5a…"
  }
}
```

| Field | Meaning |
| :--- | :--- |
| `type` | The class of error, below. |
| `code` | A stable machine-readable code. Usually the `type`; some errors have their own. |
| `message` | A sentence for people. Server errors (5xx) carry the generic `an unexpected error occurred`. |
| `status_code` | The HTTP status. |
| `details` | Optional extra data: `field` for a bad field, `quota` and `limit` for quotas, `retry_after_seconds` for rate limits. Never on 5xx. |
| `request_id` | The request's `X-Request-ID`, for logs. |

| Type | Status | When |
| :--- | :--- | :--- |
| `VALIDATION` | 400 | A bad field, a bad id, a malformed body. `details.field` names the field. |
| `AUTHORIZATION` | 401 | No valid credential. |
| `NOT_FOUND` | 404 | The thing doesn't exist, or belongs to another organization (never `403`). |
| `CONFLICT` | 409 | A name is taken, or an edit used a stale `base` version. |
| `BUSINESS` | 422 | The request is well-formed but the state forbids it. |
| `EXTERNAL` | 502 | A channel or backend refused: a failed WhatsApp send. |
| `INTERNAL` | 500 | A bug or an outage. |

Codes with a status of their own:

| Code | Status | Meaning |
| :--- | :--- | :--- |
| `FORBIDDEN` | 403 | You are signed in but lack the permission, or the origin or host is refused. |
| `QUOTA_EXCEEDED` | 422 | A per-organization limit was reached. `details.quota` names it and `details.limit` gives the value. See below. |
| `RATE_LIMITED` | 429 | Too many requests. The `Retry-After` header and `details.retry_after_seconds` say how long to wait. |
| `METHOD_NOT_ALLOWED` | 405 | The path exists, not with that method. |
| `PAYLOAD_TOO_LARGE` | 413 | Body over the limit. |
| `UNSUPPORTED_MEDIA_TYPE` | 415 | Wrong `Content-Type` or `Content-Encoding`. |
| `DOCK_MOVED` | 409 | A dock changed process while a request was routed to it. The port retries on its own first; if you still get it, try again. |

Quota names: `docks`, `crew_connections`, `crew_tokens`, `agents`, `agent_secrets`, `slots` and `homes`. The values are in [Limits](limits.md) and [Configuration](configuration.md#quotas).

**Rate limits.** Two rates exist:

- The API rate (`SEAPORT_API_RATE`, `SEAPORT_API_BURST`) is a token bucket per caller (organization, role, subject and credential). It covers `/api/`, `/crew/ws`, `/mcp`, `/crew/profile`, `/crew/attachments`, `/crew/reply`, `/crew/approvals`, `/crew/takeovers`, `/crew/workspace` and `/crew/github/token`, after authentication. The gateway and the public routes aren't limited. The bucket is per process.
- The outbound limits (`SEAPORT_SEND_*`) refuse a reply when a dock, conversation or organization sent too much lately.

Both answer `429` with `Retry-After` in seconds. Wait that long.

### Pagination

List routes take `limit` and `offset` and answer an envelope:

```json
{ "items": [ … ], "page": { "total": 41, "limit": 20, "offset": 0 } }
```

| Parameter | Default | Range |
| :--- | :--- | :--- |
| `limit` | 20 | 1 to 100 (a larger value is cut to 100). A non-number or less than 1 is `400` (`details.field` = `limit`). |
| `offset` | 0 | 0 to 10000. Outside that is `400`. |

`page.total` is the number of matches, so loop until `offset + limit >= total`. Routes that answer a short fixed list (`{"agents": […]}`, `{"versions": […]}`, `{"secrets": […]}`) aren't paginated.

## Public routes

No credentials, and nothing about any organization.

| Method | Path | Response |
| :--- | :--- | :--- |
| `GET` | `/healthz` | `200` `{"status":"ok","version":"0.7.0"}`. Use it as a liveness probe. |
| `GET` | `/api/v1/config` | `200` `{"auth":"token","version":"0.7.0"}`: how the web app must sign in. |
| `GET` | `/api/v1/session` | `200` the session state (below), also when signed out. Never `401`. |
| `POST` | `/api/v1/session` | `token` mode: body `{"token":"…"}`; sets the cookie and answers the session state. A wrong token is `401` (`invalid token`). |
| `GET` | `/api/v1/session/login` | `iam` mode only: starts the browser sign-in and redirects to IAMKit. Query: `next` (a path to come back to, at most 2048 characters), `organization`, `switch=1` (pick another organization). |
| `GET` | `/auth/callback` | `iam` mode only: OAuth code and PKCE callback. It sets the cookie and redirects. |
| `GET` | `/github/apps/created` | GitHub's redirect after it created a dock's App (`code`, `state`). Seaport trades the code for the App's credentials and redirects to its install page. A bad or expired `state` is `401`. |
| `GET` | `/github/apps/installed` | GitHub's redirect after an install (`installation_id`, `state`). Seaport checks the installation with GitHub and redirects to the dock's page (`?github=installed`, or `?github_error=…`). |
| `POST` | `/github/webhook/{dock}` | The App's webhook, signed with its secret (`X-Hub-Signature-256`, else `401`; body up to 5 MiB). `200` for `ping` and `installation` events, `202` `{"status":"received","ship_id":"…","created":true}` for a message that called an agent, `202` `{"status":"ignored"}` for everything else. `404` for a dock with no App. |
| `POST` | `/github/actions/{dock}` | A message from a GitHub Actions workflow. Bearer: the job's OIDC token, issued for this port (audience = `SEAPORT_PUBLIC_URL`; signature, issuer and expiry checked, else `401`). The token's repository must be served by an active installation of the dock's App, else `403`. Body `{"text":"…","number":12,"agent":"qa","id":"step-1"}`: `number` defaults to the pull request of the workflow's `refs/pull/N/merge` ref, `agent` must be on the dock's team, `id` keeps a retried step from sending twice. `202` `{"status":"queued"\|"held","ship_id","created","conversation_id","chat"}`. See [GitHub](../guides/github.md#trigger-an-agent-from-a-workflow). |
| `POST` | `/hooks/{dock}` | A call to a webhook dock. Proof (else `404`, the same answer as an unknown dock): `Authorization: Bearer <secret>`, `X-Seaport-Token: <secret>`, `X-Seaport-Signature: sha256=<hex HMAC-SHA256 of the body>` or `?token=<secret>`; body up to 1 MiB, a JSON object or an array of up to 20 objects (`415` otherwise, `400` for an empty or longer array); 60 calls a minute per dock, else `429` with `Retry-After`. `202` `{"accepted":n,"ignored":m}` (`ignored`: already stored, by external id; events are stored one by one, so after a failure retry the whole body). See [Webhooks](../guides/webhooks.md). |
| `POST` | `/datadog/webhook/{dock}` | An alert from Datadog's Webhooks integration for a Datadog dock. Proof (else `404`, the same answer as an unknown dock): `X-Seaport-Token: <secret>` or `Authorization: Bearer <secret>`; body up to 1 MiB, a JSON object with the dock's payload (`415` otherwise, `400` without `alert_id`); 60 calls a minute per dock, else `429` with `Retry-After`. `202` `{"accepted":true,"mirrored":false,"conversation_id":"…"}` (`accepted` false: already stored, by event id; `mirrored` true: this alert opened a conversation at the dock's [mirror](../guides/mirrors.md)). See [Datadog](../guides/datadog.md). |
| `POST` | `/jira/webhook/{dock}` | A Jira webhook or Automation rule for a Jira dock. Proof (else `401`): `X-Hub-Signature: sha256=<hex HMAC-SHA256 of the body>` with the dock's webhook secret, or `Authorization: Bearer <secret>`; body up to 5 MiB. `202` `{"status":"received","ship_id":"…","created":true}` for a message that called the account or an agent, `{"status":"recorded",…}` for a comment of the account itself, `{"status":"ignored"}` for everything else. `404` for a dock with no site. See [Jira](../guides/jira.md). |
| `POST` | `/notion/webhook/{dock}` | A Notion webhook subscription for a Notion dock (body up to 1 MiB). A body with `verification_token` keeps it as the dock's pending token (`200` `{"status":"pending"}`; `409` once the webhook is verified; `429` past 5 a minute per dock). Any other event needs a confirmed verification and `X-Notion-Signature: sha256=<hex HMAC-SHA256 of the body>` keyed with it (else `401`). Seaport reads the comment and stores the message before answering: `200` `{"status":"received","ship_id":"…","created":true}` for a comment that mentions the connection or a team agent or follows up a thread the crew answers in (`created` is `false` for a repeated delivery), `{"status":"recorded",…}` for the connection's own comment, `{"status":"ignored"}` for everything else. A failure answers an error, so Notion delivers the event again. `404` for a dock with no connection. See [Notion](../guides/notion.md). |
| `GET` | `/slack/oauth/callback` | Slack's redirect after a dock's app install (`code`, `state`; or `error`). Seaport trades the code, keeps the bot token and redirects to the dock's page (`?slack=installed`, or `?slack_error=…`). A bad or expired `state` is `401`. |
| `POST` | `/slack/events/{dock}` | The app's Events API endpoint, signed with its signing secret (`X-Slack-Signature` v0 HMAC over `X-Slack-Request-Timestamp`, at most 5 minutes old, else `401`; body up to 3 MiB). `url_verification` is answered with its `challenge` even before the dock has an app. Otherwise it answers at once (Slack waits 3 seconds): `200` `{"status":"accepted"}` for a message for the crew, which Seaport then reads (names, images) and stores in the background, so the ship appears moments later (a Slack retry is dropped by the message's external id); `200` `{"status":"ignored"}` for everything else. `404` for a dock with no app. See [Slack](../guides/slack.md). |

Session state:

```json
{
  "authenticated": true,
  "expires_at": "2025-01-22T10:30:00Z",
  "subject": "admin",
  "name": "Ana",
  "email": "ana@example.com",
  "organization_id": "…",
  "organization_name": "Example Co",
  "permissions": ["seaport:docks:read", "…"]
}
```

A signed-out browser gets `{"authenticated": false, "permissions": []}`. Fields that are empty are left out.

Takeover links: the routes a person reaches from a [takeover's one-time link](../guides/hosting/browser.md#a-link-in-the-notice) (the profile's `browser_link`), with no Seaport session. The link's token opens once and is traded for the `seaport_takeover` cookie (HttpOnly, `SameSite=Strict`, path `/takeover`, `Secure` when `SEAPORT_PUBLIC_URL` is https), which reaches that one takeover only, while it is open and at most an hour after the link was opened.

| Method | Path | Response |
| :--- | :--- | :--- |
| `POST` | `/takeover/session` | Body `{"token":"…"}` (the link's fragment). `200` the takeover (below) and sets the cookie. `409` when the link was opened already, `404` when it expired, its takeover ended or it doesn't exist, `400` for a malformed token. Not rate-limited (a token is 256 random bits). Cross-origin requests are `403`. |
| `GET` | `/takeover/session` | `200` the takeover the cookie reaches; `401` without the cookie, `404` once the takeover ended or the session expired. |
| `GET` | `/takeover/browser` | WebSocket: the agent's browser viewer, as `GET /api/v1/agents/{id}/hosting/slots/{slot}/browser` but limited to what the takeover page uses: other CDP methods, parameters, scripts and non-web URLs are answered with a CDP error and never reach the browser; on the agent's lowest running slot or `?slot=N` (one of `slots`). Same-origin only. Closed when the takeover ends. Same errors as `GET /takeover/session`; `422` when no slot runs, `400` for a `slot` that isn't running, `403` from another origin. |
| `POST` | `/takeover/done` | Listo: ends the takeover (as `DELETE /api/v1/agents/{id}/takeovers/{host}`, by `enlace`), wakes the agent and clears the cookie. `204`. Cross-origin requests are `403`. |

The takeover:

```json
{
  "agent": "ventas",
  "host": "app.example.com",
  "kind": "login",
  "note": "export the monthly report",
  "by": "agent",
  "asked_at": "2025-01-22T10:00:00Z",
  "expires_at": "2025-01-22T11:00:00Z",
  "slots": [1]
}
```

`by` is `agent` or `detector`; `path` (the page's path, the detector's) and `note` are left out when empty; `slots` are the agent's running slots.

Admin route, not public:

| Method | Path | Permission | Response |
| :--- | :--- | :--- | :--- |
| `DELETE` | `/api/v1/session` | none (a valid session) | Signs out. `204` in `token` mode. In `iam` mode `200` `{"logout_url":"…"}`: send the browser there to end the IAMKit session too. |

Everything else that isn't `/api/…` or a crew route is the web app, served from the binary.

## Admin routes

All under `/api/v1`. "Read" and "write" below are the permissions of [Permissions](permissions.md), such as `seaport:docks:read`.

### Docks

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/docks` | `docks:read` | Paginated docks. |
| `POST` | `/docks` | `docks:write` | Body `{"channel":"whatsapp"\|"api"\|"github"\|"jira"\|"slack"\|"webhook"\|"email"\|"datadog"\|"notion","name":"…"}`. `201` with the dock. `422 QUOTA_EXCEEDED` (`docks`) over the limit. |
| `GET` | `/docks/{id}` | `docks:read` | The dock, with `qr_code` while a WhatsApp dock is linking. |
| `PATCH` | `/docks/{id}` | `docks:write` | Body with any of `name`, `replies` and `tools` (at least one; `tools` names only the switches to change, e.g. `{"tools":{"history":false}}`). The dock. `replies: false` makes the dock a [trigger](../guides/linked-conversations.md#docks-that-only-trigger): its messages still wake the agent, a reply there is refused (`422`). `replies: true` is refused (`422`) while the dock has a [mirror](../guides/mirrors.md). `tools` are the [agent tools](../guides/agents-and-routing.md#what-agents-may-read) of the dock. |
| `PUT` | `/docks/{id}/mirror` | `docks:write` | Body `{"mirror":{"dock_id":"…","destination":"oncall"}}` or `{"mirror":null}`. The dock, with its `mirror`. The [mirror](../guides/mirrors.md) is where Seaport opens a conversation for every new thread that arrives on a dock that only triggers: a destination of another dock of the organization whose replies are on. `404` for a missing dock or destination, `422` for a dock that replies (turn its replies off first), a target that can't reply, or the dock itself. Removing the destination removes the mirror. |
| `DELETE` | `/docks/{id}` | `docks:write` | `204`. Deletes its conversations and ships. |
| `POST` | `/docks/{id}/relink` | `docks:write` | Starts pairing again. The dock. |
| `POST` | `/docks/{id}/unlink` | `docks:write` | Logs the device out (a GitHub dock: uninstalls and forgets its App; a Jira dock: forgets its site, token and secret; a Notion dock: forgets its connection, token and verification; a Slack dock: uninstalls the app it created and forgets it; a webhook dock: forgets its secret and template; a Datadog dock: forgets its secret and mirror; an email dock: forgets the mailbox, its password and its threads). The dock. |
| `POST` | `/docks/{id}/ships` | `ships:write` | Injects an inbound message into an `api` dock. See below. |
| `GET` | `/docks/{id}/destinations` | `docks:read` | The dock's [destinations](../guides/destinations.md), sorted by name, each with the dock's `channel`. |
| `PUT` | `/docks/{id}/destinations/{name}` | `docks:write` | Body `{"target":"…","title":"…"}` (`title` optional). Creates or updates the destination; `200` with it. `400` for a bad name (`^[a-z0-9][a-z0-9_-]{0,63}$`), `422` on a dock whose replies are off or past 64 destinations. |
| `DELETE` | `/docks/{id}/destinations/{name}` | `docks:write` | `204`; `404` when there is none. Conversations opened there stay. |
| `POST` | `/docks/{id}/destinations/{name}/ships` | `ships:write` | Body `{"text":"…","thread_of":"<conversation id>"}` (`thread_of` optional). Opens (or continues) the conversation at the destination and sends `text` as the first message, as the agent's `open` tool does. `201` with the ship; the conversation is its `conversation_id`. |

A dock:

```json
{
  "id": "…",
  "channel": "whatsapp",
  "name": "Support line",
  "address": "34600000000:12@s.whatsapp.net",
  "status": "linked",
  "replies": true,
  "tools": { "history": true, "conversations": true, "attachments": true },
  "created_at": "2025-01-15T10:30:00Z",
  "updated_at": "2025-01-15T10:31:00Z",
  "qr_code": "2@…"
}
```

`status` is `linking`, `linked`, `logged_out` or `failed`. `qr_code` appears only while linking. `replies` is the owner's switch (default `true`): off, nothing can be posted on the dock, its messages only trigger the agent. `tools` are the owner's switches of what agents may read there besides the messages they are handed (each default `true`): `history` (earlier messages), `conversations` (the dock's chats in the MCP `conversations` list) and `attachments` (the files people send). They bind agents only; this API reads everything the caller's role allows. See [What agents may read](../guides/agents-and-routing.md#what-agents-may-read).

**Inject a message** (`POST /docks/{id}/ships`) only works on `api` docks (else `422`):

```json
{
  "chat_id": "chat-1",
  "chat_kind": "direct",
  "chat_title": "Ana",
  "message_id": "m-1001",
  "sender_id": "+34600000000",
  "sender_name": "Ana",
  "text": "Hello",
  "sent_at": "2025-01-15T10:30:00Z",
  "chat_handles": [],
  "sender_handles": [],
  "addressed": false,
  "images": [{ "name": "photo.png", "data": "<base64>" }],
  "files": [{ "name": "report.pdf", "data": "<base64>" }]
}
```

- Required: `chat_id`, `message_id`, and `text` (or `images`/`files`). `chat_kind` is `direct` (default) or `group`. `sent_at` defaults to now. At most 16 handles each.
- `chat_handles` and `sender_handles` are the identities customs matches; `chat_id` and `sender_id` are used when empty. `addressed` says a group message mentions the account.
- `images` and `files` (any other file, kept as a document) are base64 inside the JSON, so the whole body stays under 1 MiB.
- Answer: `201` with the ship and `"duplicate": false`. A repeated `message_id` answers `200` with `"duplicate": true` and stores nothing.

See [API docks](../guides/api-docks.md).

### WhatsApp docks

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/docks/{id}/whatsapp` | `docks:read` | The dock's settings (below). `422` for a dock of another channel. |
| `PUT` | `/docks/{id}/whatsapp` | `docks:write` | Body with any of `react`, `emoji` and `mark_read` (at least one; only those change). Answers every setting. `400` for an `emoji` that isn't one emoji. |

```json
{ "react": true, "emoji": "👀", "mark_read": false }
```

What the dock does to a message once an agent has it (queued for one; held messages and the account's own chat are left alone). `react` (default `false`) reacts with `emoji` (default `👀`, any single emoji); `mark_read` (default `false`) sends the read receipt. See [WhatsApp](../guides/whatsapp.md#seen-by-the-agent).

### GitHub docks

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/docks/{id}/github` | `docks:read` | The dock's App and installations (below). `422` for a dock of another channel. |
| `POST` | `/docks/{id}/github/manifest` | `docks:write` | Body `{"organization":"acme","name":"Seaport QA"}`, both optional (no organization: the user's account; name: `Seaport <dock name>`, at most 34 characters). `{"action_url":"…","manifest":"…"}`: the web posts `manifest` as a form field to `action_url` on GitHub. The URL carries a signed state valid for 1 hour. |

```json
{
  "app": {
    "app_id": 123456,
    "slug": "seaport-qa",
    "name": "Seaport QA",
    "owner": "acme",
    "owner_type": "Organization",
    "html_url": "https://github.com/apps/seaport-qa",
    "created_at": "2025-01-15T10:30:00Z"
  },
  "installations": [
    { "id": 9, "account": "acme", "account_type": "Organization", "suspended": false, "created_at": "2025-01-15T10:31:00Z" }
  ],
  "webhook_url": "https://port.example.com/github/webhook/<dock-id>",
  "reachable": true,
  "install_url": "https://github.com/apps/seaport-qa/installations/new?state=…"
}
```

`app` is `null` until the App is created. `reachable` is `false` when `SEAPORT_PUBLIC_URL` is plain `http` or loopback (GitHub couldn't deliver webhooks). No secret of the App is ever answered. See [GitHub](../guides/github.md).

### Jira docks

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/docks/{id}/jira` | `docks:read` | The dock's site (below). Never the token or the secret. `422` for a dock of another channel. |
| `PUT` | `/docks/{id}/jira` | `docks:write` | Body `{"site":"https://example.atlassian.net","email":"bot@example.com","api_token":"…"}`. Seaport checks the site against `SEAPORT_JIRA_HOSTS` (`400` if not allowed) and the credentials with `GET /rest/api/3/myself` (`422` if Jira refuses them), stores them sealed and links the dock (address = the site's host). The first link makes the webhook secret and answers it in `secret`; linking again keeps it and answers none. |
| `POST` | `/docks/{id}/jira/secret` | `docks:write` | Makes a new webhook secret (the old one stops working) and answers it in `secret`. |

```json
{
  "site": {
    "site": "https://example.atlassian.net",
    "account_id": "5b10a2844c20165700ede21g",
    "display_name": "Seaport Bot",
    "email": "bot@example.com"
  },
  "webhook_url": "https://port.example.com/jira/webhook/<dock-id>",
  "reachable": true,
  "secret": "…",
  "hosts": ["*.atlassian.net"]
}
```

`site` is `null` until the dock is linked. `secret` appears only in the answers that made it (first link, rotate). `reachable` is `false` when `SEAPORT_PUBLIC_URL` is plain `http` or loopback. `hosts` is the site allow-list. See [Jira](../guides/jira.md).

### Notion docks

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/docks/{id}/notion` | `docks:read` | The dock's connection and webhook verification (below). Never the connection's token; the pending verification token only with `docks:write`. `422` for a dock of another channel. |
| `PUT` | `/docks/{id}/notion` | `docks:write` | Body `{"token":"ntn_…"}`. Seaport checks it with `GET /v1/users/me` (`422` if Notion refuses it), stores it sealed and links the dock (address = the workspace's name). The same connection keeps its verification; another one resets it. |
| `POST` | `/docks/{id}/notion/verification` | `docks:write` | Body `{"verification_token":"…"}`: confirms the pending token Notion posted to the webhook (the admin pasted it in Notion and Notion accepted it). It must equal the pending one (`422` otherwise, and when no token has arrived yet; `409` when the webhook is verified already); from then on it checks every event. |
| `DELETE` | `/docks/{id}/notion/verification` | `docks:write` | Forgets the verification token, so that a new subscription's token can be taken. Events are refused until it is confirmed. |

```json
{
  "workspace": {
    "workspace_id": "13950b26-c203-4f3b-b97d-93ec06319565",
    "workspace_name": "Acme",
    "bot_id": "432889f7-b4d8-815b-93c7-00276ea7120a",
    "bot_name": "Seaport",
    "created_at": "2026-12-15T10:00:00Z"
  },
  "webhook_url": "https://port.example.com/notion/webhook/<dock-id>",
  "reachable": true,
  "verification": {"state": "pending", "token": "secret_…", "received_at": "2026-12-15T10:01:00Z", "offers": 1}
}
```

`workspace` is `null` until the dock is linked. `verification.state` is `none`, `pending` (with the `token` Notion sent, shown until it is confirmed and only to callers with `docks:write`; `offers` counts the tokens received since the last reset, more than one per subscription or **Resend token** means someone else posted one) or `verified` (with `verified_at`; the token is never shown again). `reachable` is `false` when `SEAPORT_PUBLIC_URL` is plain `http` or loopback. See [Notion](../guides/notion.md).

### Webhook docks

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/docks/{id}/webhook` | `docks:read` | The dock's endpoint and template (below). Never the secret. `422` for a dock of another channel. |
| `PUT` | `/docks/{id}/webhook` | `docks:write` | Body `{"template":{…},"sample":{…}}`. Checks and stores the template (`400` naming the field when it doesn't compile); with a `sample` (a JSON object or array of objects, the first renders) the answer has a `preview`. |
| `POST` | `/docks/{id}/webhook/secret` | `docks:write` | Makes a new secret (the old one stops working) and answers it in `secret`. |

```json
{
  "url": "https://port.example.com/hooks/<dock-id>",
  "reachable": true,
  "template": {"chat_id": "{{.issue.id}}", "text": "[{{.level}}] {{.issue.title}}"},
  "has_secret": true,
  "secret": "…",
  "preview": {"chat_id": "WEB-1", "chat_title": "WEB-1", "external_id": "hook-…", "sender_id": "webhook", "sender_name": "Alerts", "text": "[error] Checkout fails"}
}
```

The template's fields are `chat_id`, `chat_title`, `external_id`, `sender_id`, `sender_name`, `text`, `tags` and `agent`, each at most 4096 characters. `secret` appears only in the rotate answer; `preview` only in a `PUT` with a sample, and its `errors` names the fields whose template failed (their default is used). `reachable` is `false` when `SEAPORT_PUBLIC_URL` is plain `http` or loopback. See [Webhooks](../guides/webhooks.md).

### Datadog docks

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/docks/{id}/datadog` | `docks:read` | The dock's endpoint, the payload to paste in Datadog and its [mirror](../guides/mirrors.md) (below). Never the secret. `422` for a dock of another channel. |
| `PUT` | `/docks/{id}/datadog` | `docks:write` | The same as `PUT /docks/{id}/mirror` (kept for older clients; answers the Datadog info). |
| `POST` | `/docks/{id}/datadog/secret` | `docks:write` | Makes a new secret (the old one stops working) and answers it in `secret`. |

```json
{
  "url": "https://port.example.com/datadog/webhook/<dock-id>",
  "reachable": true,
  "payload": "{\n  \"id\": \"$ID\",\n  \"alert_id\": \"$ALERT_ID\", …}",
  "has_secret": true,
  "mirror": {"dock_id": "…", "destination": "oncall"},
  "secret": "…"
}
```

`secret` appears only in the rotate answer. `reachable` is `false` when `SEAPORT_PUBLIC_URL` is plain `http` or loopback. See [Datadog](../guides/datadog.md).

### Email docks

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/docks/{id}/email` | `docks:read` | The dock's mailbox (below). Never the password. `422` for a dock of another channel. |
| `PUT` | `/docks/{id}/email` | `docks:write` | Body below. Seaport validates it (`400`: address, hosts without scheme or path, `tls` other than `tls`/`starttls`, ports, missing password), logs in to IMAP, opens the folder and logs in to SMTP within 45 s (`422` if refused, unreachable, an untrusted certificate or a private address without `SEAPORT_EMAIL_PRIVATE`), stores the password sealed and links the dock (address = the mailbox address). A first link starts at the end of the folder; linking again keeps the position. |

```json
{
  "address": "support@example.com",
  "display_name": "Support",
  "imap": { "host": "imap.example.com", "port": 993, "tls": "tls" },
  "smtp": { "host": "smtp.example.com", "port": 587, "tls": "starttls" },
  "username": "support@example.com",
  "password": "…",
  "folder": "INBOX"
}
```

`username` defaults to `address` and `folder` to `INBOX`. The answer of both routes is `{"account": null}` before the first link, then:

```json
{
  "account": {
    "address": "support@example.com",
    "display_name": "Support",
    "imap": { "host": "imap.example.com", "port": 993, "tls": "tls" },
    "smtp": { "host": "smtp.example.com", "port": 587, "tls": "starttls" },
    "username": "support@example.com",
    "folder": "INBOX",
    "connected": true,
    "seen_at": "2026-01-02T15:04:05Z",
    "created_at": "2026-01-02T15:00:00Z"
  }
}
```

`connected` and `last_error` describe the IMAP connection of the process that owns the dock. See [Email](../guides/email.md).

### Slack docks

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/docks/{id}/slack` | `docks:read` | The dock's app, its manifest and URLs (below). `422` for a dock of another channel. |
| `POST` | `/docks/{id}/slack/create` | `docks:write` | Flow A. Body `{"config_token":"xoxe.xoxp-…","name":"Seaport Support"}` (`name` optional, at most 35 characters). Creates the app from the manifest with Slack's `apps.manifest.create` (the token is used once and not kept) and answers `{"install_url":"…"}`: Slack's OAuth page, with a signed state valid for 1 hour, whose redirect lands on `/slack/oauth/callback`. Creating an app on a dock that had one replaces it and puts the dock back to `linking` until the new app is installed. `422` when Slack refuses the token. |
| `POST` | `/docks/{id}/slack/install` | `docks:write` | Answers `{"install_url":"…"}` for an app Seaport created (flow A) that is not installed yet, or to install it again: a fresh signed state valid for 1 hour. It is a separate call because finishing the install replaces the bot token. `422` when the dock has no app or the app was not created by Seaport. |
| `POST` | `/docks/{id}/slack/connect` | `docks:write` | Flow B. Body `{"signing_secret":"…","bot_token":"xoxb-…"}`. Checks the token with `auth.test`, keeps both sealed, links the dock and answers like `GET`. `422` for a token Slack refuses. |

```json
{
  "app": {
    "app_id": "A0123ABCD",
    "name": "Seaport Support",
    "team_id": "T0123ABCD",
    "team_name": "Acme",
    "team_url": "https://acme.slack.com/",
    "bot_user_id": "U0123ABCD",
    "installed": true,
    "managed": true,
    "created_at": "2025-01-15T10:30:00Z"
  },
  "manifest": { "display_information": { "name": "Seaport Support" } },
  "events_url": "https://port.example.com/slack/events/<dock-id>",
  "redirect_url": "https://port.example.com/slack/oauth/callback",
  "reachable": true
}
```

`app` is `null` until an app is connected; `installed` is `false` for an app created but not yet installed. `manifest` is the full app manifest (abridged above) for flow B. `managed` is `true` for an app Seaport created (flow A), the only kind it can install (`POST …/slack/install`). `reachable` is `false` when `SEAPORT_PUBLIC_URL` is plain `http` or loopback. No token or secret is ever answered. See [Slack](../guides/slack.md).

### Conversations

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/conversations` | `conversations:read` | Paginated conversations. Filters `status` (`allowed`, `pending`, `denied`) and `dock_id`. |
| `GET` | `/conversations/{id}` | `conversations:read` | The conversation. |
| `PATCH` | `/conversations/{id}` | `conversations:write` | Body with any of `access` (`auto`, `allow`, `deny`), `group_mode` (`mentions`, `all`, or empty to inherit the dock's) and `title`. The conversation. |
| `GET` | `/conversations/{id}/ships` | `ships:read` | Paginated ships (messages), newest first. With `thread=1`, the ships of every conversation linked with it. |
| `GET` | `/conversations/{id}/turns` | `ships:read` | Paginated [turn summaries](events.md#turn) (the tools an agent called on each delivery), newest first. |
| `GET` | `/conversations/{id}/approvals` | `ships:read` | Paginated [approvals](../guides/approvals.md) of the conversation, newest first. |
| `POST` | `/conversations/{id}/ships` | `ships:write` | Body `{"text":"…"}`. Sends a message as a person would. `201` with the ship. `403` if the conversation isn't allowed. |
| `GET` | `/conversations/{id}/thread` | `conversations:read` | The conversations of its thread (itself included), oldest first. |
| `POST` | `/conversations/{id}/links` | `conversations:write` | Body `{"conversation_id":"…"}`: links the two conversations (their threads merge). The thread's conversations. `400` for itself, `422` past 16 conversations. See [Linked conversations](../guides/linked-conversations.md). |
| `DELETE` | `/conversations/{id}/links` | `conversations:write` | Takes the conversation out of its thread. The conversation. |
| `GET` | `/inbox` | `conversations:read` | Paginated conversations with a preview. Same filters as `/conversations`. |
| `GET` | `/attachments/{id}` | `ships:read` | The file, with its sniffed type: an image, or a document (a file an agent sent) as a download (`Content-Disposition: attachment`). |

A conversation:

```json
{
  "id": "…",
  "thread_id": "…",
  "dock_id": "…",
  "channel": "whatsapp",
  "external_id": "34600000000@s.whatsapp.net",
  "kind": "direct",
  "title": "Ana",
  "access": "auto",
  "group_mode": "mentions",
  "status": "allowed",
  "handles": ["+34600000000"],
  "last_activity_at": "2025-01-15T10:30:00Z",
  "created_at": "2025-01-15T10:00:00Z",
  "updated_at": "2025-01-15T10:30:00Z"
}
```

`kind` is `direct`, `group` or `self`. `thread_id` is shared by linked conversations (equal to `id` for one linked with nothing). A ship:

```json
{
  "id": "…",
  "conversation_id": "…",
  "direction": "in",
  "external_id": "3EB0…",
  "sender_id": "+34600000000",
  "sender_name": "Ana",
  "text": "Hello",
  "status": "queued",
  "agent_id": "…",
  "hold_reason": "",
  "delivery_id": "…",
  "error": "",
  "sent_at": "2025-01-15T10:30:00Z",
  "created_at": "2025-01-15T10:30:01Z",
  "attachments": [{ "id": "…", "kind": "image", "mime": "image/png", "size": 48213, "name": "photo.png", "sha256": "…" }]
}
```

`direction` is `in` or `out`. Inbound `status` is `held`, `queued`, `claimed` or `handled`; outbound is `pending`, `sent` or `failed`. Empty fields are left out. `/inbox` items add `last_ship` (a ship, omitted without `ships:read`), `held`, `queued` and `in_flight`.

Attachment routes answer the raw bytes with `Cache-Control: private, no-store`, `X-Content-Type-Options: nosniff` and `Content-Security-Policy: default-src 'none'; sandbox`; documents as downloads. See [Messages and images](../guides/messages-and-images.md).

### Package requests

Debian packages hosted agents asked for ([Package requests](../guides/hosting/package-requests.md)).

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/package-requests` | `agents:read` | `{"items":[…]}`, newest first, at most 100 (no pages). Filters `agent_id`, `conversation_id` and `open=true` (only those not over yet). |
| `GET` | `/package-requests/{id}` | `agents:read` | The request. |
| `POST` | `/package-requests/{id}/answer` | `agents:write` | Body `{"install":true}` or `{"install":false}`. The request, decided by the caller. `422` when it was already decided or expired. |
| `POST` | `/package-requests/{id}/retry` | `agents:write` | Builds a `failed` request again. The request. `422` in any other state. |

`state` is `pending`, `building`, `restarting`, `done`, `denied`, `expired` or `failed`. A failed one says why in `detail`, `unknown_package` (the name Debian doesn't have, if that is why) and `log` (the end of the build's output). `approval_id` is the question in the chat, when it was asked there too. `automatic` is `true` when the agent's config approved it and no person did; `decided_by` is empty then.

### Approvals

Questions agents asked people ([Approvals](../guides/approvals.md)).

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/approvals` | `ships:read` | Paginated approvals, newest first. Filter `status` (`pending`, `answered`, `cancelled`, `expired`). |
| `GET` | `/approvals/{id}` | `ships:read` | The approval. |
| `POST` | `/approvals/{id}/answer` | `ships:write` | `403` for a [package request](#package-requests)'s question (`kind: "packages"`), here and in `/cancel`. Body `{"option":"…"}` (an option of the approval, any case). The approval, answered by the caller. `422` when it isn't pending (answered, cancelled or expired). Wakes the agent with a system message (also when an ask is blocked on it: a repeat of the answer it gets). |
| `POST` | `/approvals/{id}/cancel` | `ships:write` | Withdraws a pending approval; the agent is told. The approval. |

```json
{
  "id": "0193…", "conversation_id": "…", "agent_id": "…", "ship_id": "…",
  "text": "Deploy v2.3 to production?", "options": ["Approve", "Reject"],
  "status": "answered", "answer": "Approve", "answered_by": "Ana",
  "expires_at": "2025-01-16T10:30:00Z", "created_at": "2025-01-15T10:30:00Z", "answered_at": "2025-01-15T10:41:00Z"
}
```

`ship_id` is the outbound message that carries the question; `answered_ship_id` names the inbound message that answered from a channel.

### Customs

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/docks/{id}/customs` | `customs:read` | `{"policy":{…},"rules":[…]}`. |
| `PATCH` | `/docks/{id}/customs/policy` | `customs:write` | Body with any of `default` (`ask`, `allow`, `deny`) and `group_mode` (`mentions`, `all`). The customs. |
| `POST` | `/docks/{id}/customs/rules` | `customs:write` | Body `{"effect":"allow"\|"deny","pattern":"+34600000000"}`. `201` with the rule. |
| `DELETE` | `/customs/rules/{id}` | `customs:write` | `204`. |

A rule is `{"id","dock_id","effect","pattern","created_at"}`. A pattern has at most 256 characters, and a dock at most 1000 rules. See [Customs](../guides/customs.md).

### Agents

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/agents` | `agents:read` | Paginated agents. |
| `POST` | `/agents` | `agents:write` | Body `{"name":"…","description":"…"}`. `201` with the agent. `422 QUOTA_EXCEEDED` (`agents`). `409` when the name is taken. |
| `GET` | `/agents/{id}` | `agents:read` | The agent. |
| `PATCH` | `/agents/{id}` | `agents:write` | Body with any of `name` and `description`. The agent. |
| `DELETE` | `/agents/{id}` | `agents:write` | `204`. Revokes its tokens, disconnects it, holds what waits for it. |
| `POST` | `/agents/{id}/clone` | `agents:write` | Body `{"name":"…","description":"…","secrets":false}` (`description` defaults to the source's). `201` with the new agent, which starts as a copy of the source's current config (version 1; none if the source has none); a hosted source makes a hosted clone with the same slots, all stopped. With `secrets: true` every secret is copied (resealed for the clone, `env` kept; no value is returned); without it the clone has none, and whatever resolves a secret its config names (the kit, repo credentials, model keys, starting a slot) answers `422 BUSINESS` naming it. Same rules as `POST /agents` (`409` for a taken name, the agent limit); `404` for an unknown source; `422` (and no clone) when hosting it fails, e.g. over the slot limit. Docks, vault grants, tokens, takeovers and usage are not copied. |
| `GET` | `/docks/{dock}/agents` | `agents:read` | `{"agents":[{"agent_id","name","default"}]}`: the dock's team. |
| `PUT` | `/docks/{dock}/agents/{id}` | `agents:write` | Optional body `{"default":true}`. Assigns the agent. The agent. |
| `DELETE` | `/docks/{dock}/agents/{id}` | `agents:write` | Takes the agent off the dock. The agent. |
| `GET` | `/agents/{id}/config` | `agents:read` | The current [config](agent-config.md): the [profile](agent-profile.md) plus `harness`, `machine`, `machine_digest` and `machine_secrets`. Version `0` and no content when there is none. |
| `PUT` | `/agents/{id}/config` | `agents:write` | Body: the whole config plus `base`. Saves a new version (none if nothing changed). The config. `409 CONFLICT` on a stale `base`; `422 BUSINESS` for a machine on a port with hosting off, a hosted agent's config with no harness or machine, or a machine that names a secret or home the agent doesn't have. |
| `GET` | `/agents/{id}/config/versions` | `agents:read` | `{"versions":[{"version","created_by","created_at"}]}`. |
| `GET` | `/agents/{id}/config/versions/{version}` | `agents:read` | A past config version. |
| `GET` | `/agents/{id}/secrets` | `agents:read` | `{"secrets":[{"name","env","updated_at"}]}`. Never values. |
| `PUT` | `/agents/{id}/secrets/{name}` | `agents:write` | Body `{"value":"…","env":false}`. The secret's name and flags. |
| `DELETE` | `/agents/{id}/secrets/{name}` | `agents:write` | `204`. Refused while an MCP header, or the machine's model keys or repo credentials, name it. |
| `DELETE` | `/agents/{id}/takeovers/{host}` | `browser:use` | Ends the agent's browser takeover at `host` (`takeovers` of the agent, made by the `ask_takeover` tool or the connector's page detector): a person did what the site asked. The agent. |
| `GET` | `/agents/{id}/usage` | `agents:read` | Query `days` (default 30, at most 366). `{"days":[{"day","provider","model","requests","input_tokens","output_tokens","cache_write_tokens","cache_read_tokens","web_search_requests","web_fetch_requests"}]}` (the last two: Anthropic server tool calls, billed per call). |

An agent:

```json
{
  "id": "…",
  "name": "support",
  "description": "Answers customers",
  "created_by": "Ana",
  "created_at": "2025-01-15T10:00:00Z",
  "updated_at": "2025-01-15T10:00:00Z",
  "profile_version": 3,
  "docks": [{ "dock_id": "…", "default": true }]
}
```

A name has 1 to 32 lowercase letters, digits, `-` or `_`, starting with a letter or digit. A description has at most 1000 characters. See [Agents and routing](../guides/agents-and-routing.md).

### Crew

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/crew` | `crew:read` | `{"agents":[…]}`: every connected connector, in every process. |
| `GET` | `/crew/tokens` | `crew-tokens:read` | Paginated tokens. Filter `agent_id`. |
| `POST` | `/crew/tokens` | `crew-tokens:write` | Body `{"name":"…","agent_id":"…","expires_at":"2026-01-01T00:00:00Z"}`. `201` with the token and its value, **once**. `409 CONFLICT` when the agent is hosted: a hosted agent works only through its slots. |
| `DELETE` | `/crew/tokens/{id}` | `crew-tokens:write` | `204`. Closes the token's live connections. |

A crew token:

```json
{
  "id": "…",
  "name": "laptop",
  "agent_id": "…",
  "agent_name": "support",
  "hint": "sp_crew_AbCd",
  "created_by": "Ana",
  "created_at": "2025-01-15T10:00:00Z",
  "expires_at": null,
  "last_used_at": null,
  "token": "sp_crew_…"
}
```

`token` appears only in the create answer, with `Cache-Control: no-store`; the port keeps its SHA-256 only. `agent_id` is required. `expires_at` is optional, in the future and within 5 years. At most 100 active tokens per organization (`422 QUOTA_EXCEEDED`, `crew_tokens`). `slot` shows on tokens a hosted slot uses.

A crew status agent: `session`, `agent_id`, `agent_name`, `name`, `concurrency`, `steer`, `profile_version`, `outdated`, `remote`, `connected_at` and `deliveries` (`id`, `conversation_id`, `ships`, `since`).

### Hosting

Builds, homes and hosted agents. What a hosted agent runs is its [config](agent-config.md) (`harness` and `machine`), saved with `PUT /agents/{id}/config`. Permissions: `hosting:read` and `hosting:write` for builds, hosting, slots, logs and sign-in; the homes routes use `agents:read` and `agents:write`, because a home is part of an agent's config.

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `POST` | `/agents/{id}/build` | `hosting:write` | Optional body `{"force":false}`. `202` with the build of the agent's current machine. Builds are keyed by content: agents whose machines build the same image share one. |
| `GET` | `/agents/{id}/build` | `hosting:read` | The build of the agent's current machine. |
| `POST` | `/homes?harness=rness\|claude-code` | `agents:write` | Raw `application/x-tar` or `application/gzip` body, at most 25 MiB. `201` with the home. |
| `GET` | `/homes/rules` | `agents:read` | What each harness's home may hold. |
| `GET` | `/homes/{digest}` | `agents:read` | The home's digest, harness, files and size. |
| `GET` | `/homes/{digest}/archive` | `agents:read` | The home as a tar. |
| `GET` | `/homes/{digest}/files/{path…}` | `agents:read` | One file of the home. |
| `GET` | `/hosting` | `hosting:read` | `{"agents":[…],"runtime":"off"\|"docker"}`: every hosted agent. |
| `GET` | `/agents/{id}/hosting` | `hosting:read` | The agent's hosting: `agent_id`, `slots`, `updated_by`, `updated_at`, `autoscale`, and `working`/`waiting`: its conversations being worked now and those queued behind them. |
| `PUT` | `/agents/{id}/hosting` | `hosting:write` | Body `{"slots":1}`. Hosts the agent on its config's machine, or changes its slots. `422 BUSINESS` when its config has no harness and machine; `409 CONFLICT` while the agent has live crew tokens for people's machines (revoke them first). |
| `PATCH` | `/agents/{id}/hosting` | `hosting:write` | Body `{"autoscale":true}` and/or `{"alerts":{"dock_id","destination","wait"}}` (`{"alerts":null}`: off). How the hosted agent runs: with `autoscale` on, another of its slots starts when a conversation has waited a minute with every running slot full, and an extra slot idle for 5 minutes stops. With `alerts`, the port tells that dock destination when a slot fails, the agent's image fails or builds for 45 minutes, or a conversation waits `wait` (default `10m`, `1m` to `24h`), and again when it clears; `404` when the destination isn't the dock's, `422 BUSINESS` when the dock can't open conversations or its replies are off. The agent's hosting (with `alerts`: where they go and `error`, why the last notice couldn't be sent); `404` when it isn't hosted. |
| `DELETE` | `/agents/{id}/hosting` | `hosting:write` | `204`. Running slots must be stopped first. |
| `GET` | `/agents/{id}/hosting/egress` | `hosting:read` | `{"denials":[{"slot","host","count","last_seen"}]}`. |
| `POST` | `/agents/{id}/hosting/slots/{slot}/start` | `hosting:write` | `202` with the agent's hosting. |
| `POST` | `/agents/{id}/hosting/slots/{slot}/stop` | `hosting:write` | `202` with the agent's hosting. |
| `GET` | `/agents/{id}/hosting/slots/{slot}/logs` | `hosting:write` | Query `lines` (default 300, at most 2000). `{"slot","log"}`. |
| `GET` | `/agents/{id}/hosting/slots/{slot}/account` | `hosting:read` | `{"slot","supported","logged_in","method","subscription"}`. |
| `POST` | `/agents/{id}/hosting/slots/{slot}/login` | `hosting:write` | Starts a subscription sign-in. `202`. Experimental. |
| `GET` | `/agents/{id}/hosting/slots/{slot}/login` | `hosting:write` | The sign-in's state: `id`, `slot`, `state`, `url`, `detail`. |
| `POST` | `/agents/{id}/hosting/slots/{slot}/login/code` | `hosting:write` | Body `{"code":"…"}`. `202`. |
| `GET` | `/agents/{id}/hosting/slots/{slot}/browser` | `browser:use` | WebSocket: the slot's browser over CDP (the web app's [viewer](../guides/hosting/browser.md)). Same-origin only. One viewer per slot (`409 CONFLICT` for a second); `422 BUSINESS` when the agent's machine has no browser, its profile has it off, or the slot isn't running. Ends after 10 minutes without a message or 2 hours in all. |

Modes are exclusive: `POST /crew/tokens` for a hosted agent is `409 CONFLICT` (stop hosting it first), as is hosting an agent that has live tokens.

A slot: `index`, `state` (`stopped`, `starting`, `running`, `stopping`, `failed`), `detail`, `image`, `config_version` (the config version it started on), `outdated` (its machine is no longer the agent's current one, or it runs another image than the agent's current build, which is ready; it is restarted once idle and the new image is built), `started_at`, `active_at`, `updated_at`. A build: `digest`, `agent_id` (the agent that asked for it last), `state` (`building`, `ready`, `failed`), `base`, `image`, `detail`, `log` (the tail, on the build route only), `started_at`, `finished_at`, `updated_at`.

Builds, slots and hosted runs need `SEAPORT_RUNTIME=docker`; with it `off` they are refused. See [Hosted agents](../guides/hosting/hosted-agents.md) and [Harness homes](../guides/hosting/harness-homes.md).

### Schedules

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/schedules` | `schedules:read` | Paginated schedules. Filters `conversation_id`, `agent_id` (the agent that set an alarm) and `done=true` (also the one-shots that already ran; hidden by default). |
| `POST` | `/schedules` | `schedules:write` | Body `{"conversation_id","name","cron","timezone","text","agent_id","enabled"}` (`timezone` defaults to `UTC`, `enabled` to `true`, `agent_id` is optional). Give `at` (RFC 3339, at least 30 seconds ahead) instead of `cron` for a one-shot; exactly one of them. `201` with the schedule. `400` for an invalid or never-firing expression or an unknown time zone; `422` for an expression that fires more often than every 5 minutes, and `422 QUOTA_EXCEEDED` past `SEAPORT_MAX_SCHEDULES`; `409` for a name already used. |
| `POST` | `/schedules/preview` | `schedules:read` | Body `{"cron","timezone"}`. `{"preview":[…]}`, the next three times; saves nothing. |
| `GET` | `/schedules/{id}` | `schedules:read` | The schedule. |
| `PATCH` | `/schedules/{id}` | `schedules:write` | Any of `name`, `cron`, `at`, `timezone`, `text`, `enabled`, `agent_id` (`""` clears it). `at` moves a one-shot and arms it again; `cron` on a one-shot (or `at` on a recurring one) is `422`. `next_at` is recomputed. The schedule. |
| `DELETE` | `/schedules/{id}` | `schedules:write` | `204`. |
| `POST` | `/schedules/{id}/run` | `schedules:write` | Posts the message now and answers the ship. The schedule's next time doesn't change, and a one-shot isn't marked done. |
| `GET` | `/conversations/{id}/schedules` | `schedules:read` | Paginated schedules of a conversation, `done=true` for the finished one-shots too (`404` for one that isn't yours). |

A schedule: `id`, `conversation_id`, `agent_id` (absent: the dock's routing decides), `name`, `cron` (empty for a one-shot), `run_at` and `done_at` (one-shots), `created_by` (the agent that set it: an alarm), `timezone`, `text`, `enabled`, `next_at`, `last_at`, `last_ship_id`, `created_at`, `updated_at` and `preview` (the next three times, empty while it is switched off). See [Schedules](../guides/schedules.md).

### Vaults

Shared memory of agents: see [Vaults](../guides/vaults.md). `{id}` is a vault's id, `{entry}` an entry's id; a vault, entry, agent or dock of another organization is `404`.

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/vaults` | `vaults:read` | Paginated vaults (with their `entries` count). |
| `POST` | `/vaults` | `vaults:write` | Body `{"name","title","description"}`. `201` with the vault. `400` for a bad name (`^[a-z0-9][a-z0-9_-]{0,63}$`); `409` when the name is taken; `422 QUOTA_EXCEEDED` (`vaults`) past `SEAPORT_MAX_VAULTS`. |
| `GET` | `/vaults/{id}` | `vaults:read` | The vault plus who has it: `agents` (`agent_id`, `name`, `mode`, `created_at`) and `docks` (`dock_id`, `name`, `channel`, `mode`, `created_at`). |
| `PATCH` | `/vaults/{id}` | `vaults:write` | Body with `title` and/or `description` (at least one). The vault. |
| `DELETE` | `/vaults/{id}` | `vaults:write` | `204`. Deletes its entries, their versions and every grant. |
| `PUT` | `/vaults/{id}/agents/{agent}` | `vaults:write` | Body `{"mode":"read"\|"write"}`. Grants the vault to the agent, or changes its mode. The vault's grants (`agents`, `docks`). |
| `DELETE` | `/vaults/{id}/agents/{agent}` | `vaults:write` | `204`. `404` when the agent has no grant. |
| `PUT` | `/vaults/{id}/docks/{dock}` | `vaults:write` | Body `{"mode":"read"\|"write"}`. As the agent's route, for a dock. |
| `DELETE` | `/vaults/{id}/docks/{dock}` | `vaults:write` | `204`. `404` when the dock has no grant. |
| `GET` | `/vaults/{id}/entries` | `vaults:read` | Paginated entry summaries (`id`, `name`, `first_line`, `version`, `provenance`, `updated_at`), by name. With `q=words` it searches instead: `{"hits":[{"vault_id","vault","entry_id","name","snippet","version","provenance","updated_at"}]}`, at most 20, not paginated. |
| `POST` | `/vaults/{id}/entries` | `vaults:write` | Body `{"name","body"}`. `201` with the entry. `409` when the name exists; `400` for a bad name, a body over 64 KiB or one that looks like a credential (`details.field` = `body`); `422 QUOTA_EXCEEDED` (`vault_entries`) past 2000 entries. |
| `GET` | `/vaults/{id}/entries/{entry}` | `vaults:read` | The entry, with its `body`, `version` and `provenance`. |
| `PUT` | `/vaults/{id}/entries/{entry}` | `vaults:write` | Body `{"body","base"}`. `base` must be the entry's current version. A new version. `409` when the entry changed meanwhile (read it again). |
| `DELETE` | `/vaults/{id}/entries/{entry}` | `vaults:write` | `204`. The versions are kept until the vault is deleted. |
| `GET` | `/vaults/{id}/entries/{entry}/versions` | `vaults:read` | `{"versions":[{"entry_id","version","name","body","provenance","created_at"}]}`, newest first, at most 100. |
| `POST` | `/vaults/{id}/entries/{entry}/revert` | `vaults:write` | Body `{"version":2}`. Saves that version's text as a new version. The entry. |
| `GET` | `/agents/{id}/vaults` | `vaults:read` | `{"vaults":[{"vault","mode"}]}`: the vaults granted to the agent itself. |
| `GET` | `/docks/{id}/vaults` | `vaults:read` | `{"vaults":[{"vault","mode"}]}`: the vaults granted to the dock. |

An entry: `id`, `vault_id`, `name`, `body`, `version` (1 at creation, +1 per save), `provenance` and `created_at`, `updated_at`. `provenance` is `{"kind":"user"|"agent","by","conversation_id","dock_id"}`: the person's name, or the agent's name with the conversation and dock it was working. A vault: `id`, `name`, `title`, `description`, `entries`, `created_at`, `updated_at`.

### Members and access (iam mode, optional)

Only with `SEAPORT_AUTH=iam` and `IAMKIT_SERVER_CLIENT_ID` set (otherwise these routes don't exist: `404`). They have no Seaport permission: any signed-in person may call them, and Seaport acts **as that person** against IAMKit, which enforces its own `iam:org:*` permissions (a refusal is `403` with IAMKit's message). The caller must be a person, by browser session or bearer access token; an API key is `403` (`sign in as a person`). See [IAM mode](../guides/operations/iam-mode.md) and [Members](../guides/members.md).

| Method | Path | Permission | Body and response |
| :--- | :--- | :--- | :--- |
| `GET` | `/members/access` | IAMKit `iam:org:*` | What the caller may do: `{"members","invite","assign_roles","remove","keys_read","keys_write"}`, all `false` when they can't administer the organization (never an error). |
| `GET` | `/members` | `iam:org:members:read` + `iam:org:roles:read` | Members: `id`, `name`, `email`, `active`, `you`, `role` (`Admin`, `Operator`, `Viewer` or empty), `manages_members` and `other_roles` (IAMKit roles Seaport leaves alone). |
| `PUT` | `/members/{user}` | `iam:org:roles:assign` | Body `{"role","manages_members"}`. Replaces the member's Seaport role (and the "Seaport member admins" companion role); other roles are untouched. The member. `422` for your own access, `403` for a role you don't hold. Takes effect at the person's next token refresh (15 minutes at most). |
| `DELETE` | `/members/{user}` | `iam:org:members:write` | `204`. Immediate. `422` for yourself. |
| `GET` | `/members/invitations` | `iam:org:invitations:write` + `iam:org:roles:assign` | Pending invitations: `id`, `email`, `status`, `role`, `manages_members`, `expires_at`, `link`. |
| `POST` | `/members/invitations` | `iam:org:invitations:write` + `iam:org:roles:assign` | Body `{"email","role","manages_members"}`. `201` with the invitation; `link` is the accept URL (IAMKit may not email it). `403` for a role you don't hold. |
| `POST` | `/members/invitations/{id}/resend` | `iam:org:invitations:write` | A new token and `link`. |
| `DELETE` | `/members/invitations/{id}` | `iam:org:invitations:write` | `204`. |
| `GET` | `/members/api-keys` | `iam:org:api-keys:read` | The organization's API keys on Seaport: `id`, `name`, `role`, `permissions`, `hint` (last characters), `state` (`active`, `revoked`, `expired`), `expires_at`, `last_used_at`, `created_at`. |
| `POST` | `/members/api-keys` | `iam:org:api-keys:write` | Body `{"name","role","expires_in"}` (`expires_in`: `1h`–`8760h` or `never`). `201` with the key and its `value`, **shown once**. `403` for a role you don't hold. |
| `DELETE` | `/members/api-keys/{id}` | `iam:org:api-keys:write` | `204`. `404` for a key that isn't an organization key of Seaport. |

### Events

| Method | Path | Permission | Response |
| :--- | :--- | :--- | :--- |
| `GET` | `/events` | none of its own | A Server-Sent Events stream. See [Events](events.md). |

## Crew routes

These routes are for agents, not for people. They authenticate with a **crew token** (`Authorization: Bearer sp_crew_…`), which belongs to one agent and one organization. A missing or unknown token gets `401` (`missing or invalid token`). They aren't under `/api/`, and an admin credential doesn't open them (in `none` mode they need no token).

| Method | Path | Response |
| :--- | :--- | :--- |
| `GET` | `/crew/ws` | WebSocket upgrade: the agent's connection. See [Crew protocol](crew-protocol.md). |
| `POST` | `/mcp` | The MCP server (streamable HTTP). See [MCP tools](mcp-tools.md). |
| `GET` | `/crew/profile` | The agent's kit: its profile with secrets resolved, `env` and `revision`. See [Agent profile](agent-profile.md). Query `agent=<name>` names the agent in `none` mode; with a token it must match. `Cache-Control: no-store`. |
| `GET` | `/crew/attachments/{id}` | An attachment's bytes (an image, or a document as a download). Only for conversations on the agent's docks, else `404`; `403` when the dock's `attachments` switch is off. |
| `POST` | `/crew/approvals` | Ask an approval as the agent. Body `{"conversation_id","text","options":[…],"wait_seconds"}`. `201` with the approval (`id`, `status`, `options`, `answer`, …). With `wait_seconds` (at most 290, cut to the request deadline) it blocks until answered. Agent tokens only. Same rules as the MCP `ask_approval` tool. |
| `GET` | `/crew/approvals/{id}` | The agent's approval; `?wait_seconds=N` blocks while pending. Another agent's is `404`. |
| `POST` | `/crew/takeovers` | Ask a browser takeover as the agent: the `ask_takeover` tool over HTTP, for the connector's page detector (the profile's `browser_detect`). Body `{"host","kind","note","detected","path","conversation_id","wait_seconds"}`; `detected: true` records it as the detector's (`by: detector`) with the page's `path` (no query). `201` with `{"host","kind","notified","done","pending_takeovers"}`. Agent tokens only; a `conversation_id` of a dock the agent isn't on is `404`. Same rules as `ask_takeover`. |
| `POST` | `/crew/reply` | A reply as the agent, with files. Body `{"conversation_id","text","files":[{"name","data"}]}` (`data` base64; body up to about 35 MiB). `201` `{"ship_id","status"}`. Agent tokens only (`403` without an agent). Same rules as the MCP `reply` tool. |
| `GET` | `/crew/workspace` | A hosted slot's plan for `/workspace`: `slot`, `harness`, `repo_config`, `persistent`, `repos`, `sign_in`, with repo credentials resolved. Only a slot's own token gets it; any other is `403`. |
| `POST` | `/crew/github/token` | A GitHub App token for one repository. Body `{"repository":"owner/repo","host":"github.com"}` (`host` optional: another host than the port's GitHub is `404`). `200` `{"token","expires_at","repository","host","api_url","app"}`, `Cache-Control: no-store`. Only an agent's crew token, and only for a repository where the App of one of its GitHub docks is installed and active; else `404` (`403` without an agent: `none` mode). See [GitHub](../guides/github.md#act-on-github-as-the-app). |
| `*` | `/gateway/{provider}/…` | The model gateway for hosted slots: `anthropic`, `openai`, `openrouter`, `groq`, `deepseek`. |

The gateway is for hosted slots only: it takes the slot token as the bearer or as `x-api-key`, drops the caller's own `Authorization`, adds the real provider key (the agent's secret that its machine's `models` names) and forwards:

- `anthropic` (Anthropic's protocol, `x-api-key`): `/v1/messages` and `/v1/messages/count_tokens`, `/v1/models` and what is under it, `/v1/files` and what is under it;
- `openai`, `openrouter`, `groq`, `deepseek` (the OpenAI protocol, `Authorization: Bearer`; the slot's `<PROVIDER>_BASE_URL` already ends in the gateway path, so these come bare): `/chat/completions`, `/responses` and what is under it, `/embeddings`, `/models` and what is under it.

Any other path under it answers `404`. It streams responses and records the token usage of successful calls (Messages; Chat Completions, Responses and embeddings: a stream is metered when it carries usage, which Chat Completions does with `stream_options.include_usage`) in `GET /api/v1/agents/{id}/usage`. Errors come back in the provider's error shape. It isn't covered by the API rate limit. Where it forwards to is `SEAPORT_GATEWAY_<PROVIDER>_URL`. See [Network](../guides/hosting/network.md).

> [!NOTE]
> `/crew/profile`, `/crew/workspace` and `/crew/github/token` hand out secrets. They only answer the crew credential of the agent itself, never an admin credential. See [Security model](../explanation/security-model.md).
