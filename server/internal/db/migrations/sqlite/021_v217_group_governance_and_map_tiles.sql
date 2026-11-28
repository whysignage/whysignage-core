ALTER TABLE device_groups ADD COLUMN approval_policy TEXT NOT NULL DEFAULT 'none';
ALTER TABLE device_groups ADD COLUMN required_approvals INTEGER NOT NULL DEFAULT 1;
ALTER TABLE roles ADD COLUMN allowed_group_ids_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE workspaces ADD COLUMN map_tile_url TEXT NOT NULL DEFAULT '';
