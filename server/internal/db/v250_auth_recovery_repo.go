package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// WorkspaceAuthPolicy stores per-tenant login recovery & self-registration switches.
type WorkspaceAuthPolicy struct {
	WorkspaceID              string `json:"workspace_id"`
	AllowPasswordReset       bool   `json:"allow_password_reset"`
	AllowUserRegistration    bool   `json:"allow_user_registration"`
	RegistrationDefaultRole  string `json:"registration_default_role"`
	RequireUserApproval      bool   `json:"require_user_approval"`
	RegistrationNotifyMode   string `json:"registration_notify_mode"`   // none | admins | custom | admins_and_custom
	RegistrationNotifyEmails string `json:"registration_notify_emails"` // comma-separated recipient emails
	UpdatedAt                string `json:"updated_at,omitempty"`
}

// PasswordResetToken stores a hashed single-use password reset token.
type PasswordResetToken struct {
	ID          string
	UserID      string
	WorkspaceID string
	TokenHash   string
	InitiatedBy string // "self" | "admin"
	RequestIP   string
	ExpiresAt   string
	UsedAt      string
	CreatedAt   string
}

// UserRegistrationToken stores a hashed single-use email verification token for tenant self-registration.
type UserRegistrationToken struct {
	ID          string
	WorkspaceID string
	Email       string
	Name        string
	Locale      string
	Role        string
	TokenHash   string
	RequestIP   string
	ExpiresAt   string
	UsedAt      string
	CreatedAt   string
}

func NormalizeRegistrationDefaultRole(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "viewer":
		return "viewer", true
	case "editor":
		return "editor", true
	default:
		return "", false
	}
}

func NormalizeRegistrationNotifyMode(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "admins":
		return "admins", true
	case "none", "custom", "admins_and_custom":
		return strings.ToLower(strings.TrimSpace(raw)), true
	default:
		return "", false
	}
}

func (r *Repository) GetWorkspaceAuthPolicy(ctx context.Context, workspaceID string) (*WorkspaceAuthPolicy, error) {
	row := r.db.QueryRow(ctx, `
		SELECT workspace_id, allow_password_reset, allow_user_registration, registration_default_role,
		       require_user_approval, COALESCE(registration_notify_mode, 'admins'), COALESCE(registration_notify_emails, ''), updated_at
		FROM workspace_auth_policies WHERE workspace_id = ?`, workspaceID)
	var out WorkspaceAuthPolicy
	var allowResetFB, allowRegFB, reqAppFB flexBool
	err := row.Scan(&out.WorkspaceID, &allowResetFB, &allowRegFB, &out.RegistrationDefaultRole,
		&reqAppFB, &out.RegistrationNotifyMode, &out.RegistrationNotifyEmails, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return &WorkspaceAuthPolicy{
			WorkspaceID:              workspaceID,
			AllowPasswordReset:       true,
			AllowUserRegistration:    false,
			RegistrationDefaultRole:  "viewer",
			RequireUserApproval:      false,
			RegistrationNotifyMode:   "admins",
			RegistrationNotifyEmails: "",
		}, nil
	}
	if err != nil {
		return nil, err
	}
	out.AllowPasswordReset = allowResetFB.val
	out.AllowUserRegistration = allowRegFB.val
	out.RequireUserApproval = reqAppFB.val
	if role, ok := NormalizeRegistrationDefaultRole(out.RegistrationDefaultRole); ok {
		out.RegistrationDefaultRole = role
	} else {
		out.RegistrationDefaultRole = "viewer"
	}
	if mode, ok := NormalizeRegistrationNotifyMode(out.RegistrationNotifyMode); ok {
		out.RegistrationNotifyMode = mode
	} else {
		out.RegistrationNotifyMode = "admins"
	}
	return &out, nil
}

func (r *Repository) UpsertWorkspaceAuthPolicy(ctx context.Context, cfg *WorkspaceAuthPolicy) error {
	role, ok := NormalizeRegistrationDefaultRole(cfg.RegistrationDefaultRole)
	if !ok {
		role = "viewer"
	}
	cfg.RegistrationDefaultRole = role
	mode, mOK := NormalizeRegistrationNotifyMode(cfg.RegistrationNotifyMode)
	if !mOK {
		mode = "admins"
	}
	cfg.RegistrationNotifyMode = mode
	cfg.RegistrationNotifyEmails = strings.TrimSpace(cfg.RegistrationNotifyEmails)
	cfg.UpdatedAt = nowRFC3339()

	var count int
	if err := r.db.QueryRow(ctx, `SELECT COUNT(1) FROM workspace_auth_policies WHERE workspace_id = ?`, cfg.WorkspaceID).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		_, err := r.db.Exec(ctx, `
			UPDATE workspace_auth_policies
			SET allow_password_reset = ?, allow_user_registration = ?, registration_default_role = ?,
			    require_user_approval = ?, registration_notify_mode = ?, registration_notify_emails = ?, updated_at = ?
			WHERE workspace_id = ?`,
			cfg.AllowPasswordReset, cfg.AllowUserRegistration, cfg.RegistrationDefaultRole,
			cfg.RequireUserApproval, cfg.RegistrationNotifyMode, cfg.RegistrationNotifyEmails, cfg.UpdatedAt, cfg.WorkspaceID)
		return err
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO workspace_auth_policies (
			workspace_id, allow_password_reset, allow_user_registration, registration_default_role,
			require_user_approval, registration_notify_mode, registration_notify_emails, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		cfg.WorkspaceID, cfg.AllowPasswordReset, cfg.AllowUserRegistration, cfg.RegistrationDefaultRole,
		cfg.RequireUserApproval, cfg.RegistrationNotifyMode, cfg.RegistrationNotifyEmails, cfg.UpdatedAt)
	return err
}

func (r *Repository) GetUserSessionVersion(ctx context.Context, userID string) (int, error) {
	var sv int
	err := r.db.QueryRow(ctx, `SELECT session_version FROM user_security_state WHERE user_id = ?`, userID).Scan(&sv)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return sv, err
}

func (r *Repository) BumpUserSessionVersion(ctx context.Context, userID string) (int, error) {
	now := nowRFC3339()
	cur, err := r.GetUserSessionVersion(ctx, userID)
	if err != nil {
		return 0, err
	}
	next := cur + 1
	var count int
	if err := r.db.QueryRow(ctx, `SELECT COUNT(1) FROM user_security_state WHERE user_id = ?`, userID).Scan(&count); err != nil {
		return 0, err
	}
	if count > 0 {
		if _, err := r.db.Exec(ctx, `
			UPDATE user_security_state SET session_version = session_version + 1, updated_at = ? WHERE user_id = ?`,
			now, userID); err != nil {
			return 0, err
		}
		return r.GetUserSessionVersion(ctx, userID)
	}
	if _, err := r.db.Exec(ctx, `
		INSERT INTO user_security_state (user_id, session_version, updated_at) VALUES (?, ?, ?)`,
		userID, next, now); err != nil {
		return 0, err
	}
	return next, nil
}

func (r *Repository) GetLastPasswordResetCreatedAt(ctx context.Context, userID string) (time.Time, bool, error) {
	var raw string
	err := r.db.QueryRow(ctx, `
		SELECT created_at FROM auth_password_reset_tokens
		WHERE user_id = ? AND initiated_by = 'self'
		ORDER BY created_at DESC LIMIT 1`, userID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	ts, parseErr := time.Parse(time.RFC3339, raw)
	if parseErr != nil {
		return time.Time{}, false, nil
	}
	return ts, true, nil
}

func (r *Repository) CountRecentPasswordResets(ctx context.Context, userID string, since time.Time) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `
		SELECT COUNT(1) FROM auth_password_reset_tokens
		WHERE user_id = ? AND initiated_by = 'self' AND created_at >= ?`,
		userID, since.UTC().Format(time.RFC3339)).Scan(&n)
	return n, err
}

func (r *Repository) CreatePasswordResetToken(ctx context.Context, tok *PasswordResetToken) error {
	if tok.ID == "" {
		tok.ID = "pwr-" + uuid.NewString()[:12]
	}
	if tok.InitiatedBy == "" {
		tok.InitiatedBy = "self"
	}
	if tok.CreatedAt == "" {
		tok.CreatedAt = nowRFC3339()
	}
	// Invalidate previous unused reset tokens for this user so only the latest link is active.
	_, _ = r.db.Exec(ctx, `
		UPDATE auth_password_reset_tokens SET used_at = ?
		WHERE user_id = ? AND used_at = ''`, "superseded:"+tok.CreatedAt, tok.UserID)

	_, err := r.db.Exec(ctx, `
		INSERT INTO auth_password_reset_tokens (id, user_id, workspace_id, token_hash, initiated_by, request_ip, expires_at, used_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, '', ?)`,
		tok.ID, tok.UserID, tok.WorkspaceID, tok.TokenHash, tok.InitiatedBy, tok.RequestIP, tok.ExpiresAt, tok.CreatedAt)
	return err
}

func (r *Repository) GetPasswordResetTokenByHash(ctx context.Context, tokenHash string) (*PasswordResetToken, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, user_id, workspace_id, token_hash, initiated_by, request_ip, expires_at, used_at, created_at
		FROM auth_password_reset_tokens WHERE token_hash = ?`, tokenHash)
	var tok PasswordResetToken
	err := row.Scan(&tok.ID, &tok.UserID, &tok.WorkspaceID, &tok.TokenHash, &tok.InitiatedBy, &tok.RequestIP, &tok.ExpiresAt, &tok.UsedAt, &tok.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &tok, nil
}

func (r *Repository) ConsumePasswordResetToken(ctx context.Context, tokenHash string) (*PasswordResetToken, error) {
	tok, err := r.GetPasswordResetTokenByHash(ctx, tokenHash)
	if err != nil {
		return nil, err
	}
	if tok.UsedAt != "" {
		return nil, ErrNotFound
	}
	exp, err := time.Parse(time.RFC3339, tok.ExpiresAt)
	if err != nil || !time.Now().UTC().Before(exp) {
		return nil, ErrNotFound
	}
	now := nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE auth_password_reset_tokens SET used_at = ?
		WHERE id = ? AND used_at = ''`, now, tok.ID)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return nil, ErrNotFound
	}
	tok.UsedAt = now
	return tok, nil
}

func (r *Repository) CreateUserRegistrationToken(ctx context.Context, tok *UserRegistrationToken) error {
	if tok.ID == "" {
		tok.ID = "ureg-" + uuid.NewString()[:12]
	}
	if tok.CreatedAt == "" {
		tok.CreatedAt = nowRFC3339()
	}
	tok.Email = strings.ToLower(strings.TrimSpace(tok.Email))
	if role, ok := NormalizeRegistrationDefaultRole(tok.Role); ok {
		tok.Role = role
	} else {
		tok.Role = "viewer"
	}
	_, _ = r.db.Exec(ctx, `
		UPDATE auth_user_registration_tokens SET used_at = ?
		WHERE workspace_id = ? AND email = ? AND used_at = ''`, "superseded:"+tok.CreatedAt, tok.WorkspaceID, tok.Email)

	_, err := r.db.Exec(ctx, `
		INSERT INTO auth_user_registration_tokens (id, workspace_id, email, name, locale, role, token_hash, request_ip, expires_at, used_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?)`,
		tok.ID, tok.WorkspaceID, tok.Email, tok.Name, tok.Locale, tok.Role, tok.TokenHash, tok.RequestIP, tok.ExpiresAt, tok.CreatedAt)
	return err
}

func (r *Repository) GetUserRegistrationTokenByHash(ctx context.Context, tokenHash string) (*UserRegistrationToken, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, workspace_id, email, name, locale, role, token_hash, request_ip, expires_at, used_at, created_at
		FROM auth_user_registration_tokens WHERE token_hash = ?`, tokenHash)
	var tok UserRegistrationToken
	err := row.Scan(&tok.ID, &tok.WorkspaceID, &tok.Email, &tok.Name, &tok.Locale, &tok.Role, &tok.TokenHash, &tok.RequestIP, &tok.ExpiresAt, &tok.UsedAt, &tok.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &tok, nil
}

func (r *Repository) ConsumeUserRegistrationToken(ctx context.Context, tokenHash string) (*UserRegistrationToken, error) {
	tok, err := r.GetUserRegistrationTokenByHash(ctx, tokenHash)
	if err != nil {
		return nil, err
	}
	if tok.UsedAt != "" {
		return nil, ErrNotFound
	}
	exp, err := time.Parse(time.RFC3339, tok.ExpiresAt)
	if err != nil || !time.Now().UTC().Before(exp) {
		return nil, ErrNotFound
	}
	now := nowRFC3339()
	res, err := r.db.Exec(ctx, `
		UPDATE auth_user_registration_tokens SET used_at = ?
		WHERE id = ? AND used_at = ''`, now, tok.ID)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return nil, ErrNotFound
	}
	tok.UsedAt = now
	return tok, nil
}
