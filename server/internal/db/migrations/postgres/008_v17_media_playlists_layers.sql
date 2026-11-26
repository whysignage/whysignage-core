ALTER TABLE media_assets ADD COLUMN tags_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE media_assets ADD COLUMN chroma_key_json TEXT NOT NULL DEFAULT '';
ALTER TABLE media_assets ADD COLUMN has_audio INTEGER NOT NULL DEFAULT 0;
ALTER TABLE playlists ADD COLUMN default_transition TEXT NOT NULL DEFAULT 'fade';
ALTER TABLE playlists ADD COLUMN default_transition_direction TEXT NOT NULL DEFAULT 'left';
