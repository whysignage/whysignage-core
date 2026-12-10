package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
)

// UpdatePolicy defines when updates (OTA binaries and/or plugins) may be applied
// for a workspace, a device group/location, or an individual device.
type UpdatePolicy struct {
	ID                  string `json:"id"`
	WorkspaceID         string `json:"workspace_id"`
	ScopeType           string `json:"scope_type"` // workspace | group | device
	ScopeID             string `json:"scope_id"`
	Mode                string `json:"mode"` // smart_off_hours | custom_window | manual | immediate
	UseOffDutySchedules bool   `json:"use_off_duty_schedules"`
	DaysOfWeek          []int  `json:"days_of_week"`
	WindowStartHHMM     string `json:"window_start_hhmm"`
	WindowEndHHMM       string `json:"window_end_hhmm"`
	Timezone            string `json:"timezone"`
	ScheduledAtUTC      string `json:"scheduled_at_utc,omitempty"`
	AutoUpdatePlugins   bool   `json:"auto_update_plugins"`
	AutoImportOTA       bool   `json:"auto_import_ota"`
	UpdatedAt           string `json:"updated_at"`
}

// OTARollout tracks a staged/progressive rollout across waves of devices with circuit-breaker halting.
type OTARollout struct {
	ID                       string   `json:"id"`
	WorkspaceID              string   `json:"workspace_id"`
	ReleaseID                string   `json:"release_id"`
	Name                     string   `json:"name"`
	TargetGroupIDs           []string `json:"target_group_ids"`
	TargetDeviceIDs          []string `json:"target_device_ids"`
	RespectMaintenanceWindow bool     `json:"respect_maintenance_window"`
	ForceImmediate           bool     `json:"force_immediate"`
	WavesPct                 []int    `json:"waves_pct"`
	CurrentWaveIndex         int      `json:"current_wave_index"`
	SoakMinutes              int      `json:"soak_minutes"`
	MaxFailureCount          int      `json:"max_failure_count"`
	Status                   string   `json:"status"` // scheduled | running | paused | halted | completed | cancelled
	HaltReason               string   `json:"halt_reason,omitempty"`
	ScheduledStartUTC        string   `json:"scheduled_start_utc,omitempty"`
	WaveStartedAtUTC         string   `json:"wave_started_at_utc,omitempty"`
	CompletedAtUTC           string   `json:"completed_at_utc,omitempty"`
	CreatedBy                string   `json:"created_by,omitempty"`
	CreatedAt                string   `json:"created_at"`
	UpdatedAt                string   `json:"updated_at"`
}

// OTADeviceState records per-device staging, application, or rollback telemetry for a release.
type OTADeviceState struct {
	WorkspaceID     string `json:"workspace_id"`
	DeviceID        string `json:"device_id"`
	ReleaseID       string `json:"release_id"`
	RolloutID       string `json:"rollout_id,omitempty"`
	WaveIndex       int    `json:"wave_index"`
	State           string `json:"state"` // pending | staged | applying | applied | rolled_back | failed
	ReportedVersion string `json:"reported_version,omitempty"`
	ErrorMessage    string `json:"error_message,omitempty"`
	UpdatedAt       string `json:"updated_at"`
}

// StagedPluginUpdate tracks an off-hours or progressive wave update for an installed plugin.
type StagedPluginUpdate struct {
	ID                       string   `json:"id"`
	WorkspaceID              string   `json:"workspace_id"`
	PluginID                 string   `json:"plugin_id"`
	PluginName               string   `json:"plugin_name"`
	FromVersion              string   `json:"from_version"`
	TargetVersion            string   `json:"target_version"`
	VerifiedOfficial         bool     `json:"verified_official"`
	ManifestJSON             string   `json:"manifest_json"`
	WASMSHA256               string   `json:"wasm_sha256,omitempty"`
	TargetGroupIDs           []string `json:"target_group_ids"`
	WavesPct                 []int    `json:"waves_pct"`
	CurrentWaveIndex         int      `json:"current_wave_index"`
	SoakMinutes              int      `json:"soak_minutes"`
	RespectMaintenanceWindow bool     `json:"respect_maintenance_window"`
	ScheduledStartUTC        string   `json:"scheduled_start_utc,omitempty"`
	WaveStartedAtUTC         string   `json:"wave_started_at_utc,omitempty"`
	Status                   string   `json:"status"` // staged | running | paused | completed | cancelled
	CreatedAt                string   `json:"created_at"`
	UpdatedAt                string   `json:"updated_at"`
}

// StagedPluginAsset holds a staged file blob for an in-flight plugin update before promotion.
type StagedPluginAsset struct {
	UpdateID    string `json:"update_id"`
	WorkspaceID string `json:"workspace_id"`
	PluginID    string `json:"plugin_id"`
	AssetPath   string `json:"asset_path"`
	SHA256      string `json:"sha256"`
	MimeType    string `json:"mime_type"`
}

// UpstreamReleaseCache stores cached release discovery metadata for public WhySignage repositories.
type UpstreamReleaseCache struct {
	Component      string          `json:"component"` // core | player | web-player | plugin-registry
	LatestVersion  string          `json:"latest_version"`
	ReleaseURL     string          `json:"release_url"`
	PublishedAtUTC string          `json:"published_at_utc"`
	ReleaseNotes   string          `json:"release_notes"`
	MinCoreVersion string          `json:"min_core_version,omitempty"`
	IsUrgent       bool            `json:"is_urgent,omitempty"`
	AssetsJSON     json.RawMessage `json:"assets"`
	CheckedAtUTC   string          `json:"checked_at_utc"`
}

// UpdateAlertConfig stores per-workspace email notification settings for urgent/new software updates.
type UpdateAlertConfig struct {
	WorkspaceID      string `json:"workspace_id"`
	Enabled          bool   `json:"enabled"`
	OnlyUrgent       bool   `json:"only_urgent"`
	NotifyMode       string `json:"notify_mode"` // update_managers | admins | custom | update_managers_and_custom
	NotifyEmails     string `json:"notify_emails"`
	LastNotifiedJSON string `json:"-"`
	UpdatedAt        string `json:"updated_at,omitempty"`
}

func defaultUpdatePolicy(workspaceID string) UpdatePolicy {
	return UpdatePolicy{
		ID:                  "default-" + workspaceID,
		WorkspaceID:         workspaceID,
		ScopeType:           "workspace",
		ScopeID:             workspaceID,
		Mode:                "smart_off_hours",
		UseOffDutySchedules: true,
		DaysOfWeek:          []int{0, 1, 2, 3, 4, 5, 6},
		WindowStartHHMM:     "02:00",
		WindowEndHHMM:       "05:00",
		Timezone:            "Europe/Rome",
		AutoUpdatePlugins:   false,
		AutoImportOTA:       false,
	}
}

func scanUpdatePolicyRow(scanner interface{ Scan(dest ...any) error }) (*UpdatePolicy, error) {
	var p UpdatePolicy
	var daysRaw string
	useOffDuty := flexBool{defaultVal: true}
	autoPlugins := flexBool{defaultVal: false}
	autoImport := flexBool{defaultVal: false}
	if err := scanner.Scan(
		&p.ID, &p.WorkspaceID, &p.ScopeType, &p.ScopeID, &p.Mode,
		&useOffDuty, &daysRaw, &p.WindowStartHHMM, &p.WindowEndHHMM,
		&p.Timezone, &p.ScheduledAtUTC, &autoPlugins, &autoImport, &p.UpdatedAt,
	); err != nil {
		return nil, err
	}
	p.UseOffDutySchedules = useOffDuty.val
	p.AutoUpdatePlugins = autoPlugins.val
	p.AutoImportOTA = autoImport.val
	_ = json.Unmarshal([]byte(daysRaw), &p.DaysOfWeek)
	if len(p.DaysOfWeek) == 0 {
		p.DaysOfWeek = []int{0, 1, 2, 3, 4, 5, 6}
	}
	return &p, nil
}

func (r *Repository) UpsertUpdatePolicy(ctx context.Context, p *UpdatePolicy) error {
	if p == nil {
		return errors.New("nil policy")
	}
	if strings.TrimSpace(p.ScopeType) == "" {
		p.ScopeType = "workspace"
	}
	if strings.TrimSpace(p.ScopeID) == "" {
		p.ScopeID = p.WorkspaceID
	}
	if strings.TrimSpace(p.Mode) == "" {
		p.Mode = "smart_off_hours"
	}
	if strings.TrimSpace(p.Timezone) == "" {
		p.Timezone = "Europe/Rome"
	}
	if len(p.DaysOfWeek) == 0 {
		p.DaysOfWeek = []int{0, 1, 2, 3, 4, 5, 6}
	}
	daysRaw, _ := json.Marshal(p.DaysOfWeek)
	p.UpdatedAt = nowRFC3339()

	var existingID string
	err := r.db.QueryRow(ctx, `
		SELECT id FROM update_policies WHERE workspace_id = ? AND scope_type = ? AND scope_id = ?`,
		p.WorkspaceID, p.ScopeType, p.ScopeID,
	).Scan(&existingID)
	if err == nil && existingID != "" {
		p.ID = existingID
		_, uErr := r.db.Exec(ctx, `
			UPDATE update_policies
			SET mode = ?, use_off_duty_schedules = ?, days_of_week_json = ?,
			    window_start_hhmm = ?, window_end_hhmm = ?, timezone = ?,
			    scheduled_at_utc = ?, auto_update_plugins = ?, auto_import_ota = ?, updated_at = ?
			WHERE id = ?`,
			p.Mode, p.UseOffDutySchedules, string(daysRaw),
			p.WindowStartHHMM, p.WindowEndHHMM, p.Timezone,
			p.ScheduledAtUTC, p.AutoUpdatePlugins, p.AutoImportOTA, p.UpdatedAt,
			p.ID,
		)
		return uErr
	}
	if p.ID == "" {
		p.ID = "upol-" + uuid.NewString()[:8]
	}
	_, err = r.db.Exec(ctx, `
		INSERT INTO update_policies (
			id, workspace_id, scope_type, scope_id, mode, use_off_duty_schedules,
			days_of_week_json, window_start_hhmm, window_end_hhmm, timezone,
			scheduled_at_utc, auto_update_plugins, auto_import_ota, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.WorkspaceID, p.ScopeType, p.ScopeID, p.Mode, p.UseOffDutySchedules,
		string(daysRaw), p.WindowStartHHMM, p.WindowEndHHMM, p.Timezone,
		p.ScheduledAtUTC, p.AutoUpdatePlugins, p.AutoImportOTA, p.UpdatedAt,
	)
	return err
}

func (r *Repository) ListUpdatePolicies(ctx context.Context, workspaceID string) ([]UpdatePolicy, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, scope_type, scope_id, mode, use_off_duty_schedules,
		       days_of_week_json, window_start_hhmm, window_end_hhmm, timezone,
		       scheduled_at_utc, auto_update_plugins, auto_import_ota, updated_at
		FROM update_policies
		WHERE workspace_id = ?
		ORDER BY CASE scope_type WHEN 'workspace' THEN 0 WHEN 'group' THEN 1 ELSE 2 END, updated_at DESC`,
		workspaceID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]UpdatePolicy, 0)
	for rows.Next() {
		p, sErr := scanUpdatePolicyRow(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (r *Repository) DeleteUpdatePolicy(ctx context.Context, workspaceID, id string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM update_policies WHERE workspace_id = ? AND id = ? AND scope_type <> 'workspace'`, workspaceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ResolveEffectiveUpdatePolicy returns the highest-precedence policy for a device (device > group > workspace > synthetic default)
// and whether an explicit DB row was configured by an admin.
func (r *Repository) ResolveEffectiveUpdatePolicy(ctx context.Context, workspaceID, groupID, deviceID string) (UpdatePolicy, bool, error) {
	policies, err := r.ListUpdatePolicies(ctx, workspaceID)
	if err != nil {
		return defaultUpdatePolicy(workspaceID), false, err
	}
	var wsPol, grpPol, devPol *UpdatePolicy
	for i := range policies {
		p := &policies[i]
		switch p.ScopeType {
		case "device":
			if deviceID != "" && p.ScopeID == deviceID {
				devPol = p
			}
		case "group":
			if groupID != "" && p.ScopeID == groupID {
				grpPol = p
			}
		case "workspace":
			if p.ScopeID == workspaceID || p.ScopeID == "" {
				wsPol = p
			}
		}
	}
	if devPol != nil {
		return *devPol, true, nil
	}
	if grpPol != nil {
		return *grpPol, true, nil
	}
	if wsPol != nil {
		return *wsPol, true, nil
	}
	return defaultUpdatePolicy(workspaceID), false, nil
}

func scanOTARolloutRow(scanner interface{ Scan(dest ...any) error }) (*OTARollout, error) {
	var r OTARollout
	var grpRaw, devRaw, wavesRaw string
	respectMW := flexBool{defaultVal: true}
	forceImm := flexBool{defaultVal: false}
	if err := scanner.Scan(
		&r.ID, &r.WorkspaceID, &r.ReleaseID, &r.Name,
		&grpRaw, &devRaw, &respectMW, &forceImm,
		&wavesRaw, &r.CurrentWaveIndex, &r.SoakMinutes, &r.MaxFailureCount,
		&r.Status, &r.HaltReason, &r.ScheduledStartUTC, &r.WaveStartedAtUTC,
		&r.CompletedAtUTC, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
	); err != nil {
		return nil, err
	}
	r.RespectMaintenanceWindow = respectMW.val
	r.ForceImmediate = forceImm.val
	_ = json.Unmarshal([]byte(grpRaw), &r.TargetGroupIDs)
	_ = json.Unmarshal([]byte(devRaw), &r.TargetDeviceIDs)
	_ = json.Unmarshal([]byte(wavesRaw), &r.WavesPct)
	if r.TargetGroupIDs == nil {
		r.TargetGroupIDs = []string{}
	}
	if r.TargetDeviceIDs == nil {
		r.TargetDeviceIDs = []string{}
	}
	if len(r.WavesPct) == 0 {
		r.WavesPct = []int{100}
	}
	return &r, nil
}

func (r *Repository) CreateOTARollout(ctx context.Context, ro *OTARollout) error {
	if ro.ID == "" {
		ro.ID = "roll-" + uuid.NewString()[:8]
	}
	if len(ro.WavesPct) == 0 {
		ro.WavesPct = []int{10, 50, 100}
	}
	if ro.TargetGroupIDs == nil {
		ro.TargetGroupIDs = []string{}
	}
	if ro.TargetDeviceIDs == nil {
		ro.TargetDeviceIDs = []string{}
	}
	if ro.Status == "" {
		ro.Status = "running"
	}
	now := nowRFC3339()
	if ro.CreatedAt == "" {
		ro.CreatedAt = now
	}
	ro.UpdatedAt = now
	if ro.WaveStartedAtUTC == "" && ro.Status == "running" {
		ro.WaveStartedAtUTC = now
	}
	grpRaw, _ := json.Marshal(ro.TargetGroupIDs)
	devRaw, _ := json.Marshal(ro.TargetDeviceIDs)
	wavesRaw, _ := json.Marshal(ro.WavesPct)
	_, err := r.db.Exec(ctx, `
		INSERT INTO ota_rollouts (
			id, workspace_id, release_id, name, target_group_ids_json, target_device_ids_json,
			respect_maintenance_window, force_immediate, waves_pct_json, current_wave_index,
			soak_minutes, max_failure_count, status, halt_reason, scheduled_start_utc,
			wave_started_at_utc, completed_at_utc, created_by, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ro.ID, ro.WorkspaceID, ro.ReleaseID, ro.Name, string(grpRaw), string(devRaw),
		ro.RespectMaintenanceWindow, ro.ForceImmediate, string(wavesRaw), ro.CurrentWaveIndex,
		ro.SoakMinutes, ro.MaxFailureCount, ro.Status, ro.HaltReason, ro.ScheduledStartUTC,
		ro.WaveStartedAtUTC, ro.CompletedAtUTC, ro.CreatedBy, ro.CreatedAt, ro.UpdatedAt,
	)
	return err
}

func (r *Repository) UpdateOTARollout(ctx context.Context, ro *OTARollout) error {
	ro.UpdatedAt = nowRFC3339()
	grpRaw, _ := json.Marshal(ro.TargetGroupIDs)
	devRaw, _ := json.Marshal(ro.TargetDeviceIDs)
	wavesRaw, _ := json.Marshal(ro.WavesPct)
	_, err := r.db.Exec(ctx, `
		UPDATE ota_rollouts
		SET name = ?, target_group_ids_json = ?, target_device_ids_json = ?,
		    respect_maintenance_window = ?, force_immediate = ?, waves_pct_json = ?,
		    current_wave_index = ?, soak_minutes = ?, max_failure_count = ?,
		    status = ?, halt_reason = ?, scheduled_start_utc = ?,
		    wave_started_at_utc = ?, completed_at_utc = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		ro.Name, string(grpRaw), string(devRaw),
		ro.RespectMaintenanceWindow, ro.ForceImmediate, string(wavesRaw),
		ro.CurrentWaveIndex, ro.SoakMinutes, ro.MaxFailureCount,
		ro.Status, ro.HaltReason, ro.ScheduledStartUTC,
		ro.WaveStartedAtUTC, ro.CompletedAtUTC, ro.UpdatedAt,
		ro.ID, ro.WorkspaceID,
	)
	return err
}

func (r *Repository) GetOTARollout(ctx context.Context, workspaceID, id string) (*OTARollout, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, release_id, name, target_group_ids_json, target_device_ids_json,
		       respect_maintenance_window, force_immediate, waves_pct_json, current_wave_index,
		       soak_minutes, max_failure_count, status, halt_reason, scheduled_start_utc,
		       wave_started_at_utc, completed_at_utc, created_by, created_at, updated_at
		FROM ota_rollouts WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	ro, err := scanOTARolloutRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return ro, err
}

func (r *Repository) ListOTARollouts(ctx context.Context, workspaceID string) ([]OTARollout, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, release_id, name, target_group_ids_json, target_device_ids_json,
		       respect_maintenance_window, force_immediate, waves_pct_json, current_wave_index,
		       soak_minutes, max_failure_count, status, halt_reason, scheduled_start_utc,
		       wave_started_at_utc, completed_at_utc, created_by, created_at, updated_at
		FROM ota_rollouts WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]OTARollout, 0)
	for rows.Next() {
		ro, sErr := scanOTARolloutRow(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, *ro)
	}
	return out, rows.Err()
}

func (r *Repository) UpsertOTADeviceState(ctx context.Context, st *OTADeviceState) error {
	st.UpdatedAt = nowRFC3339()
	_, err := r.db.Exec(ctx, `
		INSERT INTO ota_device_states (
			workspace_id, device_id, release_id, rollout_id, wave_index, state,
			reported_version, error_message, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(device_id, release_id) DO UPDATE SET
			rollout_id = CASE WHEN excluded.rollout_id <> '' THEN excluded.rollout_id ELSE ota_device_states.rollout_id END,
			wave_index = excluded.wave_index,
			state = excluded.state,
			reported_version = CASE WHEN excluded.reported_version <> '' THEN excluded.reported_version ELSE ota_device_states.reported_version END,
			error_message = excluded.error_message,
			updated_at = excluded.updated_at`,
		st.WorkspaceID, st.DeviceID, st.ReleaseID, st.RolloutID, st.WaveIndex, st.State,
		st.ReportedVersion, st.ErrorMessage, st.UpdatedAt,
	)
	return err
}

func (r *Repository) ListOTADeviceStatesByRollout(ctx context.Context, workspaceID, rolloutID string) ([]OTADeviceState, error) {
	rows, err := r.db.Query(ctx, `
		SELECT workspace_id, device_id, release_id, rollout_id, wave_index, state,
		       reported_version, error_message, updated_at
		FROM ota_device_states WHERE workspace_id = ? AND rollout_id = ? ORDER BY updated_at DESC`,
		workspaceID, rolloutID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]OTADeviceState, 0)
	for rows.Next() {
		var s OTADeviceState
		if err := rows.Scan(&s.WorkspaceID, &s.DeviceID, &s.ReleaseID, &s.RolloutID, &s.WaveIndex, &s.State, &s.ReportedVersion, &s.ErrorMessage, &s.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func scanStagedPluginUpdateRow(scanner interface{ Scan(dest ...any) error }) (*StagedPluginUpdate, error) {
	var u StagedPluginUpdate
	var grpRaw, wavesRaw string
	verOff := flexBool{defaultVal: false}
	respectMW := flexBool{defaultVal: true}
	if err := scanner.Scan(
		&u.ID, &u.WorkspaceID, &u.PluginID, &u.PluginName, &u.FromVersion, &u.TargetVersion,
		&verOff, &u.ManifestJSON, &u.WASMSHA256, &grpRaw, &wavesRaw,
		&u.CurrentWaveIndex, &u.SoakMinutes, &respectMW, &u.ScheduledStartUTC,
		&u.WaveStartedAtUTC, &u.Status, &u.CreatedAt, &u.UpdatedAt,
	); err != nil {
		return nil, err
	}
	u.VerifiedOfficial = verOff.val
	u.RespectMaintenanceWindow = respectMW.val
	_ = json.Unmarshal([]byte(grpRaw), &u.TargetGroupIDs)
	_ = json.Unmarshal([]byte(wavesRaw), &u.WavesPct)
	if u.TargetGroupIDs == nil {
		u.TargetGroupIDs = []string{}
	}
	if len(u.WavesPct) == 0 {
		u.WavesPct = []int{100}
	}
	return &u, nil
}

func (r *Repository) CreateStagedPluginUpdate(ctx context.Context, u *StagedPluginUpdate) error {
	if u.ID == "" {
		u.ID = "plugup-" + uuid.NewString()[:8]
	}
	if u.TargetGroupIDs == nil {
		u.TargetGroupIDs = []string{}
	}
	if len(u.WavesPct) == 0 {
		u.WavesPct = []int{100}
	}
	if u.Status == "" {
		u.Status = "running"
	}
	now := nowRFC3339()
	if u.CreatedAt == "" {
		u.CreatedAt = now
	}
	u.UpdatedAt = now
	if u.WaveStartedAtUTC == "" && u.Status == "running" {
		u.WaveStartedAtUTC = now
	}
	grpRaw, _ := json.Marshal(u.TargetGroupIDs)
	wavesRaw, _ := json.Marshal(u.WavesPct)
	_, err := r.db.Exec(ctx, `
		INSERT INTO staged_plugin_updates (
			id, workspace_id, plugin_id, plugin_name, from_version, target_version,
			verified_official, manifest_json, wasm_sha256, target_group_ids_json, waves_pct_json,
			current_wave_index, soak_minutes, respect_maintenance_window, scheduled_start_utc,
			wave_started_at_utc, status, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.WorkspaceID, u.PluginID, u.PluginName, u.FromVersion, u.TargetVersion,
		u.VerifiedOfficial, u.ManifestJSON, u.WASMSHA256, string(grpRaw), string(wavesRaw),
		u.CurrentWaveIndex, u.SoakMinutes, u.RespectMaintenanceWindow, u.ScheduledStartUTC,
		u.WaveStartedAtUTC, u.Status, u.CreatedAt, u.UpdatedAt,
	)
	return err
}

func (r *Repository) UpdateStagedPluginUpdate(ctx context.Context, u *StagedPluginUpdate) error {
	u.UpdatedAt = nowRFC3339()
	grpRaw, _ := json.Marshal(u.TargetGroupIDs)
	wavesRaw, _ := json.Marshal(u.WavesPct)
	_, err := r.db.Exec(ctx, `
		UPDATE staged_plugin_updates
		SET target_group_ids_json = ?, waves_pct_json = ?, current_wave_index = ?,
		    soak_minutes = ?, respect_maintenance_window = ?, scheduled_start_utc = ?,
		    wave_started_at_utc = ?, status = ?, updated_at = ?
		WHERE id = ? AND workspace_id = ?`,
		string(grpRaw), string(wavesRaw), u.CurrentWaveIndex,
		u.SoakMinutes, u.RespectMaintenanceWindow, u.ScheduledStartUTC,
		u.WaveStartedAtUTC, u.Status, u.UpdatedAt,
		u.ID, u.WorkspaceID,
	)
	return err
}

func (r *Repository) GetStagedPluginUpdate(ctx context.Context, workspaceID, id string) (*StagedPluginUpdate, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, plugin_id, plugin_name, from_version, target_version,
		       verified_official, manifest_json, wasm_sha256, target_group_ids_json, waves_pct_json,
		       current_wave_index, soak_minutes, respect_maintenance_window, scheduled_start_utc,
		       wave_started_at_utc, status, created_at, updated_at
		FROM staged_plugin_updates WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	u, err := scanStagedPluginUpdateRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

func (r *Repository) ListStagedPluginUpdates(ctx context.Context, workspaceID string) ([]StagedPluginUpdate, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, plugin_id, plugin_name, from_version, target_version,
		       verified_official, manifest_json, wasm_sha256, target_group_ids_json, waves_pct_json,
		       current_wave_index, soak_minutes, respect_maintenance_window, scheduled_start_utc,
		       wave_started_at_utc, status, created_at, updated_at
		FROM staged_plugin_updates WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]StagedPluginUpdate, 0)
	for rows.Next() {
		u, sErr := scanStagedPluginUpdateRow(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

func (r *Repository) GetActiveStagedPluginUpdateByPlugin(ctx context.Context, workspaceID, pluginID string) (*StagedPluginUpdate, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, plugin_id, plugin_name, from_version, target_version,
		       verified_official, manifest_json, wasm_sha256, target_group_ids_json, waves_pct_json,
		       current_wave_index, soak_minutes, respect_maintenance_window, scheduled_start_utc,
		       wave_started_at_utc, status, created_at, updated_at
		FROM staged_plugin_updates
		WHERE workspace_id = ? AND plugin_id = ? AND status IN ('staged', 'running')
		ORDER BY created_at DESC LIMIT 1`, workspaceID, pluginID)
	u, err := scanStagedPluginUpdateRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

func (r *Repository) UpsertStagedPluginAsset(ctx context.Context, a *StagedPluginAsset) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO staged_plugin_assets (update_id, workspace_id, plugin_id, asset_path, sha256, mime_type)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(update_id, asset_path) DO UPDATE SET
			sha256 = excluded.sha256,
			mime_type = excluded.mime_type`,
		a.UpdateID, a.WorkspaceID, a.PluginID, a.AssetPath, a.SHA256, a.MimeType,
	)
	return err
}

func (r *Repository) GetStagedPluginAsset(ctx context.Context, updateID, assetPath string) (*StagedPluginAsset, error) {
	var a StagedPluginAsset
	err := r.db.QueryRow(ctx, `
		SELECT update_id, workspace_id, plugin_id, asset_path, sha256, mime_type
		FROM staged_plugin_assets WHERE update_id = ? AND asset_path = ?`, updateID, assetPath,
	).Scan(&a.UpdateID, &a.WorkspaceID, &a.PluginID, &a.AssetPath, &a.SHA256, &a.MimeType)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *Repository) ListStagedPluginAssets(ctx context.Context, updateID string) ([]StagedPluginAsset, error) {
	rows, err := r.db.Query(ctx, `
		SELECT update_id, workspace_id, plugin_id, asset_path, sha256, mime_type
		FROM staged_plugin_assets WHERE update_id = ?`, updateID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]StagedPluginAsset, 0)
	for rows.Next() {
		var a StagedPluginAsset
		if err := rows.Scan(&a.UpdateID, &a.WorkspaceID, &a.PluginID, &a.AssetPath, &a.SHA256, &a.MimeType); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *Repository) DeleteStagedPluginAssets(ctx context.Context, updateID string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM staged_plugin_assets WHERE update_id = ?`, updateID)
	return err
}

func (r *Repository) UpsertUpstreamReleaseCache(ctx context.Context, c *UpstreamReleaseCache) error {
	if len(c.AssetsJSON) == 0 {
		c.AssetsJSON = json.RawMessage(`[]`)
	}
	if c.CheckedAtUTC == "" {
		c.CheckedAtUTC = nowRFC3339()
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO upstream_release_cache (
			component, latest_version, release_url, published_at_utc,
			release_notes, min_core_version, is_urgent, assets_json, checked_at_utc
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(component) DO UPDATE SET
			latest_version = excluded.latest_version,
			release_url = excluded.release_url,
			published_at_utc = excluded.published_at_utc,
			release_notes = excluded.release_notes,
			min_core_version = excluded.min_core_version,
			is_urgent = excluded.is_urgent,
			assets_json = excluded.assets_json,
			checked_at_utc = excluded.checked_at_utc`,
		c.Component, c.LatestVersion, c.ReleaseURL, c.PublishedAtUTC,
		c.ReleaseNotes, c.MinCoreVersion, c.IsUrgent, string(c.AssetsJSON), c.CheckedAtUTC,
	)
	return err
}

func (r *Repository) ListUpstreamReleaseCache(ctx context.Context) ([]UpstreamReleaseCache, error) {
	rows, err := r.db.Query(ctx, `
		SELECT component, latest_version, release_url, published_at_utc,
		       release_notes, COALESCE(min_core_version, ''), is_urgent, assets_json, checked_at_utc
		FROM upstream_release_cache ORDER BY component ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]UpstreamReleaseCache, 0)
	for rows.Next() {
		var c UpstreamReleaseCache
		var assetsRaw string
		var urgentFB flexBool
		if err := rows.Scan(&c.Component, &c.LatestVersion, &c.ReleaseURL, &c.PublishedAtUTC, &c.ReleaseNotes, &c.MinCoreVersion, &urgentFB, &assetsRaw, &c.CheckedAtUTC); err != nil {
			return nil, err
		}
		c.IsUrgent = urgentFB.val
		if strings.TrimSpace(assetsRaw) == "" {
			assetsRaw = "[]"
		}
		c.AssetsJSON = json.RawMessage(assetsRaw)
		out = append(out, c)
	}
	return out, rows.Err()
}

func NormalizeUpdateAlertNotifyMode(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "update_managers":
		return "update_managers", true
	case "admins", "custom", "update_managers_and_custom":
		return strings.ToLower(strings.TrimSpace(raw)), true
	default:
		return "", false
	}
}

func (r *Repository) GetUpdateAlertConfig(ctx context.Context, workspaceID string) (*UpdateAlertConfig, error) {
	row := r.db.QueryRow(ctx, `
		SELECT workspace_id, enabled, only_urgent, COALESCE(notify_mode, 'update_managers'),
		       COALESCE(notify_emails, ''), COALESCE(last_notified_json, '{}'), COALESCE(updated_at, '')
		FROM update_alert_configs WHERE workspace_id = ?`, workspaceID)
	var out UpdateAlertConfig
	enFB := flexBool{defaultVal: true}
	urgFB := flexBool{defaultVal: true}
	err := row.Scan(&out.WorkspaceID, &enFB, &urgFB, &out.NotifyMode, &out.NotifyEmails, &out.LastNotifiedJSON, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return &UpdateAlertConfig{
			WorkspaceID:      workspaceID,
			Enabled:          true,
			OnlyUrgent:       true,
			NotifyMode:       "update_managers",
			NotifyEmails:     "",
			LastNotifiedJSON: "{}",
		}, nil
	}
	if err != nil {
		return nil, err
	}
	out.Enabled = enFB.val
	out.OnlyUrgent = urgFB.val
	if m, ok := NormalizeUpdateAlertNotifyMode(out.NotifyMode); ok {
		out.NotifyMode = m
	} else {
		out.NotifyMode = "update_managers"
	}
	if strings.TrimSpace(out.LastNotifiedJSON) == "" {
		out.LastNotifiedJSON = "{}"
	}
	return &out, nil
}

func (r *Repository) UpsertUpdateAlertConfig(ctx context.Context, cfg *UpdateAlertConfig) error {
	mode, ok := NormalizeUpdateAlertNotifyMode(cfg.NotifyMode)
	if !ok {
		mode = "update_managers"
	}
	cfg.NotifyMode = mode
	cfg.NotifyEmails = strings.TrimSpace(cfg.NotifyEmails)
	if strings.TrimSpace(cfg.LastNotifiedJSON) == "" {
		cfg.LastNotifiedJSON = "{}"
	}
	cfg.UpdatedAt = nowRFC3339()
	_, err := r.db.Exec(ctx, `
		INSERT INTO update_alert_configs (
			workspace_id, enabled, only_urgent, notify_mode, notify_emails, last_notified_json, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(workspace_id) DO UPDATE SET
			enabled = excluded.enabled,
			only_urgent = excluded.only_urgent,
			notify_mode = excluded.notify_mode,
			notify_emails = excluded.notify_emails,
			last_notified_json = excluded.last_notified_json,
			updated_at = excluded.updated_at`,
		cfg.WorkspaceID, cfg.Enabled, cfg.OnlyUrgent, cfg.NotifyMode, cfg.NotifyEmails, cfg.LastNotifiedJSON, cfg.UpdatedAt,
	)
	return err
}
