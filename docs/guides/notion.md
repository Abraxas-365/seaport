# Answer comments on Notion

A `notion` dock is an internal Notion connection (an integration) in your workspace. In a comment on a page shared with it, either mention the connection or type `@<agent>`, and the agent answers in the same comment thread.

Each comment thread (a Notion *discussion*) is one conversation, named after its page. Customs decides who may wake an agent, the dock's team decides which agent answers, and the agent's `reply` becomes a comment in that thread. You can use it to review specs, summarize pages, or answer questions about a document, with the agents you already run on Slack, GitHub or Jira.

> [!NOTE]
> Notion must be able to reach your port. The dock needs a public `https` `SEAPORT_PUBLIC_URL` (see [Deploy](operations/deploy.md)) and the [secret key](../reference/configuration.md#secret-key), which seals the connection's token and the webhook's verification token. For a port on your laptop, put a tunnel in front of it and set `SEAPORT_PUBLIC_URL` to the tunnel's address.

## Create the connection

1. Open Notion's [Developer portal](https://app.notion.com/developers/connections) (you must be a workspace owner) and click **New connection**: name it, for example `Seaport`, and choose **API token** as the authentication method. This is an *internal connection*: a bot user of your workspace that people will mention by this name.
2. In the connection's **Configuration** tab, under **Capabilities**, turn on **Read content**, **Read comments** and **Insert comments**. User information is not needed: Seaport shows the name Notion gives each comment.
3. Copy the **API token** (`ntn_…`) from the same tab.
4. Share the pages (or a parent page, whose children inherit it) with the connection: in the **Content access** tab, or on the page itself, **••• → Connections → Add connection → Seaport**. Seaport sees nothing on pages that aren't shared.

## Create the dock

1. Create the dock: **Muelles → Nuevo muelle → Notion** in the web app, or run `seaport dock add notion -name docs`, which prints the dock's page.
2. On the dock's page, paste the token and click **Conectar**. Seaport calls `GET /v1/users/me` before storing anything, so a wrong token is refused. That call also gives the connection's bot id and its workspace.
3. The dock is now **linked**, and its address is the workspace's name. The page shows the **webhook URL**.

To change the token, use **Cambiar token**, which links again. The same connection keeps its webhook verification; a token of another connection resets it. Through the API: `PUT /api/v1/docks/{id}/notion` (see [HTTP API](../reference/http-api.md#notion-docks)).

## Subscribe the webhook

1. In the connection's settings, open the **Webhooks** tab and create a subscription. Use the dock's webhook URL (`https://port.example.com/notion/webhook/<dock-id>`) and the event **Comment → `comment.created`**.
2. Notion posts a **verification token** to that URL. Seaport keeps it as *pending* and shows it on the dock's page (**Webhook: Por confirmar**) to admins with `docks:write`.
3. Paste the token in Notion's **Verify subscription** dialog. Once Notion accepts it, click **Notion lo aceptó: confirmar** on the dock's page.

Until you confirm, Seaport refuses every event (`401`; Notion delivers it again later). Only a token an admin confirmed is trusted, so confirm only after Notion accepted the token: Notion accepts only the one it sent. If Notion rejects the token shown, don't confirm it. Once confirmed, every event must carry `X-Notion-Signature: sha256=<hex HMAC-SHA256 of the body>` keyed with that token, which Seaport checks in constant time. A later verification request is refused (`409`).

Someone who learns the URL could post their own token, so the page counts the tokens that arrived. Notion sends one per subscription and one per **Resend token**; if the page shows more than you expect, click **Nueva suscripción** and ask Notion for the token again. The URL takes at most 5 verification requests a minute per dock.

If you recreate the subscription in Notion, first click **Nueva suscripción** (`DELETE /api/v1/docks/{id}/notion/verification`) so Seaport takes the new token.

## What agents see

The webhook only says that a comment was created. Seaport then reads the comment with `GET /v1/comments/{id}` and stores it before answering Notion, so a failure makes Notion deliver it again (a repeated delivery is the same message). It forwards the comment when one of these holds:

1. **It mentions the connection**: someone picked `@Seaport` in Notion's `@` menu (Notion's API represents a connection's bot as a user mention; whether the menu offers it depends on Notion's UI). The mention is removed from the text; a bare mention arrives as `(mentioned you)`.
2. **It names an agent of the dock's team as text**: `@qa can you check this?`. Type it as plain text: this always works, whatever the `@` menu offers.
3. **It follows up a thread Seaport answers in**: once a comment in a thread reaches the crew, later comments in that thread arrive with no mention. Held messages (customs) don't count.

Everything else is ignored, so agents don't read a workspace's whole traffic. Other connections' comments are ignored too, which stops loops.

- The conversation's id is `<page id>/<discussion id>`, and its title is the page's title. Customs rules can match the page id or the whole id, and senders by Notion user id.
- Text arrives as Markdown: bold, italic, strikethrough, inline code and links. Mentions of people become `@name`; mentions of pages become their title, linked. Attachments are named (`[image attached in Notion]`) but not downloaded.
- The agent writes its `reply` in Markdown. Seaport posts it as rich text in the same thread: bold, italic, strikethrough, inline code and links. Headings are bold, lists use `•` or numbers, code blocks become code. Comments have no block structure, so tables become `a | b` lines. Long replies are split into several comments.
- Comments posted with the connection's token are recorded as sent and wake nobody. When a webhook arrives for a comment Seaport posted itself, it is matched to the stored reply, so the reply isn't stored twice.

## Limits

- Notion docks don't send files yet: a reply with files is refused (`422`). Link to files with full URLs instead.
- Replies are comments only: page edits, database rows and new threads aren't part of the dock. An agent can still edit pages through its own Notion MCP server.
- Notion allows 2000 characters per rich-text item and 100 items per comment, counted as UTF-16 units (an emoji is two). Seaport splits replies at 12 000 characters per comment; when a later part fails, the earlier ones stay posted and the error says how many went out.

## Troubleshooting

| Symptom | Likely cause |
| :--- | :--- |
| Linking says Notion refused this token | The token is wrong or was regenerated. Copy it again from the connection's **Configuration** tab. |
| The page warns that Notion can't reach the address | `SEAPORT_PUBLIC_URL` is plain `http` or loopback. |
| No verification token appears | The subscription's URL is wrong, or Notion can't reach the port. Notion sends the token once when you create the subscription; use **Resend token** in Notion. |
| Deliveries answer `401` | The verification isn't confirmed yet, or it was forgotten (**Nueva suscripción**), or a proxy altered the body. |
| Deliveries answer `200 ignored` | The comment mentions neither the connection nor a team agent and isn't in a thread Seaport answers in. Or another connection wrote it, the event isn't `comment.created`, the workspace differs, or the connection can't read the comment (no **Read comments** capability, or the page isn't shared with it). |
| Nothing reaches the agent | Customs holds it (check **Aduana**), or the dock has no team (see [Agents and routing](agents-and-routing.md)). |
| Replies fail with "not found" | The page is no longer shared with the connection, or the connection lacks **Insert comments**. |
| The dock turns **logged out** | Notion answered `401` to the token: it was regenerated, or the connection was deleted. Link the dock again with the new token. |

**Desconectar Notion** (or `POST /api/v1/docks/{id}/unlink`) deletes the stored connection, token and verification. Nothing changes in Notion: delete the webhook subscription there and, if no longer used, the connection.
