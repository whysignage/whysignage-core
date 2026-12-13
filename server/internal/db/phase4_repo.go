package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/whysignage/whysignage-core/pkg/videowall"
)

type EdgeAIEvent struct {
	ID             string  `json:"id"`
	WorkspaceID    string  `json:"workspace_id,omitempty"`
	DeviceID       string  `json:"device_id"`
	ZoneID         string  `json:"zone_id"`
	SensorKind     string  `json:"sensor_kind"`
	OccupancyCount int     `json:"occupancy_count"`
	DwellMsAvg     int     `json:"dwell_ms_avg"`
	Intent         string  `json:"intent,omitempty"`
	AmbientLux     float64 `json:"ambient_lux,omitempty"`
	ProximityCm    float64 `json:"proximity_cm,omitempty"`
	OccurredAtUTC  string  `json:"occurred_at_utc"`
}

type EdgeAISummary struct {
	TotalEvents       int           `json:"total_events"`
	AvgOccupancy      float64       `json:"avg_occupancy"`
	AvgDwellMs        float64       `json:"avg_dwell_ms"`
	TotalVoiceIntents int           `json:"total_voice_intents"`
	RecentEvents      []EdgeAIEvent `json:"recent_events"`
}

type DataBoundSourceRecord struct {
	ID             string            `json:"id"`
	WorkspaceID    string            `json:"workspace_id"`
	Name           string            `json:"name"`
	Kind           string            `json:"kind"`
	URL            string            `json:"url"`
	RootPath       string            `json:"root_path"`
	Headers        map[string]string `json:"-"`
	CachedRowsJSON string            `json:"cached_rows_json"`
	LastSyncAt     string            `json:"last_sync_at"`
	LastError      string            `json:"last_error"`
	CreatedAt      string            `json:"created_at"`
}

// ListWorkspaces lists configured workspaces in creation order.
func (r *Repository) ListWorkspaces(ctx context.Context) ([]Workspace, error) {
	rows, err := r.db.Query(ctx, `SELECT `+workspaceSelectCols+` FROM workspaces ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Workspace
	for rows.Next() {
		w, err := r.scanWorkspace(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *w)
	}
	return out, rows.Err()
}

func (r *Repository) GetWorkspaceByID(ctx context.Context, id string) (*Workspace, error) {
	row := r.db.QueryRow(ctx, `SELECT `+workspaceSelectCols+` FROM workspaces WHERE id = ?`, id)
	return r.scanWorkspace(row)
}

func (r *Repository) GetWorkspaceByServerID(ctx context.Context, serverID string) (*Workspace, error) {
	clean := strings.TrimSpace(serverID)
	if clean == "" {
		return nil, ErrNotFound
	}
	row := r.db.QueryRow(ctx, `SELECT `+workspaceSelectCols+` FROM workspaces WHERE LOWER(server_id) = LOWER(?) LIMIT 1`, clean)
	return r.scanWorkspace(row)
}

func (r *Repository) CountUsersByWorkspace(ctx context.Context, workspaceID string) (int, error) {
	var count int
	err := r.db.QueryRow(ctx, `SELECT COUNT(1) FROM users WHERE workspace_id = ?`, workspaceID).Scan(&count)
	return count, err
}

// Edge AI Events (GDPR-Safe)
func (r *Repository) InsertEdgeAIEvents(ctx context.Context, workspaceID string, events []EdgeAIEvent) error {
	for _, ev := range events {
		id := ev.ID
		if id == "" {
			id = "aie-" + uuid.NewString()[:8]
		}
		ts := ev.OccurredAtUTC
		if ts == "" {
			ts = nowRFC3339()
		}
		if _, err := r.db.Exec(ctx, `
			INSERT INTO edge_ai_events (id, workspace_id, device_id, zone_id, sensor_kind, occupancy_count, dwell_ms_avg, intent, ambient_lux, proximity_cm, occurred_at_utc)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, workspaceID, ev.DeviceID, ev.ZoneID, ev.SensorKind, ev.OccupancyCount, ev.DwellMsAvg, ev.Intent, ev.AmbientLux, ev.ProximityCm, ts); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) SummarizeEdgeAI(ctx context.Context, workspaceID string) (EdgeAISummary, error) {
	var s EdgeAISummary
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1), COALESCE(AVG(occupancy_count), 0), COALESCE(AVG(dwell_ms_avg), 0) FROM edge_ai_events WHERE workspace_id = ?`, workspaceID).
		Scan(&s.TotalEvents, &s.AvgOccupancy, &s.AvgDwellMs)
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1) FROM edge_ai_events WHERE workspace_id = ? AND intent != ''`, workspaceID).
		Scan(&s.TotalVoiceIntents)

	rows, err := r.db.Query(ctx, `
		SELECT id, device_id, zone_id, sensor_kind, occupancy_count, dwell_ms_avg, intent, ambient_lux, proximity_cm, occurred_at_utc
		FROM edge_ai_events WHERE workspace_id = ? ORDER BY occurred_at_utc DESC LIMIT 20`, workspaceID)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var ev EdgeAIEvent
		if err := rows.Scan(&ev.ID, &ev.DeviceID, &ev.ZoneID, &ev.SensorKind, &ev.OccupancyCount, &ev.DwellMsAvg, &ev.Intent, &ev.AmbientLux, &ev.ProximityCm, &ev.OccurredAtUTC); err != nil {
			return s, err
		}
		s.RecentEvents = append(s.RecentEvents, ev)
	}
	if s.RecentEvents == nil {
		s.RecentEvents = []EdgeAIEvent{}
	}
	return s, rows.Err()
}

// Data-Bound Sources
func (r *Repository) SaveDataBoundSource(ctx context.Context, src *DataBoundSourceRecord) error {
	if src.ID == "" {
		src.ID = "dbs-" + uuid.NewString()[:8]
	}
	if src.CachedRowsJSON == "" {
		src.CachedRowsJSON = "[]"
	}
	src.CreatedAt = nowRFC3339()
	hdrsRaw, err := json.Marshal(src.Headers)
	if err != nil {
		return err
	}
	sealed := r.sealSecret("databound-headers:"+src.WorkspaceID+":"+src.ID, string(hdrsRaw))
	if len(src.Headers) != 0 && !strings.HasPrefix(sealed, "enc:v1:") {
		return fmt.Errorf("databound credentials could not be sealed")
	}
	_, err = r.db.Exec(ctx, `
		INSERT INTO databound_sources (id, workspace_id, name, kind, url, root_path, headers_json, cached_rows_json, last_sync_at, last_error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		src.ID, src.WorkspaceID, src.Name, src.Kind, src.URL, src.RootPath, sealed, src.CachedRowsJSON, src.LastSyncAt, src.LastError, src.CreatedAt)
	return err
}

func (r *Repository) ListDataBoundSources(ctx context.Context, workspaceID string) ([]DataBoundSourceRecord, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, name, kind, url, root_path, headers_json, cached_rows_json, last_sync_at, last_error, created_at
		FROM databound_sources WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DataBoundSourceRecord
	for rows.Next() {
		var s DataBoundSourceRecord
		var hRaw string
		if err := rows.Scan(&s.ID, &s.WorkspaceID, &s.Name, &s.Kind, &s.URL, &s.RootPath, &hRaw, &s.CachedRowsJSON, &s.LastSyncAt, &s.LastError, &s.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(r.openSecret("databound-headers:"+s.WorkspaceID+":"+s.ID, hRaw)), &s.Headers)
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *Repository) GetDataBoundSource(ctx context.Context, id string) (*DataBoundSourceRecord, error) {
	var s DataBoundSourceRecord
	var hRaw string
	err := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, kind, url, root_path, headers_json, cached_rows_json, last_sync_at, last_error, created_at
		FROM databound_sources WHERE id = ?`, id).
		Scan(&s.ID, &s.WorkspaceID, &s.Name, &s.Kind, &s.URL, &s.RootPath, &hRaw, &s.CachedRowsJSON, &s.LastSyncAt, &s.LastError, &s.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(r.openSecret("databound-headers:"+s.WorkspaceID+":"+s.ID, hRaw)), &s.Headers)
	return &s, nil
}

func (r *Repository) UpdateDataBoundCache(ctx context.Context, id, cachedRowsJSON, lastErr string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE databound_sources SET cached_rows_json = ?, last_sync_at = ?, last_error = ? WHERE id = ?`,
		cachedRowsJSON, nowRFC3339(), lastErr, id)
	return err
}

func (r *Repository) DeleteDataBoundSource(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM databound_sources WHERE id = ?`, id)
	return err
}

// Videowalls
func (r *Repository) SaveVideowall(ctx context.Context, wall *videowall.WallLayout) error {
	if wall.ID == "" {
		wall.ID = "vw-" + uuid.NewString()[:8]
	}
	if wall.ScreenWidthPx <= 0 {
		wall.ScreenWidthPx = 1920
	}
	if wall.ScreenHeightPx <= 0 {
		wall.ScreenHeightPx = 1080
	}
	if wall.EpochAnchorMs <= 0 {
		wall.EpochAnchorMs = 1767225600000
	}
	assignRaw, _ := json.Marshal(wall.Assignments)
	tilesRaw, _ := json.Marshal(wall.Tiles)
	if string(tilesRaw) == "null" || string(tilesRaw) == "" {
		tilesRaw = []byte("[]")
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO videowalls (id, workspace_id, name, rows, cols, screen_width_px, screen_height_px, screen_width_mm, screen_height_mm, bezel_top_mm, bezel_bottom_mm, bezel_left_mm, bezel_right_mm, playlist_id, epoch_anchor_ms, assignments_json, tiles_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		wall.ID, wall.WorkspaceID, wall.Name, wall.Rows, wall.Cols, wall.ScreenWidthPx, wall.ScreenHeightPx, wall.ScreenWidthMM, wall.ScreenHeightMM, wall.BezelTopMM, wall.BezelBottomMM, wall.BezelLeftMM, wall.BezelRightMM, wall.PlaylistID, wall.EpochAnchorMs, string(assignRaw), string(tilesRaw), nowRFC3339())
	return err
}

func (r *Repository) ListVideowalls(ctx context.Context, workspaceID string) ([]videowall.WallLayout, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, name, rows, cols, screen_width_px, screen_height_px, screen_width_mm, screen_height_mm, bezel_top_mm, bezel_bottom_mm, bezel_left_mm, bezel_right_mm, playlist_id, epoch_anchor_ms, assignments_json, COALESCE(tiles_json, '[]')
		FROM videowalls WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []videowall.WallLayout
	for rows.Next() {
		var w videowall.WallLayout
		var aRaw, tRaw string
		if err := rows.Scan(&w.ID, &w.WorkspaceID, &w.Name, &w.Rows, &w.Cols, &w.ScreenWidthPx, &w.ScreenHeightPx, &w.ScreenWidthMM, &w.ScreenHeightMM, &w.BezelTopMM, &w.BezelBottomMM, &w.BezelLeftMM, &w.BezelRightMM, &w.PlaylistID, &w.EpochAnchorMs, &aRaw, &tRaw); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(aRaw), &w.Assignments)
		_ = json.Unmarshal([]byte(tRaw), &w.Tiles)
		out = append(out, w)
	}
	return out, rows.Err()
}

func (r *Repository) GetVideowall(ctx context.Context, id string) (*videowall.WallLayout, error) {
	var w videowall.WallLayout
	var aRaw, tRaw string
	err := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, rows, cols, screen_width_px, screen_height_px, screen_width_mm, screen_height_mm, bezel_top_mm, bezel_bottom_mm, bezel_left_mm, bezel_right_mm, playlist_id, epoch_anchor_ms, assignments_json, COALESCE(tiles_json, '[]')
		FROM videowalls WHERE id = ?`, id).
		Scan(&w.ID, &w.WorkspaceID, &w.Name, &w.Rows, &w.Cols, &w.ScreenWidthPx, &w.ScreenHeightPx, &w.ScreenWidthMM, &w.ScreenHeightMM, &w.BezelTopMM, &w.BezelBottomMM, &w.BezelLeftMM, &w.BezelRightMM, &w.PlaylistID, &w.EpochAnchorMs, &aRaw, &tRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(aRaw), &w.Assignments)
	_ = json.Unmarshal([]byte(tRaw), &w.Tiles)
	return &w, nil
}

func (r *Repository) UpdateVideowall(ctx context.Context, wall *videowall.WallLayout) error {
	if wall.ScreenWidthPx <= 0 {
		wall.ScreenWidthPx = 1920
	}
	if wall.ScreenHeightPx <= 0 {
		wall.ScreenHeightPx = 1080
	}
	if wall.EpochAnchorMs <= 0 {
		wall.EpochAnchorMs = 1767225600000
	}
	assignRaw, _ := json.Marshal(wall.Assignments)
	tilesRaw, _ := json.Marshal(wall.Tiles)
	if string(tilesRaw) == "null" || string(tilesRaw) == "" {
		tilesRaw = []byte("[]")
	}
	_, err := r.db.Exec(ctx, `
		UPDATE videowalls
		SET name = ?, rows = ?, cols = ?, screen_width_px = ?, screen_height_px = ?, screen_width_mm = ?, screen_height_mm = ?, bezel_top_mm = ?, bezel_bottom_mm = ?, bezel_left_mm = ?, bezel_right_mm = ?, playlist_id = ?, epoch_anchor_ms = ?, assignments_json = ?, tiles_json = ?
		WHERE id = ?`,
		wall.Name, wall.Rows, wall.Cols, wall.ScreenWidthPx, wall.ScreenHeightPx, wall.ScreenWidthMM, wall.ScreenHeightMM, wall.BezelTopMM, wall.BezelBottomMM, wall.BezelLeftMM, wall.BezelRightMM, wall.PlaylistID, wall.EpochAnchorMs, string(assignRaw), string(tilesRaw), wall.ID)
	return err
}

func (r *Repository) DeleteVideowall(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM videowalls WHERE id = ?`, id)
	return err
}
