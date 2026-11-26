ALTER TABLE device_configs ADD COLUMN resolution TEXT NOT NULL DEFAULT '';
ALTER TABLE device_configs ADD COLUMN ntp_server TEXT NOT NULL DEFAULT 'pool.ntp.org';

CREATE TABLE IF NOT EXISTS template_schedules (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  template_id TEXT NOT NULL,
  target_device_ids_json TEXT NOT NULL DEFAULT '[]',
  start_date TEXT NOT NULL DEFAULT '',
  end_date TEXT NOT NULL DEFAULT '',
  days_of_week_json TEXT NOT NULL DEFAULT '[]',
  start_hhmm TEXT NOT NULL DEFAULT '',
  end_hhmm TEXT NOT NULL DEFAULT '',
  priority INTEGER NOT NULL DEFAULT 4,
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS html5_bundle_assets (
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  media_id TEXT NOT NULL REFERENCES media_assets(id) ON DELETE CASCADE,
  asset_path TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  mime_type TEXT NOT NULL,
  PRIMARY KEY (workspace_id, media_id, asset_path)
);
