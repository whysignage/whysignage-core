CREATE TABLE IF NOT EXISTS menu_venues (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	slug TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	tagline TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	timezone TEXT NOT NULL DEFAULT 'Europe/Rome',
	currency TEXT NOT NULL DEFAULT 'EUR',
	default_locale TEXT NOT NULL DEFAULT 'it',
	status TEXT NOT NULL DEFAULT 'open',
	ordering_enabled INTEGER NOT NULL DEFAULT 1,
	require_table_code INTEGER NOT NULL DEFAULT 0,
	public_base_url TEXT NOT NULL DEFAULT '',
	website_url TEXT NOT NULL DEFAULT '',
	theme TEXT NOT NULL DEFAULT 'dark',
	accent_color TEXT NOT NULL DEFAULT '#2563eb',
	logo_media_id TEXT NOT NULL DEFAULT '',
	cover_media_id TEXT NOT NULL DEFAULT '',
	service_charge_cents INTEGER NOT NULL DEFAULT 0,
	tax_included INTEGER NOT NULL DEFAULT 1,
	welcome_message TEXT NOT NULL DEFAULT '',
	board_footer TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS menu_categories (
	id TEXT PRIMARY KEY,
	venue_id TEXT NOT NULL REFERENCES menu_venues(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	icon TEXT NOT NULL DEFAULT '',
	sort_order INTEGER NOT NULL DEFAULT 0,
	visible INTEGER NOT NULL DEFAULT 1,
	translations_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS menu_items (
	id TEXT PRIMARY KEY,
	venue_id TEXT NOT NULL REFERENCES menu_venues(id) ON DELETE CASCADE,
	category_id TEXT NOT NULL REFERENCES menu_categories(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	sku TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	price_cents INTEGER NOT NULL DEFAULT 0,
	promo_price_cents INTEGER NOT NULL DEFAULT 0,
	promo_label TEXT NOT NULL DEFAULT '',
	image_media_id TEXT NOT NULL DEFAULT '',
	image_url TEXT NOT NULL DEFAULT '',
	featured INTEGER NOT NULL DEFAULT 0,
	available INTEGER NOT NULL DEFAULT 1,
	calories INTEGER NOT NULL DEFAULT 0,
	prep_minutes INTEGER NOT NULL DEFAULT 0,
	allergens_json TEXT NOT NULL DEFAULT '[]',
	dietary_tags_json TEXT NOT NULL DEFAULT '[]',
	translations_json TEXT NOT NULL DEFAULT '{}',
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS menu_tables (
	id TEXT PRIMARY KEY,
	venue_id TEXT NOT NULL REFERENCES menu_venues(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	code TEXT NOT NULL,
	name TEXT NOT NULL,
	area TEXT NOT NULL DEFAULT '',
	seats INTEGER NOT NULL DEFAULT 4,
	active INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS menu_promotions (
	id TEXT PRIMARY KEY,
	venue_id TEXT NOT NULL REFERENCES menu_venues(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	badge_text TEXT NOT NULL DEFAULT '',
	promo_code TEXT NOT NULL DEFAULT '',
	discount_type TEXT NOT NULL DEFAULT 'percent',
	discount_value INTEGER NOT NULL DEFAULT 0,
	applies_to TEXT NOT NULL DEFAULT 'all',
	target_ids_json TEXT NOT NULL DEFAULT '[]',
	min_order_cents INTEGER NOT NULL DEFAULT 0,
	highlight_on_board INTEGER NOT NULL DEFAULT 1,
	active INTEGER NOT NULL DEFAULT 1,
	starts_at TEXT NOT NULL DEFAULT '',
	ends_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS menu_orders (
	id TEXT PRIMARY KEY,
	venue_id TEXT NOT NULL REFERENCES menu_venues(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	order_date TEXT NOT NULL,
	seq_number INTEGER NOT NULL,
	order_code TEXT NOT NULL,
	public_token TEXT NOT NULL UNIQUE,
	table_id TEXT NOT NULL DEFAULT '',
	table_code TEXT NOT NULL DEFAULT '',
	customer_name TEXT NOT NULL DEFAULT '',
	customer_notes TEXT NOT NULL DEFAULT '',
	locale TEXT NOT NULL DEFAULT 'it',
	status TEXT NOT NULL DEFAULT 'pending',
	promo_code_used TEXT NOT NULL DEFAULT '',
	discount_id TEXT NOT NULL DEFAULT '',
	discount_label TEXT NOT NULL DEFAULT '',
	subtotal_cents INTEGER NOT NULL DEFAULT 0,
	discount_cents INTEGER NOT NULL DEFAULT 0,
	service_charge_cents INTEGER NOT NULL DEFAULT 0,
	total_cents INTEGER NOT NULL DEFAULT 0,
	payment_status TEXT NOT NULL DEFAULT 'unpaid',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	served_at TEXT NOT NULL DEFAULT '',
	paid_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS menu_order_items (
	id TEXT PRIMARY KEY,
	order_id TEXT NOT NULL REFERENCES menu_orders(id) ON DELETE CASCADE,
	venue_id TEXT NOT NULL REFERENCES menu_venues(id) ON DELETE CASCADE,
	workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	item_id TEXT NOT NULL,
	item_name TEXT NOT NULL,
	unit_price_cents INTEGER NOT NULL DEFAULT 0,
	original_price_cents INTEGER NOT NULL DEFAULT 0,
	quantity INTEGER NOT NULL DEFAULT 1,
	delivered_qty INTEGER NOT NULL DEFAULT 0,
	notes TEXT NOT NULL DEFAULT '',
	delivered_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_menu_venues_workspace ON menu_venues(workspace_id, slug);
CREATE INDEX IF NOT EXISTS idx_menu_categories_venue ON menu_categories(venue_id, sort_order, name);
CREATE INDEX IF NOT EXISTS idx_menu_items_venue ON menu_items(venue_id, category_id, sort_order, name);
CREATE INDEX IF NOT EXISTS idx_menu_tables_venue ON menu_tables(venue_id, code);
CREATE INDEX IF NOT EXISTS idx_menu_promotions_venue ON menu_promotions(venue_id, active);
CREATE INDEX IF NOT EXISTS idx_menu_orders_venue ON menu_orders(venue_id, order_date, seq_number);
CREATE INDEX IF NOT EXISTS idx_menu_orders_token ON menu_orders(public_token);
CREATE INDEX IF NOT EXISTS idx_menu_order_items_order ON menu_order_items(order_id);
