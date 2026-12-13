package daemon

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
)

const fixtureHelperToken = "fixture-helper-authenticated-user"

func authenticatedHelper(cs *CacheServer) http.Handler {
	cs.SetHelperToken(fixtureHelperToken)
	inner := cs.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+fixtureHelperToken)
		inner.ServeHTTP(w, r)
	})
}

func TestSupervisorCacheAndPrePlaybackTamperGate(t *testing.T) {
	payload := []byte("clean-kiosk-video-payload")
	expectedHash := wscrypto.SHA256Bytes(payload)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer upstream.Close()

	dataDir := t.TempDir()
	cs, err := NewCacheServer(dataDir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	cs.cacheOrigin = upstream.URL
	h := authenticatedHelper(cs)

	// 1. Ensure blob downloads cleanly and passes SHA-256 verification
	body, _ := json.Marshal(map[string]string{
		"url":             upstream.URL + "/blob",
		"expected_sha256": expectedHash,
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/cache/ensure", bytes.NewReader(body)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on cache ensure, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Serve clean blob
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/api/cache/blobs/"+expectedHash, nil))
	if getRec.Code != http.StatusOK || !bytes.Equal(getRec.Body.Bytes(), payload) {
		t.Fatalf("expected clean blob 200, got %d", getRec.Code)
	}

	// 3. Simulate disk tampering on cached blob -> Pre-Playback Gate must block with 409 & quarantine
	meta, err := cs.cas.Stat(t.Context(), expectedHash)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(meta.Path, 0o600)
	if err := os.WriteFile(meta.Path, []byte("malicious-replacement"), 0o600); err != nil {
		t.Fatal(err)
	}

	tamperRec := httptest.NewRecorder()
	h.ServeHTTP(tamperRec, httptest.NewRequest(http.MethodGet, "/api/cache/blobs/"+expectedHash, nil))
	if tamperRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 TAMPER_DETECTED, got %d: %s", tamperRec.Code, tamperRec.Body.String())
	}
	var errResp map[string]string
	_ = json.Unmarshal(tamperRec.Body.Bytes(), &errResp)
	if errResp["error"] != "TAMPER_DETECTED" || errResp["quarantined_path"] == "" {
		t.Fatalf("unexpected tamper response: %+v", errResp)
	}
	if _, err := os.Stat(errResp["quarantined_path"]); err != nil {
		t.Fatalf("expected quarantined file to exist: %v", err)
	}
}

func TestSupervisorSystemRebootEndpoint(t *testing.T) {
	cs, err := NewCacheServer(t.TempDir(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	var calledMode string
	cs.SetRebootHook(func(mode string) error {
		calledMode = mode
		return nil
	})
	h := authenticatedHelper(cs)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/local/v1/system/reboot", bytes.NewReader([]byte(`{"mode":"os"}`)))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 on reboot, got %d %s", rec.Code, rec.Body.String())
	}
	if calledMode != "os" {
		t.Fatalf("expected hook called with mode=os, got %q", calledMode)
	}
	var out struct {
		Status   string `json:"status"`
		Mode     string `json:"mode"`
		Executed bool   `json:"executed"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Status != "reboot_scheduled" || out.Mode != "os" || !out.Executed {
		t.Fatalf("unexpected reboot response: %+v", out)
	}

	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, httptest.NewRequest(http.MethodPost, "/local/v1/system/reboot", bytes.NewReader([]byte(`{"mode":"invalid"}`))))
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid reboot mode, got %d", badRec.Code)
	}
}

func TestSupervisorAuthConfiguration(t *testing.T) {
	t.Setenv("WHYSIGNAGE_HELPER_TOKEN", "")
	cs, err := NewCacheServer(t.TempDir(), "127.0.0.1:123", nil)
	if err != nil {
		t.Fatal(err)
	}
	issued, err := cs.InitOrLoadHelperToken()
	if err != nil || len(issued) < 24 {
		t.Fatal("Supervisor did not issue a private token")
	}
	tokenAgain, err := cs.InitOrLoadHelperToken()
	if err != nil || tokenAgain != issued {
		t.Fatal("Supervisor changed an established token")
	}
	req := httptest.NewRequest(http.MethodGet, "/local/v1/logs", nil)
	req.Header.Set("Authorization", "Bearer "+issued)
	res := httptest.NewRecorder()
	cs.Handler().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("valid local credential rejected: %d", res.Code)
	}
}
