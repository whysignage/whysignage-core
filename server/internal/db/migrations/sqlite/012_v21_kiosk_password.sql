-- v21: Hierarchical remote Kiosk unlock password (single display > group > workspace/all)
ALTER TABLE workspaces ADD COLUMN kiosk_unlock_password_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE device_groups ADD COLUMN kiosk_unlock_password_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE device_configs ADD COLUMN kiosk_unlock_password_hash TEXT NOT NULL DEFAULT '';
