package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

type Role struct {
	ID              string   `json:"id"`
	WorkspaceID     string   `json:"workspace_id"`
	Name            string   `json:"name"`
	Slug            string   `json:"slug"`
	IsSystem        bool     `json:"is_system"`
	Permissions     []string `json:"permissions"`
	AllowedGroupIDs []string `json:"allowed_group_ids"`
	CreatedAt       string   `json:"created_at"`
}

type ApprovalReview struct {
	ID         string `json:"id"`
	RequestID  string `json:"request_id"`
	ReviewerID string `json:"reviewer_id"`
	Decision   string `json:"decision"`
	Comment    string `json:"comment"`
	CreatedAt  string `json:"created_at"`
}

type ApprovalRequest struct {
	ID                string           `json:"id"`
	WorkspaceID       string           `json:"workspace_id"`
	ResourceType      string           `json:"resource_type"`
	ResourceID        string           `json:"resource_id"`
	ZoneID            string           `json:"zone_id"`
	SubmittedBy       string           `json:"submitted_by"`
	Status            string           `json:"status"`
	Policy            string           `json:"policy"`
	RequiredApprovals int              `json:"required_approvals"`
	PayloadJSON       string           `json:"payload_json"`
	Reviews           []ApprovalReview `json:"reviews"`
	CreatedAt         string           `json:"created_at"`
	UpdatedAt         string           `json:"updated_at"`
}

type ZoneOverride struct {
	ID              string   `json:"id"`
	WorkspaceID     string   `json:"workspace_id"`
	Name            string   `json:"name"`
	ZoneID          string   `json:"zone_id"`
	TemplateID      string   `json:"template_id"`
	TargetDeviceIDs []string `json:"target_device_ids"`
	MediaID         string   `json:"media_id"`
	MediaType       string   `json:"media_type"`
	URL             string   `json:"url"`
	StartTimeUTC    string   `json:"start_time_utc"`
	EndTimeUTC      string   `json:"end_time_utc"`
	RecurrenceRule  string   `json:"recurrence_rule"`
	DailyStartHHMM  string   `json:"daily_start_hhmm"`
	DailyEndHHMM    string   `json:"daily_end_hhmm"`
	TimeMode        string   `json:"time_mode,omitempty"`
	Priority        int      `json:"priority"`
	TargetTagExpr   string   `json:"target_tag_expr,omitempty"`
	Enabled         bool     `json:"enabled"`
	CreatedAt       string   `json:"created_at"`
}

type InstalledPlugin struct {
	ID               string `json:"id"`
	WorkspaceID      string `json:"workspace_id"`
	Name             string `json:"name"`
	Version          string `json:"version"`
	Author           string `json:"author"`
	License          string `json:"license"`
	VerifiedOfficial bool   `json:"verified_official"`
	Enabled          bool   `json:"enabled"`
	ManifestJSON     string `json:"manifest_json"`
	ConfigJSON       string `json:"config_json"`
	WASMSHA256       string `json:"wasm_sha256,omitempty"`
	InstalledAt      string `json:"installed_at"`
	UpdatedAt        string `json:"updated_at"`
}

type OTARelease struct {
	ID             string `json:"id"`
	WorkspaceID    string `json:"workspace_id"`
	Channel        string `json:"channel"`
	Version        string `json:"version"`
	OSType         string `json:"os_type"`
	Arch           string `json:"arch"`
	BinarySHA256   string `json:"binary_sha256"`
	SizeBytes      int64  `json:"size_bytes"`
	MinCoreVersion string `json:"min_core_version,omitempty"`
	IsUrgent       bool   `json:"is_urgent,omitempty"`
	ReleaseNotes   string `json:"release_notes"`
	SignatureB64   string `json:"signature_b64"`
	CreatedAt      string `json:"created_at"`
}

type NotificationWebhook struct {
	ID          string   `json:"id"`
	WorkspaceID string   `json:"workspace_id"`
	Name        string   `json:"name"`
	URL         string   `json:"url"`
	Events      []string `json:"events"`
	Secret      string   `json:"-"`
	HasSecret   bool     `json:"has_secret"`
	Enabled     bool     `json:"enabled"`
	CreatedAt   string   `json:"created_at"`
}

// EnsureSystemRoles seeds the 6 standard RBAC roles for workspaceID and idempotently backfills newly introduced default permissions on upgrades.
func (r *Repository) EnsureSystemRoles(ctx context.Context, workspaceID string) error {
	for _, seed := range rbac.DefaultRoles() {
		permsRaw, _ := json.Marshal(seed.Permissions)
		var existingID, existingPermsRaw string
		err := r.db.QueryRow(ctx, `SELECT id, COALESCE(permissions_json, '[]') FROM roles WHERE workspace_id = ? AND slug = ? LIMIT 1`, workspaceID, seed.Slug).Scan(&existingID, &existingPermsRaw)
		if err == nil && existingID != "" {
			var cur []string
			_ = json.Unmarshal([]byte(existingPermsRaw), &cur)
			have := make(map[string]bool, len(cur))
			for _, p := range cur {
				have[p] = true
			}
			added := false
			for _, defPerm := range seed.Permissions {
				if !have[defPerm] {
					cur = append(cur, defPerm)
					have[defPerm] = true
					added = true
				}
			}
			if added {
				mergedRaw, _ := json.Marshal(cur)
				_, _ = r.db.Exec(ctx, `UPDATE roles SET permissions_json = ? WHERE id = ? AND is_system = ?`, string(mergedRaw), existingID, true)
			}
			continue
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		roleID := seed.ID
		if workspaceID != "ws-default" {
			roleID = workspaceID + "-" + seed.ID
		}
		if _, err := r.db.Exec(ctx, `
			INSERT INTO roles (id, workspace_id, name, slug, is_system, permissions_json, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			roleID, workspaceID, seed.Name, seed.Slug, true, string(permsRaw), nowRFC3339(),
		); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) GetRoleBySlug(ctx context.Context, workspaceID, slug string) (*Role, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, slug, is_system, permissions_json, COALESCE(allowed_group_ids_json, '[]'), created_at
		FROM roles WHERE workspace_id = ? AND slug = ?`, workspaceID, slug)
	var role Role
	var permsRaw, grpRaw string
	err := row.Scan(&role.ID, &role.WorkspaceID, &role.Name, &role.Slug, &role.IsSystem, &permsRaw, &grpRaw, &role.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(permsRaw), &role.Permissions)
	_ = json.Unmarshal([]byte(grpRaw), &role.AllowedGroupIDs)
	if role.AllowedGroupIDs == nil {
		role.AllowedGroupIDs = []string{}
	}
	return &role, nil
}

func (r *Repository) GetRole(ctx context.Context, id string) (*Role, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, slug, is_system, permissions_json, COALESCE(allowed_group_ids_json, '[]'), created_at
		FROM roles WHERE id = ?`, id)
	var role Role
	var permsRaw, grpRaw string
	err := row.Scan(&role.ID, &role.WorkspaceID, &role.Name, &role.Slug, &role.IsSystem, &permsRaw, &grpRaw, &role.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(permsRaw), &role.Permissions)
	_ = json.Unmarshal([]byte(grpRaw), &role.AllowedGroupIDs)
	if role.AllowedGroupIDs == nil {
		role.AllowedGroupIDs = []string{}
	}
	return &role, nil
}

func (r *Repository) ListRoles(ctx context.Context, workspaceID string) ([]Role, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, name, slug, is_system, permissions_json, COALESCE(allowed_group_ids_json, '[]'), created_at
		FROM roles WHERE workspace_id = ? ORDER BY is_system DESC, name ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Role
	for rows.Next() {
		var role Role
		var permsRaw, grpRaw string
		if err := rows.Scan(&role.ID, &role.WorkspaceID, &role.Name, &role.Slug, &role.IsSystem, &permsRaw, &grpRaw, &role.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(permsRaw), &role.Permissions)
		_ = json.Unmarshal([]byte(grpRaw), &role.AllowedGroupIDs)
		if role.AllowedGroupIDs == nil {
			role.AllowedGroupIDs = []string{}
		}
		out = append(out, role)
	}
	return out, rows.Err()
}

func (r *Repository) SaveRole(ctx context.Context, role *Role) error {
	if role.AllowedGroupIDs == nil {
		role.AllowedGroupIDs = []string{}
	}
	permsRaw, _ := json.Marshal(role.Permissions)
	grpRaw, _ := json.Marshal(role.AllowedGroupIDs)
	if role.ID == "" {
		role.ID = "role-" + uuid.NewString()[:8]
		role.CreatedAt = nowRFC3339()
		_, err := r.db.Exec(ctx, `
			INSERT INTO roles (id, workspace_id, name, slug, is_system, permissions_json, allowed_group_ids_json, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			role.ID, role.WorkspaceID, role.Name, role.Slug, role.IsSystem, string(permsRaw), string(grpRaw), role.CreatedAt)
		return err
	}
	_, err := r.db.Exec(ctx, `UPDATE roles SET name = ?, permissions_json = ?, allowed_group_ids_json = ? WHERE id = ?`, role.Name, string(permsRaw), string(grpRaw), role.ID)
	return err
}

func (r *Repository) DeleteRole(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM roles WHERE id = ? AND is_system = FALSE`, id)
	return err
}

func (r *Repository) ListUsers(ctx context.Context, workspaceID string) ([]User, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, email, name, password_hash, role, COALESCE(role_id, ''), locale, COALESCE(ui_mode, ''), COALESCE(approval_status, 'approved'), created_at
		FROM users WHERE workspace_id = ? ORDER BY created_at ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.WorkspaceID, &u.Email, &u.Name, &u.PasswordHash, &u.Role, &u.RoleID, &u.Locale, &u.UIMode, &u.ApprovalStatus, &u.CreatedAt); err != nil {
			return nil, err
		}
		if strings.TrimSpace(u.ApprovalStatus) == "" {
			u.ApprovalStatus = "approved"
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (r *Repository) GetUserByID(ctx context.Context, id string) (*User, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, email, name, password_hash, role, COALESCE(role_id, ''), locale, COALESCE(ui_mode, ''), COALESCE(approval_status, 'approved'), created_at
		FROM users WHERE id = ?`, id)
	var u User
	err := row.Scan(&u.ID, &u.WorkspaceID, &u.Email, &u.Name, &u.PasswordHash, &u.Role, &u.RoleID, &u.Locale, &u.UIMode, &u.ApprovalStatus, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if strings.TrimSpace(u.ApprovalStatus) == "" {
		u.ApprovalStatus = "approved"
	}
	return &u, err
}

func (r *Repository) UpdateUserApprovalStatus(ctx context.Context, id, status string) error {
	norm := strings.ToLower(strings.TrimSpace(status))
	if norm != "approved" && norm != "pending" && norm != "rejected" {
		return errors.New("invalid approval_status")
	}
	_, err := r.db.Exec(ctx, `UPDATE users SET approval_status = ? WHERE id = ?`, norm, id)
	return err
}

func (r *Repository) UpdateUserRole(ctx context.Context, id, roleSlug, roleID, name string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE users SET role = COALESCE(NULLIF(?, ''), role), role_id = COALESCE(NULLIF(?, ''), role_id), name = COALESCE(NULLIF(?, ''), name)
		WHERE id = ?`, roleSlug, roleID, name, id)
	return err
}

func (r *Repository) UpdateUserProfile(ctx context.Context, id, name, locale, passwordHash string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE users
		SET name = COALESCE(NULLIF(?, ''), name),
		    locale = COALESCE(NULLIF(?, ''), locale),
		    password_hash = COALESCE(NULLIF(?, ''), password_hash)
		WHERE id = ?`, name, locale, passwordHash, id)
	return err
}

func (r *Repository) UpdateUserUIMode(ctx context.Context, id, uiMode string) error {
	_, err := r.db.Exec(ctx, `UPDATE users SET ui_mode = ? WHERE id = ?`, strings.TrimSpace(uiMode), id)
	return err
}

func (r *Repository) DeleteUser(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM users WHERE id = ?`, id)
	return err
}

func (r *Repository) UpdateDeviceLocation(ctx context.Context, id string, lat, lng *float64, label, otaChannel string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE devices
		SET lat = ?, lng = ?, location_label = ?, ota_channel = COALESCE(NULLIF(?, ''), ota_channel)
		WHERE id = ?`,
		lat, lng, label, otaChannel, id)
	return err
}

func (r *Repository) SaveDeviceScreenshot(ctx context.Context, id, b64 string) error {
	_, err := r.db.Exec(ctx, `UPDATE devices SET last_screenshot_b64 = ?, last_screenshot_at = ? WHERE id = ?`, b64, nowRFC3339(), id)
	return err
}

func (r *Repository) GetDeviceScreenshot(ctx context.Context, id string) (string, string, error) {
	var b64, ts string
	err := r.db.QueryRow(ctx, `SELECT COALESCE(last_screenshot_b64, ''), COALESCE(last_screenshot_at, '') FROM devices WHERE id = ?`, id).Scan(&b64, &ts)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNotFound
	}
	return b64, ts, err
}

// Approval workflows
func (r *Repository) CreateApprovalRequest(ctx context.Context, req *ApprovalRequest) error {
	now := nowRFC3339()
	if req.ID == "" {
		req.ID = "apr-" + uuid.NewString()[:8]
	}
	if req.Status == "" {
		req.Status = "pending_approval"
	}
	if req.Policy == "" {
		req.Policy = "single"
	}
	if req.RequiredApprovals <= 0 {
		req.RequiredApprovals = 1
	}
	req.CreatedAt = now
	req.UpdatedAt = now
	_, err := r.db.Exec(ctx, `
		INSERT INTO approval_requests (
			id, workspace_id, resource_type, resource_id, zone_id, submitted_by,
			status, policy, required_approvals, payload_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		req.ID, req.WorkspaceID, req.ResourceType, req.ResourceID, req.ZoneID, req.SubmittedBy,
		req.Status, req.Policy, req.RequiredApprovals, req.PayloadJSON, req.CreatedAt, req.UpdatedAt,
	)
	return err
}

func (r *Repository) ListApprovalRequests(ctx context.Context, workspaceID string) ([]ApprovalRequest, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, resource_type, resource_id, zone_id, submitted_by,
		       status, policy, required_approvals, payload_json, created_at, updated_at
		FROM approval_requests WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	var out []ApprovalRequest
	for rows.Next() {
		var a ApprovalRequest
		if err := rows.Scan(&a.ID, &a.WorkspaceID, &a.ResourceType, &a.ResourceID, &a.ZoneID, &a.SubmittedBy,
			&a.Status, &a.Policy, &a.RequiredApprovals, &a.PayloadJSON, &a.CreatedAt, &a.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, a)
	}
	rows.Close()
	for i := range out {
		revs, _ := r.listApprovalReviews(ctx, out[i].ID)
		out[i].Reviews = revs
	}
	return out, nil
}

func (r *Repository) GetApprovalRequest(ctx context.Context, id string) (*ApprovalRequest, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, resource_type, resource_id, zone_id, submitted_by,
		       status, policy, required_approvals, payload_json, created_at, updated_at
		FROM approval_requests WHERE id = ?`, id)
	var a ApprovalRequest
	err := row.Scan(&a.ID, &a.WorkspaceID, &a.ResourceType, &a.ResourceID, &a.ZoneID, &a.SubmittedBy,
		&a.Status, &a.Policy, &a.RequiredApprovals, &a.PayloadJSON, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.Reviews, _ = r.listApprovalReviews(ctx, a.ID)
	return &a, nil
}

func (r *Repository) listApprovalReviews(ctx context.Context, requestID string) ([]ApprovalReview, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, request_id, reviewer_id, decision, comment, created_at
		FROM approval_reviews WHERE request_id = ? ORDER BY created_at ASC`, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ApprovalReview{}
	for rows.Next() {
		var rev ApprovalReview
		if err := rows.Scan(&rev.ID, &rev.RequestID, &rev.ReviewerID, &rev.Decision, &rev.Comment, &rev.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, rev)
	}
	return out, rows.Err()
}

func (r *Repository) AddApprovalReview(ctx context.Context, rev *ApprovalReview) error {
	if rev.ID == "" {
		rev.ID = "rev-" + uuid.NewString()[:8]
	}
	rev.CreatedAt = nowRFC3339()
	_, err := r.db.Exec(ctx, `
		INSERT INTO approval_reviews (id, request_id, reviewer_id, decision, comment, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		rev.ID, rev.RequestID, rev.ReviewerID, rev.Decision, rev.Comment, rev.CreatedAt)
	return err
}

func (r *Repository) UpdateApprovalStatus(ctx context.Context, id, status string) error {
	_, err := r.db.Exec(ctx, `UPDATE approval_requests SET status = ?, updated_at = ? WHERE id = ?`, status, nowRFC3339(), id)
	return err
}

// Timed Slot Overrides (Req. 24)
func (r *Repository) SaveZoneOverride(ctx context.Context, ov *ZoneOverride) error {
	targetsRaw, _ := json.Marshal(ov.TargetDeviceIDs)
	if ov.Priority <= 0 {
		ov.Priority = protocol.PriorityTimedSlot
	}
	ov.TimeMode = protocol.NormalizeTimeMode(ov.TimeMode)
	ov.TargetTagExpr = strings.TrimSpace(ov.TargetTagExpr)
	if ov.ID == "" {
		ov.ID = "ov-" + uuid.NewString()[:8]
		ov.CreatedAt = nowRFC3339()
		_, err := r.db.Exec(ctx, `
			INSERT INTO zone_overrides (
				id, workspace_id, name, zone_id, template_id, target_device_ids_json,
				media_id, media_type, url, start_time_utc, end_time_utc,
				recurrence_rule, daily_start_hhmm, daily_end_hhmm, time_mode, priority, target_tag_expr, enabled, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ov.ID, ov.WorkspaceID, ov.Name, ov.ZoneID, ov.TemplateID, string(targetsRaw),
			ov.MediaID, ov.MediaType, ov.URL, ov.StartTimeUTC, ov.EndTimeUTC,
			ov.RecurrenceRule, ov.DailyStartHHMM, ov.DailyEndHHMM, ov.TimeMode, ov.Priority, ov.TargetTagExpr, ov.Enabled, ov.CreatedAt,
		)
		return err
	}
	_, err := r.db.Exec(ctx, `
		UPDATE zone_overrides
		SET name = ?, zone_id = ?, template_id = ?, target_device_ids_json = ?,
		    media_id = ?, media_type = ?, url = ?, start_time_utc = ?, end_time_utc = ?,
		    recurrence_rule = ?, daily_start_hhmm = ?, daily_end_hhmm = ?, time_mode = ?, priority = ?, target_tag_expr = ?, enabled = ?
		WHERE id = ?`,
		ov.Name, ov.ZoneID, ov.TemplateID, string(targetsRaw),
		ov.MediaID, ov.MediaType, ov.URL, ov.StartTimeUTC, ov.EndTimeUTC,
		ov.RecurrenceRule, ov.DailyStartHHMM, ov.DailyEndHHMM, ov.TimeMode, ov.Priority, ov.TargetTagExpr, ov.Enabled, ov.ID,
	)
	return err
}

func (r *Repository) ListZoneOverrides(ctx context.Context, workspaceID string) ([]ZoneOverride, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, name, zone_id, template_id, target_device_ids_json,
		       media_id, media_type, url, start_time_utc, end_time_utc,
		       recurrence_rule, daily_start_hhmm, daily_end_hhmm, COALESCE(NULLIF(time_mode, ''), 'utc'), priority, COALESCE(target_tag_expr, ''), enabled, created_at
		FROM zone_overrides WHERE workspace_id = ? ORDER BY priority ASC, created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ZoneOverride
	for rows.Next() {
		var ov ZoneOverride
		var targetsRaw string
		if err := rows.Scan(&ov.ID, &ov.WorkspaceID, &ov.Name, &ov.ZoneID, &ov.TemplateID, &targetsRaw,
			&ov.MediaID, &ov.MediaType, &ov.URL, &ov.StartTimeUTC, &ov.EndTimeUTC,
			&ov.RecurrenceRule, &ov.DailyStartHHMM, &ov.DailyEndHHMM, &ov.TimeMode, &ov.Priority, &ov.TargetTagExpr, &ov.Enabled, &ov.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(targetsRaw), &ov.TargetDeviceIDs)
		out = append(out, ov)
	}
	return out, rows.Err()
}

func (r *Repository) GetZoneOverride(ctx context.Context, id string) (*ZoneOverride, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, zone_id, template_id, target_device_ids_json,
		       media_id, media_type, url, start_time_utc, end_time_utc,
		       recurrence_rule, daily_start_hhmm, daily_end_hhmm, COALESCE(NULLIF(time_mode, ''), 'utc'), priority, COALESCE(target_tag_expr, ''), enabled, created_at
		FROM zone_overrides WHERE id = ?`, id)
	var ov ZoneOverride
	var targetsRaw string
	err := row.Scan(&ov.ID, &ov.WorkspaceID, &ov.Name, &ov.ZoneID, &ov.TemplateID, &targetsRaw,
		&ov.MediaID, &ov.MediaType, &ov.URL, &ov.StartTimeUTC, &ov.EndTimeUTC,
		&ov.RecurrenceRule, &ov.DailyStartHHMM, &ov.DailyEndHHMM, &ov.TimeMode, &ov.Priority, &ov.TargetTagExpr, &ov.Enabled, &ov.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(targetsRaw), &ov.TargetDeviceIDs)
	return &ov, nil
}

func (r *Repository) DeleteZoneOverride(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM zone_overrides WHERE id = ?`, id)
	return err
}

// Proof-of-Play & Touch Interactions
func (r *Repository) InsertProofOfPlayBatch(ctx context.Context, workspaceID string, records []protocol.ProofOfPlayRecord) error {
	now := nowRFC3339()
	for _, rec := range records {
		id := rec.ID
		if id == "" {
			id = "pop-" + uuid.NewString()[:8]
		}
		if _, err := r.db.Exec(ctx, `
			INSERT INTO proof_of_play (id, workspace_id, device_id, zone_id, media_id, filename, started_at_utc, ended_at_utc, played_ms, jingle_id, strategy_used, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, workspaceID, rec.DeviceID, rec.ZoneID, rec.MediaID, rec.Filename, rec.StartedAtUTC, rec.EndedAtUTC, rec.PlayedMs, rec.JingleID, rec.StrategyUsed, now); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) ListProofOfPlay(ctx context.Context, workspaceID, deviceID string, limit int) ([]protocol.ProofOfPlayRecord, error) {
	return r.ListProofOfPlayFiltered(ctx, workspaceID, deviceID, "", "", "", limit)
}

func (r *Repository) ListProofOfPlayFiltered(ctx context.Context, workspaceID, deviceID, mediaID, fromUTC, toUTC string, limit int) ([]protocol.ProofOfPlayRecord, error) {
	return r.ListProofOfPlayWithZoneFilter(ctx, workspaceID, deviceID, mediaID, "", fromUTC, toUTC, limit)
}

func (r *Repository) ListProofOfPlayWithZoneFilter(ctx context.Context, workspaceID, deviceID, mediaID, zonePrefix, fromUTC, toUTC string, limit int) ([]protocol.ProofOfPlayRecord, error) {
	if limit <= 0 || limit > 1000 {
		limit = 250
	}
	query := `SELECT id, device_id, zone_id, media_id, filename, started_at_utc, ended_at_utc, played_ms, COALESCE(jingle_id, ''), COALESCE(strategy_used, '') FROM proof_of_play WHERE workspace_id = ?`
	args := []any{workspaceID}
	if deviceID != "" {
		query += ` AND device_id = ?`
		args = append(args, deviceID)
	}
	if mediaID != "" {
		query += ` AND media_id = ?`
		args = append(args, mediaID)
	}
	if zonePrefix != "" {
		query += ` AND zone_id LIKE ?`
		args = append(args, zonePrefix+"%")
	}
	if fromUTC != "" {
		query += ` AND started_at_utc >= ?`
		args = append(args, fromUTC)
	}
	if toUTC != "" {
		query += ` AND started_at_utc <= ?`
		args = append(args, toUTC)
	}
	query += ` ORDER BY started_at_utc DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []protocol.ProofOfPlayRecord
	for rows.Next() {
		var p protocol.ProofOfPlayRecord
		if err := rows.Scan(&p.ID, &p.DeviceID, &p.ZoneID, &p.MediaID, &p.Filename, &p.StartedAtUTC, &p.EndedAtUTC, &p.PlayedMs, &p.JingleID, &p.StrategyUsed); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func toNullNorm(v *float64) sql.NullFloat64 {
	if v == nil {
		return sql.NullFloat64{}
	}
	val := *v
	if !(val >= -1e9 && val <= 1e9) {
		return sql.NullFloat64{}
	}
	if val < 0 {
		val = 0
	} else if val > 1 {
		val = 1
	}
	return sql.NullFloat64{Float64: val, Valid: true}
}

func (r *Repository) InsertTouchInteractionsBatch(ctx context.Context, workspaceID string, records []protocol.TouchInteractionRecord) error {
	for _, rec := range records {
		id := rec.ID
		if id == "" {
			id = "tch-" + uuid.NewString()[:8]
		}
		ts := rec.OccurredAtUTC
		if ts == "" {
			ts = nowRFC3339()
		}
		if _, err := r.db.Exec(ctx, `
			INSERT INTO touch_interactions (id, workspace_id, device_id, zone_id, content_id, event_type, deeplink_uri, session_duration_ms, x_norm, y_norm, occurred_at_utc)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, workspaceID, rec.DeviceID, rec.ZoneID, rec.ContentID, rec.EventType, rec.DeeplinkURI, rec.SessionDurationMs,
			toNullNorm(rec.XNorm), toNullNorm(rec.YNorm), ts); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) ListTouchInteractions(ctx context.Context, workspaceID string, limit int) ([]protocol.TouchInteractionRecord, error) {
	if limit <= 0 || limit > 1000 {
		limit = 250
	}
	rows, err := r.db.Query(ctx, `
		SELECT id, device_id, zone_id, content_id, event_type, deeplink_uri, session_duration_ms, x_norm, y_norm, occurred_at_utc
		FROM touch_interactions WHERE workspace_id = ? ORDER BY occurred_at_utc DESC LIMIT ?`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []protocol.TouchInteractionRecord
	for rows.Next() {
		var t protocol.TouchInteractionRecord
		var xNull, yNull sql.NullFloat64
		if err := rows.Scan(&t.ID, &t.DeviceID, &t.ZoneID, &t.ContentID, &t.EventType, &t.DeeplinkURI, &t.SessionDurationMs, &xNull, &yNull, &t.OccurredAtUTC); err != nil {
			return nil, err
		}
		if xNull.Valid {
			v := xNull.Float64
			t.XNorm = &v
		}
		if yNull.Valid {
			v := yNull.Float64
			t.YNorm = &v
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Installed Plugins
func (r *Repository) UpsertInstalledPlugin(ctx context.Context, p *InstalledPlugin) error {
	return r.InstallPluginWithAssets(ctx, p, nil)
}

// InstallPluginWithAssets commits the metadata and the complete asset set together.
// nil preserves the existing files for metadata-only changes.
func (r *Repository) InstallPluginWithAssets(ctx context.Context, p *InstalledPlugin, assets []PluginAsset) error {
	tx, err := r.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := nowRFC3339()
	if p.ConfigJSON == "" {
		p.ConfigJSON = "{}"
	}
	p.UpdatedAt = now
	if p.InstalledAt == "" {
		p.InstalledAt = now
	}
	_, err = tx.ExecContext(ctx, r.db.Rebind(`INSERT INTO installed_plugins
 (id,workspace_id,name,version,author,license,verified_official,enabled,manifest_json,config_json,wasm_sha256,installed_at,updated_at)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(workspace_id,id) DO UPDATE SET
 name=excluded.name,version=excluded.version,author=excluded.author,license=excluded.license,
 verified_official=excluded.verified_official,enabled=excluded.enabled,manifest_json=excluded.manifest_json,
 config_json=excluded.config_json,wasm_sha256=excluded.wasm_sha256,updated_at=excluded.updated_at`),
		p.ID, p.WorkspaceID, p.Name, p.Version, p.Author, p.License, p.VerifiedOfficial, p.Enabled, p.ManifestJSON,
		r.sealSecret("plugin-config:"+p.WorkspaceID+":"+p.ID, p.ConfigJSON), p.WASMSHA256, p.InstalledAt, now)
	if err != nil {
		return err
	}
	if assets != nil {
		if _, err = tx.ExecContext(ctx, r.db.Rebind(`DELETE FROM plugin_assets WHERE workspace_id=? AND plugin_id=?`), p.WorkspaceID, p.ID); err != nil {
			return err
		}
		for _, a := range assets {
			if _, err = tx.ExecContext(ctx, r.db.Rebind(`INSERT INTO plugin_assets(workspace_id,plugin_id,asset_path,sha256,mime_type) VALUES (?,?,?,?,?)`), p.WorkspaceID, p.ID, a.AssetPath, a.SHA256, a.MimeType); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (r *Repository) ListInstalledPlugins(ctx context.Context, workspaceID string) ([]InstalledPlugin, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, name, version, author, license, verified_official,
		       enabled, manifest_json, config_json, wasm_sha256, installed_at, updated_at
		FROM installed_plugins WHERE workspace_id = ? ORDER BY name ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []InstalledPlugin
	for rows.Next() {
		var p InstalledPlugin
		if err := rows.Scan(&p.ID, &p.WorkspaceID, &p.Name, &p.Version, &p.Author, &p.License, &p.VerifiedOfficial,
			&p.Enabled, &p.ManifestJSON, &p.ConfigJSON, &p.WASMSHA256, &p.InstalledAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.ConfigJSON = r.openSecret("plugin-config:"+p.WorkspaceID+":"+p.ID, p.ConfigJSON)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repository) GetInstalledPlugin(ctx context.Context, workspaceID, id string) (*InstalledPlugin, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, version, author, license, verified_official,
		       enabled, manifest_json, config_json, wasm_sha256, installed_at, updated_at
		FROM installed_plugins WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	var p InstalledPlugin
	err := row.Scan(&p.ID, &p.WorkspaceID, &p.Name, &p.Version, &p.Author, &p.License, &p.VerifiedOfficial,
		&p.Enabled, &p.ManifestJSON, &p.ConfigJSON, &p.WASMSHA256, &p.InstalledAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.ConfigJSON = r.openSecret("plugin-config:"+p.WorkspaceID+":"+p.ID, p.ConfigJSON)
	return &p, nil
}

func (r *Repository) UpdatePluginConfig(ctx context.Context, workspaceID, id, configJSON string) error {
	_, err := r.db.Exec(ctx, `UPDATE installed_plugins SET config_json = ?, updated_at = ? WHERE workspace_id = ? AND id = ?`, r.sealSecret("plugin-config:"+workspaceID+":"+id, configJSON), nowRFC3339(), workspaceID, id)
	return err
}

func (r *Repository) TogglePlugin(ctx context.Context, workspaceID, id string, enabled bool) error {
	_, err := r.db.Exec(ctx, `UPDATE installed_plugins SET enabled = ?, updated_at = ? WHERE workspace_id = ? AND id = ?`, enabled, nowRFC3339(), workspaceID, id)
	return err
}

func (r *Repository) DeleteInstalledPlugin(ctx context.Context, workspaceID, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM installed_plugins WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	return err
}

// OTA Releases & Webhooks
func (r *Repository) CreateOTARelease(ctx context.Context, rel *OTARelease) error {
	if rel.ID == "" {
		rel.ID = "ota-" + uuid.NewString()[:8]
	}
	rel.CreatedAt = nowRFC3339()
	_, err := r.db.Exec(ctx, `
		INSERT INTO ota_releases (id, workspace_id, channel, version, os_type, arch, binary_sha256, size_bytes, min_core_version, is_urgent, release_notes, signature_b64, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rel.ID, rel.WorkspaceID, rel.Channel, rel.Version, rel.OSType, rel.Arch,
		rel.BinarySHA256, rel.SizeBytes, rel.MinCoreVersion, rel.IsUrgent, rel.ReleaseNotes, rel.SignatureB64, rel.CreatedAt)
	return err
}

func (r *Repository) ListOTAReleases(ctx context.Context, workspaceID string) ([]OTARelease, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, channel, version, os_type, arch, binary_sha256, size_bytes, COALESCE(min_core_version, ''), is_urgent, release_notes, signature_b64, created_at
		FROM ota_releases WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OTARelease
	for rows.Next() {
		var rel OTARelease
		var urgentFB flexBool
		if err := rows.Scan(&rel.ID, &rel.WorkspaceID, &rel.Channel, &rel.Version, &rel.OSType, &rel.Arch,
			&rel.BinarySHA256, &rel.SizeBytes, &rel.MinCoreVersion, &urgentFB, &rel.ReleaseNotes, &rel.SignatureB64, &rel.CreatedAt); err != nil {
			return nil, err
		}
		rel.IsUrgent = urgentFB.val
		out = append(out, rel)
	}
	return out, rows.Err()
}

func (r *Repository) LatestOTARelease(ctx context.Context, workspaceID, channel, osType, arch string) (*OTARelease, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, channel, version, os_type, arch, binary_sha256, size_bytes, COALESCE(min_core_version, ''), is_urgent, release_notes, signature_b64, created_at
		FROM ota_releases
		WHERE workspace_id = ? AND channel = ? AND os_type = ? AND arch = ?
		ORDER BY created_at DESC, version DESC LIMIT 1`, workspaceID, channel, osType, arch)
	var rel OTARelease
	var urgentFB flexBool
	err := row.Scan(&rel.ID, &rel.WorkspaceID, &rel.Channel, &rel.Version, &rel.OSType, &rel.Arch,
		&rel.BinarySHA256, &rel.SizeBytes, &rel.MinCoreVersion, &urgentFB, &rel.ReleaseNotes, &rel.SignatureB64, &rel.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	rel.IsUrgent = urgentFB.val
	return &rel, err
}

func (r *Repository) GetOTARelease(ctx context.Context, id string) (*OTARelease, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, channel, version, os_type, arch, binary_sha256, size_bytes, COALESCE(min_core_version, ''), is_urgent, release_notes, signature_b64, created_at
		FROM ota_releases WHERE id = ?`, id)
	var rel OTARelease
	var urgentFB flexBool
	err := row.Scan(&rel.ID, &rel.WorkspaceID, &rel.Channel, &rel.Version, &rel.OSType, &rel.Arch,
		&rel.BinarySHA256, &rel.SizeBytes, &rel.MinCoreVersion, &urgentFB, &rel.ReleaseNotes, &rel.SignatureB64, &rel.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	rel.IsUrgent = urgentFB.val
	return &rel, err
}

func (r *Repository) PromoteOTARelease(ctx context.Context, id, targetChannel string) (*OTARelease, error) {
	now := nowRFC3339()
	if targetChannel != "" {
		if _, err := r.db.Exec(ctx, `UPDATE ota_releases SET channel = ?, created_at = ? WHERE id = ?`, targetChannel, now, id); err != nil {
			return nil, err
		}
	} else {
		if _, err := r.db.Exec(ctx, `UPDATE ota_releases SET created_at = ? WHERE id = ?`, now, id); err != nil {
			return nil, err
		}
	}
	return r.GetOTARelease(ctx, id)
}

func (r *Repository) DeleteOTARelease(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM ota_releases WHERE id = ?`, id)
	return err
}

func (r *Repository) CreateWebhook(ctx context.Context, w *NotificationWebhook) error {
	if w.ID == "" {
		w.ID = "whk-" + uuid.NewString()[:8]
	}
	w.CreatedAt = nowRFC3339()
	w.HasSecret = strings.TrimSpace(w.Secret) != ""
	evRaw, _ := json.Marshal(w.Events)
	_, err := r.db.Exec(ctx, `
		INSERT INTO notification_webhooks (id, workspace_id, name, url, events_json, secret, enabled, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		w.ID, w.WorkspaceID, w.Name, w.URL, string(evRaw), w.Secret, w.Enabled, w.CreatedAt)
	return err
}

func (r *Repository) ListWebhooks(ctx context.Context, workspaceID string) ([]NotificationWebhook, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, workspace_id, name, url, events_json, COALESCE(secret, ''), enabled, created_at
		FROM notification_webhooks WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NotificationWebhook
	for rows.Next() {
		var w NotificationWebhook
		var evRaw string
		if err := rows.Scan(&w.ID, &w.WorkspaceID, &w.Name, &w.URL, &evRaw, &w.Secret, &w.Enabled, &w.CreatedAt); err != nil {
			return nil, err
		}
		w.HasSecret = strings.TrimSpace(w.Secret) != ""
		_ = json.Unmarshal([]byte(evRaw), &w.Events)
		out = append(out, w)
	}
	return out, rows.Err()
}

func (r *Repository) GetWebhook(ctx context.Context, id string) (*NotificationWebhook, error) {
	var w NotificationWebhook
	var evRaw string
	err := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, name, url, events_json, COALESCE(secret, ''), enabled, created_at
		FROM notification_webhooks WHERE id = ?`, id).
		Scan(&w.ID, &w.WorkspaceID, &w.Name, &w.URL, &evRaw, &w.Secret, &w.Enabled, &w.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	w.HasSecret = strings.TrimSpace(w.Secret) != ""
	_ = json.Unmarshal([]byte(evRaw), &w.Events)
	return &w, nil
}

func (r *Repository) DeleteWebhook(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM notification_webhooks WHERE id = ?`, id)
	return err
}

// EnabledPluginManifest excludes config and secrets from permission resolution.
type EnabledPluginManifest struct{ ID, ManifestJSON string }

func (r *Repository) ListEnabledPluginManifests(ctx context.Context, workspaceID string) ([]EnabledPluginManifest, error) {
	rows, err := r.db.Query(ctx, "SELECT id, manifest_json FROM installed_plugins WHERE workspace_id = ? AND enabled = TRUE", workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []EnabledPluginManifest
	for rows.Next() {
		var item EnabledPluginManifest
		if err := rows.Scan(&item.ID, &item.ManifestJSON); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
