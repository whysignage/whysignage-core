CREATE TABLE IF NOT EXISTS device_configs (
  device_id TEXT PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
  rotation_degrees INTEGER NOT NULL DEFAULT 0,
  master_volume INTEGER NOT NULL DEFAULT 100,
  bandwidth_kbps INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tenant_quotas (
  workspace_id TEXT PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
  plan_tier TEXT NOT NULL DEFAULT 'community',
  max_devices INTEGER NOT NULL DEFAULT 0,
  max_storage_mb INTEGER NOT NULL DEFAULT 0,
  max_users INTEGER NOT NULL DEFAULT 0,
  monthly_price_cents INTEGER NOT NULL DEFAULT 0,
  billing_email TEXT NOT NULL DEFAULT '',
  billing_status TEXT NOT NULL DEFAULT 'active',
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS plugin_assets (
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  plugin_id TEXT NOT NULL,
  asset_path TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  mime_type TEXT NOT NULL,
  PRIMARY KEY (workspace_id, plugin_id, asset_path)
);
