package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/tagexpr"
)

// DisplayOutput represents an independent physical video output (e.g., HDMI-1, HDMI-2)
// attached to a multi-output player node, supporting independent or extended videowall modes.
type DisplayOutput struct {
	ID                 string                    `json:"id"`
	WorkspaceID        string                    `json:"workspace_id"`
	DeviceID           string                    `json:"device_id"`
	OutputPort         string                    `json:"output_port"`
	Name               string                    `json:"name"`
	TemplateID         string                    `json:"template_id"`
	PlaylistID         string                    `json:"playlist_id,omitempty"`
	Resolution         string                    `json:"resolution"`
	Orientation        string                    `json:"orientation"`
	XOffset            int                       `json:"x_offset"`
	YOffset            int                       `json:"y_offset"`
	Mode               string                    `json:"mode"`
	BezelConfig        *protocol.BezelConfigSpec `json:"bezel_config,omitempty"`
	Enabled            bool                      `json:"enabled"`
	Connected          bool                      `json:"connected"`
	DetectedResolution string                    `json:"detected_resolution,omitempty"`
	RefreshHz          int                       `json:"refresh_hz,omitempty"`
	LastSeenAt         string                    `json:"last_seen_at,omitempty"`
	CreatedAt          string                    `json:"created_at"`
	UpdatedAt          string                    `json:"updated_at"`
}

const displayOutputSelectCols = `id, workspace_id, device_id, output_port, COALESCE(name,''), COALESCE(template_id,''),
	COALESCE(playlist_id,''), COALESCE(resolution,''), COALESCE(orientation,'landscape'), COALESCE(x_offset,0), COALESCE(y_offset,0),
	COALESCE(NULLIF(mode,''),'independent'), COALESCE(bezel_config_json,'{}'), enabled,
	connected, COALESCE(detected_resolution,''), COALESCE(refresh_hz,60), COALESCE(last_seen_at,''), created_at, updated_at`

func scanDisplayOutput(sc interface{ Scan(...any) error }) (DisplayOutput, error) {
	var o DisplayOutput
	enabled := flexBool{defaultVal: true}
	connected := flexBool{defaultVal: true}
	var bezelRaw string
	err := sc.Scan(
		&o.ID, &o.WorkspaceID, &o.DeviceID, &o.OutputPort, &o.Name,
		&o.TemplateID, &o.PlaylistID, &o.Resolution, &o.Orientation, &o.XOffset, &o.YOffset,
		&o.Mode, &bezelRaw, &enabled,
		&connected, &o.DetectedResolution, &o.RefreshHz, &o.LastSeenAt, &o.CreatedAt, &o.UpdatedAt,
	)
	o.Enabled = enabled.val
	o.Connected = connected.val
	if bezelRaw != "" && bezelRaw != "{}" && bezelRaw != "null" {
		var bc protocol.BezelConfigSpec
		if json.Unmarshal([]byte(bezelRaw), &bc) == nil {
			o.BezelConfig = &bc
		}
	}
	return o, err
}

// UpdateDisplayOutputTelemetry records live plug status, EDID resolution, and refresh rate for an output port.
func (r *Repository) UpdateDisplayOutputTelemetry(ctx context.Context, deviceID string, outputs []protocol.DisplayOutputTelemetry) error {
	if deviceID == "" || len(outputs) == 0 {
		return nil
	}
	now := nowRFC3339()
	for _, item := range outputs {
		port := strings.TrimSpace(item.OutputPort)
		if port == "" {
			continue
		}
		hz := item.RefreshHz
		if hz <= 0 {
			hz = 60
		}
		_, err := r.db.Exec(ctx, `
			UPDATE display_outputs
			SET connected = ?, detected_resolution = ?, refresh_hz = ?, last_seen_at = ?
			WHERE device_id = ? AND LOWER(output_port) = LOWER(?)`,
			item.Connected, strings.TrimSpace(item.Resolution), hz, now, deviceID, port,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

// SaveDisplayOutput creates or updates an output slot for a device.
// If ID is omitted, an existing slot matching (device_id, output_port) is updated in place.
func (r *Repository) SaveDisplayOutput(ctx context.Context, out *DisplayOutput) error {
	out.OutputPort = strings.TrimSpace(out.OutputPort)
	out.Name = strings.TrimSpace(out.Name)
	if out.Orientation == "" {
		out.Orientation = "landscape"
	}
	if out.Mode == "" {
		out.Mode = "independent"
	}
	bezelRaw := "{}"
	if out.BezelConfig != nil {
		if b, err := json.Marshal(out.BezelConfig); err == nil {
			bezelRaw = string(b)
		}
	}
	now := nowRFC3339()
	out.UpdatedAt = now
	enabledInt := 0
	if out.Enabled {
		enabledInt = 1
	}

	if out.ID == "" && out.DeviceID != "" && out.OutputPort != "" {
		if existing, err := r.GetDisplayOutputByPort(ctx, out.DeviceID, out.OutputPort); err == nil {
			out.ID = existing.ID
			out.CreatedAt = existing.CreatedAt
		}
	}

	if out.ID != "" {
		res, err := r.db.Exec(ctx, `
			UPDATE display_outputs
			SET output_port = ?, name = ?, template_id = ?, playlist_id = ?, resolution = ?, orientation = ?,
			    x_offset = ?, y_offset = ?, mode = ?, bezel_config_json = ?, enabled = ?, updated_at = ?
			WHERE id = ? AND device_id = ?`,
			out.OutputPort, out.Name, out.TemplateID, out.PlaylistID, out.Resolution, out.Orientation,
			out.XOffset, out.YOffset, out.Mode, bezelRaw, enabledInt, out.UpdatedAt, out.ID, out.DeviceID,
		)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			if out.CreatedAt == "" {
				if cur, gErr := r.GetDisplayOutput(ctx, out.ID); gErr == nil {
					out.CreatedAt = cur.CreatedAt
				}
			}
			return nil
		}
	} else {
		out.ID = "out-" + uuid.NewString()[:8]
	}

	if out.CreatedAt == "" {
		out.CreatedAt = now
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO display_outputs (
			id, workspace_id, device_id, output_port, name, template_id, playlist_id,
			resolution, orientation, x_offset, y_offset, mode, bezel_config_json, enabled, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		out.ID, out.WorkspaceID, out.DeviceID, out.OutputPort, out.Name, out.TemplateID, out.PlaylistID,
		out.Resolution, out.Orientation, out.XOffset, out.YOffset, out.Mode, bezelRaw, enabledInt, out.CreatedAt, out.UpdatedAt,
	)
	return err
}

// ListDisplayOutputs returns all outputs configured for a device ordered by port name.
func (r *Repository) ListDisplayOutputs(ctx context.Context, deviceID string) ([]DisplayOutput, error) {
	rows, err := r.db.Query(ctx, `SELECT `+displayOutputSelectCols+` FROM display_outputs WHERE device_id = ? ORDER BY output_port ASC, created_at ASC`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DisplayOutput{}
	for rows.Next() {
		item, err := scanDisplayOutput(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// GetDisplayOutput fetches a single display output by ID.
func (r *Repository) GetDisplayOutput(ctx context.Context, id string) (*DisplayOutput, error) {
	row := r.db.QueryRow(ctx, `SELECT `+displayOutputSelectCols+` FROM display_outputs WHERE id = ?`, id)
	item, err := scanDisplayOutput(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// GetDisplayOutputByPort resolves a display output by device ID and case-insensitive port name (e.g. HDMI-2).
func (r *Repository) GetDisplayOutputByPort(ctx context.Context, deviceID, port string) (*DisplayOutput, error) {
	row := r.db.QueryRow(ctx, `SELECT `+displayOutputSelectCols+` FROM display_outputs WHERE device_id = ? AND LOWER(output_port) = LOWER(?)`, deviceID, strings.TrimSpace(port))
	item, err := scanDisplayOutput(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// DeleteDisplayOutput removes a configured output slot from a device.
func (r *Repository) DeleteDisplayOutput(ctx context.Context, deviceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM display_outputs WHERE id = ? AND device_id = ?`, id, deviceID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateDeviceTags replaces the normalized tag list on a device.
func (r *Repository) UpdateDeviceTags(ctx context.Context, id string, tags []string) ([]string, error) {
	norm := tagexpr.NormalizeTags(tags)
	raw, _ := json.Marshal(norm)
	res, err := r.db.Exec(ctx, `UPDATE devices SET tags = ? WHERE id = ?`, string(raw), id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return norm, nil
}

// ListMediaAssetsWithOptions lists workspace media assets with optional archived inclusion.
func (r *Repository) ListMediaAssetsWithOptions(ctx context.Context, workspaceID string, includeArchived bool) ([]MediaAsset, error) {
	q := `SELECT ` + mediaSelectCols + ` FROM media_assets WHERE workspace_id = ?`
	if !includeArchived {
		q += ` AND COALESCE(archived_at, '') = ''`
	}
	q += ` ORDER BY created_at DESC`
	rows, err := r.db.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MediaAsset{}
	for rows.Next() {
		item, err := scanMediaRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ArchiveMediaAsset marks a media asset as archived (empty string unarchives it).
func (r *Repository) ArchiveMediaAsset(ctx context.Context, id, archivedAt string) error {
	_, err := r.db.Exec(ctx, `UPDATE media_assets SET archived_at = ? WHERE id = ?`, archivedAt, id)
	return err
}

// MarkMediaExpiryNotified records when an expiring-soon alert was sent for a media asset.
func (r *Repository) MarkMediaExpiryNotified(ctx context.Context, id, notifiedAt string) error {
	_, err := r.db.Exec(ctx, `UPDATE media_assets SET expiry_notified_at = ? WHERE id = ?`, notifiedAt, id)
	return err
}
