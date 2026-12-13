CREATE TABLE IF NOT EXISTS matchday_games (
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  id TEXT NOT NULL,
  revision BIGINT NOT NULL CHECK (revision >= 0),
  state_json TEXT NOT NULL CHECK (length(state_json) <= 65536),
  updated_at TEXT NOT NULL,
  PRIMARY KEY (workspace_id, id)
);
CREATE TABLE IF NOT EXISTS matchday_devices (
  workspace_id TEXT NOT NULL,
  game_id TEXT NOT NULL,
  device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  PRIMARY KEY (workspace_id, game_id, device_id),
  FOREIGN KEY (workspace_id, game_id) REFERENCES matchday_games(workspace_id, id) ON DELETE CASCADE
);
