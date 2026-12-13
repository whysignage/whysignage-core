package proxy

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestEdgeCacheMissHitAndSingleflight(t *testing.T) {
	payload := []byte("whysignage-edge-cache-4k-asset-payload")
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])

	var upstreamHits, authorizationHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/device/blobs/"+digest {
			if r.Header.Get("X-WhySignage-Authorize-Only") == "1" {
				authorizationHits.Add(1)
				w.WriteHeader(http.StatusNoContent)
				return
			}
			upstreamHits.Add(1)
			time.Sleep(60 * time.Millisecond) // allow concurrent requests to coalesce
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write(payload)
			return
		}
		http.NotFound(w, r)
	}))
	defer upstream.Close()

	ec, err := New(t.TempDir(), upstream.URL, 0)
	if err != nil {
		t.Fatalf("New EdgeCache failed: %v", err)
	}
	ts := httptest.NewServer(ec.Handler())
	defer ts.Close()

	// Fire 5 concurrent requests -> singleflight ensures upstream is fetched only once!
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := http.Get(ts.URL + "/api/v1/device/blobs/" + digest)
			if err != nil {
				t.Errorf("GET failed: %v", err)
				return
			}
			defer resp.Body.Close()
			got, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != http.StatusOK || string(got) != string(payload) {
				t.Errorf("unexpected response status=%d bodyLen=%d", resp.StatusCode, len(got))
			}
		}()
	}
	wg.Wait()

	if upstreamHits.Load() != 1 {
		t.Fatalf("expected exactly 1 upstream fetch due to singleflight, got %d", upstreamHits.Load())
	}

	// Subsequent sequential fetch -> deterministic HIT with a fresh origin authorization.
	authorizationsBefore := authorizationHits.Load()
	resp, err := http.Get(ts.URL + "/api/v1/device/blobs/" + digest)
	if err != nil {
		t.Fatalf("sequential GET failed: %v", err)
	}
	defer resp.Body.Close()
	if gotHeader := resp.Header.Get("X-WhySignage-Cache"); gotHeader != "HIT" {
		t.Fatalf("expected X-WhySignage-Cache=HIT, got %q", gotHeader)
	}
	if upstreamHits.Load() != 1 {
		t.Fatalf("expected cached HIT without fetching upstream asset, hits=%d", upstreamHits.Load())
	}
	if authorizationHits.Load() != authorizationsBefore+1 {
		t.Fatalf("cached request did not independently verify authorization")
	}

}
