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
