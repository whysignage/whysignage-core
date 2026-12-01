-- v2.23: Core Addendum (Transcoding & Multi-Output Extended/Bezel)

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
