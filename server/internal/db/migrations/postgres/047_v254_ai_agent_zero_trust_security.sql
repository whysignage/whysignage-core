-- v2.54 Zero-Trust AI Agent Security, OAuth 2.1 PKCE, Draft-Only Visual Dry-Run, PQC Rollback & Signed Webhooks (PostgreSQL)

ALTER TABLE agent_identities ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'active';
ALTER TABLE agent_identities ADD COLUMN IF NOT EXISTS quarantined_at TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_identities ADD COLUMN IF NOT EXISTS quarantine_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_identities ADD COLUMN IF NOT EXISTS publish_mode TEXT NOT NULL DEFAULT 'draft_only';
ALTER TABLE agent_identities ADD COLUMN IF NOT EXISTS allowed_device_tags_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE agent_identities ADD COLUMN IF NOT EXISTS allowed_plugins_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE agent_identities ADD COLUMN IF NOT EXISTS allowed_template_ids_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE agent_identities ADD COLUMN IF NOT EXISTS max_mutations_per_hour INTEGER NOT NULL DEFAULT 15;
ALTER TABLE agent_identities ADD COLUMN IF NOT EXISTS delegating_user_id TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_identities ADD COLUMN IF NOT EXISTS oauth_client_id TEXT NOT NULL DEFAULT '';

ALTER TABLE agent_changesets ADD COLUMN IF NOT EXISTS draft_id TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_changesets ADD COLUMN IF NOT EXISTS intent_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_changesets ADD COLUMN IF NOT EXISTS delegating_user_id TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_changesets ADD COLUMN IF NOT EXISTS preview_png_sha256 TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_changesets ADD COLUMN IF NOT EXISTS preview_width INTEGER NOT NULL DEFAULT 1920;
ALTER TABLE agent_changesets ADD COLUMN IF NOT EXISTS preview_height INTEGER NOT NULL DEFAULT 1080;
ALTER TABLE agent_changesets ADD COLUMN IF NOT EXISTS preview_orientation TEXT NOT NULL DEFAULT 'landscape';
ALTER TABLE agent_changesets ADD COLUMN IF NOT EXISTS manifest_sequence_number BIGINT NOT NULL DEFAULT 0;

ALTER TABLE notification_webhooks ADD COLUMN IF NOT EXISTS secret TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS agent_oauth_codes (
    code_hash TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    agent_id TEXT NOT NULL REFERENCES agent_identities(id) ON DELETE CASCADE,
    delegating_user_id TEXT NOT NULL DEFAULT '',
    client_id TEXT NOT NULL,
    redirect_uri TEXT NOT NULL,
    code_challenge TEXT NOT NULL,
    code_challenge_method TEXT NOT NULL DEFAULT 'S256',
    scopes_json TEXT NOT NULL DEFAULT '[]',
    expires_at TEXT NOT NULL,
    consumed_at TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_agent_oauth_codes_agent
    ON agent_oauth_codes(agent_id);

CREATE TABLE IF NOT EXISTS agent_oauth_tokens (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    agent_id TEXT NOT NULL REFERENCES agent_identities(id) ON DELETE CASCADE,
    delegating_user_id TEXT NOT NULL DEFAULT '',
    access_token_hash TEXT NOT NULL UNIQUE,
    refresh_token_hash TEXT NOT NULL UNIQUE,
    scopes_json TEXT NOT NULL DEFAULT '[]',
    access_expires_at TEXT NOT NULL,
    refresh_expires_at TEXT NOT NULL,
    rotated_at TEXT NOT NULL DEFAULT '',
    revoked_at TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_agent_oauth_tokens_agent
    ON agent_oauth_tokens(agent_id);

CREATE TABLE IF NOT EXISTS agent_a2a_tasks (
    id TEXT PRIMARY KEY,
    context_id TEXT NOT NULL DEFAULT '',
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    agent_id TEXT NOT NULL,
    changeset_id TEXT NOT NULL DEFAULT '',
    draft_id TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL,
    message TEXT NOT NULL DEFAULT '',
    intent_reason TEXT NOT NULL DEFAULT '',
    status_history_json TEXT NOT NULL DEFAULT '[]',
    history_json TEXT NOT NULL DEFAULT '[]',
    artifacts_json TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_agent_a2a_tasks_ws
    ON agent_a2a_tasks(workspace_id, updated_at DESC);
