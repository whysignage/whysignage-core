ALTER TABLE installed_plugins DROP CONSTRAINT IF EXISTS installed_plugins_pkey;
ALTER TABLE installed_plugins ADD PRIMARY KEY (workspace_id, id);
CREATE INDEX IF NOT EXISTS idx_installed_plugins_ws ON installed_plugins(workspace_id);
