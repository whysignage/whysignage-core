-- v2.52 Smart Updates, Maintenance Windows, Progressive Rollouts & Staged Plugin Updates (SQLite)

CREATE TABLE IF NOT EXISTS update_policies (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    scope_type TEXT NOT NULL DEFAULT 'workspace', -- workspace | group | device
    scope_id TEXT NOT NULL,
    mode TEXT NOT NULL DEFAULT 'smart_off_hours', -- smart_off_hours | custom_window | manual | immediate
    use_off_duty_schedules INTEGER NOT NULL DEFAULT 1,
    days_of_week_json TEXT NOT NULL DEFAULT '[0,1,2,3,4,5,6]',
    window_start_hhmm TEXT NOT NULL DEFAULT '02:00',
    window_end_hhmm TEXT NOT NULL DEFAULT '05:00',
    timezone TEXT NOT NULL DEFAULT 'Europe/Rome',
    scheduled_at_utc TEXT NOT NULL DEFAULT '',
    auto_update_plugins INTEGER NOT NULL DEFAULT 0,
    auto_import_ota INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL,
    UNIQUE(workspace_id, scope_type, scope_id)
);
CREATE INDEX IF NOT EXISTS idx_update_policies_ws ON update_policies(workspace_id, scope_type);

CREATE TABLE IF NOT EXISTS ota_rollouts (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    release_id TEXT NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    target_group_ids_json TEXT NOT NULL DEFAULT '[]',
    target_device_ids_json TEXT NOT NULL DEFAULT '[]',
    respect_maintenance_window INTEGER NOT NULL DEFAULT 1,
    force_immediate INTEGER NOT NULL DEFAULT 0,
    waves_pct_json TEXT NOT NULL DEFAULT '[10,50,100]',
    current_wave_index INTEGER NOT NULL DEFAULT 0,
    soak_minutes INTEGER NOT NULL DEFAULT 30,
    max_failure_count INTEGER NOT NULL DEFAULT 1,
    status TEXT NOT NULL DEFAULT 'running', -- scheduled | running | paused | halted | completed | cancelled
    halt_reason TEXT NOT NULL DEFAULT '',
    scheduled_start_utc TEXT NOT NULL DEFAULT '',
    wave_started_at_utc TEXT NOT NULL DEFAULT '',
    completed_at_utc TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ota_rollouts_ws_status ON ota_rollouts(workspace_id, status);

CREATE TABLE IF NOT EXISTS ota_device_states (
    workspace_id TEXT NOT NULL,
    device_id TEXT NOT NULL,
    release_id TEXT NOT NULL,
    rollout_id TEXT NOT NULL DEFAULT '',
    wave_index INTEGER NOT NULL DEFAULT 0,
    state TEXT NOT NULL DEFAULT 'pending', -- pending | staged | applying | applied | rolled_back | failed
    reported_version TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    PRIMARY KEY(device_id, release_id)
);
CREATE INDEX IF NOT EXISTS idx_ota_device_states_rollout ON ota_device_states(rollout_id, state);

CREATE TABLE IF NOT EXISTS staged_plugin_updates (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    plugin_id TEXT NOT NULL,
    plugin_name TEXT NOT NULL DEFAULT '',
    from_version TEXT NOT NULL DEFAULT '',
    target_version TEXT NOT NULL,
    verified_official INTEGER NOT NULL DEFAULT 0,
    manifest_json TEXT NOT NULL DEFAULT '{}',
    wasm_sha256 TEXT NOT NULL DEFAULT '',
    target_group_ids_json TEXT NOT NULL DEFAULT '[]',
    waves_pct_json TEXT NOT NULL DEFAULT '[100]',
    current_wave_index INTEGER NOT NULL DEFAULT 0,
    soak_minutes INTEGER NOT NULL DEFAULT 15,
    respect_maintenance_window INTEGER NOT NULL DEFAULT 1,
    scheduled_start_utc TEXT NOT NULL DEFAULT '',
    wave_started_at_utc TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'staged', -- staged | running | paused | completed | cancelled
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_staged_plugin_updates_ws ON staged_plugin_updates(workspace_id, plugin_id, status);

CREATE TABLE IF NOT EXISTS staged_plugin_assets (
    update_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    plugin_id TEXT NOT NULL,
    asset_path TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    PRIMARY KEY(update_id, asset_path)
);

CREATE TABLE IF NOT EXISTS upstream_release_cache (
    component TEXT PRIMARY KEY,
    latest_version TEXT NOT NULL DEFAULT '',
    release_url TEXT NOT NULL DEFAULT '',
    published_at_utc TEXT NOT NULL DEFAULT '',
    release_notes TEXT NOT NULL DEFAULT '',
    assets_json TEXT NOT NULL DEFAULT '[]',
    checked_at_utc TEXT NOT NULL
);
