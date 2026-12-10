package db

import (
	"context"
	"testing"
	"time"
)

func TestV250AuthPolicySessionVersionAndTokens(t *testing.T) {
	ctx := context.Background()
	database, err := Open(ctx, "sqlite://:memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	repo := NewRepository(database)
	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("workspace: %v", err)
	}
	u := &User{
		WorkspaceID:  ws.ID,
		Email:        "alice@example.com",
		Name:         "Alice",
		PasswordHash: "stub",
		Role:         "admin",
		Locale:       "it",
	}
	if err := repo.CreateUser(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}

	// Default policy: password reset ON, self-registration OFF, role viewer.
	pol, err := repo.GetWorkspaceAuthPolicy(ctx, ws.ID)
	if err != nil || !pol.AllowPasswordReset || pol.AllowUserRegistration || pol.RegistrationDefaultRole != "viewer" {
		t.Fatalf("unexpected default policy: %+v err=%v", pol, err)
	}

	pol.AllowPasswordReset = false
	pol.AllowUserRegistration = true
	pol.RegistrationDefaultRole = "editor"
	if err := repo.UpsertWorkspaceAuthPolicy(ctx, pol); err != nil {
		t.Fatalf("upsert policy: %v", err)
	}
	gotPol, err := repo.GetWorkspaceAuthPolicy(ctx, ws.ID)
	if err != nil || gotPol.AllowPasswordReset || !gotPol.AllowUserRegistration || gotPol.RegistrationDefaultRole != "editor" {
		t.Fatalf("unexpected saved policy: %+v err=%v", gotPol, err)
	}

	// Session version starts at 0 and bumps monotonically.
	if sv, err := repo.GetUserSessionVersion(ctx, u.ID); err != nil || sv != 0 {
		t.Fatalf("initial session version = %d err=%v", sv, err)
	}
	if sv1, err := repo.BumpUserSessionVersion(ctx, u.ID); err != nil || sv1 != 1 {
		t.Fatalf("first bump = %d err=%v", sv1, err)
	}
	if sv2, err := repo.BumpUserSessionVersion(ctx, u.ID); err != nil || sv2 != 2 {
		t.Fatalf("second bump = %d err=%v", sv2, err)
	}

	// Password reset token: supersede old token, consume once, reject replay & expiry.
	if err := repo.CreatePasswordResetToken(ctx, &PasswordResetToken{
		UserID:      u.ID,
		WorkspaceID: ws.ID,
		TokenHash:   "hash-old",
		InitiatedBy: "self",
		ExpiresAt:   time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("create old reset token: %v", err)
	}
	if err := repo.CreatePasswordResetToken(ctx, &PasswordResetToken{
		UserID:      u.ID,
		WorkspaceID: ws.ID,
		TokenHash:   "hash-new",
		InitiatedBy: "self",
		ExpiresAt:   time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("create new reset token: %v", err)
	}
	if _, err := repo.ConsumePasswordResetToken(ctx, "hash-old"); err != ErrNotFound {
		t.Fatalf("superseded token should fail, got err=%v", err)
	}
	consumed, err := repo.ConsumePasswordResetToken(ctx, "hash-new")
	if err != nil || consumed.UserID != u.ID {
		t.Fatalf("consume valid token failed: %+v err=%v", consumed, err)
	}
	if _, err := repo.ConsumePasswordResetToken(ctx, "hash-new"); err != ErrNotFound {
		t.Fatalf("replayed token should fail, got err=%v", err)
	}

	// Expired password reset token rejected.
	if err := repo.CreatePasswordResetToken(ctx, &PasswordResetToken{
		UserID:      u.ID,
		WorkspaceID: ws.ID,
		TokenHash:   "hash-exp",
		InitiatedBy: "admin",
		ExpiresAt:   time.Now().UTC().Add(-1 * time.Minute).Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("create expired token: %v", err)
	}
	if _, err := repo.ConsumePasswordResetToken(ctx, "hash-exp"); err != ErrNotFound {
		t.Fatalf("expired token should fail, got err=%v", err)
	}

	// User registration token: single-use & clamps unsafe role to viewer.
	if err := repo.CreateUserRegistrationToken(ctx, &UserRegistrationToken{
		WorkspaceID: ws.ID,
		Email:       "NewUser@Example.com",
		Name:        "New User",
		Locale:      "en",
		Role:        "admin",
		TokenHash:   "reg-hash-1",
		ExpiresAt:   time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("create registration token: %v", err)
	}
	regTok, err := repo.ConsumeUserRegistrationToken(ctx, "reg-hash-1")
	if err != nil || regTok.Email != "newuser@example.com" || regTok.Role != "viewer" {
		t.Fatalf("unexpected registration token: %+v err=%v", regTok, err)
	}
	if _, err := repo.ConsumeUserRegistrationToken(ctx, "reg-hash-1"); err != ErrNotFound {
		t.Fatalf("replayed registration token should fail, got err=%v", err)
	}
}
