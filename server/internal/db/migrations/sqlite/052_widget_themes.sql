CREATE TABLE IF NOT EXISTS widget_themes (
 workspace_id TEXT PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
 revision BIGINT NOT NULL,
 settings TEXT NOT NULL CHECK(length(settings)<=65536)
);
