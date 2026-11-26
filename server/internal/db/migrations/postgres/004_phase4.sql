CREATE TABLE IF NOT EXISTS tenant_branding (
  workspace_id TEXT PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
  domain TEXT NOT NULL DEFAULT '',
  brand_name TEXT NOT NULL DEFAULT 'WhySignage',
  subtitle TEXT NOT NULL DEFAULT '',
  logo_url TEXT NOT NULL DEFAULT '',
  primary_color TEXT NOT NULL DEFAULT '#6366f1',
  hide_powered_by BOOLEAN NOT NULL DEFAULT FALSE,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sso_providers (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  name TEXT NOT NULL,
  config_json TEXT NOT NULL DEFAULT '{}',
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS enterprise_licenses (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  org_name TEXT NOT NULL,
  tier TEXT NOT NULL DEFAULT 'community',
  claims_json TEXT NOT NULL DEFAULT '{}',
  signature_b64 TEXT NOT NULL DEFAULT '',
  expires_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS edge_ai_events (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  device_id TEXT NOT NULL,
  zone_id TEXT NOT NULL DEFAULT 'main',
  sensor_kind TEXT NOT NULL,
  occupancy_count INTEGER NOT NULL DEFAULT 0,
  dwell_ms_avg INTEGER NOT NULL DEFAULT 0,
  intent TEXT NOT NULL DEFAULT '',
  ambient_lux DOUBLE PRECISION NOT NULL DEFAULT 0,
  proximity_cm DOUBLE PRECISION NOT NULL DEFAULT 0,
  occurred_at_utc TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS databound_sources (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  kind TEXT NOT NULL DEFAULT 'json_rest',
  url TEXT NOT NULL,
  root_path TEXT NOT NULL DEFAULT '',
  headers_json TEXT NOT NULL DEFAULT '{}',
  cached_rows_json TEXT NOT NULL DEFAULT '[]',
  last_sync_at TEXT NOT NULL DEFAULT '',
  last_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS videowalls (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  rows INTEGER NOT NULL,
  cols INTEGER NOT NULL,
  screen_width_px INTEGER NOT NULL DEFAULT 1920,
  screen_height_px INTEGER NOT NULL DEFAULT 1080,
  screen_width_mm DOUBLE PRECISION NOT NULL,
  screen_height_mm DOUBLE PRECISION NOT NULL,
  bezel_top_mm DOUBLE PRECISION NOT NULL DEFAULT 0,
  bezel_bottom_mm DOUBLE PRECISION NOT NULL DEFAULT 0,
  bezel_left_mm DOUBLE PRECISION NOT NULL DEFAULT 0,
  bezel_right_mm DOUBLE PRECISION NOT NULL DEFAULT 0,
  playlist_id TEXT NOT NULL DEFAULT '',
  epoch_anchor_ms BIGINT NOT NULL DEFAULT 1767225600000,
  assignments_json TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL
);
