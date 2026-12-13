CREATE TABLE IF NOT EXISTS matchday_logos (
  workspace_id TEXT NOT NULL,
  game_id TEXT NOT NULL,
  slot TEXT NOT NULL CHECK (slot IN ('homeLogo','awayLogo','sponsorLogo')),
  id TEXT NOT NULL,
  png BYTEA NOT NULL CHECK (length(png) <= 250000),
  PRIMARY KEY (workspace_id, game_id, slot),
  FOREIGN KEY (workspace_id, game_id) REFERENCES matchday_games(workspace_id, id) ON DELETE CASCADE
);
