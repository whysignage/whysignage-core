package db

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/pqc"
)

func TestV249AuthMFARepositoryAndEncryptedSMTP(t *testing.T) {
	ctx := context.Background()
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "sqlite://" + filepath.Join(t.TempDir(), "v249_mfa.db")
	}
	database, err := Open(ctx, dbURL)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	repo := NewRepository(database)
	repo.SetKEK(pqc.DeriveKEK([]byte("v249-test-secret-key-32-bytes-minimum")))

	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	u := &User{
		WorkspaceID:  ws.ID,
		Email:        "mfa-repo-" + time.Now().UTC().Format("150405.000000") + "@whysignage.test",
		Name:         "MFA Repo Tester",
		PasswordHash: "stub-hash",
		Role:         "admin",
		Locale:       "it",
	}
	if err := repo.CreateUser(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}

	// 1. Encrypted SMTP password at rest
	smtpCfg := &WorkspaceSMTPConfig{
		WorkspaceID: ws.ID,
		Host:        "smtp.whysignage.test",
		Port:        "587",
		Username:    "mailer",
		Password:    "super-secret-smtp-pass",
		FromAddr:    "noreply@whysignage.test",
		Enabled:     true,
	}
	if err := repo.UpsertWorkspaceSMTPConfig(ctx, smtpCfg); err != nil {
		t.Fatalf("upsert smtp: %v", err)
	}
	var rawStoredPass string
	if err := database.QueryRow(ctx, `SELECT password FROM workspace_smtp_configs WHERE workspace_id = ?`, ws.ID).Scan(&rawStoredPass); err != nil {
		t.Fatalf("query raw smtp password: %v", err)
	}
	if !strings.HasPrefix(rawStoredPass, "enc:v1:") || strings.Contains(rawStoredPass, "super-secret-smtp-pass") {
		t.Fatalf("expected AES-256-GCM encrypted smtp password at rest, got %q", rawStoredPass)
	}
	loadedSMTP, err := repo.GetWorkspaceSMTPConfig(ctx, ws.ID)
	if err != nil || loadedSMTP.Password != "super-secret-smtp-pass" || !loadedSMTP.PasswordSet {
		t.Fatalf("expected decrypted smtp password round-trip, got cfg=%+v err=%v", loadedSMTP, err)
	}

	// 2. Passkey CRUD & usage tracking
	pk := &UserPasskey{
		UserID:         u.ID,
		WorkspaceID:    ws.ID,
		Name:           "MacBook Touch ID",
		CredentialID:   "cred-" + u.ID,
		PublicKeyB64:   "spki-b64",
		COSEAlg:        -7,
		SignCount:      1,
		AAGUID:         "00000000000000000000000000000000",
		Transports:     []string{"internal", "hybrid"},
		BackupEligible: true,
		BackupState:    true,
	}
	if err := repo.CreateUserPasskey(ctx, pk); err != nil {
		t.Fatalf("create passkey: %v", err)
	}
	if err := repo.RenameUserPasskey(ctx, pk.ID, u.ID, "Office MacBook"); err != nil {
		t.Fatalf("rename passkey: %v", err)
	}
	if err := repo.UpdateUserPasskeyUsage(ctx, pk.ID, 2, true); err != nil {
		t.Fatalf("update passkey usage: %v", err)
	}
	gotPK, err := repo.GetUserPasskeyByCredentialID(ctx, pk.CredentialID)
	if err != nil || gotPK.Name != "Office MacBook" || gotPK.SignCount != 2 || len(gotPK.Transports) != 2 || gotPK.LastUsedAt == "" {
		t.Fatalf("unexpected passkey state: %+v err=%v", gotPK, err)
	}

	// 3. MFA settings + EnrichUsersMFAStatus
	if err := repo.UpsertUserMFASettings(ctx, &UserMFASettings{
		UserID:            u.ID,
		WorkspaceID:       ws.ID,
		EmailOTPEnabled:   true,
		PasskeyMFAEnabled: true,
	}); err != nil {
		t.Fatalf("upsert mfa settings: %v", err)
	}
	users := []User{*u}
	if err := repo.EnrichUsersMFAStatus(ctx, users); err != nil {
		t.Fatalf("enrich users mfa status: %v", err)
	}
	if users[0].PasskeyCount != 1 || !users[0].EmailOTPEnabled || !users[0].PasskeyMFAEnabled {
		t.Fatalf("unexpected enriched MFA user: %+v", users[0])
	}

	// 4. Recovery codes single-use consumption
	if err := repo.ReplaceUserRecoveryCodes(ctx, u.ID, []string{"hash-1", "hash-2"}); err != nil {
		t.Fatalf("replace recovery codes: %v", err)
	}
	if ok, err := repo.ConsumeUserRecoveryCode(ctx, u.ID, "hash-1"); err != nil || !ok {
		t.Fatalf("expected recovery code consume ok, got ok=%v err=%v", ok, err)
	}
	if ok, err := repo.ConsumeUserRecoveryCode(ctx, u.ID, "hash-1"); err != nil || ok {
		t.Fatalf("expected replay recovery code rejected, got ok=%v err=%v", ok, err)
	}
	if rem, err := repo.CountUnusedRecoveryCodes(ctx, u.ID); err != nil || rem != 1 {
		t.Fatalf("expected 1 remaining recovery code, got %d err=%v", rem, err)
	}

	// 5. Single-use WebAuthn challenge
	wch := &WebAuthnChallenge{
		UserID:           u.ID,
		WorkspaceID:      ws.ID,
		Purpose:          "register",
		ChallengeB64:     "chal-" + u.ID,
		RPID:             "localhost",
		ExpectedOrigin:   "http://localhost:8080",
		UserVerification: "preferred",
		ExpiresAt:        time.Now().UTC().Add(5 * time.Minute).Format(time.RFC3339),
	}
	if err := repo.CreateWebAuthnChallenge(ctx, wch); err != nil {
		t.Fatalf("create webauthn challenge: %v", err)
	}
	consumed, err := repo.ConsumeWebAuthnChallenge(ctx, wch.ID, "register")
	if err != nil || consumed.ChallengeB64 != wch.ChallengeB64 {
		t.Fatalf("consume webauthn challenge failed: %+v err=%v", consumed, err)
	}
	if _, err := repo.ConsumeWebAuthnChallenge(ctx, wch.ID, "register"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound on replay webauthn challenge, got %v", err)
	}

	// 6. OTP challenge attempts + burn
	och := &OTPChallenge{
		UserID:      u.ID,
		WorkspaceID: ws.ID,
		Purpose:     "login_mfa",
		CodeHash:    "otp-hash-1",
		MaxAttempts: 2,
		ExpiresAt:   time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339),
	}
	if err := repo.CreateOTPChallenge(ctx, och); err != nil {
		t.Fatalf("create otp challenge: %v", err)
	}
	if n, err := repo.IncrementOTPChallengeAttempts(ctx, och.ID, 2); err != nil || n != 1 {
		t.Fatalf("expected attempt 1, got %d err=%v", n, err)
	}
	if n, err := repo.IncrementOTPChallengeAttempts(ctx, och.ID, 2); err != nil || n != 2 {
		t.Fatalf("expected attempt 2, got %d err=%v", n, err)
	}
	if _, err := repo.GetLatestActiveOTPChallenge(ctx, u.ID, "login_mfa"); err != ErrNotFound {
		t.Fatalf("expected burned OTP challenge to be inactive, got %v", err)
	}

	// 7. Admin MFA Reset
	if err := repo.ResetUserMFA(ctx, u.ID, ws.ID); err != nil {
		t.Fatalf("reset user mfa: %v", err)
	}
	pksAfter, _ := repo.ListUserPasskeys(ctx, u.ID)
	cfgAfter, _ := repo.GetUserMFASettings(ctx, u.ID, ws.ID)
	remAfter, _ := repo.CountUnusedRecoveryCodes(ctx, u.ID)
	if len(pksAfter) != 0 || cfgAfter.EmailOTPEnabled || cfgAfter.PasskeyMFAEnabled || remAfter != 0 {
		t.Fatalf("expected clean MFA reset, got pks=%d cfg=%+v rem=%d", len(pksAfter), cfgAfter, remAfter)
	}
}
