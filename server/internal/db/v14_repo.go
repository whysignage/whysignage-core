package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/whysignage/whysignage-core/pkg/protocol"
)

// TemplateSchedule defines recurring Dayparting/date rules for switching a screen's active Template.
type TemplateSchedule struct {
	ID              string   `json:"id"`
	WorkspaceID     string   `json:"workspace_id"`
	Name            string   `json:"name"`
	TemplateID      string   `json:"template_id"`
	TargetDeviceIDs []string `json:"target_device_ids"`
	TargetTagExpr   string   `json:"target_tag_expr,omitempty"`
	StartDate       string   `json:"start_date,omitempty"`
	EndDate         string   `json:"end_date,omitempty"`
	DaysOfWeek      []int    `json:"days_of_week,omitempty"`
	StartHHMM       string   `json:"start_hhmm,omitempty"`
	EndHHMM         string   `json:"end_hhmm,omitempty"`
	TimeMode        string   `json:"time_mode,omitempty"`
	Priority        int      `json:"priority"`
	Enabled         bool     `json:"enabled"`
	CreatedAt       string   `json:"created_at"`
}

// HTML5BundleAsset stores an unpacked file from an offline HTML5 .zip package in CAS.
type HTML5BundleAsset struct {
	WorkspaceID string `json:"workspace_id"`
	MediaID     string `json:"media_id"`
	AssetPath   string `json:"asset_path"`
	SHA256      string `json:"sha256"`
	MimeType    string `json:"mime_type"`
}

func (r *Repository) ListTemplateSchedules(ctx context.Context, workspaceID string) ([]TemplateSchedule, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, name, template_id, target_device_ids_json, COALESCE(target_tag_expr, ''),
		       start_date, end_date, days_of_week_json, start_hhmm, end_hhmm,
		       COALESCE(NULLIF(time_mode, ''), 'utc'), priority, enabled, created_at
		FROM template_schedules WHERE workspace_id = ? ORDER BY priority ASC, created_at ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TemplateSchedule
	for rows.Next() {
		var ts TemplateSchedule
		var devJSON, daysJSON string
		enabled := flexBool{defaultVal: true}
		if err := rows.Scan(
			&ts.ID, &ts.WorkspaceID, &ts.Name, &ts.TemplateID, &devJSON, &ts.TargetTagExpr,
			&ts.StartDate, &ts.EndDate, &daysJSON, &ts.StartHHMM, &ts.EndHHMM,
			&ts.TimeMode, &ts.Priority, &enabled, &ts.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(devJSON), &ts.TargetDeviceIDs)
		_ = json.Unmarshal([]byte(daysJSON), &ts.DaysOfWeek)
		if ts.TargetDeviceIDs == nil {
			ts.TargetDeviceIDs = []string{}
		}
		ts.Enabled = enabled.val
		out = append(out, ts)
	}
	return out, rows.Err()
}

func (r *Repository) SaveTemplateSchedule(ctx context.Context, ts *TemplateSchedule) error {
	if ts.ID == "" {
		ts.ID = "tsc-" + uuid.NewString()[:8]
	}
	if ts.Priority <= 0 {
		ts.Priority = 4
	}
	ts.TimeMode = protocol.NormalizeTimeMode(ts.TimeMode)
	devRaw, _ := json.Marshal(ts.TargetDeviceIDs)
	daysRaw, _ := json.Marshal(ts.DaysOfWeek)
	enabledInt := 0
	if ts.Enabled {
		enabledInt = 1
	}
	var count int
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1) FROM template_schedules WHERE id = ?`, ts.ID).Scan(&count)
	if count == 0 {
		ts.CreatedAt = nowRFC3339()
		_, err := r.db.Exec(ctx, `
			INSERT INTO template_schedules (
				id, workspace_id, name, template_id, target_device_ids_json, target_tag_expr,
				start_date, end_date, days_of_week_json, start_hhmm, end_hhmm,
				time_mode, priority, enabled, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ts.ID, ts.WorkspaceID, ts.Name, ts.TemplateID, string(devRaw), ts.TargetTagExpr,
			ts.StartDate, ts.EndDate, string(daysRaw), ts.StartHHMM, ts.EndHHMM,
			ts.TimeMode, ts.Priority, enabledInt, ts.CreatedAt,
		)
		return err
	}
	_, err := r.db.Exec(ctx, `
		UPDATE template_schedules SET
			name = ?,
			template_id = ?,
			target_device_ids_json = ?,
			target_tag_expr = ?,
			start_date = ?,
			end_date = ?,
			days_of_week_json = ?,
			start_hhmm = ?,
			end_hhmm = ?,
			time_mode = ?,
			priority = ?,
			enabled = ?
		WHERE id = ?`,
		ts.Name, ts.TemplateID, string(devRaw), ts.TargetTagExpr,
		ts.StartDate, ts.EndDate, string(daysRaw), ts.StartHHMM, ts.EndHHMM,
		ts.TimeMode, ts.Priority, enabledInt, ts.ID,
	)
	return err
}

func (r *Repository) GetTemplateSchedule(ctx context.Context, id string) (*TemplateSchedule, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, template_id, target_device_ids_json, COALESCE(target_tag_expr, ''),
		       start_date, end_date, days_of_week_json, start_hhmm, end_hhmm,
		       COALESCE(NULLIF(time_mode, ''), 'utc'), priority, enabled, created_at
		FROM template_schedules WHERE id = ?`, id)
	var ts TemplateSchedule
	var devJSON, daysJSON string
	enabled := flexBool{defaultVal: true}
	if err := row.Scan(
		&ts.ID, &ts.WorkspaceID, &ts.Name, &ts.TemplateID, &devJSON, &ts.TargetTagExpr,
		&ts.StartDate, &ts.EndDate, &daysJSON, &ts.StartHHMM, &ts.EndHHMM,
		&ts.TimeMode, &ts.Priority, &enabled, &ts.CreatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	_ = json.Unmarshal([]byte(devJSON), &ts.TargetDeviceIDs)
	_ = json.Unmarshal([]byte(daysJSON), &ts.DaysOfWeek)
	if ts.TargetDeviceIDs == nil {
		ts.TargetDeviceIDs = []string{}
	}
	ts.Enabled = enabled.val
	return &ts, nil
}

func (r *Repository) DeleteTemplateSchedule(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM template_schedules WHERE id = ?`, id)
	return err
}

func (r *Repository) UpsertHTML5BundleAsset(ctx context.Context, a *HTML5BundleAsset) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO html5_bundle_assets (workspace_id, media_id, asset_path, sha256, mime_type)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(workspace_id, media_id, asset_path) DO UPDATE SET
			sha256 = excluded.sha256,
			mime_type = excluded.mime_type`,
		a.WorkspaceID, a.MediaID, a.AssetPath, a.SHA256, a.MimeType,
	)
	return err
}

func (r *Repository) GetHTML5BundleAsset(ctx context.Context, workspaceID, mediaID, assetPath string) (*HTML5BundleAsset, error) {
	row := r.db.QueryRow(ctx, `
		SELECT workspace_id, media_id, asset_path, sha256, mime_type
		FROM html5_bundle_assets WHERE workspace_id = ? AND media_id = ? AND asset_path = ?`,
		workspaceID, mediaID, assetPath,
	)
	var a HTML5BundleAsset
	err := row.Scan(&a.WorkspaceID, &a.MediaID, &a.AssetPath, &a.SHA256, &a.MimeType)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *Repository) ListHTML5BundleAssets(ctx context.Context, workspaceID, mediaID string) ([]HTML5BundleAsset, error) {
	rows, err := r.db.Query(ctx, `
		SELECT workspace_id, media_id, asset_path, sha256, mime_type
		FROM html5_bundle_assets WHERE workspace_id = ? AND media_id = ?`, workspaceID, mediaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HTML5BundleAsset
	for rows.Next() {
		var a HTML5BundleAsset
		if err := rows.Scan(&a.WorkspaceID, &a.MediaID, &a.AssetPath, &a.SHA256, &a.MimeType); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *Repository) DeleteHTML5BundleAssets(ctx context.Context, workspaceID, mediaID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM html5_bundle_assets WHERE workspace_id = ? AND media_id = ?`, workspaceID, mediaID)
	return err
}
