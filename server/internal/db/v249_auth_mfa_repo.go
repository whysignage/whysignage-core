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

// UserMFASettings stores per-user Passkey 2FA and Email OTP activation preferences.
type UserMFASettings struct {
	UserID            string `json:"user_id"`
	WorkspaceID       string `json:"workspace_id"`
	EmailOTPEnabled   bool   `json:"email_otp_enabled"`
	PasskeyMFAEnabled bool   `json:"passkey_mfa_enabled"`
	UpdatedAt         string `json:"updated_at"`
}

// UserPasskey stores a registered WebAuthn / FIDO2 credential for a portal user.
type UserPasskey struct {
	ID             string   `json:"id"`
	UserID         string   `json:"user_id"`
	WorkspaceID    string   `json:"workspace_id"`
	Name           string   `json:"name"`
	CredentialID   string   `json:"credential_id"`
	PublicKeyB64   string   `json:"-"`
	COSEAlg        int      `json:"cose_alg"`
	SignCount      uint32   `json:"sign_count"`
	AAGUID         string   `json:"aaguid,omitempty"`
	Transports     []string `json:"transports"`
	BackupEligible bool     `json:"backup_eligible"`
	BackupState    bool     `json:"backup_state"`
	CreatedAt      string   `json:"created_at"`
	LastUsedAt     string   `json:"last_used_at,omitempty"`
}

// WebAuthnChallenge tracks a short-lived single-use registration or authentication ceremony challenge.
type WebAuthnChallenge struct {
	ID               string
	UserID           string
	WorkspaceID      string
	Purpose          string
	ChallengeB64     string
	RPID             string
	ExpectedOrigin   string
	UserVerification string
	PasskeyName      string
	ExpiresAt        string
	CreatedAt        string
}

// OTPChallenge tracks a hashed single-use Email OTP challenge with attempt limits.
type OTPChallenge struct {
	ID          string
	UserID      string
	WorkspaceID string
	Purpose     string
	CodeHash    string
	Attempts    int
	MaxAttempts int
	ExpiresAt   string
	ConsumedAt  string
	SentAt      string
	CreatedAt   string
}

func (r *Repository) GetUserMFASettings(ctx context.Context, userID, workspaceID string) (*UserMFASettings, error) {
	row := r.db.QueryRow(ctx, `
		SELECT user_id, workspace_id, email_otp_enabled, passkey_mfa_enabled, updated_at
		FROM user_mfa_settings WHERE user_id = ?`, userID)
	var out UserMFASettings
	var emailFB, passkeyFB flexBool
	err := row.Scan(&out.UserID, &out.WorkspaceID, &emailFB, &passkeyFB, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return &UserMFASettings{
			UserID:      userID,
			WorkspaceID: workspaceID,
		}, nil
	}
	if err != nil {
		return nil, err
	}
	out.EmailOTPEnabled = emailFB.val
	out.PasskeyMFAEnabled = passkeyFB.val
	return &out, nil
}

func (r *Repository) UpsertUserMFASettings(ctx context.Context, cfg *UserMFASettings) error {
	cfg.UpdatedAt = nowRFC3339()
	var count int
	if err := r.db.QueryRow(ctx, `SELECT COUNT(1) FROM user_mfa_settings WHERE user_id = ?`, cfg.UserID).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		_, err := r.db.Exec(ctx, `
			UPDATE user_mfa_settings
			SET workspace_id = ?, email_otp_enabled = ?, passkey_mfa_enabled = ?, updated_at = ?
			WHERE user_id = ?`,
			cfg.WorkspaceID, cfg.EmailOTPEnabled, cfg.PasskeyMFAEnabled, cfg.UpdatedAt, cfg.UserID)
		return err
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO user_mfa_settings (user_id, workspace_id, email_otp_enabled, passkey_mfa_enabled, updated_at)
		VALUES (?, ?, ?, ?, ?)`,
		cfg.UserID, cfg.WorkspaceID, cfg.EmailOTPEnabled, cfg.PasskeyMFAEnabled, cfg.UpdatedAt)
	return err
}

func scanUserPasskey(sc interface{ Scan(...any) error }) (*UserPasskey, error) {
	var pk UserPasskey
	var signCount int64
	var transportsJSON string
	var beFB, bsFB flexBool
	err := sc.Scan(
		&pk.ID, &pk.UserID, &pk.WorkspaceID, &pk.Name, &pk.CredentialID, &pk.PublicKeyB64,
		&pk.COSEAlg, &signCount, &pk.AAGUID, &transportsJSON, &beFB, &bsFB, &pk.CreatedAt, &pk.LastUsedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if signCount > 0 {
		pk.SignCount = uint32(signCount)
	}
	pk.BackupEligible = beFB.val
	pk.BackupState = bsFB.val
	_ = json.Unmarshal([]byte(transportsJSON), &pk.Transports)
	if pk.Transports == nil {
		pk.Transports = []string{}
	}
	return &pk, nil
}

func (r *Repository) CreateUserPasskey(ctx context.Context, pk *UserPasskey) error {
	if pk.ID == "" {
		pk.ID = uuid.NewString()
	}
	if pk.CreatedAt == "" {
		pk.CreatedAt = nowRFC3339()
	}
	if pk.Transports == nil {
		pk.Transports = []string{}
	}
	transportsRaw, _ := json.Marshal(pk.Transports)
	_, err := r.db.Exec(ctx, `
		INSERT INTO user_passkeys (
			id, user_id, workspace_id, name, credential_id, public_key_b64, cose_alg,
			sign_count, aaguid, transports_json, backup_eligible, backup_state, created_at, last_used_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		pk.ID, pk.UserID, pk.WorkspaceID, pk.Name, pk.CredentialID, pk.PublicKeyB64, pk.COSEAlg,
		int64(pk.SignCount), pk.AAGUID, string(transportsRaw), pk.BackupEligible, pk.BackupState, pk.CreatedAt, pk.LastUsedAt,
	)
	return err
}

func (r *Repository) ListUserPasskeys(ctx context.Context, userID string) ([]UserPasskey, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, user_id, workspace_id, name, credential_id, public_key_b64, cose_alg,
		       sign_count, aaguid, transports_json, backup_eligible, backup_state, created_at, last_used_at
		FROM user_passkeys WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UserPasskey{}
	for rows.Next() {
		pk, sErr := scanUserPasskey(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, *pk)
	}
	return out, rows.Err()
}

func (r *Repository) GetUserPasskeyByID(ctx context.Context, id string) (*UserPasskey, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, user_id, workspace_id, name, credential_id, public_key_b64, cose_alg,
		       sign_count, aaguid, transports_json, backup_eligible, backup_state, created_at, last_used_at
		FROM user_passkeys WHERE id = ?`, id)
	return scanUserPasskey(row)
}

func (r *Repository) GetUserPasskeyByCredentialID(ctx context.Context, credentialID string) (*UserPasskey, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, user_id, workspace_id, name, credential_id, public_key_b64, cose_alg,
		       sign_count, aaguid, transports_json, backup_eligible, backup_state, created_at, last_used_at
		FROM user_passkeys WHERE credential_id = ?`, credentialID)
	return scanUserPasskey(row)
}

func (r *Repository) UpdateUserPasskeyUsage(ctx context.Context, id string, signCount uint32, backupState bool) error {
	_, err := r.db.Exec(ctx, `
		UPDATE user_passkeys SET sign_count = ?, backup_state = ?, last_used_at = ? WHERE id = ?`,
		int64(signCount), backupState, nowRFC3339(), id)
	return err
}

func (r *Repository) RenameUserPasskey(ctx context.Context, id, userID, name string) error {
	res, err := r.db.Exec(ctx, `UPDATE user_passkeys SET name = ? WHERE id = ? AND user_id = ?`, strings.TrimSpace(name), id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteUserPasskey(ctx context.Context, id, userID string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM user_passkeys WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) ReplaceUserRecoveryCodes(ctx context.Context, userID string, codeHashes []string) error {
	if _, err := r.db.Exec(ctx, `DELETE FROM user_recovery_codes WHERE user_id = ?`, userID); err != nil {
		return err
	}
	now := nowRFC3339()
	for _, h := range codeHashes {
		if _, err := r.db.Exec(ctx, `
			INSERT INTO user_recovery_codes (id, user_id, code_hash, used_at, created_at)
			VALUES (?, ?, ?, '', ?)`,
			uuid.NewString(), userID, h, now); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) CountUnusedRecoveryCodes(ctx context.Context, userID string) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `SELECT COUNT(1) FROM user_recovery_codes WHERE user_id = ? AND used_at = ''`, userID).Scan(&n)
	return n, err
}

func (r *Repository) ConsumeUserRecoveryCode(ctx context.Context, userID, codeHash string) (bool, error) {
	res, err := r.db.Exec(ctx, `
		UPDATE user_recovery_codes SET used_at = ? WHERE user_id = ? AND code_hash = ? AND used_at = ''`,
		nowRFC3339(), userID, codeHash)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (r *Repository) CreateWebAuthnChallenge(ctx context.Context, ch *WebAuthnChallenge) error {
	if ch.ID == "" {
		ch.ID = uuid.NewString()
	}
	if ch.CreatedAt == "" {
		ch.CreatedAt = nowRFC3339()
	}
	_, _ = r.db.Exec(ctx, `DELETE FROM auth_webauthn_challenges WHERE expires_at < ?`, nowRFC3339())
	_, err := r.db.Exec(ctx, `
		INSERT INTO auth_webauthn_challenges (
			id, user_id, workspace_id, purpose, challenge_b64, rp_id, expected_origin,
			user_verification, passkey_name, expires_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ch.ID, ch.UserID, ch.WorkspaceID, ch.Purpose, ch.ChallengeB64, ch.RPID, ch.ExpectedOrigin,
		ch.UserVerification, ch.PasskeyName, ch.ExpiresAt, ch.CreatedAt,
	)
	return err
}

// ConsumeWebAuthnChallenge loads and atomically deletes a single-use WebAuthn challenge, rejecting expired entries.
func (r *Repository) ConsumeWebAuthnChallenge(ctx context.Context, id, purpose string) (*WebAuthnChallenge, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, user_id, workspace_id, purpose, challenge_b64, rp_id, expected_origin,
		       user_verification, passkey_name, expires_at, created_at
		FROM auth_webauthn_challenges WHERE id = ? AND purpose = ?`, id, purpose)
	var ch WebAuthnChallenge
	err := row.Scan(
		&ch.ID, &ch.UserID, &ch.WorkspaceID, &ch.Purpose, &ch.ChallengeB64, &ch.RPID, &ch.ExpectedOrigin,
		&ch.UserVerification, &ch.PasskeyName, &ch.ExpiresAt, &ch.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	res, err := r.db.Exec(ctx, `DELETE FROM auth_webauthn_challenges WHERE id = ?`, ch.ID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	exp, pErr := time.Parse(time.RFC3339, ch.ExpiresAt)
	if pErr != nil || !time.Now().UTC().Before(exp) {
		return nil, ErrNotFound
	}
	return &ch, nil
}

func (r *Repository) CreateOTPChallenge(ctx context.Context, ch *OTPChallenge) error {
	if ch.ID == "" {
		ch.ID = uuid.NewString()
	}
	now := nowRFC3339()
	if ch.CreatedAt == "" {
		ch.CreatedAt = now
	}
	if ch.SentAt == "" {
		ch.SentAt = now
	}
	if ch.MaxAttempts <= 0 {
		ch.MaxAttempts = 5
	}
	// Invalidate prior active OTP challenges for the same user & purpose.
	_, _ = r.db.Exec(ctx, `
		UPDATE auth_otp_challenges SET consumed_at = ? WHERE user_id = ? AND purpose = ? AND consumed_at = ''`,
		"superseded:"+now, ch.UserID, ch.Purpose)
	_, err := r.db.Exec(ctx, `
		INSERT INTO auth_otp_challenges (
			id, user_id, workspace_id, purpose, code_hash, attempts, max_attempts,
			expires_at, consumed_at, sent_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?)`,
		ch.ID, ch.UserID, ch.WorkspaceID, ch.Purpose, ch.CodeHash, ch.Attempts, ch.MaxAttempts,
		ch.ExpiresAt, ch.SentAt, ch.CreatedAt,
	)
	return err
}

func (r *Repository) GetLatestActiveOTPChallenge(ctx context.Context, userID, purpose string) (*OTPChallenge, error) {
	row := r.db.QueryRow(ctx, `
		SELECT id, user_id, workspace_id, purpose, code_hash, attempts, max_attempts,
		       expires_at, consumed_at, sent_at, created_at
		FROM auth_otp_challenges
		WHERE user_id = ? AND purpose = ? AND consumed_at = ''
		ORDER BY created_at DESC LIMIT 1`, userID, purpose)
	var ch OTPChallenge
	err := row.Scan(
		&ch.ID, &ch.UserID, &ch.WorkspaceID, &ch.Purpose, &ch.CodeHash, &ch.Attempts, &ch.MaxAttempts,
		&ch.ExpiresAt, &ch.ConsumedAt, &ch.SentAt, &ch.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &ch, nil
}

func (r *Repository) GetLastOTPSentAt(ctx context.Context, userID string) (time.Time, bool, error) {
	var raw string
	err := r.db.QueryRow(ctx, `
		SELECT sent_at FROM auth_otp_challenges WHERE user_id = ? ORDER BY sent_at DESC LIMIT 1`, userID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	ts, pErr := time.Parse(time.RFC3339, raw)
	if pErr != nil {
		return time.Time{}, false, nil
	}
	return ts, true, nil
}

func (r *Repository) CountRecentOTPChallenges(ctx context.Context, userID string, since time.Time) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `
		SELECT COUNT(1) FROM auth_otp_challenges WHERE user_id = ? AND sent_at >= ?`,
		userID, since.UTC().Format(time.RFC3339)).Scan(&n)
	return n, err
}

// ReserveOTPChallengeAttempt atomically reserves a verification attempt slot before comparing
// the OTP hash, preventing concurrent requests from exceeding maxAttempts.
func (r *Repository) ReserveOTPChallengeAttempt(ctx context.Context, id string, maxAttempts int) (attempt int, allowed bool, err error) {
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	res, err := r.db.Exec(ctx,
		`UPDATE auth_otp_challenges SET attempts = attempts + 1 WHERE id = ? AND consumed_at = '' AND attempts < ?`,
		id, maxAttempts,
	)
	if err != nil {
		return 0, false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return 0, false, nil
	}
	if err := r.db.QueryRow(ctx, `SELECT attempts FROM auth_otp_challenges WHERE id = ?`, id).Scan(&attempt); err != nil {
		return 0, false, err
	}
	return attempt, true, nil
}

// BurnOTPChallenge permanently invalidates an unconsumed OTP challenge (e.g., on expiry or max attempts).
func (r *Repository) BurnOTPChallenge(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `UPDATE auth_otp_challenges SET consumed_at = ? WHERE id = ? AND consumed_at = ''`,
		"burned:"+nowRFC3339(), id)
	return err
}

func (r *Repository) IncrementOTPChallengeAttempts(ctx context.Context, id string, maxAttempts int) (int, error) {
	if _, err := r.db.Exec(ctx, `UPDATE auth_otp_challenges SET attempts = attempts + 1 WHERE id = ?`, id); err != nil {
		return 0, err
	}
	var attempts int
	if err := r.db.QueryRow(ctx, `SELECT attempts FROM auth_otp_challenges WHERE id = ?`, id).Scan(&attempts); err != nil {
		return 0, err
	}
	if maxAttempts > 0 && attempts >= maxAttempts {
		_, _ = r.db.Exec(ctx, `UPDATE auth_otp_challenges SET consumed_at = ? WHERE id = ? AND consumed_at = ''`,
			"burned:"+nowRFC3339(), id)
	}
	return attempts, nil
}

func (r *Repository) ConsumeOTPChallenge(ctx context.Context, id string) (bool, error) {
	res, err := r.db.Exec(ctx, `UPDATE auth_otp_challenges SET consumed_at = ? WHERE id = ? AND consumed_at = ''`,
		nowRFC3339(), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (r *Repository) ResetUserMFA(ctx context.Context, userID, workspaceID string) error {
	if _, err := r.db.Exec(ctx, `DELETE FROM user_passkeys WHERE user_id = ?`, userID); err != nil {
		return err
	}
	if _, err := r.db.Exec(ctx, `DELETE FROM user_recovery_codes WHERE user_id = ?`, userID); err != nil {
		return err
	}
	if _, err := r.db.Exec(ctx, `DELETE FROM auth_otp_challenges WHERE user_id = ?`, userID); err != nil {
		return err
	}
	return r.UpsertUserMFASettings(ctx, &UserMFASettings{
		UserID:            userID,
		WorkspaceID:       workspaceID,
		EmailOTPEnabled:   false,
		PasskeyMFAEnabled: false,
	})
}

func (r *Repository) EnrichUsersMFAStatus(ctx context.Context, users []User) error {
	for i := range users {
		u := &users[i]
		pks, err := r.ListUserPasskeys(ctx, u.ID)
		if err == nil {
			u.PasskeyCount = len(pks)
		}
		if cfg, err := r.GetUserMFASettings(ctx, u.ID, u.WorkspaceID); err == nil && cfg != nil {
			u.EmailOTPEnabled = cfg.EmailOTPEnabled
			u.PasskeyMFAEnabled = cfg.PasskeyMFAEnabled && u.PasskeyCount > 0
		}
	}
	return nil
}
