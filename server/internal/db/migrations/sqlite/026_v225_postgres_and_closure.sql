ALTER TABLE display_outputs ADD COLUMN connected INTEGER NOT NULL DEFAULT 1;
ALTER TABLE display_outputs ADD COLUMN detected_resolution TEXT NOT NULL DEFAULT '';
ALTER TABLE display_outputs ADD COLUMN refresh_hz INTEGER NOT NULL DEFAULT 60;
ALTER TABLE display_outputs ADD COLUMN last_seen_at TEXT NOT NULL DEFAULT '';
ALTER TABLE auth_web_sources ADD COLUMN session_cookies_encrypted TEXT NOT NULL DEFAULT '';
