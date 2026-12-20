-- +goose Up
-- Takeover links (plan browser-takeover-link.md, option B): a profile
-- version's browser_link ('' off, 'direct' one-to-one chats only,
-- 'always' groups too; agent.Profile.BrowserLink) puts a one-time link in
-- the takeover's notice.
-- takeover_links keeps one per open takeover (agent + host): only hashes
-- (sha256) of the link's token and of the session secret it is traded for,
-- never the values. The token opens once (opened_at) before expires_at;
-- the session it gives reaches that takeover's browser viewer and its
-- Listo only, while the takeover is open. A host leaving agents.takeovers
-- (Listo, the sweep, a newer takeover pushing it out) deletes its row in
-- the same transaction (agentpg.SetTakeovers).
ALTER TABLE agent_profiles ADD COLUMN browser_link text NOT NULL DEFAULT '';

CREATE TABLE takeover_links (
    organization_id uuid NOT NULL,
    agent_id        uuid NOT NULL,
    host            text NOT NULL,
    token_hash      text NOT NULL UNIQUE,
    session_hash    text UNIQUE,
    expires_at      timestamptz NOT NULL,
    opened_at       timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, agent_id, host),
    FOREIGN KEY (organization_id, agent_id) REFERENCES agents (organization_id, id) ON DELETE CASCADE,
    CHECK ((opened_at IS NULL) = (session_hash IS NULL))
);

-- +goose Down
DROP TABLE takeover_links;
ALTER TABLE agent_profiles DROP COLUMN browser_link;
