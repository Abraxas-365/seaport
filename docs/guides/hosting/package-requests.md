# Package requests

Let a hosted agent ask for a program it is missing, and decide yourself whether it gets it.

A hosted agent has no root in its machine: it can't run `apt install`. You can always add packages to its [machine](hosted-agents.md#the-machine) yourself. With package requests on, the agent asks instead: it names the Debian packages and says why, a person approves or not, and Seaport does the rest. The agent never installs anything as root on its own.

## Turn it on

Package requests are off for every agent. Turn them on per agent, in **Configuración**, under **¿Puede pedir que le instalen programas?**, or from the CLI:

```sh
seaport agents profile set <agent> -package-requests platform
```

| Value | Who can approve |
| :--- | :--- |
| `none` (default) | Nobody: the agent doesn't get the tool. |
| `platform` | People who may edit agents (`seaport:agents:write`), in the web app. |
| `conversation` | The same people, and also anyone in the chat the agent is working. |

With `conversation`, anyone in that chat can approve, including a customer. Use it only for agents whose chats hold people you trust with that. On a dock that doesn't reply (a webhook, Datadog) the question stays in the web app.

In a config file it is `package_requests: platform` (see [Agent config](../../reference/agent-config.md)).

## Decide

A pending request shows in three places of the web app: **Aduana**, under **Esperando decisión**; on top of the conversation the agent is working; and on the agent's page. It says which packages, why, and where it was asked. **Instalar** or **No instalar** decides it, and the first answer wins. A request nobody decides expires after 24 hours.

In `conversation` mode the question also goes to the chat, with two numbered options. Reply with the number or the option's text. In `platform` mode nothing a person writes in the chat decides it. If you leave `conversation` mode while a request waits, its question in the chat closes and only the web app decides it. While the question waits in the chat, the agent can't ask another one with options there.

## What happens after you approve

1. **Preparando**: Seaport builds the machine's image with the packages added. The agent keeps working and its config is still the old one.
2. **Esperando que el agente termine**: the image is ready and the packages are saved in a new version of the agent's config. The agent restarts when it has nothing in hand.
3. **Reiniciando**: the agent moves to the new image.
4. **Listo**: the agent gets a message in the conversation and goes on.

The restart ends running processes and clears `/tmp`. The workspace and the sessions stay, unless the machine's `workspace` is ephemeral.

To stop waiting for a busy agent, stop its slot: the next start uses the new image. To go back on an approval, remove the packages from the config.

If the build fails, the config doesn't change and the agent goes on as before. The request says why, for example that Debian has no package with that name, and the agent is told so it can ask again with the right one. **Reintentar** builds the same request again, unless Debian has no such package. **Descartar** puts a failed request away in your browser only.

A request you decided stays in view while it installs and for 10 minutes after it ends (24 hours if it failed): in **Aduana** under **Programas ya decididos**, on top of the conversation and on the agent's page. After that, the agent's page keeps one line with how the last one ended.

## Before you approve

- A Debian package's install scripts run as root while the image is built, in the build container and not in the agent's.
- The packages stay in the agent's config until you remove them there.
- An agent has one open request at a time, of at most 10 packages.

## Next

- [Run agents on the port](hosted-agents.md)
- [MCP tools: `request_packages`](../../reference/mcp-tools.md#request_packages)
- [HTTP API: package requests](../../reference/http-api.md#package-requests)
