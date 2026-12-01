-- v2.24: Core Spec v1.4 & Addendum Hardening (per-user UI mode, retention GC, media approval/tracking, display_output playlist)

ALTER TABLE users ADD COLUMN ui_mode TEXT NOT NULL DEFAULT '';
ALTER TABLE workspaces ADD COLUMN retention_days INTEGER NOT NULL DEFAULT 30;
ALTER TABLE media_assets ADD COLUMN approval_status TEXT NOT NULL DEFAULT 'approved';
ALTER TABLE media_assets ADD COLUMN impression_urls_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE media_assets ADD COLUMN nurl TEXT NOT NULL DEFAULT '';
ALTER TABLE display_outputs ADD COLUMN playlist_id TEXT NOT NULL DEFAULT '';
