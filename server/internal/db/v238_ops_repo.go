package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

func opsNowUTC() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func opsShortToken(bytesLen int) string {
	b := make([]byte, bytesLen)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func sanitizeSlug(raw, prefix string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	prevDash := false
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return prefix + "-" + opsShortToken(4)
	}
	return out
}

func mustJSON(v any, fallback string) string {
	if v == nil {
		return fallback
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fallback
	}
	return string(b)
}

// ---------- Workspace Entitlements ----------

type WorkspaceEntitlementRecord struct {
	WorkspaceID    string          `json:"workspace_id"`
	DeploymentMode string          `json:"deployment_mode"`
	PlanTier       string          `json:"plan_tier"`
	ActiveAddons   []string        `json:"active_addons"`
	OverrideFlags  map[string]bool `json:"override_flags"`
	UpdatedAt      string          `json:"updated_at"`
}

func (r *Repository) GetWorkspaceEntitlements(ctx context.Context, workspaceID string) (*WorkspaceEntitlementRecord, error) {
	var rec WorkspaceEntitlementRecord
	var addonsRaw, flagsRaw string
	err := r.db.QueryRow(ctx, `SELECT workspace_id, deployment_mode, plan_tier, active_addons_json, override_flags_json, updated_at
		FROM workspace_entitlements WHERE workspace_id = ?`, workspaceID).
		Scan(&rec.WorkspaceID, &rec.DeploymentMode, &rec.PlanTier, &addonsRaw, &flagsRaw, &rec.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(addonsRaw), &rec.ActiveAddons)
	if rec.ActiveAddons == nil {
		rec.ActiveAddons = []string{}
	}
	_ = json.Unmarshal([]byte(flagsRaw), &rec.OverrideFlags)
	if rec.OverrideFlags == nil {
		rec.OverrideFlags = map[string]bool{}
	}
	return &rec, nil
}

func (r *Repository) UpsertWorkspaceEntitlements(ctx context.Context, rec *WorkspaceEntitlementRecord) error {
	if rec.UpdatedAt == "" {
		rec.UpdatedAt = opsNowUTC()
	}
	addonsJSON := mustJSON(rec.ActiveAddons, "[]")
	flagsJSON := mustJSON(rec.OverrideFlags, "{}")
	_, err := r.db.Exec(ctx, `INSERT INTO workspace_entitlements (workspace_id, deployment_mode, plan_tier, active_addons_json, override_flags_json, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (workspace_id) DO UPDATE SET
			deployment_mode = excluded.deployment_mode,
			plan_tier = excluded.plan_tier,
			active_addons_json = excluded.active_addons_json,
			override_flags_json = excluded.override_flags_json,
			updated_at = excluded.updated_at`,
		rec.WorkspaceID, rec.DeploymentMode, rec.PlanTier, addonsJSON, flagsJSON, rec.UpdatedAt)
	return err
}

// ---------- 1. sheets-sync ----------

type OpsSheetsFeed struct {
	ID                 string           `json:"id"`
	WorkspaceID        string           `json:"workspace_id"`
	Name               string           `json:"name"`
	Slug               string           `json:"slug"`
	SourceURL          string           `json:"source_url"`
	SourceFormat       string           `json:"source_format"`
	AuthHeaderEnc      string           `json:"-"`
	HasAuthHeader      bool             `json:"has_auth_header"`
	ThemePreset        string           `json:"theme_preset"`
	HideOutOfStock     bool             `json:"hide_out_of_stock"`
	StockColumn        string           `json:"stock_column"`
	RefreshIntervalSec int              `json:"refresh_interval_sec"`
	PaginationSec      int              `json:"pagination_sec"`
	ColumnMapping      map[string]any   `json:"column_mapping"`
	ConditionalRules   []map[string]any `json:"conditional_rules"`
	CustomCSS          string           `json:"custom_css"`
	CachedRows         []map[string]any `json:"cached_rows"`
	PayloadSHA256      string           `json:"payload_sha256"`
	LastSyncedAt       string           `json:"last_synced_at"`
	LastError          string           `json:"last_error"`
	CreatedAt          string           `json:"created_at"`
	UpdatedAt          string           `json:"updated_at"`
}

func scanSheetsFeed(scan func(dest ...any) error) (*OpsSheetsFeed, error) {
	var f OpsSheetsFeed
	var hideInt int
	var colMapRaw, rulesRaw, rowsRaw string
	err := scan(
		&f.ID, &f.WorkspaceID, &f.Name, &f.Slug, &f.SourceURL, &f.SourceFormat,
		&f.AuthHeaderEnc, &f.ThemePreset, &hideInt, &f.StockColumn,
		&f.RefreshIntervalSec, &f.PaginationSec, &colMapRaw, &rulesRaw, &f.CustomCSS,
		&rowsRaw, &f.PayloadSHA256, &f.LastSyncedAt, &f.LastError, &f.CreatedAt, &f.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	f.HideOutOfStock = hideInt != 0
	f.HasAuthHeader = strings.TrimSpace(f.AuthHeaderEnc) != ""
	_ = json.Unmarshal([]byte(colMapRaw), &f.ColumnMapping)
	if f.ColumnMapping == nil {
		f.ColumnMapping = map[string]any{}
	}
	_ = json.Unmarshal([]byte(rulesRaw), &f.ConditionalRules)
	if f.ConditionalRules == nil {
		f.ConditionalRules = []map[string]any{}
	}
	_ = json.Unmarshal([]byte(rowsRaw), &f.CachedRows)
	if f.CachedRows == nil {
		f.CachedRows = []map[string]any{}
	}
	return &f, nil
}

func (r *Repository) ensureUniqueOpsSlug(ctx context.Context, table, slug, excludeID string) string {
	base := sanitizeSlug(slug, "ops")
	cand := base
	for i := 0; i < 20; i++ {
		var count int
		q := fmt.Sprintf("SELECT COUNT(1) FROM %s WHERE slug = ? AND id <> ?", table)
		_ = r.db.QueryRow(ctx, q, cand, excludeID).Scan(&count)
		if count == 0 {
			return cand
		}
		cand = fmt.Sprintf("%s-%s", base, opsShortToken(2))
	}
	return base + "-" + opsShortToken(4)
}

func (r *Repository) CreateOpsSheetsFeed(ctx context.Context, f *OpsSheetsFeed) error {
	if f.ID == "" {
		f.ID = uuid.NewString()
	}
	f.Slug = r.ensureUniqueOpsSlug(ctx, "ops_sheets_feeds", f.Slug, f.ID)
	now := opsNowUTC()
	f.CreatedAt = now
	f.UpdatedAt = now
	if f.RefreshIntervalSec < 30 {
		f.RefreshIntervalSec = 300
	}
	if f.PaginationSec < 3 {
		f.PaginationSec = 10
	}
	if f.SourceFormat == "" {
		f.SourceFormat = "csv"
	}
	if f.ThemePreset == "" {
		f.ThemePreset = "clean_light"
	}
	if f.StockColumn == "" {
		f.StockColumn = "stato"
	}
	f.HasAuthHeader = strings.TrimSpace(f.AuthHeaderEnc) != ""
	_, err := r.db.Exec(ctx, `INSERT INTO ops_sheets_feeds
		(id, workspace_id, name, slug, source_url, source_format, auth_header_enc, theme_preset, hide_out_of_stock, stock_column, refresh_interval_sec, pagination_sec, column_mapping_json, conditional_rules_json, custom_css, cached_rows_json, payload_sha256, last_synced_at, last_error, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.WorkspaceID, f.Name, f.Slug, f.SourceURL, f.SourceFormat, f.AuthHeaderEnc, f.ThemePreset,
		boolToInt(f.HideOutOfStock), f.StockColumn, f.RefreshIntervalSec, f.PaginationSec,
		mustJSON(f.ColumnMapping, "{}"), mustJSON(f.ConditionalRules, "[]"), f.CustomCSS,
		mustJSON(f.CachedRows, "[]"), f.PayloadSHA256, f.LastSyncedAt, f.LastError, f.CreatedAt, f.UpdatedAt,
	)
	return err
}

func (r *Repository) ListOpsSheetsFeeds(ctx context.Context, workspaceID string) ([]OpsSheetsFeed, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, slug, source_url, source_format, auth_header_enc, theme_preset, hide_out_of_stock, stock_column, refresh_interval_sec, pagination_sec, column_mapping_json, conditional_rules_json, custom_css, cached_rows_json, payload_sha256, last_synced_at, last_error, created_at, updated_at
		FROM ops_sheets_feeds WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsSheetsFeed{}
	for rows.Next() {
		item, err := scanSheetsFeed(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetOpsSheetsFeed(ctx context.Context, id string) (*OpsSheetsFeed, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, source_url, source_format, auth_header_enc, theme_preset, hide_out_of_stock, stock_column, refresh_interval_sec, pagination_sec, column_mapping_json, conditional_rules_json, custom_css, cached_rows_json, payload_sha256, last_synced_at, last_error, created_at, updated_at
		FROM ops_sheets_feeds WHERE id = ?`, id)
	item, err := scanSheetsFeed(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) GetOpsSheetsFeedBySlug(ctx context.Context, slug string) (*OpsSheetsFeed, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, source_url, source_format, auth_header_enc, theme_preset, hide_out_of_stock, stock_column, refresh_interval_sec, pagination_sec, column_mapping_json, conditional_rules_json, custom_css, cached_rows_json, payload_sha256, last_synced_at, last_error, created_at, updated_at
		FROM ops_sheets_feeds WHERE slug = ?`, slug)
	item, err := scanSheetsFeed(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) UpdateOpsSheetsFeed(ctx context.Context, f *OpsSheetsFeed) error {
	f.UpdatedAt = opsNowUTC()
	f.HasAuthHeader = strings.TrimSpace(f.AuthHeaderEnc) != ""
	_, err := r.db.Exec(ctx, `UPDATE ops_sheets_feeds SET
		name = ?, source_url = ?, source_format = ?, auth_header_enc = ?, theme_preset = ?,
		hide_out_of_stock = ?, stock_column = ?, refresh_interval_sec = ?, pagination_sec = ?,
		column_mapping_json = ?, conditional_rules_json = ?, custom_css = ?,
		cached_rows_json = ?, payload_sha256 = ?, last_synced_at = ?, last_error = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		f.Name, f.SourceURL, f.SourceFormat, f.AuthHeaderEnc, f.ThemePreset,
		boolToInt(f.HideOutOfStock), f.StockColumn, f.RefreshIntervalSec, f.PaginationSec,
		mustJSON(f.ColumnMapping, "{}"), mustJSON(f.ConditionalRules, "[]"), f.CustomCSS,
		mustJSON(f.CachedRows, "[]"), f.PayloadSHA256, f.LastSyncedAt, f.LastError, f.UpdatedAt,
		f.ID, f.WorkspaceID,
	)
	return err
}

func (r *Repository) DeleteOpsSheetsFeed(ctx context.Context, id, workspaceID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM ops_sheets_feeds WHERE id = ? AND workspace_id = ?`, id, workspaceID)
	return err
}

// ---------- 2. auth-dashboard-proxy ----------

type OpsAuthProxy struct {
	ID                 string           `json:"id"`
	WorkspaceID        string           `json:"workspace_id"`
	Name               string           `json:"name"`
	Slug               string           `json:"slug"`
	TargetURL          string           `json:"target_url"`
	AuthType           string           `json:"auth_type"`
	HeaderName         string           `json:"header_name"`
	SecretEnc          string           `json:"-"`
	ExtraHeadersEnc    string           `json:"-"`
	HasSecret          bool             `json:"has_secret"`
	HasExtraHeaders    bool             `json:"has_extra_headers"`
	LoginSteps         []map[string]any `json:"login_steps"`
	CropRectSelector   string           `json:"crop_rect_selector"`
	RefreshIntervalSec int              `json:"refresh_interval_sec"`
	StripFrameHeaders  bool             `json:"strip_frame_headers"`
	FallbackMediaID    string           `json:"fallback_media_id"`
	SnapshotB64        string           `json:"-"`
	SnapshotSHA256     string           `json:"snapshot_sha256"`
	SnapshotAt         string           `json:"snapshot_at"`
	AlertOnError       bool             `json:"alert_on_error"`
	LastStatusCode     int              `json:"last_status_code"`
	LastError          string           `json:"last_error"`
	CreatedAt          string           `json:"created_at"`
	UpdatedAt          string           `json:"updated_at"`
}

func scanAuthProxy(scan func(dest ...any) error) (*OpsAuthProxy, error) {
	var p OpsAuthProxy
	var stepsRaw string
	var stripInt, alertInt int
	err := scan(
		&p.ID, &p.WorkspaceID, &p.Name, &p.Slug, &p.TargetURL, &p.AuthType, &p.HeaderName,
		&p.SecretEnc, &p.ExtraHeadersEnc, &stepsRaw, &p.CropRectSelector, &p.RefreshIntervalSec,
		&stripInt, &p.FallbackMediaID, &p.SnapshotB64, &p.SnapshotSHA256, &p.SnapshotAt,
		&alertInt, &p.LastStatusCode, &p.LastError, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	p.StripFrameHeaders = stripInt != 0
	p.AlertOnError = alertInt != 0
	p.HasSecret = strings.TrimSpace(p.SecretEnc) != ""
	p.HasExtraHeaders = strings.TrimSpace(p.ExtraHeadersEnc) != ""
	_ = json.Unmarshal([]byte(stepsRaw), &p.LoginSteps)
	if p.LoginSteps == nil {
		p.LoginSteps = []map[string]any{}
	}
	return &p, nil
}

func (r *Repository) CreateOpsAuthProxy(ctx context.Context, p *OpsAuthProxy) error {
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	p.Slug = r.ensureUniqueOpsSlug(ctx, "ops_auth_proxies", p.Slug, p.ID)
	now := opsNowUTC()
	p.CreatedAt = now
	p.UpdatedAt = now
	if p.AuthType == "" {
		p.AuthType = "bearer"
	}
	if p.HeaderName == "" {
		p.HeaderName = "Authorization"
	}
	if p.RefreshIntervalSec < 15 {
		p.RefreshIntervalSec = 300
	}
	p.HasSecret = strings.TrimSpace(p.SecretEnc) != ""
	p.HasExtraHeaders = strings.TrimSpace(p.ExtraHeadersEnc) != ""
	_, err := r.db.Exec(ctx, `INSERT INTO ops_auth_proxies
		(id, workspace_id, name, slug, target_url, auth_type, header_name, secret_enc, extra_headers_enc, login_steps_json, crop_rect_selector, refresh_interval_sec, strip_frame_headers, fallback_media_id, snapshot_b64, snapshot_sha256, snapshot_at, alert_on_error, last_status_code, last_error, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.WorkspaceID, p.Name, p.Slug, p.TargetURL, p.AuthType, p.HeaderName, p.SecretEnc, p.ExtraHeadersEnc,
		mustJSON(p.LoginSteps, "[]"), p.CropRectSelector, p.RefreshIntervalSec, boolToInt(p.StripFrameHeaders),
		p.FallbackMediaID, p.SnapshotB64, p.SnapshotSHA256, p.SnapshotAt, boolToInt(p.AlertOnError),
		p.LastStatusCode, p.LastError, p.CreatedAt, p.UpdatedAt,
	)
	return err
}

func (r *Repository) ListOpsAuthProxies(ctx context.Context, workspaceID string) ([]OpsAuthProxy, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, slug, target_url, auth_type, header_name, secret_enc, extra_headers_enc, login_steps_json, crop_rect_selector, refresh_interval_sec, strip_frame_headers, fallback_media_id, snapshot_b64, snapshot_sha256, snapshot_at, alert_on_error, last_status_code, last_error, created_at, updated_at
		FROM ops_auth_proxies WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsAuthProxy{}
	for rows.Next() {
		item, err := scanAuthProxy(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetOpsAuthProxy(ctx context.Context, id string) (*OpsAuthProxy, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, target_url, auth_type, header_name, secret_enc, extra_headers_enc, login_steps_json, crop_rect_selector, refresh_interval_sec, strip_frame_headers, fallback_media_id, snapshot_b64, snapshot_sha256, snapshot_at, alert_on_error, last_status_code, last_error, created_at, updated_at
		FROM ops_auth_proxies WHERE id = ?`, id)
	item, err := scanAuthProxy(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) GetOpsAuthProxyBySlug(ctx context.Context, slug string) (*OpsAuthProxy, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, target_url, auth_type, header_name, secret_enc, extra_headers_enc, login_steps_json, crop_rect_selector, refresh_interval_sec, strip_frame_headers, fallback_media_id, snapshot_b64, snapshot_sha256, snapshot_at, alert_on_error, last_status_code, last_error, created_at, updated_at
		FROM ops_auth_proxies WHERE slug = ?`, slug)
	item, err := scanAuthProxy(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) UpdateOpsAuthProxy(ctx context.Context, p *OpsAuthProxy) error {
	p.UpdatedAt = opsNowUTC()
	p.HasSecret = strings.TrimSpace(p.SecretEnc) != ""
	p.HasExtraHeaders = strings.TrimSpace(p.ExtraHeadersEnc) != ""
	_, err := r.db.Exec(ctx, `UPDATE ops_auth_proxies SET
		name = ?, target_url = ?, auth_type = ?, header_name = ?, secret_enc = ?, extra_headers_enc = ?,
		login_steps_json = ?, crop_rect_selector = ?, refresh_interval_sec = ?, strip_frame_headers = ?,
		fallback_media_id = ?, snapshot_b64 = ?, snapshot_sha256 = ?, snapshot_at = ?,
		alert_on_error = ?, last_status_code = ?, last_error = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		p.Name, p.TargetURL, p.AuthType, p.HeaderName, p.SecretEnc, p.ExtraHeadersEnc,
		mustJSON(p.LoginSteps, "[]"), p.CropRectSelector, p.RefreshIntervalSec, boolToInt(p.StripFrameHeaders),
		p.FallbackMediaID, p.SnapshotB64, p.SnapshotSHA256, p.SnapshotAt,
		boolToInt(p.AlertOnError), p.LastStatusCode, p.LastError, p.UpdatedAt,
		p.ID, p.WorkspaceID,
	)
	return err
}

func (r *Repository) DeleteOpsAuthProxy(ctx context.Context, id, workspaceID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM ops_auth_proxies WHERE id = ? AND workspace_id = ?`, id, workspaceID)
	return err
}

// ---------- 3. room-signage ----------

type OpsRoomEvent struct {
	UID       string `json:"uid"`
	Title     string `json:"title"`
	Organizer string `json:"organizer,omitempty"`
	StartUTC  string `json:"start_utc"`
	EndUTC    string `json:"end_utc"`
	Source    string `json:"source"` // ics | instant_qr
}

type OpsMeetingRoom struct {
	ID             string         `json:"id"`
	WorkspaceID    string         `json:"workspace_id"`
	Name           string         `json:"name"`
	Slug           string         `json:"slug"`
	RoomCode       string         `json:"room_code"`
	ICSURL         string         `json:"ics_url"`
	AuthHeaderEnc  string         `json:"-"`
	HasAuthHeader  bool           `json:"has_auth_header"`
	Theme          string         `json:"theme"`
	PrivacyMode    bool           `json:"privacy_mode"`
	QRInstantBook  bool           `json:"qr_instant_book"`
	AutoReleaseMin int            `json:"auto_release_min"`
	WorkHoursStart string         `json:"work_hours_start"`
	WorkHoursEnd   string         `json:"work_hours_end"`
	LogoURL        string         `json:"logo_url"`
	CachedEvents   []OpsRoomEvent `json:"cached_events"`
	PayloadSHA256  string         `json:"payload_sha256"`
	LastSyncedAt   string         `json:"last_synced_at"`
	LastError      string         `json:"last_error"`
	QRMode         string         `json:"qr_mode"`
	CreatedAt      string         `json:"created_at"`
	UpdatedAt      string         `json:"updated_at"`
}

type OpsRoomBooking struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	RoomID      string `json:"room_id"`
	Title       string `json:"title"`
	BookedBy    string `json:"booked_by"`
	StartUTC    string `json:"start_utc"`
	EndUTC      string `json:"end_utc"`
	DurationMin int    `json:"duration_min"`
	Status      string `json:"status"`
	CreatedAt   string `json:"created_at"`
}

func scanMeetingRoom(scan func(dest ...any) error) (*OpsMeetingRoom, error) {
	var rm OpsMeetingRoom
	var privInt, qrInt int
	var eventsRaw string
	err := scan(
		&rm.ID, &rm.WorkspaceID, &rm.Name, &rm.Slug, &rm.RoomCode, &rm.ICSURL, &rm.AuthHeaderEnc,
		&rm.Theme, &privInt, &qrInt, &rm.AutoReleaseMin, &rm.WorkHoursStart, &rm.WorkHoursEnd,
		&rm.LogoURL, &eventsRaw, &rm.PayloadSHA256, &rm.LastSyncedAt, &rm.LastError, &rm.QRMode,
		&rm.CreatedAt, &rm.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	rm.PrivacyMode = privInt != 0
	rm.QRInstantBook = qrInt != 0
	rm.QRMode = NormalizeQRSecurityMode(rm.QRMode, QRModeOneTimeDisplay)
	rm.HasAuthHeader = strings.TrimSpace(rm.AuthHeaderEnc) != ""
	_ = json.Unmarshal([]byte(eventsRaw), &rm.CachedEvents)
	if rm.CachedEvents == nil {
		rm.CachedEvents = []OpsRoomEvent{}
	}
	return &rm, nil
}

func (r *Repository) CreateOpsMeetingRoom(ctx context.Context, rm *OpsMeetingRoom) error {
	if rm.ID == "" {
		rm.ID = uuid.NewString()
	}
	rm.Slug = r.ensureUniqueOpsSlug(ctx, "ops_meeting_rooms", rm.Slug, rm.ID)
	now := opsNowUTC()
	rm.CreatedAt = now
	rm.UpdatedAt = now
	if rm.Theme == "" {
		rm.Theme = "classic_green_red"
	}
	if rm.AutoReleaseMin <= 0 {
		rm.AutoReleaseMin = 10
	}
	if rm.WorkHoursStart == "" {
		rm.WorkHoursStart = "08:00"
	}
	if rm.WorkHoursEnd == "" {
		rm.WorkHoursEnd = "20:00"
	}
	rm.QRMode = NormalizeQRSecurityMode(rm.QRMode, QRModeOneTimeDisplay)
	rm.HasAuthHeader = strings.TrimSpace(rm.AuthHeaderEnc) != ""
	_, err := r.db.Exec(ctx, `INSERT INTO ops_meeting_rooms
		(id, workspace_id, name, slug, room_code, ics_url, auth_header_enc, theme, privacy_mode, qr_instant_book, auto_release_min, work_hours_start, work_hours_end, logo_url, cached_events_json, payload_sha256, last_synced_at, last_error, qr_mode, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rm.ID, rm.WorkspaceID, rm.Name, rm.Slug, rm.RoomCode, rm.ICSURL, rm.AuthHeaderEnc, rm.Theme,
		boolToInt(rm.PrivacyMode), boolToInt(rm.QRInstantBook), rm.AutoReleaseMin, rm.WorkHoursStart, rm.WorkHoursEnd,
		rm.LogoURL, mustJSON(rm.CachedEvents, "[]"), rm.PayloadSHA256, rm.LastSyncedAt, rm.LastError, rm.QRMode, rm.CreatedAt, rm.UpdatedAt,
	)
	return err
}

func (r *Repository) ListOpsMeetingRooms(ctx context.Context, workspaceID string) ([]OpsMeetingRoom, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, slug, room_code, ics_url, auth_header_enc, theme, privacy_mode, qr_instant_book, auto_release_min, work_hours_start, work_hours_end, logo_url, cached_events_json, payload_sha256, last_synced_at, last_error, qr_mode, created_at, updated_at
		FROM ops_meeting_rooms WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsMeetingRoom{}
	for rows.Next() {
		item, err := scanMeetingRoom(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetOpsMeetingRoom(ctx context.Context, id string) (*OpsMeetingRoom, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, room_code, ics_url, auth_header_enc, theme, privacy_mode, qr_instant_book, auto_release_min, work_hours_start, work_hours_end, logo_url, cached_events_json, payload_sha256, last_synced_at, last_error, qr_mode, created_at, updated_at
		FROM ops_meeting_rooms WHERE id = ?`, id)
	item, err := scanMeetingRoom(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) GetOpsMeetingRoomBySlug(ctx context.Context, slug string) (*OpsMeetingRoom, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, room_code, ics_url, auth_header_enc, theme, privacy_mode, qr_instant_book, auto_release_min, work_hours_start, work_hours_end, logo_url, cached_events_json, payload_sha256, last_synced_at, last_error, qr_mode, created_at, updated_at
		FROM ops_meeting_rooms WHERE slug = ?`, slug)
	item, err := scanMeetingRoom(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) UpdateOpsMeetingRoom(ctx context.Context, rm *OpsMeetingRoom) error {
	rm.UpdatedAt = opsNowUTC()
	rm.QRMode = NormalizeQRSecurityMode(rm.QRMode, QRModeOneTimeDisplay)
	rm.HasAuthHeader = strings.TrimSpace(rm.AuthHeaderEnc) != ""
	_, err := r.db.Exec(ctx, `UPDATE ops_meeting_rooms SET
		name = ?, room_code = ?, ics_url = ?, auth_header_enc = ?, theme = ?, privacy_mode = ?, qr_instant_book = ?,
		auto_release_min = ?, work_hours_start = ?, work_hours_end = ?, logo_url = ?, cached_events_json = ?,
		payload_sha256 = ?, last_synced_at = ?, last_error = ?, qr_mode = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		rm.Name, rm.RoomCode, rm.ICSURL, rm.AuthHeaderEnc, rm.Theme, boolToInt(rm.PrivacyMode), boolToInt(rm.QRInstantBook),
		rm.AutoReleaseMin, rm.WorkHoursStart, rm.WorkHoursEnd, rm.LogoURL, mustJSON(rm.CachedEvents, "[]"),
		rm.PayloadSHA256, rm.LastSyncedAt, rm.LastError, rm.QRMode, rm.UpdatedAt, rm.ID, rm.WorkspaceID,
	)
	return err
}

func (r *Repository) DeleteOpsMeetingRoom(ctx context.Context, id, workspaceID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM ops_meeting_rooms WHERE id = ? AND workspace_id = ?`, id, workspaceID)
	return err
}

func (r *Repository) CreateOpsRoomBooking(ctx context.Context, b *OpsRoomBooking) error {
	if b.ID == "" {
		b.ID = uuid.NewString()
	}
	if b.CreatedAt == "" {
		b.CreatedAt = opsNowUTC()
	}
	if b.Status == "" {
		b.Status = "confirmed"
	}
	_, err := r.db.Exec(ctx, `INSERT INTO ops_room_bookings (id, workspace_id, room_id, title, booked_by, start_utc, end_utc, duration_min, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.ID, b.WorkspaceID, b.RoomID, b.Title, b.BookedBy, b.StartUTC, b.EndUTC, b.DurationMin, b.Status, b.CreatedAt,
	)
	return err
}

func (r *Repository) ListOpsRoomBookings(ctx context.Context, roomID string) ([]OpsRoomBooking, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, room_id, title, booked_by, start_utc, end_utc, duration_min, status, created_at
		FROM ops_room_bookings WHERE room_id = ? AND status <> 'released' ORDER BY start_utc ASC`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsRoomBooking{}
	for rows.Next() {
		var b OpsRoomBooking
		if err := rows.Scan(&b.ID, &b.WorkspaceID, &b.RoomID, &b.Title, &b.BookedBy, &b.StartUTC, &b.EndUTC, &b.DurationMin, &b.Status, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// ---------- 4. emergency-override ----------

type OpsEmergencyPreset struct {
	ID               string   `json:"id"`
	WorkspaceID      string   `json:"workspace_id"`
	Name             string   `json:"name"`
	Headline         string   `json:"headline"`
	Message          string   `json:"message"`
	Severity         string   `json:"severity"`
	BgColor          string   `json:"bg_color"`
	AudioAssetID     string   `json:"audio_asset_id"`
	MuteRadio        bool     `json:"mute_radio"`
	AutoExpireMin    int      `json:"auto_expire_min"`
	TargetGroupIDs   []string `json:"target_group_ids"`
	WebhookSecretEnc string   `json:"-"`
	HasWebhookSecret bool     `json:"has_webhook_secret"`
	CAPFeedURL       string   `json:"cap_feed_url"`
	CAPMinSeverity   string   `json:"cap_min_severity"`
	MQTTTopic        string   `json:"mqtt_topic"`
	CreatedAt        string   `json:"created_at"`
	UpdatedAt        string   `json:"updated_at"`
}

type OpsEmergencyLog struct {
	ID            string `json:"id"`
	WorkspaceID   string `json:"workspace_id"`
	PresetID      string `json:"preset_id"`
	OverrideID    string `json:"override_id"`
	TriggerSource string `json:"trigger_source"`
	TriggeredBy   string `json:"triggered_by"`
	Severity      string `json:"severity"`
	Headline      string `json:"headline"`
	Message       string `json:"message"`
	TargetScope   string `json:"target_scope"`
	MuteRadio     bool   `json:"mute_radio"`
	Status        string `json:"status"`
	ActivatedAt   string `json:"activated_at"`
	ClearedAt     string `json:"cleared_at"`
	ClearedBy     string `json:"cleared_by"`
}

func scanEmergencyPreset(scan func(dest ...any) error) (*OpsEmergencyPreset, error) {
	var p OpsEmergencyPreset
	var muteInt int
	var grpRaw string
	err := scan(
		&p.ID, &p.WorkspaceID, &p.Name, &p.Headline, &p.Message, &p.Severity, &p.BgColor,
		&p.AudioAssetID, &muteInt, &p.AutoExpireMin, &grpRaw, &p.WebhookSecretEnc,
		&p.CAPFeedURL, &p.CAPMinSeverity, &p.MQTTTopic, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	p.MuteRadio = muteInt != 0
	p.HasWebhookSecret = strings.TrimSpace(p.WebhookSecretEnc) != ""
	_ = json.Unmarshal([]byte(grpRaw), &p.TargetGroupIDs)
	if p.TargetGroupIDs == nil {
		p.TargetGroupIDs = []string{}
	}
	return &p, nil
}

func (r *Repository) CreateOpsEmergencyPreset(ctx context.Context, p *OpsEmergencyPreset) error {
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	now := opsNowUTC()
	p.CreatedAt = now
	p.UpdatedAt = now
	if p.Severity == "" {
		p.Severity = "Extreme"
	}
	if p.BgColor == "" {
		p.BgColor = "#b91c1c"
	}
	if p.AutoExpireMin <= 0 {
		p.AutoExpireMin = 60
	}
	if p.CAPMinSeverity == "" {
		p.CAPMinSeverity = "Severe"
	}
	p.HasWebhookSecret = strings.TrimSpace(p.WebhookSecretEnc) != ""
	_, err := r.db.Exec(ctx, `INSERT INTO ops_emergency_presets
		(id, workspace_id, name, headline, message, severity, bg_color, audio_asset_id, mute_radio, auto_expire_min, target_group_ids_json, webhook_secret_enc, cap_feed_url, cap_min_severity, mqtt_topic, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.WorkspaceID, p.Name, p.Headline, p.Message, p.Severity, p.BgColor, p.AudioAssetID,
		boolToInt(p.MuteRadio), p.AutoExpireMin, mustJSON(p.TargetGroupIDs, "[]"), p.WebhookSecretEnc,
		p.CAPFeedURL, p.CAPMinSeverity, p.MQTTTopic, p.CreatedAt, p.UpdatedAt,
	)
	return err
}

func (r *Repository) ListOpsEmergencyPresets(ctx context.Context, workspaceID string) ([]OpsEmergencyPreset, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, headline, message, severity, bg_color, audio_asset_id, mute_radio, auto_expire_min, target_group_ids_json, webhook_secret_enc, cap_feed_url, cap_min_severity, mqtt_topic, created_at, updated_at
		FROM ops_emergency_presets WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsEmergencyPreset{}
	for rows.Next() {
		item, err := scanEmergencyPreset(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetOpsEmergencyPreset(ctx context.Context, id string) (*OpsEmergencyPreset, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, headline, message, severity, bg_color, audio_asset_id, mute_radio, auto_expire_min, target_group_ids_json, webhook_secret_enc, cap_feed_url, cap_min_severity, mqtt_topic, created_at, updated_at
		FROM ops_emergency_presets WHERE id = ?`, id)
	item, err := scanEmergencyPreset(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) UpdateOpsEmergencyPreset(ctx context.Context, p *OpsEmergencyPreset) error {
	p.UpdatedAt = opsNowUTC()
	p.HasWebhookSecret = strings.TrimSpace(p.WebhookSecretEnc) != ""
	_, err := r.db.Exec(ctx, `UPDATE ops_emergency_presets SET
		name = ?, headline = ?, message = ?, severity = ?, bg_color = ?, audio_asset_id = ?, mute_radio = ?,
		auto_expire_min = ?, target_group_ids_json = ?, webhook_secret_enc = ?, cap_feed_url = ?, cap_min_severity = ?, mqtt_topic = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		p.Name, p.Headline, p.Message, p.Severity, p.BgColor, p.AudioAssetID, boolToInt(p.MuteRadio),
		p.AutoExpireMin, mustJSON(p.TargetGroupIDs, "[]"), p.WebhookSecretEnc, p.CAPFeedURL, p.CAPMinSeverity, p.MQTTTopic, p.UpdatedAt,
		p.ID, p.WorkspaceID,
	)
	return err
}

func (r *Repository) DeleteOpsEmergencyPreset(ctx context.Context, id, workspaceID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM ops_emergency_presets WHERE id = ? AND workspace_id = ?`, id, workspaceID)
	return err
}

func (r *Repository) CreateOpsEmergencyLog(ctx context.Context, l *OpsEmergencyLog) error {
	if l.ID == "" {
		l.ID = uuid.NewString()
	}
	if l.ActivatedAt == "" {
		l.ActivatedAt = opsNowUTC()
	}
	if l.Status == "" {
		l.Status = "active"
	}
	_, err := r.db.Exec(ctx, `INSERT INTO ops_emergency_logs
		(id, workspace_id, preset_id, override_id, trigger_source, triggered_by, severity, headline, message, target_scope, mute_radio, status, activated_at, cleared_at, cleared_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.WorkspaceID, l.PresetID, l.OverrideID, l.TriggerSource, l.TriggeredBy, l.Severity, l.Headline,
		l.Message, l.TargetScope, boolToInt(l.MuteRadio), l.Status, l.ActivatedAt, l.ClearedAt, l.ClearedBy,
	)
	return err
}

func (r *Repository) ClearOpsEmergencyLogs(ctx context.Context, workspaceID, clearedBy string) error {
	_, err := r.db.Exec(ctx, `UPDATE ops_emergency_logs SET status = 'cleared', cleared_at = ?, cleared_by = ?
		WHERE workspace_id = ? AND status = 'active'`, opsNowUTC(), clearedBy, workspaceID)
	return err
}

func (r *Repository) ListOpsEmergencyLogs(ctx context.Context, workspaceID string) ([]OpsEmergencyLog, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, preset_id, override_id, trigger_source, triggered_by, severity, headline, message, target_scope, mute_radio, status, activated_at, cleared_at, cleared_by
		FROM ops_emergency_logs WHERE workspace_id = ? ORDER BY activated_at DESC LIMIT 100`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsEmergencyLog{}
	for rows.Next() {
		var l OpsEmergencyLog
		var muteInt int
		if err := rows.Scan(&l.ID, &l.WorkspaceID, &l.PresetID, &l.OverrideID, &l.TriggerSource, &l.TriggeredBy, &l.Severity, &l.Headline, &l.Message, &l.TargetScope, &muteInt, &l.Status, &l.ActivatedAt, &l.ClearedAt, &l.ClearedBy); err != nil {
			return nil, err
		}
		l.MuteRadio = muteInt != 0
		out = append(out, l)
	}
	return out, rows.Err()
}

// ---------- 5. quick-store-remote ----------

type OpsRemotePresetCard struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Message     string `json:"message"`
	BgColor     string `json:"bg_color"`
	TextColor   string `json:"text_color"`
	DurationMin int    `json:"duration_min"`
}

type OpsStoreRemote struct {
	ID               string                `json:"id"`
	WorkspaceID      string                `json:"workspace_id"`
	Name             string                `json:"name"`
	ShortToken       string                `json:"short_token"`
	TargetType       string                `json:"target_type"`
	TargetID         string                `json:"target_id"`
	Presets          []OpsRemotePresetCard `json:"presets"`
	AllowCustomText  bool                  `json:"allow_custom_text"`
	ActiveHoursStart string                `json:"active_hours_start"`
	ActiveHoursEnd   string                `json:"active_hours_end"`
	CreatedAt        string                `json:"created_at"`
	UpdatedAt        string                `json:"updated_at"`
}

type OpsRemotePin struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	RemoteID    string `json:"remote_id"`
	Label       string `json:"label"`
	PinHash     string `json:"-"`
	RoleTag     string `json:"role_tag"`
	Enabled     bool   `json:"enabled"`
	CreatedAt   string `json:"created_at"`
}

type OpsRemoteAuditLog struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	RemoteID    string `json:"remote_id"`
	PinID       string `json:"pin_id"`
	PinLabel    string `json:"pin_label"`
	Action      string `json:"action"`
	Message     string `json:"message"`
	OverrideID  string `json:"override_id"`
	DurationMin int    `json:"duration_min"`
	ClientIP    string `json:"client_ip"`
	CreatedAt   string `json:"created_at"`
}

func scanStoreRemote(scan func(dest ...any) error) (*OpsStoreRemote, error) {
	var sr OpsStoreRemote
	var presetsRaw string
	var customInt int
	err := scan(
		&sr.ID, &sr.WorkspaceID, &sr.Name, &sr.ShortToken, &sr.TargetType, &sr.TargetID,
		&presetsRaw, &customInt, &sr.ActiveHoursStart, &sr.ActiveHoursEnd, &sr.CreatedAt, &sr.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	sr.AllowCustomText = customInt != 0
	_ = json.Unmarshal([]byte(presetsRaw), &sr.Presets)
	if sr.Presets == nil {
		sr.Presets = []OpsRemotePresetCard{}
	}
	return &sr, nil
}

func (r *Repository) CreateOpsStoreRemote(ctx context.Context, sr *OpsStoreRemote) error {
	if sr.ID == "" {
		sr.ID = uuid.NewString()
	}
	if strings.TrimSpace(sr.ShortToken) == "" {
		sr.ShortToken = opsShortToken(6)
	}
	now := opsNowUTC()
	sr.CreatedAt = now
	sr.UpdatedAt = now
	if sr.TargetType == "" {
		sr.TargetType = "group"
	}
	if sr.TargetID == "" {
		sr.TargetID = "*"
	}
	_, err := r.db.Exec(ctx, `INSERT INTO ops_store_remotes
		(id, workspace_id, name, short_token, target_type, target_id, presets_json, allow_custom_text, active_hours_start, active_hours_end, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sr.ID, sr.WorkspaceID, sr.Name, sr.ShortToken, sr.TargetType, sr.TargetID,
		mustJSON(sr.Presets, "[]"), boolToInt(sr.AllowCustomText), sr.ActiveHoursStart, sr.ActiveHoursEnd, sr.CreatedAt, sr.UpdatedAt,
	)
	return err
}

func (r *Repository) ListOpsStoreRemotes(ctx context.Context, workspaceID string) ([]OpsStoreRemote, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, short_token, target_type, target_id, presets_json, allow_custom_text, active_hours_start, active_hours_end, created_at, updated_at
		FROM ops_store_remotes WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsStoreRemote{}
	for rows.Next() {
		item, err := scanStoreRemote(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetOpsStoreRemote(ctx context.Context, id string) (*OpsStoreRemote, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, short_token, target_type, target_id, presets_json, allow_custom_text, active_hours_start, active_hours_end, created_at, updated_at
		FROM ops_store_remotes WHERE id = ?`, id)
	item, err := scanStoreRemote(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) GetOpsStoreRemoteByToken(ctx context.Context, token string) (*OpsStoreRemote, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, short_token, target_type, target_id, presets_json, allow_custom_text, active_hours_start, active_hours_end, created_at, updated_at
		FROM ops_store_remotes WHERE short_token = ?`, token)
	item, err := scanStoreRemote(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) UpdateOpsStoreRemote(ctx context.Context, sr *OpsStoreRemote) error {
	sr.UpdatedAt = opsNowUTC()
	_, err := r.db.Exec(ctx, `UPDATE ops_store_remotes SET
		name = ?, target_type = ?, target_id = ?, presets_json = ?, allow_custom_text = ?, active_hours_start = ?, active_hours_end = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		sr.Name, sr.TargetType, sr.TargetID, mustJSON(sr.Presets, "[]"), boolToInt(sr.AllowCustomText),
		sr.ActiveHoursStart, sr.ActiveHoursEnd, sr.UpdatedAt, sr.ID, sr.WorkspaceID,
	)
	return err
}

func (r *Repository) DeleteOpsStoreRemote(ctx context.Context, id, workspaceID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM ops_store_remotes WHERE id = ? AND workspace_id = ?`, id, workspaceID)
	return err
}

func (r *Repository) CreateOpsRemotePin(ctx context.Context, pin *OpsRemotePin) error {
	if pin.ID == "" {
		pin.ID = uuid.NewString()
	}
	if pin.CreatedAt == "" {
		pin.CreatedAt = opsNowUTC()
	}
	_, err := r.db.Exec(ctx, `INSERT INTO ops_remote_pins (id, workspace_id, remote_id, label, pin_hash, role_tag, enabled, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		pin.ID, pin.WorkspaceID, pin.RemoteID, pin.Label, pin.PinHash, pin.RoleTag, boolToInt(pin.Enabled), pin.CreatedAt,
	)
	return err
}

func (r *Repository) ListOpsRemotePins(ctx context.Context, remoteID string) ([]OpsRemotePin, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, remote_id, label, pin_hash, role_tag, enabled, created_at
		FROM ops_remote_pins WHERE remote_id = ? ORDER BY created_at ASC`, remoteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsRemotePin{}
	for rows.Next() {
		var p OpsRemotePin
		var enInt int
		if err := rows.Scan(&p.ID, &p.WorkspaceID, &p.RemoteID, &p.Label, &p.PinHash, &p.RoleTag, &enInt, &p.CreatedAt); err != nil {
			return nil, err
		}
		p.Enabled = enInt != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repository) DeleteOpsRemotePin(ctx context.Context, pinID, remoteID, workspaceID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM ops_remote_pins WHERE id = ? AND remote_id = ? AND workspace_id = ?`, pinID, remoteID, workspaceID)
	return err
}

func (r *Repository) CreateOpsRemoteAuditLog(ctx context.Context, l *OpsRemoteAuditLog) error {
	if l.ID == "" {
		l.ID = uuid.NewString()
	}
	if l.CreatedAt == "" {
		l.CreatedAt = opsNowUTC()
	}
	_, err := r.db.Exec(ctx, `INSERT INTO ops_remote_audit_logs (id, workspace_id, remote_id, pin_id, pin_label, action, message, override_id, duration_min, client_ip, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.WorkspaceID, l.RemoteID, l.PinID, l.PinLabel, l.Action, l.Message, l.OverrideID, l.DurationMin, l.ClientIP, l.CreatedAt,
	)
	return err
}

func (r *Repository) ListOpsRemoteAuditLogs(ctx context.Context, remoteID string) ([]OpsRemoteAuditLog, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, remote_id, pin_id, pin_label, action, message, override_id, duration_min, client_ip, created_at
		FROM ops_remote_audit_logs WHERE remote_id = ? ORDER BY created_at DESC LIMIT 100`, remoteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsRemoteAuditLog{}
	for rows.Next() {
		var l OpsRemoteAuditLog
		if err := rows.Scan(&l.ID, &l.WorkspaceID, &l.RemoteID, &l.PinID, &l.PinLabel, &l.Action, &l.Message, &l.OverrideID, &l.DurationMin, &l.ClientIP, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ---------- 6. social-reviews ----------

type OpsReviewSource struct {
	ID              string `json:"id"`
	WorkspaceID     string `json:"workspace_id"`
	Name            string `json:"name"`
	Slug            string `json:"slug"`
	Provider        string `json:"provider"`
	PlaceID         string `json:"place_id"`
	FeedURL         string `json:"feed_url"`
	APIKeyEnc       string `json:"-"`
	HasAPIKey       bool   `json:"has_api_key"`
	MinStars        int    `json:"min_stars"`
	ExcludeKeywords string `json:"exclude_keywords"`
	MaxItems        int    `json:"max_items"`
	DwellSec        int    `json:"dwell_sec"`
	Layout          string `json:"layout"`
	ReviewCTAURL    string `json:"review_cta_url"`
	AutoSyncDaily   bool   `json:"auto_sync_daily"`
	ShowAvgBadge    bool   `json:"show_avg_badge"`
	LastSyncedAt    string `json:"last_synced_at"`
	LastError       string `json:"last_error"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

type OpsReview struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	SourceID    string `json:"source_id"`
	ExternalID  string `json:"external_id"`
	AuthorName  string `json:"author_name"`
	Rating      int    `json:"rating"`
	Comment     string `json:"comment"`
	PublishedAt string `json:"published_at"`
	Status      string `json:"status"` // approved | pending | hidden
	CreatedAt   string `json:"created_at"`
}

func scanReviewSource(scan func(dest ...any) error) (*OpsReviewSource, error) {
	var s OpsReviewSource
	var syncInt, badgeInt int
	err := scan(
		&s.ID, &s.WorkspaceID, &s.Name, &s.Slug, &s.Provider, &s.PlaceID, &s.FeedURL, &s.APIKeyEnc,
		&s.MinStars, &s.ExcludeKeywords, &s.MaxItems, &s.DwellSec, &s.Layout, &s.ReviewCTAURL,
		&syncInt, &badgeInt, &s.LastSyncedAt, &s.LastError, &s.CreatedAt, &s.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	s.AutoSyncDaily = syncInt != 0
	s.ShowAvgBadge = badgeInt != 0
	s.HasAPIKey = strings.TrimSpace(s.APIKeyEnc) != ""
	return &s, nil
}

func (r *Repository) CreateOpsReviewSource(ctx context.Context, s *OpsReviewSource) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	s.Slug = r.ensureUniqueOpsSlug(ctx, "ops_review_sources", s.Slug, s.ID)
	now := opsNowUTC()
	s.CreatedAt = now
	s.UpdatedAt = now
	if s.MinStars <= 0 {
		s.MinStars = 4
	}
	if s.MaxItems <= 0 {
		s.MaxItems = 20
	}
	if s.DwellSec <= 0 {
		s.DwellSec = 8
	}
	if s.Layout == "" {
		s.Layout = "horizontal"
	}
	s.HasAPIKey = strings.TrimSpace(s.APIKeyEnc) != ""
	_, err := r.db.Exec(ctx, `INSERT INTO ops_review_sources
		(id, workspace_id, name, slug, provider, place_id, feed_url, api_key_enc, min_stars, exclude_keywords, max_items, dwell_sec, layout, review_cta_url, auto_sync_daily, show_avg_badge, last_synced_at, last_error, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.WorkspaceID, s.Name, s.Slug, s.Provider, s.PlaceID, s.FeedURL, s.APIKeyEnc,
		s.MinStars, s.ExcludeKeywords, s.MaxItems, s.DwellSec, s.Layout, s.ReviewCTAURL,
		boolToInt(s.AutoSyncDaily), boolToInt(s.ShowAvgBadge), s.LastSyncedAt, s.LastError, s.CreatedAt, s.UpdatedAt,
	)
	return err
}

func (r *Repository) ListOpsReviewSources(ctx context.Context, workspaceID string) ([]OpsReviewSource, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, slug, provider, place_id, feed_url, api_key_enc, min_stars, exclude_keywords, max_items, dwell_sec, layout, review_cta_url, auto_sync_daily, show_avg_badge, last_synced_at, last_error, created_at, updated_at
		FROM ops_review_sources WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsReviewSource{}
	for rows.Next() {
		item, err := scanReviewSource(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetOpsReviewSource(ctx context.Context, id string) (*OpsReviewSource, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, provider, place_id, feed_url, api_key_enc, min_stars, exclude_keywords, max_items, dwell_sec, layout, review_cta_url, auto_sync_daily, show_avg_badge, last_synced_at, last_error, created_at, updated_at
		FROM ops_review_sources WHERE id = ?`, id)
	item, err := scanReviewSource(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) GetOpsReviewSourceBySlug(ctx context.Context, slug string) (*OpsReviewSource, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, provider, place_id, feed_url, api_key_enc, min_stars, exclude_keywords, max_items, dwell_sec, layout, review_cta_url, auto_sync_daily, show_avg_badge, last_synced_at, last_error, created_at, updated_at
		FROM ops_review_sources WHERE slug = ?`, slug)
	item, err := scanReviewSource(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) UpdateOpsReviewSource(ctx context.Context, s *OpsReviewSource) error {
	s.UpdatedAt = opsNowUTC()
	s.HasAPIKey = strings.TrimSpace(s.APIKeyEnc) != ""
	_, err := r.db.Exec(ctx, `UPDATE ops_review_sources SET
		name = ?, provider = ?, place_id = ?, feed_url = ?, api_key_enc = ?, min_stars = ?, exclude_keywords = ?,
		max_items = ?, dwell_sec = ?, layout = ?, review_cta_url = ?, auto_sync_daily = ?, show_avg_badge = ?,
		last_synced_at = ?, last_error = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		s.Name, s.Provider, s.PlaceID, s.FeedURL, s.APIKeyEnc, s.MinStars, s.ExcludeKeywords,
		s.MaxItems, s.DwellSec, s.Layout, s.ReviewCTAURL, boolToInt(s.AutoSyncDaily), boolToInt(s.ShowAvgBadge),
		s.LastSyncedAt, s.LastError, s.UpdatedAt, s.ID, s.WorkspaceID,
	)
	return err
}

func (r *Repository) DeleteOpsReviewSource(ctx context.Context, id, workspaceID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM ops_review_sources WHERE id = ? AND workspace_id = ?`, id, workspaceID)
	return err
}

func (r *Repository) UpsertOpsReview(ctx context.Context, rev *OpsReview) error {
	if rev.ID == "" {
		rev.ID = uuid.NewString()
	}
	if rev.CreatedAt == "" {
		rev.CreatedAt = opsNowUTC()
	}
	if rev.Status == "" {
		rev.Status = "approved"
	}
	if rev.ExternalID != "" {
		var existingID string
		err := r.db.QueryRow(ctx, `SELECT id FROM ops_reviews WHERE source_id = ? AND external_id = ?`, rev.SourceID, rev.ExternalID).Scan(&existingID)
		if err == nil && existingID != "" {
			rev.ID = existingID
			_, uErr := r.db.Exec(ctx, `UPDATE ops_reviews SET author_name = ?, rating = ?, comment = ?, published_at = ? WHERE id = ?`,
				rev.AuthorName, rev.Rating, rev.Comment, rev.PublishedAt, existingID)
			return uErr
		}
	}
	_, err := r.db.Exec(ctx, `INSERT INTO ops_reviews (id, workspace_id, source_id, external_id, author_name, rating, comment, published_at, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rev.ID, rev.WorkspaceID, rev.SourceID, rev.ExternalID, rev.AuthorName, rev.Rating, rev.Comment, rev.PublishedAt, rev.Status, rev.CreatedAt,
	)
	return err
}

func (r *Repository) ListOpsReviews(ctx context.Context, sourceID string) ([]OpsReview, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, source_id, external_id, author_name, rating, comment, published_at, status, created_at
		FROM ops_reviews WHERE source_id = ? ORDER BY created_at DESC`, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsReview{}
	for rows.Next() {
		var rev OpsReview
		if err := rows.Scan(&rev.ID, &rev.WorkspaceID, &rev.SourceID, &rev.ExternalID, &rev.AuthorName, &rev.Rating, &rev.Comment, &rev.PublishedAt, &rev.Status, &rev.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, rev)
	}
	return out, rows.Err()
}

func (r *Repository) UpdateOpsReviewStatus(ctx context.Context, id, workspaceID, status string) error {
	_, err := r.db.Exec(ctx, `UPDATE ops_reviews SET status = ? WHERE id = ? AND workspace_id = ?`, status, id, workspaceID)
	return err
}

func (r *Repository) DeleteOpsReview(ctx context.Context, id, workspaceID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM ops_reviews WHERE id = ? AND workspace_id = ?`, id, workspaceID)
	return err
}

// ---------- 7. sponsor-sov ----------

type OpsSponsorCampaign struct {
	ID                     string `json:"id"`
	WorkspaceID            string `json:"workspace_id"`
	Name                   string `json:"name"`
	SponsorName            string `json:"sponsor_name"`
	CampaignTag            string `json:"campaign_tag"`
	MediaID                string `json:"media_id"`
	GuaranteedPlaysPerHour int    `json:"guaranteed_plays_per_hour"`
	SoVWeightPct           int    `json:"sov_weight_pct"`
	LoopEveryN             int    `json:"loop_every_n"`
	StartDate              string `json:"start_date"`
	EndDate                string `json:"end_date"`
	ReportToken            string `json:"report_token"`
	WhiteLabelBrand        string `json:"white_label_brand"`
	AlertUnderDelivery     bool   `json:"alert_under_delivery"`
	Enabled                bool   `json:"enabled"`
	CreatedAt              string `json:"created_at"`
	UpdatedAt              string `json:"updated_at"`
}

type OpsSponsorStats struct {
	Campaign            OpsSponsorCampaign `json:"campaign"`
	TotalPlays          int                `json:"total_plays"`
	TotalPlayedMs       int64              `json:"total_played_ms"`
	ActiveScreens       int                `json:"active_screens"`
	ActualPlaysPerHour  float64            `json:"actual_plays_per_hour"`
	FulfillmentPct      float64            `json:"fulfillment_pct"`
	UnderDelivery       bool               `json:"under_delivery"`
	HourlyBreakdown     map[string]int     `json:"hourly_breakdown"`
	CertifiedDigestSHA  string             `json:"certified_digest_sha256"`
}

func scanSponsorCampaign(scan func(dest ...any) error) (*OpsSponsorCampaign, error) {
	var c OpsSponsorCampaign
	var alertInt, enInt int
	err := scan(
		&c.ID, &c.WorkspaceID, &c.Name, &c.SponsorName, &c.CampaignTag, &c.MediaID,
		&c.GuaranteedPlaysPerHour, &c.SoVWeightPct, &c.LoopEveryN, &c.StartDate, &c.EndDate,
		&c.ReportToken, &c.WhiteLabelBrand, &alertInt, &enInt, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	c.AlertUnderDelivery = alertInt != 0
	c.Enabled = enInt != 0
	return &c, nil
}

func (r *Repository) CreateOpsSponsorCampaign(ctx context.Context, c *OpsSponsorCampaign) error {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if strings.TrimSpace(c.ReportToken) == "" {
		c.ReportToken = opsShortToken(12)
	}
	now := opsNowUTC()
	c.CreatedAt = now
	c.UpdatedAt = now
	if c.GuaranteedPlaysPerHour <= 0 {
		c.GuaranteedPlaysPerHour = 6
	}
	if c.SoVWeightPct <= 0 {
		c.SoVWeightPct = 20
	}
	if c.LoopEveryN <= 0 {
		c.LoopEveryN = 3
	}
	_, err := r.db.Exec(ctx, `INSERT INTO ops_sponsor_campaigns
		(id, workspace_id, name, sponsor_name, campaign_tag, media_id, guaranteed_plays_per_hour, sov_weight_pct, loop_every_n, start_date, end_date, report_token, white_label_brand, alert_under_delivery, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.WorkspaceID, c.Name, c.SponsorName, c.CampaignTag, c.MediaID,
		c.GuaranteedPlaysPerHour, c.SoVWeightPct, c.LoopEveryN, c.StartDate, c.EndDate,
		c.ReportToken, c.WhiteLabelBrand, boolToInt(c.AlertUnderDelivery), boolToInt(c.Enabled), c.CreatedAt, c.UpdatedAt,
	)
	return err
}

func (r *Repository) ListOpsSponsorCampaigns(ctx context.Context, workspaceID string) ([]OpsSponsorCampaign, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, sponsor_name, campaign_tag, media_id, guaranteed_plays_per_hour, sov_weight_pct, loop_every_n, start_date, end_date, report_token, white_label_brand, alert_under_delivery, enabled, created_at, updated_at
		FROM ops_sponsor_campaigns WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsSponsorCampaign{}
	for rows.Next() {
		item, err := scanSponsorCampaign(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetOpsSponsorCampaign(ctx context.Context, id string) (*OpsSponsorCampaign, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, sponsor_name, campaign_tag, media_id, guaranteed_plays_per_hour, sov_weight_pct, loop_every_n, start_date, end_date, report_token, white_label_brand, alert_under_delivery, enabled, created_at, updated_at
		FROM ops_sponsor_campaigns WHERE id = ?`, id)
	item, err := scanSponsorCampaign(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) GetOpsSponsorCampaignByToken(ctx context.Context, token string) (*OpsSponsorCampaign, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, sponsor_name, campaign_tag, media_id, guaranteed_plays_per_hour, sov_weight_pct, loop_every_n, start_date, end_date, report_token, white_label_brand, alert_under_delivery, enabled, created_at, updated_at
		FROM ops_sponsor_campaigns WHERE report_token = ?`, token)
	item, err := scanSponsorCampaign(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) UpdateOpsSponsorCampaign(ctx context.Context, c *OpsSponsorCampaign) error {
	c.UpdatedAt = opsNowUTC()
	_, err := r.db.Exec(ctx, `UPDATE ops_sponsor_campaigns SET
		name = ?, sponsor_name = ?, campaign_tag = ?, media_id = ?, guaranteed_plays_per_hour = ?,
		sov_weight_pct = ?, loop_every_n = ?, start_date = ?, end_date = ?, white_label_brand = ?,
		alert_under_delivery = ?, enabled = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		c.Name, c.SponsorName, c.CampaignTag, c.MediaID, c.GuaranteedPlaysPerHour,
		c.SoVWeightPct, c.LoopEveryN, c.StartDate, c.EndDate, c.WhiteLabelBrand,
		boolToInt(c.AlertUnderDelivery), boolToInt(c.Enabled), c.UpdatedAt, c.ID, c.WorkspaceID,
	)
	return err
}

func (r *Repository) DeleteOpsSponsorCampaign(ctx context.Context, id, workspaceID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM ops_sponsor_campaigns WHERE id = ? AND workspace_id = ?`, id, workspaceID)
	return err
}

// AggregateSponsorProofOfPlay aggregates genuine Proof-of-Play events matching media_id or campaign_tag filename/strategy.
func (r *Repository) AggregateSponsorProofOfPlay(ctx context.Context, c OpsSponsorCampaign) (OpsSponsorStats, error) {
	stats := OpsSponsorStats{
		Campaign:        c,
		HourlyBreakdown: map[string]int{},
	}
	rows, err := r.db.Query(ctx, `SELECT device_id, media_id, filename, COALESCE(strategy_used, ''), started_at_utc, played_ms
		FROM proof_of_play WHERE workspace_id = ?`, c.WorkspaceID)
	if err != nil {
		return stats, err
	}
	defer rows.Close()

	screens := make(map[string]struct{})
	hours := make(map[string]struct{})
	tagLower := strings.ToLower(strings.TrimSpace(c.CampaignTag))

	for rows.Next() {
		var devID, medID, fn, strat, started string
		var playedMs int64
		if err := rows.Scan(&devID, &medID, &fn, &strat, &started, &playedMs); err != nil {
			return stats, err
		}
		matched := false
		if c.MediaID != "" && medID == c.MediaID {
			matched = true
		} else if tagLower != "" {
			if strings.Contains(strings.ToLower(fn), tagLower) || strings.Contains(strings.ToLower(strat), tagLower) {
				matched = true
			}
		}
		if !matched {
			continue
		}
		if len(started) >= 10 {
			ymd := started[:10]
			if c.StartDate != "" && ymd < c.StartDate {
				continue
			}
			if c.EndDate != "" && ymd > c.EndDate {
				continue
			}
		}
		stats.TotalPlays++
		stats.TotalPlayedMs += playedMs
		screens[devID] = struct{}{}
		hourKey := "00"
		if len(started) >= 13 {
			hourKey = started[11:13]
			hours[started[:13]] = struct{}{}
		}
		stats.HourlyBreakdown[hourKey]++
	}
	if err := rows.Err(); err != nil {
		return stats, err
	}
	stats.ActiveScreens = len(screens)
	hourSpan := len(hours)
	if hourSpan == 0 {
		hourSpan = 1
	}
	stats.ActualPlaysPerHour = float64(stats.TotalPlays) / float64(hourSpan)
	if c.GuaranteedPlaysPerHour > 0 {
		stats.FulfillmentPct = (stats.ActualPlaysPerHour / float64(c.GuaranteedPlaysPerHour)) * 100.0
		if stats.ActualPlaysPerHour < float64(c.GuaranteedPlaysPerHour) {
			stats.UnderDelivery = true
		}
	} else {
		stats.FulfillmentPct = 100.0
	}
	return stats, nil
}

// ---------- 8. weather-triggers ----------

type OpsWeatherCondition struct {
	Metric   string  `json:"metric"`   // temp_c | precip_mm | wind_kmh | uv_index | condition
	Operator string  `json:"operator"` // gte | lte | eq
	Value    float64 `json:"value"`
	Text     string  `json:"text,omitempty"`
}

type OpsWeatherTrigger struct {
	ID                   string                `json:"id"`
	WorkspaceID          string                `json:"workspace_id"`
	Name                 string                `json:"name"`
	WeatherConfigID      string                `json:"weather_config_id"`
	DeviceID             string                `json:"device_id"`
	PlaylistID           string                `json:"playlist_id"`
	MediaID              string                `json:"media_id"`
	LogicOp              string                `json:"logic_op"` // AND | OR
	ActivateConditions   []OpsWeatherCondition `json:"activate_conditions"`
	DeactivateConditions []OpsWeatherCondition `json:"deactivate_conditions"`
	HysteresisHoldMin    int                   `json:"hysteresis_hold_min"`
	ValidHoursStart      string                `json:"valid_hours_start"`
	ValidHoursEnd        string                `json:"valid_hours_end"`
	Priority             int                   `json:"priority"`
	Enabled              bool                  `json:"enabled"`
	IsActive             bool                  `json:"is_active"`
	LastActivatedAt      string                `json:"last_activated_at"`
	LastEvaluatedAt      string                `json:"last_evaluated_at"`
	ActiveOverrideID     string                `json:"active_override_id"`
	CreatedAt            string                `json:"created_at"`
	UpdatedAt            string                `json:"updated_at"`
}

type OpsWeatherTriggerLog struct {
	ID          string  `json:"id"`
	WorkspaceID string  `json:"workspace_id"`
	TriggerID   string  `json:"trigger_id"`
	Event       string  `json:"event"` // activated | deactivated | held_hysteresis
	TempC       float64 `json:"temp_c"`
	Condition   string  `json:"condition"`
	PrecipMM    float64 `json:"precip_mm"`
	WindKmh     float64 `json:"wind_kmh"`
	UVIndex     float64 `json:"uv_index"`
	Details     string  `json:"details"`
	CreatedAt   string  `json:"created_at"`
}

func scanWeatherTrigger(scan func(dest ...any) error) (*OpsWeatherTrigger, error) {
	var t OpsWeatherTrigger
	var actRaw, deactRaw string
	var enInt, isActInt int
	err := scan(
		&t.ID, &t.WorkspaceID, &t.Name, &t.WeatherConfigID, &t.DeviceID, &t.PlaylistID, &t.MediaID,
		&t.LogicOp, &actRaw, &deactRaw, &t.HysteresisHoldMin, &t.ValidHoursStart, &t.ValidHoursEnd,
		&t.Priority, &enInt, &isActInt, &t.LastActivatedAt, &t.LastEvaluatedAt, &t.ActiveOverrideID,
		&t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	t.Enabled = enInt != 0
	t.IsActive = isActInt != 0
	_ = json.Unmarshal([]byte(actRaw), &t.ActivateConditions)
	if t.ActivateConditions == nil {
		t.ActivateConditions = []OpsWeatherCondition{}
	}
	_ = json.Unmarshal([]byte(deactRaw), &t.DeactivateConditions)
	if t.DeactivateConditions == nil {
		t.DeactivateConditions = []OpsWeatherCondition{}
	}
	return &t, nil
}

func (r *Repository) CreateOpsWeatherTrigger(ctx context.Context, t *OpsWeatherTrigger) error {
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	now := opsNowUTC()
	t.CreatedAt = now
	t.UpdatedAt = now
	if t.LogicOp == "" {
		t.LogicOp = "AND"
	}
	if t.DeviceID == "" {
		t.DeviceID = "*"
	}
	if t.HysteresisHoldMin < 0 {
		t.HysteresisHoldMin = 30
	}
	if t.Priority <= 0 {
		t.Priority = 10
	}
	_, err := r.db.Exec(ctx, `INSERT INTO ops_weather_triggers
		(id, workspace_id, name, weather_config_id, device_id, playlist_id, media_id, logic_op, activate_conditions_json, deactivate_conditions_json, hysteresis_hold_min, valid_hours_start, valid_hours_end, priority, enabled, is_active, last_activated_at, last_evaluated_at, active_override_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.WorkspaceID, t.Name, t.WeatherConfigID, t.DeviceID, t.PlaylistID, t.MediaID, t.LogicOp,
		mustJSON(t.ActivateConditions, "[]"), mustJSON(t.DeactivateConditions, "[]"),
		t.HysteresisHoldMin, t.ValidHoursStart, t.ValidHoursEnd, t.Priority,
		boolToInt(t.Enabled), boolToInt(t.IsActive), t.LastActivatedAt, t.LastEvaluatedAt, t.ActiveOverrideID,
		t.CreatedAt, t.UpdatedAt,
	)
	return err
}

func (r *Repository) ListOpsWeatherTriggers(ctx context.Context, workspaceID string) ([]OpsWeatherTrigger, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, weather_config_id, device_id, playlist_id, media_id, logic_op, activate_conditions_json, deactivate_conditions_json, hysteresis_hold_min, valid_hours_start, valid_hours_end, priority, enabled, is_active, last_activated_at, last_evaluated_at, active_override_id, created_at, updated_at
		FROM ops_weather_triggers WHERE workspace_id = ? ORDER BY priority ASC, created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsWeatherTrigger{}
	for rows.Next() {
		item, err := scanWeatherTrigger(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetOpsWeatherTrigger(ctx context.Context, id string) (*OpsWeatherTrigger, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, weather_config_id, device_id, playlist_id, media_id, logic_op, activate_conditions_json, deactivate_conditions_json, hysteresis_hold_min, valid_hours_start, valid_hours_end, priority, enabled, is_active, last_activated_at, last_evaluated_at, active_override_id, created_at, updated_at
		FROM ops_weather_triggers WHERE id = ?`, id)
	item, err := scanWeatherTrigger(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) UpdateOpsWeatherTrigger(ctx context.Context, t *OpsWeatherTrigger) error {
	t.UpdatedAt = opsNowUTC()
	_, err := r.db.Exec(ctx, `UPDATE ops_weather_triggers SET
		name = ?, weather_config_id = ?, device_id = ?, playlist_id = ?, media_id = ?, logic_op = ?,
		activate_conditions_json = ?, deactivate_conditions_json = ?, hysteresis_hold_min = ?,
		valid_hours_start = ?, valid_hours_end = ?, priority = ?, enabled = ?, is_active = ?,
		last_activated_at = ?, last_evaluated_at = ?, active_override_id = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		t.Name, t.WeatherConfigID, t.DeviceID, t.PlaylistID, t.MediaID, t.LogicOp,
		mustJSON(t.ActivateConditions, "[]"), mustJSON(t.DeactivateConditions, "[]"), t.HysteresisHoldMin,
		t.ValidHoursStart, t.ValidHoursEnd, t.Priority, boolToInt(t.Enabled), boolToInt(t.IsActive),
		t.LastActivatedAt, t.LastEvaluatedAt, t.ActiveOverrideID, t.UpdatedAt, t.ID, t.WorkspaceID,
	)
	return err
}

func (r *Repository) DeleteOpsWeatherTrigger(ctx context.Context, id, workspaceID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM ops_weather_triggers WHERE id = ? AND workspace_id = ?`, id, workspaceID)
	return err
}

func (r *Repository) CreateOpsWeatherTriggerLog(ctx context.Context, l *OpsWeatherTriggerLog) error {
	if l.ID == "" {
		l.ID = uuid.NewString()
	}
	if l.CreatedAt == "" {
		l.CreatedAt = opsNowUTC()
	}
	_, err := r.db.Exec(ctx, `INSERT INTO ops_weather_trigger_logs (id, workspace_id, trigger_id, event, temp_c, condition, precip_mm, wind_kmh, uv_index, details, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.WorkspaceID, l.TriggerID, l.Event, l.TempC, l.Condition, l.PrecipMM, l.WindKmh, l.UVIndex, l.Details, l.CreatedAt,
	)
	return err
}

func (r *Repository) ListOpsWeatherTriggerLogs(ctx context.Context, triggerID string) ([]OpsWeatherTriggerLog, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, trigger_id, event, temp_c, condition, precip_mm, wind_kmh, uv_index, details, created_at
		FROM ops_weather_trigger_logs WHERE trigger_id = ? ORDER BY created_at DESC LIMIT 100`, triggerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsWeatherTriggerLog{}
	for rows.Next() {
		var l OpsWeatherTriggerLog
		if err := rows.Scan(&l.ID, &l.WorkspaceID, &l.TriggerID, &l.Event, &l.TempC, &l.Condition, &l.PrecipMM, &l.WindKmh, &l.UVIndex, &l.Details, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
