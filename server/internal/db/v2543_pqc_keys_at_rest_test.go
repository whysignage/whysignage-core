package db

import (
	"context"
	"crypto/ed25519"
	"path/filepath"
	"strings"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
)

func TestV2543WorkspacePrivateKeysEncryptedAtRestAndLegacyMigration(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "v2543_keys_at_rest.db")
	database, err := Open(ctx, "sqlite://"+dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer database.Close()

	dedKEK := pqc.DeriveKEK([]byte("dedicated-v2543-kek-material-0123456789abcdef")) //gitleaks:allow
	repo := NewRepository(database)
	repo.SetKEK(dedKEK)

	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace: %v", err)
	}
	if ws.ServerPrivEd25519 == "" || ws.ServerPrivX25519 == "" {
		t.Fatal("expected in-memory unsealed Ed25519 and X25519 private keys on Workspace")
	}

	assertNoPlaintextInSQL := func(wsID string) (encEd, encX, encML string) {
		t.Helper()
		var plainEd, plainX string
		if err := database.QueryRow(ctx, `
			SELECT server_priv_ed25519, server_priv_x25519,
			       server_priv_ed25519_enc, server_priv_x25519_enc, server_priv_mldsa65_enc
			FROM workspaces WHERE id = ?`, wsID).Scan(&plainEd, &plainX, &encEd, &encX, &encML); err != nil {
			t.Fatalf("query raw workspace row: %v", err)
		}
		if plainEd != "" || plainX != "" {
			t.Fatalf("SECURITY FAILURE: plaintext private keys stored in SQL: plainEd=%q plainX=%q", plainEd, plainX)
		}
		for name, val := range map[string]string{
			"server_priv_ed25519_enc": encEd,
			"server_priv_x25519_enc":  encX,
			"server_priv_mldsa65_enc": encML,
		} {
			if !strings.HasPrefix(val, "enc:v1:") {
				t.Fatalf("expected %s to be AES-256-GCM sealed (enc:v1:), got %q", name, val)
			}
			// Must NOT open with the old static LegacyBootstrapKEK!
			if _, bErr := pqc.OpenSecret(pqc.LegacyBootstrapKEK(), val); bErr == nil {
				t.Fatalf("SECURITY FAILURE: %s decrypted with static LegacyBootstrapKEK", name)
			}
		}
		return encEd, encX, encML
	}

	// 1. Freshly created workspace must have ZERO plaintext private keys in SQL.
	assertNoPlaintextInSQL(ws.ID)

	// Reloading from SQL unseals Ed25519 and X25519 cleanly into memory.
	reloaded, err := repo.GetWorkspaceByID(ctx, ws.ID)
	if err != nil {
		t.Fatalf("GetWorkspaceByID: %v", err)
	}
	if reloaded.ServerPrivEd25519 != ws.ServerPrivEd25519 || reloaded.ServerPrivX25519 != ws.ServerPrivX25519 {
		t.Fatal("reloaded unsealed Ed25519/X25519 private keys do not match original")
	}

	// 2. Rotating hybrid keys MUST keep server_priv_ed25519 and server_priv_x25519 empty in SQL.
	rotated, rotCert, err := repo.RotateWorkspaceHybridKeys(ctx, ws.ID, dedKEK)
	if err != nil || rotCert == nil {
		t.Fatalf("RotateWorkspaceHybridKeys: err=%v cert=%v", err, rotCert)
	}
	assertNoPlaintextInSQL(ws.ID)
	if rotated.ServerPrivEd25519 == "" || rotated.ServerPrivEd25519 == ws.ServerPrivEd25519 {
		t.Fatal("expected rotated workspace to unseal new Ed25519 private key in memory")
	}

	// 3. Simulate upgrading a legacy v2.54.2 DB row (plaintext Ed25519/X25519 + JWT_SECRET-sealed ML-DSA seed).
	legacyJWT := []byte("legacy-jwt-secret-v2542-0123456789abcdef0123456789abcdef") //gitleaks:allow
	legacyJWTKEK := pqc.LegacyJWTSecretKEK(legacyJWT)
	legacyKP, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	legacyXPriv, _, err := wscrypto.GenerateX25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}
	legacyMLEnc, err := pqc.SealSecret(legacyJWTKEK, legacyKP.MLDSASeed[:])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(ctx, `
		UPDATE workspaces
		SET server_pub_ed25519 = ?,
		    server_priv_ed25519 = ?,
		    server_priv_x25519 = ?,
		    server_pub_mldsa65 = ?,
		    server_priv_mldsa65_enc = ?,
		    server_priv_ed25519_enc = '',
		    server_priv_x25519_enc = ''
		WHERE id = ?`,
		wscrypto.EncodeBase64(legacyKP.EdPub),
		wscrypto.EncodeBase64(legacyKP.EdPriv),
		wscrypto.EncodeBase64(legacyXPriv.Bytes()),
		pqc.EncodeBase64URL(legacyKP.MLDSAPub.Bytes()),
		legacyMLEnc,
		ws.ID,
	); err != nil {
		t.Fatalf("seed legacy row: %v", err)
	}

	// Run startup at-rest migration onto dedicated KEK passing LegacyJWTSecretKEK.
	if err := repo.MigrateWorkspaceKeysAtRest(ctx, legacyJWTKEK); err != nil {
		t.Fatalf("MigrateWorkspaceKeysAtRest: %v", err)
	}
	assertNoPlaintextInSQL(ws.ID)

	migrated, err := repo.GetWorkspaceByID(ctx, ws.ID)
	if err != nil {
		t.Fatalf("reload migrated workspace: %v", err)
	}
	if migrated.ServerPrivEd25519 != wscrypto.EncodeBase64(legacyKP.EdPriv) {
		t.Fatal("migrated Ed25519 private key mismatch")
	}
	if migrated.ServerPrivX25519 != wscrypto.EncodeBase64(legacyXPriv.Bytes()) {
		t.Fatal("migrated X25519 private key mismatch")
	}
	kpAfter, _, err := repo.EnsureWorkspaceHybridKeys(ctx, migrated, dedKEK)
	if err != nil {
		t.Fatalf("EnsureWorkspaceHybridKeys after migration: %v", err)
	}
	if !ed25519.PublicKey(kpAfter.EdPub).Equal(legacyKP.EdPub) || kpAfter.MLDSASeed != legacyKP.MLDSASeed {
		t.Fatal("migrated hybrid keypair does not match legacy keys")
	}
}
