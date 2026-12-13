package daemon

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestV223RemoteShellLogsAndSupportBundle(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ENABLE_REMOTE_SHELL", "1")
	cs, err := NewCacheServer(t.TempDir(), "127.0.0.1:123", nil)
	if err != nil {
		t.Fatalf("NewCacheServer: %v", err)
	}
	cs.RecordLog("info", "player", "booted signage player v2.23.0")
	h := authenticatedHelper(cs)

	// 1. Remote shell execution
	req := httptest.NewRequest(http.MethodPost, "/local/v1/shell/exec", strings.NewReader(`{"command":"echo whysignage-diag-ok","timeout_sec":5}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on shell/exec, got %d %s", rec.Code, rec.Body.String())
	}
	var execRes struct {
		ExitCode int    `json:"exit_code"`
		Stdout   string `json:"stdout"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &execRes)
	if execRes.ExitCode != 0 || !strings.Contains(execRes.Stdout, "whysignage-diag-ok") {
		t.Fatalf("unexpected shell exec output: %+v", execRes)
	}

	// 2. Policy toggle WHYSIGNAGE_DISABLE_REMOTE_SHELL=1 enforces 403
	t.Setenv("WHYSIGNAGE_DISABLE_REMOTE_SHELL", "1")
	reqBlocked := httptest.NewRequest(http.MethodPost, "/local/v1/shell/exec", strings.NewReader(`{"command":"echo blocked"}`))
	recBlocked := httptest.NewRecorder()
	h.ServeHTTP(recBlocked, reqBlocked)
	if recBlocked.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when WHYSIGNAGE_DISABLE_REMOTE_SHELL=1, got %d", recBlocked.Code)
	}

	// 3. Logs endpoint
	logReq := httptest.NewRequest(http.MethodGet, "/local/v1/logs?tail=50", nil)
	logRec := httptest.NewRecorder()
	h.ServeHTTP(logRec, logReq)
	if logRec.Code != http.StatusOK || !strings.Contains(logRec.Body.String(), "booted signage player v2.23.0") {
		t.Fatalf("unexpected logs output: %d %s", logRec.Code, logRec.Body.String())
	}

	// 4. Support bundle zip archive
	zipReq := httptest.NewRequest(http.MethodGet, "/local/v1/support-bundle.zip", nil)
	zipRec := httptest.NewRecorder()
	h.ServeHTTP(zipRec, zipReq)
	if zipRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on support-bundle.zip, got %d", zipRec.Code)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipRec.Body.Bytes()), int64(zipRec.Body.Len()))
	if err != nil {
		t.Fatalf("invalid support-bundle.zip: %v", err)
	}
	seen := map[string]bool{}
	for _, f := range zr.File {
		seen[f.Name] = true
	}
	for _, expected := range []string{"system_info.json", "telemetry.json", "ota_status.json", "watchdog.json", "logs.txt"} {
		if !seen[expected] {
			t.Fatalf("missing %s inside support-bundle.zip (got %v)", expected, seen)
		}
	}
}
