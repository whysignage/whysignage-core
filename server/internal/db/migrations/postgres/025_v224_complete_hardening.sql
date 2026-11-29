-- v2.24: Complete Spec v1.4 & Addendum Hardening (PostgreSQL)

ALTER TABLE users ADD COLUMN IF NOT EXISTS ui_mode TEXT NOT NULL DEFAULT '';
ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS retention_days INTEGER NOT NULL DEFAULT 30;
ALTER TABLE media_assets ADD COLUMN IF NOT EXISTS approval_status TEXT NOT NULL DEFAULT 'approved';
ALTER TABLE media_assets ADD COLUMN IF NOT EXISTS impression_urls_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE media_assets ADD COLUMN IF NOT EXISTS nurl TEXT NOT NULL DEFAULT '';
ALTER TABLE display_outputs ADD COLUMN IF NOT EXISTS playlist_id TEXT NOT NULL DEFAULT '';
ALTER TABLE auth_web_sources ADD COLUMN IF NOT EXISTS script_steps_json TEXT NOT NULL DEFAULT '[]';

CREATE TABLE IF NOT EXISTS consumed_saml_assertions (
    assertion_id TEXT PRIMARY KEY,
    expires_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_consumed_saml_expires ON consumed_saml_assertions(expires_at);
