CREATE TABLE IF NOT EXISTS adv_eco_power_configs (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	device_id TEXT NOT NULL DEFAULT '*',
	open_time TEXT NOT NULL DEFAULT '08:30',
	close_time TEXT NOT NULL DEFAULT '20:30',
	auto_sunset_dim INTEGER NOT NULL DEFAULT 1,
	night_dim_pct INTEGER NOT NULL DEFAULT 30,
	screen_inches INTEGER NOT NULL DEFAULT 55,
	panel_wattage DOUBLE PRECISION NOT NULL DEFAULT 65,
	protocol TEXT NOT NULL DEFAULT 'auto',
	latitude DOUBLE PRECISION NOT NULL DEFAULT 41.9028,
	longitude DOUBLE PRECISION NOT NULL DEFAULT 12.4964,
	kwh_tariff_eur DOUBLE PRECISION NOT NULL DEFAULT 0.28,
	co2_kg_per_kwh DOUBLE PRECISION NOT NULL DEFAULT 0.256,
	blackout_fallback INTEGER NOT NULL DEFAULT 1,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_adv_eco_power_ws ON adv_eco_power_configs(workspace_id, slug);

CREATE TABLE IF NOT EXISTS adv_eco_power_logs (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	config_id TEXT NOT NULL REFERENCES adv_eco_power_configs(id) ON DELETE CASCADE,
	device_id TEXT NOT NULL DEFAULT '*',
	action TEXT NOT NULL,
	protocol_used TEXT NOT NULL DEFAULT 'blackout_fallback',
	brightness_pct INTEGER NOT NULL DEFAULT 100,
	duration_hours DOUBLE PRECISION NOT NULL DEFAULT 0,
	kwh_saved DOUBLE PRECISION NOT NULL DEFAULT 0,
	eur_saved DOUBLE PRECISION NOT NULL DEFAULT 0,
	co2_kg_saved DOUBLE PRECISION NOT NULL DEFAULT 0,
	fallback_applied INTEGER NOT NULL DEFAULT 0,
	notes TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_adv_eco_power_logs_cfg ON adv_eco_power_logs(config_id, created_at);

CREATE TABLE IF NOT EXISTS adv_comms_bridges (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	provider TEXT NOT NULL DEFAULT 'slack',
	webhook_secret_enc TEXT NOT NULL DEFAULT '',
	feed_url TEXT NOT NULL DEFAULT '',
	auth_token_enc TEXT NOT NULL DEFAULT '',
	emoji_trigger TEXT NOT NULL DEFAULT ':tv:',
	require_moderation INTEGER NOT NULL DEFAULT 0,
	hashtag_routes_json TEXT NOT NULL DEFAULT '{}',
	theme_preset TEXT NOT NULL DEFAULT 'corporate_dark',
	default_duration_sec INTEGER NOT NULL DEFAULT 15,
	auto_expire_days INTEGER NOT NULL DEFAULT 7,
	last_synced_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_adv_comms_bridges_ws ON adv_comms_bridges(workspace_id, slug);

CREATE TABLE IF NOT EXISTS adv_comms_messages (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	bridge_id TEXT NOT NULL REFERENCES adv_comms_bridges(id) ON DELETE CASCADE,
	external_id TEXT NOT NULL DEFAULT '',
	author_name TEXT NOT NULL DEFAULT '',
	channel_name TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	body_text TEXT NOT NULL,
	image_url TEXT NOT NULL DEFAULT '',
	hashtags_json TEXT NOT NULL DEFAULT '[]',
	target_group TEXT NOT NULL DEFAULT '*',
	status TEXT NOT NULL DEFAULT 'approved',
	payload_sha256 TEXT NOT NULL DEFAULT '',
	expires_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_adv_comms_messages_br ON adv_comms_messages(bridge_id, status, created_at);

CREATE TABLE IF NOT EXISTS adv_localizer_slides (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	source_locale TEXT NOT NULL DEFAULT 'en',
	source_title TEXT NOT NULL,
	source_body TEXT NOT NULL,
	source_cta TEXT NOT NULL DEFAULT '',
	target_locales_json TEXT NOT NULL DEFAULT '["en","it","es","fr"]',
	provider TEXT NOT NULL DEFAULT 'byok_ai',
	api_key_enc TEXT NOT NULL DEFAULT '',
	glossary_json TEXT NOT NULL DEFAULT '[]',
	translations_json TEXT NOT NULL DEFAULT '{}',
	rotation_sec INTEGER NOT NULL DEFAULT 8,
	qr_switcher_enabled INTEGER NOT NULL DEFAULT 1,
	qr_override_sec INTEGER NOT NULL DEFAULT 45,
	active_override_locale TEXT NOT NULL DEFAULT '',
	active_override_until TEXT NOT NULL DEFAULT '',
	payload_sha256 TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_adv_localizer_ws ON adv_localizer_slides(workspace_id, slug);

CREATE TABLE IF NOT EXISTS adv_transit_boards (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	gtfs_static_url TEXT NOT NULL DEFAULT '',
	gtfs_rt_url TEXT NOT NULL DEFAULT '',
	latitude DOUBLE PRECISION NOT NULL DEFAULT 45.4642,
	longitude DOUBLE PRECISION NOT NULL DEFAULT 9.19,
	radius_meters INTEGER NOT NULL DEFAULT 500,
	min_walk_minutes INTEGER NOT NULL DEFAULT 2,
	max_lines INTEGER NOT NULL DEFAULT 8,
	multi_stop_enabled INTEGER NOT NULL DEFAULT 1,
	line_filter_json TEXT NOT NULL DEFAULT '[]',
	route_colors_json TEXT NOT NULL DEFAULT '{}',
	theme TEXT NOT NULL DEFAULT 'station_dark',
	cached_board_json TEXT NOT NULL DEFAULT '{}',
	static_fallback_json TEXT NOT NULL DEFAULT '[]',
	payload_sha256 TEXT NOT NULL DEFAULT '',
	last_synced_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_adv_transit_ws ON adv_transit_boards(workspace_id, slug);

CREATE TABLE IF NOT EXISTS adv_web_clippers (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	target_url TEXT NOT NULL,
	hide_cookie_banners INTEGER NOT NULL DEFAULT 1,
	custom_hide_selectors_json TEXT NOT NULL DEFAULT '[]',
	clip_selector TEXT NOT NULL DEFAULT '',
	custom_css TEXT NOT NULL DEFAULT '',
	refresh_interval_min INTEGER NOT NULL DEFAULT 15,
	user_agent_mode TEXT NOT NULL DEFAULT 'desktop',
	failure_threshold INTEGER NOT NULL DEFAULT 3,
	consecutive_failures INTEGER NOT NULL DEFAULT 0,
	snapshot_mime TEXT NOT NULL DEFAULT 'image/svg+xml',
	snapshot_b64 TEXT NOT NULL DEFAULT '',
	snapshot_sha256 TEXT NOT NULL DEFAULT '',
	snapshot_at TEXT NOT NULL DEFAULT '',
	last_http_status INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_adv_clippers_ws ON adv_web_clippers(workspace_id, slug);

CREATE TABLE IF NOT EXISTS adv_scan_kiosks (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	catalog_source_url TEXT NOT NULL DEFAULT '',
	erp_webhook_url TEXT NOT NULL DEFAULT '',
	erp_auth_enc TEXT NOT NULL DEFAULT '',
	display_timeout_sec INTEGER NOT NULL DEFAULT 10,
	theme TEXT NOT NULL DEFAULT 'retail_bright',
	currency TEXT NOT NULL DEFAULT 'EUR',
	play_scan_beep INTEGER NOT NULL DEFAULT 1,
	enable_cross_sell INTEGER NOT NULL DEFAULT 1,
	payload_sha256 TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_adv_scan_kiosks_ws ON adv_scan_kiosks(workspace_id, slug);

CREATE TABLE IF NOT EXISTS adv_scan_products (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	kiosk_id TEXT NOT NULL REFERENCES adv_scan_kiosks(id) ON DELETE CASCADE,
	barcode TEXT NOT NULL,
	sku TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	price_cents INTEGER NOT NULL DEFAULT 0,
	promo_price_cents INTEGER NOT NULL DEFAULT 0,
	stock_qty INTEGER NOT NULL DEFAULT 0,
	image_url TEXT NOT NULL DEFAULT '',
	cross_sell_barcodes_json TEXT NOT NULL DEFAULT '[]',
	updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_adv_scan_products_kiosk_code ON adv_scan_products(kiosk_id, barcode);

CREATE TABLE IF NOT EXISTS adv_scan_events (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	kiosk_id TEXT NOT NULL REFERENCES adv_scan_kiosks(id) ON DELETE CASCADE,
	barcode TEXT NOT NULL,
	found INTEGER NOT NULL DEFAULT 1,
	source_mode TEXT NOT NULL DEFAULT 'offline_cache',
	latency_ms INTEGER NOT NULL DEFAULT 1,
	device_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_adv_scan_events_kiosk ON adv_scan_events(kiosk_id, created_at);

CREATE TABLE IF NOT EXISTS adv_dooh_vast_configs (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	vast_tag_url TEXT NOT NULL,
	loop_every_n INTEGER NOT NULL DEFAULT 4,
	max_duration_sec INTEGER NOT NULL DEFAULT 15,
	floor_cpm DOUBLE PRECISION NOT NULL DEFAULT 2.5,
	blocked_iab_categories_json TEXT NOT NULL DEFAULT '["IAB25","IAB26","gambling","alcohol"]',
	blocked_competitors_json TEXT NOT NULL DEFAULT '[]',
	custom_macros_json TEXT NOT NULL DEFAULT '{}',
	cached_creative_json TEXT NOT NULL DEFAULT '{}',
	payload_sha256 TEXT NOT NULL DEFAULT '',
	last_fetched_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_adv_dooh_vast_ws ON adv_dooh_vast_configs(workspace_id, slug);

CREATE TABLE IF NOT EXISTS adv_dooh_impressions (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	config_id TEXT NOT NULL REFERENCES adv_dooh_vast_configs(id) ON DELETE CASCADE,
	creative_id TEXT NOT NULL DEFAULT '',
	ad_title TEXT NOT NULL DEFAULT '',
	iab_category TEXT NOT NULL DEFAULT '',
	device_id TEXT NOT NULL DEFAULT '',
	duration_sec INTEGER NOT NULL DEFAULT 0,
	cpm_value DOUBLE PRECISION NOT NULL DEFAULT 0,
	vast_beacon_fired INTEGER NOT NULL DEFAULT 1,
	pop_verified INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_adv_dooh_imp_cfg ON adv_dooh_impressions(config_id, created_at);

CREATE TABLE IF NOT EXISTS adv_hours_duty_configs (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	country_code TEXT NOT NULL DEFAULT 'IT',
	timezone TEXT NOT NULL DEFAULT 'Europe/Rome',
	weekly_hours_json TEXT NOT NULL DEFAULT '{}',
	holidays_json TEXT NOT NULL DEFAULT '[]',
	closures_json TEXT NOT NULL DEFAULT '[]',
	open_playlist_id TEXT NOT NULL DEFAULT '',
	closed_playlist_id TEXT NOT NULL DEFAULT '',
	fallback_venue_name TEXT NOT NULL DEFAULT '',
	fallback_address TEXT NOT NULL DEFAULT '',
	fallback_lat DOUBLE PRECISION NOT NULL DEFAULT 45.4642,
	fallback_lon DOUBLE PRECISION NOT NULL DEFAULT 9.19,
	duty_roster_url TEXT NOT NULL DEFAULT '',
	closed_headline TEXT NOT NULL DEFAULT '',
	payload_sha256 TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_adv_hours_duty_ws ON adv_hours_duty_configs(workspace_id, slug);

CREATE TABLE IF NOT EXISTS adv_hours_duty_rosters (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	config_id TEXT NOT NULL REFERENCES adv_hours_duty_configs(id) ON DELETE CASCADE,
	duty_date TEXT NOT NULL,
	venue_name TEXT NOT NULL,
	address TEXT NOT NULL,
	phone TEXT NOT NULL DEFAULT '',
	latitude DOUBLE PRECISION NOT NULL DEFAULT 0,
	longitude DOUBLE PRECISION NOT NULL DEFAULT 0,
	open_hours TEXT NOT NULL DEFAULT '00:00-24:00',
	created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_adv_hours_roster_cfg_date ON adv_hours_duty_rosters(config_id, duty_date);
