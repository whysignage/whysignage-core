package daemon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestSupervisorServeBlobRangeETagAndTamperRejection(t *testing.T) {
	cs, err := NewCacheServer(t.TempDir(), "127.0.0.1:1123", nil)
	if err != nil {
		t.Fatalf("NewCacheServer: %v", err)
	}
	payload := bytes.Repeat([]byte("0123456789abcdef"), 8) // 128 bytes
	sum := sha256.Sum256(payload)
	shaHex := hex.EncodeToString(sum[:])

	meta, err := cs.cas.Put(context.Background(), bytes.NewReader(payload))
	if err != nil || meta.SHA256 != shaHex {
		t.Fatalf("cas.Put failed: meta=%+v err=%v", meta, err)
	}

	h := authenticatedHelper(cs)

	// 1. Full GET returns ETag & Accept-Ranges
	req := httptest.NewRequest(http.MethodGet, "/api/cache/blobs/"+shaHex, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}
	if rec.Header().Get("ETag") != `"`+shaHex+`"` {
		t.Fatalf("expected quoted sha256 ETag, got %q", rec.Header().Get("ETag"))
	}
	if rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("expected Accept-Ranges: bytes, got %q", rec.Header().Get("Accept-Ranges"))
	}

	// 2. Range GET returns 206 Partial Content
	rangeReq := httptest.NewRequest(http.MethodGet, "/api/cache/blobs/"+shaHex, nil)
	rangeReq.Header.Set("Range", "bytes=0-15")
	rangeRec := httptest.NewRecorder()
	h.ServeHTTP(rangeRec, rangeReq)
	if rangeRec.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d", rangeRec.Code)
	}
	if got := rangeRec.Body.String(); got != "0123456789abcdef" {
		t.Fatalf("unexpected ranged body: %q", got)
	}
	if cr := rangeRec.Header().Get("Content-Range"); cr != "bytes 0-15/128" {
		t.Fatalf("expected Content-Range bytes 0-15/128, got %q", cr)
	}

	// 3. Conditional If-None-Match returns 304 Not Modified
	condReq := httptest.NewRequest(http.MethodGet, "/api/cache/blobs/"+shaHex, nil)
	condReq.Header.Set("If-None-Match", `"`+shaHex+`"`)
	condRec := httptest.NewRecorder()
	h.ServeHTTP(condRec, condReq)
	if condRec.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", condRec.Code)
	}

	// 4. Tamper on disk still triggers 409 Conflict TAMPER_DETECTED and quarantine
	_ = os.Chmod(meta.Path, 0o600)
	if err := os.WriteFile(meta.Path, []byte("TAMPERED_CORRUPTION"), 0o600); err != nil {
		t.Fatalf("corrupt blob: %v", err)
	}
	tamperReq := httptest.NewRequest(http.MethodGet, "/api/cache/blobs/"+shaHex, nil)
	tamperRec := httptest.NewRecorder()
	h.ServeHTTP(tamperRec, tamperReq)
	if tamperRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on tampered blob, got %d %s", tamperRec.Code, tamperRec.Body.String())
	}
}
