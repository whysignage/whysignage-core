package daemon

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func TestVerifyApplianceInitFileAndStatefulShell(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ENABLE_REMOTE_SHELL", "1")
	pub, priv, err := wscrypto.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatalf("GenerateEd25519KeyPair: %v", err)
	}
	env, err := protocol.SignApplianceInit(protocol.ApplianceInitPayload{
		ServerURL:       "https://signage.local",
		EnrollmentToken: "tok-usb-1",
		HostnamePrefix:  "kiosk-01",
		WifiSSID:        "CorpSignage",
		Timezone:        "Europe/Rome",
	}, priv)
	if err != nil {
		t.Fatalf("SignApplianceInit: %v", err)
	}

	tmpDir := t.TempDir()
	directPath := filepath.Join(tmpDir, "init-direct.json")
	rawDirect, _ := json.Marshal(env)
	_ = os.WriteFile(directPath, rawDirect, 0600)

	// Missing pinned public key must reject by default.
	if _, err := VerifyApplianceInitFile(directPath); err == nil {
		t.Fatal("expected unpinned provisioning to be rejected by default")
	}

	t.Setenv("WHYSIGNAGE_PROVISIONING_PUBKEY_B64", wscrypto.EncodeBase64(pub))

	ver, err := VerifyApplianceInitFile(directPath)
	if err != nil || ver.Payload.HostnamePrefix != "kiosk-01" || ver.Payload.WifiSSID != "CorpSignage" {
		t.Fatalf("VerifyApplianceInitFile failed: %+v err=%v", ver, err)
	}

	wrappedPath := filepath.Join(tmpDir, "init-wrapped.json")
	rawWrapped, _ := json.Marshal(map[string]any{"envelope": env, "payload": ver.Payload})
	_ = os.WriteFile(wrappedPath, rawWrapped, 0600)
	if _, wErr := VerifyApplianceInitFile(wrappedPath); wErr != nil {
		t.Fatalf("wrapped VerifyApplianceInitFile failed: %v", wErr)
	}

	tampered := env
	tampered.SignatureB64 = wscrypto.EncodeBase64(make([]byte, 64))
	tamperedPath := filepath.Join(tmpDir, "init-bad.json")
	rawBad, _ := json.Marshal(tampered)
	_ = os.WriteFile(tamperedPath, rawBad, 0600)
	if _, bErr := VerifyApplianceInitFile(tamperedPath); bErr == nil {
		t.Fatal("expected tampered init envelope signature rejection")
	}

	cs, err := NewCacheServer(tmpDir, "", nil)
	if err != nil {
		t.Fatalf("NewCacheServer: %v", err)
	}
	subDir := filepath.Join(tmpDir, "workspace-sub")
	_ = os.MkdirAll(subDir, 0755)

	req1 := httptest.NewRequest(http.MethodPost, "/local/shell/exec", bytes.NewReader([]byte(`{"session_id":"s1","command":"cd `+subDir+`"}`)))
	rec1 := httptest.NewRecorder()
	cs.handleShellExec(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("shell cd failed: %d %s", rec1.Code, rec1.Body.String())
	}

	req2 := httptest.NewRequest(http.MethodPost, "/local/shell/exec", bytes.NewReader([]byte(`{"session_id":"s1","command":"pwd"}`)))
	rec2 := httptest.NewRecorder()
	cs.handleShellExec(rec2, req2)
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), "workspace-sub") {
		t.Fatalf("expected persisted cwd in session s1, got %d %s", rec2.Code, rec2.Body.String())
	}
}

func TestV2545NewCacheServerPrePinsHybridKeysFromApplianceInit(t *testing.T) {
	kp, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	bundle := kp.Bundle("srv_prov_hybrid_k1")
	env, err := protocol.SignApplianceInitHybrid(protocol.ApplianceInitPayload{
		ServerID:        "srv-prov-pqc",
		ServerURL:       "https://signage.example.com",
		EnrollmentToken: "tok-pqc-usb-1",
		HostnamePrefix:  "kiosk-pqc",
		ReadOnlyRootFS:  true,
	}, kp, bundle.KeyID, 1)
	if err != nil {
		t.Fatalf("SignApplianceInitHybrid: %v", err)
	}

	tmpDir := t.TempDir()
	initPath := filepath.Join(tmpDir, "whysignage-init.json")
	raw, _ := json.Marshal(env)
	if err := os.WriteFile(initPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WHYSIGNAGE_INIT_FILE", initPath)
	t.Setenv("WHYSIGNAGE_PROVISIONING_PUBKEY_B64", wscrypto.EncodeBase64(kp.EdPub))

	cs, err := NewCacheServer(tmpDir, "", nil)
	if err != nil {
		t.Fatalf("NewCacheServer: %v", err)
	}
	st := cs.OTA().Status()
	if st.PinnedServerEd25519B64 != bundle.Ed25519PubB64u ||
		st.PinnedServerMLDSA65B64 != bundle.MLDSA65PubB64u ||
		st.PinnedServerKeyID != bundle.KeyID ||
		st.MinCryptoProfile != pqc.ProfileHybridV2 {
		t.Fatalf("expected Supervisor to pre-pin full Hybrid v2 bundle from provisioning, got %+v", st)
	}
}
