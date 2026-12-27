# AGENTS.md — Seaport

Go 1.26, hexagonal (ports & adapters). Read `README.md` for what Seaport is;
user-facing docs live in `docs/` (tutorials, guides, reference,
explanation; keep them current with behavior — see
`docs/contributing/documentation.md` for the format the website relies on).
`website/` (Astro + Starlight, npm) renders the landing page and `docs/` for
GitHub Pages (`.github/workflows/website.yml`); check with
`cd website && npm test && npm run build && npm run check:links`.
Design notes: `~/.rness/plans/puerto/puerto-design.md` (outside the repo).

## Commands

```bash
go build ./... && go vet ./...
go test ./...                                   # architecture tests always run
docker compose up -d                            # dev Postgres 127.0.0.1:5449
docker build -t seaport .                        # image (web + binary, distroless)
# deploy/: production compose (Postgres, Seaport, Caddy TLS, backups); docs/guides/operations/deploy.md
go test -count=1 ./...                          # + integration tests when Docker is up: no variable needed,
                                                # internal/testdb starts one postgres:16-alpine ("seaport-testdb",
                                                # left running; docker rm -f seaport-testdb) shared by every package
PGPASSWORD=seaport createdb -h 127.0.0.1 -p 5449 -U seaport seaport_test   # once, to use the dev Postgres instead
SEAPORT_TEST_DATABASE_URL="postgres://seaport:seaport@127.0.0.1:5449/seaport_test?sslmode=disable" \
  go test -count=1 ./...                        # integration tests on that server; each package wipes its own
                                                # database `seaport_test_<pkg>` (created on demand, role needs
                                                # CREATEDB), so packages run in parallel: no -p 1
SEAPORT_TEST_IAMKIT=1 go test -count=1 ./internal/bootstrap/
                                                # + iam mode e2e against a real IAMKit container (Docker)
go test -count=1 ./cmd/seaport                  # admin CLI e2e (cli_e2e_test.go: real port, `run` with captured stdout/stderr/stdin); needs the test DB
go test -count=1 -run TestConnector ./internal/bootstrap/   # connector e2e: the real connector.Run against the real
                                                # port (needs the test database) and a test-only ACP echo agent
go generate ./internal/permission               # after editing iam/permissions.json (Go + web/src/lib/permissions.gen.ts)
go generate ./internal/wire                     # after changing a wire type (web/src/lib/types.gen.ts, from the Go structs)
scripts/iamkit-provision.sh --dry-run           # provision IAMKit for iam mode (docs/guides/operations/iam-mode.md)
goreleaser release --snapshot --clean           # release binaries into dist/ (goreleaser v2)
scripts/fuzz.sh 10s                             # every FuzzX target, TIME each (FUZZ_SHARD=i/n, FUZZ_PKGS); no database
scripts/upgrade-smoke.sh OLD_IMAGE NEW_IMAGE    # seed on one image, start the next on the same DB, read it back (Docker)
```

CI (`.github/workflows/ci.yml`): gofmt, vet, a cross-compile of every
goos/goarch goreleaser releases (platform-specific code goes in
`_unix.go`/`_windows.go` files, as `connector/browser_*.go`), `go test -race` (no `-p 1`: each
package has its own database) against a Postgres service and with `SEAPORT_TEST_IAMKIT=1` (testcontainers starts
IAMKit + its Postgres; with `CI` set, a missing test database or IAMKit
fails instead of skipping), a `fuzz` job (every native `FuzzX` target, 10 s
each, 4 parallel shards; `scripts/fuzz.sh` finds them with `go test -list`, so a new
one needs no wiring; a failing input goes to `<pkg>/testdata/fuzz/<FuzzX>/` as a regression),
web lint + test + build, website tests + build + links, docker build. `.github/workflows/nightly.yml` (06:00 UTC +
`workflow_dispatch`, read-only, no notification) runs the slow checks: `fuzz-long`
(2 min per target), `docker-runtime` (the Docker-engine tests of `hostingdocker` and
the bootstrap build/slot tests, `CI=1`), `release-snapshot` (goreleaser) and
`migrate-upgrade` (`scripts/upgrade-smoke.sh`: the latest release's image, else the
previous commit's, then the current build on the same database). Releases: push a `v*` tag →
`release.yml` runs goreleaser (`.goreleaser.yaml`) and publishes the
binaries to GitHub Releases.

Run the integration tests before finishing any change to a repository, the
hub, the MCP tools or the HTTP API; the IAMKit e2e too for anything touching
auth, permissions, sessions or tenancy.

Web (`web/`, pnpm): `pnpm lint && pnpm test && pnpm build` (eslint, vitest,
tsc + vite → `web/dist`, embedded by `web/embed.go`; rebuild before `go build`
to ship UI changes), `pnpm dev` for hot reload against a running `seaport serve`.

Testing: Go tests as above (CI adds `-race -shuffle=on`); web tests are Vitest
(jsdom + Testing Library, `src/**/*.test.{ts,tsx}`, helpers in `src/test/`).
They load `web/src/lib/__fixtures__/wire.json`, which
`internal/bootstrap/wire_fixtures_test.go` builds from the real Go types (one
sample of every event in `EventPermissions` plus the main API shapes, and
`hosting.HomeRulesOf`); `src/lib/wire.test.ts` makes `tsc` check it against
`types.ts` (a thin file re-exporting `types.gen.ts`, see "Web conventions"). After changing a payload or API shape regenerate it and commit the
result: `SEAPORT_UPDATE_FIXTURES=1 go test ./internal/bootstrap -run
TestWireFixtures` (without the variable the test fails on drift). Fixture data
is example data only (`+34600000000`…, `example.com`).

Browser tests (`web/e2e/`, Playwright, CI job `ui`): `cd web && pnpm build`
first (the port embeds `web/dist`), `npx playwright install chromium` once, then
`SEAPORT_TEST_UI=1 SEAPORT_TEST_DATABASE_URL=… go test -count=1 -run TestUI ./internal/bootstrap/ -v`.
`TestUI` starts the port (token mode, embedded web), a fake Slack and the echo
agent through the real connector, and runs the specs; it always skips without
`SEAPORT_TEST_UI=1`, and with `CI` set a missing browser fails. Specs assert
what people see (Spanish texts, roles, labels), never CSS classes or internals:
prefer `getByRole`/`getByLabel`/`getByText`, add a `data-testid` only where none
is stable, never `waitForTimeout` (wait with `expect(...)`), and seed through the
API what the UI can't create. Specs and page objects (`web/e2e/pages.ts`) are in
English; `pnpm e2e:types` typechecks them (`tsc -b`, ESLint and Vitest skip `web/e2e`).
`TestUIMembers` (`ui_members_test.go`, `web/e2e/tests/members.spec.ts`) is the iam-mode
spec: the port against a real IAMKit (`SEAPORT_TEST_IAMKIT=1` too, Docker), people signed
in by the Go side and handed to Playwright as storage state; the token-mode run skips it.

## Web conventions

- React 19 + Vite, no framework; shadcn/ui primitives in `src/components/ui`
  (generated, edit sparingly), Seaport design system in
  `src/components/seaport` — pages compose these, catalogued at `/design`
  (`src/pages/design-system.tsx`); add new components there too.
- Status colours come only from `tone.ts` (static class strings — Tailwind
  can't see dynamic class names); theme tokens live in `src/index.css`.
- Server state is React Query (`src/lib/hooks.ts`, keys in `query.ts`);
  `src/lib/live.ts` patches the cache from `/api/v1/events`. Invalidate the
  `keys.docks` list with `exact: true` (detail keys share the prefix).
- CSP is `script-src 'self'`: no inline scripts (`public/theme.js`).
- Wire types: `src/lib/types.gen.ts` is generated from the Go structs
  (`go generate ./internal/wire` runs `internal/bootstrap/wiregen`; the
  renderer is `internal/wire`, foundation, by reflection over `json` tags +
  the Go doc comments); `src/lib/types.ts` re-exports it and holds only what has
  no Go type (`Paginated<T>`, `EventMap`, `PortConfig`…). Never edit the generated
  file. The registry is `internal/bootstrap/wirespec`: `Types` (TS name → Go
  type), `Enums` (a Go string type or a const block → a TS union; a plain
  `string` field joins one through `FieldEnums`), `Raw` (a hand-typed field)
  and `Events` (payload of each event type). The renderer refuses a
  string-kind type or named struct it has no name for, so new types fail
  `go generate` rather than become `string`. Drift tests:
  `TestGeneratedTypesAreFresh` (`internal/bootstrap/wiregen`) and
  `TestWireSpecMatchesEvents` (every `EventPermissions` type has a payload type
  that is the fixture's own type).
- Permissions: `useCan(Perm.X)` from `src/lib/permissions.gen.ts`
  (generated; never write `"seaport:…"` literals — `TestWebUsesGeneratedPermissions`).
  Hide what the caller can't do; pages they can't read show `NoAccess`.

## Layout

```
cmd/seaport            serve | admin CLI | connect
internal/
  errx identity query text pgerr config httpx seal   foundation (import no domain)
  pglisten pglock     Postgres LISTEN connections / session advisory locks (foundation)
  wire                Go types → TypeScript by reflection (foundation; `go generate ./internal/wire`,
                      the type list is bootstrap/wirespec)
  testdb              test support: a Postgres database per test package (foundation; _test.go only)
  blob (+adapters/    object storage port (immutable Put, tenant keys, image
   gocloudblob)       sniffing) + its gocloud adapter: file://, s3://, mem:// (foundation)
  permission          permission catalog generated from iam/permissions.json (foundation)
  event (+eventsse,   event bus over a Log (eventpg: Postgres table + LISTEN/
   eventpg)           NOTIFY) + SSE stream (foundation; payloads are domain
                      types, published by services via event.Publisher)
  bootstrap           composition root (+ architecture and e2e tests; events.go
                      maps each event type to the permission that reads it)
  auth/               iam mode: browser sessions, bearer checks; authsvc, authmodule,
                      adapters/{authiam (IAMKit SDK), authpg (web_sessions), authhttp
                      (httpx.Authenticator + OAuth routes)}; members.go: tenant
                      administration (members, invitations, org API keys) as the
                      signed-in person: authsvc/members.go, authiam/directory.go
                      (token exchange + org admin API), authhttp/members.go
  dock/               channels: domain, ports.go, docksvc, dockmodule,
                      adapters/{dockpg, dockhttp, dockwa (whatsmeow), dockapi,
                      dockgithub (GitHub App: stdlib REST, no SDK),
                      dockjira (Jira Cloud: stdlib REST + goldmark),
                      dockslack (Slack app: stdlib REST, no SDK),
                      docknotion (Notion connection: stdlib REST + goldmark),
                      dockwebhook (generic JSON webhook: stdlib, text/template),
                      dockdatadog (Datadog webhooks integration: stdlib),
                      dockemail (IMAP via go-imap + MIME via go-message, SMTP stdlib)}
  conversation/       chats + customs (customs.go: policy, rules, Decide/Admit):
                      …svc, …module, adapters/{…pg, …http}
  ship/               messages + delivery queue: …svc, …module, adapters/{…pg, …http}
  crew/               wire protocol + crew tokens (token.go): crewsvc, crewmodule,
                      adapters/{crewws (hub), crewmcp (tools), crewpg, crewhttp}
  agent/              agent library + dock teams + routing (Route, pure) +
                      config (profile.go: profile + harness + machine)/secrets/kit: agentsvc, agentmodule,
                      adapters/{agentpg, agenthttp}
  hosting/            hosted agents: the machine of an agent's config (machine.go,
                      providers.go) + slots (slot.go) + image builds (build.go): hostingsvc,
                      hostingmodule, adapters/{hostingpg, hostinghttp,
                      hostingdocker (Docker Engine API: hosting.Runtime),
                      hostinggateway (model gateway), hostingegress
                      (slots' egress proxy)}
  schedule/           schedules (cron.go: pure cron parser; schedule.go): schedulesvc
                      (runner.go: the tick loop), schedulemodule, adapters/{schedulepg,
                      schedulehttp}
  vault/              vaults: shared markdown memory (vault.go: modes, pure Resolve,
                      secret scan): vaultsvc, vaultmodule, adapters/{vaultpg, vaulthttp}
  connector           agent side (`seaport connect`): WS client + ACP client,
                      applies the agent's kit (kit.go, wire.go: systemPrompt)
iam/permissions.json  permissions + roles (prefix seaport), source of truth
action/               composite GitHub Action: a workflow hands a message to a
                      GitHub dock (OIDC, POST /github/actions/{dock})
images/               base images of hosted agents (Dockerfile targets rness,
                      claude-code; release.yml pushes ghcr.io/abraxas-365/seaport-*)
scripts/              iamkit-provision.sh (idempotent IAMKit setup for iam mode), fuzz.sh,
                      upgrade-smoke.sh (nightly upgrade check)
migrations/           goose SQL, embedded, applied at start
web/                  React SPA, embedded (web.Dist) and served by httpx.SPA at /
```

## Rules (enforced by `internal/bootstrap/*architecture_test.go`)

- Foundation imports no domain; only `bootstrap` imports assemblers
  (`*module`); nobody imports another domain's `*svc` — depend on its
  `Commands`/`Queries` ports; adapters don't import other adapters; domain
  roots and `*svc` never import `net/http`, `database/sql`, `sqlx`, `pgx`
  (`TestLayerDependencies`).
- `ports.go` declares only interfaces (`TestPortsAreInterfaces`); services
  export no constants (`TestServicesExportNoConstants`).
- Tenancy: every method of the `dock`/`conversation`/`ship`/`agent`/`hosting`/`schedule`/`vault` `Commands`,
  `Queries`, `Kits`, `Messenger`, `Repository`, `Customs*`, `DockLocker`, `Owners`,
  `Relay`, `Gate`, `crew` `Token*`, `Presence` and `auth` `MemberCommands`,
  `MemberQueries`, `Directory` ports takes
  `(ctx, organization identity.OrganizationID, ...)`; the few system-wide
  ones (gateway callbacks, lease sweep, crew token sign-in, crew presence
  touch/reap/signals, dock lease renew/claim/release-all and relay serve, and
  `auth.Commands`' session-keyed sign-in) are listed with their reason in
  `systemWide` (`TestTenantFirstPorts`).
- Exported service methods call `Validate()` on their inputs
  (`TestServicesValidateInputs`).
- In `docksvc`, gateway `Link`/`Unlink`/`Restore`/`Send`/`Open` are called
  only from the functions that run where ownership was checked
  (`ownerOnly`: `local`, `sendHere`, `openHere`, `ensureRunning`,
  `restore`); everything else goes through `route`
  (`TestOnlyTheOwnerDrivesADock`).
- `connector` runs on the user's machine: it imports only foundation and
  domain roots (wire types), never services/adapters/wiring; only `cmd`
  imports it (`TestLayerDependencies`, "client" role).
  Exception, by design: `connector/acptest` is a test-only ACP *echo agent*
  (the ACP SDK's agent side, which the connector's client side talks to); it
  lives under the connector prefix so the rule above holds without a
  new `vendorSDKs` entry, and only `_test.go` files import it (the
  architecture walk skips tests; nothing in a shipped binary does). The
  tests re-execute their own test binary as the agent (`acptest.Command`,
  `TestACPAgentMain` in `internal/bootstrap` and `internal/connector`; the
  `SEAPORT_TEST_ACP_*` variables pick its capabilities: load, resume, image,
  systemprompt, steer, http, modes, options; `…_DEAD_MCP` names MCP
  servers that refuse the session), so no fake harness binary or
  network is needed. Chat text is echoed as `echo: <text>`; a message may
  carry directives (`hold:` blocks until a gate file, `tool:`, `ask: q|A|B`,
  `fail:`, `signout:` fails as rness does without its sign-in, `crash:` exits
  the process mid-turn). Its `ask_approval` goes through `POST /crew/approvals` (the echo
  agent has no MCP client; the MCP tool is covered by the MCP e2e tests).
- Vendor SDKs stay in their adapter: whatsmeow → `dockwa`, MCP SDK →
  `crewmcp`, ACP SDK → `connector`, `coder/websocket` → `connector`, Fiber's
  websocket contrib → `crewws` and `hostinghttp` (the browser viewer's
  WebSocket), Fiber/fasthttp → `httpx`, `bootstrap` and the
  adapters that serve routes (`vendorSDKs`), goose →
  `bootstrap`, the embedded web app (`seaport/web`) → `bootstrap`, IAMKit SDK
  and golang-jwt → `authiam`, `golang.org/x/time` → `httpx` (rate limit),
  pgx itself → `bootstrap`, `pgerr`, `pglisten` (LISTEN connections),
  the Docker SDK (`moby/moby`, `containerd/errdefs`) → `hostingdocker`,
  `gocloud.dev` → `blob/adapters/gocloudblob`, goldmark → `dockjira` and `docknotion` (Markdown replies), `emersion/go-imap` and `go-message` → `dockemail`,
  Fiber and fasthttp → `httpx` and `bootstrap` (the server's shell; each
  migrated domain's `…http` adapter is added when it moves)
  (`vendorSDKs` in `TestLayerDependencies`).
- Permissions (`permission_architecture_test.go`): every admin route is
  wrapped in `httpx.Require`/`RequireFunc` (`TestAdminRoutesRequirePermission`);
  permissions are named only through `permission.*` constants, never string
  literals (`TestNoPermissionLiterals`); every catalog permission is checked
  somewhere (`TestEveryPermissionIsChecked`); every event type maps to a
  permission in `bootstrap.EventPermissions` (`TestEveryEventTypeHasAPermission`);
  the generated Go/TS files match `iam/permissions.json` (drift tests in
  `internal/permission/gen`). The one other guard is `httpx.Delegated(h)`
  (an admin principal, no Seaport permission): the handler calls IAMKit as the
  caller, who needs IAMKit's own `iam:org:*` permissions, which aren't in
  Seaport's catalog. It is accepted only under `auth/adapters/authhttp`
  (`delegatedHome`); a route anywhere else with it fails the rule.
- Agent secrets (`secret_architecture_test.go`, `TestOnlyTheCrewEquips`):
  `Equip` (the kit, secrets resolved) is called only by `crewhttp`
  (`GET /crew/profile`, the agent's own crew credential) and `OpenSecrets`
  only by `agentsvc` (`secretCalls`), so no admin handler, event or MCP
  tool can hand a secret back (one store: `agent_secrets`; a hosted agent's
  machine names the agent's own secrets, there are no others). Hosting's
  openers are guarded the same way: `Reveal` only from `hostingsvc`, `OpenWorkspace` only from `hostinghttp`
  (the slot's own token) and `ModelKey` only from `hostinggateway` (it
  forwards with the key, never answers it).
- Vault writes (`vault_architecture_test.go`, `TestVaultWritesCheckAccess`):
  the crew's adapters (`crew/adapters/*`: the MCP tools) never call
  `vault.Commands` `SaveEntry`/`DeleteEntry`/`Revert` (`vaultWriteCalls`);
  agents write only through `vault.Writer` `WriteAs`/`DeleteAs`, which check
  the agent's write grant on the vault (its own, or its dock's for the
  conversation it works).
- Blob store (`blob_architecture_test.go`, `TestOnlyOwnersReachBlobs`):
  only `blob` itself, its adapter, `bootstrap` (opens it), and the
  services/modules that own sealed blobs (`ship/shipsvc`,
  `hosting/hostingsvc` and their modules) import `internal/blob`
  (`blobOwners`); everyone else reads through the owner's checked queries
  (`OpenAttachment`, `HomeFile`/`HomeArchive`).
- Agent reads (`tools_architecture_test.go`, `TestCrewReadsCheckTools`):
  the crew's adapters (`crew/adapters/*`) never call or pass
  `ship.Queries` `History`/`ThreadHistory` (`unscopedReads`); they read
  through `AgentHistory`, which keeps an agent to its docks and their
  `dock.Tools` switches.
- Fiber contexts (`fiber_architecture_test.go`, `TestNoFiberCtxInGoroutines`):
  a `fiber.Ctx` is pooled, so no `go` statement uses the one of its
  function (closure, receiver or argument); hand the goroutine
  `c.Context()` or copied values.
- Public routes (`permission_architecture_test.go`,
  `TestPublicRoutesAreListed`; both route rules read Fiber's
  `app.Get/Post/…/All("/path", h)`, as "METHOD /path"): every root route (outside `/api/v1/`) is
  wrapped in the admin or crew authenticator or listed with its reason in
  `publicRoutes` (`ALL /*` the web app, `/healthz`, GitHub's redirects, webhook and
  Actions endpoint, Jira's and Notion's webhooks, the generic `POST /hooks/{dock}` and
  `POST /datadog/webhook/{dock}`, which carry their own proof: a sealed state, the App's HMAC, a GitHub
  Actions OIDC token for this port or the dock's secret as
  HMAC/bearer/token).
- Test database (`testdb_architecture_test.go`, `TestOnlyTestsImportTestdb`):
  every DB-backed test package asks `testdb.URL(t)` for its own database
  (`<base>_<pkg>`; the server is `SEAPORT_TEST_DATABASE_URL`'s, else a Docker
  `seaport-testdb` container, else skip/fail in CI) and keeps wiping and
  migrating it per test; only `_test.go` files import `internal/testdb`, and
  nobody else names the variable, so packages never share a database and
  `go test` needs no `-p 1`. A new DB-backed package just calls `testdb.URL`.
- Hold reasons (`web_architecture_test.go`): every non-empty `Hold… = "…"`
  constant of a domain root (`conversation`, `agent`) has a Spanish entry
  in `holdLabel` (`web/src/components/seaport/ship-bubble.tsx`), since
  held ships carry the reason string to the web
  (`TestEveryHoldReasonIsTranslated`).
- Live handlers (`web_architecture_test.go`): every type in
  `bootstrap.EventPermissions` has a key in the exported `handlers` object of
  `web/src/lib/live.ts` (one line `  "type": …` per key, object closed by `}` in
  column 0), or an entry with its reason in `unhandledEvents`
  (`slot.browser`: an audit trail, the viewer is its own WebSocket), since the
  browser silently drops an event it has no handler for; stale entries and
  handlers of unknown types fail too (`TestEveryEventTypeHasALiveHandler`).
  A new event also gets a sample in `wire_fixtures_test.go`
  (`TestWireFixturesCoverEveryEvent`) and a case in `live.test.ts`.
- Docs drift (`docs_architecture_test.go`, no database): `docs/reference/*.md`
  is compared both ways with the code. `http-api.md` ↔ every Fiber route
  (`TestDocsHTTPAPI`); `configuration.md` ↔ every `SEAPORT_*`/`IAMKIT_*`/
  `DATABASE_URL` variable read, except the suite's own `SEAPORT_TEST_*`
  (`TestDocsConfiguration`); `mcp-tools.md` ↔
  the tools `crewmcp` registers; `cli.md` ↔ the cases of `cmd/seaport`'s
  dispatch switches (a new dispatch switch goes in `cliSwitches`);
  `events.md` ↔ `EventPermissions` (with the permission); `permissions.md` ↔
  `iam/permissions.json` (catalog, role grants, the "holds all N" count);
  `crew-protocol.md` ↔ the `crew.Frame…` constants; `limits.md`: every Go
  name it cites exists and every configurable limit variable is listed (one
  direction for constants: the page picks which to list). A new route,
  variable, tool, command, event, permission or frame comes with its doc
  row; each check has a "catches violations" fixture
  (`TestDocsRulesCatchViolations`).

Never weaken a rule to pass; fix the code, or change the rule here and in the
test together with the reason. Add a rule when you add a pattern.

## HTTP server

The server is a Fiber v3 app. `bootstrap/server.go` is its shell (`Edges`:
request id + security headers; `ErrorHandler`: the one JSON error body;
`Deadline`; `/healthz`; per-request body limits, below; read/idle timeouts;
graceful shutdown) and `bootstrap/routes.go` (`mountNative`) registers every
route in the order that matters. Handlers are `func(fiber.Ctx) error` that
return their errors; unknown routes are Fiber's own 404 through
`ErrorHandler`, and `httpx.SPA` is the last route (GET/HEAD; other methods
404), after an `/api/*` 404 that sits behind the admin authenticator. A known
path with the wrong method is a 404 too (a GET goes to the web app), as on the
net/http mux; only `/healthz` answers 405.

- Body limits: fasthttp reads a body whole before any handler (before auth),
  so `bodyLimitFor` (`Server.HeaderReceived`) picks the limit per request:
  `httpx.MaxJSONBody` (1 MiB) unless the route is in `bodyTiers` (home upload,
  `/crew/reply`, `/mcp`, the gateway: only with an Authorization/X-Api-Key
  header or session cookie; webhooks at their `Max*` size). `bodyLimit` is the
  biggest tier; `TestBodyLimitCoversTheBiggestBodies` checks every tier
  against its handler's constant: a route with a bigger body needs a tier.
- `/crew/ws` refuses an `Origin` whose host isn't the request's (403), before
  anything is registered (`sameOrigin`); the connector sends none. An upgrade
  whose hijack never runs is released by a watchdog (`Hub.watch`).

- `Immutable: true`; a `fiber.Ctx` is never passed as a `context.Context`
  nor kept past its handler (`TestNoFiberCtxInGoroutines`); `c.Context()`
  carries the request id and deadline and is *not* cancelled when the client
  leaves (fasthttp reads nothing meanwhile): bound waits yourself. Streams
  (SSE, gateway, crew WebSocket, browser viewer) are exempt from `Deadline` (`isStream`).
- Fiber and fasthttp are imported only by `httpx`, `bootstrap` and the
  adapters that serve routes (`vendorSDKs`; a new one is added there).
  Modules name its types through `httpx.Router/Handler/Ctx`.
- Crew WebSocket: `crewws.Hub.Handle` does everything before the upgrade
  (quota, presence) and then `gofiber/contrib/v3/websocket` takes over in a
  hijacked goroutine that never touches the `fiber.Ctx`. `coder/websocket`
  is the connector's client only.
- SSE (`eventsse`) is a `SendStreamWriter`. The model gateway
  (`hostinggateway`, `httputil.ReverseProxy`) and `/mcp` (the MCP SDK) stay
  net/http handlers, mounted on Fiber routes by `httpx/stdhttp.Handler`
  (request context from `c.Context()`, edge headers, panic recovery). The
  egress proxy (CONNECT) and the connector's loopback relay serve on ports of
  their own with net/http. `TestNoNetHTTPRouting` keeps `http.ServeMux`,
  `http.Server` and `ListenAndServe` out of everything else (`netHTTPServers`
  lists the exceptions with the reason) and `httpx/stdhttp` imports to the
  packages that build or mount those two handlers.
- Shutdown: `ServeListener` ends SSE and the crew hub first (fasthttp, unlike
  net/http, waits for hijacked connections), then drains.
- e2e tests run the real server on a random port (`App.ServeListener`);
  there is no `App.Handler`.

## Conventions

- Fuzzing: code that parses untrusted bytes (webhook bodies, MIME, ADF/wiki/
  Markdown, tar homes, crew frames, signatures, sealed values) has a native
  `FuzzX` next to it asserting "no panic" plus invariants (limits, validity,
  round trip, a wrong signature never passes). Seeds are ordinary tests in
  `go test ./...`; a crash input is committed under `testdata/fuzz/FuzzX/`.
  Build secret-looking seeds at runtime (`"sk-"+"ant-…"`), never as literals.
- Errors: one system, `internal/errx`. `errx.Wrap` keeps an existing typed
  error's message (Op is logs only) and returns `error` (no typed nils;
  `TestErrxNoTypedNil` forbids `return nil` from an errx func returning
  `*Error`). 5xx bodies carry a generic message.
- Postgres errors go through `pgerr.Map/MapWith` in repositories.
- IDs are `identity.ID[T]` (`DockID`, `ConversationID`, `ThreadID`, `ShipID`, `DeliveryID`, `RuleID`, `AgentID`, `ApprovalID`, `VaultID`, `EntryID`, `OrganizationID`).
- Text input: `text.Required/Optional` (limits, control chars) in `Validate()`,
  `text.Clean` in services.
- Late binding: the WA gateway and the crew hub are built before the ship
  service they call into; `Bind` wires them in `bootstrap.Build`.

## Invariants worth knowing

- Customs: `conversation.Customs.Decide` gives a chat's status (allowed |
  pending | denied) from owner override → self → deny rules → allow rules →
  dock default (ask = pending); `Admit` then holds single messages (sender
  denied, group not mentioning us in mentions mode). Status is stored and
  re-decided on every arrival and on every rule/policy/override change, under
  a per-dock lock (`conversation.DockLocker`, shared by every process). Adapters report normalized handles
  (`+<digits>`, JIDs) and `Addressed`; the engine knows no channel.
- Ship status: inbound `held` (customs or routing, `hold_reason`) | `queued` → `claimed`
  → `handled`; outbound `pending` → `sent|failed`. A chat that
  becomes allowed (`redecide`: override, rule or policy) releases its ships
  held with `conversation.HoldPending` within `ship.ReleaseWindow` (newest
  `ship.MaxRelease`) through `conversation.Gate` (= `ship.Commands.ReleaseHeld`,
  bound late): `shippg.ReleaseHeld` re-checks the chat `FOR SHARE`, locks
  the ships and the team like `CreateInbound` and routes them oldest first.
  `Receive` releases too when the chat turned allowed between customs and
  its insert. Each inbound ship stores `addressed` and `sender_handles`
  (migration 00027), so a released ship passes `Customs.Admit` again (the
  `admit` func `shipsvc` hands the repository): a group message that didn't
  address us in mentions mode, or a denied sender's, is held again with
  that reason. `HoldDenied` ships and older ones stay held; the agent reads
  them with `history`.
- At most one delivery in flight per thread (claim under
  `pg_advisory_xact_lock`), so an agent session never gets two prompts at once.
  For steering connectors (`hello.steer`) new ships of that thread
  `Join` the open delivery (same lock, same delivery id) and go out as
  `steer` frames; their ack must name the handled `ship_ids` and every other
  ship still claimed by the delivery is requeued.
- Catch-up (migration 00051, `shipsvc.earlier`, `connector/catchup`):
  `Claim` and `Join` add one to `ships.attempts` (an ack's requeue of
  joined ships takes it back: never seen), and `Delivery.Retried()` (a
  ship with attempts > 1) opens the prompt with `retriedNote`. A claim
  (not a steer) carries `Delivery.Earlier` (`Repository.Earlier`: the
  thread's newest handled/sent ships and those held with
  `ship.EarlierHolds`, doors with history only, `ship.MaxEarlier`/
  `MaxEarlierShip`/`MaxEarlierText`, withheld files as for its ships).
  An agent's outbound ship records the delivery it was working in the
  thread (`delivery_id`). The connector keeps per session a `seenMark`
  in `sessions.json` (newest `created_at` handed with a delivery, the
  ships steered into its last turn, its last deliveries):
  a new session gets all of Earlier, a resumed one what is newer and not
  its own reply, an older file's session (no mark) nothing; the mark
  moves after a turn (only past Earlier when the turn failed).
- Linked conversations (`conversation/thread.go`, migration 00028): every
  conversation has a `thread_id` (= its own id until linked; `identity.ThreadID`).
  `Link` (`POST /conversations/{id}/links`, `seaport thread link`) gives
  every door of both threads one new id under `conversationpg.linkLock`
  (`7_401_010`; at most `conversation.MaxDoors` = 16, else `Business`);
  `Unlink` gives one door its own id back. A thread is what the crew works
  as one: `shippg.Claim` takes the agent's oldest ship that is the oldest
  queued in its thread with nothing claimed in the thread (`inThread`), the
  "previous agent" of routing is the thread's last claiming agent, `Join`
  and `Record` look across doors, `Delivery.Conversation` is the oldest
  ship's door and `Delivery.Thread` lists every door (absent for a thread
  of one); each `Ship.Conversation` names its door. The connector keys
  sessions, worktrees and steering by `Conversation.Thread`, names the
  other doors in the prompt and tags each ship with `(channel title)`;
  `history` with `thread: true` (`ThreadHistory`, `?thread=1`,
  `seaport history -thread`) reads every door. Customs, teams and channel
  ids stay per door: linking never admits a held door's messages, and a
  reply still needs the agent on that door's dock.
- Replies per dock (migration 00029, `docks.replies`): `dock.CanReply()` =
  the channel's capability (`Channel.Replies()`, code: every channel but
  `webhook` and `datadog`) and the owner's switch (`PATCH /docks/{id}` `{"replies":false}`,
  `seaport dock replies <id> off`). Off, the dock only triggers: arrivals,
  customs, routing and deliveries are unchanged, but `docksvc.NewMessageID`
  and `Send` refuse with `Business` (so `shipsvc.Send` stores nothing) and
  the switch itself is refused on a channel that can't reply. `shipsvc`
  fills `Delivery.ReadOnly` (the doors whose dock can't reply, via
  `dock.Queries`); the connector marks them in the prompt, sends the agent
  to a door that takes replies (or tells it to stay silent) and auto-replies
  go to the first such door (`answerDoor`).
- Agent tools per dock (migration 00042, `docks.tool_history|
  tool_conversations|tool_attachments`, `dock.Tools`, all on by default;
  `PATCH /docks/{id}` `{"tools":{…}}` = `dock.ToolsPatch`, `seaport dock
  tools <id> history off …`, the web's **Herramientas del agente** card):
  what agents may read on the dock besides what they are handed. They bind
  agents only (people read through `History`/`ThreadHistory`/
  `OpenAttachment` without an agent). `shipsvc/tools.go` enforces them:
  `AgentHistory` (the crew's only history read, see
  `TestCrewReadsCheckTools`) refuses a door whose history is off
  (`Forbidden`) and a thread read skips such doors (`Repository.HistoryOf`);
  `OpenAttachment` with an agent refuses a dock whose attachments are off;
  every ship handed to an agent (deliveries, steers, `AgentHistory`) gets
  `Attachment.Withheld` there (`withhold`) and `Delivery.NoHistory` names
  the doors without history. The connector skips withheld files, names
  them in the prompt and drops its `history` hints on such doors.
  `crewmcp.toolSet` registers `history`/`attachment`/`conversations` only
  while some dock of the agent has the switch on, and `conversations` lists
  only docks with it on.
- Approvals (human in the loop; `ship/approval.go`, migration 00033,
  `shipsvc/approvals.go`, `shippg/approvals.go`): an agent asks people to
  choose (`ask_approval` MCP tool, `POST /crew/approvals` = `seaport ask`):
  2–6 options (≤ 64 chars, unique ignoring case, one line, none starting
  with a digit), at most one `pending` approval per conversation and agent
  (unique partial index; `Business`, 422). The card is an ordinary outbound ship
  through `Send` (replies-off docks, allowed-only and send limits apply);
  `ship_approvals` holds the question, status
  (`pending|answered|cancelled|expired`; `SEAPORT_APPROVAL_TTL`, default
  24 h, swept with the claims) and the answer. Answers: web/API
  (`POST /approvals/{id}/answer`, `ships:write`, by the caller) or the
  channel: `Receive` matches an inbound ship (queued, not `Own`, sender not
  `system:`) against the agent's pending approval of that conversation with
  `ship.MatchOption` (exact option, number or "opción N"; extra words never
  match). The match runs *inside* `shippg.CreateInbound`'s transaction
  (`ship.Answerer`, pending approvals locked `FOR UPDATE`): the ship goes to
  the approval's agent even when routing picked another (a bare "2" on a
  multi-agent dock; the agent must still be on the team), and the answer is
  stored with the ship (`answered_ship_id`, `woken_at`), so a delivery never
  has the message without its answer. `AnsweredBy` is the sender handle with
  the display name in parentheses. Answers are first-come (one conditional
  UPDATE). `AskApproval` checks, sends the card and inserts under a
  per-conversation session lock (`shippg.ApprovalLocker`, `7_401_015`, via
  `pglock`), so two asks never send two cards; an agent's pending approval
  past its time is expired inline first. A blocked ask (`wait_seconds`,
  ≤ `MaxApprovalWait` and always short of the request deadline: `/mcp` and
  `/crew/approvals` are not exempt from `Deadline`) just polls. Every web
  answer, cancel and expiry is `wake`d, blocked ask or not (the client may be
  gone, and `c.Context()` isn't cancelled): a system inbound ship
  (`system:approval`, external id `approval-<id>`, so repeats are one ship,
  addressed to the agent by `@mention`) goes through `Receive` and
  `woken_at` is set; a failure leaves it NULL and the sweeper retries
  (`UnwokenApprovals`, within `ApprovalWakeWindow`). An agent no longer on
  the dock's team is not woken (the mention would route elsewhere).
  `Delivery.Approvals` lists the pending ones and those answered by or
  woken through the delivery's ships. Event `ship.approval` (`ships:read`).
- Destinations (`dock/destination.go`, migration 00034,
  `dock_destinations`): the owner names per dock the places where agents
  may open a conversation (`name` `^[a-z0-9][a-z0-9_-]{0,63}$`, `target` in
  the channel's ids, `title`; at most `dock.MaxDestinations` = 64, counted
  under the dock row's `FOR UPDATE`; refused on a dock whose replies are
  off). `ship.Commands.Open` (`shipsvc/open.go`: MCP `open`, `POST
  /docks/{id}/destinations/{name}/ships`, `seaport dock open`) asks
  `dock.Messenger.Open` (routed to the owner like `Send`; `Gateway.Open`:
  Slack posts the first message to the channel and `<channel>/<ts>` is the
  chat, remembered in `slack_threads`; WhatsApp and `api` name the chat by
  the target and send the message there; GitHub, Jira, Notion, webhook, Datadog and email refuse). The send
  goes *first* (a Slack thread's ts exists only once posted; limits are
  checked before, `OutboundCounts`), then `conversation.Commands.Open`
  upserts the conversation under the dock's customs lock with `Access =
  allow` and links it to `thread_of` when given (the caller's agent must
  work that door too), and `CreateOutbound` records the ship as sent:
  nothing fails quietly after the message is out. `crewmcp.addOpen`
  registers `destinations`/`open` only when the agent's docks have one
  (like `skill`); `open` resolves the name among the agent's docks only
  (`dock_id` breaks ties).
- Dock mirrors (migration 00053, `docks.mirror_dock/mirror_destination`,
  `dock.Dock.Mirror`, `dock.Commands.SetMirror`, `PUT /docks/{id}/mirror`,
  `seaport dock mirror`, the web's **Espejo** card; plan
  `~/.rness/plans/puerto/dock-mirrors.md`): a dock that doesn't reply
  (`!CanReply()`: webhook, datadog, or the switch off) may name a
  destination of *another* dock of the organization that replies; the pair
  is checked by `docksvc.SetMirror` (`Business` for a dock that replies,
  the dock itself or a target that can't reply; `NotFound` for a missing
  destination) and by the table (CHECKs, composite FK to `dock_destinations`
  `ON DELETE SET NULL (mirror_dock, mirror_destination)`, so removing the
  destination clears the mirror; `docks_mirror_trigger_only`: no mirror on a
  dock whose replies are on unless its channel is webhook/datadog, which
  closes the race of turning replies on meanwhile). Turning replies on with a mirror is
  refused (`docksvc.Update`, `Business`; the CHECK as `Validation`). `shipsvc.Receive` opens it
  (`shipsvc/mirror.go`), right after `Arrive` and before the message is
  stored: only when customs doesn't hold the message (`HoldNone`), it isn't
  `Own` and its sender isn't Seaport's own (`ship.FromSeaport`: schedule,
  approval, browser; not every `system:` sender, since Datadog's alerts are
  `system:datadog`), and the conversation is a thread of one that has not
  stored this external id. The check and the opening run under a session
  lock per conversation (`ship.MirrorLocker`, `shippg.MirrorLocker`,
  `7_401_017`, via `pglock`; the thread is read after taking it), bounded by
  `ship.MirrorWithin`. `ship.Open{Agent: nil, ThreadOf}` posts the text as
  Seaport itself (files add a "(N file(s) attached…)" line). A failure is
  logged and the message is stored anyway; allowing a held chat later
  opens nothing. `Ship.Mirrored` (never stored nor on the wire) reports it.
- Agents (`agent`, migration 00013): an organization's library
  (`agents`, soft delete, unique live name = its `@mention` handle, at
  most `agent.MaxAgents`, counted under `agentpg.createLock` `7_401_008`)
  and each dock's team (`dock_agents`, at most one `is_default`). An agent
  works only through docks it is assigned to. Every inbound ship that goes
  to the crew names its agent (`ships.agent_id`; CHECK: queued/claimed
  ships have one), decided once at arrival by the pure `agent.Route(team,
  msg, previous)`: no team → held `HoldNoAgent`; first `@name` of a
  member; the thread's previous agent if still on the team; the
  only member; the default; else held `HoldNotCalled`.
  `shippg.CreateInbound` reads the team `FOR SHARE` in the insert's
  transaction, so an unassign/delete (which deletes the rows first, then
  holds the agent's waiting ships with `HoldAgentGone`) and an arrival
  never cross. Held ships keep their `hold_reason` (customs or routing).
  `agentsvc.Assign` then calls `agent.Releaser` (= `shipsvc.ReleaseRouted`,
  bound late with the `Assistant`): the dock's allowed chats with ships
  held with `agent.RoutingHolds` within `ship.ReleaseWindow`
  (`Repository.Rerouting`, at most `ship.MaxRerouteChats`) go through
  `shippg.ReleaseHeld` with `ship.Release{Fresh: true}`: only ships newer
  than the thread's last routed (queued/claimed/handled) or outbound ship,
  so nothing the chat moved past is answered late and the thread keeps
  its order. A failed release is logged; the assignment stands.
  Claims are per agent: a connection claims only its agent's ships, and a
  conversation is worked in arrival order by one agent at a time
  (`claimable`: never past an older ship queued for another agent; so a
  conversation waits while the agent it owes a message is offline);
  `Notify` wakes the agent's connections. A connection works as its
  token's agent (`Principal.Agent`); in open mode `hello.as` names it, a
  token's `hello.as` must match, and a refused hello closes with
  `StatusPolicyViolation` + reason (the connector stops retrying).
  Deleting an agent revokes its tokens and closes its connections
  (`agent.Revoker` = `Hub.DisconnectAgent`; an open-mode connection records
  its agent on `pending` and re-checks it after the hello). Migration 00013 gave every
  organization in use an agent `default` (default of every dock, owner of
  every token).
- Agent config (migration 00014, `agent/profile.go`; the agent is the whole
  configuration, migration 00045): `agent_profiles` keeps every version (PK
  org, agent, version; `agents.profile_version` is the current one, 0 =
  none) and each is one document: the profile fields (instructions, skills,
  MCP, browser switches…) + `harness` (`rness` | `claude-code`; `''` = not
  set, a remote agent) + `machine` (`hosting.Machine`, jsonb: image,
  packages, setup, repos, `repo_config`, home, models, env,
  `network.egress`, browser, resources, workspace, `idle_stop`; null = none).
  Routes `GET|PUT /api/v1/agents/{id}/config`, `/config/versions`,
  `/config/versions/{version}`; CLI `seaport agents config
  show|apply -f|versions`. `SaveProfile` is optimistic: `Base` must
  be the current version (else `Conflict`), and MCP headers may name only
  secrets the agent has (`${NAME}`). The agent domain keeps `machine`
  opaque: the service hands it with the harness to `agent.MachineCheck`
  (= `hostingsvc.CheckMachine`, a port like `Releaser`), which validates
  and normalizes it and answers the digest (`machine_digest`: sha256 of
  the normalized `hosting.Spec{Harness, Machine}`, `Spec.Digest()`) and the
  secret names it uses (`machine_secrets text[]`: model keys and repo
  credentials), stored with the version; those must be secrets the agent
  has, and (like a header's) can't be deleted while named (naming
  credentials needs `agents:write`, which the save already needs). A
  hosted agent's config must keep a harness and a machine, and a machine
  with a browser engine when the profile's browser is on (`Business`,
  422, `agentpg`). `agent_secrets` are sealed
  (`internal/seal`, info `seaport agent secrets v1`, purpose
  `agent-secret/<org>/<agent>/<name>`) and the one secrets store (there
  are no environment secrets); the admin API answers names and
  flags only, and a secret a header or the machine uses can't be deleted. `Equip` builds
  the agent's `Kit` (profile + resolved headers + `env` secrets +
  `Revision`, a hash of it all). A saved config or secret calls
  `agent.Revoker.ProfileChanged` (`Hub`: `profile` frame to the agent's
  connections, everywhere via `crew.SignalProfile`) and publishes
  `agent.updated`. The connector fetches its kit at start and on welcome
  and `profile` frames; on a new revision it sends `drain` (the hub gives
  it no new deliveries), waits until idle and restarts its harness with
  the kit, resuming sessions. This is all an instructions-only change
  does; a machine change moves the digest instead, and a hosted slot
  running another digest is outdated (see Slot runs).
  `hello.profile_version` is stored with the
  connection; the crew status marks it `outdated` when it isn't the
  agent's current version. Instructions go as ACP `systemPrompt` (append)
  when the agent advertises `sessionCapabilities.systemPrompt`, else with
  each session's first prompt. `sessions.json` records per thread the
  hash of the instructions its session saw (`savedSession`; bare ids of
  older files read as unknown): a resumed session whose instructions
  changed (or are unknown) gets them again with its next prompt, since a
  system prompt on resume doesn't outweigh the history; a brief is marked
  seen only after a turn carrying it succeeds. Skills are served by the MCP `skill` tool
  (per request, from the current profile), never written to the agent's
  machine.
- Hosting (`hosting`, migrations 00015, 00045, 00046): where and how a
  hosted agent runs is the `harness` + `machine` of its config (see Agent
  config; `hosting.Machine`, no secret values: repo credentials
  and model keys name the agent's own secrets as `${NAME}`, `env` is plain
  variables only). `hosting.SpecOf` reads them from the current config
  (`Business` when it has no machine: the agent can't be hosted yet) and
  `hosting.Normalize` resolves defaults, so a stored machine is complete
  (image `FROM` Seaport's base, packages, setup, repos (https), `repo_config`,
  `network.egress` hosts, resources (S/M/L or custom, within
  `SEAPORT_HOST_MAX_*`), workspace, idle stop). Hosting an agent
  (`agent_hosting` row: `PUT /api/v1/agents/{id}/hosting {slots}`,
  `seaport agents host <agent> [-slots N]`; permissions `hosting:read`
  / `hosting:write`) gives it slots (`agent_slots`, stable `<agent>-<n>`;
  at most `hosting.MaxSlotsPerAgent` per agent and `SEAPORT_MAX_SLOTS`
  per organization, under `hostingpg.hostingLock` `7_401_009`). Hosting
  is refused (422) without a harness and machine, or with the profile's browser on and
  no machine browser engine. The two modes are exclusive: a hosted agent
  mints no crew token (`crewpg`: `Conflict`, 409) and hosting an agent
  with people's live tokens is a `Conflict`. A secret the machine names
  can't be deleted; deleting an agent unhosts it (slots cascade); a
  running slot must be stopped before unhosting or dropping it. Upgrade
  from environments: `bootstrap.Build` runs goose up to 45
  (`beforeEnvironmentsDrop`), then `upgradeEnvironments`
  (`bootstrap/upgrade_environments.go`, once, mark `environments` in
  `migration_marks`, under an advisory lock, in one transaction), which
  copies each hosted agent's environment spec into a new config version of
  the agent and reseals its environment secrets as the agent's (a name
  clash becomes `<NAME>_ENV`, with env off, and the machine's references
  follow); it needs the secret key when there are secrets. Then goose
  up applies 00046, which drops the environment tables (and refuses
  without the mark). Running slots keep an empty digest, so they restart
  once idle.
- Builds (`hosting/build.go`, migration 00016 → 00045,
  `SEAPORT_RUNTIME=docker`; `off`, the default, refuses builds): an image
  is built once per content (`hosting_builds`, PK org + digest, state building
  → ready | failed; `BuildRequest.Digest()` = sha256 of harness, base,
  Dockerfile and setup, so agents with the same machine share one) `FROM`
  `machine.image` or the harness's base (`SEAPORT_IMAGE_*`, default
  `config.BaseImage`: the release's tag, else `:latest`), plus packages
  (apt) and setup (bash as root, home handed back to uid 1000), tagged
  `seaport-build-<org12>:<digest12>` and labeled with org/digest (and the
  agent that claimed it last). A base must
  carry `io.seaport.base` and the config's `io.seaport.harness` (Seaport's
  base images set them; derived images inherit them). `ClaimBuild` makes
  one caller the builder (an insert, or taking over a failed, forced or
  stale one: no progress for `hosting.BuildStale`); the build runs in the
  background (`hostingsvc.runBuild`), stores its log's tail
  (`MaxBuildLog`) every `BuildStale/6`, and records its end even on
  shutdown (`App.Close` → `hosted.Close` cancels and waits, before the
  bus closes). Routes `POST|GET /api/v1/agents/{id}/build` (the agent's
  current config; `seaport agents build`); `agent.build` events carry no log.
- Warm builds (`hostingsvc/warm.go`, migration 00048): a release changes
  the base tag, so every hosted agent needs a new build although its
  machine digest is the same. The supervisor's round first runs `warm`
  (at most once per period): `HostedMachines` (system-wide, every org)
  gives each hosted agent's current config, `WantBuild` records the build
  it needs (`agent_hosting.build_digest` + `build_machine`, the machine
  digest it was worked out for, so a config saved since doesn't match),
  and it claims one missing build at a time per process (`builds.warming`)
  in the background, then `Wake`s the agent. A build it claimed that failed
  waits `warmRetry` before it tries again (`builds.tried`, per process).
  Meanwhile a start runs on `SlotStart.Previous` (the newest image a slot
  of the agent ran on the same machine digest, read by `BeginStart`) when
  `Runtime.HasImage` says the engine has it, and the build goes on in the
  background (`imageFor`); a failed new build also falls back to it. The
  slot is then outdated once the wanted build is ready (`slotOutdated` in
  `hostingpg`), and restarts once idle.
- Slot runs (`hosting/run.go`, migration 00017; `hostingsvc/slots.go`,
  `supervisor.go`): a slot is stopped → starting → running → stopping →
  stopped (or failed). `BeginStart` claims a stopped/failed slot under
  `FOR UPDATE` and gives the run an id (`agent_slots.run`); every later
  write of the starter matches that run, so one that lost the slot (stale
  start, `StartStale`) changes nothing. A start records the machine digest
  and config version it runs (`agent_slots.machine_digest`/`config_version`),
  builds the agent's image if needed, mints the run's crew token (`crew_tokens.slot` = the
  index; 30 days, not counted against `crew.MaxTokens`, not listed with
  people's tokens) and runs the container (`hostingdocker`: read-only
  root, caps dropped, no-new-privileges, uid 1000,
  `<slot>-state` volume, plus `<slot>-ws` and `<slot>-home` when the
  workspace is persistent, else throwaway ones; the home volume needs an
  image with `hosting.LabelHomeCopy` (its Dockerfile copied the finished home
  to `HomeImageDir`) and `LabelHomeSync` (its base's agent-run updates the
  volume from that copy, `connector.syncHome`), else it is throwaway too;
  labeled `io.seaport.port` =
  `port_identity`, so ports sharing an engine leave each other's slots
  alone). Stop and failure revoke the token (its connections close).
  Every process runs the supervisor (`SupervisePeriod`, and on
  `ship.Notifier` through `bootstrap.fanout`): it wakes a hosted agent with
  queued ships and no slot up (lowest stopped slot, else a failed one
  after 5 min; one at a time per agent), fails a running slot whose
  container is gone or exited, restarts an idle outdated one once the
  agent's build is ready (`Supervised.BuildReady`; `Slot.Outdated`:
  its `machine_digest` isn't the agent's current config's, or it runs that
  machine on another image than the agent's wanted build, ready: a new
  release's base or a forced build; an instructions edit just changes the
  kit revision and the connector restarts its harness in place), stops one
  idle past `idle_stop` (a live sign-in on the slot's run counts as work:
  `Supervised.Signing`, and so does an open browser viewer: `Supervised.Viewing`,
  `agent_slots.viewer_at` beaten every `hosting.ViewerBeat` by the process
  relaying it, fresh within `ViewerStale`, migration 00044; both touch
  `active_at`), ends stale starts/stops, and removes runtime
  slots with no row after two rounds; each step is a conditional
  transition (`BeginStop(run)` only stops that run). A slot is idle
  (`Supervised.Idle`) when its own connections (`crew_connections.credential`
  = its `token_id`) claim nothing and none of the agent's conversations
  waits; busy slots get `active_at` = now each round. Autoscale (migration
  00049, `agent_hosting.autoscale`, `PATCH /agents/{id}/hosting`,
  `seaport agents autoscale`): `scaleUp` starts the next slot
  (`BeginStart` with `hosting.StartScale`: no other slot starting) when a
  conversation (thread) has waited `hosting.ScaleAfter` and `Working` ≥
  running slots × concurrency, only a `Supervised.Unattended` slot (its
  machine doesn't sign in, a sign-in on it is `done`, or the agent has the
  harness's `hosting.SignInFallbacks` env secret); every running slot but
  the agent's lowest is an extra and stops after `hosting.ScaleDownAfter`
  idle instead of `idle_stop`. Alerts (migration 00050, `hosting/alert.go`,
  `hostingsvc/alerts.go`, `hostingpg/alerts.go`; `agent_hosting.alert_*`,
  `PATCH /agents/{id}/hosting {"alerts"}`, `seaport agents alerts`): the
  owner names a dock destination (checked by `hosting.Alerter.Check` =
  `bootstrap.alerter`: the dock opens conversations and takes replies);
  every `AlertEvery` per process the supervisor runs `Repository.Alerts`
  (system-wide, one transaction): `alertConditions` (slot failed or
  starting again, the wanted build failed/building, building past
  `BuildSlow`, a thread waiting `alert_wait_seconds`) raise one
  `hosting_alerts` row per kind + key (unique open index, `ON CONFLICT DO
  NOTHING`), a cleared one is resolved (done at once if never told), then
  due ones are claimed (`send_after` = now + `AlertRetry`, `SKIP LOCKED`).
  Notices are outbound ships of the port (`ship.Commands.Open` at the
  destination; the resolved one `Send`s into the notice's conversation,
  else opens again); `AlertSent` records it or the error
  (`Alerts.Error`, published with `slot.updated` when it changes).
  Changing or turning off alerts deletes the ones still to tell. Inside, `seaport
  agent-run` (`connector.Hosted`) reads `GET /crew/workspace` (slot tokens
  only; repo credentials resolved by `Kits.Reveal`, see `secretCalls`),
  links the harness's sessions/sign-in into the state volume, clones or
  fetches the repos (git asks `seaport git-credential`, which asks the port
  each time: no token on disk), gives each thread a worktree
  (`wt/<thread>`, branch `seaport/<thread>`), relays MCP servers on
  loopback (`connector/relay.go`: the port's, since harnesses take plain-HTTP
  MCP only there, and the profile's at `/servers/<name>` through the slot's
  egress proxy, which a harness's MCP client may not use: rness's doesn't)
  and runs the connector (Claude Code in session mode `default`: its `auto`
  mode needs Anthropic's classifier). A refused token ends it cleanly (no
  restart). A session the harness refuses because one of the profile's MCP
  servers didn't start (rness's `mcpServers[i] failed to start`) is opened
  without it (`connector.openWith`) and the agent is told in its next prompt.
- Hosted network (`hosting/network.go`, migration 00018): the machine's
  `models: {<provider>: ${SECRET}}` (providers in `hosting/providers.go`,
  `hosting.Providers`) names an agent secret (checked like repo
  credentials, by `MachineCheck`: must be the agent's, can't be deleted
  while named; a literal `subscription` is the other value, Anthropic only,
  see Subscription sign-in). Its slots get `SEAPORT_GATEWAY`,
  `ANTHROPIC_BASE_URL` (= `<agent URL>/gateway/anthropic`) and
  `ANTHROPIC_API_KEY` = the slot token, so the key never enters the
  container; the connector won't let the kit's env replace them
  (`Config.Protect`), and for Claude Code `agent-run` writes them as
  managed settings (`connector.pinClaudeSettings`, in
  `connector.ClaudeManaged` on the slot's tmpfs, which the base image
  links from `/etc/claude-code`; plus a blank `apiKeyHelper` and
  `ANTHROPIC_AUTH_TOKEN`, and, with `HTTPS_PROXY` set, `skipWebFetchPreflight`: WebFetch's own
  call to `api.anthropic.com` would bypass the gateway and be refused by
  the proxy), so no `settings.json` overrides them. For rness the base
  image's `images/rness/seaport.lua` registers every provider of
  `SEAPORT_GATEWAY_PROVIDERS` on the gateway (`<PROVIDER>_API_KEY`, the
  protocol table checked against `hosting.Providers` by
  `TestRnessGatewayProviders`), drops later registrations of those names,
  and starts sessions on `SEAPORT_AGENT_MODEL` (the kit's model, set by
  the connector after the kit's env) or an image's `SEAPORT_MODEL`, else
  Claude Sonnet when Anthropic is served or there is no gateway
  (`images/acp-smoke.py` `RNESS_CASES` check the picks). The
  machine's `repo_config: ignore` keeps the repos' configuration out
  (`connector.harnessFor`: rness `--instructions none`, Claude Code
  `settingSources: ["user"]` in the session `_meta`). The gateway (`hostinggateway`, behind crew auth;
  `x-api-key` counts as the bearer) takes slot tokens only, forwards
  `/v1/messages[/count_tokens]`, `/v1/models*`, `/v1/files*` (else 404)
  with the real key (`Commands.ModelKey`), drops the caller's
  Authorization and Accept-Encoding, streams (`FlushInterval -1`) and
  meters successful Messages answers (JSON usage, or the stream's
  `message_start`/`message_delta`) into `model_usage` (per org, agent, UTC
  day, provider, model; `GET /api/v1/agents/{id}/usage`); errors go out in
  Anthropic's error shape. The egress proxy (`hostingegress`,
  `SEAPORT_EGRESS_ADDR`; off by default) is the slots' only way out when
  the runtime network is `internal` (the Docker adapter warns when it
  isn't): slots get `HTTP(S)_PROXY` with `<slot>:<slot token>` and
  `NO_PROXY` for the port; CONNECT and plain http reach only the
  machine's `network.egress` plus repo hosts (`Machine.EgressHosts`, cached
  `EgressCacheFor` per token; `hosting.AnyHost` `*` = any host), never private/loopback/link-local/CGNAT/special-purpose (`hostingegress.public`, NAT64/6to4 unwrapped)
  addresses unless `SEAPORT_EGRESS_PRIVATE`; rness's base image hands
  `HTTPS_PROXY` to its web tools as `rness.web.proxy` (`images/rness/seaport.lua`);
  refusals are counted per slot
  and host (`egress_denials`, at most once per `DenialEvery`;
  `GET /api/v1/agents/{id}/hosting/egress`).
- Subscription sign-in (experimental; `hosting/login.go`, migration
  00019, `hostingsvc/logins.go`): `machine.models.anthropic: subscription`
  (the literal, Anthropic only; `hosting.Normalize` defaults it for a
  `claude-code` config with no Anthropic key and for an `rness` one with no
  providers at all) makes `Machine.SignsIn()` true: it adds the subscription hosts to the
  egress and `Workspace.SignIn`, so `agent-run` waits (taking no work)
  until the harness says logged in (`connector.harnessAccount`: `claude
  auth status`; `rness auth status --json`, counting only Anthropic: its
  `ANTHROPIC_API_KEY` env, else unexpired-or-refreshable `anthropic`
  OAuth tokens), and restarts the harness on
  each new sign-in mark. rness's status counts a revoked or expired
  refresh token as refreshable, so a turn whose ACP error is a harness's
  lost-sign-in text (`connector.lostSignInLines`) or `auth_required`
  (`lostSignIn`; the turn's error only, never log lines: a chat message
  could carry the text) calls `Config.SignInLost` (= `signInLost`; a
  harness started before the latest sign-in mark is ignored, it still
  holds the old tokens): it
  writes `connector/signed-out` in the state volume, after which
  `harnessAccount` reads a `claude.ai` account as signed out until a newer
  sign-in mark (`signInGone`), and asks again; still signed out (no key
  fallback), `Run` drops the connection (deliveries released) and returns
  `ErrSignedOut`, and `Hosted` goes back to `waitSignedIn`. A harness
  process that exits makes `session` drop its connection too and `Run`
  start it again (`errAgentExited`, backoff `harnessRestartMin`..`Max`).
  `StartLogin` (one live per slot in `slot_logins`,
  keyed by the slot's run) runs `seaport agent-login` in the slot through
  `Runtime.Exec` (uid 1000) in a background relay of the process that
  started it: it takes only a Claude OAuth URL from the output
  (`LoginURL`: https, Anthropic's hosts, `/oauth/authorize`), feeds the
  code posted to `slot_logins` (`TakeLoginCode` clears it at once) to
  the harness's stdin (`claude auth login --claudeai`; `rness auth login
  --provider anthropic --manual`, which fails on a wrong code since stdin
  isn't a terminal), beats every `LoginBeat` (a sign-in with no beat for
  `LoginStale` reads as failed) and ends within `LoginTimeout`. Tokens
  stay in the slot's state volume (`~/.claude` and `~/.claude.json`, or
  `~/.rness/credentials.json`, linked there); the port never sees them,
  and the code is not a secret opener (single use, bound to the PKCE of
  that login). `Account` asks the harness (`agent-account`). It mixes
  with other providers' keys (each provider has one value: Anthropic signs
  in, the keyed ones go through the gateway). The web's **Acceso a la IA**
  sets Claude only (account, with the slots' accounts and sign-in, or key);
  other providers' keys are YAML-only for now (the form keeps and names
  them). A signing-in slot gets
  `SEAPORT_SIGN_IN=anthropic` (`hosting.EnvSignIn`, in `SlotSet`); then,
  or with no gateway at all, and without `ANTHROPIC_API_KEY`,
  `images/rness/seaport.lua` serves Anthropic outside the gateway and
  rewrites an `anthropic` registration with `auth = {env =
  "ANTHROPIC_API_KEY"}` to `auth = {oauth = "anthropic"}` (rness never
  swaps an env-declared key for stored tokens). Fallbacks: env secret
  `CLAUDE_CODE_OAUTH_TOKEN` (Claude Code), `ANTHROPIC_API_KEY` (rness).
- Managed browser (`hosting/browser.go`, migration 00036, plan
  `~/.rness/plans/puerto/browser-login.md`): two switches. The machine's
  `browser: {engine: chromium}` (`Machine.Browser`, the only engine) makes the
  build install Chromium, Node and chrome-devtools-mcp (pinned versions and
  sha256 in `build.go`, `writeBrowserSteps`; the image's `# browser` line
  changes the tag); the config's profile `browser: true` (`Kit.Browser`,
  `Workspace.Browser`; `seaport agents profile set -browser on`) makes the
  slot use it. `connector.browserFor` starts the engine (`StartBrowser`:
  headed on Xvfb (`browser_display.go`: `-displayfd`, no TCP, abstract
  socket only, so the read-only root needs no `/tmp/.X11-unix`; sites such
  as Google's sign-in refuse headless Chromium), headless with a warning on
  an image without Xvfb, CDP on loopback `hosting.BrowserPort`, profile in the state
  volume under `hosting.BrowserDir`, egress through a loopback bridge that
  adds the slot's proxy credentials, since Chromium takes none in
  `--proxy-server`; every page, popup and out-of-process iframe runs in
  Chromium's virtual WebAuthn environment with no authenticators and no
  dialog (`browser_webauthn.go`: a guard CDP connection auto-attaches with
  `waitForDebuggerOnStart`, `WebAuthn.enable {enableUI: false}`, then resumes
  the target), since no security key reaches a container and Chromium's native
  key dialog, invisible in the screencast, takes the page's input; the
  real-engine check is `TestGuardWebAuthnRealChromium`, `SEAPORT_TEST_CHROMIUM=1`
  in a machine image) only when the kit asks and `Config.Browser` is set (a
  hosted slot of such a machine; `seaport connect` warns and goes on),
  and every harness session gets the MCP server `browser` (stdio,
  `/opt/seaport/browser/bin/chrome-devtools-mcp --browserUrl …`). The web's
  viewer (`web/src/components/seaport/browser-viewer.tsx`, `lib/cdp.ts`:
  screencast + input over CDP) connects to `GET
  /api/v1/agents/{id}/hosting/slots/{slot}/browser` (`permission.BrowserUse`,
  Admin + Operator; same-origin, Fiber websocket contrib in `hostinghttp`,
  exempt from `Deadline`): `hostingsvc.OpenBrowser` checks the machine,
  profile and slot state, claims the slot's one viewer (`viewers`, per
  process; `Conflict` otherwise), runs `seaport browser-relay`
  (`hosting.BrowserRelayCommand`; `connector.BrowserRelay`: newline-delimited
  CDP on stdio after `hosting.BrowserHello`) in the slot through
  `Runtime.Exec` and pipes messages (≤ `MaxBrowserMessage`, idle
  `BrowserIdle`, at most `BrowserMax`), keeping nothing, and beats
  `Repository.MarkViewer` while open (cleared at the end); open and close
  publish `slot.browser` (`hosting.BrowserEvent`, an audit trail). A site
  asking for credentials, a captcha or a code is a person's job: the MCP
  tool `ask_takeover` (`crewmcp.addTakeover`, only with the profile's
  browser on; `kind` login|captcha|2fa|other, `note` required for other,
  optional `conversation_id` of a dock the agent is on) records
  `agent.Takeover`s (`agents.takeovers` jsonb, migration 00038, at most
  `agent.MaxTakeovers` = 8, one per host, newest first;
  `Commands.RequestTakeover`/`EndTakeover`, `DELETE
  /api/v1/agents/{id}/takeovers/{host}`, `BrowserUse`), published with
  `agent.updated`; the web's **Navegador** card shows them per kind with
  the viewer. The profile's `browser_assist` (migration 00039; `""`,
  `conversation` or a destination name; needs `browser` on) makes
  `agentsvc.RequestTakeover` tell a person once per host through
  `agent.Assistant` (= `shipsvc.Takeovers`, bound late like `Gate`):
  `Notify` sends the Spanish notice with the viewer link
  (`shipsvc.Deps.PublicURL`) as an outbound ship on the call's conversation
  (`Send`) or opens one at the destination of the first of the agent's
  docks that has it (`Open`, `ThreadOf` when the dock is the
  conversation's); `Takeover.NotifiedAt/NotifiedIn` record it and
  `AskTakeover.Add` keeps them when the host is asked again. `wait_seconds`
  (`AskTakeover.Wait`, ≤ `MaxTakeoverWait`, short of the deadline) polls
  `Find` until the host is gone. `EndTakeover` (web **Listo**, the DELETE)
  removes the takeover and `Wake`s the agent in `NotifiedIn` (else the
  call's conversation) with a system inbound ship (`system:browser`,
  external id `takeover-<agent>-<host>-<unix>`, `@agent` addressed) through
  `Receive`; an agent off the team isn't woken; failures are logged, not
  retried. A takeover nobody attends within `agent.TakeoverTTL` (1 h) is
  swept by `agentsvc.SweepTakeovers` (claim sweeper; `Repository.
  StaleTakeovers` reads the jsonb's `at`, `SetTakeovers` drops them under
  the row lock so a concurrent Listo wins) and the agent is `Wake`d once
  with `TakeoverExpired` (the external id carries the end). While a person
  is in the viewer the agent is told, not locked: `OpenBrowser`/the relay's
  end call `hosting.Viewers.ViewerChanged` (= `crewws.Hub`, passed in
  `hostingmodule.Config`; `crew.SignalViewer` across processes), which
  sends a `browser` frame (`crew.FrameBrowser`, `viewer: on|off`) to the
  connection whose token is that slot's (`conn.slot` = `Principal.Slot`;
  people's tokens never get it); the connector steers `viewerOnNote`/
  `viewerOffNote` into every running turn (`job.note`, a hint: never in the
  ack) and prefixes the prompt of a turn that starts while it is on. The
  profile's `browser_detect` + `browser_ignore_hosts` (migration 00041;
  `Kit.BrowserDetect/BrowserIgnoreHosts`) make the connector watch the
  browser itself (`connector/detect.go`: a passive CDP session,
  `Target.setAutoAttach`, runs the embedded `detect.js` on each page load
  and `detectRecheck` later; no Chromium in Go CI, so `detect.js` is tested
  by `web/src/lib/browser-detect.test.ts` in jsdom and the CDP side by a
  fake in `detect_test.go`). A hit (`login` | `captcha` | `2fa`) goes through
  `jobTable.detected` (quiet while the viewer is on, `agent.HostIgnored`,
  once per host per `agent.DetectEvery`) to `POST /crew/takeovers`
  (`crewhttp.Takeovers`, agent tokens only; `crew.TakeoverRequest`, the
  tool's input over HTTP, `Detected: true` → `Takeover.By = detector` with
  the page's `Path`, never the query), naming the newest running job's
  conversation, and `detectNote` is steered into every running turn. A
  sign-in that refuses automated browsers (`REFUSED_PAGES` in `detect.js`:
  Google's `accounts.google.com/…rejected`; the web's `refusedSignIn` in
  `lib/cdp.ts` must agree, `browser-detect.test.ts`) is `pageHit.Refused`,
  never a takeover (nobody passes it, the viewer is CDP too):
  `jobTable.refusal` (same quiet rules, once per host per `DetectEvery`,
  only with turns running) steers `refusedNote` (use the site's own sign-in
  or its API/MCP with secrets), and the viewer shows `RefusedSignIn`. The
  audit trail is the event `agent.takeover` (`agent.TakeoverEvent`,
  `agents:read`; `Takeover.Event`): `asked` when a host with no open
  takeover, or one of another kind, is asked (a retry of the same kind
  publishes nothing), `done` from `EndTakeover` (`agent.EndTakeover{Host,
  By}`: the caller's name, `ended_by`) and `expired` from the sweep; it
  carries host, kind, `by`, `path`, the conversation and `asked_at`, never
  the note, page content or a credential; the web ignores it
  (`unhandledEvents`: the card follows `agent.updated`). Plan
  `~/.rness/plans/puerto/browser-assist.md` (complete). Takeover links
  (migration 00055, `agent/link.go`, `agentsvc/links.go`,
  `hostinghttp/takeover.go`, the web's `/takeover` page; plan
  `~/.rness/plans/puerto/browser-takeover-link.md`): the profile's
  `browser_link` (`""` | `direct` | `always`, needs `browser_assist`) puts a
  one-time link in the notice (`<public URL>/takeover#<token>`: the
  fragment, which link previews never fetch), only to a one-to-one
  conversation unless `always`; at a destination it follows as a second
  message. `takeover_links` (one per org + agent + host) stores only sha256
  hashes of the 256-bit token and of the session; `SaveLink` replaces only
  a link that expired unopened (a racing notice gets `Conflict` and goes
  without one) and a link not sent is dropped by its hash. The notice's
  ship stores the token as `ship.ConcealedMark` (`ship.Outbound.Conceal`,
  every channel but `api`), so people reading the conversation and the
  agent's `history` never see it. `POST /takeover/session` trades the token once (one conditional
  UPDATE: a second open is `Conflict`; expired after
  `SEAPORT_TAKEOVER_LINK_TTL`, default `agent.LinkTTL` 15 min) for the
  `seaport_takeover` cookie (HttpOnly, SameSite=Strict, path `/takeover`),
  which reaches that takeover's view, `GET /takeover/browser` (the viewer,
  by `agent.LinkBy`, closed by `Takeover.watch` when the session stops
  resolving) and `POST /takeover/done` (Listo) only, while the takeover is
  open and within `agent.LinkSessionTTL` (checked on every request); the
  open publishes `agent.takeover` `opened` and `Assistant.Opened` tells
  the notice's conversation (in the background). The link's viewer is not
  raw CDP: `hosting.LinkCDP` (fuzzed) forwards only the methods and
  parameters the page uses, re-encoded, with `Page.navigate`/`createTarget`
  to public http(s) URLs and `Runtime.evaluate` of `hosting.EditableFocus`
  only (the same text as the web's `editableFocus`,
  `TestLinkViewerScriptMatchesWeb`), and answers the rest with a CDP
  error. These routes are public (`publicRoutes`), cross-origin POSTs are
  refused; there is no rate limit (nothing to guess, and one bucket for
  every caller behind a proxy would lock real links out).
- Message media (`ship/attachment.go`, migration 00020,
  `shipsvc/media.go`): a message is text plus attachments (images and
  documents); channels normalize to that (`ship.Inbound.Media`) and nothing downstream branches on a channel's message type. A channel
  gives the bytes (`Media.Data`) or a `Media.Fetch` the service calls
  within the arrival (`dockwa`: WhatsApp's URLs expire; the download goes
  to a `memFile` capped at `ship.MaxFile` plus the encryption overhead,
  whatever size the sender declared, for images and documents alike;
  Slack's download is bounded the same way). `Receive` fetches nothing for a
  redelivery (`FindExternal` first) or a denied chat/sender
  (`shipsvc.refused`: anyone can message a dock; a note instead), then
  sniffs the kind from the bytes (`shipsvc.sniff`: an image in
  `ship.ImageTypes` within `MaxImage`, else a document typed by
  `blob.FileType`, whatever the channel called it; at most
  `MaxInboundMedia` per message, and a `Media.Size` the channel declared (WhatsApp, Slack) that can't fit in what's left is not downloaded; names through `ship.CleanName`), seals them (`internal/seal`,
  info `seaport media v1`, purpose `attachment/<org>/<id>`) and puts them
  in the blob store (`SEAPORT_BLOB_URL`, opened once in `bootstrap`; off
  without a secret key) under `blob.TenantKey(org, "attachments", id)`
  *before* the ship's transaction; what can't be kept becomes a
  `ship.MediaNote` in the text, never a lost message. Each key is staged
  in `blob_trash` (due after `ship.TrashGrace`) before its Put, and
  `CreateInbound` removes it from the trash in the insert's transaction,
  so a crash or a duplicate leaves a blob the sweeper deletes; deleting an
  attachment row (cascades from dock, conversation, ship) puts its key back
  in the trash by trigger, due now. `SweepTrash` runs with the claim
  sweeper (`config.SweepInterval`). Rows are the index (the bucket is
  never listed). Reads: `ship.Queries.OpenAttachment` (an agent only for
  conversations on its docks, else NotFound), served by
  `GET /crew/attachments/{id}` (crew), `GET /api/v1/attachments/{id}`
  (`ships:read`) and the MCP `attachment` tool (an image as image content,
  a text document as text, any other as a note on where to get it: MCP
  clients such as rness take no embedded resources), with `httpx.File`
  (sniffed type, `nosniff`, sandbox CSP, `no-store`). Ships carry attachment metadata
  (`Ship.Attachments`, filled by `shippg.attach` wherever ships are read);
  the connector (`connector/media.go`, `gather`) fetches the images of a
  delivery or steer and sends them as
  ACP image blocks only when the agent advertises
  `promptCapabilities.image` (rness refuses them otherwise), up to
  `maxPromptImages`; every other file (documents, images past that) is
  saved under the thread's working directory (`Agent.Dir`) at
  `connector.AttachmentsDir/<id>/<name>` (a `.gitignore` of `*` there; a
  redelivery reuses it), up to `maxPromptFiles`, and the prompt gives the
  path; withheld ones (`attachments` off) are never fetched.
- Outbound files (migration 00023, `shipsvc.keepFiles`): `ship.Outbound.Files`
  (MCP `reply` `files` base64, `POST /crew/reply` = `seaport reply -file`,
  body ≤ `crew.MaxReplyBody`; MCP handler's `MaxRequestBodyBytes` too) are
  checked by `ship.ValidateFiles` (≤ `MaxAttachments`, `MaxFile` each,
  `MaxFiles` together, plain unique names), sniffed (`blob.ImageType` →
  kind `image`; else `document` with `blob.FileType`, which maps anything
  renderable to `application/octet-stream`), sealed and staged like media
  *before* `CreateOutbound`, which inserts the attachments in its
  transaction; no blob store → `Business` refusal, never dropped. Documents
  are served with `httpx.Download`. `dock.Outgoing.Files` reach the
  gateway: `dockgithub` commits them in one commit (Git Data API) to the
  orphan branch `FilesBranch` (`seaport-files`, retried when the ref moved)
  under `pr-<n>/<message id>/` and links them at that commit in the
  comment (`filesBody`); `dockwa` sends the text with the stored id, then
  each file as an image/document message (ids remembered in
  `session.sentFiles` so the self-chat echo is dropped); `dockapi` keeps
  them. The App's own comments (`<slug>[bot]`) come back by webhook as
  `Inbound.Own`: `Receive` records them (`Repository.Record`: outbound,
  sent, agent = the conversation's claiming agent, wakes nobody); `Send`
  appends `<!-- seaport-message <id> -->` so the echo of a stored reply is
  a duplicate.
- Harness homes (`hosting/home.go`, migration 00021,
  `hostingsvc/homes.go`): a machine's `home: sha256:…` names an
  uploaded `~/.claude` or `~/.rness` (`POST /api/v1/homes?harness=…`, raw
  tar/tar.gz up to `MaxHomeUpload`, `httpx.ReadBody`; `seaport agents home
  push|show|pull`, or `home: ./dir` in `agents config apply`; the web's
  "Configuración del harness" section).
  The web filters and checks a dropped folder or .zip/.tar.gz in the
  browser with the server's own rules (`GET /api/v1/homes/rules` =
  `hosting.HomeRulesOf`: paths, limits, `SecretPattern`s in RE2 syntax JS
  also parses), lists what it left out, then uploads a tar.gz the server
  checks again strictly (no lenient mode); edits re-upload the whole home.
  `ReadHome` allows only
  the harness's config paths (`HomePath`: Claude `CLAUDE.md`,
  `settings.json`, `keybindings.json`, `agents/ commands/ skills/ hooks/
  output-styles/`, `statusline*`; rness `init.lua`, `hooks.json`, `lua/
  plugins/ skills/`, never `lua/seaport.lua`), regular files only, within
  `MaxHomeFiles`/`MaxHomeFile`/`MaxHomeBytes`, and refuses secret-looking
  strings (`ScanSecrets`: secrets go as the agent's env secrets, files read
  the machine); sessions, sign-in, memory and Claude's `plugins/` are
  never uploaded. It normalizes to a sorted tar (uid/gid 1000, 0644/0755,
  mtime 0) whose SHA-256 with the harness is the digest, so the same files
  make the same home. The tar is sealed (info `seaport homes v1`, purpose
  `home/<org>/<digest>`) in the blob store, staged in `blob_trash` before
  the Put like media; `hosting_homes` (at most `MaxHomes`, counted under
  `hostingLock`) is the index, and deleting a row puts its blob back in
  the trash by trigger. `agent_profiles.home` (a column copied from `machine.home`, migration
  00045) references it (FK); saving a config version naming a home touches
  it under `hostingLock`, and `SweepHomes` (claim sweeper, before
  `SweepTrash`) deletes homes no config version names, untouched for `HomeGrace`, under the same lock. Applied at
  build time: `runBuild` opens the home into `BuildRequest.Home`, the
  Dockerfile (whose `# home <digest>` line changes the tag) copies it over
  `/home/agent` after setup and runs `seaport home-setup`
  (`connector.HomeSetup`: rness keeps `require("seaport")` first in
  `init.lua`; Claude Code adds the marketplaces `settings.json` declares
  in `extraKnownMarketplaces` (github or https git only) and installs the
  plugins `enabledPlugins` turns on). At start `agent-run` seeds the
  state volume from the image (`seedDir`: changed files replaced, files a
  previous home shipped and this one doesn't deleted, via
  `.seaport-seeded`; the harness's own files stay); rness `memory/` lives
  in the state volume.
- Schedules (`schedule`, migration 00031): a schedule posts its text into
  one conversation as the system sender `system:schedule` (`Seaport · <name>`,
  external id `schedule-<id>-<slot unix>`) through `ship.Commands.Receive`
  (`Deliverer`, bound late), so customs, routing and threads apply; an agent
  is named by prefixing `@<agent> `. `schedule.ParseCron` (stdlib, 5 fields,
  names, macros, Vixie day rule) refuses expressions that never fire or fire
  more than once per `MinInterval` (5 min); `Cron.Next` reads wall-clock
  fields in the schedule's IANA zone (a gap time runs once, shifted; an
  overlap once). Every process runs the runner (`config.ScheduleTick`):
  `Repository.Due` claims rows `FOR UPDATE SKIP LOCKED` and advances `next_at`
  in the same transaction, so one process fires each slot; a slot missed by
  more than `schedule.MissedGrace` is skipped, a schedule that can't be
  evaluated is disabled. At most `SEAPORT_MAX_SCHEDULES` per organization,
  counted under `schedulepg.createLock` (`7_401_012`). Permissions
  `schedules:read|write`; events `schedule.created|updated|deleted|fired`.
- Agent alarms (migration 00052, plan `~/.rness/plans/puerto/agent-alarms.md`,
  `docs/guides/alarms.md`): an alarm is a schedule row with `run_at` (a
  one-shot: `cron = ''`, CHECK `schedules_when`), `created_by` (the agent) and
  `done_at`. The profile switch `alarms` (default off, `agent_profiles.alarms`,
  `seaport agents profile set -alarms on`) registers the MCP tools
  `set_alarm|alarms|cancel_alarm` (`crewmcp.addAlarms`, like `addTakeover`)
  and is re-checked at fire time (`schedulesvc.fire`: off → the alarm is
  closed without firing, logged). `Commands.SetAlarm` needs the agent on the
  conversation's dock (else NotFound "conversation not found") and
  `Repository.CreateAlarm` counts under `createLock`: `MaxAlarmsPerConversation`
  3 and `MaxAlarmsPerAgent` 20 pending, `MaxAlarmsPerDay` 50 created in a
  rolling 24 h (done ones count), then the org quota (pending only: done
  rows never count); over limit is `QuotaExceeded` (422). `plan` fires a
  one-shot up to `AlarmGrace` (1 h) late, else closes it unfired (`Advance.
  Done`); `Due` marks it done (`enabled=false`, `done_at`) and purges rows
  done more than `DoneKeep` (7 d) ago, `LIMIT 100` per claim. The message is
  `@<agent> Alarm you set (<name>, set <created_at>): <note>` from
  `system:schedule` ("Seaport · alarma <name>", handle `alarm:<agent>`). An
  agent manages only its own alarms through the tools; people manage all
  through the schedules API (`at`, `done=true`, `agent_id`), but an alarm's
  agent stays its creator (`Update` refuses another `agent_id`, `Business`).
  Names are unique among rows not done (`schedules_live_name`, partial; a
  done one-shot frees its name). `Run` of a
  one-shot posts without closing it. Same events as schedules.
- Package requests (`hosting/packages.go`, migration 00056, plan
  `~/.rness/plans/puerto/package-requests.md`,
  `docs/guides/hosting/package-requests.md`): a hosted agent has no root, so
  with the profile's `package_requests` (`""` off | `platform` |
  `conversation` | `auto`) `crewmcp.addPackages` registers `request_packages`. The row
  (`package_requests`, one open per agent) is the source of truth, moved only
  by conditional `PackageMove`s (from + attempt): pending → building →
  restarting → done, or denied | expired | failed. `hostingsvc.movePackages`
  (supervisor round) drives it: the image is built first with the config
  untouched, then the packages are saved in a new version (optimistic; a
  config saved meanwhile is re-read and keeps both changes), the outdated slot
  restarts once idle and the agent is told by `system:packages`
  (`woken_at`, retried within `PackageWakeWindow`). In `conversation` mode
  the question is also a `ship.Approval` of kind `packages`
  (`hosting.PackageChat` = `shipsvc.Packages`), first answer wins; the
  approvals routes (`ships:write`) refuse that kind, since installing needs
  `agents:write`. A config that leaves `conversation` mode meanwhile
  withdraws the question (`chatStillDecides`, checked before any answer is
  taken): the chat no longer decides it. In `auto` mode (migration 00057)
  nobody decides: the row is created already `building` with `automatic` set
  and no `decided_by`; a request pending when the mode is turned on is
  approved the same way, and an automatic one fails if the mode is off when
  its packages would be saved (a person's retry clears `automatic`). Event
  `agent.packages`.
- Vaults (`vault`, migration 00037): an organization's shared memory. A vault
  (`vaults`, unique name `^[a-z0-9][a-z0-9_-]{0,63}$`, at most
  `SEAPORT_MAX_VAULTS` = 64 per organization, 0 = off, counted under
  `vaultpg.createLock` `7_401_011`) holds markdown entries (`vault_entries`,
  at most `vault.MaxEntries` per vault, body ≤ `MaxEntryBody`, full-text
  searched with the `simple` configuration). Every save appends a
  `vault_entry_versions` row (who: agent or user, and for an agent the
  conversation and dock) under the vault row's `FOR UPDATE`; `SaveEntry.Base`
  is optimistic like profiles (0 creates, else the current version, else
  `Conflict`); deleting an entry keeps its versions until the vault goes;
  `Revert` saves an old body as a new version. Bodies that look like
  credentials (`text.Secrets`) are refused, naming the kind, never the match.
  Grants: `vault_agents` (the agent, everywhere) and `vault_docks` (while the
  agent works a conversation of that dock), each `read|write`, composite FKs;
  `vault.Resolve` (pure) merges them, widest mode wins. The crew's MCP tools
  (`vaults`, `memory_search|read|save|delete`, `crewmcp/vaults.go`) exist only
  when the agent has any grant (`Queries.AnyFor`: its own or any of its
  docks'), each takes an optional `conversation_id`, and a dock's grants apply
  only if that conversation belongs to a dock the agent is on
  (`Queries.AccessFor`; anything else adds nothing); results name who wrote
  each entry. Permissions `vaults:read|write`; events `vault.created|updated|
  deleted|entry` (`vaults:read`; never an entry body).
- Claims are leases (`config.ClaimLease`), renewed by the hub while the
  connection lives. A claim records its connection (`ships.claimed_by` =
  the `crew_connections` session; joined ships inherit it), so whatever a
  connection holds — tracked or not, e.g. a claim that committed as it
  closed — is released by session (`ReleaseSession`) on disconnect, on
  shutdown (`Hub.Close`, first in `App.Close`) and when a dead process's
  connection is reaped; the lease sweeper is the last resort. Start never
  requeues claims: other processes own them (migration 00010 requeued the
  claims of before it once).
- Crew across processes (`crew.Presence`, `crewpg`, migration 00010): each
  connection is a `crew_connections` row from before the WebSocket upgrade
  to its close, holding its process, credential, hello and deliveries in
  flight (status only; written under a per-connection mutex so an older
  snapshot never lands last). `GET /api/v1/crew` and `crew.changed` read
  it, so they show every process. Wakes (`Notify`) and revokes
  (`Disconnect`) act locally and queue a `crew.Signal` that one goroutine
  sends as `NOTIFY seaport_crew` (coalesced; callers never wait on the
  database); every LISTEN (re)connect wakes all local connections, since
  signals sent meanwhile are lost. Each process touches its rows every
  `min(lease/4, 10s)` on its own goroutine (never behind reaping); the
  touch returns rows it must close (reaped meanwhile, or opened with a
  token now revoked or expired: the backstop of a lost revoke). Rows
  untouched for 3 periods (database clock) are reaped by any process,
  which releases their claims by session (retried next round on failure).
  A connection whose release failed on close keeps its row for the reaper.
  After a crash the dead process's rows count against the agent quota
  until reaped (about 30 s).
- The per-dock customs lock is a Postgres session advisory lock
  (`conversationpg.DockLocker`, key `7_401_007`, via `internal/pglock`) held
  on a pool of its own (`openLockDB`, 10 connections, no
  `statement_timeout`: the caller's context bounds the wait), so a holder
  waiting for a work connection can't starve the pool. `pglock` queues a
  process's waiters of one key in memory first, so a busy dock holds one
  lock connection, not the pool. Session locks and LISTEN need session
  pooling: no PgBouncer in transaction mode in front of Seaport.
- Outbound ships are stored with the channel message id *before* sending, so
  WhatsApp's echo of our own message is dropped as a duplicate.
- Replies are only allowed to allowed conversations (`Forbidden` otherwise).
- Outbound limits (`ship.Limits.Check`, the rule; config `SEAPORT_SEND_*`):
  `shippg.CreateOutbound` counts the dock's/conversation's/organization's
  outbound ships of the last minute/hour and inserts under a
  per-organization advisory lock (`outboundLock`; the send happens after
  the commit), so concurrent replies can't overshoot; refusal is
  `errx.TooManyRequests` (429 + `Retry-After`), nothing stored or sent.
- Quotas per organization (config `SEAPORT_MAX_*`, 0 = off; same for every
  organization until plans exist): refusal is `errx.QuotaExceeded` (422
  `QUOTA_EXCEEDED`, details `quota`/`limit`). Counted resources follow the
  crew-token pattern: count + insert in one transaction under a
  per-organization advisory lock (`dockpg.createLock`, `crewpg.tokenLock`).
  Live agent connections (every process's `crew_connections` rows, opening
  ones included) are counted and inserted under `crewpg.connectionLock`
  (`7_401_006`) before the WebSocket upgrade. Advisory lock keys are
  `7_401_00N`; pick the next one for a new lock.
- API rate limit (`httpx.RateLimit`, `SEAPORT_API_RATE`/`_BURST`): a token
  bucket per principal (organization + role + subject + credential; agents
  sharing one crew token share its bucket) after the
  Authenticator on `/api/`, `/crew/ws`, `/mcp` (the limit is a Fiber middleware after `auth.Admin`/`auth.Crew`); in memory, per process
  (with N replicas a caller may get up to N× the rate: accepted). Public routes are not limited. The web app retries
  reads on 429 after `Retry-After`.
- Live events (`/api/v1/events`): services publish after their write
  succeeds (dock/conversation/customs/ship/delivery), the hub publishes
  `crew.changed`. `Publish` appends to the `events` table (`eventpg`:
  insert + `pg_notify` under advisory lock `7_401_005`, so ids commit in id
  order and "id > last seen" never skips one); every process LISTENs on its
  own connection (plus a 2 s poll) and fans out to its subscribers, so any
  replica streams every replica's events. The SSE id is the row id: a client
  resumes on any replica; an id older than `config.EventRetention` (swept)
  or never issued gets `reset` (client refetches). Subscribe replays
  `(last, head]` from the table and its channel carries what comes after
  head, up to 1000 events, else `reset` (no gap, no duplicate). Slow
  subscribers are dropped, never block publishers; a failed append is
  logged (events notify, the change is already stored). The bus starts in
  `Build` (a port that can't read its log doesn't start). Payloads are
  stored in clear for an hour: never publish secrets — `dock.updated` goes
  through `docksvc.announce`, which drops the pairing QR (the web refetches
  a linking dock; `TestEventsNeverCarryTheQR`).
- Live-only events (`event.Flasher`, `Bus.Flash`): what an agent is doing
  (`crew.activity`) is flashed, not published: never stored, no SSE id
  (so it never moves a client's `Last-Event-ID`), never replayed. The bus
  fans a flash out to this process's subscribers of the organization
  (skipped for a full queue, never a drop) and, when its Log implements
  `event.Flashes` (`eventpg`: `NOTIFY seaport_flashes`), to every other
  process, which drop their own by `Boot`. Payloads stay under
  `event.MaxFlash` (NOTIFY's 8000 bytes). The connector's `feed` batches a
  turn's ACP updates (thought/message chunks, tool calls: title, kind and
  status only, never input or output) into `activity` frames every 300 ms
  and sends the last before its ack/release; the hub accepts them only for
  a delivery open on that connection (late ones dropped quietly), checks
  `crew.Activity.Validate` and flashes them with the conversation and
  agent filled in. The web keeps them outside React Query
  (`src/lib/activity.ts`), cleared on `reset` and, once the delivery
  ends, when its turn summary arrives (or after a short grace).
- Turn summaries (`ship/turn.go`, migration 00024): the hub gathers each
  delivery's tool calls from its activity frames (`crewws/turn.go`,
  `turnLog`: title/kind/status, timed by the hub, at most
  `ship.MaxTurnTools`, the rest counted) and on ack/release/close
  (outcome `acked`|`released`|`dropped`; none for an expired lease or a
  turn without tools) calls `ship.Commands.RecordTurn`, best effort,
  which redacts titles (`ship.ToolTitle`: `text.Redact` with
  `text.Secrets`, the patterns harness homes refuse), stores the row
  (`ship_turns`, keyed by delivery, idempotent) and publishes `ship.turn`.
  Thoughts and message text are never stored. `GET
  /api/v1/conversations/{id}/turns` (`ships:read`) lists them; the web
  folds each under the ships before its `ended_at`.
- Modes (`SEAPORT_AUTH`, plan `~/.rness/plans/puerto/modes-and-tenancy.md`):
  auth is the `httpx.Authenticator` port, picked once in `bootstrap`
  (`Open` for `none`, `Tokens` for `token`, `authhttp` for `iam`); it puts an
  `httpx.Principal` (organization, role, subject, permissions) in the request
  context. Handlers take the organization from it (`httpx.Organization(c)`)
  and routes check permissions with `httpx.Require`; single-owner modes
  grant every permission. Services never see the mode. `none` is loopback-only: `config.Validate` refuses other listen
  addresses, and `httpx.Open` refuses foreign `Host` names (DNS rebinding)
  and requests with forwarding headers (a local proxy/tunnel would make
  remote callers look local). A crew request in `none` mode that carries a
  bearer anyway is resolved as that crew token's principal (its agent; a
  wrong token is 401, never ignored); without one the caller is the local
  owner and names the agent (`hello.as`, `X-Seaport-Agent`). Public routes (`/healthz`, `/api/v1/config`)
  reveal nothing about any organization.
- Tenancy: every tenant row has `organization_id`; single-owner modes use
  `config.DefaultOrganization`. Child rows reference parents by
  `(organization_id, id)` composite FKs, so a row can't point into another
  organization. Another organization's row is `NotFound`, never
  `Forbidden`. Events carry their organization and `/api/v1/events` streams
  only the caller's (and only event types its permissions may read,
  `bootstrap.EventPermissions`); a crew connection and each MCP call act for the token's
  organization; deliveries go only to that organization's agents.
- Crew tokens (`crew.Token`, `sp_crew_…`): only the SHA-256 is stored; the
  value is shown once. Revoking one closes its live connections in every
  process (the hub tracks `Principal.Credential`; see crew across processes). At most `crew.MaxTokens` active per
  organization: `crewpg.Create` counts and inserts under a per-organization
  advisory lock (`tokenLock`). Every crew token belongs to one agent
  (`agent_id`, required): there are no generic or static crew tokens (the
  server ignores `SEAPORT_CREW_TOKEN`, with a warning).
- Members page (iam mode, optional; `auth/members.go`, `authsvc/members.go`,
  `authiam/directory.go`, `authhttp/members.go`, routes `/api/v1/members*`):
  on only with `IAMKIT_SERVER_CLIENT_ID` (+ `_SECRET`; `IAMKIT_MEMBERS_ROLE_ID`
  = the companion role "Seaport member admins"), otherwise the routes aren't
  registered (404) and the web hides the page. Seaport holds **no admin
  credential**: every call acts as the person (`auth.Actor`: cookie session →
  its access token, bearer user token → itself, API key → 403 "sign in as a
  person"). The `Directory` adapter exchanges that token (RFC 8693, the
  confidential server client) for one on IAMKit's IAM resource, cached per
  sha256(token) until 30 s before it expires ("can't administer" =
  `invalid_target`, cached 60 s), and calls `apiclient…OrgAdmin(org)`; IAMKit
  enforces `iam:org:*`, the page's `access` comes from the exchanged JWT's
  permissions (so the web uses `access.*`, not `useCan`). The service touches
  only Seaport's roles (`permission.Roles`) and the companion role; any other
  role is read-only (`other_roles`). It refuses changing or removing yourself,
  and granting a Seaport role or key permissions the caller lacks. Role
  changes reach a person at their next token refresh (≤ 15 min); removal and
  suspension are immediate. Keys listed are the organization keys on
  Seaport's resource only. `scripts/iamkit-provision.sh` links the IAM
  resource, creates the role and client and grants Seaport to the first
  organization; a new organization needs the grant and its first admin the
  companion role (docs/guides/operations/iam-mode.md).
- Admin auth (token mode): bearer token, or the `seaport_session` cookie
  (stateless HMAC of the expiry keyed by the admin token) from
  `POST /api/v1/session`; cookie writes go through
  `httpx.CrossOrigin` (Fiber port of `http.CrossOriginProtection`; also in `none` mode, for every write).
- Admin auth (iam mode): `Authorization: Bearer` (IAMKit API key `ik_key_…`
  or access token, introspected per request) wins over the cookie. Browser
  sign-in is a server-side OAuth code + PKCE flow (`/api/v1/session/login` →
  IAMKit → `/auth/callback`, state in a sealed short-lived cookie); the
  id_token must carry the sign-in's nonce, name the access token's subject
  and match its `at_hash` when present. The
  `seaport_session` cookie is a random id whose hash keys `web_sessions`,
  where IAMKit's tokens are sealed (AES-GCM, key = SHA-256 of
  `"seaport-seal:"+SEAPORT_SECRET_KEY`, kept as is so existing sessions open
  — `TestSealerOpensOldValues`; placeholder-looking keys are refused); rows sealed
  with another key read as signed out. Refresh happens
  ahead of expiry under the row lock (`FOR UPDATE`): IAMKit rotates refresh
  tokens, so concurrent requests must not both use one. Sign-out deletes the
  row, revokes at IAMKit and returns its end-session URL. Tokens without an
  organization (service accounts) are refused.
- Dock ownership across processes (`dock.Owners`/`dock.Relay`, `dockpg`,
  `docksvc/cluster.go`, migration 00011): a dock of an exclusive channel
  (`Gateway.Exclusive`: WhatsApp; `api` is not) runs in exactly one process,
  the holder of its `dock_owners` lease (`config.DockLease`, 30 s; process
  id made in `bootstrap`, shared with the crew hub). Link, unlink and send
  `route` to it: here when this process holds (or just took, `Acquire`)
  the lease, else a `dock_requests` row + `NOTIFY seaport_docks` that the
  owner serves (`Relay.Serve`; reply and typed errors back by `NOTIFY`
  plus a 500 ms poll; the caller waits 2 min at most). A request still
  pending when its owner's lease ran out comes back `DOCK_MOVED` and is
  routed again (5 tries, growing pause); one already running is never
  retried (a send may have gone out). Request rows hold the outgoing text
  in clear until answered (minutes at most). The owner
  re-checks the lease under a per-dock mutex and stores the resulting
  status there. Each process renews its leases every TTL/5 (each renew
  bounded by TTL/5); a missed one is re-acquired or dropped and released
  (connection stopped). Fencing: while no renew succeeded for half a
  lease, the process owns nothing (`owns`) and a watchdog (every TTL/10,
  no dock lock) stops every connection, since another process may take
  the docks. Every TTL/3 it claims up to 10 ownerless linked/linking
  docks, restores its linked ones that aren't running (backoff up to
  5 min), marks a linking dock with no pairing anywhere for a minute
  failed (its process died), releases logged-out/failed ones and stops
  connections of docks it doesn't own (claiming is first come, not
  balanced). `App.Close` hands docks over (refuses routed work, waits up
  to 15 s for work in flight, stops each connection under its dock's
  lock, then `ReleaseAll`). e2e: `docks_replicas_e2e_test.go` runs
  several processes over a fake exclusive gateway (`world`, fails if two
  processes connect one dock; it also delivers inbound messages to the
  process running the dock: `Options.Gateways` with `BindReceiver`).
  The WhatsApp pairing code lives sealed in `wa_pairings` (purpose
  `pairing`/dock), so any process shows it; message ids need no session
  (`whatsmeow.GenerateMessageID`). `StreamReplaced` (another connection of
  the device) ends the local session and pauses its restore (30 s,
  doubling while it repeats, up to 10 min). Unlinking a linked dock the
  owner hasn't reconnected yet connects it briefly to log out (the phone
  drops the device); if that fails the keys are deleted anyway.
- GitHub docks (`dockgithub`, migration 00022): a dock is one GitHub App
  made by the manifest flow (`POST /api/v1/docks/{id}/github/manifest` →
  form POST to GitHub → `GET /github/apps/created` trades the code →
  install → `GET /github/apps/installed`), both redirects bound to the
  dock by a sealed state (1 h, kind manifest|install). `github_apps` holds
  the App's private key, webhook and client secret sealed (info `seaport
  github v1`, purpose `github-app\x00<dock>\x00<field>`; counted by
  `bootstrap.SecretKey`), `github_installations` its installations; the
  dock is linked (address = App slug) while one installation is active,
  else logged_out; `installation` webhooks keep both in step. Not
  exclusive: any process takes webhooks and sends. `POST
  /github/webhook/{dock}` checks the HMAC with that dock's secret, then
  forwards only messages that mention `@<slug>` or an agent of the team
  (`dockgithub.Teams` = agent service, bound late), never bots' (no
  loops); thread = conversation `owner/repo#N` (group, addressed), ship
  ids `comment-/review-/review-comment-/issue-/pr-<id>`. `Send` posts an
  issue comment with an installation token (cached until 5 min before
  expiry). Off without a secret key. Agents act as the App through
  `POST /crew/github/token` (crew auth, agent tokens only;
  `Gateway.AgentToken`): a token scoped to one repository, only where the
  App of one of the agent's GitHub docks has an active installation (else
  NotFound); `seaport github-token`, the `gh` shim (seaport binary called
  as `gh`, real gh at `/usr/local/bin/gh` in the base images) and
  `git-credential` (fallback after the machine's repo credentials) ask it
  each time; nothing on disk. Workflows send messages through the public
  `POST /github/actions/{dock}` (`dockgithub/actions.go`, composite action
  `action/action.yml`): bearer = the job's GitHub Actions OIDC token
  (`oidc.go`: RS256 against the issuer's JWKS, `SEAPORT_GITHUB_OIDC_URL`;
  audience = `SEAPORT_PUBLIC_URL`), its repository must be served by an
  active installation of the dock's App; the ship is `@actor` +
  `github:action`, addressed, external id
  `action-<run>-<attempt>-<id|hash>`. Unlink uninstalls every installation
  and deletes the App row (the App itself stays on GitHub).
- Jira docks (`dockjira`, migration 00025): a dock is one Jira Cloud
  service account, linked by `PUT /api/v1/docks/{id}/jira` (`{site, email,
  api_token}`: the site must match `SEAPORT_JIRA_HOSTS`, default
  `*.atlassian.net`, since the credentials are only ever sent there; no
  redirects followed; verified with `GET /rest/api/3/myself` before
  anything is stored). `jira_sites` holds the token and a generated webhook
  secret sealed (info `seaport jira v1`, purpose `jira\x00<dock>\x00<field>`;
  counted by `bootstrap.SecretKey`); the secret is answered only when made
  (first link, `POST …/jira/secret`), never read back; the dock's address is
  the site's host. Not exclusive, stateless, off without a secret key. Public
  `POST /jira/webhook/{dock}` accepts `X-Hub-Signature: sha256=<hmac>` or
  `Authorization: Bearer <secret>` (Automation), both constant time, and
  forwards `comment_created` and `jira:issue_created` only when the text
  mentions the account or `@<agent>` of the team (`dockjira.Teams`, bound
  late), never other apps' comments (no loops); conversation = issue key
  (group, addressed, `Inbound.ChatHandles` key + project), ship ids
  `comment-<id>`/`issue-<id>`. Bodies are ADF (REST) or wiki markup (admin
  webhooks), both normalized to Markdown (`adf.go`). `Send` converts
  Markdown to ADF (goldmark, `md.go`), splits at `MaxComment` and stamps each
  comment with the comment property `seaport` = the message id, so the
  account's own comments come back as `Inbound.Own` (the stamp is the
  ExternalID, else `comment-<id>`). Files are a `Business` refusal. A 401/403
  from Jira makes the dock `logged_out`; unlink deletes the row (nothing is
  revoked in Jira).
- Notion docks (`docknotion`, migration 00054, guide `docs/guides/notion.md`):
  a dock is one internal Notion connection, linked by `PUT
  /api/v1/docks/{id}/notion` (`{token}`, checked with `GET /v1/users/me`,
  which names the bot id and the workspace = the dock's address).
  `notion_workspaces` holds the token and the webhook verification token
  sealed (info `seaport notion v1`, purpose `notion\x00<dock>\x00<field>`;
  counted by `bootstrap.SecretKey`). Relinking the same bot (connection) keeps
  the verification; another one resets it and the remembered rows. The
  verification is two-step on purpose: the subscription's verification POST
  to the public `POST /notion/webhook/{dock}` only *offers* a pending token
  (`OfferVerification`, counted in `verification_offers`; at most
  `VerificationsPerMinute` a dock, then `429`; `409` once verified). The
  pending token is shown in `GET …/notion` only to `docks:write` (it
  becomes the signing key); `offers` > 1 warns that someone else posted
  one. An admin confirms it after Notion accepted it (`POST
  …/notion/verification`, must equal the pending one, so a token that
  replaced it since isn't confirmed by mistake; `DELETE` forgets it for a
  new subscription). Until then every event is `401`. The confirmation is
  only as good as the admin's word that Notion accepted the token. Events need `X-Notion-Signature:
  sha256=<hmac(body, confirmed token)>` (constant time). The webhook only
  says "comment.created": a cheap `screen` (type, workspace, ids, other
  bots dropped: no loops; the dock's bot → `Own`), then the comment is read
  (`GET /v1/comments/{id}`; 403/404 = not shared/no capability → ignored;
  its `created_by` settles `Own`/other-bot again, whatever the event's
  `authors` said, so the dock's own reply never wakes an agent),
  then `forward` (page title bounded by `titleWithin` 5 s, `Receive`), all
  before the answer like Jira's: `200 received` / `recorded` (own) with the
  ship id, so a failure lets Notion deliver it again and a redelivery is
  the same ship (`ExternalID`). Wakes on: a real mention of the dock's bot (dropped
  from the text, `(mentioned you)` when bare), `@<agent>` of the team typed
  as text (`agent.Mentioned` over the non-mention items only, so a person
  named like an agent picked from the menu calls nobody;
  `docknotion.Teams` bound late), or any comment
  in a discussion remembered in `notion_discussions` (recorded once a
  non-held, non-own message is received). Ids are `canonical` (lowercase,
  dashed) in chat ids, external ids and store keys, since events and API
  answers may spell one id both ways. Chat = `<page>/<discussion>`
  (group, addressed, handles chat + page), ship ids `comment-<id>`, sender
  handle the comment's `created_by` (else the event's author; none → dropped,
  never a shared "unknown" handle); text is control-stripped. `Send` splits Markdown into
  comments (`MaxComment` 12000 chars; ≤100 rich-text items of ≤2000 chars,
  counted in UTF-16 units like Notion, cut between runes;
  `richtext.go`: bold/italic/strike/code/https links; headings bold, lists
  `•`, tables as `a | b`) posted with `discussion_id`, each remembered in
  `notion_comments` (7 days) so its webhook maps back to the stored message
  (`ownGrace` 3 s wait for a send still in flight; a later chunk failing
  leaves the earlier ones posted and says so). The client retries
  429/503/529 after `Retry-After`, but a POST not after a 503 (an
  overloaded Notion may have posted it already; a 529 never took it).
  Verification offers are limited with `httpx.NewRateLimitEvery` (one
  every 12 s, burst `VerificationsPerMinute`). Files are a `Business`
  refusal; no `Open` (no destinations). A 401 makes the dock `logged_out`;
  unlink deletes the row (nothing changes in Notion).
  `SEAPORT_NOTION_API_URL` points tests at a fake (`notion_e2e_test.go`).
- Slack docks (`dockslack`, migration 00026): a dock is one Slack app,
  connected two ways. Flow A: `POST /api/v1/docks/{id}/slack/create` trades
  the user's configuration token (used once, never stored) for the app
  (`apps.manifest.create` from `Gateway.manifest`) and answers the OAuth v2
  install URL (`GET` never mints one: `POST …/slack/install`, `docks:write`,
  does, since completing it replaces the bot token; a new `create` over an
  installed app puts the dock back to linking), whose sealed state (1 h,
  kind install; purpose
  `slack-flow-state`) binds the redirect `GET /slack/oauth/callback` to the
  dock; the callback runs `oauth.v2.access` (basic auth = client id/secret).
  Flow B: `POST …/slack/connect` takes the signing secret and `xoxb-` token
  the user pasted and verifies the token with `auth.test`. `slack_apps`
  keeps client secret, signing secret and bot token sealed (info `seaport
  slack v1`, purpose `slack\x00<dock>\x00<field>`; counted by
  `bootstrap.SecretKey`), `slack_threads` the channel threads an agent was
  called into. The dock is linked (address = workspace) while the app is
  installed. Not exclusive: any process takes events and sends. `POST
  /slack/events/{dock}` answers `url_verification` even before an app is
  known, then checks the v0 HMAC (5 min window) with that dock's signing
  secret and answers fast (`accepted`/`ignored`, `route`: no call to Slack):
  only messages that mention the bot or an agent
  of the team (`dockgithub`-style `Teams`, bound late), follow-ups in a
  recorded thread, and DMs (direct, always addressed) are forwarded, never
  bots' (the app's own included: no loops); what is accepted is read
  (users.info/conversations.info, images: `build`) and received in a
  background goroutine with its own 30 s context, and its thread is
  remembered only if customs didn't hold the ship; thread = conversation
  `<channel>/<thread_ts>` (DM: `<channel>`), ship ids `msg-<channel>-<ts>`;
  Slack's retries and the app_mention + message pair of one message are
  one ship by external id. mrkdwn is converted to Markdown, attached files
  (images and documents) are fetched with the bot token within `ship.MaxFile`, only from Slack's
  own https hosts (`*.slack.com`) or the configured API host
  (`client.fileHost`: events are signed with a secret the tenant may know,
  so their URLs are not trusted); the client follows no redirects off those hosts. `Send` posts a
  `markdown` block (≤ 12 000 characters, longer replies split) with the
  text as fallback; files go through `files.getUploadURLExternal`/
  `completeUploadExternal`; Slack refusals (`ok:false`) are typed errors.
  An accepted message gets a 👀 reaction from a background goroutine.
  Unlink calls `apps.uninstall` (best effort, only for apps Seaport
  created) and deletes the rows. Off without a secret key.
- Webhook docks (`dockwebhook`, migration 00030): a dock is one generic
  JSON endpoint, linked at once (`Link` creates the `webhook_docks` row and
  its secret; `Unlink` deletes it, so the dock is logged_out and the URL
  404s; `Relink` makes a new secret). `webhook_docks` holds the secret
  sealed (info `seaport webhook v1`, purpose `webhook\x00<dock>\x00secret`;
  counted by `bootstrap.SecretKey`) and the template (jsonb, plain: no
  secrets). The secret is answered only when made
  (`POST …/webhook/secret`), never read back. The channel never replies
  (`Channel.Replies()` false), so every delivery marks its door read-only
  and `Send` is a `Business` refusal; the agent answers on a linked door.
  Not exclusive, stateless, off without a secret key. Public `POST
  /hooks/{dock}` (default 1 MiB body tier) takes the secret as bearer,
  `X-Seaport-Token`, `X-Seaport-Signature: sha256=<hmac>` or `?token=`
  (all checked in constant time; a wrong one and an unknown dock are the
  same 404), a JSON object or an array of up to `MaxEvents` (non-JSON →
  415; at most `PerMinute` calls a minute per dock, `httpx.RateLimit.Take`,
  429; each event has its own 10 s context, earlier ones stay stored and a
  retry ignores them), renders each through the dock's `Template` (Go `text/template` over
  the body: `chat_id`, `chat_title`, `external_id`, `sender_id`,
  `sender_name`, `text`, `tags`, `agent`; helpers `json join lower trunc
  default`; `.seaport.headers` carries only safe headers, `.seaport.raw` the
  body; the default external id is the body hash + UTC minute) and `Receive`s inline
  (group, addressed, `ChatHandles` = chat + tags, `SenderHandles` = sender +
  `webhook:<first part of the dock id>`), answering `202
  {"accepted","ignored"}`. A field that fails to run takes its default (a
  message is never dropped for its template; the failure is logged at most
  once a minute per dock); saving a template checks it compiles and
  `check` (template.go) refuses what could burn time or memory (printf and
  kin, `call`, `{{template}}`, `{{range}}` over anything but a field,
  nested or over `MaxRanges`), and each field runs with a capped output
  (`MaxOutput`) and a time budget (`fieldBudget`; the writer fails past the
  deadline).
- Datadog docks (`dockdatadog`, migration 00035): a dock is one endpoint for
  Datadog's Webhooks integration, linked at once like webhook docks
  (`Link` creates the `datadog_docks` row and its secret; `Unlink` deletes
  it; `Relink` makes a new secret). `datadog_docks` holds the secret sealed
  (info `seaport datadog v1`, purpose `datadog\x00<dock>\x00secret`;
  counted by `bootstrap.SecretKey`). Its mirror is the generic dock mirror
  (below; migration 00053 moved it off `datadog_docks`; `PUT /docks/{id}/datadog`
  calls `dock.Commands.SetMirror`). The
  channel never replies; no outbound (`Send`/`Open` are `Business`). Not
  exclusive, stateless, off without a secret key. Public `POST
  /datadog/webhook/{dock}` (default 1 MiB tier, `MaxBody`) takes the
  secret as `X-Seaport-Token` or bearer (constant time; wrong = unknown
  dock = 404; `PerMinute` per dock, 429), one JSON object = the payload the
  dock shows (`PayloadTemplate`: Datadog's `$ALERT_ID`, `$ALERT_TRANSITION`,
  `$ALERT_SCOPE`, `$TAGS`…; unfilled `$VARS` read as absent; `alert_id`
  required, else 400). `Render` makes the message: chat
  `monitor/<id>/<scope|*>` (group, addressed), handles `monitor:<id>`,
  `scope:<scope>`, `tag:<k>:<v>` (first `MaxTags`), sender
  `system:datadog`, external id `event-<id>` (else monitor + scope +
  transition + UTC minute), text = bold transition, title, status, scope,
  priority, tags, message, link (https only). The webhook answers
  `mirrored` from `Ship.Mirrored` (this alert opened the dock's mirror).
- Email docks (`dockemail`, migration 00032): a dock is one mailbox read
  over IMAP and answered over SMTP, linked by `PUT /api/v1/docks/{id}/email`
  (`seaport dock email`, the web's "Correo" card). The handler checks the
  login on both servers and the folder (45 s) *before* storing anything
  (`Config.Check`; failures are `Business` 422), then `store.Save` and
  `Relink` unless linked. `email_accounts` holds the password sealed (info
  `seaport email v1`, purpose `email\x00<dock>\x00password`; counted by
  `bootstrap.SecretKey`) and the cursor (UIDVALIDITY + last UID); a new
  link starts at the folder's end (no backlog), a re-link keeps the cursor,
  a UIDVALIDITY change restarts at the end. Exclusive like WhatsApp: the
  `dock_owners` holder runs one session (read-only `SELECT`, IDLE when
  advertised else poll `Config.Poll` 60 s, backoff 1 s → 5 min, state in
  `connected`/`last_error`; `Recheck` notices a changed `updated_at` and
  reconnects). A refused login (IMAP or SMTP 530/534/535/538) makes the dock
  `logged_out`; IMAP only for the `AUTHENTICATIONFAILED`/`AUTHORIZATIONFAILED`
  codes (`loginError.permanent`), any other `NO` is retried; IDLE is
  re-issued every 20 min (`idleRefresh`). Only TLS or STARTTLS is accepted,
  never plaintext, with verified certificates; `dialer.Control` refuses
  non-public addresses at connect time (not by name, so DNS rebinding
  doesn't help; NAT64 and 6to4 forms included) unless
  `SEAPORT_EMAIL_PRIVATE`; server names must match `SEAPORT_EMAIL_HOSTS`
  (globs, default `*`, like `JiraHosts`), checked in `Endpoint.validate`
  and before every connect (`hostAllowed`, `errHost`). Trust (`mime.go`
  `authOf`, `session.skip`): the sender is vouched for only by the first
  `Authentication-Results` header of the mailbox's server (DMARC pass, or
  DKIM/SPF pass aligned with `From`); a failure is skipped, an absent header
  is skipped unless `SEAPORT_EMAIL_REQUIRE_AUTH=false` (`Config.AllowUnverified`,
  global, not per dock), then the text gets a "sender not verified" note.
  A thread is a conversation (`email_threads`; group when more than one other
  person, `Addressed` only when the mailbox is in To): found by
  `In-Reply-To`/`References` through `email_messages` (message id → chat,
  sent ids included), else by subject key within 14 days, else new (chat id
  = Message-ID, hashed when long); either match counts only when the sender
  is already in `email_threads.participants` (headers are the sender's say-so;
  otherwise a new thread and customs decide). Handles (≤ `MaxHandles`, the
  sender first) are the sender, `@domain` and the thread's earlier
  participants, never this message's To/Cc. Participants (= reply
  recipients, ≤ `MaxParticipants` 10) start with the sender (Reply-To only
  on the same domain) and grow with To/Cc only from messages customs let in
  (`session.extras`, skipped when the ship is held). A message failing
  `maxAttempts` (3) times is logged and skipped. The folder is read-only
  (no `\Seen`) and replies are not APPENDed to Sent. `store.SetCursor` is
  guarded by the account's `updated_at` (`ErrStaleAccount`), so a session
  of an older link can't move a relinked cursor. Quoted history is stripped,
  HTML falls back to text (comments and `display:none`/zero-size blocks
  dropped), images become `ship.Media`, other attachments a note, mail over
  30 MiB only its headers; automatic mail, the mailbox's own mail and
  `mailer-daemon` are skipped. `Send` replies to the participants (a refused
  RCPT is skipped; fails only when none is accepted) with `Re:`, threading
  headers, `Auto-Submitted: auto-generated` and a Seaport `Message-ID` on the
  mailbox's domain (`NewMessageID`, no connection), stored before sending
  like every channel. `Check` errors reach the form generic (`refused`; the
  remote text is logged). SMTP is a small stdlib client (`smtp.go`:
  PLAIN/LOGIN). Unlink deletes the account, threads and message ids. e2e:
  `email_e2e_test.go` over `dockemail/emailtest` (fake IMAP via go-imap's
  `imapmemserver` + fake SMTP, TLS or STARTTLS; `Raw` carries an
  `Authentication-Results` pass, `Raw0` none).
- Unlinking a WhatsApp dock logs the device out and deletes its keys;
  deleting a dock cascades to conversations, ships and customs (FKs).
- WhatsApp store (`dockwa/store*.go`, migration 00008): Seaport's own
  implementation of whatsmeow's store interfaces in the `wa_*` tables, one
  device per dock (rows keyed by `dock_id`, cascade from `docks`; the
  phone↔LID map is per dock too, so organizations share nothing). Every
  secret (private keys, signal sessions, sender keys, app-state keys,
  message secrets, privacy tokens, NCT salt, buffered plaintexts) is
  sealed (`internal/seal`, info `seaport whatsapp v1`) with a purpose naming
  table, dock and row, so a value copied to another row doesn't open.
  whatsmeow's `sqlstore` keeps keys in clear and is banned outside tests
  (`forbiddenEverywhere`); `store_test.go` runs one script against both and
  requires identical answers. Migration 00012 dropped whatsmeow's own
  `whatsmeow_*` tables (clear text, before 00008; the release before it
  copied their devices in at start); it refuses while a linked dock's
  device is only there (`TestMigrationDropsTheOldStore`, via
  `bootstrap.MigrateTo`). A dock's `address` is its device JID.
- WhatsApp seen (`dockwa/settings.go`, `http.go`, migration 00047,
  `whatsapp_docks`; no row = `dockwa.DefaultSettings`, both off): per dock
  the owner may have the gateway react to a message with an emoji
  (`ValidEmoji`, default 👀) and/or send its read receipt, once the message
  is queued for an agent (`marks`: `Receive` answered created and queued,
  not the self chat), as GitHub and Slack react 👀. Held messages are never
  marked. `Gateway.seen` reads the settings in the event handler and does
  the sends in a goroutine tracked by the gateway (`seenTimeout`, cancelled
  and awaited by `Close`); the reaction takes a send turn only within
  `reactionWait` (`session.paceWithin`), else it is skipped, so replies are
  never pushed back; failures are logged. Routes `GET|PUT /api/v1/docks/{id}/whatsapp` (served
  by `dockwa`, mounted by `dockmodule` even without the gateway; 422 on
  another channel; PUT = `SettingsPatch`), `seaport dock whatsapp`, the
  web's **Visto por el agente** card.
- `SEAPORT_SECRET_KEY` (required in iam mode) else `SEAPORT_SECRET_KEY_FILE`,
  generated on first start (`bootstrap.SecretKey`: temp file 0600, fsync,
  link into place) — never while `wa_devices`, `agent_secrets`,
  `ship_attachments`, `hosting_homes`, `github_apps`, `jira_sites`, `slack_apps` , `webhook_docks`, `email_accounts`, `datadog_docks` or `notion_workspaces` has rows (a new key can't open them: start refuses). `dockwa.Open` opens one device first (`CheckKey`),
  so a changed key stops the start instead of failing every dock.
  `internal/seal` derives the WhatsApp key by HKDF (info
  `seaport whatsapp v1`); the auth sealer's legacy derivation differs, so
  the two never share a key.
