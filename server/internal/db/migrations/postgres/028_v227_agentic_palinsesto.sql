CREATE TABLE IF NOT EXISTS agent_identities (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	token_prefix TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	signing_secret_enc TEXT NOT NULL DEFAULT '',
	require_signature BOOLEAN NOT NULL DEFAULT FALSE,
	scopes_json TEXT NOT NULL DEFAULT '["agent.read","palinsesto.simulate","palinsesto.stage"]',
	autonomy_mode TEXT NOT NULL DEFAULT 'approval_required',
	allowed_group_ids_json TEXT NOT NULL DEFAULT '[]',
	allowed_tag_expr TEXT NOT NULL DEFAULT '',
	max_affected_devices INTEGER NOT NULL DEFAULT 50,
	rate_limit_rpm INTEGER NOT NULL DEFAULT 60,
	daily_mutation_quota INTEGER NOT NULL DEFAULT 100,
	expires_at TEXT NOT NULL DEFAULT '',
	revoked_at TEXT NOT NULL DEFAULT '',
	last_used_at TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS agent_changesets (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	agent_id TEXT NOT NULL REFERENCES agent_identities(id) ON DELETE CASCADE,
	agent_name TEXT NOT NULL,
	protocol TEXT NOT NULL DEFAULT 'mcp',
	idempotency_key TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	rationale TEXT NOT NULL DEFAULT '',
	operations_json TEXT NOT NULL,
	plan_hash TEXT NOT NULL,
	simulation_json TEXT NOT NULL DEFAULT '{}',
	rollback_snapshot_json TEXT NOT NULL DEFAULT '{}',
	status TEXT NOT NULL DEFAULT 'staged',
	approval_request_id TEXT NOT NULL DEFAULT '',
	affected_devices INTEGER NOT NULL DEFAULT 0,
	committed_at TEXT NOT NULL DEFAULT '',
	rolled_back_at TEXT NOT NULL DEFAULT '',
	error_message TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS agent_action_logs (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	agent_id TEXT NOT NULL DEFAULT '',
	agent_name TEXT NOT NULL DEFAULT '',
	session_id TEXT NOT NULL DEFAULT '',
	protocol TEXT NOT NULL DEFAULT 'mcp',
	method TEXT NOT NULL,
	changeset_id TEXT NOT NULL DEFAULT '',
	decision TEXT NOT NULL,
	reason TEXT NOT NULL DEFAULT '',
	affected_devices INTEGER NOT NULL DEFAULT 0,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS agents_frozen BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_agent_changesets_ws_created ON agent_changesets(workspace_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_changesets_idemp ON agent_changesets(workspace_id, agent_id, idempotency_key);
CREATE INDEX IF NOT EXISTS idx_agent_action_logs_ws_created ON agent_action_logs(workspace_id, created_at DESC);
