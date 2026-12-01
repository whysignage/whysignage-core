ALTER TABLE transcode_jobs ALTER COLUMN output_size_bytes TYPE BIGINT;

ALTER TABLE template_schedules ADD COLUMN IF NOT EXISTS target_tag_expr TEXT NOT NULL DEFAULT '';
ALTER TABLE trigger_rules ADD COLUMN IF NOT EXISTS target_tag_expr TEXT NOT NULL DEFAULT '';
ALTER TABLE device_configs ADD COLUMN IF NOT EXISTS edge_cache_token TEXT NOT NULL DEFAULT '';
