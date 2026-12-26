-- +goose Up
-- Package requests (hosting/packages.go): a hosted agent has no root, so it
-- asks for Debian packages and a person decides. package_requests: '' (the
-- agent can't ask), 'platform' (decided in Seaport) or 'conversation' (also
-- by answering in the chat it was asked in).
ALTER TABLE agent_profiles ADD COLUMN package_requests text NOT NULL DEFAULT ''
    CHECK (package_requests IN ('', 'platform', 'conversation'));

-- kind: '' an agent's own question; 'packages' the chat side of a package
-- request, which decides more than ships:write may (shipsvc refuses it on
-- the approvals routes and leaves telling the agent to hosting).
ALTER TABLE ship_approvals ADD COLUMN kind text NOT NULL DEFAULT ''
    CHECK (kind IN ('', 'packages'));

-- One row per request. The supervisor moves it on: pending -> building (the
-- image with the packages, the config still untouched) -> restarting (the
-- config is saved, the slots move to it once idle) -> done; or denied,
-- expired, failed (which a person may retry: building again).
-- approval_id: the question in the chat (no FK: it is chosen before the
-- question is sent, which may fail). attempted_at: when the current build
-- attempt was approved, so an older failure of the same build isn't taken
-- for this one's. woken_at: the agent was told how it ended.
CREATE TABLE package_requests (
    organization_id uuid NOT NULL,
    id              uuid NOT NULL,
    agent_id        uuid NOT NULL,
    conversation_id uuid NOT NULL,
    packages        jsonb NOT NULL,
    reason          text NOT NULL,
    state           text NOT NULL DEFAULT 'pending'
        CHECK (state IN ('pending', 'building', 'restarting', 'done', 'denied', 'expired', 'failed')),
    detail          text NOT NULL DEFAULT '',
    unknown_package text NOT NULL DEFAULT '',
    log             text NOT NULL DEFAULT '',
    approval_id     uuid,
    decided_by      text NOT NULL DEFAULT '',
    decided_in_chat boolean NOT NULL DEFAULT false,
    decided_at      timestamptz,
    attempt         integer NOT NULL DEFAULT 0,
    attempted_at    timestamptz,
    config_version  integer NOT NULL DEFAULT 0,
    expires_at      timestamptz NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    ended_at        timestamptz,
    woken_at        timestamptz,
    PRIMARY KEY (organization_id, id),
    FOREIGN KEY (organization_id, agent_id) REFERENCES agent_hosting (organization_id, agent_id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, conversation_id) REFERENCES conversations (organization_id, id) ON DELETE CASCADE,
    CHECK ((state IN ('done', 'denied', 'expired', 'failed')) = (ended_at IS NOT NULL)),
    CHECK (state IN ('pending', 'expired') OR decided_at IS NOT NULL)
);
-- One open request per agent: two would build and restart over each other.
CREATE UNIQUE INDEX package_requests_one_open ON package_requests (organization_id, agent_id)
    WHERE state IN ('pending', 'building', 'restarting');
CREATE INDEX package_requests_agent ON package_requests (organization_id, agent_id, created_at DESC);
CREATE INDEX package_requests_unwoken ON package_requests (ended_at) WHERE ended_at IS NOT NULL AND woken_at IS NULL;

-- +goose Down
DROP TABLE package_requests;
ALTER TABLE ship_approvals DROP COLUMN kind;
ALTER TABLE agent_profiles DROP COLUMN package_requests;
