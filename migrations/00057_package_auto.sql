-- +goose Up
-- package_requests 'auto': what the agent asks for is installed with nobody
-- deciding. automatic marks a request approved that way (decided_by is empty
-- then); a person who retries it later is its decided_by.
ALTER TABLE agent_profiles DROP CONSTRAINT agent_profiles_package_requests_check;
ALTER TABLE agent_profiles ADD CONSTRAINT agent_profiles_package_requests_check
    CHECK (package_requests IN ('', 'platform', 'conversation', 'auto'));
ALTER TABLE package_requests ADD COLUMN automatic boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE package_requests DROP COLUMN automatic;
-- Without the mode, a person decides again.
UPDATE agent_profiles SET package_requests = 'platform' WHERE package_requests = 'auto';
ALTER TABLE agent_profiles DROP CONSTRAINT agent_profiles_package_requests_check;
ALTER TABLE agent_profiles ADD CONSTRAINT agent_profiles_package_requests_check
    CHECK (package_requests IN ('', 'platform', 'conversation'));
