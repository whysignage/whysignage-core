CREATE TABLE IF NOT EXISTS wayfinder_buildings (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  default_locale TEXT NOT NULL DEFAULT 'it',
  graph_json TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS trigger_rules (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  source_type TEXT NOT NULL DEFAULT 'webhook',
  hmac_secret TEXT NOT NULL DEFAULT '',
  zone_id TEXT NOT NULL DEFAULT 'main',
  target_device_ids_json TEXT NOT NULL DEFAULT '[]',
  media_id TEXT NOT NULL DEFAULT '',
  media_type TEXT NOT NULL DEFAULT 'web',
  url TEXT NOT NULL DEFAULT '',
  duration_sec INTEGER NOT NULL DEFAULT 30,
  priority INTEGER NOT NULL DEFAULT 2,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS trigger_replay_nonces (
  nonce TEXT PRIMARY KEY,
  expires_at_unix BIGINT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS cap_alerts (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  identifier TEXT NOT NULL,
  sender TEXT NOT NULL DEFAULT '',
  sent TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'Actual',
  msg_type TEXT NOT NULL DEFAULT 'Alert',
  scope TEXT NOT NULL DEFAULT 'Public',
  severity TEXT NOT NULL DEFAULT 'Severe',
  urgency TEXT NOT NULL DEFAULT 'Immediate',
  certainty TEXT NOT NULL DEFAULT 'Observed',
  headline TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  instruction TEXT NOT NULL DEFAULT '',
  active BOOLEAN NOT NULL DEFAULT TRUE,
  raw_xml TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS integrations (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  name TEXT NOT NULL,
  base_url TEXT NOT NULL DEFAULT '',
  config_json TEXT NOT NULL DEFAULT '{}',
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  last_sync_at TEXT NOT NULL DEFAULT '',
  last_status TEXT NOT NULL DEFAULT 'idle',
  last_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS bandwidth_policies (
  workspace_id TEXT PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
  window_start_hhmm TEXT NOT NULL DEFAULT '',
  window_end_hhmm TEXT NOT NULL DEFAULT '',
  max_bytes_per_sec BIGINT NOT NULL DEFAULT 0,
  bypass_for_emergency BOOLEAN NOT NULL DEFAULT TRUE,
  pause_outside_window BOOLEAN NOT NULL DEFAULT FALSE,
  updated_at TEXT NOT NULL
);

ALTER TABLE devices ADD COLUMN IF NOT EXISTS power_schedule_json TEXT NOT NULL DEFAULT '{}';
