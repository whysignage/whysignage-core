-- v2.23: Addendum Complete Closure (Transcoding, Multi-Output Extended/Bezel, AuthWebSource, DOOH SoV & Programmatic Backfill)

ALTER TABLE media_assets ADD COLUMN IF NOT EXISTS source_asset_id TEXT NOT NULL DEFAULT '';
ALTER TABLE media_assets ADD COLUMN IF NOT EXISTS variants_json TEXT NOT NULL DEFAULT '[]';

ALTER TABLE display_outputs ADD COLUMN IF NOT EXISTS mode TEXT NOT NULL DEFAULT 'independent';
ALTER TABLE display_outputs ADD COLUMN IF NOT EXISTS bezel_config_json TEXT NOT NULL DEFAULT '{}';

CREATE TABLE IF NOT EXISTS transcode_jobs (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    media_id TEXT NOT NULL,
    target_profile TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'queued',
    progress_pct INTEGER NOT NULL DEFAULT 0,
    error_log TEXT NOT NULL DEFAULT '',
    output_sha256 TEXT NOT NULL DEFAULT '',
    output_mime TEXT NOT NULL DEFAULT '',
    output_size_bytes INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_transcode_jobs_ws_media ON transcode_jobs(workspace_id, media_id);
CREATE INDEX IF NOT EXISTS idx_transcode_jobs_status ON transcode_jobs(status);

CREATE TABLE IF NOT EXISTS auth_web_sources (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    name TEXT NOT NULL,
    target_url TEXT NOT NULL,
    auth_type TEXT NOT NULL DEFAULT 'bearer',
    secret_enc TEXT NOT NULL DEFAULT '',
    refresh_interval_s INTEGER NOT NULL DEFAULT 300,
    mode TEXT NOT NULL DEFAULT 'snapshot',
    viewport_width INTEGER NOT NULL DEFAULT 1920,
    viewport_height INTEGER NOT NULL DEFAULT 1080,
    last_snapshot_media_id TEXT NOT NULL DEFAULT '',
    last_sync_at TEXT NOT NULL DEFAULT '',
    last_error TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_auth_web_sources_workspace ON auth_web_sources(workspace_id);

CREATE TABLE IF NOT EXISTS campaigns_sov (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    name TEXT NOT NULL,
    advertiser_id TEXT NOT NULL,
    advertiser_name TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL DEFAULT '',
    share_percent INTEGER NOT NULL,
    start_date TEXT NOT NULL DEFAULT '',
    end_date TEXT NOT NULL DEFAULT '',
    target_tag_expr TEXT NOT NULL DEFAULT '',
    media_ids_json TEXT NOT NULL DEFAULT '[]',
    slot_duration_ms INTEGER NOT NULL DEFAULT 10000,
    enabled INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_campaigns_sov_workspace ON campaigns_sov(workspace_id);

CREATE TABLE IF NOT EXISTS dooh_backfill_sources (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    name TEXT NOT NULL,
    protocol TEXT NOT NULL DEFAULT 'vast',
    endpoint_url TEXT NOT NULL,
    publisher_id TEXT NOT NULL DEFAULT '',
    min_cpm REAL NOT NULL DEFAULT 0,
    timeout_ms INTEGER NOT NULL DEFAULT 3000,
    enabled INTEGER NOT NULL DEFAULT 1,
    last_fill_at TEXT NOT NULL DEFAULT '',
    last_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_dooh_backfill_workspace ON dooh_backfill_sources(workspace_id);
