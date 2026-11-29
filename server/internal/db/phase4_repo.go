package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/videowall"
)

type TenantSummary struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ServerID      string `json:"server_id"`
	UIMode        string `json:"ui_mode"`
	DefaultLocale string `json:"default_locale"`
	DeviceCount   int    `json:"device_count"`
	UserCount     int    `json:"user_count"`
	CreatedAt     string `json:"created_at"`
}

type TenantBranding struct {
	WorkspaceID   string `json:"workspace_id"`
	Domain        string `json:"domain"`
	BrandName     string `json:"brand_name"`
	Subtitle      string `json:"subtitle"`
	LogoURL       string `json:"logo_url"`
	PrimaryColor  string `json:"primary_color"`
	HidePoweredBy bool   `json:"hide_powered_by"`
	UpdatedAt     string `json:"updated_at"`
}

type SSOProviderRecord struct {
	ID          string         `json:"id"`
	WorkspaceID string         `json:"workspace_id"`
	Kind        string         `json:"kind"` // oidc, saml, ldap
	Name        string         `json:"name"`
	Config      map[string]any `json:"config"`
	Enabled     bool           `json:"enabled"`
	CreatedAt   string         `json:"created_at"`
}

type EnterpriseLicenseRecord struct {
	ID           string `json:"id"`
	WorkspaceID  string `json:"workspace_id"`
	OrgName      string `json:"org_name"`
	Tier         string `json:"tier"`
	ClaimsJSON   string `json:"claims_json"`
	SignatureB64 string `json:"signature_b64"`
	ExpiresAt    string `json:"expires_at"`
	CreatedAt    string `json:"created_at"`
}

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
	TotalEvents       int     `json:"total_events"`
	AvgOccupancy      float64 `json:"avg_occupancy"`
	AvgDwellMs        float64 `json:"avg_dwell_ms"`
	TotalVoiceIntents int     `json:"total_voice_intents"`
	RecentEvents      []EdgeAIEvent `json:"recent_events"`
}

type DataBoundSourceRecord struct {
	ID             string            `json:"id"`
	WorkspaceID    string            `json:"workspace_id"`
	Name           string            `json:"name"`
	Kind           string            `json:"kind"`
	URL            string            `json:"url"`
	RootPath       string            `json:"root_path"`
	Headers        map[string]string `json:"headers"`
	CachedRowsJSON string            `json:"cached_rows_json"`
	LastSyncAt     string            `json:"last_sync_at"`
	LastError      string            `json:"last_error"`
	CreatedAt      string            `json:"created_at"`
}

// Multi-Tenant Workspace Management
func (r *Repository) ListTenantWorkspaces(ctx context.Context) ([]TenantSummary, error) {
	rows, err := r.db.Query(ctx, `
		SELECT w.id, w.name, w.server_id, w.ui_mode, w.default_locale, w.created_at,
		       (SELECT COUNT(1) FROM devices d WHERE d.workspace_id = w.id) AS device_count,
		       (SELECT COUNT(1) FROM users u WHERE u.workspace_id = w.id) AS user_count
		FROM workspaces w ORDER BY w.created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TenantSummary
	for rows.Next() {
		var t TenantSummary
		if err := rows.Scan(&t.ID, &t.Name, &t.ServerID, &t.UIMode, &t.DefaultLocale, &t.CreatedAt, &t.DeviceCount, &t.UserCount); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *Repository) GetWorkspaceByID(ctx context.Context, id string) (*Workspace, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, name, server_id, ui_mode, default_locale,
		       server_pub_ed25519, server_priv_ed25519, server_pub_x25519, server_priv_x25519,
		       COALESCE(pairing_window_until, ''), max_pending_devices,
		       COALESCE(kiosk_unlock_password_hash, ''), COALESCE(map_tile_url, ''), COALESCE(retention_days, 30), created_at
		FROM workspaces WHERE id = ?`, id)
	var ws Workspace
	err := row.Scan(
		&ws.ID, &ws.Name, &ws.ServerID, &ws.UIMode, &ws.DefaultLocale,
		&ws.ServerPubEd25519, &ws.ServerPrivEd25519, &ws.ServerPubX25519, &ws.ServerPrivX25519,
		&ws.PairingWindowUntil, &ws.MaxPendingDevices, &ws.KioskUnlockPasswordHash, &ws.MapTileURL, &ws.RetentionDays, &ws.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	ws.KioskPasswordSet = ws.KioskUnlockPasswordHash != ""
	if ws.RetentionDays <= 0 {
		ws.RetentionDays = 30
	}
	return &ws, err
}

func (r *Repository) GetWorkspaceByServerID(ctx context.Context, serverID string) (*Workspace, error) {
	clean := strings.TrimSpace(serverID)
	if clean == "" {
		return nil, ErrNotFound
	}
	row := r.db.QueryRow(ctx, `
		SELECT id, name, server_id, ui_mode, default_locale,
		       server_pub_ed25519, server_priv_ed25519, server_pub_x25519, server_priv_x25519,
		       COALESCE(pairing_window_until, ''), max_pending_devices,
		       COALESCE(kiosk_unlock_password_hash, ''), COALESCE(map_tile_url, ''), COALESCE(retention_days, 30), created_at
		FROM workspaces WHERE LOWER(server_id) = LOWER(?) LIMIT 1`, clean)
	var ws Workspace
	err := row.Scan(
		&ws.ID, &ws.Name, &ws.ServerID, &ws.UIMode, &ws.DefaultLocale,
		&ws.ServerPubEd25519, &ws.ServerPrivEd25519, &ws.ServerPubX25519, &ws.ServerPrivX25519,
		&ws.PairingWindowUntil, &ws.MaxPendingDevices, &ws.KioskUnlockPasswordHash, &ws.MapTileURL, &ws.RetentionDays, &ws.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	ws.KioskPasswordSet = ws.KioskUnlockPasswordHash != ""
	if ws.RetentionDays <= 0 {
		ws.RetentionDays = 30
	}
	return &ws, err
}

func (r *Repository) CountUsersByWorkspace(ctx context.Context, workspaceID string) (int, error) {
	var count int
	err := r.db.QueryRow(ctx, `SELECT COUNT(1) FROM users WHERE workspace_id = ?`, workspaceID).Scan(&count)
	return count, err
}

func (r *Repository) CreateTenantWorkspace(ctx context.Context, name, locale string) (*Workspace, error) {
	serverID, err := wscrypto.GenerateServerID()
	if err != nil {
		return nil, err
	}
	edPub, edPriv, err := wscrypto.GenerateEd25519KeyPair()
	if err != nil {
		return nil, err
	}
	xPriv, xPub, err := wscrypto.GenerateX25519KeyPair()
	if err != nil {
		return nil, err
	}
	if locale == "" {
		locale = "it"
	}
	ws := &Workspace{
		ID:                "ws-" + uuid.NewString()[:8],
		Name:              name,
		ServerID:          serverID,
		UIMode:            "pro",
		DefaultLocale:     locale,
		ServerPubEd25519:  wscrypto.EncodeBase64(edPub),
		ServerPrivEd25519: wscrypto.EncodeBase64(edPriv),
		ServerPubX25519:   wscrypto.EncodeBase64(xPub.Bytes()),
		ServerPrivX25519:  wscrypto.EncodeBase64(xPriv.Bytes()),
		MaxPendingDevices: 20,
		CreatedAt:         nowRFC3339(),
	}
	_, err = r.db.Exec(ctx, `
		INSERT INTO workspaces (
			id, name, server_id, ui_mode, default_locale,
			server_pub_ed25519, server_priv_ed25519, server_pub_x25519, server_priv_x25519,
			pairing_window_until, max_pending_devices, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?)`,
		ws.ID, ws.Name, ws.ServerID, ws.UIMode, ws.DefaultLocale,
		ws.ServerPubEd25519, ws.ServerPrivEd25519, ws.ServerPubX25519, ws.ServerPrivX25519,
		ws.MaxPendingDevices, ws.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	if err := r.EnsureSystemRoles(ctx, ws.ID); err != nil {
		return nil, err
	}
	return ws, nil
}

// White-Label Branding
func (r *Repository) GetBranding(ctx context.Context, workspaceID string) (TenantBranding, error) {
	var b TenantBranding
	err := r.db.QueryRow(ctx, `
		SELECT workspace_id, domain, brand_name, subtitle, logo_url, primary_color, hide_powered_by, updated_at
		FROM tenant_branding WHERE workspace_id = ?`, workspaceID).
		Scan(&b.WorkspaceID, &b.Domain, &b.BrandName, &b.Subtitle, &b.LogoURL, &b.PrimaryColor, &b.HidePoweredBy, &b.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return TenantBranding{
			WorkspaceID:  workspaceID,
			BrandName:    "WhySignage",
			Subtitle:     "Open-Source Multi-Zone Digital Signage",
			PrimaryColor: "#6366f1",
		}, nil
	}
	return b, err
}

func (r *Repository) GetBrandingByDomain(ctx context.Context, domain string) (TenantBranding, error) {
	var b TenantBranding
	err := r.db.QueryRow(ctx, `
		SELECT workspace_id, domain, brand_name, subtitle, logo_url, primary_color, hide_powered_by, updated_at
		FROM tenant_branding WHERE domain = ? LIMIT 1`, domain).
		Scan(&b.WorkspaceID, &b.Domain, &b.BrandName, &b.Subtitle, &b.LogoURL, &b.PrimaryColor, &b.HidePoweredBy, &b.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r.GetBranding(ctx, "ws-default")
	}
	return b, err
}

func (r *Repository) SaveBranding(ctx context.Context, b *TenantBranding) error {
	if b.PrimaryColor == "" {
		b.PrimaryColor = "#6366f1"
	}
	b.UpdatedAt = nowRFC3339()
	var count int
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1) FROM tenant_branding WHERE workspace_id = ?`, b.WorkspaceID).Scan(&count)
	if count == 0 {
		_, err := r.db.Exec(ctx, `
			INSERT INTO tenant_branding (workspace_id, domain, brand_name, subtitle, logo_url, primary_color, hide_powered_by, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			b.WorkspaceID, b.Domain, b.BrandName, b.Subtitle, b.LogoURL, b.PrimaryColor, b.HidePoweredBy, b.UpdatedAt)
		return err
	}
	_, err := r.db.Exec(ctx, `
		UPDATE tenant_branding
		SET domain = ?, brand_name = ?, subtitle = ?, logo_url = ?, primary_color = ?, hide_powered_by = ?, updated_at = ?
		WHERE workspace_id = ?`,
		b.Domain, b.BrandName, b.Subtitle, b.LogoURL, b.PrimaryColor, b.HidePoweredBy, b.UpdatedAt, b.WorkspaceID)
	return err
}

// SSO Providers
func (r *Repository) SaveSSOProvider(ctx context.Context, p *SSOProviderRecord) error {
	if p.ID == "" {
		p.ID = "sso-" + uuid.NewString()[:8]
	}
	p.CreatedAt = nowRFC3339()
	rawCfg, _ := json.Marshal(p.Config)
	_, err := r.db.Exec(ctx, `
		INSERT INTO sso_providers (id, workspace_id, kind, name, config_json, enabled, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.WorkspaceID, p.Kind, p.Name, string(rawCfg), p.Enabled, p.CreatedAt)
	return err
}

func (r *Repository) ListSSOProviders(ctx context.Context, workspaceID string, onlyEnabled bool) ([]SSOProviderRecord, error) {
	query := `SELECT id, workspace_id, kind, name, config_json, enabled, created_at FROM sso_providers WHERE 1=1`
	var args []any
	if workspaceID != "" {
		query += ` AND workspace_id = ?`
		args = append(args, workspaceID)
	}
	if onlyEnabled {
		query += ` AND enabled = ?`
		args = append(args, true)
	}
	query += ` ORDER BY created_at DESC`
	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SSOProviderRecord
	for rows.Next() {
		var p SSOProviderRecord
		var rawCfg string
		if err := rows.Scan(&p.ID, &p.WorkspaceID, &p.Kind, &p.Name, &rawCfg, &p.Enabled, &p.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(rawCfg), &p.Config)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repository) GetSSOProvider(ctx context.Context, id string) (*SSOProviderRecord, error) {
	var p SSOProviderRecord
	var rawCfg string
	err := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, kind, name, config_json, enabled, created_at
		FROM sso_providers WHERE id = ?`, id).
		Scan(&p.ID, &p.WorkspaceID, &p.Kind, &p.Name, &rawCfg, &p.Enabled, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(rawCfg), &p.Config)
	return &p, nil
}

func (r *Repository) DeleteSSOProvider(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM sso_providers WHERE id = ?`, id)
	return err
}

// Enterprise License
func (r *Repository) SaveLicense(ctx context.Context, lic *EnterpriseLicenseRecord) error {
	if lic.ID == "" {
		lic.ID = "lic-" + uuid.NewString()[:8]
	}
	lic.CreatedAt = nowRFC3339()
	_, err := r.db.Exec(ctx, `
		INSERT INTO enterprise_licenses (id, workspace_id, org_name, tier, claims_json, signature_b64, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		lic.ID, lic.WorkspaceID, lic.OrgName, lic.Tier, lic.ClaimsJSON, lic.SignatureB64, lic.ExpiresAt, lic.CreatedAt)
	return err
}

func (r *Repository) GetLatestLicense(ctx context.Context, workspaceID string) (*EnterpriseLicenseRecord, error) {
	var lic EnterpriseLicenseRecord
	err := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, org_name, tier, claims_json, signature_b64, expires_at, created_at
		FROM enterprise_licenses WHERE workspace_id = ? ORDER BY created_at DESC LIMIT 1`, workspaceID).
		Scan(&lic.ID, &lic.WorkspaceID, &lic.OrgName, &lic.Tier, &lic.ClaimsJSON, &lic.SignatureB64, &lic.ExpiresAt, &lic.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return &EnterpriseLicenseRecord{
			WorkspaceID: workspaceID,
			OrgName:     "WhySignage Community",
			Tier:        "community",
		}, nil
	}
	return &lic, err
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
	hdrsRaw, _ := json.Marshal(src.Headers)
	_, err := r.db.Exec(ctx, `
		INSERT INTO databound_sources (id, workspace_id, name, kind, url, root_path, headers_json, cached_rows_json, last_sync_at, last_error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		src.ID, src.WorkspaceID, src.Name, src.Kind, src.URL, src.RootPath, string(hdrsRaw), src.CachedRowsJSON, src.LastSyncAt, src.LastError, src.CreatedAt)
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
		_ = json.Unmarshal([]byte(hRaw), &s.Headers)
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
	_ = json.Unmarshal([]byte(hRaw), &s.Headers)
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
