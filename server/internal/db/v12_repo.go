package db

import (
	"context"
	"database/sql"
	"errors"
)

// DeviceConfig stores per-screen remote configuration enforced via signed manifests.
type DeviceConfig struct {
	DeviceID                string `json:"device_id"`
	RotationDegrees         int    `json:"rotation_degrees"`
	MasterVolume            int    `json:"master_volume"`
	BandwidthKbps           int    `json:"bandwidth_kbps"`
	ScreenshotIntervalSec   int    `json:"screenshot_interval_sec"`
	Resolution              string `json:"resolution"`
	NTPServer               string `json:"ntp_server"`
	Fullscreen              bool   `json:"fullscreen"`
	AlwaysOnTop             bool   `json:"always_on_top"`
	KioskMode               bool   `json:"kiosk_mode"`
	ForceTemplateResolution bool   `json:"force_template_resolution"`
	DisplayFit              string `json:"display_fit"`
	LetterboxColor          string `json:"letterbox_color"`
	KioskUnlockPasswordHash string `json:"-"`
	KioskPasswordSet        bool   `json:"kiosk_password_set"`
	EmergencyArrowDirection string `json:"emergency_arrow_direction"`
	EdgeCacheURL            string `json:"edge_cache_url"`
	EdgeCacheToken          string `json:"edge_cache_token,omitempty"`
	UpdatedAt               string `json:"updated_at"`
}

// TenantQuota defines commercial plan limits and reseller billing metadata per workspace.
type TenantQuota struct {
	WorkspaceID       string `json:"workspace_id"`
	PlanTier          string `json:"plan_tier"`
	MaxDevices        int    `json:"max_devices"`
	MaxStorageMB      int    `json:"max_storage_mb"`
	MaxUsers          int    `json:"max_users"`
	MonthlyPriceCents int    `json:"monthly_price_cents"`
	BillingEmail      string `json:"billing_email"`
	BillingStatus     string `json:"billing_status"`
	UpdatedAt         string `json:"updated_at"`
}

// PluginAsset maps an installed plugin's relative file path to its CAS SHA-256 blob and MIME type.
type PluginAsset struct {
	WorkspaceID string `json:"workspace_id"`
	PluginID    string `json:"plugin_id"`
	AssetPath   string `json:"asset_path"`
	SHA256      string `json:"sha256"`
	MimeType    string `json:"mime_type"`
}

func (r *Repository) GetDeviceConfig(ctx context.Context, deviceID string) (*DeviceConfig, error) {
	row := r.db.QueryRow(ctx, `
		SELECT device_id, rotation_degrees, master_volume, bandwidth_kbps, screenshot_interval_sec, resolution, ntp_server, fullscreen, always_on_top, kiosk_mode, force_template_resolution, display_fit, letterbox_color, COALESCE(kiosk_unlock_password_hash, ''), COALESCE(emergency_arrow_direction, ''), COALESCE(edge_cache_url, ''), COALESCE(edge_cache_token, ''), updated_at
		FROM device_configs WHERE device_id = ?`, deviceID)
	var cfg DeviceConfig
	var fsInt, aotInt, kioskInt, forceTplInt int
	err := row.Scan(&cfg.DeviceID, &cfg.RotationDegrees, &cfg.MasterVolume, &cfg.BandwidthKbps, &cfg.ScreenshotIntervalSec, &cfg.Resolution, &cfg.NTPServer, &fsInt, &aotInt, &kioskInt, &forceTplInt, &cfg.DisplayFit, &cfg.LetterboxColor, &cfg.KioskUnlockPasswordHash, &cfg.EmergencyArrowDirection, &cfg.EdgeCacheURL, &cfg.EdgeCacheToken, &cfg.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return &DeviceConfig{
			DeviceID:              deviceID,
			RotationDegrees:       0,
			MasterVolume:          100,
			BandwidthKbps:         0,
			ScreenshotIntervalSec: 300,
			NTPServer:             "pool.ntp.org",
			DisplayFit:            "contain",
			LetterboxColor:        "#000000",
		}, nil
	}
	if err != nil {
		return nil, err
	}
	if cfg.NTPServer == "" {
		cfg.NTPServer = "pool.ntp.org"
	}
	if cfg.DisplayFit == "" {
		cfg.DisplayFit = "contain"
	}
	if cfg.LetterboxColor == "" {
		cfg.LetterboxColor = "#000000"
	}
	cfg.Fullscreen = fsInt != 0
	cfg.AlwaysOnTop = aotInt != 0
	cfg.KioskMode = kioskInt != 0
	cfg.ForceTemplateResolution = forceTplInt != 0
	cfg.KioskPasswordSet = cfg.KioskUnlockPasswordHash != ""
	return &cfg, nil
}

func (r *Repository) UpsertDeviceConfig(ctx context.Context, cfg *DeviceConfig) error {
	cfg.UpdatedAt = nowRFC3339()
	if cfg.NTPServer == "" {
		cfg.NTPServer = "pool.ntp.org"
	}
	if cfg.DisplayFit == "" {
		cfg.DisplayFit = "contain"
	}
	if cfg.LetterboxColor == "" {
		cfg.LetterboxColor = "#000000"
	}
	cfg.KioskPasswordSet = cfg.KioskUnlockPasswordHash != ""
	fsInt, aotInt, kioskInt, forceTplInt := 0, 0, 0, 0
	if cfg.Fullscreen {
		fsInt = 1
	}
	if cfg.AlwaysOnTop {
		aotInt = 1
	}
	if cfg.KioskMode {
		kioskInt = 1
	}
	if cfg.ForceTemplateResolution {
		forceTplInt = 1
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO device_configs (device_id, rotation_degrees, master_volume, bandwidth_kbps, screenshot_interval_sec, resolution, ntp_server, fullscreen, always_on_top, kiosk_mode, force_template_resolution, display_fit, letterbox_color, kiosk_unlock_password_hash, emergency_arrow_direction, edge_cache_url, edge_cache_token, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(device_id) DO UPDATE SET
			rotation_degrees = excluded.rotation_degrees,
			master_volume = excluded.master_volume,
			bandwidth_kbps = excluded.bandwidth_kbps,
			screenshot_interval_sec = excluded.screenshot_interval_sec,
			resolution = excluded.resolution,
			ntp_server = excluded.ntp_server,
			fullscreen = excluded.fullscreen,
			always_on_top = excluded.always_on_top,
			kiosk_mode = excluded.kiosk_mode,
			force_template_resolution = excluded.force_template_resolution,
			display_fit = excluded.display_fit,
			letterbox_color = excluded.letterbox_color,
			kiosk_unlock_password_hash = excluded.kiosk_unlock_password_hash,
			emergency_arrow_direction = excluded.emergency_arrow_direction,
			edge_cache_url = excluded.edge_cache_url,
			edge_cache_token = excluded.edge_cache_token,
			updated_at = excluded.updated_at`,
		cfg.DeviceID, cfg.RotationDegrees, cfg.MasterVolume, cfg.BandwidthKbps, cfg.ScreenshotIntervalSec, cfg.Resolution, cfg.NTPServer, fsInt, aotInt, kioskInt, forceTplInt, cfg.DisplayFit, cfg.LetterboxColor, cfg.KioskUnlockPasswordHash, cfg.EmergencyArrowDirection, cfg.EdgeCacheURL, cfg.EdgeCacheToken, cfg.UpdatedAt,
	)
	return err
}

func (r *Repository) GetTenantQuota(ctx context.Context, workspaceID string) (*TenantQuota, error) {
	row := r.db.QueryRow(ctx, `
		SELECT workspace_id, plan_tier, max_devices, max_storage_mb, max_users,
		       monthly_price_cents, billing_email, billing_status, updated_at
		FROM tenant_quotas WHERE workspace_id = ?`, workspaceID)
	var q TenantQuota
	err := row.Scan(
		&q.WorkspaceID, &q.PlanTier, &q.MaxDevices, &q.MaxStorageMB, &q.MaxUsers,
		&q.MonthlyPriceCents, &q.BillingEmail, &q.BillingStatus, &q.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return &TenantQuota{
			WorkspaceID:   workspaceID,
			PlanTier:      "community",
			BillingStatus: "active",
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return &q, nil
}

func (r *Repository) UpsertTenantQuota(ctx context.Context, q *TenantQuota) error {
	if q.PlanTier == "" {
		q.PlanTier = "community"
	}
	if q.BillingStatus == "" {
		q.BillingStatus = "active"
	}
	q.UpdatedAt = nowRFC3339()
	_, err := r.db.Exec(ctx, `
		INSERT INTO tenant_quotas (
			workspace_id, plan_tier, max_devices, max_storage_mb, max_users,
			monthly_price_cents, billing_email, billing_status, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(workspace_id) DO UPDATE SET
			plan_tier = excluded.plan_tier,
			max_devices = excluded.max_devices,
			max_storage_mb = excluded.max_storage_mb,
			max_users = excluded.max_users,
			monthly_price_cents = excluded.monthly_price_cents,
			billing_email = excluded.billing_email,
			billing_status = excluded.billing_status,
			updated_at = excluded.updated_at`,
		q.WorkspaceID, q.PlanTier, q.MaxDevices, q.MaxStorageMB, q.MaxUsers,
		q.MonthlyPriceCents, q.BillingEmail, q.BillingStatus, q.UpdatedAt,
	)
	return err
}

func (r *Repository) ListTenantQuotas(ctx context.Context) (map[string]TenantQuota, error) {
	rows, err := r.db.Query(ctx, `
		SELECT workspace_id, plan_tier, max_devices, max_storage_mb, max_users,
		       monthly_price_cents, billing_email, billing_status, updated_at
		FROM tenant_quotas`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]TenantQuota)
	for rows.Next() {
		var q TenantQuota
		if err := rows.Scan(
			&q.WorkspaceID, &q.PlanTier, &q.MaxDevices, &q.MaxStorageMB, &q.MaxUsers,
			&q.MonthlyPriceCents, &q.BillingEmail, &q.BillingStatus, &q.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out[q.WorkspaceID] = q
	}
	return out, rows.Err()
}

func (r *Repository) CountApprovedDevices(ctx context.Context, workspaceID string) (int, error) {
	var count int
	err := r.db.QueryRow(ctx, `SELECT COUNT(1) FROM devices WHERE workspace_id = ? AND pairing_status = 'approved'`, workspaceID).Scan(&count)
	return count, err
}

func (r *Repository) GetWorkspaceStorageBytes(ctx context.Context, workspaceID string) (int64, error) {
	var total int64
	err := r.db.QueryRow(ctx, `SELECT COALESCE(SUM(size_bytes), 0) FROM media_assets WHERE workspace_id = ?`, workspaceID).Scan(&total)
	return total, err
}

func (r *Repository) UpsertPluginAsset(ctx context.Context, asset *PluginAsset) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO plugin_assets (workspace_id, plugin_id, asset_path, sha256, mime_type)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(workspace_id, plugin_id, asset_path) DO UPDATE SET
			sha256 = excluded.sha256,
			mime_type = excluded.mime_type`,
		asset.WorkspaceID, asset.PluginID, asset.AssetPath, asset.SHA256, asset.MimeType,
	)
	return err
}

func (r *Repository) GetPluginAsset(ctx context.Context, workspaceID, pluginID, assetPath string) (*PluginAsset, error) {
	row := r.db.QueryRow(ctx, `
		SELECT workspace_id, plugin_id, asset_path, sha256, mime_type
		FROM plugin_assets WHERE workspace_id = ? AND plugin_id = ? AND asset_path = ?`,
		workspaceID, pluginID, assetPath,
	)
	var a PluginAsset
	err := row.Scan(&a.WorkspaceID, &a.PluginID, &a.AssetPath, &a.SHA256, &a.MimeType)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *Repository) ListPluginAssets(ctx context.Context, workspaceID, pluginID string) ([]PluginAsset, error) {
	rows, err := r.db.Query(ctx, `
		SELECT workspace_id, plugin_id, asset_path, sha256, mime_type
		FROM plugin_assets WHERE workspace_id = ? AND plugin_id = ? ORDER BY asset_path ASC`,
		workspaceID, pluginID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PluginAsset
	for rows.Next() {
		var a PluginAsset
		if err := rows.Scan(&a.WorkspaceID, &a.PluginID, &a.AssetPath, &a.SHA256, &a.MimeType); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *Repository) DeletePluginAssets(ctx context.Context, workspaceID, pluginID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM plugin_assets WHERE workspace_id = ? AND plugin_id = ?`, workspaceID, pluginID)
	return err
}

func (r *Repository) ListPluginKV(ctx context.Context, workspaceID, pluginID string) (map[string]string, error) {
	rows, err := r.db.Query(ctx, `
		SELECT k, v FROM plugin_kv WHERE workspace_id = ? AND plugin_id = ? ORDER BY k ASC`,
		workspaceID, pluginID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

func (r *Repository) UpsertPluginKV(ctx context.Context, workspaceID, pluginID, key, value string) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO plugin_kv (workspace_id, plugin_id, k, v, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(workspace_id, plugin_id, k) DO UPDATE SET
			v = excluded.v,
			updated_at = excluded.updated_at`,
		workspaceID, pluginID, key, value, nowRFC3339(),
	)
	return err
}

func (r *Repository) DeletePluginKV(ctx context.Context, workspaceID, pluginID, key string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM plugin_kv WHERE workspace_id = ? AND plugin_id = ? AND k = ?`, workspaceID, pluginID, key)
	return err
}

func (r *Repository) DeleteAllPluginKV(ctx context.Context, workspaceID, pluginID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM plugin_kv WHERE workspace_id = ? AND plugin_id = ?`, workspaceID, pluginID)
	return err
}
