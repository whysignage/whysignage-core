CREATE TABLE IF NOT EXISTS workspace_entitlements (
	workspace_id TEXT PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
	deployment_mode TEXT NOT NULL DEFAULT 'self_hosted',
	plan_tier TEXT NOT NULL DEFAULT 'free_selfhosted',
	active_addons_json TEXT NOT NULL DEFAULT '[]',
	override_flags_json TEXT NOT NULL DEFAULT '{}',
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS ops_sheets_feeds (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	source_url TEXT NOT NULL,
	source_format TEXT NOT NULL DEFAULT 'csv',
	auth_header_enc TEXT NOT NULL DEFAULT '',
	theme_preset TEXT NOT NULL DEFAULT 'clean_light',
	hide_out_of_stock INTEGER NOT NULL DEFAULT 1,
	stock_column TEXT NOT NULL DEFAULT 'stato',
	refresh_interval_sec INTEGER NOT NULL DEFAULT 300,
	pagination_sec INTEGER NOT NULL DEFAULT 10,
	column_mapping_json TEXT NOT NULL DEFAULT '{}',
	conditional_rules_json TEXT NOT NULL DEFAULT '[]',
	custom_css TEXT NOT NULL DEFAULT '',
	cached_rows_json TEXT NOT NULL DEFAULT '[]',
	payload_sha256 TEXT NOT NULL DEFAULT '',
	last_synced_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ops_sheets_ws ON ops_sheets_feeds(workspace_id, slug);

CREATE TABLE IF NOT EXISTS ops_auth_proxies (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	target_url TEXT NOT NULL,
	auth_type TEXT NOT NULL DEFAULT 'bearer',
	header_name TEXT NOT NULL DEFAULT 'Authorization',
	secret_enc TEXT NOT NULL DEFAULT '',
	extra_headers_enc TEXT NOT NULL DEFAULT '',
	login_steps_json TEXT NOT NULL DEFAULT '[]',
	crop_rect_selector TEXT NOT NULL DEFAULT '',
	refresh_interval_sec INTEGER NOT NULL DEFAULT 300,
	strip_frame_headers INTEGER NOT NULL DEFAULT 1,
	fallback_media_id TEXT NOT NULL DEFAULT '',
	snapshot_b64 TEXT NOT NULL DEFAULT '',
	snapshot_sha256 TEXT NOT NULL DEFAULT '',
	snapshot_at TEXT NOT NULL DEFAULT '',
	alert_on_error INTEGER NOT NULL DEFAULT 1,
	last_status_code INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ops_auth_proxies_ws ON ops_auth_proxies(workspace_id, slug);

CREATE TABLE IF NOT EXISTS ops_meeting_rooms (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	room_code TEXT NOT NULL DEFAULT '',
	ics_url TEXT NOT NULL DEFAULT '',
	auth_header_enc TEXT NOT NULL DEFAULT '',
	theme TEXT NOT NULL DEFAULT 'classic_green_red',
	privacy_mode INTEGER NOT NULL DEFAULT 0,
	qr_instant_book INTEGER NOT NULL DEFAULT 1,
	auto_release_min INTEGER NOT NULL DEFAULT 10,
	work_hours_start TEXT NOT NULL DEFAULT '08:00',
	work_hours_end TEXT NOT NULL DEFAULT '20:00',
	logo_url TEXT NOT NULL DEFAULT '',
	cached_events_json TEXT NOT NULL DEFAULT '[]',
	payload_sha256 TEXT NOT NULL DEFAULT '',
	last_synced_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ops_rooms_ws ON ops_meeting_rooms(workspace_id, slug);

CREATE TABLE IF NOT EXISTS ops_room_bookings (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	room_id TEXT NOT NULL REFERENCES ops_meeting_rooms(id) ON DELETE CASCADE,
	title TEXT NOT NULL,
	booked_by TEXT NOT NULL DEFAULT '',
	start_utc TEXT NOT NULL,
	end_utc TEXT NOT NULL,
	duration_min INTEGER NOT NULL DEFAULT 30,
	status TEXT NOT NULL DEFAULT 'confirmed',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ops_room_bookings_room ON ops_room_bookings(room_id, start_utc);

CREATE TABLE IF NOT EXISTS ops_emergency_presets (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	headline TEXT NOT NULL,
	message TEXT NOT NULL DEFAULT '',
	severity TEXT NOT NULL DEFAULT 'Extreme',
	bg_color TEXT NOT NULL DEFAULT '#b91c1c',
	audio_asset_id TEXT NOT NULL DEFAULT '',
	mute_radio INTEGER NOT NULL DEFAULT 1,
	auto_expire_min INTEGER NOT NULL DEFAULT 60,
	target_group_ids_json TEXT NOT NULL DEFAULT '[]',
	webhook_secret_enc TEXT NOT NULL DEFAULT '',
	cap_feed_url TEXT NOT NULL DEFAULT '',
	cap_min_severity TEXT NOT NULL DEFAULT 'Severe',
	mqtt_topic TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ops_emergency_presets_ws ON ops_emergency_presets(workspace_id);

CREATE TABLE IF NOT EXISTS ops_emergency_logs (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	preset_id TEXT NOT NULL DEFAULT '',
	override_id TEXT NOT NULL DEFAULT '',
	trigger_source TEXT NOT NULL DEFAULT 'manual',
	triggered_by TEXT NOT NULL DEFAULT '',
	severity TEXT NOT NULL DEFAULT 'Extreme',
	headline TEXT NOT NULL,
	message TEXT NOT NULL DEFAULT '',
	target_scope TEXT NOT NULL DEFAULT '*',
	mute_radio INTEGER NOT NULL DEFAULT 1,
	status TEXT NOT NULL DEFAULT 'active',
	activated_at TEXT NOT NULL,
	cleared_at TEXT NOT NULL DEFAULT '',
	cleared_by TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_ops_emergency_logs_ws ON ops_emergency_logs(workspace_id, activated_at);

CREATE TABLE IF NOT EXISTS ops_store_remotes (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	short_token TEXT NOT NULL UNIQUE,
	target_type TEXT NOT NULL DEFAULT 'group',
	target_id TEXT NOT NULL DEFAULT '*',
	presets_json TEXT NOT NULL DEFAULT '[]',
	allow_custom_text INTEGER NOT NULL DEFAULT 1,
	active_hours_start TEXT NOT NULL DEFAULT '',
	active_hours_end TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ops_store_remotes_ws ON ops_store_remotes(workspace_id, short_token);

CREATE TABLE IF NOT EXISTS ops_remote_pins (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	remote_id TEXT NOT NULL REFERENCES ops_store_remotes(id) ON DELETE CASCADE,
	label TEXT NOT NULL,
	pin_hash TEXT NOT NULL,
	role_tag TEXT NOT NULL DEFAULT 'staff',
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ops_remote_pins_remote ON ops_remote_pins(remote_id);

CREATE TABLE IF NOT EXISTS ops_remote_audit_logs (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	remote_id TEXT NOT NULL REFERENCES ops_store_remotes(id) ON DELETE CASCADE,
	pin_id TEXT NOT NULL DEFAULT '',
	pin_label TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	message TEXT NOT NULL DEFAULT '',
	override_id TEXT NOT NULL DEFAULT '',
	duration_min INTEGER NOT NULL DEFAULT 0,
	client_ip TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ops_remote_audit_remote ON ops_remote_audit_logs(remote_id, created_at);

CREATE TABLE IF NOT EXISTS ops_review_sources (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	provider TEXT NOT NULL DEFAULT 'manual',
	place_id TEXT NOT NULL DEFAULT '',
	feed_url TEXT NOT NULL DEFAULT '',
	api_key_enc TEXT NOT NULL DEFAULT '',
	min_stars INTEGER NOT NULL DEFAULT 4,
	exclude_keywords TEXT NOT NULL DEFAULT '',
	max_items INTEGER NOT NULL DEFAULT 20,
	dwell_sec INTEGER NOT NULL DEFAULT 8,
	layout TEXT NOT NULL DEFAULT 'horizontal',
	review_cta_url TEXT NOT NULL DEFAULT '',
	auto_sync_daily INTEGER NOT NULL DEFAULT 1,
	show_avg_badge INTEGER NOT NULL DEFAULT 1,
	last_synced_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ops_review_sources_ws ON ops_review_sources(workspace_id, slug);

CREATE TABLE IF NOT EXISTS ops_reviews (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	source_id TEXT NOT NULL REFERENCES ops_review_sources(id) ON DELETE CASCADE,
	external_id TEXT NOT NULL DEFAULT '',
	author_name TEXT NOT NULL,
	rating INTEGER NOT NULL DEFAULT 5,
	comment TEXT NOT NULL DEFAULT '',
	published_at TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'approved',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ops_reviews_source ON ops_reviews(source_id, status, rating);

CREATE TABLE IF NOT EXISTS ops_sponsor_campaigns (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	sponsor_name TEXT NOT NULL,
	campaign_tag TEXT NOT NULL,
	media_id TEXT NOT NULL DEFAULT '',
	guaranteed_plays_per_hour INTEGER NOT NULL DEFAULT 6,
	sov_weight_pct INTEGER NOT NULL DEFAULT 20,
	loop_every_n INTEGER NOT NULL DEFAULT 3,
	start_date TEXT NOT NULL DEFAULT '',
	end_date TEXT NOT NULL DEFAULT '',
	report_token TEXT NOT NULL UNIQUE,
	white_label_brand TEXT NOT NULL DEFAULT '',
	alert_under_delivery INTEGER NOT NULL DEFAULT 1,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ops_sponsor_campaigns_ws ON ops_sponsor_campaigns(workspace_id, report_token);

CREATE TABLE IF NOT EXISTS ops_weather_triggers (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	weather_config_id TEXT NOT NULL DEFAULT '',
	device_id TEXT NOT NULL DEFAULT '*',
	playlist_id TEXT NOT NULL DEFAULT '',
	media_id TEXT NOT NULL DEFAULT '',
	logic_op TEXT NOT NULL DEFAULT 'AND',
	activate_conditions_json TEXT NOT NULL DEFAULT '[]',
	deactivate_conditions_json TEXT NOT NULL DEFAULT '[]',
	hysteresis_hold_min INTEGER NOT NULL DEFAULT 30,
	valid_hours_start TEXT NOT NULL DEFAULT '',
	valid_hours_end TEXT NOT NULL DEFAULT '',
	priority INTEGER NOT NULL DEFAULT 10,
	enabled INTEGER NOT NULL DEFAULT 1,
	is_active INTEGER NOT NULL DEFAULT 0,
	last_activated_at TEXT NOT NULL DEFAULT '',
	last_evaluated_at TEXT NOT NULL DEFAULT '',
	active_override_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ops_weather_triggers_ws ON ops_weather_triggers(workspace_id, enabled);

CREATE TABLE IF NOT EXISTS ops_weather_trigger_logs (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	trigger_id TEXT NOT NULL REFERENCES ops_weather_triggers(id) ON DELETE CASCADE,
	event TEXT NOT NULL,
	temp_c DOUBLE PRECISION NOT NULL DEFAULT 0,
	condition TEXT NOT NULL DEFAULT '',
	precip_mm DOUBLE PRECISION NOT NULL DEFAULT 0,
	wind_kmh DOUBLE PRECISION NOT NULL DEFAULT 0,
	uv_index DOUBLE PRECISION NOT NULL DEFAULT 0,
	details TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ops_weather_trigger_logs_tr ON ops_weather_trigger_logs(trigger_id, created_at);
