CREATE TABLE IF NOT EXISTS queue_locations (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	slug TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	timezone TEXT NOT NULL DEFAULT 'Europe/Rome',
	default_locale TEXT NOT NULL DEFAULT 'it',
	status TEXT NOT NULL DEFAULT 'open',
	max_waiting INTEGER NOT NULL DEFAULT 0,
	avg_service_sec INTEGER NOT NULL DEFAULT 240,
	require_qr_token INTEGER NOT NULL DEFAULT 0,
	qr_rotation_sec INTEGER NOT NULL DEFAULT 120,
	enable_sound INTEGER NOT NULL DEFAULT 1,
	enable_tts INTEGER NOT NULL DEFAULT 0,
	voice_locale TEXT NOT NULL DEFAULT 'it',
	accent_color TEXT NOT NULL DEFAULT '#2563eb',
	welcome_message TEXT NOT NULL DEFAULT '',
	board_footer TEXT NOT NULL DEFAULT '',
	auto_reset_daily INTEGER NOT NULL DEFAULT 1,
	public_base_url TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS queue_services (
	id TEXT PRIMARY KEY,
	location_id TEXT NOT NULL REFERENCES queue_locations(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	code TEXT NOT NULL,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	color TEXT NOT NULL DEFAULT '#2563eb',
	priority_weight INTEGER NOT NULL DEFAULT 0,
	estimated_service_sec INTEGER NOT NULL DEFAULT 240,
	active INTEGER NOT NULL DEFAULT 1,
	sort_order INTEGER NOT NULL DEFAULT 0,
	next_seq INTEGER NOT NULL DEFAULT 0,
	last_reset_date TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS queue_counters (
	id TEXT PRIMARY KEY,
	location_id TEXT NOT NULL REFERENCES queue_locations(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	code TEXT NOT NULL,
	name TEXT NOT NULL,
	service_ids_json TEXT NOT NULL DEFAULT '[]',
	status TEXT NOT NULL DEFAULT 'open',
	operator_user_id TEXT NOT NULL DEFAULT '',
	current_ticket_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS queue_tickets (
	id TEXT PRIMARY KEY,
	location_id TEXT NOT NULL REFERENCES queue_locations(id) ON DELETE CASCADE,
	service_id TEXT NOT NULL REFERENCES queue_services(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	service_date TEXT NOT NULL,
	seq_number INTEGER NOT NULL,
	ticket_code TEXT NOT NULL,
	public_token TEXT NOT NULL UNIQUE,
	status TEXT NOT NULL DEFAULT 'waiting',
	priority INTEGER NOT NULL DEFAULT 0,
	customer_name TEXT NOT NULL DEFAULT '',
	customer_note TEXT NOT NULL DEFAULT '',
	locale TEXT NOT NULL DEFAULT 'it',
	counter_id TEXT NOT NULL DEFAULT '',
	counter_name TEXT NOT NULL DEFAULT '',
	called_by_user_id TEXT NOT NULL DEFAULT '',
	recall_count INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	called_at TEXT NOT NULL DEFAULT '',
	serving_at TEXT NOT NULL DEFAULT '',
	completed_at TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_queue_locations_workspace ON queue_locations(workspace_id, slug);
CREATE INDEX IF NOT EXISTS idx_queue_services_location ON queue_services(location_id, sort_order, code);
CREATE INDEX IF NOT EXISTS idx_queue_counters_location ON queue_counters(location_id, code);
CREATE INDEX IF NOT EXISTS idx_queue_tickets_lookup ON queue_tickets(location_id, service_date, status, priority, seq_number);
CREATE INDEX IF NOT EXISTS idx_queue_tickets_token ON queue_tickets(public_token);
