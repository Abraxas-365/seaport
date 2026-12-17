# Security model

What Seaport protects, who it trusts, and where each guarantee comes from, so you can judge whether it fits your deployment.

Seaport sits between strangers who send messages and agents that can act on them. The design assumes two things: anyone can message a connected dock (a number, a GitHub repository, a Jira project, a Slack workspace), and the text of a message is untrusted input to an agent. Most of the model follows from that.

## Threats it is built for

| Threat | What stops it |
| :--- | :--- |
| A stranger forges the `From` of an email, or names another thread's `Message-ID` to join it. | The mailbox's own `Authentication-Results` must vouch for the sender (`SEAPORT_EMAIL_REQUIRE_AUTH`), and a message joins a thread only if its sender is already in it. See [Email](#email). |
| A stranger messages a dock and wakes your agent. | [Customs](#customs-are-the-gate): nothing reaches an agent until you allow the chat. |
| A prompt-injected agent changes who can reach it. | Agents have no tool that edits customs, docks or tokens. |
| A secret leaks through the admin API, an event or an agent tool. | Secrets are sealed and never returned. |
| One customer reads another's data. | Every row belongs to an organization, and other organizations' objects are `NotFound`. |
| A hosted agent steals your model key or reaches your network. | The key never enters the container, and egress is an allowlist. |
| A web page attacks the port from a browser. | Origin checks, strict cookies and a locked-down content policy. |
| Someone floods the port. | Rate limits and quotas. |

It does not defend against a malicious operator: whoever holds the admin credential, the database and the secret key controls everything.

## Modes

`SEAPORT_AUTH` picks who may call the port.

| Mode | Who calls | Rules |
| :--- | :--- | :--- |
| `none` | Anyone on this machine. One organization. | Loopback only. The port refuses to start on another address. |
| `token` | Whoever holds the admin token. One organization. | The token is at least 16 characters. |
| `iam` | People and API keys from IAMKit. Many organizations. | Permissions per role. See [IAM mode](../guides/operations/iam-mode.md). |

In `none` mode, the port goes further than binding to loopback. It answers only to loopback `Host` names, which defeats a web page that re-points its own domain at `127.0.0.1` (DNS rebinding). It also refuses any request with a forwarding header (`X-Forwarded-For`, `Forwarded` and similar). A reverse proxy or tunnel on the same machine would make remote callers look local, and these headers are how it shows. If you put a proxy in front, use `token` or `iam`.

Agents don't use these credentials. Each connects with a **crew token** of its own, tied to one agent and one organization. Only a hash of the token is stored, and it is shown once. Revoking it closes its connections in every process. In `none` and `token` mode, every admin credential holds every permission. In `iam` mode, [permissions](../reference/permissions.md) come from roles.

### Browsers

The web app signs in with an HttpOnly cookie set to `SameSite=Strict`, and `Secure` when the public URL is `https`. In `iam` mode the cookie holds only a random id: IAMKit's tokens stay on the server, sealed. Writes that a browser sends from another origin are rejected. The web app is served with a content security policy that allows only its own scripts, forbids framing (`frame-ancestors 'none'`), and has no inline scripts.

## Customs are the gate

[Customs](../guides/customs.md) decide whether a chat may reach an agent: an owner's override, deny rules, allow rules, then the dock's default. A new dock asks first. A message from a chat that isn't allowed is held, and the agent never sees it.

Agents can't move this gate. The tools they get (`reply`, `history`, `attachment`, `conversations`, and `skill`) read and answer; none of them allows a chat, edits a rule or touches a token. An agent that is tricked by a message still can't let more strangers in. The `reply` tool answers only allowed chats, so it can't start a conversation with someone you haven't allowed.

## Email

An email dock trusts two things it can't check itself, so it narrows them. **Who wrote the mail:** `From` is the sender's say-so; Seaport relies on the `Authentication-Results` header that the mailbox's own server adds (SPF, DKIM, DMARC aligned with `From`) and skips mail that failed or has no such header (`SEAPORT_EMAIL_REQUIRE_AUTH`, default on). Turning that off accepts unverified mail, marked in its text, and customs rules on addresses are then only as strong as the sender is honest; use it only for a server that adds no header but refuses spoofed senders. **Whose thread it is:** `In-Reply-To` and `References` are also the sender's say-so, so a message joins a thread only when its sender is already in it, and replies go to the sender plus the To/Cc of messages that passed customs (at most 10), never to addresses taken from held or denied mail. The servers a dock may name are limited by `SEAPORT_EMAIL_HOSTS` and by the public-address check. See [Answer email](../guides/email.md#who-wrote-it).

## Secrets

Secrets are the WhatsApp session keys, the GitHub App's private key, webhook secret and client secret, the Jira API token and webhook secret, the Notion connection token and webhook verification token, the webhook and Datadog docks' secrets, mailbox passwords, the Slack app's client secret, signing secret and bot token, agent secrets (such as repo credentials or model keys), message attachments (images and files), harness homes, and, in `iam` mode, IAMKit tokens of browser sessions. They are sealed in the database with `SEAPORT_SECRET_KEY` (AES-GCM), and each value is sealed for its own place, so a value copied to another row doesn't open.

- **Never returned.** The admin API answers secret names and flags, never values. The code that opens an agent's secrets is limited by tests to one caller: the agent's own crew connection when it fetches its profile (`Equip`). No admin handler, event or agent tool can hand a secret back.
- **Never in events.** Events are stored in clear for an hour, so services never publish secrets. The WhatsApp pairing QR code is dropped from dock events too; the web app fetches it separately.
- **GitHub App tokens.** An App's private key never leaves the port. An agent gets a token of the App only through its own crew credential, only for one repository where the App of one of its GitHub docks is installed, and for an hour at most.
- **Never in the config.** An agent's machine names secrets as `${NAME}`, and they are the agent's own: no other agent can use them. Setup scripts and harness homes are stored and baked into images, so the port refuses homes that contain strings that look like credentials.
- **A stolen dump is not enough.** A database dump holds sealed values only. The key is not in it. See [Backups and upgrades](../guides/operations/backups-and-upgrades.md).

## Hosted agents

[Hosted agents](../guides/hosting/hosted-agents.md) run code the port didn't write, so the container is the boundary:

- **Hardened container.** Read-only root file system, all Linux capabilities dropped, `no-new-privileges`, user `1000:1000`, a process limit, and CPU and memory limits. Only `/tmp` (a small tmpfs), the home, the state volume and the workspace are writable.
- **No Docker socket.** The port talks to Docker through a socket proxy that allows only the calls it makes. The socket is never mounted into Seaport or any slot. Even so, whoever controls the port controls that engine, so give hosting its own server.
- **The key stays out.** With `models.anthropic`, a slot holds only its own crew token. The [gateway](../guides/hosting/network.md#model-gateway) adds the real key on the port's side. Neither the agent's profile nor a settings file in a repo can point the harness around the gateway.
- **An allowlist for the network.** On an internal Docker network, the [egress proxy](../guides/hosting/network.md#egress-proxy) is the only way out. It allows the machine's hosts and its repos' hosts, never private addresses, and records what it refused.
- **Short-lived identity.** Each run gets a crew token of its own, revoked when the slot stops. Only a slot's token can read the slot's workspace or use the model gateway.
- **No token on disk.** Git asks the port for repo credentials each time.
- **Limits.** A cap on slots per organization and on what one slot may ask for.

## Limits and quotas

Per-organization quotas (docks, crew tokens, live agent connections, hosted slots) bound what one tenant can use. Outbound sends are limited per minute and hour for a dock, a chat, and an organization, so a compromised agent can't spam through a linked dock. The API itself has a per-caller token bucket. It is kept per process, so with several processes a caller may get up to that many times the rate. Message images are checked by their bytes, not the sender's declared type, and served with `nosniff` and a sandbox policy. See [Limits](../reference/limits.md).

## Tenancy

Every row belongs to an organization, and rows that reference each other must share it, enforced by the database. Another organization's object is always `NotFound`, never `Forbidden`, so you can't learn that it exists. Events carry their organization, and the stream shows a caller only their own, and only the types their permissions may read. A crew connection and each tool call act for the token's organization.

## Public routes

Two routes need no credentials: `/healthz`, and `/api/v1/config`, which tells the web app the auth mode and the version before sign-in. Neither reveals anything about an organization, a dock or an agent.

The routes that channels call are public too, each with its own proof instead of a credential:

| Route | Proof |
| :--- | :--- |
| `GET /github/apps/created`, `GET /github/apps/installed` | the state Seaport signed for that dock an hour earlier at most |
| `POST /github/webhook/{dock}` | the HMAC signature of that dock's App secret |
| `POST /github/actions/{dock}` | an OIDC token GitHub signed for this port's URL, from a repository the dock's App is installed on |
| `POST /hooks/{dock}` | the dock's secret as a bearer, `X-Seaport-Token`, an HMAC of the body (`X-Seaport-Signature`) or `?token=`, compared in constant time; a wrong one and an unknown dock are the same `404` |
| `POST /datadog/webhook/{dock}` | the dock's secret as `X-Seaport-Token` or a bearer, compared in constant time; a wrong one and an unknown dock are the same `404` |
| `POST /jira/webhook/{dock}` | the HMAC signature (`X-Hub-Signature`) or the bearer secret of that dock, compared in constant time |
| `POST /notion/webhook/{dock}` | the `X-Notion-Signature` HMAC keyed with the dock's verification token, compared in constant time. A verification request only leaves a *pending* token (at most 5 a minute per dock): events are refused until an admin confirms that Notion accepted it. The pending token is shown only to admins with `docks:write`, since it becomes the signing key. The page counts the tokens received, so a stranger posting their own shows up as an extra token; the check holds as long as the admin confirms only after Notion accepted the token |
| `POST /slack/events/{dock}` | the Slack v0 HMAC signature of that dock's signing secret, within a five-minute window (`url_verification` is answered before the secret is known) |
| `GET /slack/oauth/callback` | the state Seaport signed for that dock an hour earlier at most, then the code, checked with Slack |

No Seaport credential is stored in repositories. A test in the build keeps the list of public routes explicit.

## Where to read more

- [Customs](../guides/customs.md)
- [IAM mode](../guides/operations/iam-mode.md)
- [Network](../guides/hosting/network.md)
- [Known limitations](../project/known-limitations.md)
