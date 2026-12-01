CREATE TABLE IF NOT EXISTS roles (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  slug TEXT NOT NULL,
  is_system BOOLEAN NOT NULL DEFAULT FALSE,
  permissions_json TEXT NOT NULL DEFAULT '[]',
  created_at TEXT NOT NULL,
  UNIQUE(workspace_id, slug)
);

CREATE TABLE IF NOT EXISTS approval_requests (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  resource_type TEXT NOT NULL,
  resource_id TEXT NOT NULL,
  zone_id TEXT NOT NULL DEFAULT '',
  submitted_by TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending_approval',
  policy TEXT NOT NULL DEFAULT 'single',
  required_approvals INTEGER NOT NULL DEFAULT 1,
  payload_json TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS approval_reviews (
  id TEXT PRIMARY KEY,
  request_id TEXT NOT NULL REFERENCES approval_requests(id) ON DELETE CASCADE,
  reviewer_id TEXT NOT NULL,
  decision TEXT NOT NULL,
  comment TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  UNIQUE(request_id, reviewer_id)
);

CREATE TABLE IF NOT EXISTS zone_overrides (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  zone_id TEXT NOT NULL,
  template_id TEXT NOT NULL DEFAULT '',
  target_device_ids_json TEXT NOT NULL DEFAULT '[]',
  media_id TEXT NOT NULL DEFAULT '',
  media_type TEXT NOT NULL DEFAULT 'image',
  url TEXT NOT NULL DEFAULT '',
  start_time_utc TEXT NOT NULL DEFAULT '',
  end_time_utc TEXT NOT NULL DEFAULT '',
  recurrence_rule TEXT NOT NULL DEFAULT '',
  daily_start_hhmm TEXT NOT NULL DEFAULT '',
  daily_end_hhmm TEXT NOT NULL DEFAULT '',
  priority INTEGER NOT NULL DEFAULT 3,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS proof_of_play (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  device_id TEXT NOT NULL,
  zone_id TEXT NOT NULL,
  media_id TEXT NOT NULL,
  filename TEXT NOT NULL DEFAULT '',
  started_at_utc TEXT NOT NULL,
  ended_at_utc TEXT NOT NULL,
  played_ms BIGINT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS touch_interactions (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  device_id TEXT NOT NULL,
  zone_id TEXT NOT NULL,
  content_id TEXT NOT NULL DEFAULT '',
  event_type TEXT NOT NULL,
  deeplink_uri TEXT NOT NULL DEFAULT '',
  session_duration_ms BIGINT NOT NULL DEFAULT 0,
  occurred_at_utc TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS installed_plugins (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  version TEXT NOT NULL,
  author TEXT NOT NULL,
  license TEXT NOT NULL,
  verified_official BOOLEAN NOT NULL DEFAULT FALSE,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  manifest_json TEXT NOT NULL DEFAULT '{}',
  config_json TEXT NOT NULL DEFAULT '{}',
  wasm_sha256 TEXT NOT NULL DEFAULT '',
  installed_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS ota_releases (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  channel TEXT NOT NULL DEFAULT 'stable',
  version TEXT NOT NULL,
  os_type TEXT NOT NULL,
  arch TEXT NOT NULL,
  binary_sha256 TEXT NOT NULL,
  size_bytes BIGINT NOT NULL,
  release_notes TEXT NOT NULL DEFAULT '',
  signature_b64 TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS notification_webhooks (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  url TEXT NOT NULL,
  events_json TEXT NOT NULL DEFAULT '["approval","tamper"]',
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TEXT NOT NULL
);

ALTER TABLE devices ADD COLUMN IF NOT EXISTS lat DOUBLE PRECISION;
ALTER TABLE devices ADD COLUMN IF NOT EXISTS lng DOUBLE PRECISION;
ALTER TABLE devices ADD COLUMN IF NOT EXISTS location_label TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN IF NOT EXISTS ota_channel TEXT NOT NULL DEFAULT 'stable';
ALTER TABLE devices ADD COLUMN IF NOT EXISTS last_screenshot_b64 TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN IF NOT EXISTS last_screenshot_at TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS role_id TEXT NOT NULL DEFAULT '';
