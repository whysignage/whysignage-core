ALTER TABLE menu_venues ADD COLUMN IF NOT EXISTS order_qr_mode TEXT NOT NULL DEFAULT 'one_time_display';
ALTER TABLE menu_venues ADD COLUMN IF NOT EXISTS order_qr_ttl_sec INTEGER NOT NULL DEFAULT 180;
ALTER TABLE menu_venues ADD COLUMN IF NOT EXISTS order_session_ttl_sec INTEGER NOT NULL DEFAULT 900;
ALTER TABLE menu_venues ADD COLUMN IF NOT EXISTS static_access_token TEXT NOT NULL DEFAULT '';

ALTER TABLE queue_locations ADD COLUMN IF NOT EXISTS qr_security_mode TEXT NOT NULL DEFAULT 'one_time_display';
ALTER TABLE queue_locations ADD COLUMN IF NOT EXISTS static_access_token TEXT NOT NULL DEFAULT '';

ALTER TABLE qr_campaigns ADD COLUMN IF NOT EXISTS qr_mode TEXT NOT NULL DEFAULT 'static_revocable';
ALTER TABLE qr_campaigns ADD COLUMN IF NOT EXISTS one_time_ttl_sec INTEGER NOT NULL DEFAULT 180;
ALTER TABLE qr_campaigns ADD COLUMN IF NOT EXISTS revoked_version INTEGER NOT NULL DEFAULT 1;

ALTER TABLE ops_meeting_rooms ADD COLUMN IF NOT EXISTS qr_mode TEXT NOT NULL DEFAULT 'one_time_display';

ALTER TABLE adv_localizer_slides ADD COLUMN IF NOT EXISTS qr_mode TEXT NOT NULL DEFAULT 'one_time_display';

CREATE TABLE IF NOT EXISTS qr_ephemeral_tokens (
	token TEXT PRIMARY KEY,
	scope TEXT NOT NULL,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	resource_id TEXT NOT NULL,
	resource_slug TEXT NOT NULL DEFAULT '',
	screen_id TEXT NOT NULL DEFAULT 'default',
	table_code TEXT NOT NULL DEFAULT '',
	locale TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'active',
	claim_token TEXT NOT NULL DEFAULT '',
	issued_at TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	claimed_at TEXT NOT NULL DEFAULT '',
	consumed_at TEXT NOT NULL DEFAULT '',
	claim_expires_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_qr_ephemeral_screen ON qr_ephemeral_tokens(scope, resource_id, screen_id, status);
CREATE INDEX IF NOT EXISTS idx_qr_ephemeral_claim ON qr_ephemeral_tokens(claim_token);
CREATE INDEX IF NOT EXISTS idx_qr_ephemeral_expires ON qr_ephemeral_tokens(expires_at);
