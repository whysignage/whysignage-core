package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
)

// TranscodeJob tracks server-side FFmpeg or LibreOffice/Gotenberg media normalization.
type TranscodeJob struct {
	ID              string `json:"id"`
	WorkspaceID     string `json:"workspace_id"`
	MediaID         string `json:"media_id"`
	TargetProfile   string `json:"target_profile"`
	Status          string `json:"status"`
	ProgressPct     int    `json:"progress_pct"`
	ErrorLog        string `json:"error_log,omitempty"`
	OutputSHA256    string `json:"output_sha256,omitempty"`
	OutputMime      string `json:"output_mime,omitempty"`
	OutputSizeBytes int64  `json:"output_size_bytes,omitempty"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

// AuthScriptStep defines a headless browser automation step executed during snapshot capture.
type AuthScriptStep struct {
	Action   string `json:"action"` // navigate | fill | click | wait_ms | wait_selector | dismiss_cookies | screenshot | pdf
	Selector string `json:"selector,omitempty"`
	Value    string `json:"value,omitempty"`
	URL      string `json:"url,omitempty"`
	WaitMs   int    `json:"wait_ms,omitempty"`
}

// AuthWebSource represents a server-side authenticated web dashboard (Power BI, Grafana, ERP).
type AuthWebSource struct {
	ID                  string           `json:"id"`
	WorkspaceID         string           `json:"workspace_id"`
	Name                string           `json:"name"`
	TargetURL           string           `json:"target_url"`
	AuthType            string           `json:"auth_type"`
	SecretEnc           string           `json:"-"`
	SessionCookiesEnc   string           `json:"-"`
	HasSecret           bool             `json:"has_secret"`
	RefreshIntervalS    int              `json:"refresh_interval_s"`
	Mode                string           `json:"mode"`
	ViewportWidth       int              `json:"viewport_width"`
	ViewportHeight      int              `json:"viewport_height"`
	ScriptSteps         []AuthScriptStep `json:"script_steps,omitempty"`
	LastSnapshotMediaID string           `json:"last_snapshot_media_id,omitempty"`
	LastSyncAt          string           `json:"last_sync_at,omitempty"`
	LastError           string           `json:"last_error,omitempty"`
	Enabled             bool             `json:"enabled"`
	CreatedAt           string           `json:"created_at"`
	UpdatedAt           string           `json:"updated_at"`
}

// CampaignSoV represents a Share-of-Voice DOOH campaign with guaranteed loop share & competitor separation.
type CampaignSoV struct {
	ID                  string   `json:"id"`
	WorkspaceID         string   `json:"workspace_id"`
	Name                string   `json:"name"`
	AdvertiserID        string   `json:"advertiser_id"`
	AdvertiserName      string   `json:"advertiser_name,omitempty"`
	Category            string   `json:"category,omitempty"`
	SharePercent        int      `json:"share_percent"`
	StartDate           string   `json:"start_date,omitempty"`
	EndDate             string   `json:"end_date,omitempty"`
	TargetTagExpr       string   `json:"target_tag_expr,omitempty"`
	MediaIDs            []string `json:"media_ids"`
	SlotDurationMs      int64    `json:"slot_duration_ms"`
	MaxImpressionsTotal int      `json:"max_impressions_total,omitempty"`
	MaxImpressionsDaily int      `json:"max_impressions_daily,omitempty"`
	CPMRate             float64  `json:"cpm_rate,omitempty"`
	BudgetCap           float64  `json:"budget_cap,omitempty"`
	Enabled             bool     `json:"enabled"`
	CreatedAt           string   `json:"created_at"`
	UpdatedAt           string   `json:"updated_at"`
}

// DOOHBackfillSource configures an external VAST or OpenRTB programmatic DOOH SSP endpoint.
type DOOHBackfillSource struct {
	ID          string  `json:"id"`
	WorkspaceID string  `json:"workspace_id"`
	Name        string  `json:"name"`
	Protocol    string  `json:"protocol"`
	EndpointURL string  `json:"endpoint_url"`
	PublisherID string  `json:"publisher_id,omitempty"`
	MinCPM      float64 `json:"min_cpm"`
	TimeoutMs   int     `json:"timeout_ms"`
	Enabled     bool    `json:"enabled"`
	LastFillAt  string  `json:"last_fill_at,omitempty"`
	LastError   string  `json:"last_error,omitempty"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
}

// --- TranscodeJob ---

const transcodeJobSelectCols = `id, workspace_id, media_id, target_profile, status, progress_pct,
	COALESCE(error_log,''), COALESCE(output_sha256,''), COALESCE(output_mime,''), COALESCE(output_size_bytes,0),
	created_at, updated_at`

func scanTranscodeJob(sc interface{ Scan(...any) error }) (TranscodeJob, error) {
	var j TranscodeJob
	err := sc.Scan(
		&j.ID, &j.WorkspaceID, &j.MediaID, &j.TargetProfile, &j.Status, &j.ProgressPct,
		&j.ErrorLog, &j.OutputSHA256, &j.OutputMime, &j.OutputSizeBytes,
		&j.CreatedAt, &j.UpdatedAt,
	)
	return j, err
}

func (r *Repository) CreateTranscodeJob(ctx context.Context, j *TranscodeJob) error {
	if j.ID == "" {
		j.ID = "tcj-" + uuid.NewString()[:8]
	}
	now := nowRFC3339()
	if j.CreatedAt == "" {
		j.CreatedAt = now
	}
	j.UpdatedAt = now
	if j.Status == "" {
		j.Status = "queued"
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO transcode_jobs (
			id, workspace_id, media_id, target_profile, status, progress_pct,
			error_log, output_sha256, output_mime, output_size_bytes, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, j.WorkspaceID, j.MediaID, j.TargetProfile, j.Status, j.ProgressPct,
		j.ErrorLog, j.OutputSHA256, j.OutputMime, j.OutputSizeBytes, j.CreatedAt, j.UpdatedAt,
	)
	return err
}

func (r *Repository) UpdateTranscodeJob(ctx context.Context, j *TranscodeJob) error {
	j.UpdatedAt = nowRFC3339()
	_, err := r.db.Exec(ctx, `
		UPDATE transcode_jobs
		SET status = ?, progress_pct = ?, error_log = ?, output_sha256 = ?, output_mime = ?, output_size_bytes = ?, updated_at = ?
		WHERE id = ?`,
		j.Status, j.ProgressPct, j.ErrorLog, j.OutputSHA256, j.OutputMime, j.OutputSizeBytes, j.UpdatedAt, j.ID,
	)
	return err
}

func (r *Repository) GetTranscodeJob(ctx context.Context, id string) (*TranscodeJob, error) {
	row := r.db.QueryRow(ctx, `SELECT `+transcodeJobSelectCols+` FROM transcode_jobs WHERE id = ?`, id)
	j, err := scanTranscodeJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &j, nil
}

func (r *Repository) ListTranscodeJobs(ctx context.Context, workspaceID, mediaID string) ([]TranscodeJob, error) {
	q := `SELECT ` + transcodeJobSelectCols + ` FROM transcode_jobs WHERE workspace_id = ?`
	args := []any{workspaceID}
	if strings.TrimSpace(mediaID) != "" {
		q += ` AND media_id = ?`
		args = append(args, strings.TrimSpace(mediaID))
	}
	q += ` ORDER BY created_at DESC`
	rows, err := r.db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TranscodeJob{}
	for rows.Next() {
		item, err := scanTranscodeJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) ClaimTranscodeJob(ctx context.Context, id string) (bool, error) {
	now := nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE transcode_jobs
		SET status = 'running', progress_pct = 5, error_log = '', updated_at = ?
		WHERE id = ? AND status = 'queued'`,
		now, id,
	)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (r *Repository) ResetStaleRunningTranscodeJobs(ctx context.Context) (int64, error) {
	now := nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE transcode_jobs
		SET status = 'queued', progress_pct = 0, updated_at = ?
		WHERE status = 'running'`,
		now,
	)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (r *Repository) ListPendingTranscodeJobs(ctx context.Context, limit int) ([]TranscodeJob, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.db.Query(ctx, `SELECT `+transcodeJobSelectCols+` FROM transcode_jobs WHERE status = 'queued' ORDER BY created_at ASC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TranscodeJob{}
	for rows.Next() {
		item, err := scanTranscodeJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) UpdateMediaVariants(ctx context.Context, mediaID string, variants []MediaVariant) error {
	raw := "[]"
	if len(variants) > 0 {
		if b, err := json.Marshal(variants); err == nil {
			raw = string(b)
		}
	}
	res, err := r.db.Exec(ctx, `UPDATE media_assets SET variants_json = ? WHERE id = ?`, raw, mediaID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- AuthWebSource ---

const authWebSelectCols = `id, workspace_id, name, target_url, auth_type, COALESCE(secret_enc,''),
	COALESCE(session_cookies_encrypted,''), refresh_interval_s, mode, viewport_width, viewport_height, COALESCE(script_steps_json,'[]'), COALESCE(last_snapshot_media_id,''),
	COALESCE(last_sync_at,''), COALESCE(last_error,''), enabled, created_at, updated_at`

func scanAuthWebSource(sc interface{ Scan(...any) error }) (AuthWebSource, error) {
	var a AuthWebSource
	enabled := flexBool{defaultVal: true}
	var stepsRaw string
	err := sc.Scan(
		&a.ID, &a.WorkspaceID, &a.Name, &a.TargetURL, &a.AuthType, &a.SecretEnc,
		&a.SessionCookiesEnc, &a.RefreshIntervalS, &a.Mode, &a.ViewportWidth, &a.ViewportHeight, &stepsRaw, &a.LastSnapshotMediaID,
		&a.LastSyncAt, &a.LastError, &enabled, &a.CreatedAt, &a.UpdatedAt,
	)
	a.Enabled = enabled.val
	a.HasSecret = strings.TrimSpace(a.SecretEnc) != ""
	if stepsRaw != "" && stepsRaw != "[]" && stepsRaw != "null" {
		_ = json.Unmarshal([]byte(stepsRaw), &a.ScriptSteps)
	}
	return a, err
}

func (r *Repository) SaveAuthWebSource(ctx context.Context, s *AuthWebSource) error {
	now := nowRFC3339()
	s.UpdatedAt = now
	if s.AuthType == "" {
		s.AuthType = "bearer"
	}
	if s.Mode == "" {
		s.Mode = "snapshot"
	}
	if s.RefreshIntervalS <= 0 {
		s.RefreshIntervalS = 300
	}
	if s.ViewportWidth <= 0 {
		s.ViewportWidth = 1920
	}
	if s.ViewportHeight <= 0 {
		s.ViewportHeight = 1080
	}
	stepsRaw := "[]"
	if len(s.ScriptSteps) > 0 {
		if b, err := json.Marshal(s.ScriptSteps); err == nil {
			stepsRaw = string(b)
		}
	}
	enabledInt := 0
	if s.Enabled {
		enabledInt = 1
	}
	if s.ID == "" {
		s.ID = "aws-" + uuid.NewString()[:8]
		s.CreatedAt = now
		_, err := r.db.Exec(ctx, `
			INSERT INTO auth_web_sources (
				id, workspace_id, name, target_url, auth_type, secret_enc, session_cookies_encrypted,
				refresh_interval_s, mode, viewport_width, viewport_height, script_steps_json,
				last_snapshot_media_id, last_sync_at, last_error, enabled, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.ID, s.WorkspaceID, s.Name, s.TargetURL, s.AuthType, s.SecretEnc, s.SessionCookiesEnc,
			s.RefreshIntervalS, s.Mode, s.ViewportWidth, s.ViewportHeight, stepsRaw,
			s.LastSnapshotMediaID, s.LastSyncAt, s.LastError, enabledInt, s.CreatedAt, s.UpdatedAt,
		)
		s.HasSecret = strings.TrimSpace(s.SecretEnc) != ""
		return err
	}
	_, err := r.db.Exec(ctx, `
		UPDATE auth_web_sources
		SET name = ?, target_url = ?, auth_type = ?, secret_enc = ?, refresh_interval_s = ?,
		    mode = ?, viewport_width = ?, viewport_height = ?, script_steps_json = ?, enabled = ?, updated_at = ?
		WHERE id = ?`,
		s.Name, s.TargetURL, s.AuthType, s.SecretEnc, s.RefreshIntervalS,
		s.Mode, s.ViewportWidth, s.ViewportHeight, stepsRaw, enabledInt, s.UpdatedAt, s.ID,
	)
	s.HasSecret = strings.TrimSpace(s.SecretEnc) != ""
	return err
}

func (r *Repository) GetAuthWebSource(ctx context.Context, id string) (*AuthWebSource, error) {
	row := r.db.QueryRow(ctx, `SELECT `+authWebSelectCols+` FROM auth_web_sources WHERE id = ?`, id)
	item, err := scanAuthWebSource(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *Repository) ListAuthWebSources(ctx context.Context, workspaceID string) ([]AuthWebSource, error) {
	rows, err := r.db.Query(ctx, `SELECT `+authWebSelectCols+` FROM auth_web_sources WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuthWebSource{}
	for rows.Next() {
		item, err := scanAuthWebSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) UpdateAuthWebSourceSync(ctx context.Context, id, mediaID, syncAt, lastErr string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE auth_web_sources
		SET last_snapshot_media_id = ?, last_sync_at = ?, last_error = ?, updated_at = ?
		WHERE id = ?`,
		mediaID, syncAt, lastErr, nowRFC3339(), id,
	)
	return err
}

func (r *Repository) UpdateAuthWebSessionCookies(ctx context.Context, id, enc string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE auth_web_sources
		SET session_cookies_encrypted = ?, updated_at = ?
		WHERE id = ?`,
		enc, nowRFC3339(), id,
	)
	return err
}

func (r *Repository) DeleteAuthWebSource(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM auth_web_sources WHERE id = ?`, id)
	return err
}

// --- CampaignSoV ---

const campaignSoVSelectCols = `id, workspace_id, name, advertiser_id, COALESCE(advertiser_name,''),
	COALESCE(category,''), share_percent, COALESCE(start_date,''), COALESCE(end_date,''),
	COALESCE(target_tag_expr,''), COALESCE(media_ids_json,'[]'), COALESCE(slot_duration_ms,10000),
	COALESCE(max_impressions_total,0), COALESCE(max_impressions_daily,0), COALESCE(cpm_rate,0), COALESCE(budget_cap,0),
	enabled, created_at, updated_at`

func scanCampaignSoV(sc interface{ Scan(...any) error }) (CampaignSoV, error) {
	var c CampaignSoV
	var mediaRaw string
	enabled := flexBool{defaultVal: true}
	err := sc.Scan(
		&c.ID, &c.WorkspaceID, &c.Name, &c.AdvertiserID, &c.AdvertiserName,
		&c.Category, &c.SharePercent, &c.StartDate, &c.EndDate,
		&c.TargetTagExpr, &mediaRaw, &c.SlotDurationMs,
		&c.MaxImpressionsTotal, &c.MaxImpressionsDaily, &c.CPMRate, &c.BudgetCap,
		&enabled, &c.CreatedAt, &c.UpdatedAt,
	)
	c.Enabled = enabled.val
	c.MediaIDs = []string{}
	if mediaRaw != "" {
		_ = json.Unmarshal([]byte(mediaRaw), &c.MediaIDs)
	}
	return c, err
}

func (r *Repository) SaveCampaignSoV(ctx context.Context, c *CampaignSoV) error {
	now := nowRFC3339()
	c.UpdatedAt = now
	if c.SlotDurationMs <= 0 {
		c.SlotDurationMs = 10000
	}
	mediaRaw, _ := json.Marshal(c.MediaIDs)
	if c.MediaIDs == nil {
		mediaRaw = []byte("[]")
		c.MediaIDs = []string{}
	}
	enabledInt := 0
	if c.Enabled {
		enabledInt = 1
	}
	if c.ID == "" {
		c.ID = "sov-" + uuid.NewString()[:8]
		c.CreatedAt = now
		_, err := r.db.Exec(ctx, `
			INSERT INTO campaigns_sov (
				id, workspace_id, name, advertiser_id, advertiser_name, category, share_percent,
				start_date, end_date, target_tag_expr, media_ids_json, slot_duration_ms,
				max_impressions_total, max_impressions_daily, cpm_rate, budget_cap, enabled, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			c.ID, c.WorkspaceID, c.Name, c.AdvertiserID, c.AdvertiserName, c.Category, c.SharePercent,
			c.StartDate, c.EndDate, c.TargetTagExpr, string(mediaRaw), c.SlotDurationMs,
			c.MaxImpressionsTotal, c.MaxImpressionsDaily, c.CPMRate, c.BudgetCap, enabledInt, c.CreatedAt, c.UpdatedAt,
		)
		return err
	}
	_, err := r.db.Exec(ctx, `
		UPDATE campaigns_sov
		SET name = ?, advertiser_id = ?, advertiser_name = ?, category = ?, share_percent = ?,
		    start_date = ?, end_date = ?, target_tag_expr = ?, media_ids_json = ?, slot_duration_ms = ?,
		    max_impressions_total = ?, max_impressions_daily = ?, cpm_rate = ?, budget_cap = ?, enabled = ?, updated_at = ?
		WHERE id = ?`,
		c.Name, c.AdvertiserID, c.AdvertiserName, c.Category, c.SharePercent,
		c.StartDate, c.EndDate, c.TargetTagExpr, string(mediaRaw), c.SlotDurationMs,
		c.MaxImpressionsTotal, c.MaxImpressionsDaily, c.CPMRate, c.BudgetCap, enabledInt, c.UpdatedAt, c.ID,
	)
	return err
}

func (r *Repository) GetCampaignSoV(ctx context.Context, id string) (*CampaignSoV, error) {
	row := r.db.QueryRow(ctx, `SELECT `+campaignSoVSelectCols+` FROM campaigns_sov WHERE id = ?`, id)
	item, err := scanCampaignSoV(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *Repository) ListCampaignsSoV(ctx context.Context, workspaceID string) ([]CampaignSoV, error) {
	rows, err := r.db.Query(ctx, `SELECT `+campaignSoVSelectCols+` FROM campaigns_sov WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CampaignSoV{}
	for rows.Next() {
		item, err := scanCampaignSoV(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) DeleteCampaignSoV(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM campaigns_sov WHERE id = ?`, id)
	return err
}

// --- DOOHBackfillSource ---

const backfillSelectCols = `id, workspace_id, name, protocol, endpoint_url, COALESCE(publisher_id,''),
	COALESCE(min_cpm,0), COALESCE(timeout_ms,3000), enabled,
	COALESCE(last_fill_at,''), COALESCE(last_error,''), created_at, updated_at`

func scanDOOHBackfillSource(sc interface{ Scan(...any) error }) (DOOHBackfillSource, error) {
	var b DOOHBackfillSource
	enabled := flexBool{defaultVal: true}
	err := sc.Scan(
		&b.ID, &b.WorkspaceID, &b.Name, &b.Protocol, &b.EndpointURL, &b.PublisherID,
		&b.MinCPM, &b.TimeoutMs, &enabled,
		&b.LastFillAt, &b.LastError, &b.CreatedAt, &b.UpdatedAt,
	)
	b.Enabled = enabled.val
	return b, err
}

func (r *Repository) SaveDOOHBackfillSource(ctx context.Context, b *DOOHBackfillSource) error {
	now := nowRFC3339()
	b.UpdatedAt = now
	if b.Protocol == "" {
		b.Protocol = "vast"
	}
	if b.TimeoutMs <= 0 {
		b.TimeoutMs = 3000
	}
	enabledInt := 0
	if b.Enabled {
		enabledInt = 1
	}
	if b.ID == "" {
		b.ID = "dbf-" + uuid.NewString()[:8]
		b.CreatedAt = now
		_, err := r.db.Exec(ctx, `
			INSERT INTO dooh_backfill_sources (
				id, workspace_id, name, protocol, endpoint_url, publisher_id, min_cpm, timeout_ms,
				enabled, last_fill_at, last_error, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			b.ID, b.WorkspaceID, b.Name, b.Protocol, b.EndpointURL, b.PublisherID, b.MinCPM, b.TimeoutMs,
			enabledInt, b.LastFillAt, b.LastError, b.CreatedAt, b.UpdatedAt,
		)
		return err
	}
	_, err := r.db.Exec(ctx, `
		UPDATE dooh_backfill_sources
		SET name = ?, protocol = ?, endpoint_url = ?, publisher_id = ?, min_cpm = ?, timeout_ms = ?, enabled = ?, updated_at = ?
		WHERE id = ?`,
		b.Name, b.Protocol, b.EndpointURL, b.PublisherID, b.MinCPM, b.TimeoutMs, enabledInt, b.UpdatedAt, b.ID,
	)
	return err
}

func (r *Repository) GetDOOHBackfillSource(ctx context.Context, id string) (*DOOHBackfillSource, error) {
	row := r.db.QueryRow(ctx, `SELECT `+backfillSelectCols+` FROM dooh_backfill_sources WHERE id = ?`, id)
	item, err := scanDOOHBackfillSource(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *Repository) ListDOOHBackfillSources(ctx context.Context, workspaceID string) ([]DOOHBackfillSource, error) {
	rows, err := r.db.Query(ctx, `SELECT `+backfillSelectCols+` FROM dooh_backfill_sources WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DOOHBackfillSource{}
	for rows.Next() {
		item, err := scanDOOHBackfillSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) UpdateDOOHBackfillStatus(ctx context.Context, id, fillAt, lastErr string) error {
	_, err := r.db.Exec(ctx, `UPDATE dooh_backfill_sources SET last_fill_at = ?, last_error = ?, updated_at = ? WHERE id = ?`, fillAt, lastErr, nowRFC3339(), id)
	return err
}

func (r *Repository) DeleteDOOHBackfillSource(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM dooh_backfill_sources WHERE id = ?`, id)
	return err
}
