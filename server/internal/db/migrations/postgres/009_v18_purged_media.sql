CREATE TABLE IF NOT EXISTS purged_media_hashes (
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  sha256_hash TEXT NOT NULL,
  media_id TEXT NOT NULL DEFAULT '',
  purged_at TEXT NOT NULL,
  PRIMARY KEY (workspace_id, sha256_hash)
);
