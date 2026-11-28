CREATE TABLE IF NOT EXISTS workspace_smtp_configs (
  workspace_id TEXT PRIMARY KEY,
  host TEXT NOT NULL DEFAULT '',
  port TEXT NOT NULL DEFAULT '587',
  username TEXT NOT NULL DEFAULT '',
  password TEXT NOT NULL DEFAULT '',
  from_addr TEXT NOT NULL DEFAULT '',
  to_addrs TEXT NOT NULL DEFAULT '',
  enabled BOOLEAN NOT NULL DEFAULT FALSE,
  updated_at TEXT NOT NULL
);

ALTER TABLE touch_interactions ADD COLUMN IF NOT EXISTS x_norm REAL;
ALTER TABLE touch_interactions ADD COLUMN IF NOT EXISTS y_norm REAL;
