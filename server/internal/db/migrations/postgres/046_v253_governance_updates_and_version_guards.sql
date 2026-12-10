-- v2.53 Governance Approval, Registration Alerts, Urgent Updates & min_core_version Guards (PostgreSQL)

ALTER TABLE users ADD COLUMN IF NOT EXISTS approval_status TEXT NOT NULL DEFAULT 'approved';

ALTER TABLE workspace_auth_policies ADD COLUMN IF NOT EXISTS require_user_approval BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE workspace_auth_policies ADD COLUMN IF NOT EXISTS registration_notify_mode TEXT NOT NULL DEFAULT 'admins';
ALTER TABLE workspace_auth_policies ADD COLUMN IF NOT EXISTS registration_notify_emails TEXT NOT NULL DEFAULT '';

ALTER TABLE ota_releases ADD COLUMN IF NOT EXISTS min_core_version TEXT NOT NULL DEFAULT '';
ALTER TABLE ota_releases ADD COLUMN IF NOT EXISTS is_urgent BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE upstream_release_cache ADD COLUMN IF NOT EXISTS min_core_version TEXT NOT NULL DEFAULT '';
ALTER TABLE upstream_release_cache ADD COLUMN IF NOT EXISTS is_urgent BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE IF NOT EXISTS update_alert_configs (
    workspace_id TEXT PRIMARY KEY,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    only_urgent BOOLEAN NOT NULL DEFAULT TRUE,
    notify_mode TEXT NOT NULL DEFAULT 'update_managers',
    notify_emails TEXT NOT NULL DEFAULT '',
    last_notified_json TEXT NOT NULL DEFAULT '{}',
    updated_at TEXT NOT NULL DEFAULT ''
);
