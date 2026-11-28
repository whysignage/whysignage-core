CREATE TABLE IF NOT EXISTS workspace_smtp_configs (
  workspace_id TEXT PRIMARY KEY,
  host TEXT NOT NULL DEFAULT '',
  port TEXT NOT NULL DEFAULT '587',
  username TEXT NOT NULL DEFAULT '',
  password TEXT NOT NULL DEFAULT '',
  from_addr TEXT NOT NULL DEFAULT '',
  to_addrs TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL
);

ALTER TABLE touch_interactions ADD COLUMN x_norm REAL;
ALTER TABLE touch_interactions ADD COLUMN y_norm REAL;
