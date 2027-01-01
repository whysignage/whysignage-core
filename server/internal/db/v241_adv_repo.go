package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

func b2i(v bool) int {
	if v {
		return 1
	}
	return 0
}

func i2b(v int) bool {
	return v != 0
}

// =====================================================================
// Plugin 9: eco-power-cec (Green Signage & ESG)
// =====================================================================

type AdvEcoPowerConfig struct {
	ID               string  `json:"id"`
	WorkspaceID      string  `json:"workspace_id"`
	Name             string  `json:"name"`
	Slug             string  `json:"slug"`
	DeviceID         string  `json:"device_id"`
	OpenTime         string  `json:"open_time"`
	CloseTime        string  `json:"close_time"`
	AutoSunsetDim    bool    `json:"auto_sunset_dim"`
	NightDimPct      int     `json:"night_dim_pct"`
	ScreenInches     int     `json:"screen_inches"`
	PanelWattage     float64 `json:"panel_wattage"`
	Protocol         string  `json:"protocol"` // auto | hdmi_cec | ddc_ci | rs232 | blackout_fallback
	Latitude         float64 `json:"latitude"`
	Longitude        float64 `json:"longitude"`
	Timezone         string  `json:"timezone"`
	KwhTariffEUR     float64 `json:"kwh_tariff_eur"`
	CO2KgPerKwh      float64 `json:"co2_kg_per_kwh"`
	BlackoutFallback bool    `json:"blackout_fallback"`
	Enabled          bool    `json:"enabled"`
	CreatedAt        string  `json:"created_at"`
	UpdatedAt        string  `json:"updated_at"`
}

type AdvEcoPowerLog struct {
	ID              string  `json:"id"`
	WorkspaceID     string  `json:"workspace_id"`
	ConfigID        string  `json:"config_id"`
	DeviceID        string  `json:"device_id"`
	Action          string  `json:"action"`        // power_off | power_on | dim | blackout_overlay
	ProtocolUsed    string  `json:"protocol_used"` // hdmi_cec | ddc_ci | blackout_fallback | rs232
	BrightnessPct   int     `json:"brightness_pct"`
	DurationHours   float64 `json:"duration_hours"`
	KwhSaved        float64 `json:"kwh_saved"`
	EurSaved        float64 `json:"eur_saved"`
	CO2KgSaved      float64 `json:"co2_kg_saved"`
	FallbackApplied bool    `json:"fallback_applied"`
	Notes           string  `json:"notes"`
	CreatedAt       string  `json:"created_at"`
}

type AdvEcoESGSummary struct {
	WorkspaceID   string  `json:"workspace_id"`
	ConfigCount   int     `json:"config_count"`
	LogCount      int     `json:"log_count"`
	TotalHours    float64 `json:"total_hours"`
	TotalKwhSaved float64 `json:"total_kwh_saved"`
	TotalEurSaved float64 `json:"total_eur_saved"`
	TotalCO2Kg    float64 `json:"total_co2_kg_saved"`
}

func (r *Repository) CreateAdvEcoPowerConfig(ctx context.Context, c *AdvEcoPowerConfig) error {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	c.Slug = sanitizeSlug(c.Slug, "eco")
	if c.Slug == "" || c.Name != "" && !strings.Contains(c.Slug, "-") && len(c.Slug) < 3 {
		c.Slug = sanitizeSlug(c.Name, "eco")
	}
	now := opsNowUTC()
	if c.CreatedAt == "" {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	if c.DeviceID == "" {
		c.DeviceID = "*"
	}
	if c.OpenTime == "" {
		c.OpenTime = "08:30"
	}
	if c.CloseTime == "" {
		c.CloseTime = "20:30"
	}
	if c.NightDimPct <= 0 {
		c.NightDimPct = 30
	}
	if c.ScreenInches <= 0 {
		c.ScreenInches = 55
	}
	if c.PanelWattage <= 0 {
		c.PanelWattage = 65
	}
	if c.Protocol == "" {
		c.Protocol = "auto"
	}
	if c.KwhTariffEUR <= 0 {
		c.KwhTariffEUR = 0.28
	}
	if c.CO2KgPerKwh <= 0 {
		c.CO2KgPerKwh = 0.256
	}
	if strings.TrimSpace(c.Timezone) == "" {
		c.Timezone = "UTC"
	}
	_, err := r.db.Exec(ctx, `INSERT INTO adv_eco_power_configs
		(id, workspace_id, name, slug, device_id, open_time, close_time, auto_sunset_dim, night_dim_pct,
		 screen_inches, panel_wattage, protocol, latitude, longitude, timezone, kwh_tariff_eur, co2_kg_per_kwh,
		 blackout_fallback, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.WorkspaceID, c.Name, c.Slug, c.DeviceID, c.OpenTime, c.CloseTime,
		b2i(c.AutoSunsetDim), c.NightDimPct, c.ScreenInches, c.PanelWattage, c.Protocol,
		c.Latitude, c.Longitude, c.Timezone, c.KwhTariffEUR, c.CO2KgPerKwh,
		b2i(c.BlackoutFallback), b2i(c.Enabled), c.CreatedAt, c.UpdatedAt,
	)
	return err
}

func scanAdvEcoPowerRow(scanner interface{ Scan(...any) error }) (*AdvEcoPowerConfig, error) {
	var c AdvEcoPowerConfig
	var autoDim, blk, en int
	err := scanner.Scan(
		&c.ID, &c.WorkspaceID, &c.Name, &c.Slug, &c.DeviceID, &c.OpenTime, &c.CloseTime,
		&autoDim, &c.NightDimPct, &c.ScreenInches, &c.PanelWattage, &c.Protocol,
		&c.Latitude, &c.Longitude, &c.Timezone, &c.KwhTariffEUR, &c.CO2KgPerKwh,
		&blk, &en, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(c.Timezone) == "" {
		c.Timezone = "UTC"
	}
	c.AutoSunsetDim = i2b(autoDim)
	c.BlackoutFallback = i2b(blk)
	c.Enabled = i2b(en)
	return &c, nil
}

func (r *Repository) ListAdvEcoPowerConfigs(ctx context.Context, workspaceID string) ([]AdvEcoPowerConfig, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, slug, device_id, open_time, close_time,
		auto_sunset_dim, night_dim_pct, screen_inches, panel_wattage, protocol, latitude, longitude, timezone,
		kwh_tariff_eur, co2_kg_per_kwh, blackout_fallback, enabled, created_at, updated_at
		FROM adv_eco_power_configs WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvEcoPowerConfig{}
	for rows.Next() {
		item, err := scanAdvEcoPowerRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetAdvEcoPowerConfig(ctx context.Context, workspaceID, id string) (*AdvEcoPowerConfig, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, device_id, open_time, close_time,
		auto_sunset_dim, night_dim_pct, screen_inches, panel_wattage, protocol, latitude, longitude, timezone,
		kwh_tariff_eur, co2_kg_per_kwh, blackout_fallback, enabled, created_at, updated_at
		FROM adv_eco_power_configs WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	item, err := scanAdvEcoPowerRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) GetAdvEcoPowerConfigBySlug(ctx context.Context, slug string) (*AdvEcoPowerConfig, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, device_id, open_time, close_time,
		auto_sunset_dim, night_dim_pct, screen_inches, panel_wattage, protocol, latitude, longitude, timezone,
		kwh_tariff_eur, co2_kg_per_kwh, blackout_fallback, enabled, created_at, updated_at
		FROM adv_eco_power_configs WHERE slug = ?`, slug)
	item, err := scanAdvEcoPowerRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) UpdateAdvEcoPowerConfig(ctx context.Context, c *AdvEcoPowerConfig) error {
	c.UpdatedAt = opsNowUTC()
	if strings.TrimSpace(c.Timezone) == "" {
		c.Timezone = "UTC"
	}
	res, err := r.db.Exec(ctx, `UPDATE adv_eco_power_configs SET
		name=?, device_id=?, open_time=?, close_time=?, auto_sunset_dim=?, night_dim_pct=?,
		screen_inches=?, panel_wattage=?, protocol=?, latitude=?, longitude=?, timezone=?, kwh_tariff_eur=?,
		co2_kg_per_kwh=?, blackout_fallback=?, enabled=?, updated_at=?
		WHERE workspace_id=? AND id=?`,
		c.Name, c.DeviceID, c.OpenTime, c.CloseTime, b2i(c.AutoSunsetDim), c.NightDimPct,
		c.ScreenInches, c.PanelWattage, c.Protocol, c.Latitude, c.Longitude, c.Timezone, c.KwhTariffEUR,
		c.CO2KgPerKwh, b2i(c.BlackoutFallback), b2i(c.Enabled), c.UpdatedAt, c.WorkspaceID, c.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteAdvEcoPowerConfig(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM adv_eco_power_configs WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) InsertAdvEcoPowerLog(ctx context.Context, l *AdvEcoPowerLog) error {
	if l.ID == "" {
		l.ID = uuid.NewString()
	}
	if l.CreatedAt == "" {
		l.CreatedAt = opsNowUTC()
	}
	_, err := r.db.Exec(ctx, `INSERT INTO adv_eco_power_logs
		(id, workspace_id, config_id, device_id, action, protocol_used, brightness_pct,
		 duration_hours, kwh_saved, eur_saved, co2_kg_saved, fallback_applied, notes, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.WorkspaceID, l.ConfigID, l.DeviceID, l.Action, l.ProtocolUsed, l.BrightnessPct,
		l.DurationHours, l.KwhSaved, l.EurSaved, l.CO2KgSaved, b2i(l.FallbackApplied), l.Notes, l.CreatedAt,
	)
	return err
}

func (r *Repository) ListAdvEcoPowerLogs(ctx context.Context, workspaceID, configID string, limit int) ([]AdvEcoPowerLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := `SELECT id, workspace_id, config_id, device_id, action, protocol_used, brightness_pct,
		duration_hours, kwh_saved, eur_saved, co2_kg_saved, fallback_applied, notes, created_at
		FROM adv_eco_power_logs WHERE workspace_id = ?`
	args := []any{workspaceID}
	if strings.TrimSpace(configID) != "" {
		q += ` AND config_id = ?`
		args = append(args, configID)
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvEcoPowerLog{}
	for rows.Next() {
		var l AdvEcoPowerLog
		var fb int
		if err := rows.Scan(&l.ID, &l.WorkspaceID, &l.ConfigID, &l.DeviceID, &l.Action, &l.ProtocolUsed,
			&l.BrightnessPct, &l.DurationHours, &l.KwhSaved, &l.EurSaved, &l.CO2KgSaved, &fb, &l.Notes, &l.CreatedAt); err != nil {
			return nil, err
		}
		l.FallbackApplied = i2b(fb)
		out = append(out, l)
	}
	return out, rows.Err()
}

// EcoMonth summarizes recorded savings by posting date in the display's local month.
func (r *Repository) EcoMonth(ctx context.Context, cfg *AdvEcoPowerConfig, local time.Time) (*AdvEcoESGSummary, error) {
	start := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, local.Location())
	sum := &AdvEcoESGSummary{WorkspaceID: cfg.WorkspaceID, ConfigCount: 1}
	err := r.db.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(duration_hours),0), COALESCE(SUM(kwh_saved),0),
 COALESCE(SUM(eur_saved),0), COALESCE(SUM(co2_kg_saved),0)
 FROM adv_eco_power_logs WHERE workspace_id=? AND config_id=? AND created_at>=? AND created_at<?
 AND action IN ('dim','power_off') AND fallback_applied=0 AND protocol_used<>'blackout_fallback'`, cfg.WorkspaceID, cfg.ID, start.UTC().Format(time.RFC3339), start.AddDate(0, 1, 0).UTC().Format(time.RFC3339)).
		Scan(&sum.LogCount, &sum.TotalHours, &sum.TotalKwhSaved, &sum.TotalEurSaved, &sum.TotalCO2Kg)
	return sum, err
}

func (r *Repository) GetAdvEcoESGSummary(ctx context.Context, workspaceID string) (*AdvEcoESGSummary, error) {
	sum := &AdvEcoESGSummary{WorkspaceID: workspaceID}
	_ = r.db.QueryRow(ctx, `SELECT COUNT(*) FROM adv_eco_power_configs WHERE workspace_id = ?`, workspaceID).Scan(&sum.ConfigCount)
	err := r.db.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(duration_hours),0), COALESCE(SUM(kwh_saved),0),
		COALESCE(SUM(eur_saved),0), COALESCE(SUM(co2_kg_saved),0)
		FROM adv_eco_power_logs WHERE workspace_id = ?`, workspaceID).
		Scan(&sum.LogCount, &sum.TotalHours, &sum.TotalKwhSaved, &sum.TotalEurSaved, &sum.TotalCO2Kg)
	return sum, err
}

// =====================================================================
// Plugin 10: internal-comms-bridge (Slack / Teams / SharePoint / RSS)
// =====================================================================

type AdvCommsBridge struct {
	ID                   string            `json:"id"`
	WorkspaceID          string            `json:"workspace_id"`
	Name                 string            `json:"name"`
	Slug                 string            `json:"slug"`
	Provider             string            `json:"provider"` // slack | teams | sharepoint | rss
	WebhookSecretEnc     string            `json:"-"`
	HasWebhookSecret     bool              `json:"has_webhook_secret"`
	FeedURL              string            `json:"feed_url"`
	AuthTokenEnc         string            `json:"-"`
	HasAuthToken         bool              `json:"has_auth_token"`
	OAuthTenantID        string            `json:"oauth_tenant_id"`
	OAuthClientID        string            `json:"oauth_client_id"`
	OAuthClientSecretEnc string            `json:"-"`
	HasOAuthClientSecret bool              `json:"has_oauth_client_secret"`
	OAuthScope           string            `json:"oauth_scope"`
	OAuthTokenExpiresAt  string            `json:"oauth_token_expires_at"`
	EmojiTrigger         string            `json:"emoji_trigger"`
	RequireModeration    bool              `json:"require_moderation"`
	HashtagRoutes        map[string]string `json:"hashtag_routes"`
	ThemePreset          string            `json:"theme_preset"`
	DefaultDurationSec   int               `json:"default_duration_sec"`
	AutoExpireDays       int               `json:"auto_expire_days"`
	LastSyncedAt         string            `json:"last_synced_at"`
	LastError            string            `json:"last_error"`
	CreatedAt            string            `json:"created_at"`
	UpdatedAt            string            `json:"updated_at"`
}

type AdvCommsMessage struct {
	ID            string   `json:"id"`
	WorkspaceID   string   `json:"workspace_id"`
	BridgeID      string   `json:"bridge_id"`
	ExternalID    string   `json:"external_id"`
	AuthorName    string   `json:"author_name"`
	ChannelName   string   `json:"channel_name"`
	Title         string   `json:"title"`
	BodyText      string   `json:"body_text"`
	ImageURL      string   `json:"image_url"`
	Hashtags      []string `json:"hashtags"`
	TargetGroup   string   `json:"target_group"`
	Status        string   `json:"status"` // pending | approved | rejected
	PayloadSHA256 string   `json:"payload_sha256"`
	ExpiresAt     string   `json:"expires_at"`
	CreatedAt     string   `json:"created_at"`
	UpdatedAt     string   `json:"updated_at"`
}

func (r *Repository) CreateAdvCommsBridge(ctx context.Context, b *AdvCommsBridge) error {
	if b.ID == "" {
		b.ID = uuid.NewString()
	}
	b.Slug = sanitizeSlug(b.Slug, "comms")
	if b.Provider == "" {
		b.Provider = "slack"
	}
	if b.EmojiTrigger == "" {
		b.EmojiTrigger = ":tv:"
	}
	if b.ThemePreset == "" {
		b.ThemePreset = "corporate_dark"
	}
	if b.DefaultDurationSec <= 0 {
		b.DefaultDurationSec = 15
	}
	if b.AutoExpireDays <= 0 {
		b.AutoExpireDays = 7
	}
	now := opsNowUTC()
	b.CreatedAt = now
	b.UpdatedAt = now
	_, err := r.db.Exec(ctx, `INSERT INTO adv_comms_bridges
		(id, workspace_id, name, slug, provider, webhook_secret_enc, feed_url, auth_token_enc,
		 oauth_tenant_id, oauth_client_id, oauth_client_secret_enc, oauth_scope, oauth_token_expires_at,
		 emoji_trigger, require_moderation, hashtag_routes_json, theme_preset, default_duration_sec,
		 auto_expire_days, last_synced_at, last_error, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.ID, b.WorkspaceID, b.Name, b.Slug, b.Provider, b.WebhookSecretEnc, b.FeedURL, b.AuthTokenEnc,
		b.OAuthTenantID, b.OAuthClientID, b.OAuthClientSecretEnc, b.OAuthScope, b.OAuthTokenExpiresAt,
		b.EmojiTrigger, b2i(b.RequireModeration), mustJSON(b.HashtagRoutes, "{}"), b.ThemePreset,
		b.DefaultDurationSec, b.AutoExpireDays, b.LastSyncedAt, b.LastError, b.CreatedAt, b.UpdatedAt,
	)
	return err
}

func scanAdvCommsBridge(scanner interface{ Scan(...any) error }) (*AdvCommsBridge, error) {
	var b AdvCommsBridge
	var mod int
	var routesRaw string
	err := scanner.Scan(&b.ID, &b.WorkspaceID, &b.Name, &b.Slug, &b.Provider, &b.WebhookSecretEnc,
		&b.FeedURL, &b.AuthTokenEnc, &b.OAuthTenantID, &b.OAuthClientID, &b.OAuthClientSecretEnc, &b.OAuthScope, &b.OAuthTokenExpiresAt,
		&b.EmojiTrigger, &mod, &routesRaw, &b.ThemePreset,
		&b.DefaultDurationSec, &b.AutoExpireDays, &b.LastSyncedAt, &b.LastError, &b.CreatedAt, &b.UpdatedAt)
	if err != nil {
		return nil, err
	}
	b.RequireModeration = i2b(mod)
	b.HasWebhookSecret = b.WebhookSecretEnc != ""
	b.HasAuthToken = b.AuthTokenEnc != ""
	b.HasOAuthClientSecret = b.OAuthClientSecretEnc != ""
	b.HashtagRoutes = map[string]string{}
	_ = json.Unmarshal([]byte(routesRaw), &b.HashtagRoutes)
	return &b, nil
}

func (r *Repository) ListAdvCommsBridges(ctx context.Context, workspaceID string) ([]AdvCommsBridge, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, slug, provider, webhook_secret_enc,
		feed_url, auth_token_enc, oauth_tenant_id, oauth_client_id, oauth_client_secret_enc, oauth_scope, oauth_token_expires_at,
		emoji_trigger, require_moderation, hashtag_routes_json, theme_preset,
		default_duration_sec, auto_expire_days, last_synced_at, last_error, created_at, updated_at
		FROM adv_comms_bridges WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvCommsBridge{}
	for rows.Next() {
		item, err := scanAdvCommsBridge(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetAdvCommsBridge(ctx context.Context, workspaceID, id string) (*AdvCommsBridge, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, provider, webhook_secret_enc,
		feed_url, auth_token_enc, oauth_tenant_id, oauth_client_id, oauth_client_secret_enc, oauth_scope, oauth_token_expires_at,
		emoji_trigger, require_moderation, hashtag_routes_json, theme_preset,
		default_duration_sec, auto_expire_days, last_synced_at, last_error, created_at, updated_at
		FROM adv_comms_bridges WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	item, err := scanAdvCommsBridge(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) GetAdvCommsBridgeBySlug(ctx context.Context, slug string) (*AdvCommsBridge, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, provider, webhook_secret_enc,
		feed_url, auth_token_enc, oauth_tenant_id, oauth_client_id, oauth_client_secret_enc, oauth_scope, oauth_token_expires_at,
		emoji_trigger, require_moderation, hashtag_routes_json, theme_preset,
		default_duration_sec, auto_expire_days, last_synced_at, last_error, created_at, updated_at
		FROM adv_comms_bridges WHERE slug = ?`, slug)
	item, err := scanAdvCommsBridge(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) UpdateAdvCommsBridge(ctx context.Context, b *AdvCommsBridge) error {
	b.UpdatedAt = opsNowUTC()
	res, err := r.db.Exec(ctx, `UPDATE adv_comms_bridges SET
		name=?, provider=?, webhook_secret_enc=?, feed_url=?, auth_token_enc=?,
		oauth_tenant_id=?, oauth_client_id=?, oauth_client_secret_enc=?, oauth_scope=?, oauth_token_expires_at=?,
		emoji_trigger=?, require_moderation=?, hashtag_routes_json=?, theme_preset=?, default_duration_sec=?,
		auto_expire_days=?, last_synced_at=?, last_error=?, updated_at=?
		WHERE workspace_id=? AND id=?`,
		b.Name, b.Provider, b.WebhookSecretEnc, b.FeedURL, b.AuthTokenEnc,
		b.OAuthTenantID, b.OAuthClientID, b.OAuthClientSecretEnc, b.OAuthScope, b.OAuthTokenExpiresAt,
		b.EmojiTrigger, b2i(b.RequireModeration), mustJSON(b.HashtagRoutes, "{}"), b.ThemePreset,
		b.DefaultDurationSec, b.AutoExpireDays, b.LastSyncedAt, b.LastError, b.UpdatedAt, b.WorkspaceID, b.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteAdvCommsBridge(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM adv_comms_bridges WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) InsertAdvCommsMessage(ctx context.Context, m *AdvCommsMessage) error {
	if m.ID == "" {
		m.ID = uuid.NewString()
	}
	now := opsNowUTC()
	if m.CreatedAt == "" {
		m.CreatedAt = now
	}
	m.UpdatedAt = now
	if m.Status == "" {
		m.Status = "approved"
	}
	if m.TargetGroup == "" {
		m.TargetGroup = "*"
	}
	_, err := r.db.Exec(ctx, `INSERT INTO adv_comms_messages
		(id, workspace_id, bridge_id, external_id, author_name, channel_name, title, body_text,
		 image_url, hashtags_json, target_group, status, payload_sha256, expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.WorkspaceID, m.BridgeID, m.ExternalID, m.AuthorName, m.ChannelName, m.Title, m.BodyText,
		m.ImageURL, mustJSON(m.Hashtags, "[]"), m.TargetGroup, m.Status, m.PayloadSHA256, m.ExpiresAt,
		m.CreatedAt, m.UpdatedAt,
	)
	return err
}

func (r *Repository) ListAdvCommsMessages(ctx context.Context, workspaceID, bridgeID, status string, limit int) ([]AdvCommsMessage, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := `SELECT id, workspace_id, bridge_id, external_id, author_name, channel_name, title, body_text,
		image_url, hashtags_json, target_group, status, payload_sha256, expires_at, created_at, updated_at
		FROM adv_comms_messages WHERE workspace_id = ? AND bridge_id = ?`
	args := []any{workspaceID, bridgeID}
	if strings.TrimSpace(status) != "" {
		q += ` AND status = ?`
		args = append(args, status)
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvCommsMessage{}
	for rows.Next() {
		var m AdvCommsMessage
		var tagsRaw string
		if err := rows.Scan(&m.ID, &m.WorkspaceID, &m.BridgeID, &m.ExternalID, &m.AuthorName,
			&m.ChannelName, &m.Title, &m.BodyText, &m.ImageURL, &tagsRaw, &m.TargetGroup,
			&m.Status, &m.PayloadSHA256, &m.ExpiresAt, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		m.Hashtags = []string{}
		_ = json.Unmarshal([]byte(tagsRaw), &m.Hashtags)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *Repository) UpdateAdvCommsMessageStatus(ctx context.Context, workspaceID, msgID, status string) error {
	res, err := r.db.Exec(ctx, `UPDATE adv_comms_messages SET status = ?, updated_at = ? WHERE workspace_id = ? AND id = ?`,
		status, opsNowUTC(), workspaceID, msgID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// =====================================================================
// Plugin 11: auto-localizer (BYOK AI / DeepL + QR Switcher)
// =====================================================================

type AdvLocalizerTranslation struct {
	Locale string `json:"locale"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	CTA    string `json:"cta,omitempty"`
}

type AdvLocalizerSlide struct {
	ID                   string                             `json:"id"`
	WorkspaceID          string                             `json:"workspace_id"`
	Name                 string                             `json:"name"`
	Slug                 string                             `json:"slug"`
	SourceLocale         string                             `json:"source_locale"`
	SourceTitle          string                             `json:"source_title"`
	SourceBody           string                             `json:"source_body"`
	SourceCTA            string                             `json:"source_cta"`
	TargetLocales        []string                           `json:"target_locales"`
	Provider             string                             `json:"provider"` // byok_ai | deepl | local_mock
	APIKeyEnc            string                             `json:"-"`
	HasAPIKey            bool                               `json:"has_api_key"`
	Glossary             []string                           `json:"glossary"`
	Translations         map[string]AdvLocalizerTranslation `json:"translations"`
	RotationSec          int                                `json:"rotation_sec"`
	QRSwitcherEnabled    bool                               `json:"qr_switcher_enabled"`
	QROverrideSec        int                                `json:"qr_override_sec"`
	ActiveOverrideLocale string                             `json:"active_override_locale"`
	ActiveOverrideUntil  string                             `json:"active_override_until"`
	PayloadSHA256        string                             `json:"payload_sha256"`
	QRMode               string                             `json:"qr_mode"`
	CreatedAt            string                             `json:"created_at"`
	UpdatedAt            string                             `json:"updated_at"`
}

func (r *Repository) CreateAdvLocalizerSlide(ctx context.Context, s *AdvLocalizerSlide) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	s.Slug = sanitizeSlug(s.Slug, "loc")
	if s.SourceLocale == "" {
		s.SourceLocale = "en"
	}
	if len(s.TargetLocales) == 0 {
		s.TargetLocales = []string{"en", "it", "es", "fr"}
	}
	if s.Provider == "" {
		s.Provider = "byok_ai"
	}
	if s.RotationSec <= 0 {
		s.RotationSec = 8
	}
	if s.QROverrideSec <= 0 {
		s.QROverrideSec = 45
	}
	if s.Translations == nil {
		s.Translations = map[string]AdvLocalizerTranslation{}
	}
	now := opsNowUTC()
	s.QRMode = NormalizeQRSecurityMode(s.QRMode, QRModeOneTimeDisplay)
	s.CreatedAt = now
	s.UpdatedAt = now
	_, err := r.db.Exec(ctx, `INSERT INTO adv_localizer_slides
		(id, workspace_id, name, slug, source_locale, source_title, source_body, source_cta,
		 target_locales_json, provider, api_key_enc, glossary_json, translations_json,
		 rotation_sec, qr_switcher_enabled, qr_override_sec, active_override_locale,
		 active_override_until, payload_sha256, qr_mode, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.WorkspaceID, s.Name, s.Slug, s.SourceLocale, s.SourceTitle, s.SourceBody, s.SourceCTA,
		mustJSON(s.TargetLocales, `["en"]`), s.Provider, s.APIKeyEnc, mustJSON(s.Glossary, "[]"),
		mustJSON(s.Translations, "{}"), s.RotationSec, b2i(s.QRSwitcherEnabled), s.QROverrideSec,
		s.ActiveOverrideLocale, s.ActiveOverrideUntil, s.PayloadSHA256, s.QRMode, s.CreatedAt, s.UpdatedAt,
	)
	return err
}

func scanAdvLocalizerSlide(scanner interface{ Scan(...any) error }) (*AdvLocalizerSlide, error) {
	var s AdvLocalizerSlide
	var qrEn int
	var targetsRaw, glossaryRaw, transRaw string
	err := scanner.Scan(&s.ID, &s.WorkspaceID, &s.Name, &s.Slug, &s.SourceLocale, &s.SourceTitle,
		&s.SourceBody, &s.SourceCTA, &targetsRaw, &s.Provider, &s.APIKeyEnc, &glossaryRaw, &transRaw,
		&s.RotationSec, &qrEn, &s.QROverrideSec, &s.ActiveOverrideLocale, &s.ActiveOverrideUntil,
		&s.PayloadSHA256, &s.QRMode, &s.CreatedAt, &s.UpdatedAt)
	if err != nil {
		return nil, err
	}
	s.QRSwitcherEnabled = i2b(qrEn)
	s.QRMode = NormalizeQRSecurityMode(s.QRMode, QRModeOneTimeDisplay)
	s.HasAPIKey = s.APIKeyEnc != ""
	s.TargetLocales = []string{}
	_ = json.Unmarshal([]byte(targetsRaw), &s.TargetLocales)
	s.Glossary = []string{}
	_ = json.Unmarshal([]byte(glossaryRaw), &s.Glossary)
	s.Translations = map[string]AdvLocalizerTranslation{}
	_ = json.Unmarshal([]byte(transRaw), &s.Translations)
	return &s, nil
}

func (r *Repository) ListAdvLocalizerSlides(ctx context.Context, workspaceID string) ([]AdvLocalizerSlide, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, slug, source_locale, source_title,
		source_body, source_cta, target_locales_json, provider, api_key_enc, glossary_json,
		translations_json, rotation_sec, qr_switcher_enabled, qr_override_sec,
		active_override_locale, active_override_until, payload_sha256, qr_mode, created_at, updated_at
		FROM adv_localizer_slides WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvLocalizerSlide{}
	for rows.Next() {
		item, err := scanAdvLocalizerSlide(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetAdvLocalizerSlide(ctx context.Context, workspaceID, id string) (*AdvLocalizerSlide, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, source_locale, source_title,
		source_body, source_cta, target_locales_json, provider, api_key_enc, glossary_json,
		translations_json, rotation_sec, qr_switcher_enabled, qr_override_sec,
		active_override_locale, active_override_until, payload_sha256, qr_mode, created_at, updated_at
		FROM adv_localizer_slides WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	item, err := scanAdvLocalizerSlide(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) GetAdvLocalizerSlideBySlug(ctx context.Context, slug string) (*AdvLocalizerSlide, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, source_locale, source_title,
		source_body, source_cta, target_locales_json, provider, api_key_enc, glossary_json,
		translations_json, rotation_sec, qr_switcher_enabled, qr_override_sec,
		active_override_locale, active_override_until, payload_sha256, qr_mode, created_at, updated_at
		FROM adv_localizer_slides WHERE slug = ?`, slug)
	item, err := scanAdvLocalizerSlide(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) UpdateAdvLocalizerSlide(ctx context.Context, s *AdvLocalizerSlide) error {
	s.UpdatedAt = opsNowUTC()
	s.QRMode = NormalizeQRSecurityMode(s.QRMode, QRModeOneTimeDisplay)
	res, err := r.db.Exec(ctx, `UPDATE adv_localizer_slides SET
		name=?, source_locale=?, source_title=?, source_body=?, source_cta=?,
		target_locales_json=?, provider=?, api_key_enc=?, glossary_json=?, translations_json=?,
		rotation_sec=?, qr_switcher_enabled=?, qr_override_sec=?, active_override_locale=?,
		active_override_until=?, payload_sha256=?, qr_mode=?, updated_at=?
		WHERE workspace_id=? AND id=?`,
		s.Name, s.SourceLocale, s.SourceTitle, s.SourceBody, s.SourceCTA,
		mustJSON(s.TargetLocales, `["en"]`), s.Provider, s.APIKeyEnc, mustJSON(s.Glossary, "[]"),
		mustJSON(s.Translations, "{}"), s.RotationSec, b2i(s.QRSwitcherEnabled), s.QROverrideSec,
		s.ActiveOverrideLocale, s.ActiveOverrideUntil, s.PayloadSHA256, s.QRMode, s.UpdatedAt, s.WorkspaceID, s.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteAdvLocalizerSlide(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM adv_localizer_slides WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// =====================================================================
// Plugin 12: transit-departures (GTFS Static + GTFS-RT)
// =====================================================================

type AdvTransitDeparture struct {
	StopID         string `json:"stop_id"`
	StopName       string `json:"stop_name"`
	RouteShort     string `json:"route_short"`
	RouteColor     string `json:"route_color"`
	Headsign       string `json:"headsign"`
	Departure      string `json:"departure"`
	DepartureEpoch int64  `json:"departure_epoch,omitempty"`
	MinutesAway    int    `json:"minutes_away"`
	DelayMinutes   int    `json:"delay_minutes"`
	Realtime       bool   `json:"realtime"`
}

type AdvTransitSnapshot struct {
	Mode          string                `json:"mode"` // realtime | static_fallback
	StopsMatched  int                   `json:"stops_matched"`
	Alerts        []string              `json:"alerts"`
	Departures    []AdvTransitDeparture `json:"departures"`
	FetchedAt     string                `json:"fetched_at"`
	PayloadSHA256 string                `json:"payload_sha256"`
}

type AdvTransitBoard struct {
	ID             string                `json:"id"`
	WorkspaceID    string                `json:"workspace_id"`
	Name           string                `json:"name"`
	Slug           string                `json:"slug"`
	GTFSStaticURL  string                `json:"gtfs_static_url"`
	GTFSRTURL      string                `json:"gtfs_rt_url"`
	Latitude       float64               `json:"latitude"`
	Longitude      float64               `json:"longitude"`
	RadiusMeters   int                   `json:"radius_meters"`
	MinWalkMinutes int                   `json:"min_walk_minutes"`
	MaxLines       int                   `json:"max_lines"`
	MultiStop      bool                  `json:"multi_stop_enabled"`
	LineFilter     []string              `json:"line_filter"`
	RouteColors    map[string]string     `json:"route_colors"`
	Theme          string                `json:"theme"`
	CachedBoard    *AdvTransitSnapshot   `json:"cached_board,omitempty"`
	StaticFallback []AdvTransitDeparture `json:"static_fallback"`
	PayloadSHA256  string                `json:"payload_sha256"`
	LastSyncedAt   string                `json:"last_synced_at"`
	LastError      string                `json:"last_error"`
	CreatedAt      string                `json:"created_at"`
	UpdatedAt      string                `json:"updated_at"`
}

func (r *Repository) CreateAdvTransitBoard(ctx context.Context, b *AdvTransitBoard) error {
	if b.ID == "" {
		b.ID = uuid.NewString()
	}
	b.Slug = sanitizeSlug(b.Slug, "transit")
	if b.RadiusMeters <= 0 {
		b.RadiusMeters = 500
	}
	if b.MaxLines <= 0 {
		b.MaxLines = 8
	}
	if b.Theme == "" {
		b.Theme = "station_dark"
	}
	now := opsNowUTC()
	b.CreatedAt = now
	b.UpdatedAt = now
	_, err := r.db.Exec(ctx, `INSERT INTO adv_transit_boards
		(id, workspace_id, name, slug, gtfs_static_url, gtfs_rt_url, latitude, longitude,
		 radius_meters, min_walk_minutes, max_lines, multi_stop_enabled, line_filter_json,
		 route_colors_json, theme, cached_board_json, static_fallback_json, payload_sha256,
		 last_synced_at, last_error, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.ID, b.WorkspaceID, b.Name, b.Slug, b.GTFSStaticURL, b.GTFSRTURL, b.Latitude, b.Longitude,
		b.RadiusMeters, b.MinWalkMinutes, b.MaxLines, b2i(b.MultiStop), mustJSON(b.LineFilter, "[]"),
		mustJSON(b.RouteColors, "{}"), b.Theme, mustJSON(b.CachedBoard, "{}"), mustJSON(b.StaticFallback, "[]"),
		b.PayloadSHA256, b.LastSyncedAt, b.LastError, b.CreatedAt, b.UpdatedAt,
	)
	return err
}

func scanAdvTransitBoard(scanner interface{ Scan(...any) error }) (*AdvTransitBoard, error) {
	var b AdvTransitBoard
	var ms int
	var linesRaw, colorsRaw, cachedRaw, fallbackRaw string
	err := scanner.Scan(&b.ID, &b.WorkspaceID, &b.Name, &b.Slug, &b.GTFSStaticURL, &b.GTFSRTURL,
		&b.Latitude, &b.Longitude, &b.RadiusMeters, &b.MinWalkMinutes, &b.MaxLines, &ms,
		&linesRaw, &colorsRaw, &b.Theme, &cachedRaw, &fallbackRaw, &b.PayloadSHA256,
		&b.LastSyncedAt, &b.LastError, &b.CreatedAt, &b.UpdatedAt)
	if err != nil {
		return nil, err
	}
	b.MultiStop = i2b(ms)
	b.LineFilter = []string{}
	_ = json.Unmarshal([]byte(linesRaw), &b.LineFilter)
	b.RouteColors = map[string]string{}
	_ = json.Unmarshal([]byte(colorsRaw), &b.RouteColors)
	b.StaticFallback = []AdvTransitDeparture{}
	_ = json.Unmarshal([]byte(fallbackRaw), &b.StaticFallback)
	if cachedRaw != "" && cachedRaw != "{}" {
		var snap AdvTransitSnapshot
		if json.Unmarshal([]byte(cachedRaw), &snap) == nil {
			b.CachedBoard = &snap
		}
	}
	return &b, nil
}

func (r *Repository) ListAdvTransitBoards(ctx context.Context, workspaceID string) ([]AdvTransitBoard, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, slug, gtfs_static_url, gtfs_rt_url,
		latitude, longitude, radius_meters, min_walk_minutes, max_lines, multi_stop_enabled,
		line_filter_json, route_colors_json, theme, cached_board_json, static_fallback_json,
		payload_sha256, last_synced_at, last_error, created_at, updated_at
		FROM adv_transit_boards WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvTransitBoard{}
	for rows.Next() {
		item, err := scanAdvTransitBoard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetAdvTransitBoard(ctx context.Context, workspaceID, id string) (*AdvTransitBoard, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, gtfs_static_url, gtfs_rt_url,
		latitude, longitude, radius_meters, min_walk_minutes, max_lines, multi_stop_enabled,
		line_filter_json, route_colors_json, theme, cached_board_json, static_fallback_json,
		payload_sha256, last_synced_at, last_error, created_at, updated_at
		FROM adv_transit_boards WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	item, err := scanAdvTransitBoard(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) GetAdvTransitBoardBySlug(ctx context.Context, slug string) (*AdvTransitBoard, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, gtfs_static_url, gtfs_rt_url,
		latitude, longitude, radius_meters, min_walk_minutes, max_lines, multi_stop_enabled,
		line_filter_json, route_colors_json, theme, cached_board_json, static_fallback_json,
		payload_sha256, last_synced_at, last_error, created_at, updated_at
		FROM adv_transit_boards WHERE slug = ?`, slug)
	item, err := scanAdvTransitBoard(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) UpdateAdvTransitBoard(ctx context.Context, b *AdvTransitBoard) error {
	b.UpdatedAt = opsNowUTC()
	res, err := r.db.Exec(ctx, `UPDATE adv_transit_boards SET
		name=?, gtfs_static_url=?, gtfs_rt_url=?, latitude=?, longitude=?, radius_meters=?,
		min_walk_minutes=?, max_lines=?, multi_stop_enabled=?, line_filter_json=?, route_colors_json=?,
		theme=?, cached_board_json=?, static_fallback_json=?, payload_sha256=?,
		last_synced_at=?, last_error=?, updated_at=?
		WHERE workspace_id=? AND id=?`,
		b.Name, b.GTFSStaticURL, b.GTFSRTURL, b.Latitude, b.Longitude, b.RadiusMeters,
		b.MinWalkMinutes, b.MaxLines, b2i(b.MultiStop), mustJSON(b.LineFilter, "[]"),
		mustJSON(b.RouteColors, "{}"), b.Theme, mustJSON(b.CachedBoard, "{}"), mustJSON(b.StaticFallback, "[]"),
		b.PayloadSHA256, b.LastSyncedAt, b.LastError, b.UpdatedAt, b.WorkspaceID, b.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteAdvTransitBoard(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM adv_transit_boards WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// =====================================================================
// Plugin 13: smart-web-clipper (Cookie-Killer & Anti-404 Watchdog)
// =====================================================================

type AdvWebClipper struct {
	ID                  string   `json:"id"`
	WorkspaceID         string   `json:"workspace_id"`
	Name                string   `json:"name"`
	Slug                string   `json:"slug"`
	TargetURL           string   `json:"target_url"`
	HideCookieBanners   bool     `json:"hide_cookie_banners"`
	CustomHideSelectors []string `json:"custom_hide_selectors"`
	ClipSelector        string   `json:"clip_selector"`
	CustomCSS           string   `json:"custom_css"`
	RefreshIntervalMin  int      `json:"refresh_interval_min"`
	UserAgentMode       string   `json:"user_agent_mode"`
	FailureThreshold    int      `json:"failure_threshold"`
	ConsecutiveFailures int      `json:"consecutive_failures"`
	SnapshotMime        string   `json:"snapshot_mime"`
	SnapshotB64         string   `json:"snapshot_b64,omitempty"`
	SnapshotSHA256      string   `json:"snapshot_sha256"`
	SnapshotAt          string   `json:"snapshot_at"`
	LastHTTPStatus      int      `json:"last_http_status"`
	LastError           string   `json:"last_error"`
	CreatedAt           string   `json:"created_at"`
	UpdatedAt           string   `json:"updated_at"`
}

func (r *Repository) CreateAdvWebClipper(ctx context.Context, c *AdvWebClipper) error {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	c.Slug = sanitizeSlug(c.Slug, "clip")
	if c.RefreshIntervalMin <= 0 {
		c.RefreshIntervalMin = 15
	}
	if c.UserAgentMode == "" {
		c.UserAgentMode = "desktop"
	}
	if c.FailureThreshold <= 0 {
		c.FailureThreshold = 3
	}
	if c.SnapshotMime == "" {
		c.SnapshotMime = "image/svg+xml"
	}
	now := opsNowUTC()
	c.CreatedAt = now
	c.UpdatedAt = now
	_, err := r.db.Exec(ctx, `INSERT INTO adv_web_clippers
		(id, workspace_id, name, slug, target_url, hide_cookie_banners, custom_hide_selectors_json,
		 clip_selector, custom_css, refresh_interval_min, user_agent_mode, failure_threshold,
		 consecutive_failures, snapshot_mime, snapshot_b64, snapshot_sha256, snapshot_at,
		 last_http_status, last_error, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.WorkspaceID, c.Name, c.Slug, c.TargetURL, b2i(c.HideCookieBanners),
		mustJSON(c.CustomHideSelectors, "[]"), c.ClipSelector, c.CustomCSS, c.RefreshIntervalMin,
		c.UserAgentMode, c.FailureThreshold, c.ConsecutiveFailures, c.SnapshotMime, c.SnapshotB64,
		c.SnapshotSHA256, c.SnapshotAt, c.LastHTTPStatus, c.LastError, c.CreatedAt, c.UpdatedAt,
	)
	return err
}

func scanAdvWebClipper(scanner interface{ Scan(...any) error }) (*AdvWebClipper, error) {
	var c AdvWebClipper
	var hide int
	var hideSelRaw string
	err := scanner.Scan(&c.ID, &c.WorkspaceID, &c.Name, &c.Slug, &c.TargetURL, &hide, &hideSelRaw,
		&c.ClipSelector, &c.CustomCSS, &c.RefreshIntervalMin, &c.UserAgentMode, &c.FailureThreshold,
		&c.ConsecutiveFailures, &c.SnapshotMime, &c.SnapshotB64, &c.SnapshotSHA256, &c.SnapshotAt,
		&c.LastHTTPStatus, &c.LastError, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	c.HideCookieBanners = i2b(hide)
	c.CustomHideSelectors = []string{}
	_ = json.Unmarshal([]byte(hideSelRaw), &c.CustomHideSelectors)
	return &c, nil
}

func (r *Repository) ListAdvWebClippers(ctx context.Context, workspaceID string) ([]AdvWebClipper, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, slug, target_url, hide_cookie_banners,
		custom_hide_selectors_json, clip_selector, custom_css, refresh_interval_min, user_agent_mode,
		failure_threshold, consecutive_failures, snapshot_mime, snapshot_b64, snapshot_sha256, snapshot_at,
		last_http_status, last_error, created_at, updated_at
		FROM adv_web_clippers WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvWebClipper{}
	for rows.Next() {
		item, err := scanAdvWebClipper(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetAdvWebClipper(ctx context.Context, workspaceID, id string) (*AdvWebClipper, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, target_url, hide_cookie_banners,
		custom_hide_selectors_json, clip_selector, custom_css, refresh_interval_min, user_agent_mode,
		failure_threshold, consecutive_failures, snapshot_mime, snapshot_b64, snapshot_sha256, snapshot_at,
		last_http_status, last_error, created_at, updated_at
		FROM adv_web_clippers WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	item, err := scanAdvWebClipper(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) GetAdvWebClipperBySlug(ctx context.Context, slug string) (*AdvWebClipper, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, target_url, hide_cookie_banners,
		custom_hide_selectors_json, clip_selector, custom_css, refresh_interval_min, user_agent_mode,
		failure_threshold, consecutive_failures, snapshot_mime, snapshot_b64, snapshot_sha256, snapshot_at,
		last_http_status, last_error, created_at, updated_at
		FROM adv_web_clippers WHERE slug = ?`, slug)
	item, err := scanAdvWebClipper(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) UpdateAdvWebClipper(ctx context.Context, c *AdvWebClipper) error {
	c.UpdatedAt = opsNowUTC()
	res, err := r.db.Exec(ctx, `UPDATE adv_web_clippers SET
		name=?, target_url=?, hide_cookie_banners=?, custom_hide_selectors_json=?, clip_selector=?,
		custom_css=?, refresh_interval_min=?, user_agent_mode=?, failure_threshold=?,
		consecutive_failures=?, snapshot_mime=?, snapshot_b64=?, snapshot_sha256=?, snapshot_at=?,
		last_http_status=?, last_error=?, updated_at=?
		WHERE workspace_id=? AND id=?`,
		c.Name, c.TargetURL, b2i(c.HideCookieBanners), mustJSON(c.CustomHideSelectors, "[]"),
		c.ClipSelector, c.CustomCSS, c.RefreshIntervalMin, c.UserAgentMode, c.FailureThreshold,
		c.ConsecutiveFailures, c.SnapshotMime, c.SnapshotB64, c.SnapshotSHA256, c.SnapshotAt,
		c.LastHTTPStatus, c.LastError, c.UpdatedAt, c.WorkspaceID, c.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteAdvWebClipper(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM adv_web_clippers WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// =====================================================================
// Plugin 14: scan-and-check (Price Checker & Stock Kiosk)
// =====================================================================

type AdvScanKiosk struct {
	ID                string `json:"id"`
	WorkspaceID       string `json:"workspace_id"`
	Name              string `json:"name"`
	Slug              string `json:"slug"`
	CatalogSourceURL  string `json:"catalog_source_url"`
	ERPWebhookURL     string `json:"erp_webhook_url"`
	ERPAuthEnc        string `json:"-"`
	HasERPAuth        bool   `json:"has_erp_auth"`
	DisplayTimeoutSec int    `json:"display_timeout_sec"`
	Theme             string `json:"theme"`
	Currency          string `json:"currency"`
	PlayScanBeep      bool   `json:"play_scan_beep"`
	EnableCrossSell   bool   `json:"enable_cross_sell"`
	PayloadSHA256     string `json:"payload_sha256"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
}

type AdvScanProduct struct {
	ID                string   `json:"id"`
	WorkspaceID       string   `json:"workspace_id"`
	KioskID           string   `json:"kiosk_id"`
	Barcode           string   `json:"barcode"`
	SKU               string   `json:"sku"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	PriceCents        int      `json:"price_cents"`
	PromoPriceCents   int      `json:"promo_price_cents"`
	StockQty          int      `json:"stock_qty"`
	ImageURL          string   `json:"image_url"`
	CrossSellBarcodes []string `json:"cross_sell_barcodes"`
	UpdatedAt         string   `json:"updated_at"`
}

type AdvScanEvent struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	KioskID     string `json:"kiosk_id"`
	Barcode     string `json:"barcode"`
	Found       bool   `json:"found"`
	SourceMode  string `json:"source_mode"`
	LatencyMs   int    `json:"latency_ms"`
	DeviceID    string `json:"device_id"`
	CreatedAt   string `json:"created_at"`
}

func (r *Repository) CreateAdvScanKiosk(ctx context.Context, k *AdvScanKiosk) error {
	if k.ID == "" {
		k.ID = uuid.NewString()
	}
	k.Slug = sanitizeSlug(k.Slug, "scan")
	if k.DisplayTimeoutSec <= 0 {
		k.DisplayTimeoutSec = 10
	}
	if k.Theme == "" {
		k.Theme = "retail_bright"
	}
	if k.Currency == "" {
		k.Currency = "EUR"
	}
	now := opsNowUTC()
	k.CreatedAt = now
	k.UpdatedAt = now
	_, err := r.db.Exec(ctx, `INSERT INTO adv_scan_kiosks
		(id, workspace_id, name, slug, catalog_source_url, erp_webhook_url, erp_auth_enc,
		 display_timeout_sec, theme, currency, play_scan_beep, enable_cross_sell,
		 payload_sha256, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		k.ID, k.WorkspaceID, k.Name, k.Slug, k.CatalogSourceURL, k.ERPWebhookURL, k.ERPAuthEnc,
		k.DisplayTimeoutSec, k.Theme, k.Currency, b2i(k.PlayScanBeep), b2i(k.EnableCrossSell),
		k.PayloadSHA256, k.CreatedAt, k.UpdatedAt,
	)
	return err
}

func scanAdvScanKiosk(scanner interface{ Scan(...any) error }) (*AdvScanKiosk, error) {
	var k AdvScanKiosk
	var beep, cross int
	err := scanner.Scan(&k.ID, &k.WorkspaceID, &k.Name, &k.Slug, &k.CatalogSourceURL,
		&k.ERPWebhookURL, &k.ERPAuthEnc, &k.DisplayTimeoutSec, &k.Theme, &k.Currency,
		&beep, &cross, &k.PayloadSHA256, &k.CreatedAt, &k.UpdatedAt)
	if err != nil {
		return nil, err
	}
	k.PlayScanBeep = i2b(beep)
	k.EnableCrossSell = i2b(cross)
	k.HasERPAuth = k.ERPAuthEnc != ""
	return &k, nil
}

func (r *Repository) ListAdvScanKiosks(ctx context.Context, workspaceID string) ([]AdvScanKiosk, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, slug, catalog_source_url, erp_webhook_url,
		erp_auth_enc, display_timeout_sec, theme, currency, play_scan_beep, enable_cross_sell,
		payload_sha256, created_at, updated_at
		FROM adv_scan_kiosks WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvScanKiosk{}
	for rows.Next() {
		item, err := scanAdvScanKiosk(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetAdvScanKiosk(ctx context.Context, workspaceID, id string) (*AdvScanKiosk, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, catalog_source_url, erp_webhook_url,
		erp_auth_enc, display_timeout_sec, theme, currency, play_scan_beep, enable_cross_sell,
		payload_sha256, created_at, updated_at
		FROM adv_scan_kiosks WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	item, err := scanAdvScanKiosk(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) GetAdvScanKioskBySlug(ctx context.Context, slug string) (*AdvScanKiosk, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, catalog_source_url, erp_webhook_url,
		erp_auth_enc, display_timeout_sec, theme, currency, play_scan_beep, enable_cross_sell,
		payload_sha256, created_at, updated_at
		FROM adv_scan_kiosks WHERE slug = ?`, slug)
	item, err := scanAdvScanKiosk(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) UpdateAdvScanKiosk(ctx context.Context, k *AdvScanKiosk) error {
	k.UpdatedAt = opsNowUTC()
	res, err := r.db.Exec(ctx, `UPDATE adv_scan_kiosks SET
		name=?, catalog_source_url=?, erp_webhook_url=?, erp_auth_enc=?, display_timeout_sec=?,
		theme=?, currency=?, play_scan_beep=?, enable_cross_sell=?, payload_sha256=?, updated_at=?
		WHERE workspace_id=? AND id=?`,
		k.Name, k.CatalogSourceURL, k.ERPWebhookURL, k.ERPAuthEnc, k.DisplayTimeoutSec,
		k.Theme, k.Currency, b2i(k.PlayScanBeep), b2i(k.EnableCrossSell), k.PayloadSHA256, k.UpdatedAt,
		k.WorkspaceID, k.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteAdvScanKiosk(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM adv_scan_kiosks WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) UpsertAdvScanProducts(ctx context.Context, workspaceID, kioskID string, items []AdvScanProduct) error {
	now := opsNowUTC()
	for _, it := range items {
		if it.ID == "" {
			it.ID = uuid.NewString()
		}
		_, err := r.db.Exec(ctx, `INSERT INTO adv_scan_products
			(id, workspace_id, kiosk_id, barcode, sku, name, description, price_cents, promo_price_cents,
			 stock_qty, image_url, cross_sell_barcodes_json, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (kiosk_id, barcode) DO UPDATE SET
			sku=excluded.sku, name=excluded.name, description=excluded.description,
			price_cents=excluded.price_cents, promo_price_cents=excluded.promo_price_cents,
			stock_qty=excluded.stock_qty, image_url=excluded.image_url,
			cross_sell_barcodes_json=excluded.cross_sell_barcodes_json, updated_at=excluded.updated_at`,
			it.ID, workspaceID, kioskID, strings.TrimSpace(it.Barcode), it.SKU, it.Name, it.Description,
			it.PriceCents, it.PromoPriceCents, it.StockQty, it.ImageURL, mustJSON(it.CrossSellBarcodes, "[]"), now,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) ListAdvScanProducts(ctx context.Context, kioskID string, limit int) ([]AdvScanProduct, error) {
	if limit <= 0 || limit > 25000 {
		limit = 500
	}
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, kiosk_id, barcode, sku, name, description,
		price_cents, promo_price_cents, stock_qty, image_url, cross_sell_barcodes_json, updated_at
		FROM adv_scan_products WHERE kiosk_id = ? ORDER BY name ASC LIMIT ?`, kioskID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvScanProduct{}
	for rows.Next() {
		var p AdvScanProduct
		var csRaw string
		if err := rows.Scan(&p.ID, &p.WorkspaceID, &p.KioskID, &p.Barcode, &p.SKU, &p.Name,
			&p.Description, &p.PriceCents, &p.PromoPriceCents, &p.StockQty, &p.ImageURL, &csRaw, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.CrossSellBarcodes = []string{}
		_ = json.Unmarshal([]byte(csRaw), &p.CrossSellBarcodes)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repository) LookupAdvScanProduct(ctx context.Context, kioskID, barcode string) (*AdvScanProduct, error) {
	var p AdvScanProduct
	var csRaw string
	err := r.db.QueryRow(ctx, `SELECT id, workspace_id, kiosk_id, barcode, sku, name, description,
		price_cents, promo_price_cents, stock_qty, image_url, cross_sell_barcodes_json, updated_at
		FROM adv_scan_products WHERE kiosk_id = ? AND barcode = ?`, kioskID, strings.TrimSpace(barcode)).
		Scan(&p.ID, &p.WorkspaceID, &p.KioskID, &p.Barcode, &p.SKU, &p.Name,
			&p.Description, &p.PriceCents, &p.PromoPriceCents, &p.StockQty, &p.ImageURL, &csRaw, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.CrossSellBarcodes = []string{}
	_ = json.Unmarshal([]byte(csRaw), &p.CrossSellBarcodes)
	return &p, nil
}

func (r *Repository) InsertAdvScanEvent(ctx context.Context, ev *AdvScanEvent) error {
	if ev.ID == "" {
		ev.ID = uuid.NewString()
	}
	if ev.CreatedAt == "" {
		ev.CreatedAt = opsNowUTC()
	}
	_, err := r.db.Exec(ctx, `INSERT INTO adv_scan_events
		(id, workspace_id, kiosk_id, barcode, found, source_mode, latency_ms, device_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.ID, ev.WorkspaceID, ev.KioskID, ev.Barcode, b2i(ev.Found), ev.SourceMode,
		ev.LatencyMs, ev.DeviceID, ev.CreatedAt,
	)
	return err
}

func (r *Repository) ListAdvScanEvents(ctx context.Context, workspaceID, kioskID string, limit int) ([]AdvScanEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, kiosk_id, barcode, found, source_mode, latency_ms, device_id, created_at
		FROM adv_scan_events WHERE workspace_id = ? AND kiosk_id = ? ORDER BY created_at DESC LIMIT ?`,
		workspaceID, kioskID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvScanEvent{}
	for rows.Next() {
		var ev AdvScanEvent
		var found int
		if err := rows.Scan(&ev.ID, &ev.WorkspaceID, &ev.KioskID, &ev.Barcode, &found, &ev.SourceMode,
			&ev.LatencyMs, &ev.DeviceID, &ev.CreatedAt); err != nil {
			return nil, err
		}
		ev.Found = i2b(found)
		out = append(out, ev)
	}
	return out, rows.Err()
}

// =====================================================================
// Plugin 15: programmatic-dooh (VAST 4.x / OpenRTB Backfill)
// =====================================================================

type AdvDOOHCreativeSnapshot struct {
	CreativeID           string   `json:"creative_id"`
	AdTitle              string   `json:"ad_title"`
	MediaURL             string   `json:"media_url"`
	CachedMediaURL       string   `json:"cached_media_url,omitempty"`
	CachedMediaSHA256    string   `json:"cached_media_sha256,omitempty"`
	CachedMediaSizeBytes int64    `json:"cached_media_size_bytes,omitempty"`
	MimeType             string   `json:"mime_type"`
	DurationSec          int      `json:"duration_sec"`
	IABCategory          string   `json:"iab_category"`
	ImpressionURL        string   `json:"impression_url"`
	CPM                  float64  `json:"cpm"`
	Blocked              bool     `json:"blocked"`
	BlockReason          string   `json:"block_reason,omitempty"`
	Warnings             []string `json:"warnings,omitempty"`
	FetchedAt            string   `json:"fetched_at"`
	PayloadSHA256        string   `json:"payload_sha256"`
}

type AdvDOOHVastConfig struct {
	ID                   string                   `json:"id"`
	WorkspaceID          string                   `json:"workspace_id"`
	Name                 string                   `json:"name"`
	Slug                 string                   `json:"slug"`
	VastTagURL           string                   `json:"vast_tag_url"`
	LoopEveryN           int                      `json:"loop_every_n"`
	MaxDurationSec       int                      `json:"max_duration_sec"`
	FloorCPM             float64                  `json:"floor_cpm"`
	BlockedIABCategories []string                 `json:"blocked_iab_categories"`
	BlockedCompetitors   []string                 `json:"blocked_competitors"`
	CustomMacros         map[string]string        `json:"custom_macros"`
	CachedCreative       *AdvDOOHCreativeSnapshot `json:"cached_creative,omitempty"`
	PayloadSHA256        string                   `json:"payload_sha256"`
	LastFetchedAt        string                   `json:"last_fetched_at"`
	LastError            string                   `json:"last_error"`
	Enabled              bool                     `json:"enabled"`
	CreatedAt            string                   `json:"created_at"`
	UpdatedAt            string                   `json:"updated_at"`
}

type AdvDOOHImpression struct {
	ID              string  `json:"id"`
	WorkspaceID     string  `json:"workspace_id"`
	ConfigID        string  `json:"config_id"`
	CreativeID      string  `json:"creative_id"`
	AdTitle         string  `json:"ad_title"`
	IABCategory     string  `json:"iab_category"`
	DeviceID        string  `json:"device_id"`
	DurationSec     int     `json:"duration_sec"`
	CPMValue        float64 `json:"cpm_value"`
	VastBeaconFired bool    `json:"vast_beacon_fired"`
	PoPVerified     bool    `json:"pop_verified"`
	CreatedAt       string  `json:"created_at"`
}

func (r *Repository) CreateAdvDOOHVastConfig(ctx context.Context, c *AdvDOOHVastConfig) error {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	c.Slug = sanitizeSlug(c.Slug, "dooh")
	if c.LoopEveryN <= 0 {
		c.LoopEveryN = 4
	}
	if c.MaxDurationSec <= 0 {
		c.MaxDurationSec = 15
	}
	if len(c.BlockedIABCategories) == 0 {
		c.BlockedIABCategories = []string{"IAB25", "IAB26", "gambling", "alcohol"}
	}
	now := opsNowUTC()
	c.CreatedAt = now
	c.UpdatedAt = now
	_, err := r.db.Exec(ctx, `INSERT INTO adv_dooh_vast_configs
		(id, workspace_id, name, slug, vast_tag_url, loop_every_n, max_duration_sec, floor_cpm,
		 blocked_iab_categories_json, blocked_competitors_json, custom_macros_json,
		 cached_creative_json, payload_sha256, last_fetched_at, last_error, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.WorkspaceID, c.Name, c.Slug, c.VastTagURL, c.LoopEveryN, c.MaxDurationSec, c.FloorCPM,
		mustJSON(c.BlockedIABCategories, "[]"), mustJSON(c.BlockedCompetitors, "[]"),
		mustJSON(c.CustomMacros, "{}"), mustJSON(c.CachedCreative, "{}"), c.PayloadSHA256,
		c.LastFetchedAt, c.LastError, b2i(c.Enabled), c.CreatedAt, c.UpdatedAt,
	)
	return err
}

func scanAdvDOOHVastConfig(scanner interface{ Scan(...any) error }) (*AdvDOOHVastConfig, error) {
	var c AdvDOOHVastConfig
	var en int
	var iabRaw, compRaw, macrosRaw, creativeRaw string
	err := scanner.Scan(&c.ID, &c.WorkspaceID, &c.Name, &c.Slug, &c.VastTagURL, &c.LoopEveryN,
		&c.MaxDurationSec, &c.FloorCPM, &iabRaw, &compRaw, &macrosRaw, &creativeRaw,
		&c.PayloadSHA256, &c.LastFetchedAt, &c.LastError, &en, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	c.Enabled = i2b(en)
	c.BlockedIABCategories = []string{}
	_ = json.Unmarshal([]byte(iabRaw), &c.BlockedIABCategories)
	c.BlockedCompetitors = []string{}
	_ = json.Unmarshal([]byte(compRaw), &c.BlockedCompetitors)
	c.CustomMacros = map[string]string{}
	_ = json.Unmarshal([]byte(macrosRaw), &c.CustomMacros)
	if creativeRaw != "" && creativeRaw != "{}" && creativeRaw != "null" {
		var snap AdvDOOHCreativeSnapshot
		if json.Unmarshal([]byte(creativeRaw), &snap) == nil && (snap.MediaURL != "" || snap.AdTitle != "" || snap.Blocked) {
			c.CachedCreative = &snap
		}
	}
	return &c, nil
}

func (r *Repository) ListAdvDOOHVastConfigs(ctx context.Context, workspaceID string) ([]AdvDOOHVastConfig, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, slug, vast_tag_url, loop_every_n,
		max_duration_sec, floor_cpm, blocked_iab_categories_json, blocked_competitors_json,
		custom_macros_json, cached_creative_json, payload_sha256, last_fetched_at, last_error,
		enabled, created_at, updated_at
		FROM adv_dooh_vast_configs WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvDOOHVastConfig{}
	for rows.Next() {
		item, err := scanAdvDOOHVastConfig(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetAdvDOOHVastConfig(ctx context.Context, workspaceID, id string) (*AdvDOOHVastConfig, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, vast_tag_url, loop_every_n,
		max_duration_sec, floor_cpm, blocked_iab_categories_json, blocked_competitors_json,
		custom_macros_json, cached_creative_json, payload_sha256, last_fetched_at, last_error,
		enabled, created_at, updated_at
		FROM adv_dooh_vast_configs WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	item, err := scanAdvDOOHVastConfig(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) GetAdvDOOHVastConfigBySlug(ctx context.Context, slug string) (*AdvDOOHVastConfig, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, vast_tag_url, loop_every_n,
		max_duration_sec, floor_cpm, blocked_iab_categories_json, blocked_competitors_json,
		custom_macros_json, cached_creative_json, payload_sha256, last_fetched_at, last_error,
		enabled, created_at, updated_at
		FROM adv_dooh_vast_configs WHERE slug = ?`, slug)
	item, err := scanAdvDOOHVastConfig(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) UpdateAdvDOOHVastConfig(ctx context.Context, c *AdvDOOHVastConfig) error {
	c.UpdatedAt = opsNowUTC()
	res, err := r.db.Exec(ctx, `UPDATE adv_dooh_vast_configs SET
		name=?, vast_tag_url=?, loop_every_n=?, max_duration_sec=?, floor_cpm=?,
		blocked_iab_categories_json=?, blocked_competitors_json=?, custom_macros_json=?,
		cached_creative_json=?, payload_sha256=?, last_fetched_at=?, last_error=?, enabled=?, updated_at=?
		WHERE workspace_id=? AND id=?`,
		c.Name, c.VastTagURL, c.LoopEveryN, c.MaxDurationSec, c.FloorCPM,
		mustJSON(c.BlockedIABCategories, "[]"), mustJSON(c.BlockedCompetitors, "[]"),
		mustJSON(c.CustomMacros, "{}"), mustJSON(c.CachedCreative, "{}"), c.PayloadSHA256,
		c.LastFetchedAt, c.LastError, b2i(c.Enabled), c.UpdatedAt, c.WorkspaceID, c.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteAdvDOOHVastConfig(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM adv_dooh_vast_configs WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) InsertAdvDOOHImpression(ctx context.Context, imp *AdvDOOHImpression) error {
	if imp.ID == "" {
		imp.ID = uuid.NewString()
	}
	if imp.CreatedAt == "" {
		imp.CreatedAt = opsNowUTC()
	}
	_, err := r.db.Exec(ctx, `INSERT INTO adv_dooh_impressions
		(id, workspace_id, config_id, creative_id, ad_title, iab_category, device_id,
		 duration_sec, cpm_value, vast_beacon_fired, pop_verified, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		imp.ID, imp.WorkspaceID, imp.ConfigID, imp.CreativeID, imp.AdTitle, imp.IABCategory,
		imp.DeviceID, imp.DurationSec, imp.CPMValue, b2i(imp.VastBeaconFired), b2i(imp.PoPVerified),
		imp.CreatedAt,
	)
	return err
}

func (r *Repository) ListAdvDOOHImpressions(ctx context.Context, workspaceID, configID string, limit int) ([]AdvDOOHImpression, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, config_id, creative_id, ad_title, iab_category,
		device_id, duration_sec, cpm_value, vast_beacon_fired, pop_verified, created_at
		FROM adv_dooh_impressions WHERE workspace_id = ? AND config_id = ? ORDER BY created_at DESC LIMIT ?`,
		workspaceID, configID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvDOOHImpression{}
	for rows.Next() {
		var imp AdvDOOHImpression
		var beacon, pop int
		if err := rows.Scan(&imp.ID, &imp.WorkspaceID, &imp.ConfigID, &imp.CreativeID, &imp.AdTitle,
			&imp.IABCategory, &imp.DeviceID, &imp.DurationSec, &imp.CPMValue, &beacon, &pop, &imp.CreatedAt); err != nil {
			return nil, err
		}
		imp.VastBeaconFired = i2b(beacon)
		imp.PoPVerified = i2b(pop)
		out = append(out, imp)
	}
	return out, rows.Err()
}

// =====================================================================
// Plugin 16: smart-hours-duty (Dynamic Hours & Pharmacy/Medical Duty)
// =====================================================================

type AdvHoursDaySlot struct {
	Open   string `json:"open"`   // e.g. "08:30"
	Close  string `json:"close"`  // e.g. "19:30"
	Closed bool   `json:"closed"` // true when closed all day
}

type AdvHoursDutyConfig struct {
	ID                string                     `json:"id"`
	WorkspaceID       string                     `json:"workspace_id"`
	Name              string                     `json:"name"`
	Slug              string                     `json:"slug"`
	CountryCode       string                     `json:"country_code"`
	Timezone          string                     `json:"timezone"`
	WeeklyHours       map[string]AdvHoursDaySlot `json:"weekly_hours"` // mon..sun
	Holidays          []string                   `json:"holidays"`     // YYYY-MM-DD
	Closures          []string                   `json:"closures"`     // YYYY-MM-DD
	OpenPlaylistID    string                     `json:"open_playlist_id"`
	ClosedPlaylistID  string                     `json:"closed_playlist_id"`
	FallbackVenueName string                     `json:"fallback_venue_name"`
	FallbackAddress   string                     `json:"fallback_address"`
	FallbackLat       float64                    `json:"fallback_lat"`
	FallbackLon       float64                    `json:"fallback_lon"`
	DutyRosterURL     string                     `json:"duty_roster_url"`
	ClosedHeadline    string                     `json:"closed_headline"`
	PayloadSHA256     string                     `json:"payload_sha256"`
	CreatedAt         string                     `json:"created_at"`
	UpdatedAt         string                     `json:"updated_at"`
}

type AdvHoursDutyRosterEntry struct {
	ID          string  `json:"id"`
	WorkspaceID string  `json:"workspace_id"`
	ConfigID    string  `json:"config_id"`
	DutyDate    string  `json:"duty_date"` // YYYY-MM-DD
	VenueName   string  `json:"venue_name"`
	Address     string  `json:"address"`
	Phone       string  `json:"phone"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	OpenHours   string  `json:"open_hours"`
	CreatedAt   string  `json:"created_at"`
}

func (r *Repository) CreateAdvHoursDutyConfig(ctx context.Context, c *AdvHoursDutyConfig) error {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	c.Slug = sanitizeSlug(c.Slug, "hours")
	if c.CountryCode == "" {
		c.CountryCode = "IT"
	}
	if c.Timezone == "" {
		c.Timezone = "Europe/Rome"
	}
	if len(c.WeeklyHours) == 0 {
		c.WeeklyHours = map[string]AdvHoursDaySlot{
			"mon": {Open: "08:30", Close: "19:30"},
			"tue": {Open: "08:30", Close: "19:30"},
			"wed": {Open: "08:30", Close: "19:30"},
			"thu": {Open: "08:30", Close: "19:30"},
			"fri": {Open: "08:30", Close: "19:30"},
			"sat": {Open: "09:00", Close: "13:00"},
			"sun": {Closed: true},
		}
	}
	now := opsNowUTC()
	c.CreatedAt = now
	c.UpdatedAt = now
	_, err := r.db.Exec(ctx, `INSERT INTO adv_hours_duty_configs
		(id, workspace_id, name, slug, country_code, timezone, weekly_hours_json, holidays_json,
		 closures_json, open_playlist_id, closed_playlist_id, fallback_venue_name, fallback_address,
		 fallback_lat, fallback_lon, duty_roster_url, closed_headline, payload_sha256, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.WorkspaceID, c.Name, c.Slug, c.CountryCode, c.Timezone,
		mustJSON(c.WeeklyHours, "{}"), mustJSON(c.Holidays, "[]"), mustJSON(c.Closures, "[]"),
		c.OpenPlaylistID, c.ClosedPlaylistID, c.FallbackVenueName, c.FallbackAddress,
		c.FallbackLat, c.FallbackLon, c.DutyRosterURL, c.ClosedHeadline, c.PayloadSHA256,
		c.CreatedAt, c.UpdatedAt,
	)
	return err
}

func scanAdvHoursDutyConfig(scanner interface{ Scan(...any) error }) (*AdvHoursDutyConfig, error) {
	var c AdvHoursDutyConfig
	var whRaw, holRaw, cloRaw string
	err := scanner.Scan(&c.ID, &c.WorkspaceID, &c.Name, &c.Slug, &c.CountryCode, &c.Timezone,
		&whRaw, &holRaw, &cloRaw, &c.OpenPlaylistID, &c.ClosedPlaylistID, &c.FallbackVenueName,
		&c.FallbackAddress, &c.FallbackLat, &c.FallbackLon, &c.DutyRosterURL, &c.ClosedHeadline,
		&c.PayloadSHA256, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	c.WeeklyHours = map[string]AdvHoursDaySlot{}
	_ = json.Unmarshal([]byte(whRaw), &c.WeeklyHours)
	c.Holidays = []string{}
	_ = json.Unmarshal([]byte(holRaw), &c.Holidays)
	c.Closures = []string{}
	_ = json.Unmarshal([]byte(cloRaw), &c.Closures)
	return &c, nil
}

func (r *Repository) ListAdvHoursDutyConfigs(ctx context.Context, workspaceID string) ([]AdvHoursDutyConfig, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, name, slug, country_code, timezone,
		weekly_hours_json, holidays_json, closures_json, open_playlist_id, closed_playlist_id,
		fallback_venue_name, fallback_address, fallback_lat, fallback_lon, duty_roster_url,
		closed_headline, payload_sha256, created_at, updated_at
		FROM adv_hours_duty_configs WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvHoursDutyConfig{}
	for rows.Next() {
		item, err := scanAdvHoursDutyConfig(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (r *Repository) GetAdvHoursDutyConfig(ctx context.Context, workspaceID, id string) (*AdvHoursDutyConfig, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, country_code, timezone,
		weekly_hours_json, holidays_json, closures_json, open_playlist_id, closed_playlist_id,
		fallback_venue_name, fallback_address, fallback_lat, fallback_lon, duty_roster_url,
		closed_headline, payload_sha256, created_at, updated_at
		FROM adv_hours_duty_configs WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	item, err := scanAdvHoursDutyConfig(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) GetAdvHoursDutyConfigBySlug(ctx context.Context, slug string) (*AdvHoursDutyConfig, error) {
	row := r.db.QueryRow(ctx, `SELECT id, workspace_id, name, slug, country_code, timezone,
		weekly_hours_json, holidays_json, closures_json, open_playlist_id, closed_playlist_id,
		fallback_venue_name, fallback_address, fallback_lat, fallback_lon, duty_roster_url,
		closed_headline, payload_sha256, created_at, updated_at
		FROM adv_hours_duty_configs WHERE slug = ?`, slug)
	item, err := scanAdvHoursDutyConfig(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return item, err
}

func (r *Repository) UpdateAdvHoursDutyConfig(ctx context.Context, c *AdvHoursDutyConfig) error {
	c.UpdatedAt = opsNowUTC()
	res, err := r.db.Exec(ctx, `UPDATE adv_hours_duty_configs SET
		name=?, country_code=?, timezone=?, weekly_hours_json=?, holidays_json=?, closures_json=?,
		open_playlist_id=?, closed_playlist_id=?, fallback_venue_name=?, fallback_address=?,
		fallback_lat=?, fallback_lon=?, duty_roster_url=?, closed_headline=?, payload_sha256=?, updated_at=?
		WHERE workspace_id=? AND id=?`,
		c.Name, c.CountryCode, c.Timezone, mustJSON(c.WeeklyHours, "{}"), mustJSON(c.Holidays, "[]"),
		mustJSON(c.Closures, "[]"), c.OpenPlaylistID, c.ClosedPlaylistID, c.FallbackVenueName,
		c.FallbackAddress, c.FallbackLat, c.FallbackLon, c.DutyRosterURL, c.ClosedHeadline,
		c.PayloadSHA256, c.UpdatedAt, c.WorkspaceID, c.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteAdvHoursDutyConfig(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM adv_hours_duty_configs WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) UpsertAdvHoursDutyRosters(ctx context.Context, workspaceID, configID string, entries []AdvHoursDutyRosterEntry) error {
	now := opsNowUTC()
	for _, e := range entries {
		if e.ID == "" {
			e.ID = uuid.NewString()
		}
		if e.OpenHours == "" {
			e.OpenHours = "00:00-24:00"
		}
		_, err := r.db.Exec(ctx, `INSERT INTO adv_hours_duty_rosters
			(id, workspace_id, config_id, duty_date, venue_name, address, phone, latitude, longitude, open_hours, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (config_id, duty_date) DO UPDATE SET
			venue_name=excluded.venue_name, address=excluded.address, phone=excluded.phone,
			latitude=excluded.latitude, longitude=excluded.longitude, open_hours=excluded.open_hours`,
			e.ID, workspaceID, configID, strings.TrimSpace(e.DutyDate), e.VenueName, e.Address,
			e.Phone, e.Latitude, e.Longitude, e.OpenHours, now,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) ListAdvHoursDutyRosters(ctx context.Context, configID string) ([]AdvHoursDutyRosterEntry, error) {
	rows, err := r.db.Query(ctx, `SELECT id, workspace_id, config_id, duty_date, venue_name, address, phone,
		latitude, longitude, open_hours, created_at
		FROM adv_hours_duty_rosters WHERE config_id = ? ORDER BY duty_date ASC`, configID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdvHoursDutyRosterEntry{}
	for rows.Next() {
		var e AdvHoursDutyRosterEntry
		if err := rows.Scan(&e.ID, &e.WorkspaceID, &e.ConfigID, &e.DutyDate, &e.VenueName, &e.Address,
			&e.Phone, &e.Latitude, &e.Longitude, &e.OpenHours, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *Repository) GetAdvHoursDutyForDate(ctx context.Context, configID, dateStr string) (*AdvHoursDutyRosterEntry, error) {
	var e AdvHoursDutyRosterEntry
	err := r.db.QueryRow(ctx, `SELECT id, workspace_id, config_id, duty_date, venue_name, address, phone,
		latitude, longitude, open_hours, created_at
		FROM adv_hours_duty_rosters WHERE config_id = ? AND duty_date = ?`, configID, dateStr).
		Scan(&e.ID, &e.WorkspaceID, &e.ConfigID, &e.DutyDate, &e.VenueName, &e.Address,
			&e.Phone, &e.Latitude, &e.Longitude, &e.OpenHours, &e.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}
