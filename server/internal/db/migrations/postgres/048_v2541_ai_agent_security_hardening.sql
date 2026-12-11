-- v2.54.1 AI Agent Zero-Trust Security Hardening (PostgreSQL)

ALTER TABLE agent_identities ADD COLUMN IF NOT EXISTS oauth_redirect_uris_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE agent_identities ADD COLUMN IF NOT EXISTS oauth_client_secret_hash TEXT NOT NULL DEFAULT '';

ALTER TABLE agent_oauth_codes ADD COLUMN IF NOT EXISTS resource TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_oauth_tokens ADD COLUMN IF NOT EXISTS resource TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS agent_validation_events (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    agent_id TEXT NOT NULL REFERENCES agent_identities(id) ON DELETE CASCADE,
    reason TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_agent_val_events_agent_time
    ON agent_validation_events(workspace_id, agent_id, created_at);

CREATE TABLE IF NOT EXISTS agent_mutation_events (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    agent_id TEXT NOT NULL REFERENCES agent_identities(id) ON DELETE CASCADE,
    action TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_agent_mut_events_agent_time
    ON agent_mutation_events(workspace_id, agent_id, created_at);
