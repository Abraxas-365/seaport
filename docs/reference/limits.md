# Limits

Every size, count and time limit built into Seaport, with its Go constant and whether you can change it.

Most limits are fixed in code. The few you can change are environment variables of `seaport serve`; they are marked in the last column and described in [Configuration](configuration.md). Constants are named `package.Name`, relative to `internal/`. A limit that is refused answers `400` (a bad field), `413`, or `422 QUOTA_EXCEEDED` for quotas (see [HTTP API](http-api.md#errors)).

## Per-organization quotas

Counted per organization. `0` turns a configurable quota off.

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Docks | 10 | `config.Server.MaxDocks` | `SEAPORT_MAX_DOCKS` |
| Agents connected at once (all processes) | 20 | `config.Server.MaxCrewConnections` | `SEAPORT_MAX_CREW_CONNECTIONS` |
| Hosted-agent slots | 10 | `config.Server.MaxSlots` | `SEAPORT_MAX_SLOTS` |
| Schedules (pending; done one-shots don't count) | 100 | `config.Server.MaxSchedules` | `SEAPORT_MAX_SCHEDULES` |
| Vaults | 64 | `config.Server.MaxVaults` | `SEAPORT_MAX_VAULTS` |
| Outbound messages per organization per hour | 1000 | `config.Server.SendOrgPerHour` | `SEAPORT_SEND_ORG_PER_HOUR` |
| Active crew tokens | 100 | `crew.MaxTokens` | No |
| Agents | 100 | `agent.MaxAgents` | No |
| Agent secrets per agent | 50 | `agent.MaxSecrets` | No |
| Harness homes | 500 | `hosting.MaxHomes` | No |
| Slots per hosted agent | 10 | `hosting.MaxSlotsPerAgent` | No |
| Destinations per dock | 64 | `dock.MaxDestinations` | No |
| Conversations per thread | 16 | `conversation.MaxDoors` | No |
| Pending alarms per agent in one conversation | 3 | `schedule.MaxAlarmsPerConversation` | No |
| Pending alarms per agent | 20 | `schedule.MaxAlarmsPerAgent` | No |
| Alarms an agent creates per rolling 24 hours (done ones count) | 50 | `schedule.MaxAlarmsPerDay` | No |
| Alarm note | 4000 characters | `schedule.MaxAlarmNote` | No |
| Earliest alarm from now | 1 minute | `schedule.MinAlarmDelay` | No |
| Latest alarm from now | 30 days | `schedule.MaxAlarmAhead` | No |
| Earliest one-shot schedule a person creates | 30 seconds | `schedule.MinOneShotDelay` | No |
| How late a one-shot may still fire | 1 hour | `schedule.AlarmGrace` | No |
| How long a done one-shot is kept | 7 days | `schedule.DoneKeep` | No |

Slot tokens (the ones a running slot uses) aren't counted against `crew.MaxTokens`.

## Outbound rate limits

Replies over a limit are refused with `429` and `Retry-After`. See [Configuration](configuration.md#outbound-limits).

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Messages per dock per minute | 20 | `config.Server.SendPerMinute` | `SEAPORT_SEND_PER_MINUTE` |
| Messages per dock per hour | 300 | `config.Server.SendPerHour` | `SEAPORT_SEND_PER_HOUR` |
| Messages per conversation per minute | 8 | `config.Server.SendPerChatMinute` | `SEAPORT_SEND_PER_CHAT_MINUTE` |
| Minimum gap between two WhatsApp sends of one dock | 1.2 s | `dockwa.minSendGap` | No |

## Webhook docks

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Webhook body | 1 MiB | `dockwebhook.MaxWebhook` | No |
| Events in one JSON array | 20 | `dockwebhook.MaxEvents` | No |
| Calls per dock | 60 a minute, burst 60 (`429` + `Retry-After`) | `dockwebhook.PerMinute` | No |
| Output of one template field | 64 KiB | `dockwebhook.MaxOutput` | No |
| Time of one template field | 200 ms | `dockwebhook.fieldBudget` | No |
| `{{range}}` actions per field | 3, never nested | `dockwebhook.MaxRanges` | No |
| One template field | 4096 characters | `dockwebhook.MaxTemplateField` | No |
| Tags per message | 10 | `dockwebhook.MaxTags` | No |
| Work of one event | 10 s, plus the mirror's | `dockwebhook.receiveWithin` | No |

## Mirrors

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Opening a dock's [mirror](../guides/mirrors.md) when a message arrives (past it the message is stored without one) | 30 s | `ship.MirrorWithin` | No |

## Datadog docks

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Webhook body | 1 MiB | `dockdatadog.MaxBody` | No |
| Calls per dock | 60 a minute, burst 60 (`429` + `Retry-After`) | `dockdatadog.PerMinute` | No |
| Tags kept as handles | 12 | `dockdatadog.MaxTags` | No |
| Work of one alert | 10 s, plus the mirror's | `dockdatadog.receiveWithin` | No |

## Email docks

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Message read whole (bigger: headers only, the text says so) | 30 MiB | `dockemail.MaxRaw` | No |
| Messages fetched per round | 50 | `dockemail.maxBatch` | No |
| Poll interval when the server has no IDLE | 60 s | `dockemail.defaultPoll` | No |
| Reconnect pause | 1 s doubling to 5 min | `dockemail.maxBackoff` | No |
| Check of a mailbox when linking | 45 s | `dockemail.checkWithin` | No |
| Subject match joins a thread (no `In-Reply-To`) | 14 days | `dockemail.subjectWindow` | No |
| Participants / references kept per thread | 20 / 20 | `dockemail.MaxParticipants`, `MaxRefs` | No |
| Dial / one network operation / one send | 15 s / 60 s / 2 min | `dockemail` | No |

Text is cut to `text.MaxMessage`. Images follow the [media limits](#messages-and-media).

## Jira docks

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Webhook body | 5 MiB | `dockjira.MaxWebhook` | No |
| Markdown of one comment (longer replies are split) | 24000 bytes | `dockjira.MaxComment` | No |
| Jira API call | 30 s, no redirects, answers read up to 1 MiB | `dockjira` | No |

## Notion docks

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Webhook body | 1 MiB | `docknotion.MaxWebhook` | No |
| Characters of one comment (longer replies are split) | 12000 | `docknotion.MaxComment` | No |
| Rich-text items of one comment / characters of one item | 100 / 2000 UTF-16 units (Notion's) | `docknotion` | No |
| Verification requests to a dock's webhook | 5 a minute (a burst of 5, then one every 12 s; `429` past it) | `docknotion.VerificationsPerMinute` | No |
| Reading a page's title for a conversation's name | 5 s (skipped past it) | `docknotion` | No |
| Notion API call | 30 s, no redirects, answers read up to 1 MiB; `429`/`503`/`529` retried twice after `Retry-After` (at most 20 s); posting a comment is not retried after a `503` (Notion may have posted it) | `docknotion` | No |
| Posted comments remembered (to recognize their webhook) | 7 days | `docknotion` | No |

## GitHub docks

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Webhook body | 5 MiB | `dockgithub.MaxWebhook` | No |
| Manifest or install flow started from the web | 1 h | `dockgithub.stateTTL` | No |
| Installation token renewed when closer than this to its expiry | 5 min | `dockgithub.tokenMargin` | No |
| Clock skew tolerated in a workflow's OIDC token | 1 min | `dockgithub.oidcLeeway` | No |
| OIDC issuer keys trusted before a refetch | 1 h | `dockgithub.jwksTTL` | No |
| GitHub API call | 30 s, answers read up to 4 MiB | `dockgithub` | No |
| App name | 34 characters | `dockgithub.maxAppName` | No |

Comments and workflow messages are cut to `text.MaxMessage`. Files an agent sends are committed to the `seaport-files` branch (`dockgithub.FilesBranch`); see [Messages and images](../guides/messages-and-images.md#files-agents-send).

## API requests

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Requests per second per caller | 20 | `config.Server.APIRate` | `SEAPORT_API_RATE` |
| Burst per caller | 60 | `config.Server.APIBurst` | `SEAPORT_API_BURST` |
| JSON request body | 1 MiB | `httpx.MaxJSONBody` | No |
| Default page size | 20 | `query.DefaultLimit` | No |
| Maximum page size | 100 | `query.MaxLimit` | No |
| Maximum `offset` | 10000 | `query.MaxOffset` | No |
| Model-usage window (`days`) | 366 | `hosting.MaxUsageDays` | No |
| Slot log lines | 2000 | `hosting.MaxLogLines` | No |
| Request header read time | 10 s | `http.Server.ReadHeaderTimeout` in `bootstrap` | No |
| Idle keep-alive connection | 120 s | `http.Server.IdleTimeout` in `bootstrap` | No |

## Sessions and sign-in

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Browser session (admin cookie) lifetime | 7 days | `config.SessionTTL` | No |
| Pending OAuth sign-in (`iam`) | 10 min | `auth.PendingTTL` | No |
| `next` redirect path of a sign-in | 2048 characters | `auth.MaxNext` | No |
| Crew token lifetime | 5 years | `crew.MaxTokenLifetime` | No |
| Slot token lifetime | 30 days | `hosting.SlotTokenLifetime` | No |

## Messages and media

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Message text | 65536 characters | `text.MaxMessage` | No |
| Names (agent label, creator…) | 200 characters | `text.MaxName` | No |
| Search text | 200 characters | `text.MaxSearch` | No |
| Chat identifier | 256 characters | `conversation.MaxExternalID` | No |
| Sender identifier | 256 characters | `ship.MaxSenderID` | No |
| Handles per arrival (chat or sender) | 16 | `conversation.MaxHandles` | No |
| Dock address | 256 characters | `dock.MaxAddress` | No |
| Image size | 3.75 MiB | `ship.MaxImage` | No |
| A file that arrives with a message (a photo over the image size is kept as a document) | 10 MiB | `ship.MaxFile` | No |
| All files of one arriving message | 25 MiB | `ship.MaxInboundMedia` | No |
| Attachments per message | 10 | `ship.MaxAttachments` | No |
| Attachment name | 200 characters | `ship.MaxAttachmentName` | No |
| Files in one reply | 10 | `ship.MaxAttachments` | No |
| One file in a reply | 10 MiB | `ship.MaxFile` | No |
| All files of a reply | 25 MiB | `ship.MaxFiles` | No |
| Body of `POST /crew/reply` and of `/mcp` (files as base64) | 25 MiB as base64 plus 1 MiB | `crew.MaxReplyBody` | No |
| Images in one prompt (connector) | 8 | `connector.maxPromptImages` | No |
| Files saved for one prompt (connector) | 16 | `connector.maxPromptFiles` | No |
| Document text the `attachment` tool hands back | 256 KiB | `crewmcp.maxAttachmentText` | No |
| Messages per history page | 100 | `ship.MaxHistory` | No |
| Held messages released when a chat is allowed or an agent is assigned | newest 50 per chat | `ship.MaxRelease` | No |
| Age of held messages that get released | 24 h | `ship.ReleaseWindow` | No |
| Chats released when an agent is assigned | 50 (newest held first) | `ship.MaxRerouteChats` | No |
| Earlier messages a delivery carries for catch-up | 30, 24000 characters together (oldest left out first) | `ship.MaxEarlier`, `ship.MaxEarlierText` | No |
| One earlier message's text | 2000 characters (longer ones are cut) | `ship.MaxEarlierShip` | No |
| Rules per dock | 1000 | `conversation.MaxRules` | No |
| Rule pattern | 256 characters | `conversation.MaxPattern` | No |
| Slack: markdown per message | 12000 characters (longer replies are split) | `dockslack.MaxMarkdown` | No |
| Slack: age of a signed event | 5 min | `dockslack.SignatureWindow` | No |
| Slack: event body | 3 MiB | `dockslack.MaxEvent` | No |

Image storage is on unless `SEAPORT_BLOB_URL=off`. Images of other types are replaced by a note in the text. Outbound files are refused when storage is off.

## Delivery and crew

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Claim lease of a delivery | 10 min | `config.ClaimLease` | No |
| Expired-claim sweep | every 30 s | `config.SweepInterval` | No |
| Default `concurrency` when a hello omits it | 4 | `crew.DefaultConcurrency` | No |
| Default of `seaport connect --concurrency` | 2 | flag default in `cmd/seaport` | `--concurrency` |
| Maximum `concurrency` | 32 | `crew.MaxConcurrency` | No |
| Default `machine.concurrency` of a hosted agent's slots | 2 | `hosting.DefaultConcurrency` | Per agent, in its config |
| WebSocket frame | 4 MiB | `crew.MaxFrame` | No |
| Items in one `activity` frame | 32 | `crew.MaxActivityItems` | No |
| Encoded items of one `activity` frame | 6000 bytes | `crew.MaxActivityBytes` | No |
| Live-only event (`crew.activity`) payload | 7000 bytes | `event.MaxFlash` | No |
| Tool calls kept in a turn summary | 200 (the rest counted in `omitted`) | `ship.MaxTurnTools` | No |
| Tool title in a turn summary | 300 characters | `ship.MaxToolTitle` | No |
| WebSocket ping interval (both sides) | 30 s | `crew.PingInterval` | No |
| Longest pause between touches of a process's connections | 10 s (otherwise lease/4) | `crewws.maxTouch` | No |
| One connection operation | 15 s | `crewws.opTimeout` | No |

## Events

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Event retention (resume window) | 1 hour | `config.EventRetention` | No |
| Events replayed or buffered per subscriber | 1000 | `event.maxReplay` | No |
| Heartbeat comment on a stream | 25 s | `eventsse.heartbeat` | No |
| Longest life of one stream | 10 min | `eventsse.maxStream` | No |
| Time a publish may wait | 5 s | `event.publishTimeout` | No |

## Docks across processes

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Dock lease (exclusive channels) | 30 s | `config.DockLease` | No |
| Unclaimed pairing before a linking dock is failed | 1 min | `docksvc.orphanGrace` | No |
| Longest restore backoff of a dock | 5 min | `docksvc.maxBackoff` | No |
| Longest pause after a replaced WhatsApp stream | 10 min | `dockwa.maxReplacedPause` | No |
| WhatsApp pairing wait | 3 min | `dockwa.linkTimeout` | No |
| WhatsApp message handler | 30 s | `dockwa.handlerTimeout` | No |
| WhatsApp read receipt and reaction of one message | 30 s | `dockwa.seenTimeout` | No |
| Longest wait of a reaction for its turn among a dock's sends (else skipped) | 5 s | `dockwa.reactionWait` | No |
| WhatsApp media download | 20 s | `dockwa.downloadTimeout` | No |

## Agent profiles

Profile fields are described in [Agent profile](agent-profile.md).

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Description | 1000 characters | `agent.MaxDescription` | No |
| Instructions | 32768 bytes | `agent.MaxInstructions` | No |
| Skills | 50 | `agent.MaxSkills` | No |
| Skill body | 65536 bytes | `agent.MaxSkillBody` | No |
| Skill description | 1024 characters | `agent.maxSkillDescribe` | No |
| MCP servers | 20 | `agent.MaxMCPServers` | No |
| Headers per MCP server | 20 | `agent.MaxHeaders` | No |
| Header value | 4096 characters | `agent.MaxHeaderValue` | No |
| Secret value | 16384 bytes | `agent.MaxSecretValue` | No |
| Model and effort values | 100 characters | `agent.MaxOptionValue` | No |

## Vaults

See [Vaults](../guides/vaults.md).

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Entries per vault | 2000 | `vault.MaxEntries` | No |
| Entry text | 65536 bytes | `vault.MaxEntryBody` | No |
| Vault and entry name | 64 characters | `vault.MaxEntryName` | No |
| Vault description | 1000 characters | `vault.MaxDescription` | No |
| Hits of one search | 20 | `vault.MaxSearchHits` | No |
| Entries in the `vaults` tool's index, per vault | 200 | `vault.MaxIndex` | No |
| Versions listed for one entry | 100 | `vault.MaxVersions` | No |
| First line shown in a summary | 160 characters | `vault.FirstLineMax` | No |

## Machines and homes

The machine's fields are described in [Agent config](agent-config.md).

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Packages | 100 | `hosting.MaxPackages` | No |
| Packages in one [request](../guides/hosting/package-requests.md) | 10 | `hosting.MaxRequestPackages` | No |
| Reason of a package request | 500 characters | `hosting.MaxPackageReason` | No |
| A package request waits for a decision | 24 h | `hosting.PackageRequestTTL` | No |
| Setup script | 16384 bytes | `hosting.MaxSetup` | No |
| Repos | 10 | `hosting.MaxRepos` | No |
| Repo `on_start` | 4096 bytes | `hosting.MaxOnStart` | No |
| Egress hosts | 100 | `hosting.MaxEgress` | No |
| Longest `idle_stop` | 7 days | `hosting.MaxIdleStop` | No |
| Plain variables (`env`) | 50 | `hosting.MaxEnv` | No |
| One `env` value | 4096 bytes | `hosting.MaxEnvValue` | No |
| A config's machine, as JSON | 256 KiB | `agent.MaxMachine` | No |
| CPUs per slot | 4 | `config.Server.HostMaxCPUs` | `SEAPORT_HOST_MAX_CPUS` |
| Memory per slot | 8192 MB | `config.Server.HostMaxMemoryMB` | `SEAPORT_HOST_MAX_MEMORY_MB` |
| Home files | 2000 | `hosting.MaxHomeFiles` | No |
| One home file | 5 MiB | `hosting.MaxHomeFile` | No |
| Home total size | 20 MiB | `hosting.MaxHomeBytes` | No |
| Home upload (tar, maybe gzipped) | 25 MiB | `hosting.MaxHomeUpload` | No |
| Home path length | 255 characters | `hosting.MaxHomePath` | No |
| Home path depth | 12 | `hosting.MaxHomeDepth` | No |
| Unused home kept for | 24 h | `hosting.HomeGrace` | No |
| Homes deleted per sweep | 100 | `hosting.MaxHomeSweep` | No |
| Blobs deleted per trash sweep | 100 | `ship.MaxTrashSweep` | No |
| Staged blob kept before deletion | 1 h | `ship.TrashGrace` | No |
| Open takeovers per agent | 8 | `agent.MaxTakeovers` | No |
| Takeover waits for a person | 1 h | `agent.TakeoverTTL` | No |
| Longest `ask_takeover` wait | 290 s | `agent.MaxTakeoverWait` | No |
| Takeover path length | 200 characters | `agent.MaxTakeoverPath` | No |
| Hosts the browser detector ignores, per profile | 32 | `agent.MaxIgnoreHosts` | No |
| Detector asks the same host again after | 10 min | `agent.DetectEvery` | No |
| Browser viewer ends with no message after | 10 min | `hosting.BrowserIdle` | No |
| Browser viewer ends after, however busy | 2 h | `hosting.BrowserMax` | No |
| An open viewer marks its slot busy every | 20 s | `hosting.ViewerBeat` | No |
| A viewer mark stops counting after | 1 min | `hosting.ViewerStale` | No |

`0` for the two `SEAPORT_HOST_MAX_*` values means no limit.

## Builds, slots and sign-in

| Limit | Value | Constant | Configurable |
| :--- | :--- | :--- | :--- |
| Build log kept (its tail) | 256 KiB | `hosting.MaxBuildLog` | No |
| Build with no progress is taken over after | 1 min | `hosting.BuildStale` | No |
| Slot start with no progress is failed after | 2 min | `hosting.StartStale` | No |
| Time an agent gets to finish on stop | 20 s | `hosting.StopTimeout` | No |
| Supervisor period | 15 s | `hosting.SupervisePeriod` | No |
| Unused images removed every | 1 h | `hosting.ImageGCEvery` | `SEAPORT_IMAGE_GC=off` turns it off |
| Image too new to be removed | 1 h | `hosting.ImageGCGrace` | No |
| Alerts looked at every | 30 s | `hosting.AlertEvery` | No |
| Alert notice that couldn't be sent is retried after | 5 min | `hosting.AlertRetry` | No |
| Build that raises a "slow build" alert | 45 min | `hosting.BuildSlow` | No |
| Wait that raises a "conversations waiting" alert | 10 min (1 min to 24 h) | `hosting.DefaultAlertWait` | Per agent (`wait`) |
| Resolved alerts kept | 30 days | `hosting.AlertKeep` | No |
| Egress allowlist cache | 30 s | `hosting.EgressCacheFor` | No |
| Recorded denial per slot and host | once a minute | `hosting.DenialEvery` | No |
| Denied hosts listed per slot | 50 | `hosting.MaxDenials` | No |
| Subscription sign-in duration | 10 min | `hosting.LoginTimeout` | No |
| Sign-in with no beat reads as failed after | 30 s | `hosting.LoginStale` | No |
| Sign-in beat | 5 s | `hosting.LoginBeat` | No |
| Sign-in code | 2048 characters | `hosting.MaxLoginCode` | No |
| Gateway request body | 64 MiB | `hostinggateway.maxRequest` | No |
| Gateway answer read for usage | 16 MiB | `hostinggateway.maxMetered` | No |
