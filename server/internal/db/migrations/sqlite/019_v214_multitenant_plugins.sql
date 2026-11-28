-- Rebuild installed_plugins with a composite primary key (workspace_id, id) so multiple tenants
-- can install, configure, toggle, and uninstall the same plugin ID independently.
CREATE TABLE installed_plugins_new (
  id TEXT NOT NULL,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  version TEXT NOT NULL,
  author TEXT NOT NULL,
  license TEXT NOT NULL,
  verified_official INTEGER NOT NULL DEFAULT 0,
  enabled INTEGER NOT NULL DEFAULT 1,
  manifest_json TEXT NOT NULL DEFAULT '{}',
  config_json TEXT NOT NULL DEFAULT '{}',
  wasm_sha256 TEXT NOT NULL DEFAULT '',
  installed_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (workspace_id, id)
);

INSERT INTO installed_plugins_new (
  id, workspace_id, name, version, author, license, verified_official,
  enabled, manifest_json, config_json, wasm_sha256, installed_at, updated_at
)
SELECT
  id, workspace_id, name, version, author, license, verified_official,
  enabled, manifest_json, config_json, wasm_sha256, installed_at, updated_at
FROM installed_plugins;

DROP TABLE installed_plugins;
ALTER TABLE installed_plugins_new RENAME TO installed_plugins;
CREATE INDEX IF NOT EXISTS idx_installed_plugins_ws ON installed_plugins(workspace_id);
