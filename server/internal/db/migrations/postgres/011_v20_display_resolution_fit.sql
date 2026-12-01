ALTER TABLE device_configs ADD COLUMN force_template_resolution INTEGER NOT NULL DEFAULT 0;
ALTER TABLE device_configs ADD COLUMN display_fit TEXT NOT NULL DEFAULT 'contain';
ALTER TABLE device_configs ADD COLUMN letterbox_color TEXT NOT NULL DEFAULT '#000000';
