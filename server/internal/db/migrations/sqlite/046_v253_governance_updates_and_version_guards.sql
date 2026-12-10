-- v2.53 Governance Approval, Registration Alerts, Urgent Updates & min_core_version Guards (SQLite)

ALTER TABLE users ADD COLUMN approval_status TEXT NOT NULL DEFAULT 'approved';

ALTER TABLE workspace_auth_policies ADD COLUMN require_user_approval INTEGER NOT NULL DEFAULT 0;
ALTER TABLE workspace_auth_policies ADD COLUMN registration_notify_mode TEXT NOT NULL DEFAULT 'admins';
ALTER TABLE workspace_auth_policies ADD COLUMN registration_notify_emails TEXT NOT NULL DEFAULT '';

ALTER TABLE ota_releases ADD COLUMN min_core_version TEXT NOT NULL DEFAULT '';
ALTER TABLE ota_releases ADD COLUMN is_urgent INTEGER NOT NULL DEFAULT 0;

ALTER TABLE upstream_release_cache ADD COLUMN min_core_version TEXT NOT NULL DEFAULT '';
ALTER TABLE upstream_release_cache ADD COLUMN is_urgent INTEGER NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS update_alert_configs (
    workspace_id TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL DEFAULT 1,
    only_urgent INTEGER NOT NULL DEFAULT 1,
    notify_mode TEXT NOT NULL DEFAULT 'update_managers',
    notify_emails TEXT NOT NULL DEFAULT '',
    last_notified_json TEXT NOT NULL DEFAULT '{}',
    updated_at TEXT NOT NULL DEFAULT ''
);
