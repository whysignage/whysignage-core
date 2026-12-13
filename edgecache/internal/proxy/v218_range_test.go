package proxy_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/whysignage/whysignage-core/edgecache/internal/proxy"
)

func TestEdgeCacheSupportsRange206AndETag304(t *testing.T) {
	payload := []byte("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ")
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])

	upstreamHits := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-WhySignage-Authorize-Only") == "1" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		upstreamHits++
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write(payload)
	}))
	defer upstream.Close()

	ec, err := proxy.New(t.TempDir(), upstream.URL, 0)
	if err != nil {
		t.Fatal(err)
	}
	edgeSrv := httptest.NewServer(ec.Handler())
	defer edgeSrv.Close()

	blobURL := edgeSrv.URL + "/api/v1/device/blobs/" + digest

	// 1. Cold miss seeds CAS
	resp1, err := http.Get(blobURL)
	if err != nil {
		t.Fatal(err)
	}
	body1, _ := io.ReadAll(resp1.Body)
	_ = resp1.Body.Close()
	if resp1.StatusCode != http.StatusOK || !bytes.Equal(body1, payload) || resp1.Header.Get("X-WhySignage-Cache") != "MISS" {
		t.Fatalf("expected cold MISS 200, got code=%d cache=%q", resp1.StatusCode, resp1.Header.Get("X-WhySignage-Cache"))
	}

	// 2. Warm HTTP Range request -> 206 Partial Content from CAS without hitting upstream
	reqRange, _ := http.NewRequest(http.MethodGet, blobURL, nil)
	reqRange.Header.Set("Range", "bytes=4-11")
	respRange, err := http.DefaultClient.Do(reqRange)
	if err != nil {
		t.Fatal(err)
	}
	rangeBody, _ := io.ReadAll(respRange.Body)
	_ = respRange.Body.Close()
	if respRange.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d", respRange.StatusCode)
	}
	if string(rangeBody) != "456789AB" {
		t.Fatalf("expected slice 456789AB, got %q", string(rangeBody))
	}
	if respRange.Header.Get("X-WhySignage-Cache") != "HIT" || respRange.Header.Get("ETag") != `"`+digest+`"` {
		t.Fatalf("unexpected headers on 206: cache=%q etag=%q", respRange.Header.Get("X-WhySignage-Cache"), respRange.Header.Get("ETag"))
	}

	// 3. Conditional ETag request -> 304 Not Modified
	req304, _ := http.NewRequest(http.MethodGet, blobURL, nil)
	req304.Header.Set("If-None-Match", `"`+digest+`"`)
	resp304, err := http.DefaultClient.Do(req304)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp304.Body.Close()
	if resp304.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified on matching ETag, got %d", resp304.StatusCode)
	}
	if upstreamHits != 1 {
		t.Fatalf("expected only 1 upstream fetch, got %d", upstreamHits)
	}
}
