# CLI

Every command and flag of the seaport binary: serving the port, administering it from a terminal, and connecting an agent.

`seaport` is one binary. `seaport help`, `-h` or `--help` prints the command list; commands that take flags print theirs with `-h`. Flags use Go's style: a single dash (`-name N`), and they come **after** the positional arguments of a command (`seaport dock rename <id> <name>`, `seaport crew tokens create ci -agent ci`).

## Environment

| Variable | Used by | Meaning |
| :--- | :--- | :--- |
| `SEAPORT_URL` | admin commands, `connect` | Where the port is. Default `http://127.0.0.1:8740`. |
| `SEAPORT_ADMIN_TOKEN` | admin commands | Bearer token. The admin token in `token` mode, an IAMKit organization API key (`ik_key_…`) in `iam` mode. Not needed against a `none` port; without it a port that requires one answers 401. |
| `SEAPORT_CREW_TOKEN` | `connect` | The agent's crew token (`-token`). |
| `SEAPORT_AGENT` | `connect` | The agent to work as (`-agent`). |

`seaport serve` reads its own variables: see [Configuration](configuration.md). Admin commands are thin clients of the [HTTP API](http-api.md): each call times out after 30 seconds and answers are limited to 32 MiB. Errors print as `seaport: <message>` with exit code 1.

An `<agent>` argument takes the agent's id or its name (a leading `@` is allowed). Dock, conversation, rule and token arguments are ids (as shown by the matching `list`).

## Server

| Command | What it does |
| :--- | :--- |
| `seaport serve` | Runs the port. Configured by the environment only. Stops cleanly on `SIGINT`/`SIGTERM`. |
| `seaport healthcheck` | Exits 0 if the local port answers `GET /healthz` with 200 within 3 seconds. Asks `SEAPORT_ADDR` (default `127.0.0.1:8740`; a wildcard host becomes `127.0.0.1`). It is the image's health check, since the image has no `curl`. |
| `seaport version` | Prints the version. |

## Docks

| Command | What it does |
| :--- | :--- |
| `seaport dock add whatsapp [-name N]` | Creates a WhatsApp dock and shows its QR code in the terminal until you scan it (waits up to 3 minutes; the code refreshes about every 20 s). `-name` defaults to the channel name. |
| `seaport dock add api [-name N]` | Creates an `api` dock, fed through the [HTTP API](../guides/api-docks.md). |
| `seaport dock add github [-name N]` | Creates a `github` dock and prints its page in the web app, where you create and install its [GitHub App](../guides/github.md). |
| `seaport dock add webhook [-name N]` | Creates a `webhook` dock, linked at once: an endpoint any system POSTs JSON to. It only triggers (no replies). See [Webhooks](../guides/webhooks.md). |
| `seaport dock add datadog [-name N]` | Creates a `datadog` dock, linked at once: an endpoint for Datadog's Webhooks integration. It only triggers (no replies); a [mirror](../guides/mirrors.md) shows the alerts elsewhere. See [Datadog](../guides/datadog.md). |
| `seaport dock datadog <dock-id> [-mirror <dock-id>:<destination> \| -no-mirror] [-rotate]` | Shows the dock's URL, mirror and the payload to paste in Datadog. `-mirror` names the destination where each new alert thread is opened and `-no-mirror` clears it (the same mirror as `seaport dock mirror`); `-rotate` makes a new secret (the old one stops working) and prints it once. |
| `seaport dock mirror <dock-id> [<dock-id>:<destination> \| off]` | Shows a dock's [mirror](../guides/mirrors.md), sets it to a destination of another dock that replies, or clears it (`off`). Only a dock that doesn't reply can have one (`422` otherwise). |
| `seaport dock webhook <dock-id> [-template file.json [-sample body.json]] [-rotate]` | Shows the dock's URL and template. `-template` saves a template (with `-sample`, prints how that body would render); `-rotate` makes a new secret (the old one stops working) and prints it once. |
| `seaport dock add jira [-name N]` | Creates a `jira` dock and prints its page in the web app, where you enter the site, the service account's email and its API token (see [Jira](../guides/jira.md)). |
| `seaport dock add notion [-name N]` | Creates a `notion` dock and prints its page in the web app, where you paste the connection's token and confirm the webhook's verification token (see [Notion](../guides/notion.md)). |
| `seaport dock add email [-name N]` | Creates an `email` dock and prints how to connect its mailbox (see [Email](../guides/email.md)). |
| `seaport dock email <dock-id> -address A (-provider gmail\|outlook\|icloud \| -imap H[:P] -smtp H[:P]) [-username U] [-folder F] [-display-name N]` | Connects an email dock: checks the login on both servers, then stores the sealed password and links the dock. The password is read from the terminal (hidden) or stdin. A host without a port uses implicit TLS (993, 465); ports 143 and 587 use STARTTLS. `-username` defaults to the address, `-folder` to `INBOX`. Running it again changes the credentials and keeps the position in the folder. |
| `seaport dock add slack [-name N]` | Creates a `slack` dock and prints its page in the web app, where you create or paste its [Slack app](../guides/slack.md). |
| `seaport dock list` | Table of docks: ID, channel, name, status, address (up to 100). |
| `seaport dock relink <dock-id>` | Pairs a WhatsApp dock again (shows the QR code). The other channels are reconnected from the dock's page in the web app. |
| `seaport dock rename <dock-id> <name>` | Renames it; the rest of the arguments make the name. |
| `seaport dock replies <dock-id> on\|off` | Whether the crew may answer on it. `off` makes the dock a [trigger](../guides/linked-conversations.md#docks-that-only-trigger): its messages still wake the agent, nothing is posted there. `dock list` shows it in the `REPLIES` column. |
| `seaport dock tools <dock-id> [history\|conversations\|attachments on\|off ...]` | Shows the dock's [agent tools](../guides/agents-and-routing.md#what-agents-may-read), or switches the ones named (e.g. `history off attachments off`) and shows the result. They bind agents only. |
| `seaport dock whatsapp <dock-id> [react on\|off] [emoji <emoji>] [read on\|off]` | Shows what a WhatsApp dock does to a message once an agent has it, or changes the settings named (e.g. `react on emoji ✅ read on`) and shows the result. Both are off by default; the emoji is `👀`. See [Seen by the agent](../guides/whatsapp.md#seen-by-the-agent). |
| `seaport dock destinations <dock-id>` | Lists the dock's [destinations](../guides/destinations.md): name, channel, target, title. |
| `seaport dock destination set <dock-id> <name> <target> [-title T]` | Creates or updates a destination: a Slack channel id, a WhatsApp `+number` or group JID, an `api` chat id. |
| `seaport dock destination rm <dock-id> <name>` | Removes it (alias `remove`); conversations opened there stay. |
| `seaport dock open <dock-id> <name> [-thread-of CONV] <text>` | Opens (or continues) the conversation at a destination with `text`; `-thread-of` links it to that conversation's thread. Prints the conversation and ship ids. |
| `seaport dock unlink <dock-id>` | Disconnects the channel; history stays. WhatsApp: logs the device out (`relink` pairs it again). GitHub: uninstalls the App's installations and deletes the App's record (the App itself stays on GitHub). Jira: deletes the stored credentials (nothing is revoked in Jira). Slack: uninstalls an app Seaport created, best effort, and deletes the stored credentials. Webhook: deletes the secret and template (the URL answers `404`). Datadog: deletes the secret and mirror (the URL answers `404`). Email: deletes the stored password, thread records and folder position (nothing is deleted from the mailbox). |
| `seaport dock delete <dock-id> -yes` | Unlinks and deletes the dock with all its conversations and ships. `-yes` must be the second argument. |

See [WhatsApp](../guides/whatsapp.md).

## Conversations and customs

| Command | What it does |
| :--- | :--- |
| `seaport conversations [-allowed\|-pending\|-denied]` | Table of conversations (alias `convs`; up to 100): ID, status, access, kind, title, handles. One status flag filters (if you give several, the first of allowed, pending, denied wins). |
| `seaport allow <conversation-id>` | Owner override: always let the agent receive and answer this chat. |
| `seaport deny <conversation-id>` | Owner override: never. |
| `seaport auto <conversation-id>` | Remove the override: the dock's rules decide again. |
| `seaport mode <conversation-id> mentions\|all\|default` | A group's mode: wake the agent on mentions only, on everything, or follow the dock's `groups` setting. |
| `seaport customs [-dock ID]` | Shows the dock's policy and rules. `-dock` is optional when you have one dock. |
| `seaport customs [-dock ID] default ask\|allow\|deny` | What to do with chats no rule covers (`ask` holds them until you allow). `allow` prints a warning: every chat that writes to the dock wakes the agent. |
| `seaport customs [-dock ID] groups mentions\|all` | Which messages of allowed groups wake the agent. |
| `seaport customs [-dock ID] allow <pattern>` | Adds an allow rule. |
| `seaport customs [-dock ID] deny <pattern>` | Adds a deny rule (deny wins over allow). |
| `seaport customs rm <rule-id>` | Removes a rule. |
| `seaport history <conversation-id> [-limit N] [-thread]` | The last `N` messages (default 20), oldest first: time, status, sender, text. `-thread` reads every conversation linked with it, each line naming its conversation. |
| `seaport thread <conversation-id>` | The conversations [linked](../guides/linked-conversations.md) with it (its thread). |
| `seaport thread link <conversation-id> <conversation-id>` | Links two conversations: their threads merge (at most 16). |
| `seaport thread unlink <conversation-id>` | Takes a conversation out of its thread. |
| `seaport send <conversation-id> <text>` | Sends a reply as the port (the rest of the arguments make the text). Subject to the [outbound limits](configuration.md#outbound-limits). |

Patterns match the handles the channel reports: phone numbers (`34600000001`, `+34*`), WhatsApp ids (`…@lid`, `…@g.us`), Slack channel and user ids (`C0123ABCD`, `U0123ABCD`), GitHub threads and authors (`owner/repo#12`, `@login`), Jira issue keys and projects (`PROJ-123`, `PROJ`), email addresses (`ana@example.com`, `*@example.com`), the `chat_handles` of an `api` dock, and `*`. See [Customs](../guides/customs.md#rules).

## Agents

| Command | What it does |
| :--- | :--- |
| `seaport agents [list]` | Table of agents: ID, name, profile version, docks (the default one marked), description. Alias: `seaport agent`. |
| `seaport agents add <name> [-description D]` | Creates an agent. Its name is its `@mention` handle. |
| `seaport agents clone <agent> <name> [-secrets] [-description D]` | Creates `<name>` as a copy of the agent's current [config](agent-config.md) (profile, harness, machine) as its version 1; a hosted agent's clone is hosted with the same slots, stopped. `-secrets` also copies the agent's secrets (resealed for the clone, never shown); without it the clone has none and whatever its config names fails, naming the secret, until you set it. Docks, vault grants, tokens, takeovers and usage are not copied. |
| `seaport agents edit <agent> [-name N] [-description D]` | Changes the flags you give; at least one is required. |
| `seaport agents assign <agent> <dock-id> [-default]` | Puts the agent on a dock's team. `-default` makes it the one that takes messages that call nobody. |
| `seaport agents unassign <agent> <dock-id>` | Takes it off the team; what waited for it there is held. |
| `seaport agents delete <agent> -yes` | Deletes the agent: revokes its tokens, disconnects it, holds what waits for it. |

See [Agents and routing](../guides/agents-and-routing.md).

### Config

The config is the agent's whole configuration in one versioned document: its harness, its profile and, for a hosted agent, its machine. See [Agent config](agent-config.md).

| Command | What it does |
| :--- | :--- |
| `seaport agents config [show] <agent> [-version N]` | Prints the current config as YAML, or a past `-version`, in the format `apply` reads. An agent with no config yet prints a hint. |
| `seaport agents config versions <agent>` | Table of versions: number (current marked), author, time. |
| `seaport agents config apply <agent> -f FILE` | Saves the file as the agent's new config (an unchanged file makes no version). `FILE` is YAML or JSON (`-` = stdin), read strictly: an unknown key is an error. It replaces the whole config, so start from `show`. A `machine.home` that is a directory (relative to the file) is uploaded first. |

### Profiles

The profile is what the agent's harness is told and given: see [Agent profile](agent-profile.md). `profile set` keeps the agent's harness and machine as they are; `config apply` edits them.

| Command | What it does |
| :--- | :--- |
| `seaport agents profile [show] <agent> [-version N] [-json]` | Shows the current profile, or a past `-version`. `-json` prints it in the format `set -f` reads. |
| `seaport agents profile versions <agent>` | Table of versions: number (current marked), author, time. |
| `seaport agents profile set <agent> [flags]` | Saves a new config version. Starts from the current profile, applies the flags in the order below, and refuses a stale base. At least one flag is required. |

Flags of `profile set`:

| Flag | Meaning |
| :--- | :--- |
| `-f FILE` | Replace the whole profile from a JSON file (`-` = stdin), in the format of `show -json`. Unknown keys are an error. |
| `-instructions-file FILE` | Instructions from a file (for example `AGENTS.md`; `-` = stdin). |
| `-skills-dir DIR` | Replace the skills with `DIR/*/SKILL.md`. |
| `-skill SKILL.md` | Add or replace one skill from a file; repeatable. |
| `-rm-skill NAME` | Remove a skill by name; repeatable. Errors if the agent has no such skill. |
| `-approve allow\|reject\|connector` | Answer to the harness's permission requests; `connector` leaves it to the connector's `-approve`. |
| `-model M` | Model, among the harness's options; `none` clears it. |
| `-effort E` | Reasoning effort, among the harness's options; `none` clears it. |
| `-browser on\|off` | Whether the agent uses its machine's [managed browser](../guides/hosting/browser.md). |
| `-browser-assist none\|conversation\|NAME` | Whom Seaport tells when the agent asks for a browser takeover: nobody, the conversation it is working, or a destination `NAME` of one of its docks. |
| `-browser-link none\|direct\|always` | A one-time link to the agent's browser in the takeover's notice: none, in one-to-one chats only, or in groups too. Needs `-browser-assist`. |
| `-alarms on\|off` | Whether the agent may set [alarms](../guides/alarms.md) for itself (`set_alarm`). Off by default. |
| `-package-requests none\|platform\|conversation\|auto` | Whether a hosted agent may [ask for packages](../guides/hosting/package-requests.md), and where a person approves: in the web app, or in the same chat too. `auto` installs them with no approval. |
| `-browser-detect on\|off` | Whether the connector detects sign-in, captcha and 2FA pages in the browser and asks the takeover itself. |
| `-browser-ignore HOSTS` | Comma-separated sites (and their subdomains) the detector leaves alone; `none` clears the list. |

A `SKILL.md` has front matter with `name` (default: its directory's name) and a required one-line `description` (when to use the skill), then the instructions. MCP servers are edited with `-f` only.

### Secrets

| Command | What it does |
| :--- | :--- |
| `seaport agents secrets [list] <agent>` | Table of secret names, whether each is given as an environment variable, and update time. Values are never shown. |
| `seaport agents secrets set <agent> NAME [-env]` | Saves a secret. The value comes from a hidden terminal prompt or from stdin (one trailing newline dropped), never from the command line. MCP headers and the machine's model keys and repo credentials use it as `${NAME}`. `-env` also gives it to the harness as an environment variable: hosted slots always get it; `seaport connect` only with `-env`. |
| `seaport agents secrets rm <agent> NAME` | Deletes it. A secret an MCP header, or the machine's model key or repo credential, still names can't be deleted. |

### Hosting

These commands need `SEAPORT_RUNTIME=docker` on the port for anything that builds or runs. See [Hosted agents](../guides/hosting/hosted-agents.md).

| Command | What it does |
| :--- | :--- |
| `seaport agents build <agent> [-force] [-wait=false]` | Builds the image of the agent's machine and follows the log until it ends; a failed build is an error. Builds are keyed by content, so an agent whose machine builds the same image as another's, or whose config changed only its instructions, builds nothing. `-force` builds again even if built (pulls the base anew). `-wait=false` returns once the build starts. |
| `seaport agents host <agent> [-slots N]` | Runs the agent on the port, on its config's machine (the config needs a harness and a machine). `-slots` is the number of instances (default 1; each keeps its own sessions and workspace). Refused while the agent has live crew tokens. |
| `seaport agents unhost <agent>` | Stops hosting it (running slots must be stopped first). |
| `seaport agents autoscale <agent> on\|off` | With it on, another of the agent's slots starts when a conversation has waited a minute with every running slot full (up to its slot count), and an extra slot idle for 5 minutes stops. A slot that signs in to a subscription starts only once it has been signed in. |
| `seaport agents alerts <agent> [<dock-id>:<destination> [-wait 10m] \| off]` | Where the hosted agent's alerts go: a destination of a WhatsApp, Slack or api dock (`seaport dock destinations <dock-id>`). The port posts there when a slot fails, the agent's image fails or builds for 45 minutes, or a conversation waits `-wait` (default 10m), and again when it clears. With no destination, shows where they go and why the last notice failed, if it did. |
| `seaport agents slots [<agent>]` | Table of hosted slots: slot, config version, state, detail. |
| `seaport agents start <agent>[-<n>]` | Starts a slot (1 by default). New work also wakes a stopped agent. |
| `seaport agents stop <agent>[-<n>]` | Stops a slot. |
| `seaport agents logs <agent>[-<n>] [-lines N]` | The tail of a running slot's output; `-lines` defaults to 300, at most 2000. |
| `seaport agents usage <agent> [-days N]` | Model tokens and web search/fetch calls the agent used through the port's gateway, by day and model; `-days` defaults to 30. |
| `seaport agents egress <agent>` | Hosts the egress proxy refused its slots. |
| `seaport agents login <agent>[-<n>]` | Signs a running Claude Code or rness slot in to a Claude subscription: prints a URL, reads the code you paste, waits for the result. Experimental; see [Claude subscriptions](../guides/hosting/claude-subscriptions.md). |
| `seaport agents account <agent>[-<n>]` | How a running slot's harness is signed in. |

`<agent>-<n>` names slot `n` of an agent; an agent whose own name looks like that wins.

### Harness homes

A harness home is an uploaded `~/.claude` or `~/.rness` baked into the agent's image. See [Harness homes](../guides/hosting/harness-homes.md).

| Command | What it does |
| :--- | :--- |
| `seaport agents home push <agent> [dir] [-dry-run]` | Packs the harness's config files from `dir` (default `~/.claude` or `~/.rness`, by the agent's harness), checks them with the server's own rules, uploads them and saves a config version whose machine names the home. What isn't config (sessions, sign-in, memory…) is left out and listed. `-dry-run` lists what would be uploaded and uploads nothing. |
| `seaport agents home show <agent>` | The files of its home: path, size, executable mark. |
| `seaport agents home pull <agent> <dir>` | Downloads the home into a new or empty directory. |

## Crew tokens

| Command | What it does |
| :--- | :--- |
| `seaport crew` | Connected agents and what they are working on: session, agent, connection name, concurrency, steer, since, remote address, and each delivery in flight. |
| `seaport crew tokens [list]` | Table of your organization's agent tokens: ID, agent, name, first characters of the token, created, expires, last used. |
| `seaport crew tokens create <name> -agent <agent> [-expires D]` | Creates a token for one agent (`-agent` is required). `-expires` is a Go duration such as `720h` (default: never). The token goes to stdout, **once**; the note goes to stderr. |
| `seaport crew tokens revoke <token-id>` | Revokes it and disconnects its agents. |

## Schedules

Prompts the port posts into a conversation on a cron timetable, or once at a set time. See [Schedules](../guides/schedules.md) and [Agent alarms](../guides/alarms.md).

| Command | What it does |
| :--- | :--- |
| `seaport schedules [list [<conversation-id>] [-done]]` | Table of schedules (alias `schedule`, `cron`): ID, name, when (the cron, `once`, or `alarm` for one an agent set), zone, on, next, last, conversation. `-done` also lists the one-shots that already ran (kept 7 days). |
| `seaport schedules add <conversation-id> <name> (-cron "…" \| -at TIME) -text "…" [-timezone Z] [-agent A] [-disabled]` | Creates one. `-at` is an RFC 3339 time with offset (a one-shot, at least 30 seconds ahead) instead of `-cron`. `-timezone` is an IANA name (default `UTC`); `-agent` names the agent to call. Prints the next three times. |
| `seaport schedules edit <id> [-name N] [-cron C \| -at T] [-timezone Z] [-text T] [-agent A\|none]` | Changes the fields given; `-agent none` clears the agent. `-at` moves a one-shot (and arms it again when it ran); a one-shot and a recurring schedule can't be converted into each other. |
| `seaport schedules enable <id>` / `seaport schedules disable <id>` | Switches it on or off. |
| `seaport schedules run <id>` | Posts its message now, through the same path as the runner (its next time doesn't change). |
| `seaport schedules preview "<cron>" [-timezone Z]` | The next three times an expression runs, saving nothing. |
| `seaport schedules delete <id> -yes` | Deletes it. |

## Vaults

The organization's shared memory: markdown entries agents read and write. See [Vaults](../guides/vaults.md). `<vault>` is a vault's name or id; `<name>` is an entry's name (1 to 64 lowercase letters, digits, `-` or `_`).

| Command | What it does |
| :--- | :--- |
| `seaport vault [list]` | Table of vaults (alias `vaults`): ID, name, entries, title. |
| `seaport vault create <name> [-title T] [-description D]` | Creates one. The description is what agents read to know when to use it. |
| `seaport vault show <vault>` | Its details and who it is granted to: agents and docks, each with the mode. |
| `seaport vault update <vault> [-title T] [-description D]` | Changes only the fields given. |
| `seaport vault delete <vault> -yes` | Deletes the vault with its entries and versions, and every grant. |
| `seaport vault grant <vault> (-agent <agent>\|-dock <dock-id>) -mode read\|write` | Grants it to an agent (seen everywhere) or a dock (seen while an agent works a conversation of it). Granting again changes the mode. |
| `seaport vault revoke <vault> (-agent <agent>\|-dock <dock-id>)` | Takes the grant away. |
| `seaport vault entries <vault> [-q words]` | Lists the entries (name, version, updated, who wrote it, first line), or with `-q` searches them and shows snippets. |
| `seaport vault get <vault> <name>` | Prints the entry's text. |
| `seaport vault put <vault> <name> (-file F.md\|"text")` | Creates the entry, or saves a new version of an existing one (it reads the current version first and sends it as `base`). `-file -` reads stdin. |
| `seaport vault rm <vault> <name>` | Deletes the entry (its versions stay until the vault is deleted). |
| `seaport vault versions <vault> <name>` | Every version: number, when, who, size, first line. |
| `seaport vault revert <vault> <name> <version>` | Saves an old version's text as a new version. |
| `seaport vault pull <vault> <dir>` | Writes one `<name>.md` per entry into `<dir>` (created if missing), overwriting. |
| `seaport vault push <vault> <dir> [-prune]` | Creates and updates entries from the `<name>.md` files whose text differs, with `base`; files that aren't valid entry names are listed and skipped. `-prune` deletes entries with no file. Prints what it created, updated, deleted and left unchanged; exits non-zero if any entry failed (a conflict with a save made meanwhile, a secret in the text). |

## connect

`seaport connect [flags] -- <agent command>` runs an agent harness on your machine, attached to a port. It dials out (no public address needed), speaks the [crew protocol](crew-protocol.md), starts `<agent command>` as an ACP agent in `-cwd`, and gives it the port's [MCP tools](mcp-tools.md). Example: `seaport connect -- rness --acp`. See [Connector](../guides/connector.md).

| Flag | Default | Meaning |
| :--- | :--- | :--- |
| `-server URL` | `$SEAPORT_URL`, else `http://127.0.0.1:8740` | The port. |
| `-token TOKEN` | `$SEAPORT_CREW_TOKEN` | Crew token. It belongs to one agent and names it. Not needed against a `SEAPORT_AUTH=none` port. |
| `-agent NAME` | `$SEAPORT_AGENT` | The agent to work as. Optional with a crew token (a given name must match the token's agent); required against a `none` port. |
| `-name LABEL` | the command's base name | Label of this connection shown by the port. |
| `-concurrency N` | `2` | Conversations worked at once. |
| `-auto-reply` | off | Send the agent's final text as the reply, for agents that can't use MCP. |
| `-approve reject\|allow` | the agent profile's, else `reject` | Answer to the agent's permission requests. |
| `-deliver steer\|queue` | `steer` | Messages that arrive mid-turn: `steer` puts them into the running turn when the agent supports it, `queue` waits for the next turn. |
| `-cwd DIR` | the current directory | The agent's working directory. |
| `-env` | off | Give the harness the agent's `env` secrets as environment variables. Off, they stay on the port (the machine's environment is yours to set); a hosted slot always gets them. |
| `-v` | off | Debug logs. |

The connector keeps its sessions in `sessions.json` under `<user config dir>/seaport/`, so conversations resume after a restart. A command is required after `--`; an invalid `-deliver` or `-approve` is refused before connecting.

## github-token

`seaport github-token [owner/repo]` prints a token of the [GitHub App](../guides/github.md#act-on-github-as-the-app) of one of the agent's GitHub docks, limited to that repository and valid for up to an hour. Without an argument it uses the `origin` remote of the current directory. It needs `SEAPORT_URL` and `SEAPORT_CREW_TOKEN` (the agent's own token); a repository the App isn't installed on is an error. Example: `GH_TOKEN=$(seaport github-token acme/web) gh pr view 12 -R acme/web`.


## reply

`seaport reply <conversation-id> [-file PATH]... [text]` sends a reply as the agent, with files from disk: a QA report, screenshots, a log. It is the MCP `reply` tool for files a model shouldn't write out as base64. It needs `SEAPORT_URL` and `SEAPORT_CREW_TOKEN` (the agent's own token; the connector passes both to the agent it runs). It prints the message id and its status. Limits: 10 files, 10 MiB each, 25 MiB together. See [Files agents send](../guides/messages-and-images.md#files-agents-send).

```bash
seaport reply 0193… -file qa-report.md -file checkout.png "QA done: 2 issues"
```

## ask and approval

`seaport ask <conversation-id> -option TEXT -option TEXT... [-wait SECONDS] [--] <question>` asks people to choose before the agent acts: the CLI form of the MCP [`ask_approval`](mcp-tools.md#ask_approval) tool, with the same rules ([Approvals](../guides/approvals.md)). It needs `SEAPORT_URL` and `SEAPORT_CREW_TOKEN` and prints `<approval-id> <status> [answer]`. `--` ends the flags, so a question can start with a dash. `-wait` blocks for the answer (at most 290 seconds); without an answer the status stays `pending`. `seaport approval <approval-id> [-wait SECONDS]` reads it again.

```bash
seaport ask 0193… -option Approve -option Reject -wait 120 "Deploy v2.3 to production?"
```

## Commands for hosted slots

These run inside a hosted slot's container and aren't meant to be called by hand; they appear here so you can recognize them in a slot's log.

| Command | What it does |
| :--- | :--- |
| `seaport agent-run` | A slot's entrypoint: reads its environment (`SEAPORT_URL`, `SEAPORT_CREW_TOKEN`, `SEAPORT_SLOT`, `SEAPORT_HARNESS`), prepares the workspace and runs the connector. |
| `seaport agent-login` | The subscription sign-in the port runs in a slot and relays. |
| `seaport browser-relay` | The slot's managed browser for the port's viewer: Chrome DevTools Protocol as lines on stdin and stdout. The port runs it in the slot and relays it. |
| `seaport agent-account` | Prints how the slot's harness is signed in, as JSON; the port asks. |
| `seaport home-setup` | Finishes an agent machine's harness home while its image is built. |
| `seaport git-credential` | Git's credential helper in a slot: asks the port for repo credentials each time (the agent's secret the machine's repo names, else a [GitHub App](../guides/github.md#act-on-github-as-the-app) token), so no token stays on disk. |
| `gh` | Seaport's shim of GitHub's CLI in a slot (the seaport binary called as `gh`): runs the real `gh` with a GitHub App token for the repository the command is about. |
