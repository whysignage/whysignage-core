CREATE TABLE IF NOT EXISTS workspace_auth_policies (
  workspace_id TEXT PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
  allow_password_reset BOOLEAN NOT NULL DEFAULT TRUE,
  allow_user_registration BOOLEAN NOT NULL DEFAULT FALSE,
  registration_default_role TEXT NOT NULL DEFAULT 'viewer',
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS auth_password_reset_tokens (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  token_hash TEXT NOT NULL UNIQUE,
  initiated_by TEXT NOT NULL DEFAULT 'self',
  request_ip TEXT NOT NULL DEFAULT '',
  expires_at TEXT NOT NULL,
  used_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_auth_pw_reset_user_id ON auth_password_reset_tokens(user_id);

CREATE TABLE IF NOT EXISTS auth_user_registration_tokens (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  email TEXT NOT NULL,
  name TEXT NOT NULL,
  locale TEXT NOT NULL DEFAULT 'en',
  role TEXT NOT NULL DEFAULT 'viewer',
  token_hash TEXT NOT NULL UNIQUE,
  request_ip TEXT NOT NULL DEFAULT '',
  expires_at TEXT NOT NULL,
  used_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_auth_reg_tokens_ws_email ON auth_user_registration_tokens(workspace_id, email);

CREATE TABLE IF NOT EXISTS user_security_state (
  user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  session_version INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL
);
