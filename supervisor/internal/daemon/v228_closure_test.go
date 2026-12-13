package daemon

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlePTYOpenRespectsDisableRemoteShell(t *testing.T) {
	t.Setenv("WHYSIGNAGE_DISABLE_REMOTE_SHELL", "1")
	cs, err := NewCacheServer(t.TempDir(), "127.0.0.1:0", nil)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/local/v1/shell/pty/open", strings.NewReader(`{"rows":24,"cols":80}`))
	rec := httptest.NewRecorder()
	authenticatedHelper(cs).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when WHYSIGNAGE_DISABLE_REMOTE_SHELL=1, got %d (%s)", rec.Code, rec.Body.String())
	}
}
