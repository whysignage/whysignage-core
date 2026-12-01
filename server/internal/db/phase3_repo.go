package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/pkg/wayfinder"
	"github.com/whysignage/whysignage-core/server/internal/triggers"
)

type WayfinderBuildingRecord struct {
	ID            string             `json:"id"`
	WorkspaceID   string             `json:"workspace_id"`
	Name          string             `json:"name"`
	DefaultLocale string             `json:"default_locale"`
	Graph         wayfinder.Building `json:"graph"`
	CreatedAt     string             `json:"created_at"`
	UpdatedAt     string             `json:"updated_at"`
}

type TriggerRule struct {
	ID              string   `json:"id"`
	WorkspaceID     string   `json:"workspace_id"`
	Name            string   `json:"name"`
	SourceType      string   `json:"source_type"`
	HMACSecret      string   `json:"hmac_secret"`
	ZoneID          string   `json:"zone_id"`
	TargetDeviceIDs []string `json:"target_device_ids"`
	TargetTagExpr   string   `json:"target_tag_expr,omitempty"`
	MediaID         string   `json:"media_id"`
	MediaType       string   `json:"media_type"`
	URL             string   `json:"url"`
	ConditionExpr   string   `json:"condition_expr,omitempty"`
	DurationSec     int      `json:"duration_sec"`
	Priority        int      `json:"priority"`
	Enabled         bool     `json:"enabled"`
	CreatedAt       string   `json:"created_at"`
}

type CAPAlertRecord struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Identifier  string `json:"identifier"`
	Sender      string `json:"sender"`
	Sent        string `json:"sent"`
	Status      string `json:"status"`
	MsgType     string `json:"msg_type"`
	Scope       string `json:"scope"`
	Severity    string `json:"severity"`
	Urgency     string `json:"urgency"`
	Certainty   string `json:"certainty"`
	Headline    string `json:"headline"`
	Description string `json:"description"`
	Instruction string `json:"instruction"`
	Active      bool   `json:"active"`
	RawXML      string `json:"raw_xml,omitempty"`
	CreatedAt   string `json:"created_at"`
}

type IntegrationRecord struct {
	ID         string         `json:"id"`
	WorkspaceID string        `json:"workspace_id"`
	Kind       string         `json:"kind"`
	Name       string         `json:"name"`
	BaseURL    string         `json:"base_url"`
	Config     map[string]any `json:"config"`
	Enabled    bool           `json:"enabled"`
	LastSyncAt string         `json:"last_sync_at"`
	LastStatus string         `json:"last_status"`
	LastError  string         `json:"last_error"`
	CreatedAt  string         `json:"created_at"`
}

type MetricsSnapshot struct {
	DevicesTotal        int `json:"devices_total"`
	DevicesOnline       int `json:"devices_online"`
	MediaAssetsTotal    int `json:"media_assets_total"`
	ActiveOverrides     int `json:"active_overrides"`
	ActiveCAPAlerts     int `json:"active_cap_alerts"`
	InstalledPlugins    int `json:"installed_plugins"`
	ProofOfPlayTotal    int `json:"proof_of_play_total"`
	WayfinderBuildings  int `json:"wayfinder_buildings"`
	IntegrationsEnabled int `json:"integrations_enabled"`
}

// Wayfinder Buildings CRUD
func (r *Repository) SaveWayfinderBuilding(ctx context.Context, rec *WayfinderBuildingRecord) error {
	now := nowRFC3339()
	if rec.ID == "" {
		if rec.Graph.ID != "" {
			rec.ID = rec.Graph.ID
		} else {
			rec.ID = "bldg-" + uuid.NewString()[:8]
		}
	}
	rec.Graph.ID = rec.ID
	if rec.Name != "" {
		rec.Graph.Name = rec.Name
	} else {
		rec.Name = rec.Graph.Name
	}
	if rec.DefaultLocale == "" {
		rec.DefaultLocale = rec.Graph.DefaultLocale
	}
	if rec.DefaultLocale == "" {
		rec.DefaultLocale = "it"
	}
	rec.Graph.DefaultLocale = rec.DefaultLocale
	rec.Graph.UpdatedAtUTC = now
	graphRaw, err := json.Marshal(rec.Graph)
	if err != nil {
		return err
	}

	var exists int
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1) FROM wayfinder_buildings WHERE id = ?`, rec.ID).Scan(&exists)
	if exists == 0 {
		rec.CreatedAt = now
		rec.UpdatedAt = now
		_, err = r.db.Exec(ctx, `
			INSERT INTO wayfinder_buildings (id, workspace_id, name, default_locale, graph_json, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			rec.ID, rec.WorkspaceID, rec.Name, rec.DefaultLocale, string(graphRaw), rec.CreatedAt, rec.UpdatedAt)
		return err
	}
	rec.UpdatedAt = now
	_, err = r.db.Exec(ctx, `
		UPDATE wayfinder_buildings SET name = ?, default_locale = ?, graph_json = ?, updated_at = ?
		WHERE id = ?`,
		rec.Name, rec.DefaultLocale, string(graphRaw), rec.UpdatedAt, rec.ID)
	return err
}

func (r *Repository) ListWayfinderBuildings(ctx context.Context, workspaceID string) ([]WayfinderBuildingRecord, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, name, default_locale, graph_json, created_at, updated_at
		FROM wayfinder_buildings WHERE workspace_id = ? ORDER BY updated_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WayfinderBuildingRecord
	for rows.Next() {
		var rec WayfinderBuildingRecord
		var raw string
		if err := rows.Scan(&rec.ID, &rec.WorkspaceID, &rec.Name, &rec.DefaultLocale, &raw, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(raw), &rec.Graph)
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repository) GetWayfinderBuilding(ctx context.Context, id string) (*WayfinderBuildingRecord, error) {
	var rec WayfinderBuildingRecord
	var raw string
	err := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, default_locale, graph_json, created_at, updated_at
		FROM wayfinder_buildings WHERE id = ?`, id).
		Scan(&rec.ID, &rec.WorkspaceID, &rec.Name, &rec.DefaultLocale, &raw, &rec.CreatedAt, &rec.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(raw), &rec.Graph)
	return &rec, nil
}

func (r *Repository) DeleteWayfinderBuilding(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM wayfinder_buildings WHERE id = ?`, id)
	return err
}

// Triggers & Replay Nonces
func (r *Repository) SaveTriggerRule(ctx context.Context, tr *TriggerRule) error {
	if tr.ID == "" {
		tr.ID = "trg-" + uuid.NewString()[:8]
	}
	if tr.SourceType == "" {
		tr.SourceType = "webhook"
	}
	if tr.ZoneID == "" {
		tr.ZoneID = "main"
	}
	if tr.MediaType == "" {
		tr.MediaType = "web"
	}
	if tr.DurationSec <= 0 {
		tr.DurationSec = 30
	}
	if tr.Priority <= 0 {
		tr.Priority = 2
	}
	if tr.HMACSecret == "" {
		tr.HMACSecret = uuid.NewString()
	}
	tr.CreatedAt = nowRFC3339()
	targetsRaw, _ := json.Marshal(tr.TargetDeviceIDs)
	_, err := r.db.Exec(ctx, `
		INSERT INTO trigger_rules (id, workspace_id, name, source_type, hmac_secret, zone_id, target_device_ids_json, target_tag_expr, media_id, media_type, url, condition_expr, duration_sec, priority, enabled, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tr.ID, tr.WorkspaceID, tr.Name, tr.SourceType, tr.HMACSecret, tr.ZoneID, string(targetsRaw), tr.TargetTagExpr, tr.MediaID, tr.MediaType, tr.URL, tr.ConditionExpr, tr.DurationSec, tr.Priority, tr.Enabled, tr.CreatedAt)
	return err
}

func (r *Repository) ListTriggerRules(ctx context.Context, workspaceID string) ([]TriggerRule, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, name, source_type, hmac_secret, zone_id, target_device_ids_json, COALESCE(target_tag_expr, ''), media_id, media_type, url, condition_expr, duration_sec, priority, enabled, created_at
		FROM trigger_rules WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TriggerRule
	for rows.Next() {
		var tr TriggerRule
		var targetsRaw string
		enabled := flexBool{defaultVal: true}
		if err := rows.Scan(&tr.ID, &tr.WorkspaceID, &tr.Name, &tr.SourceType, &tr.HMACSecret, &tr.ZoneID, &targetsRaw, &tr.TargetTagExpr, &tr.MediaID, &tr.MediaType, &tr.URL, &tr.ConditionExpr, &tr.DurationSec, &tr.Priority, &enabled, &tr.CreatedAt); err != nil {
			return nil, err
		}
		tr.Enabled = enabled.val
		_ = json.Unmarshal([]byte(targetsRaw), &tr.TargetDeviceIDs)
		out = append(out, tr)
	}
	return out, rows.Err()
}

func (r *Repository) GetTriggerRule(ctx context.Context, id string) (*TriggerRule, error) {
	var tr TriggerRule
	var targetsRaw string
	enabled := flexBool{defaultVal: true}
	err := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, source_type, hmac_secret, zone_id, target_device_ids_json, COALESCE(target_tag_expr, ''), media_id, media_type, url, condition_expr, duration_sec, priority, enabled, created_at
		FROM trigger_rules WHERE id = ?`, id).
		Scan(&tr.ID, &tr.WorkspaceID, &tr.Name, &tr.SourceType, &tr.HMACSecret, &tr.ZoneID, &targetsRaw, &tr.TargetTagExpr, &tr.MediaID, &tr.MediaType, &tr.URL, &tr.ConditionExpr, &tr.DurationSec, &tr.Priority, &enabled, &tr.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	tr.Enabled = enabled.val
	_ = json.Unmarshal([]byte(targetsRaw), &tr.TargetDeviceIDs)
	return &tr, nil
}

func (r *Repository) UpdateTriggerRuleEnabled(ctx context.Context, id string, enabled bool) error {
	_, err := r.db.Exec(ctx, `UPDATE trigger_rules SET enabled = ? WHERE id = ?`, enabled, id)
	return err
}

func (r *Repository) DeleteTriggerRule(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM trigger_rules WHERE id = ?`, id)
	return err
}

// ConsumeReplayNonce inserts nonce atomically; returns false if nonce was already used.
func (r *Repository) ConsumeReplayNonce(ctx context.Context, nonce string, ttl time.Duration) (bool, error) {
	now := time.Now().UTC()
	_, _ = r.db.Exec(ctx, `DELETE FROM trigger_replay_nonces WHERE expires_at_unix < ?`, now.Unix())
	var count int
	if err := r.db.QueryRow(ctx, `SELECT COUNT(1) FROM trigger_replay_nonces WHERE nonce = ?`, nonce).Scan(&count); err != nil {
		return false, err
	}
	if count > 0 {
		return false, nil
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO trigger_replay_nonces (nonce, expires_at_unix, created_at) VALUES (?, ?, ?)`,
		nonce, now.Add(ttl).Unix(), now.Format(time.RFC3339))
	if err != nil {
		// Unique violation from concurrent caller means replay
		return false, nil
	}
	return true, nil
}

// CAP 1.2 Alerts
func (r *Repository) SaveCAPAlert(ctx context.Context, workspaceID string, a *triggers.CAPAlert, rawXML string) (*CAPAlertRecord, error) {
	rec := &CAPAlertRecord{
		ID:          "cap-" + uuid.NewString()[:8],
		WorkspaceID: workspaceID,
		Identifier:  a.Identifier,
		Sender:      a.Sender,
		Sent:        a.Sent,
		Status:      a.Status,
		MsgType:     a.MsgType,
		Scope:       a.Scope,
		Severity:    a.Severity,
		Urgency:     a.Urgency,
		Certainty:   a.Certainty,
		Headline:    a.Headline,
		Description: a.Description,
		Instruction: a.Instruction,
		Active:      a.IsEmergency(),
		RawXML:      rawXML,
		CreatedAt:   nowRFC3339(),
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO cap_alerts (id, workspace_id, identifier, sender, sent, status, msg_type, scope, severity, urgency, certainty, headline, description, instruction, active, raw_xml, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.ID, rec.WorkspaceID, rec.Identifier, rec.Sender, rec.Sent, rec.Status, rec.MsgType, rec.Scope, rec.Severity, rec.Urgency, rec.Certainty, rec.Headline, rec.Description, rec.Instruction, rec.Active, rec.RawXML, rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return rec, nil
}

func (r *Repository) ListCAPAlerts(ctx context.Context, workspaceID string) ([]CAPAlertRecord, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, identifier, sender, sent, status, msg_type, scope, severity, urgency, certainty, headline, description, instruction, active, created_at
		FROM cap_alerts WHERE workspace_id = ? ORDER BY created_at DESC LIMIT 50`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CAPAlertRecord
	for rows.Next() {
		var rec CAPAlertRecord
		if err := rows.Scan(&rec.ID, &rec.WorkspaceID, &rec.Identifier, &rec.Sender, &rec.Sent, &rec.Status, &rec.MsgType, &rec.Scope, &rec.Severity, &rec.Urgency, &rec.Certainty, &rec.Headline, &rec.Description, &rec.Instruction, &rec.Active, &rec.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repository) DeactivateCAPAndOverrides(ctx context.Context, workspaceID, identifier string) error {
	if identifier != "" {
		_, _ = r.db.Exec(ctx, `UPDATE cap_alerts SET active = ? WHERE workspace_id = ? AND identifier = ?`, false, workspaceID, identifier)
	} else {
		_, _ = r.db.Exec(ctx, `UPDATE cap_alerts SET active = ? WHERE workspace_id = ?`, false, workspaceID)
	}
	_, err := r.db.Exec(ctx, `UPDATE zone_overrides SET enabled = ? WHERE workspace_id = ? AND priority IN (1, 2)`, false, workspaceID)
	return err
}

// Integrations
func (r *Repository) SaveIntegration(ctx context.Context, rec *IntegrationRecord) error {
	if rec.ID == "" {
		rec.ID = "int-" + uuid.NewString()[:8]
	}
	if rec.LastStatus == "" {
		rec.LastStatus = "idle"
	}
	rec.CreatedAt = nowRFC3339()
	cfgRaw, _ := json.Marshal(rec.Config)
	_, err := r.db.Exec(ctx, `
		INSERT INTO integrations (id, workspace_id, kind, name, base_url, config_json, enabled, last_sync_at, last_status, last_error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.ID, rec.WorkspaceID, rec.Kind, rec.Name, rec.BaseURL, string(cfgRaw), rec.Enabled, rec.LastSyncAt, rec.LastStatus, rec.LastError, rec.CreatedAt)
	return err
}

func (r *Repository) ListIntegrations(ctx context.Context, workspaceID string) ([]IntegrationRecord, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, kind, name, base_url, config_json, enabled, last_sync_at, last_status, last_error, created_at
		FROM integrations WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IntegrationRecord
	for rows.Next() {
		var rec IntegrationRecord
		var cfgRaw string
		if err := rows.Scan(&rec.ID, &rec.WorkspaceID, &rec.Kind, &rec.Name, &rec.BaseURL, &cfgRaw, &rec.Enabled, &rec.LastSyncAt, &rec.LastStatus, &rec.LastError, &rec.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(cfgRaw), &rec.Config)
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repository) GetIntegration(ctx context.Context, id string) (*IntegrationRecord, error) {
	var rec IntegrationRecord
	var cfgRaw string
	err := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, kind, name, base_url, config_json, enabled, last_sync_at, last_status, last_error, created_at
		FROM integrations WHERE id = ?`, id).
		Scan(&rec.ID, &rec.WorkspaceID, &rec.Kind, &rec.Name, &rec.BaseURL, &cfgRaw, &rec.Enabled, &rec.LastSyncAt, &rec.LastStatus, &rec.LastError, &rec.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(cfgRaw), &rec.Config)
	return &rec, nil
}

func (r *Repository) UpdateIntegrationSyncStatus(ctx context.Context, id, status, lastErr string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE integrations SET last_sync_at = ?, last_status = ?, last_error = ? WHERE id = ?`,
		nowRFC3339(), status, lastErr, id)
	return err
}

func (r *Repository) DeleteIntegration(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM integrations WHERE id = ?`, id)
	return err
}

// Bandwidth Policy & Device Power Schedule
func (r *Repository) GetBandwidthPolicy(ctx context.Context, workspaceID string) (storage.DownloadWindowPolicy, error) {
	var pol storage.DownloadWindowPolicy
	err := r.db.QueryRow(ctx, `
		SELECT window_start_hhmm, window_end_hhmm, COALESCE(NULLIF(time_mode, ''), 'utc'), max_bytes_per_sec, bypass_for_emergency, pause_outside_window
		FROM bandwidth_policies WHERE workspace_id = ?`, workspaceID).
		Scan(&pol.WindowStartHHMM, &pol.WindowEndHHMM, &pol.TimeMode, &pol.MaxBytesPerSec, &pol.BypassForEmergency, &pol.PauseOutsideWindow)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.DownloadWindowPolicy{TimeMode: "utc", BypassForEmergency: true}, nil
	}
	return pol, err
}

func (r *Repository) SaveBandwidthPolicy(ctx context.Context, workspaceID string, pol storage.DownloadWindowPolicy) error {
	now := nowRFC3339()
	pol.TimeMode = protocol.NormalizeTimeMode(pol.TimeMode)
	var exists int
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1) FROM bandwidth_policies WHERE workspace_id = ?`, workspaceID).Scan(&exists)
	if exists == 0 {
		_, err := r.db.Exec(ctx, `
			INSERT INTO bandwidth_policies (workspace_id, window_start_hhmm, window_end_hhmm, time_mode, max_bytes_per_sec, bypass_for_emergency, pause_outside_window, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			workspaceID, pol.WindowStartHHMM, pol.WindowEndHHMM, pol.TimeMode, pol.MaxBytesPerSec, pol.BypassForEmergency, pol.PauseOutsideWindow, now)
		return err
	}
	_, err := r.db.Exec(ctx, `
		UPDATE bandwidth_policies
		SET window_start_hhmm = ?, window_end_hhmm = ?, time_mode = ?, max_bytes_per_sec = ?, bypass_for_emergency = ?, pause_outside_window = ?, updated_at = ?
		WHERE workspace_id = ?`,
		pol.WindowStartHHMM, pol.WindowEndHHMM, pol.TimeMode, pol.MaxBytesPerSec, pol.BypassForEmergency, pol.PauseOutsideWindow, now, workspaceID)
	return err
}

func (r *Repository) GetDevicePowerSchedule(ctx context.Context, deviceID string) (json.RawMessage, error) {
	var raw string
	err := r.db.QueryRow(ctx, `SELECT COALESCE(NULLIF(power_schedule_json, ''), '{}') FROM devices WHERE id = ?`, deviceID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

func (r *Repository) SaveDevicePowerSchedule(ctx context.Context, deviceID string, schedule json.RawMessage) error {
	_, err := r.db.Exec(ctx, `UPDATE devices SET power_schedule_json = ? WHERE id = ?`, string(schedule), deviceID)
	return err
}

// GetMetricsSnapshot returns counts for Prometheus /metrics exposition.
func (r *Repository) GetMetricsSnapshot(ctx context.Context) (MetricsSnapshot, error) {
	var m MetricsSnapshot
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1) FROM devices`).Scan(&m.DevicesTotal)
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1) FROM devices WHERE status = 'online'`).Scan(&m.DevicesOnline)
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1) FROM media_assets`).Scan(&m.MediaAssetsTotal)
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1) FROM zone_overrides WHERE enabled = ?`, true).Scan(&m.ActiveOverrides)
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1) FROM cap_alerts WHERE active = ?`, true).Scan(&m.ActiveCAPAlerts)
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1) FROM installed_plugins WHERE enabled = ?`, true).Scan(&m.InstalledPlugins)
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1) FROM proof_of_play`).Scan(&m.ProofOfPlayTotal)
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1) FROM wayfinder_buildings`).Scan(&m.WayfinderBuildings)
	_ = r.db.QueryRow(ctx, `SELECT COUNT(1) FROM integrations WHERE enabled = ?`, true).Scan(&m.IntegrationsEnabled)
	return m, nil
}
