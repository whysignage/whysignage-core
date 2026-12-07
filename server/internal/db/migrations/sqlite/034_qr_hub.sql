CREATE TABLE IF NOT EXISTS qr_campaigns (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	short_code TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	target_type TEXT NOT NULL DEFAULT 'url',
	target_url TEXT NOT NULL DEFAULT '',
	content_kind TEXT NOT NULL DEFAULT '',
	content_ref TEXT NOT NULL DEFAULT '',
	wifi_ssid TEXT NOT NULL DEFAULT '',
	wifi_password TEXT NOT NULL DEFAULT '',
	wifi_encryption TEXT NOT NULL DEFAULT 'WPA',
	wifi_hidden INTEGER NOT NULL DEFAULT 0,
	vcard_json TEXT NOT NULL DEFAULT '{}',
	form_schema_json TEXT NOT NULL DEFAULT '{}',
	utm_source TEXT NOT NULL DEFAULT '',
	utm_medium TEXT NOT NULL DEFAULT '',
	utm_campaign TEXT NOT NULL DEFAULT '',
	active INTEGER NOT NULL DEFAULT 1,
	expires_at TEXT NOT NULL DEFAULT '',
	foreground_color TEXT NOT NULL DEFAULT '#0f172a',
	background_color TEXT NOT NULL DEFAULT '#ffffff',
	display_title TEXT NOT NULL DEFAULT '',
	display_subtitle TEXT NOT NULL DEFAULT '',
	default_locale TEXT NOT NULL DEFAULT 'it',
	public_base_url TEXT NOT NULL DEFAULT '',
	total_scans INTEGER NOT NULL DEFAULT 0,
	last_scanned_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS qr_scan_events (
	id TEXT PRIMARY KEY,
	campaign_id TEXT NOT NULL REFERENCES qr_campaigns(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	scan_date TEXT NOT NULL,
	scan_hour TEXT NOT NULL,
	ip_hash TEXT NOT NULL,
	os_family TEXT NOT NULL DEFAULT 'Other',
	referer TEXT NOT NULL DEFAULT '',
	locale TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS qr_form_submissions (
	id TEXT PRIMARY KEY,
	campaign_id TEXT NOT NULL REFERENCES qr_campaigns(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL DEFAULT '',
	email TEXT NOT NULL DEFAULT '',
	phone TEXT NOT NULL DEFAULT '',
	company TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	consent INTEGER NOT NULL DEFAULT 0,
	extra_json TEXT NOT NULL DEFAULT '{}',
	locale TEXT NOT NULL DEFAULT 'it',
	ip_hash TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_qr_campaigns_ws ON qr_campaigns(workspace_id, short_code);
CREATE INDEX IF NOT EXISTS idx_qr_scans_campaign ON qr_scan_events(campaign_id, scan_date);
CREATE INDEX IF NOT EXISTS idx_qr_submissions_campaign ON qr_form_submissions(campaign_id, created_at);
