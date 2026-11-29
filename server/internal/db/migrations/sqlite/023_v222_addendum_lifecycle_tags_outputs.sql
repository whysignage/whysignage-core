-- v2.22: Native Media Lifecycle, Multi-Tag Targeting & Smart Playlists, and Multi-Output Display Routing

ALTER TABLE media_assets ADD COLUMN valid_from TEXT NOT NULL DEFAULT '';
ALTER TABLE media_assets ADD COLUMN expires_at TEXT NOT NULL DEFAULT '';
ALTER TABLE media_assets ADD COLUMN auto_archive INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_assets ADD COLUMN archived_at TEXT NOT NULL DEFAULT '';
ALTER TABLE media_assets ADD COLUMN expiry_notified_at TEXT NOT NULL DEFAULT '';

ALTER TABLE devices ADD COLUMN tags TEXT NOT NULL DEFAULT '[]';

ALTER TABLE playlists ADD COLUMN smart_rule TEXT NOT NULL DEFAULT '';
ALTER TABLE playlists ADD COLUMN smart_sort TEXT NOT NULL DEFAULT '';

ALTER TABLE zone_overrides ADD COLUMN target_tag_expr TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS display_outputs (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL DEFAULT '',
    device_id TEXT NOT NULL,
    output_port TEXT NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    template_id TEXT NOT NULL DEFAULT '',
    resolution TEXT NOT NULL DEFAULT '',
    orientation TEXT NOT NULL DEFAULT 'landscape',
    x_offset INTEGER NOT NULL DEFAULT 0,
    y_offset INTEGER NOT NULL DEFAULT 0,
    enabled INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(device_id, output_port)
);

CREATE INDEX IF NOT EXISTS idx_display_outputs_device_id ON display_outputs(device_id);
CREATE INDEX IF NOT EXISTS idx_display_outputs_workspace_id ON display_outputs(workspace_id);
CREATE INDEX IF NOT EXISTS idx_media_assets_archived_expires ON media_assets(archived_at, expires_at);
