ALTER TABLE campaigns_sov ADD COLUMN max_impressions_total INTEGER NOT NULL DEFAULT 0;
ALTER TABLE campaigns_sov ADD COLUMN max_impressions_daily INTEGER NOT NULL DEFAULT 0;
ALTER TABLE campaigns_sov ADD COLUMN cpm_rate REAL NOT NULL DEFAULT 0;
ALTER TABLE campaigns_sov ADD COLUMN budget_cap REAL NOT NULL DEFAULT 0;

ALTER TABLE template_schedules ADD COLUMN target_tag_expr TEXT NOT NULL DEFAULT '';
ALTER TABLE trigger_rules ADD COLUMN target_tag_expr TEXT NOT NULL DEFAULT '';
ALTER TABLE device_configs ADD COLUMN edge_cache_token TEXT NOT NULL DEFAULT '';
