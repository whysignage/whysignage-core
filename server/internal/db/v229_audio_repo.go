package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
)

type AudioProfile struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	ConfigJSON  string `json:"config_json"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func NormalizeDeviceMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "hybrid":
		return "hybrid"
	case "audio_only":
		return "audio_only"
	default:
		return "signage"
	}
}

func DeriveBillingProfile(deviceMode, rawBilling string) string {
	switch strings.ToLower(strings.TrimSpace(rawBilling)) {
	case "audio_only":
		return "audio_only"
	case "screen":
		if NormalizeDeviceMode(deviceMode) == "audio_only" {
			return "audio_only"
		}
		return "screen"
	default:
		if NormalizeDeviceMode(deviceMode) == "audio_only" {
			return "audio_only"
		}
		return "screen"
	}
}

func (r *Repository) CountApprovedDevicesByBillingProfile(ctx context.Context, workspaceID, billingProfile string) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE workspace_id = ? AND pairing_status = 'approved' AND COALESCE(NULLIF(billing_profile, ''), 'screen') = ?`,
		workspaceID, billingProfile).Scan(&n)
	return n, err
}

func (r *Repository) UpdateDeviceAudioFields(ctx context.Context, id, deviceMode, billingProfile, audioProfileID string) error {
	mode := NormalizeDeviceMode(deviceMode)
	bp := DeriveBillingProfile(mode, billingProfile)
	_, err := r.db.Exec(ctx, `UPDATE devices SET device_mode = ?, billing_profile = ?, audio_profile_id = ? WHERE id = ?`,
		mode, bp, strings.TrimSpace(audioProfileID), id)
	return err
}

func (r *Repository) UpdateGroupAudioProfile(ctx context.Context, id, audioProfileID string) error {
	_, err := r.db.Exec(ctx, `UPDATE device_groups SET audio_profile_id = ? WHERE id = ?`,
		strings.TrimSpace(audioProfileID), id)
	return err
}

func (r *Repository) ListAudioProfiles(ctx context.Context, workspaceID string) ([]AudioProfile, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, name, description, enabled, config_json, created_at, updated_at
		FROM audio_profiles WHERE workspace_id = ? ORDER BY name ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AudioProfile, 0)
	for rows.Next() {
		var p AudioProfile
		var enabledInt int
		if err := rows.Scan(&p.ID, &p.WorkspaceID, &p.Name, &p.Description, &enabledInt, &p.ConfigJSON, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.Enabled = enabledInt != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repository) GetAudioProfile(ctx context.Context, workspaceID, id string) (*AudioProfile, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, description, enabled, config_json, created_at, updated_at
		FROM audio_profiles WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	var p AudioProfile
	var enabledInt int
	err := row.Scan(&p.ID, &p.WorkspaceID, &p.Name, &p.Description, &enabledInt, &p.ConfigJSON, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.Enabled = enabledInt != 0
	return &p, nil
}

func (r *Repository) CreateAudioProfile(ctx context.Context, p *AudioProfile) error {
	if p.ID == "" {
		p.ID = "aud-" + uuid.NewString()[:8]
	}
	now := nowRFC3339()
	if p.CreatedAt == "" {
		p.CreatedAt = now
	}
	if p.UpdatedAt == "" {
		p.UpdatedAt = now
	}
	if strings.TrimSpace(p.ConfigJSON) == "" || !json.Valid([]byte(p.ConfigJSON)) {
		p.ConfigJSON = "{}"
	}
	enabledInt := 0
	if p.Enabled {
		enabledInt = 1
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO audio_profiles (id, workspace_id, name, description, enabled, config_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.WorkspaceID, p.Name, p.Description, enabledInt, p.ConfigJSON, p.CreatedAt, p.UpdatedAt,
	)
	return err
}

func (r *Repository) UpdateAudioProfile(ctx context.Context, p *AudioProfile) error {
	p.UpdatedAt = nowRFC3339()
	if strings.TrimSpace(p.ConfigJSON) == "" || !json.Valid([]byte(p.ConfigJSON)) {
		p.ConfigJSON = "{}"
	}
	enabledInt := 0
	if p.Enabled {
		enabledInt = 1
	}
	res, err := r.db.Exec(ctx, `
		UPDATE audio_profiles SET name = ?, description = ?, enabled = ?, config_json = ?, updated_at = ?
		WHERE workspace_id = ? AND id = ?`,
		p.Name, p.Description, enabledInt, p.ConfigJSON, p.UpdatedAt, p.WorkspaceID, p.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteAudioProfile(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM audio_profiles WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, _ = r.db.Exec(ctx, `UPDATE devices SET audio_profile_id = '' WHERE workspace_id = ? AND audio_profile_id = ?`, workspaceID, id)
	_, _ = r.db.Exec(ctx, `UPDATE device_groups SET audio_profile_id = '' WHERE workspace_id = ? AND audio_profile_id = ?`, workspaceID, id)
	return nil
}

func (r *Repository) ListDeviceIDsForAudioProfile(ctx context.Context, workspaceID, profileID string) ([]string, error) {
	rows, err := r.db.Query(ctx, `
		SELECT d.id
		FROM devices d
		LEFT JOIN device_groups g ON d.group_id = g.id
		WHERE d.workspace_id = ?
		  AND (d.audio_profile_id = ? OR (COALESCE(d.audio_profile_id, '') = '' AND COALESCE(g.audio_profile_id, '') = ?))`,
		workspaceID, profileID, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
