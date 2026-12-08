CREATE TABLE IF NOT EXISTS ai_provider_connections (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	provider_type TEXT NOT NULL,
	auth_mode TEXT NOT NULL DEFAULT 'api_key',
	api_key_enc TEXT NOT NULL DEFAULT '',
	oauth_client_id TEXT NOT NULL DEFAULT '',
	oauth_client_secret_enc TEXT NOT NULL DEFAULT '',
	oauth_access_token_enc TEXT NOT NULL DEFAULT '',
	oauth_refresh_token_enc TEXT NOT NULL DEFAULT '',
	oauth_token_expires_at TEXT NOT NULL DEFAULT '',
	oauth_auth_url TEXT NOT NULL DEFAULT '',
	oauth_token_url TEXT NOT NULL DEFAULT '',
	oauth_scope TEXT NOT NULL DEFAULT '',
	service_account_json_enc TEXT NOT NULL DEFAULT '',
	project_id TEXT NOT NULL DEFAULT '',
	region TEXT NOT NULL DEFAULT '',
	endpoint_url TEXT NOT NULL DEFAULT '',
	default_model TEXT NOT NULL DEFAULT '',
	org_id TEXT NOT NULL DEFAULT '',
	daily_limit INTEGER NOT NULL DEFAULT 0,
	monthly_limit INTEGER NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	is_default INTEGER NOT NULL DEFAULT 0,
	last_tested_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS ai_oauth_states (
	state TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	connection_id TEXT NOT NULL REFERENCES ai_provider_connections(id) ON DELETE CASCADE,
	code_verifier TEXT NOT NULL,
	redirect_uri TEXT NOT NULL,
	created_by TEXT NOT NULL DEFAULT '',
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS ai_generations (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	connection_id TEXT NOT NULL,
	provider_type TEXT NOT NULL,
	model TEXT NOT NULL,
	mode TEXT NOT NULL DEFAULT 'text2img',
	prompt TEXT NOT NULL,
	negative_prompt TEXT NOT NULL DEFAULT '',
	style_preset TEXT NOT NULL DEFAULT '',
	aspect_ratio TEXT NOT NULL DEFAULT '16:9',
	target_width INTEGER NOT NULL DEFAULT 1920,
	target_height INTEGER NOT NULL DEFAULT 1080,
	fit_exact_canvas INTEGER NOT NULL DEFAULT 1,
	strength DOUBLE PRECISION NOT NULL DEFAULT 0.65,
	source_media_id TEXT NOT NULL DEFAULT '',
	output_media_id TEXT NOT NULL DEFAULT '',
	output_sha256 TEXT NOT NULL DEFAULT '',
	output_mime_type TEXT NOT NULL DEFAULT '',
	output_bytes BIGINT NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'completed',
	error_message TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_ai_connections_ws ON ai_provider_connections(workspace_id, enabled);
CREATE INDEX IF NOT EXISTS idx_ai_generations_ws ON ai_generations(workspace_id, created_at);
CREATE INDEX IF NOT EXISTS idx_ai_generations_conn ON ai_generations(connection_id, created_at);
