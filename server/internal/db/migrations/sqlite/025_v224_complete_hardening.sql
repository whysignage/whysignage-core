-- v2.24: Complete Spec v1.4 & Addendum Hardening (per-user UI mode, retention GC, media approval/DOOH tracking, display_output playlist, authweb scripting, SAML replay guard)

ALTER TABLE users ADD COLUMN ui_mode TEXT NOT NULL DEFAULT '';
ALTER TABLE workspaces ADD COLUMN retention_days INTEGER NOT NULL DEFAULT 30;
ALTER TABLE media_assets ADD COLUMN approval_status TEXT NOT NULL DEFAULT 'approved';
ALTER TABLE media_assets ADD COLUMN impression_urls_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE media_assets ADD COLUMN nurl TEXT NOT NULL DEFAULT '';
ALTER TABLE display_outputs ADD COLUMN playlist_id TEXT NOT NULL DEFAULT '';
ALTER TABLE auth_web_sources ADD COLUMN script_steps_json TEXT NOT NULL DEFAULT '[]';

CREATE TABLE IF NOT EXISTS consumed_saml_assertions (
    assertion_id TEXT PRIMARY KEY,
    expires_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_consumed_saml_expires ON consumed_saml_assertions(expires_at);
