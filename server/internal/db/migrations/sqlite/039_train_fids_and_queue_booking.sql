CREATE TABLE IF NOT EXISTS train_boards (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	slug TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	station_code TEXT NOT NULL,
	station_name TEXT NOT NULL DEFAULT '',
	country TEXT NOT NULL DEFAULT '',
	operator_name TEXT NOT NULL DEFAULT '',
	timezone TEXT NOT NULL DEFAULT 'Europe/Rome',
	direction TEXT NOT NULL DEFAULT 'departures',
	provider TEXT NOT NULL DEFAULT 'demo',
	api_key_enc TEXT NOT NULL DEFAULT '',
	api_client_id TEXT NOT NULL DEFAULT '',
	custom_feed_url TEXT NOT NULL DEFAULT '',
	display_style TEXT NOT NULL DEFAULT 'splitflap',
	theme TEXT NOT NULL DEFAULT 'solari-classic',
	accent_color TEXT NOT NULL DEFAULT '#f59e0b',
	background_color TEXT NOT NULL DEFAULT '#090b0f',
	hotel_name TEXT NOT NULL DEFAULT '',
	hotel_transfer_note TEXT NOT NULL DEFAULT '',
	default_locale TEXT NOT NULL DEFAULT 'it',
	max_rows INTEGER NOT NULL DEFAULT 12,
	rotation_sec INTEGER NOT NULL DEFAULT 15,
	enable_flap_sound INTEGER NOT NULL DEFAULT 0,
	columns_json TEXT NOT NULL DEFAULT '["time","train","destination","platform","status"]',
	cache_ttl_sec INTEGER NOT NULL DEFAULT 180,
	cached_snapshot_json TEXT NOT NULL DEFAULT '{}',
	payload_sha256 TEXT NOT NULL DEFAULT '',
	last_fetched_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS train_manual_entries (
	id TEXT PRIMARY KEY,
	board_id TEXT NOT NULL REFERENCES train_boards(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	direction TEXT NOT NULL DEFAULT 'departures',
	train_number TEXT NOT NULL,
	train_category TEXT NOT NULL DEFAULT 'REG',
	operator TEXT NOT NULL DEFAULT '',
	destination TEXT NOT NULL,
	station_code TEXT NOT NULL DEFAULT '',
	scheduled_time TEXT NOT NULL,
	estimated_time TEXT NOT NULL DEFAULT '',
	platform TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'ON TIME',
	delay_minutes INTEGER NOT NULL DEFAULT 0,
	notes TEXT NOT NULL DEFAULT '',
	active INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS queue_booking_configs (
	location_id TEXT PRIMARY KEY REFERENCES queue_locations(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	enabled INTEGER NOT NULL DEFAULT 0,
	booking_mode TEXT NOT NULL DEFAULT 'time_window',
	slot_duration_min INTEGER NOT NULL DEFAULT 30,
	buffer_min INTEGER NOT NULL DEFAULT 0,
	max_bookings_per_slot INTEGER NOT NULL DEFAULT 1,
	min_notice_min INTEGER NOT NULL DEFAULT 30,
	max_advance_days INTEGER NOT NULL DEFAULT 30,
	checkin_window_before_min INTEGER NOT NULL DEFAULT 30,
	checkin_window_after_min INTEGER NOT NULL DEFAULT 15,
	weekly_schedule_json TEXT NOT NULL DEFAULT '[]',
	allowed_embed_origins TEXT NOT NULL DEFAULT '',
	require_app_signature INTEGER NOT NULL DEFAULT 0,
	embed_hmac_secret_enc TEXT NOT NULL DEFAULT '',
	auto_confirm INTEGER NOT NULL DEFAULT 1,
	require_email INTEGER NOT NULL DEFAULT 1,
	require_phone INTEGER NOT NULL DEFAULT 0,
	privacy_notice_url TEXT NOT NULL DEFAULT '',
	welcome_note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS queue_calendar_exceptions (
	id TEXT PRIMARY KEY,
	location_id TEXT NOT NULL REFERENCES queue_locations(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	exception_date TEXT NOT NULL,
	is_closed INTEGER NOT NULL DEFAULT 1,
	custom_ranges_json TEXT NOT NULL DEFAULT '[]',
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(location_id, exception_date)
);

CREATE TABLE IF NOT EXISTS queue_appointments (
	id TEXT PRIMARY KEY,
	location_id TEXT NOT NULL REFERENCES queue_locations(id) ON DELETE CASCADE,
	service_id TEXT NOT NULL REFERENCES queue_services(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	reference_code TEXT NOT NULL UNIQUE,
	manage_token TEXT NOT NULL UNIQUE,
	appointment_date TEXT NOT NULL,
	slot_start TEXT NOT NULL,
	slot_end TEXT NOT NULL,
	booking_mode TEXT NOT NULL DEFAULT 'time_window',
	status TEXT NOT NULL DEFAULT 'confirmed',
	customer_name TEXT NOT NULL,
	customer_email TEXT NOT NULL DEFAULT '',
	customer_phone TEXT NOT NULL DEFAULT '',
	customer_note TEXT NOT NULL DEFAULT '',
	locale TEXT NOT NULL DEFAULT 'it',
	source TEXT NOT NULL DEFAULT 'web',
	external_ref TEXT NOT NULL DEFAULT '',
	ticket_id TEXT NOT NULL DEFAULT '',
	checked_in_at TEXT NOT NULL DEFAULT '',
	cancelled_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_train_boards_ws ON train_boards(workspace_id, slug);
CREATE INDEX IF NOT EXISTS idx_train_manual_board ON train_manual_entries(board_id, scheduled_time);
CREATE INDEX IF NOT EXISTS idx_qbook_exc_loc_date ON queue_calendar_exceptions(location_id, exception_date);
CREATE INDEX IF NOT EXISTS idx_qbook_appt_loc_slot ON queue_appointments(location_id, appointment_date, slot_start, status);
CREATE INDEX IF NOT EXISTS idx_qbook_appt_token ON queue_appointments(manage_token);
CREATE INDEX IF NOT EXISTS idx_qbook_appt_ref ON queue_appointments(reference_code);
