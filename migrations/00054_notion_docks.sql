-- +goose Up
-- Notion docks (dock.ChannelNotion, dock/adapters/docknotion): a dock is one
-- Notion connection (an internal integration) reached with its token. Its
-- webhook subscription (made in Notion's developer portal) calls
-- POST /notion/webhook/{dock}: the first request carries the subscription's
-- verification token, kept here (verification_at: when it came) and shown
-- to an admin, who pastes it in Notion and then confirms it here
-- (verified_at): only a confirmed token checks X-Notion-Signature, so a
-- token someone else posts to the public URL signs nothing unless an admin
-- confirms it. verification_offers counts the tokens received since the
-- last reset: Notion sends one per subscription (and one per "Resend
-- token"), so more than expected warns that someone else posted to the URL. The token and
-- the verification token are sealed
-- (internal/seal, info "seaport notion v1", purpose naming the dock and the
-- field). notion_discussions are the comment threads Seaport answers in:
-- follow-ups there reach the crew without a mention. notion_comments are
-- the comments Seaport posted with the message they carried, so their
-- webhook is the stored reply and not a second message (Notion comments
-- hold no metadata). The list of channels names the ones of the other dock
-- migrations so they apply in any order (a later migration that adds a
-- channel must list this one too).
ALTER TABLE docks DROP CONSTRAINT docks_channel_check;
ALTER TABLE docks ADD CONSTRAINT docks_channel_check CHECK (channel IN ('whatsapp', 'api', 'github', 'jira', 'slack', 'webhook', 'email', 'datadog', 'notion'));

CREATE TABLE notion_workspaces (
    dock_id            uuid PRIMARY KEY,
    organization_id    uuid NOT NULL,
    workspace_id       text NOT NULL,
    workspace_name     text NOT NULL DEFAULT '',
    bot_id             text NOT NULL,
    bot_name           text NOT NULL DEFAULT '',
    token              bytea NOT NULL,
    verification_token bytea,
    verification_at    timestamptz,
    verification_offers integer NOT NULL DEFAULT 0,
    verified_at        timestamptz,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (organization_id, dock_id) REFERENCES docks (organization_id, id) ON DELETE CASCADE,
    -- A verified webhook signs with its token: never verified without one.
    CONSTRAINT notion_workspaces_verified_has_token CHECK (verified_at IS NULL OR verification_token IS NOT NULL)
);

CREATE TABLE notion_discussions (
    dock_id         uuid NOT NULL REFERENCES notion_workspaces (dock_id) ON DELETE CASCADE,
    organization_id uuid NOT NULL,
    discussion_id   text NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (dock_id, discussion_id),
    FOREIGN KEY (organization_id, dock_id) REFERENCES docks (organization_id, id) ON DELETE CASCADE
);

CREATE TABLE notion_comments (
    dock_id    uuid NOT NULL REFERENCES notion_workspaces (dock_id) ON DELETE CASCADE,
    comment_id text NOT NULL,
    message_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (dock_id, comment_id)
);
CREATE INDEX notion_comments_age ON notion_comments (dock_id, created_at);

-- +goose Down
DROP TABLE notion_comments;
DROP TABLE notion_discussions;
DROP TABLE notion_workspaces;
DELETE FROM docks WHERE channel = 'notion';
ALTER TABLE docks DROP CONSTRAINT docks_channel_check;
ALTER TABLE docks ADD CONSTRAINT docks_channel_check CHECK (channel IN ('whatsapp', 'api', 'github', 'jira', 'slack', 'webhook', 'email', 'datadog'));
