package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/api"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

// TestV2544PairingPQCFFIAvailableWarningAndRequireHybridRejection verifies that:
//  1. A player reporting capabilities.pqc_ffi_available=false is persisted, triggers a warning
//     audit log (DEVICE_PQC_FFI_UNAVAILABLE), and is surfaced in GET /api/v1/system/pqc-status.
//  2. Contradictory requests (pqc_ffi_available=false with hybrid-v2 key/profile) are rejected.
//  3. When REQUIRE_PQC_HYBRID=true, pairing with pqc_ffi_available=false is explicitly rejected.
func TestV2544PairingPQCFFIAvailableWarningAndRequireHybridRejection(t *testing.T) {
	t.Setenv("REQUIRE_PQC_HYBRID", "false")

	h, repo, ws := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	// Open pairing window so pair requests are processed rather than decoyed.
	openRec := doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", adminToken, map[string]any{
		"open_minutes": 10,
	})
	if openRec.Code != http.StatusOK {
		t.Fatalf("open pairing window failed: %d %s", openRec.Code, openRec.Body.String())
	}

	// 1. Player pairs with pqc_ffi_available=false under default (REQUIRE_PQC_HYBRID=false) -> queued + warning persisted.
	pub1, _, err := wscrypto.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}
	pub1B64 := wscrypto.EncodeBase64(pub1)
	pairRec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         ws.ServerID,
		Hostname:         "kiosk-missing-ffi",
		OSType:           "android",
		Resolution:       "1920x1080",
		AppVersion:       "2.32.1",
		DevicePubEd25519: pub1B64,
		CodeCommitment:   wscrypto.ComputeCodeCommitment("123456", pub1B64),
		Capabilities: map[string]any{
			"pqc_ffi_available": false,
			"pqc_hybrid_v2":     false,
		},
	})
	if pairRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted pairing with pqc_ffi_available=false when REQUIRE_PQC_HYBRID=false, got %d %s", pairRec.Code, pairRec.Body.String())
	}

	// Verify GET /api/v1/system/pqc-status exposes the missing FFI warning and device details.
	statusRec := doJSON(t, h, http.MethodGet, "/api/v1/system/pqc-status", adminToken, nil)
	if statusRec.Code != http.StatusOK {
		t.Fatalf("pqc-status failed: %d %s", statusRec.Code, statusRec.Body.String())
	}
	var statusResp struct {
		PQCFFIMissingCount   int                      `json:"pqc_ffi_missing_count"`
		PQCFFIMissingDevices []db.PQCFFIWarningDevice `json:"pqc_ffi_missing_devices"`
		Warnings             []string                 `json:"warnings"`
	}
	if err := json.Unmarshal(statusRec.Body.Bytes(), &statusResp); err != nil {
		t.Fatalf("decode pqc-status: %v", err)
	}
	if statusResp.PQCFFIMissingCount != 1 || len(statusResp.PQCFFIMissingDevices) != 1 {
		t.Fatalf("expected 1 missing FFI device in pqc-status, got count=%d devices=%+v", statusResp.PQCFFIMissingCount, statusResp.PQCFFIMissingDevices)
	}
	if statusResp.PQCFFIMissingDevices[0].Name != "kiosk-missing-ffi" {
		t.Fatalf("unexpected missing FFI device name: %+v", statusResp.PQCFFIMissingDevices[0])
	}
	if len(statusResp.Warnings) == 0 || !strings.Contains(statusResp.Warnings[0], "pqc_ffi_available=false") {
		t.Fatalf("expected warning mentioning pqc_ffi_available=false, got %+v", statusResp.Warnings)
	}

	// Verify DEVICE_PQC_FFI_UNAVAILABLE audit log with warning severity was recorded.
	logs, err := repo.ListAuditLogs(context.Background(), ws.ID, 50)
	if err != nil {
		t.Fatalf("ListAuditLogs: %v", err)
	}
	foundAudit := false
	for _, entry := range logs {
		if entry.Action == "DEVICE_PQC_FFI_UNAVAILABLE" && entry.Severity == "warning" {
			foundAudit = true
			break
		}
	}
	if !foundAudit {
		t.Fatalf("expected DEVICE_PQC_FFI_UNAVAILABLE warning audit log, found %d logs", len(logs))
	}

	// 2. Contradictory request (pqc_ffi_available=false while claiming hybrid-v2) MUST be rejected.
	kpContradict, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	contraPubB64 := wscrypto.EncodeBase64(kpContradict.EdPub)
	contraRec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         ws.ServerID,
		Hostname:         "kiosk-contradict",
		OSType:           "android",
		DevicePubEd25519: contraPubB64,
		DevicePubMLDSA65: pqc.EncodeBase64URL(kpContradict.MLDSAPub.Bytes()),
		CryptoProfile:    pqc.ProfileHybridV2,
		CodeCommitment:   wscrypto.ComputeCodeCommitment("654321", contraPubB64),
		Capabilities: map[string]any{
			"pqc_ffi_available": false,
		},
	})
	if contraRec.Code != http.StatusBadRequest {
		t.Fatalf("SECURITY FAILURE: expected 400 rejecting contradictory hybrid-v2 pairing with pqc_ffi_available=false, got %d %s", contraRec.Code, contraRec.Body.String())
	}

	// 3. When REQUIRE_PQC_HYBRID=true, pairing with pqc_ffi_available=false MUST be rejected with explicit error.
	t.Setenv("REQUIRE_PQC_HYBRID", "true")
	pub2, _, err := wscrypto.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}
	pub2B64 := wscrypto.EncodeBase64(pub2)
	reqHybridRec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         ws.ServerID,
		Hostname:         "kiosk-strict-rejected",
		OSType:           "android",
		DevicePubEd25519: pub2B64,
		CodeCommitment:   wscrypto.ComputeCodeCommitment("999111", pub2B64),
		Capabilities: map[string]any{
			"pqc_ffi_available": false,
		},
	})
	if reqHybridRec.Code != http.StatusBadRequest {
		t.Fatalf("SECURITY FAILURE: expected 400 rejection when REQUIRE_PQC_HYBRID=true and pqc_ffi_available=false, got %d %s", reqHybridRec.Code, reqHybridRec.Body.String())
	}
	if !strings.Contains(reqHybridRec.Body.String(), "pqc_ffi_available=false") {
		t.Fatalf("expected explicit pqc_ffi_available=false rejection message, got %d %s", reqHybridRec.Code, reqHybridRec.Body.String())
	}
}

// TestV2544StartupResolvedKEKImmuneToMidFlightKeyFileDeletion verifies that api.Server caches
// the startup-resolved KEK in s.kek (inherited from repo.SetKEK) instead of re-reading
// WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE via pqc.DeriveKEK(s.jwtSecret) on every request.
func TestV2544StartupResolvedKEKImmuneToMidFlightKeyFileDeletion(t *testing.T) {
	ctx := context.Background()
	kekFile := filepath.Join(t.TempDir(), "server.kek")
	// Dedicated 64-char hex KEK distinct from jwtSecret.
	const dedicatedKEKHex = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" //gitleaks:allow
	if err := os.WriteFile(kekFile, []byte(dedicatedKEKHex+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WHYSIGNAGE_KEY_ENCRYPTION_KEY", "")
	t.Setenv("WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE", kekFile)

	jwtSecret := []byte("test-jwt-secret-distinct-from-dedicated-kek-2544")
	serverKEK, _, err := pqc.ResolveServerKEK(jwtSecret, false)
	if err != nil {
		t.Fatalf("ResolveServerKEK: %v", err)
	}
	jwtFallbackKEK := pqc.DeriveKEK(jwtSecret)
	// Confirm serverKEK is currently derived from kekFile, and compute pure JWT fallback KEK after file removal.
	database, err := db.Open(ctx, "sqlite://:memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })

	repo := db.NewRepository(database)
	repo.SetKEK(serverKEK)
	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cas, err := storage.NewLocalCAS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := api.NewServer(repo, cas, jwtSecret, nil)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)

	// Delete the KEK file mid-flight! Any handler still calling pqc.DeriveKEK(s.jwtSecret)
	// would silently fall back to JWT_SECRET and fail to decrypt or seal under the wrong KEK.
	if err := os.Remove(kekFile); err != nil {
		t.Fatalf("remove kekFile: %v", err)
	}
	jwtOnlyKEK := pqc.DeriveKEK(jwtSecret)
	if jwtOnlyKEK == serverKEK || jwtFallbackKEK != serverKEK {
		t.Fatalf("sanity check failed: expected dedicated file KEK to differ from JWT fallback KEK")
	}

	// 1. GET /api/v1/system/pqc-status must still succeed using startup-resolved s.kek.
	statusRec := doJSON(t, h, http.MethodGet, "/api/v1/system/pqc-status", adminToken, nil)
	if statusRec.Code != http.StatusOK {
		t.Fatalf("pqc-status failed after mid-flight KEK file removal: %d %s", statusRec.Code, statusRec.Body.String())
	}

	// 2. POST /api/v1/workspace/rotate-keys must rotate & re-seal using startup-resolved s.kek (NOT JWT fallback!).
	rotRec := doJSON(t, h, http.MethodPost, "/api/v1/workspace/rotate-keys", adminToken, nil)
	if rotRec.Code != http.StatusOK {
		t.Fatalf("rotate-keys failed after mid-flight KEK file removal: %d %s", rotRec.Code, rotRec.Body.String())
	}

	// 3. Verify the rotated encrypted private key columns in DB open strictly with serverKEK and NOT with jwtOnlyKEK.
	var encEd, encML string
	if err := database.QueryRow(ctx, `SELECT server_priv_ed25519_enc, server_priv_mldsa65_enc FROM workspaces WHERE id = ?`, ws.ID).Scan(&encEd, &encML); err != nil {
		t.Fatalf("query rotated workspace keys: %v", err)
	}
	if _, err := pqc.OpenSecret(serverKEK, encEd); err != nil {
		t.Fatalf("rotated Ed25519 key did not decrypt under startup serverKEK: %v", err)
	}
	if _, err := pqc.OpenSecret(serverKEK, encML); err != nil {
		t.Fatalf("rotated ML-DSA-65 key did not decrypt under startup serverKEK: %v", err)
	}
	if _, err := pqc.OpenSecret(jwtOnlyKEK, encEd); err == nil {
		t.Fatal("SECURITY FAILURE: rotated Ed25519 key silently fell back to JWT_SECRET KEK")
	}
	if _, err := pqc.OpenSecret(jwtOnlyKEK, encML); err == nil {
		t.Fatal("SECURITY FAILURE: rotated ML-DSA-65 key silently fell back to JWT_SECRET KEK")
	}
}
