package proxy

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEdgeCacheLRUDiskBudgetEviction(t *testing.T) {
	blobA := []byte(strings.Repeat("A", 120))
	blobB := []byte(strings.Repeat("B", 120))
	blobC := []byte(strings.Repeat("C", 120))
	sumHex := func(b []byte) string {
		s := sha256.Sum256(b)
		return hex.EncodeToString(s[:])
	}
	shaA := sumHex(blobA)
	shaB := sumHex(blobB)
	shaC := sumHex(blobC)
	blobs := map[string][]byte{shaA: blobA, shaB: blobB, shaC: blobC}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for h, data := range blobs {
			if strings.HasSuffix(r.URL.Path, "/"+h) {
				_, _ = w.Write(data)
				return
			}
		}
		http.NotFound(w, r)
	}))
	defer upstream.Close()

	ec, err := New(t.TempDir(), upstream.URL, 0)
	if err != nil {
		t.Fatalf("EdgeCache New: %v", err)
	}
	// Budget allows 2 blobs (240 bytes) -> adding a 3rd evicts the least recently used blob
	ec.SetMaxCacheBytes(240)
	h := ec.Handler()

	fetch := func(sha string) string {
		resp, err := http.Get(httptest.NewServer(h).URL) // unused helper style avoided below
		_ = resp
		_ = err
		return ""
	}
	_ = fetch

	srv := httptest.NewServer(h)
	defer srv.Close()

	doGet := func(sha string) string {
		r, err := http.Get(srv.URL + "/api/v1/device/blobs/" + sha)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		_, _ = io.ReadAll(r.Body)
		return r.Header.Get("X-WhySignage-Cache")
	}

	if got := doGet(shaA); got != "MISS" {
		t.Fatalf("expected MISS for blob A, got %s", got)
	}
	if got := doGet(shaB); got != "MISS" {
		t.Fatalf("expected MISS for blob B, got %s", got)
	}
	// Touch A so B becomes least recently used
	if got := doGet(shaA); got != "HIT" {
		t.Fatalf("expected HIT for blob A, got %s", got)
	}
	// Insert C -> B must be evicted while A remains cached
	if got := doGet(shaC); got != "MISS" {
		t.Fatalf("expected MISS for blob C, got %s", got)
	}

	st := ec.Stats()
	if st.Evictions != 1 || st.CacheBytes != 240 {
		t.Fatalf("expected 1 eviction and 240 bytes stored, got %+v", st)
	}
	if got := doGet(shaA); got != "HIT" {
		t.Fatalf("expected blob A retained in LRU cache, got %s", got)
	}
	if got := doGet(shaB); got != "MISS" {
		t.Fatalf("expected evicted blob B to require MISS re-fetch, got %s", got)
	}

	mResp, err := http.Get(srv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer mResp.Body.Close()
	mRaw, _ := io.ReadAll(mResp.Body)
	if !strings.Contains(string(mRaw), "whysignage_edge_cache_evictions_total") ||
		!strings.Contains(string(mRaw), "whysignage_edge_cache_bytes_stored") {
		t.Fatalf("missing LRU prometheus metrics in:\n%s", string(mRaw))
	}
}
