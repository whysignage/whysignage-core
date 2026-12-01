ALTER TABLE zone_overrides ADD COLUMN time_mode TEXT NOT NULL DEFAULT 'utc';
ALTER TABLE template_schedules ADD COLUMN time_mode TEXT NOT NULL DEFAULT 'utc';
ALTER TABLE bandwidth_policies ADD COLUMN time_mode TEXT NOT NULL DEFAULT 'utc';
