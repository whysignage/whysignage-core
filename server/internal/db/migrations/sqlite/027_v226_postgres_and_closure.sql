ALTER TABLE template_schedules ADD COLUMN target_tag_expr TEXT NOT NULL DEFAULT '';
ALTER TABLE trigger_rules ADD COLUMN target_tag_expr TEXT NOT NULL DEFAULT '';
ALTER TABLE device_configs ADD COLUMN edge_cache_token TEXT NOT NULL DEFAULT '';
