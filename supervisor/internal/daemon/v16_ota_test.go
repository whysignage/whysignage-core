package daemon

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func TestSupervisorOTAApplyEndpoint(t *testing.T) {
	cs, err := NewCacheServer(t.TempDir(), "127.0.0.1:0", nil)
	if err != nil {
		t.Fatal(err)
	}
	h := authenticatedHelper(cs)

	pub, priv, err := wscrypto.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}
	wrongPub, _, err := wscrypto.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}

	bin := []byte("whysignage-player-v1.6.0-binary-payload")
	env, err := protocol.SignOTAManifest(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-160",
		Channel:      "stable",
		Version:      "1.6.0",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(bin),
		SizeBytes:    int64(len(bin)),
	}, priv)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Tampered / untrusted public key is rejected with 403
	badBody, _ := json.Marshal(map[string]any{
		"envelope":              env,
		"pinned_server_pub_b64": wscrypto.EncodeBase64(wrongPub),
		"binary_b64":            base64.StdEncoding.EncodeToString(bin),
	})
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, httptest.NewRequest(http.MethodPost, "/local/v1/ota/apply", bytes.NewReader(badBody)))
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on wrong server pubkey, got %d %s", badRec.Code, badRec.Body.String())
	}

	// 2. Valid signed OTA envelope promotes inactive slot_b to v1.6.0
	okBody, _ := json.Marshal(map[string]any{
		"envelope":              env,
		"pinned_server_pub_b64": wscrypto.EncodeBase64(pub),
		"binary_b64":            base64.StdEncoding.EncodeToString(bin),
	})
	okRec := httptest.NewRecorder()
	h.ServeHTTP(okRec, httptest.NewRequest(http.MethodPost, "/local/v1/ota/apply", bytes.NewReader(okBody)))
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid OTA apply, got %d %s", okRec.Code, okRec.Body.String())
	}

	stRec := httptest.NewRecorder()
	h.ServeHTTP(stRec, httptest.NewRequest(http.MethodGet, "/local/v1/ota/status", nil))
	if stRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /local/v1/ota/status, got %d", stRec.Code)
	}
	var st map[string]any
	_ = json.Unmarshal(stRec.Body.Bytes(), &st)
	if st["active_slot"] != "slot_b" || st["active_version"] != "1.6.0" {
		t.Fatalf("expected slot_b / 1.6.0 after OTA apply, got %+v", st)
	}
}

func TestOTAApplyHTTPHealthCheckRollback(t *testing.T) {
	cs, err := NewCacheServer(t.TempDir(), "127.0.0.1:0", nil)
	if err != nil {
		t.Fatal(err)
	}
	var checkedBin string
	cs.SetOTAHealthCheck(func(_ context.Context, binPath string) error {
		checkedBin = binPath
		return errors.New("boot check failed: exit status 1")
	})

	h := authenticatedHelper(cs)
	pub, priv, err := wscrypto.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}
	bin := []byte("bad-v214-ota-binary")
	env, err := protocol.SignOTAManifest(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-bad-214",
		Channel:      "stable",
		Version:      "2.14.0",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(bin),
		SizeBytes:    int64(len(bin)),
	}, priv)
	if err != nil {
		t.Fatal(err)
	}

	body, _ := json.Marshal(map[string]any{
		"envelope":              env,
		"pinned_server_pub_b64": wscrypto.EncodeBase64(pub),
		"binary_b64":            base64.StdEncoding.EncodeToString(bin),
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/local/v1/ota/apply", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with rollback metadata, got %d %s", rec.Code, rec.Body.String())
	}

	var res map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if checkedBin == "" {
		t.Fatal("expected OTA health check hook to be invoked with staged binary path")
	}
	if res["rolled_back"] != true || res["active_slot"] != "slot_a" {
		t.Fatalf("expected rolled_back=true and active_slot=slot_a, got %+v", res)
	}
}

func TestSupervisorOTAApplyHybridPQCEndpoint(t *testing.T) {
	cs, err := NewCacheServer(t.TempDir(), "127.0.0.1:0", nil)
	if err != nil {
		t.Fatal(err)
	}
	h := authenticatedHelper(cs)

	kp, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	bundle := kp.Bundle("srv_http_ota_1")

	bin := []byte("whysignage-player-v2.32.1-pqc-binary")
	env, err := protocol.SignOTAManifestHybrid(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-2321",
		Channel:      "stable",
		Version:      "2.32.1",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(bin),
		SizeBytes:    int64(len(bin)),
	}, kp, bundle.KeyID, 5, nil)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Apply valid hybrid PQC OTA via /local/v1/ota/apply
	okBody, _ := json.Marshal(map[string]any{
		"envelope":                       env,
		"pinned_server_pub_b64":          wscrypto.EncodeBase64(kp.EdPub),
		"pinned_server_pub_mldsa65_b64u": bundle.MLDSA65PubB64u,
		"pinned_server_key_id":           bundle.KeyID,
		"min_crypto_profile":             pqc.ProfileHybridV2,
		"binary_b64":                     base64.StdEncoding.EncodeToString(bin),
	})
	okRec := httptest.NewRecorder()
	h.ServeHTTP(okRec, httptest.NewRequest(http.MethodPost, "/local/v1/ota/apply", bytes.NewReader(okBody)))
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid hybrid PQC OTA apply, got %d %s", okRec.Code, okRec.Body.String())
	}

	// 2. Subsequent Ed25519-only downgrade attempt (even omitting ML-DSA field!) must be rejected with 403
	legacyEnv, _ := protocol.SignOTAManifest(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-downgrade-http",
		Channel:      "stable",
		Version:      "2.32.2",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(bin),
		SizeBytes:    int64(len(bin)),
	}, kp.EdPriv)
	downBody, _ := json.Marshal(map[string]any{
		"envelope":              legacyEnv,
		"pinned_server_pub_b64": wscrypto.EncodeBase64(kp.EdPub),
		"binary_b64":            base64.StdEncoding.EncodeToString(bin),
	})
	downRec := httptest.NewRecorder()
	h.ServeHTTP(downRec, httptest.NewRequest(http.MethodPost, "/local/v1/ota/apply", bytes.NewReader(downBody)))
	if downRec.Code != http.StatusForbidden {
		t.Fatalf("SECURITY FAILURE: expected 403 rejecting Ed25519-only OTA downgrade, got %d %s", downRec.Code, downRec.Body.String())
	}

	// 3. Local attacker passes their own Ed25519 + ML-DSA-65 keys & self-signed hybrid envelope -> MUST be rejected with 403!
	kpEvil, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	evilBundle := kpEvil.Bundle("srv_evil_ota_1")
	evilBin := []byte("attacker-trojan-player-binary")
	evilEnv, err := protocol.SignOTAManifestHybrid(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-evil-http",
		Channel:      "stable",
		Version:      "9.9.9",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(evilBin),
		SizeBytes:    int64(len(evilBin)),
	}, kpEvil, evilBundle.KeyID, 99, nil)
	if err != nil {
		t.Fatal(err)
	}
	evilBody, _ := json.Marshal(map[string]any{
		"envelope":                       evilEnv,
		"pinned_server_pub_b64":          wscrypto.EncodeBase64(kpEvil.EdPub),
		"pinned_server_pub_mldsa65_b64u": evilBundle.MLDSA65PubB64u,
		"pinned_server_key_id":           evilBundle.KeyID,
		"min_crypto_profile":             pqc.ProfileHybridV2,
		"binary_b64":                     base64.StdEncoding.EncodeToString(evilBin),
	})
	evilRec := httptest.NewRecorder()
	h.ServeHTTP(evilRec, httptest.NewRequest(http.MethodPost, "/local/v1/ota/apply", bytes.NewReader(evilBody)))
	if evilRec.Code != http.StatusForbidden {
		t.Fatalf("SECURITY FAILURE: expected 403 rejecting attacker-supplied OTA keys, got %d %s", evilRec.Code, evilRec.Body.String())
	}

	// 4. Subsequent legitimate OTA omitting pinned_server_pub_b64 (relying on Supervisor's persisted trust store) succeeds.
	bin2 := []byte("whysignage-player-v2.32.2-pqc-binary")
	env2, err := protocol.SignOTAManifestHybrid(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-2322",
		Channel:      "stable",
		Version:      "2.32.2",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(bin2),
		SizeBytes:    int64(len(bin2)),
	}, kp, bundle.KeyID, 6, nil)
	if err != nil {
		t.Fatal(err)
	}
	pinlessBody, _ := json.Marshal(map[string]any{
		"envelope":   env2,
		"binary_b64": base64.StdEncoding.EncodeToString(bin2),
	})
	pinlessRec := httptest.NewRecorder()
	h.ServeHTTP(pinlessRec, httptest.NewRequest(http.MethodPost, "/local/v1/ota/apply", bytes.NewReader(pinlessBody)))
	if pinlessRec.Code != http.StatusOK {
		t.Fatalf("expected 200 using Supervisor persisted trust store, got %d %s", pinlessRec.Code, pinlessRec.Body.String())
	}
}
