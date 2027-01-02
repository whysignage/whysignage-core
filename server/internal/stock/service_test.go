package stock

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type serviceRoundTripFunc func(*http.Request) (*http.Response, error)

func (f serviceRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}

func sampleJPEG() []byte {
	return []byte{
		0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00,
		0x01, 0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0xFF, 0xD9,
	}
}

func samplePNG() []byte {
	return []byte{
		0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A,
		0x00, 0x00, 0x00, 0x0D, 'I', 'H', 'D', 'R',
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00,
	}
}

func sampleMP4() []byte {
	return []byte{
		0x00, 0x00, 0x00, 0x14, 'f', 't', 'y', 'p',
		'm', 'p', '4', '2', 0x00, 0x00, 0x00, 0x00,
		'm', 'p', '4', '2',
	}
}

func testAllowed(raw, provider, kind string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return false
	}
	switch provider {
	case "pexels":
		if kind == "video" {
			return u.Host == "videos.pexels.com"
		}
		return u.Host == "images.pexels.com"
	case "pixabay":
		return u.Host == "cdn.pixabay.com"
	default:
		return false
	}
}

func newTestStockService(pexelsKey, pixabayKey string, apiRT, dlRT http.RoundTripper) (*Service, *time.Time, *sync.Mutex) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex

	s := newStockService(pexelsKey, pixabayKey)
	s.apiClient.Transport = apiRT
	s.dlClient.Transport = dlRT
	s.allowedFn = testAllowed
	s.nowFn = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	s.lookupFn = func(ctx context.Context, client *http.Client, key string, q Query) ([]Item, error) {
		endpoint := "https://api." + q.Provider + ".test/search?key=" + url.QueryEscape(key) + "&q=" + url.QueryEscape(q.Query)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, errors.New("upstream status error")
		}
		var items []Item
		if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
			return nil, err
		}
		return items, nil
	}
	return s, &now, &clockMu
}

func defaultTestItems(provider, kind, id string) []Item {
	switch provider {
	case "pexels":
		if kind == "video" {
			return []Item{{
				Provider: "pexels",
				Kind:     "video",
				ID:       id,
				Author:   "Pexels Creator",
				Page:     "https://www.pexels.com/video/" + id,
				Preview:  "https://images.pexels.com/videos/" + id + "/thumb.jpg",
				URL:      "https://videos.pexels.com/video-files/" + id + "/hd.mp4",
				Width:    1920,
				Height:   1080,
			}}
		}
		return []Item{{
			Provider: "pexels",
			Kind:     "photo",
			ID:       id,
			Author:   "Pexels Photographer",
			Page:     "https://www.pexels.com/photo/" + id,
			Preview:  "https://images.pexels.com/photos/" + id + "/thumb.jpg",
			URL:      "https://images.pexels.com/photos/" + id + "/full.jpg",
			Width:    1600,
			Height:   900,
		}}
	default:
		if kind == "video" {
			return []Item{{
				Provider: "pixabay",
				Kind:     "video",
				ID:       id,
				Author:   "Pixabay Creator",
				Page:     "https://pixabay.com/videos/" + id,
				Preview:  "https://cdn.pixabay.com/videos/" + id + "/thumb.jpg",
				URL:      "https://cdn.pixabay.com/video/" + id + "/hd.mp4",
				Width:    1280,
				Height:   720,
			}}
		}
		return []Item{{
			Provider: "pixabay",
			Kind:     "photo",
			ID:       id,
			Author:   "Pixabay Artist",
			Page:     "https://pixabay.com/photos/" + id,
			Preview:  "https://cdn.pixabay.com/photo/" + id + "/thumb.png",
			URL:      "https://cdn.pixabay.com/photo/" + id + "/full.png",
			Width:    1280,
			Height:   720,
		}}
	}
}

func jsonItemsResponse(items []Item) *http.Response {
	// Include URL in a wire payload for test lookupFn? Note: Item.URL has json:"-",
	// so tests that pass URL via lookupFn override lookupFn directly or attach via header.
	b, _ := json.Marshal(items)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(b)),
	}
}

func makeWireLookup(rt http.RoundTripper, itemsFn func(q Query) []Item) func(ctx context.Context, client *http.Client, key string, q Query) ([]Item, error) {
	return func(ctx context.Context, client *http.Client, key string, q Query) ([]Item, error) {
		endpoint := "https://api." + q.Provider + ".test/search?key=" + url.QueryEscape(key) + "&q=" + url.QueryEscape(q.Query)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, errors.New("upstream error")
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		return itemsFn(q), nil
	}
}

func doStockReq(s *Service, method, path, body, scope string) *httptest.ResponseRecorder {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	rec := httptest.NewRecorder()
	s.Serve(rec, req, scope)
	return rec
}

func TestNewReadsEnvOnceAndProvidersEndpoint(t *testing.T) {
	t.Setenv("PEXELS_API_KEY", "")
	t.Setenv("PIXABAY_API_KEY", "")
	sNone := New()
	rec := doStockReq(sNone, http.MethodGet, pathStockProviders, "", "ws1:u1")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("expected [], got %s", rec.Body.String())
	}

	t.Setenv("PEXELS_API_KEY", "secret-a")
	t.Setenv("PIXABAY_API_KEY", "")
	sPexels := New()
	rec = doStockReq(sPexels, http.MethodGet, pathStockProviders, "", "ws1:u1")
	if strings.TrimSpace(rec.Body.String()) != `["pexels"]` {
		t.Fatalf("expected [\"pexels\"], got %s", rec.Body.String())
	}

	// Mutating env after New() must not change service configuration.
	t.Setenv("PEXELS_API_KEY", "")
	t.Setenv("PIXABAY_API_KEY", "secret-b")
	rec = doStockReq(sPexels, http.MethodGet, pathStockProviders, "", "ws1:u1")
	if strings.TrimSpace(rec.Body.String()) != `["pexels"]` {
		t.Fatalf("expected env to be read once, got %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "secret-") {
		t.Fatalf("response leaked secret key")
	}

	sPixabay := New()
	rec = doStockReq(sPixabay, http.MethodGet, pathStockProviders, "", "ws1:u1")
	if strings.TrimSpace(rec.Body.String()) != `["pixabay"]` {
		t.Fatalf("expected [\"pixabay\"], got %s", rec.Body.String())
	}

	t.Setenv("PEXELS_API_KEY", "secret-a")
	t.Setenv("PIXABAY_API_KEY", "secret-b")
	sBoth := New()
	rec = doStockReq(sBoth, http.MethodGet, pathStockProviders, "", "ws1:u1")
	if strings.TrimSpace(rec.Body.String()) != `["pexels","pixabay"]` {
		t.Fatalf("expected both providers, got %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "secret-") {
		t.Fatalf("response leaked secret key")
	}
}

func TestRoutingExactPathAndMethod(t *testing.T) {
	s, _, _ := newTestStockService("pk", "xk", serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("unexpected call")
	}), serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("unexpected call")
	}))

	notFoundPaths := []string{
		"/api/v1/media/stock/providers/",
		"/api/v1/media/stock/search/",
		"/api/v1/media/stock/file/",
		"/api/v1/media/stock/other",
		"/api/media/pexels/search",
	}
	for _, p := range notFoundPaths {
		rec := doStockReq(s, http.MethodGet, p, "", "ws:u")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("path %s: expected 404, got %d", p, rec.Code)
		}
		var errResp stockErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil || errResp.Error == "" {
			t.Fatalf("path %s: expected json error, got %q", p, rec.Body.String())
		}
	}

	wrongMethods := []struct {
		method string
		path   string
	}{
		{http.MethodPost, pathStockProviders},
		{http.MethodGet, pathStockSearch},
		{http.MethodPut, pathStockSearch},
		{http.MethodGet, pathStockFile},
		{http.MethodDelete, pathStockFile},
	}
	for _, tc := range wrongMethods {
		rec := doStockReq(s, tc.method, tc.path, "", "ws:u")
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s: expected 405, got %d", tc.method, tc.path, rec.Code)
		}
	}
}

func TestSearchValidationAndJSONLimits(t *testing.T) {
	var called atomic.Int32
	rt := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		called.Add(1)
		return jsonItemsResponse(nil), nil
	})
	s, _, _ := newTestStockService("pk", "", rt, rt)
	s.lookupFn = makeWireLookup(rt, func(q Query) []Item {
		return defaultTestItems(q.Provider, q.Kind, "1")
	})

	badBodies := []string{
		``,
		`null`,
		`[]`,
		`{"provider":"pexels","kind":"photo","orientation":"any","query":"cat","url":"https://evil.test/x.jpg"}`,
		`{"provider":"pexels","kind":"photo","orientation":"any","query":"cat"}{"extra":1}`,
		`{"provider":"unsplash","kind":"photo","orientation":"any","query":"cat"}`,
		`{"provider":"pexels","kind":"audio","orientation":"any","query":"cat"}`,
		`{"provider":"pexels","kind":"photo","orientation":"square","query":"cat"}`,
		`{"provider":"pexels","kind":"photo","orientation":"","query":"cat"}`,
		`{"provider":"pexels","kind":"photo","orientation":"any","query":"a"}`,
		`{"provider":"pexels","kind":"photo","orientation":"any","query":"   "}`,
		`{"provider":"pexels","kind":"photo","orientation":"any","query":"` + strings.Repeat("a", 81) + `"}`,
		`{"provider":"pexels","kind":"photo","orientation":"any","query":"cat\ndog"}`,
	}
	for _, body := range badBodies {
		rec := doStockReq(s, http.MethodPost, pathStockSearch, body, "ws:u")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q: expected 400, got %d (%s)", body, rec.Code, rec.Body.String())
		}
	}

	// Oversized JSON (>2048 bytes) rejected with 413.
	oversized := `{"provider":"pexels","kind":"photo","orientation":"any","query":"` + strings.Repeat("a", 2100) + `"}`
	rec := doStockReq(s, http.MethodPost, pathStockSearch, oversized, "ws:u")
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body: expected 413, got %d", rec.Code)
	}

	// Valid request for unconfigured provider returns 503.
	rec = doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pixabay","kind":"photo","orientation":"any","query":"sunset"}`, "ws:u")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured provider: expected 503, got %d", rec.Code)
	}

	if called.Load() != 0 {
		t.Fatalf("expected 0 upstream calls for invalid/unconfigured requests, got %d", called.Load())
	}
}

func TestSearchCache24hAndScopeBoundTokens(t *testing.T) {
	var apiCalls atomic.Int32
	apiRT := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		apiCalls.Add(1)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader("[]")),
		}, nil
	})
	dlRT := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode:    http.StatusOK,
			ContentLength: int64(len(sampleJPEG())),
			Body:          io.NopCloser(bytes.NewReader(sampleJPEG())),
		}, nil
	})

	s, nowPtr, clockMu := newTestStockService("pexels-secret", "pixabay-secret", apiRT, dlRT)
	s.lookupFn = makeWireLookup(apiRT, func(q Query) []Item {
		return defaultTestItems(q.Provider, q.Kind, "101")
	})

	reqBody := `{"provider":"pexels","kind":"photo","orientation":"landscape","query":"ocean"}`
	rec1 := doStockReq(s, http.MethodPost, pathStockSearch, reqBody, "ws1:u1")
	if rec1.Code != http.StatusOK {
		t.Fatalf("first search failed: %d %s", rec1.Code, rec1.Body.String())
	}
	if strings.Contains(rec1.Body.String(), "images.pexels.com/photos/101/full.jpg") {
		t.Fatalf("URL field must not be serialized in search JSON: %s", rec1.Body.String())
	}

	var items1 []Item
	if err := json.Unmarshal(rec1.Body.Bytes(), &items1); err != nil {
		t.Fatalf("unmarshal items1: %v", err)
	}
	if len(items1) != 1 || items1[0].Token == "" {
		t.Fatalf("expected 1 item with token, got %+v", items1)
	}

	// Second identical search within 24h hits cache and returns the same token.
	rec2 := doStockReq(s, http.MethodPost, pathStockSearch, reqBody, "ws1:u1")
	if rec2.Code != http.StatusOK {
		t.Fatalf("cached search failed: %d", rec2.Code)
	}
	var items2 []Item
	if err := json.Unmarshal(rec2.Body.Bytes(), &items2); err != nil {
		t.Fatalf("unmarshal items2: %v", err)
	}
	if apiCalls.Load() != 1 {
		t.Fatalf("expected 1 upstream call, got %d", apiCalls.Load())
	}
	if items2[0].Token != items1[0].Token {
		t.Fatalf("expected same token from cache, got %q vs %q", items2[0].Token, items1[0].Token)
	}

	// Different scope does not share cache and cannot download ws1:u1's token.
	recOtherFile := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"`+items1[0].Token+`"}`, "ws2:u2")
	if recOtherFile.Code != http.StatusNotFound {
		t.Fatalf("cross-scope token download: expected 404, got %d", recOtherFile.Code)
	}

	recOtherSearch := doStockReq(s, http.MethodPost, pathStockSearch, reqBody, "ws2:u2")
	if recOtherSearch.Code != http.StatusOK {
		t.Fatalf("ws2 search failed: %d", recOtherSearch.Code)
	}
	if apiCalls.Load() != 2 {
		t.Fatalf("expected separate upstream call for different scope, got %d", apiCalls.Load())
	}

	// Owner scope can download token.
	recFile := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"`+items1[0].Token+`"}`, "ws1:u1")
	if recFile.Code != http.StatusOK {
		t.Fatalf("owner download failed: %d %s", recFile.Code, recFile.Body.String())
	}
	if recFile.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("expected image/jpeg, got %q", recFile.Header().Get("Content-Type"))
	}
	if !bytes.Equal(recFile.Body.Bytes(), sampleJPEG()) {
		t.Fatalf("downloaded bytes mismatch")
	}

	// Reject raw URL or unknown field on /file.
	recURL := doStockReq(s, http.MethodPost, pathStockFile, `{"url":"https://images.pexels.com/photos/101/full.jpg"}`, "ws1:u1")
	if recURL.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for url field, got %d", recURL.Code)
	}
	recURLInTok := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"https://images.pexels.com/photos/101/full.jpg"}`, "ws1:u1")
	if recURLInTok.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for url in token, got %d", recURLInTok.Code)
	}

	// Advance past 24h: token and cache expire.
	clockMu.Lock()
	*nowPtr = nowPtr.Add(24*time.Hour + time.Minute)
	clockMu.Unlock()

	recExpiredFile := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"`+items1[0].Token+`"}`, "ws1:u1")
	if recExpiredFile.Code != http.StatusNotFound {
		t.Fatalf("expired token: expected 404, got %d", recExpiredFile.Code)
	}

	recAfterExpiry := doStockReq(s, http.MethodPost, pathStockSearch, reqBody, "ws1:u1")
	if recAfterExpiry.Code != http.StatusOK {
		t.Fatalf("post-expiry search failed: %d", recAfterExpiry.Code)
	}
	if apiCalls.Load() != 3 {
		t.Fatalf("expected 3 upstream calls after 24h expiry, got %d", apiCalls.Load())
	}
	var items3 []Item
	_ = json.Unmarshal(recAfterExpiry.Body.Bytes(), &items3)
	if items3[0].Token == items1[0].Token {
		t.Fatalf("expected fresh token after cache expiry")
	}
}

func TestScopedCacheMax1024RejectExcess(t *testing.T) {
	apiRT := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("[]")),
		}, nil
	})
	s, nowPtr, clockMu := newTestStockService("pk", "xk", apiRT, apiRT)
	s.lookupFn = makeWireLookup(apiRT, func(q Query) []Item {
		return defaultTestItems(q.Provider, q.Kind, "1")
	})

	// Fill 512 Pexels + 512 Pixabay = 1024 queries for scopeA within 7 hours (< 24h TTL).
	for i := 0; i < 512; i++ {
		if i > 0 && i%160 == 0 {
			clockMu.Lock()
			*nowPtr = nowPtr.Add(61 * time.Minute)
			clockMu.Unlock()
		}
		body := `{"provider":"pexels","kind":"photo","orientation":"any","query":"p` + strconv.Itoa(i) + `"}`
		rec := doStockReq(s, http.MethodPost, pathStockSearch, body, "scopeA")
		if rec.Code != http.StatusOK {
			t.Fatalf("pexels query %d failed: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	for i := 0; i < 512; i++ {
		if i > 0 && i%160 == 0 {
			clockMu.Lock()
			*nowPtr = nowPtr.Add(61 * time.Minute)
			clockMu.Unlock()
		}
		body := `{"provider":"pixabay","kind":"photo","orientation":"any","query":"x` + strconv.Itoa(i) + `"}`
		rec := doStockReq(s, http.MethodPost, pathStockSearch, body, "scopeA")
		if rec.Code != http.StatusOK {
			t.Fatalf("pixabay query %d failed: %d %s", i, rec.Code, rec.Body.String())
		}
	}

	// 1025th distinct query in scopeA must be rejected.
	recExcess := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"overflow"}`, "scopeA")
	if recExcess.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 1025th query, got %d %s", recExcess.Code, recExcess.Body.String())
	}

	// Already cached query in scopeA still succeeds.
	recHit := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"p0"}`, "scopeA")
	if recHit.Code != http.StatusOK {
		t.Fatalf("cached query at limit should succeed, got %d", recHit.Code)
	}

	// Different scopeB is unaffected by scopeA's 1024 cap.
	recOther := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"overflow"}`, "scopeB")
	if recOther.Code != http.StatusOK {
		t.Fatalf("other scope should succeed, got %d %s", recOther.Code, recOther.Body.String())
	}

	// Advance clock so earliest scopeA entries expire (>24h since start), then new query succeeds.
	clockMu.Lock()
	*nowPtr = nowPtr.Add(20 * time.Hour)
	clockMu.Unlock()

	recAfterPrune := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"after-expiry"}`, "scopeA")
	if recAfterPrune.Code != http.StatusOK {
		t.Fatalf("expected 200 after expired queries pruned, got %d %s", recAfterPrune.Code, recAfterPrune.Body.String())
	}
}

func TestConcurrentIdenticalQueriesSerialized(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var apiCalls atomic.Int32

	apiRT := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if apiCalls.Add(1) == 1 {
			started <- struct{}{}
		}
		<-release
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("[]")),
		}, nil
	})
	s, _, _ := newTestStockService("pk", "xk", apiRT, apiRT)
	s.lookupFn = makeWireLookup(apiRT, func(q Query) []Item {
		return defaultTestItems(q.Provider, q.Kind, "77")
	})

	const workers = 10
	tokens := make([]string, workers)
	codes := make([]int, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	body := `{"provider":"pexels","kind":"photo","orientation":"any","query":"mountains"}`
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			rec := doStockReq(s, http.MethodPost, pathStockSearch, body, "ws1:u1")
			codes[idx] = rec.Code
			if rec.Code == http.StatusOK {
				var items []Item
				if json.Unmarshal(rec.Body.Bytes(), &items) == nil && len(items) == 1 {
					tokens[idx] = items[0].Token
				}
			}
		}(i)
	}

	<-started
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()

	if apiCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 upstream call for identical concurrent queries, got %d", apiCalls.Load())
	}
	for i := 0; i < workers; i++ {
		if codes[i] != http.StatusOK {
			t.Fatalf("worker %d: expected 200, got %d", i, codes[i])
		}
		if tokens[i] == "" || tokens[i] != tokens[0] {
			t.Fatalf("worker %d: expected shared token %q, got %q", i, tokens[0], tokens[i])
		}
	}
}

func TestMaxConcurrentLookups(t *testing.T) {
	entered := make(chan struct{}, 8)
	release := make(chan struct{})
	var active atomic.Int32
	var maxSeen atomic.Int32

	apiRT := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		cur := active.Add(1)
		for {
			prev := maxSeen.Load()
			if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
				break
			}
		}
		entered <- struct{}{}
		<-release
		active.Add(-1)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("[]")),
		}, nil
	})
	s, _, _ := newTestStockService("pk", "xk", apiRT, apiRT)
	s.lookupFn = makeWireLookup(apiRT, func(q Query) []Item {
		return defaultTestItems(q.Provider, q.Kind, "1")
	})

	var wg sync.WaitGroup
	wg.Add(4)
	for i := 0; i < 4; i++ {
		go func(idx int) {
			defer wg.Done()
			body := `{"provider":"pexels","kind":"photo","orientation":"any","query":"q` + strconv.Itoa(idx) + `"}`
			rec := doStockReq(s, http.MethodPost, pathStockSearch, body, "ws:u")
			if rec.Code != http.StatusOK {
				t.Errorf("lookup %d expected 200, got %d", idx, rec.Code)
			}
		}(i)
	}
	for i := 0; i < 4; i++ {
		<-entered
	}

	// 5th concurrent distinct lookup must be rejected.
	rec5 := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"q5"}`, "ws:u")
	if rec5.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 5th concurrent lookup, got %d", rec5.Code)
	}

	close(release)
	wg.Wait()

	if maxSeen.Load() > stockMaxLookups {
		t.Fatalf("observed %d concurrent lookups > %d", maxSeen.Load(), stockMaxLookups)
	}

	// After completion, 5th query succeeds.
	recAfter := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"q5"}`, "ws:u")
	if recAfter.Code != http.StatusOK {
		t.Fatalf("expected 200 after slots freed, got %d", recAfter.Code)
	}
}

func TestMaxConcurrentDownloads(t *testing.T) {
	apiRT := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("[]")),
		}, nil
	})
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	var active atomic.Int32
	var maxSeen atomic.Int32

	dlRT := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		cur := active.Add(1)
		for {
			prev := maxSeen.Load()
			if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
				break
			}
		}
		entered <- struct{}{}
		<-release
		active.Add(-1)
		return &http.Response{
			StatusCode:    http.StatusOK,
			ContentLength: int64(len(sampleJPEG())),
			Body:          io.NopCloser(bytes.NewReader(sampleJPEG())),
		}, nil
	})

	s, _, _ := newTestStockService("pk", "xk", apiRT, dlRT)
	s.lookupFn = makeWireLookup(apiRT, func(q Query) []Item {
		return defaultTestItems(q.Provider, q.Kind, "10")
	})

	recSearch := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"forest"}`, "ws:u")
	var items []Item
	_ = json.Unmarshal(recSearch.Body.Bytes(), &items)
	tokBody := `{"token":"` + items[0].Token + `"}`

	var wg sync.WaitGroup
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func() {
			defer wg.Done()
			rec := doStockReq(s, http.MethodPost, pathStockFile, tokBody, "ws:u")
			if rec.Code != http.StatusOK {
				t.Errorf("download expected 200, got %d", rec.Code)
			}
		}()
	}
	<-entered
	<-entered

	// 3rd concurrent download must be rejected.
	rec3 := doStockReq(s, http.MethodPost, pathStockFile, tokBody, "ws:u")
	if rec3.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 3rd concurrent download, got %d", rec3.Code)
	}

	close(release)
	wg.Wait()

	if maxSeen.Load() > stockMaxDownloads {
		t.Fatalf("observed %d concurrent downloads > %d", maxSeen.Load(), stockMaxDownloads)
	}

	recAfter := doStockReq(s, http.MethodPost, pathStockFile, tokBody, "ws:u")
	if recAfter.Code != http.StatusOK {
		t.Fatalf("expected 200 after download slots freed, got %d", recAfter.Code)
	}
}

func TestPerProviderBudgetHourlyAndDaily(t *testing.T) {
	apiRT := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("[]")),
		}, nil
	})
	s, nowPtr, clockMu := newTestStockService("pk", "xk", apiRT, apiRT)
	s.lookupFn = makeWireLookup(apiRT, func(q Query) []Item {
		return defaultTestItems(q.Provider, q.Kind, "1")
	})

	start := *nowPtr
	// 160 uncached pexels queries succeed.
	for i := 0; i < 160; i++ {
		body := `{"provider":"pexels","kind":"photo","orientation":"any","query":"h1_` + strconv.Itoa(i) + `"}`
		rec := doStockReq(s, http.MethodPost, pathStockSearch, body, "ws:u")
		if rec.Code != http.StatusOK {
			t.Fatalf("query %d failed: %d", i, rec.Code)
		}
	}
	// 161st uncached pexels query fails hourly budget.
	rec := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"h1_over"}`, "ws:u")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 161st hourly query, got %d", rec.Code)
	}
	// Cached query still succeeds without consuming budget.
	recCached := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"h1_0"}`, "ws:u")
	if recCached.Code != http.StatusOK {
		t.Fatalf("cached query should bypass budget, got %d", recCached.Code)
	}
	// Pixabay has an independent budget.
	recPix := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pixabay","kind":"photo","orientation":"any","query":"clouds"}`, "ws:u")
	if recPix.Code != http.StatusOK {
		t.Fatalf("pixabay budget should be independent, got %d", recPix.Code)
	}

	// Fill remaining daily budget for pexels: 160 + 160 + 120 = 600 total.
	batches := []int{160, 160, 120}
	for bIdx, count := range batches {
		clockMu.Lock()
		*nowPtr = nowPtr.Add(61 * time.Minute)
		clockMu.Unlock()
		for i := 0; i < count; i++ {
			body := `{"provider":"pexels","kind":"photo","orientation":"any","query":"b` + strconv.Itoa(bIdx) + `_` + strconv.Itoa(i) + `"}`
			rec = doStockReq(s, http.MethodPost, pathStockSearch, body, "ws:u")
			if rec.Code != http.StatusOK {
				t.Fatalf("batch %d query %d failed: %d", bIdx, i, rec.Code)
			}
		}
	}

	// 601st query fails daily budget (even though current hour only used 120).
	recDaily := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"daily_over"}`, "ws:u")
	if recDaily.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 601st daily query, got %d", recDaily.Code)
	}

	// Waiting 61m is still within 24h of start, so daily cap still blocks.
	clockMu.Lock()
	*nowPtr = nowPtr.Add(61 * time.Minute)
	clockMu.Unlock()
	recStillDaily := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"daily_over2"}`, "ws:u")
	if recStillDaily.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 while daily window still full, got %d", recStillDaily.Code)
	}

	// Advance past 24h from start: first batch expires from daily window.
	clockMu.Lock()
	*nowPtr = start.Add(24*time.Hour + time.Minute)
	clockMu.Unlock()
	recRecovered := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"recovered"}`, "ws:u")
	if recRecovered.Code != http.StatusOK {
		t.Fatalf("expected 200 after 24h budget window slides, got %d", recRecovered.Code)
	}
}

func TestRedirectsDisabledAPIAndDownload(t *testing.T) {
	var apiHops atomic.Int32
	apiRedirectRT := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		apiHops.Add(1)
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": []string{"https://evil.example/redirected"}},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	})
	sAPI, _, _ := newTestStockService("topsecret-key", "", apiRedirectRT, apiRedirectRT)
	sAPI.lookupFn = makeWireLookup(apiRedirectRT, func(q Query) []Item {
		return defaultTestItems(q.Provider, q.Kind, "1")
	})

	recAPI := doStockReq(sAPI, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"cats"}`, "ws:u")
	if recAPI.Code != http.StatusBadGateway {
		t.Fatalf("API redirect: expected 502, got %d", recAPI.Code)
	}
	if apiHops.Load() != 1 {
		t.Fatalf("API redirect must not be followed, got %d hops", apiHops.Load())
	}
	if strings.Contains(recAPI.Body.String(), "topsecret-key") {
		t.Fatalf("API redirect error leaked secret key")
	}

	var dlHops atomic.Int32
	apiOK := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("[]")),
		}, nil
	})
	dlRedirectRT := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		dlHops.Add(1)
		return &http.Response{
			StatusCode: http.StatusMovedPermanently,
			Header:     http.Header{"Location": []string{"https://evil.example/file.jpg"}},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	})
	sDL, _, _ := newTestStockService("pk", "", apiOK, dlRedirectRT)
	sDL.lookupFn = makeWireLookup(apiOK, func(q Query) []Item {
		return defaultTestItems(q.Provider, q.Kind, "1")
	})
	recS := doStockReq(sDL, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"cats"}`, "ws:u")
	var items []Item
	_ = json.Unmarshal(recS.Body.Bytes(), &items)

	recDL := doStockReq(sDL, http.MethodPost, pathStockFile, `{"token":"`+items[0].Token+`"}`, "ws:u")
	if recDL.Code != http.StatusBadGateway {
		t.Fatalf("download redirect: expected 502, got %d", recDL.Code)
	}
	if dlHops.Load() != 1 {
		t.Fatalf("download redirect must not be followed, got %d hops", dlHops.Load())
	}
}

func TestDownloadMIMEVerificationAndHostAllowlist(t *testing.T) {
	payloads := map[string][]byte{
		"https://images.pexels.com/photos/1/ok.jpg":       sampleJPEG(),
		"https://cdn.pixabay.com/photo/2/ok.png":          samplePNG(),
		"https://videos.pexels.com/video-files/3/ok.mp4":  sampleMP4(),
		"https://images.pexels.com/photos/4/bad.svg":      []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"https://images.pexels.com/photos/5/bad.html":     []byte(`<!DOCTYPE html><html><body>hi</body></html>`),
		"https://images.pexels.com/photos/6/wrong.mp4":    sampleMP4(),
		"https://videos.pexels.com/video-files/7/img.jpg": sampleJPEG(),
	}

	apiOK := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("[]")),
		}, nil
	})
	dlRT := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, ok := payloads[r.URL.String()]
		if !ok {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		// Intentionally lie in upstream Content-Type to verify sniffing of bytes.
		return &http.Response{
			StatusCode:    http.StatusOK,
			Header:        http.Header{"Content-Type": []string{"application/octet-stream"}},
			ContentLength: int64(len(b)),
			Body:          io.NopCloser(bytes.NewReader(b)),
		}, nil
	})

	s, _, _ := newTestStockService("pk", "xk", apiOK, dlRT)
	s.lookupFn = makeWireLookup(apiOK, func(q Query) []Item {
		switch q.Query {
		case "photo_mix":
			return []Item{
				{Provider: "pexels", Kind: "photo", ID: "1", Preview: "https://images.pexels.com/photos/1/ok.jpg", URL: "https://images.pexels.com/photos/1/ok.jpg"},
				{Provider: "pexels", Kind: "photo", ID: "4", Preview: "https://evil.example/preview.jpg", URL: "https://images.pexels.com/photos/4/bad.svg"},
				{Provider: "pexels", Kind: "photo", ID: "5", URL: "https://images.pexels.com/photos/5/bad.html"},
				{Provider: "pexels", Kind: "photo", ID: "6", URL: "https://images.pexels.com/photos/6/wrong.mp4"},
				{Provider: "pexels", Kind: "photo", ID: "99", URL: "https://evil.example/disallowed.jpg"},
			}
		case "png_ok":
			return []Item{
				{Provider: "pixabay", Kind: "photo", ID: "2", Preview: "https://cdn.pixabay.com/photo/2/ok.png", URL: "https://cdn.pixabay.com/photo/2/ok.png"},
			}
		default:
			return []Item{
				{Provider: "pexels", Kind: "video", ID: "3", Preview: "https://images.pexels.com/photos/1/ok.jpg", URL: "https://videos.pexels.com/video-files/3/ok.mp4"},
				{Provider: "pexels", Kind: "video", ID: "7", Preview: "https://videos.pexels.com/not-a-photo-host.jpg", URL: "https://videos.pexels.com/video-files/7/img.jpg"},
			}
		}
	})

	// Photo mix: disallowed host item (ID 99) is dropped; disallowed preview (ID 4) is cleared.
	rec := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"photo_mix"}`, "ws:u")
	if rec.Code != http.StatusOK {
		t.Fatalf("search failed: %d", rec.Code)
	}
	var photoItems []Item
	_ = json.Unmarshal(rec.Body.Bytes(), &photoItems)
	if len(photoItems) != 4 {
		t.Fatalf("expected 4 allowed items (disallowed host dropped), got %d", len(photoItems))
	}
	if photoItems[1].Preview != "" {
		t.Fatalf("expected disallowed preview to be cleared, got %q", photoItems[1].Preview)
	}

	// JPEG succeeds.
	rJPEG := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"`+photoItems[0].Token+`"}`, "ws:u")
	if rJPEG.Code != http.StatusOK || rJPEG.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("JPEG failed: %d %q", rJPEG.Code, rJPEG.Header().Get("Content-Type"))
	}
	// SVG rejected.
	rSVG := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"`+photoItems[1].Token+`"}`, "ws:u")
	if rSVG.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("SVG expected 415, got %d", rSVG.Code)
	}
	// HTML rejected.
	rHTML := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"`+photoItems[2].Token+`"}`, "ws:u")
	if rHTML.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("HTML expected 415, got %d", rHTML.Code)
	}
	// MP4 on photo kind rejected.
	rWrongKind := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"`+photoItems[3].Token+`"}`, "ws:u")
	if rWrongKind.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("MP4 for photo expected 415, got %d", rWrongKind.Code)
	}

	// PNG succeeds.
	recPNGSearch := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pixabay","kind":"photo","orientation":"any","query":"png_ok"}`, "ws:u")
	var pngItems []Item
	_ = json.Unmarshal(recPNGSearch.Body.Bytes(), &pngItems)
	rPNG := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"`+pngItems[0].Token+`"}`, "ws:u")
	if rPNG.Code != http.StatusOK || rPNG.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("PNG failed: %d %q", rPNG.Code, rPNG.Header().Get("Content-Type"))
	}

	// Video MP4 succeeds, preview checked with kind=photo, JPEG for video rejected.
	recVidSearch := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"video","orientation":"any","query":"vid_mix"}`, "ws:u")
	var vidItems []Item
	_ = json.Unmarshal(recVidSearch.Body.Bytes(), &vidItems)
	if len(vidItems) != 2 {
		t.Fatalf("expected 2 video items, got %d", len(vidItems))
	}
	if vidItems[0].Preview == "" {
		t.Fatalf("valid photo preview on video item should be kept")
	}
	if vidItems[1].Preview != "" {
		t.Fatalf("video preview on disallowed photo host should be cleared, got %q", vidItems[1].Preview)
	}
	rMP4 := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"`+vidItems[0].Token+`"}`, "ws:u")
	if rMP4.Code != http.StatusOK || rMP4.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("MP4 failed: %d %q", rMP4.Code, rMP4.Header().Get("Content-Type"))
	}
	rVidJPEG := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"`+vidItems[1].Token+`"}`, "ws:u")
	if rVidJPEG.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("JPEG for video expected 415, got %d", rVidJPEG.Code)
	}

	// Defense-in-depth: even if token table holds a disallowed host, download rejects it without calling transport.
	s.mu.Lock()
	s.tokens["injected_disallowed_token"] = stockTokenEntry{
		scope:     "ws:u",
		provider:  "pexels",
		kind:      "photo",
		url:       "https://evil.example/secret.jpg",
		expiresAt: s.nowFn().Add(time.Hour),
	}
	s.mu.Unlock()
	rInjected := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"injected_disallowed_token"}`, "ws:u")
	if rInjected.Code != http.StatusForbidden {
		t.Fatalf("disallowed host on download expected 403, got %d", rInjected.Code)
	}
}

func TestDownloadSizeLimit32MiB(t *testing.T) {
	apiOK := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("[]")),
		}, nil
	})
	dlRT := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		hdr := sampleJPEG()
		switch r.URL.Path {
		case "/exact":
			body := io.MultiReader(bytes.NewReader(hdr), io.LimitReader(zeroReader{}, int64(stockMaxFileBytes-len(hdr))))
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: -1,
				Body:          io.NopCloser(body),
			}, nil
		case "/over-header":
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: stockMaxFileBytes + 1,
				Body:          io.NopCloser(bytes.NewReader(hdr)),
			}, nil
		default:
			body := io.MultiReader(bytes.NewReader(hdr), io.LimitReader(zeroReader{}, int64(stockMaxFileBytes-len(hdr)+1)))
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: -1,
				Body:          io.NopCloser(body),
			}, nil
		}
	})

	s, _, _ := newTestStockService("pk", "", apiOK, dlRT)
	s.lookupFn = makeWireLookup(apiOK, func(q Query) []Item {
		return []Item{
			{Provider: "pexels", Kind: "photo", ID: "1", URL: "https://images.pexels.com/exact"},
			{Provider: "pexels", Kind: "photo", ID: "2", URL: "https://images.pexels.com/over-header"},
			{Provider: "pexels", Kind: "photo", ID: "3", URL: "https://images.pexels.com/over-stream"},
		}
	})

	recS := doStockReq(s, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"sizes"}`, "ws:u")
	var items []Item
	_ = json.Unmarshal(recS.Body.Bytes(), &items)

	rExact := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"`+items[0].Token+`"}`, "ws:u")
	if rExact.Code != http.StatusOK {
		t.Fatalf("exact 32MiB expected 200, got %d", rExact.Code)
	}
	if rExact.Body.Len() != stockMaxFileBytes {
		t.Fatalf("expected %d bytes, got %d", stockMaxFileBytes, rExact.Body.Len())
	}

	rOverHdr := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"`+items[1].Token+`"}`, "ws:u")
	if rOverHdr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("over Content-Length expected 413, got %d", rOverHdr.Code)
	}

	rOverStream := doStockReq(s, http.MethodPost, pathStockFile, `{"token":"`+items[2].Token+`"}`, "ws:u")
	if rOverStream.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("over chunked stream expected 413, got %d", rOverStream.Code)
	}
}

func TestTimeoutsAndNoSecretLeak(t *testing.T) {
	slowAPI := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	sTimeout, _, _ := newTestStockService("super-secret-api-key", "", slowAPI, slowAPI)
	sTimeout.lookupTimeout = 30 * time.Millisecond
	sTimeout.apiClient.Timeout = 30 * time.Millisecond
	sTimeout.lookupFn = makeWireLookup(slowAPI, func(q Query) []Item {
		return nil
	})

	rec := doStockReq(sTimeout, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"slow"}`, "ws:u")
	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("API timeout: expected 504, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "super-secret-api-key") {
		t.Fatalf("timeout error leaked secret key")
	}

	errAPI := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("connection failed for " + r.URL.String())
	})
	sErr, _, _ := newTestStockService("another-secret-key", "", errAPI, errAPI)
	sErr.lookupFn = makeWireLookup(errAPI, func(q Query) []Item {
		return nil
	})
	recErr := doStockReq(sErr, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"broken"}`, "ws:u")
	if recErr.Code != http.StatusBadGateway {
		t.Fatalf("API error: expected 502, got %d", recErr.Code)
	}
	if strings.Contains(recErr.Body.String(), "another-secret-key") {
		t.Fatalf("upstream error leaked secret key: %s", recErr.Body.String())
	}

	apiOK := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("[]")),
		}, nil
	})
	slowDL := serviceRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	sDL, _, _ := newTestStockService("pk", "", apiOK, slowDL)
	sDL.downloadTimeout = 30 * time.Millisecond
	sDL.dlClient.Timeout = 30 * time.Millisecond
	sDL.lookupFn = makeWireLookup(apiOK, func(q Query) []Item {
		return defaultTestItems(q.Provider, q.Kind, "1")
	})
	recS := doStockReq(sDL, http.MethodPost, pathStockSearch, `{"provider":"pexels","kind":"photo","orientation":"any","query":"slowdl"}`, "ws:u")
	var items []Item
	_ = json.Unmarshal(recS.Body.Bytes(), &items)

	recDL := doStockReq(sDL, http.MethodPost, pathStockFile, `{"token":"`+items[0].Token+`"}`, "ws:u")
	if recDL.Code != http.StatusGatewayTimeout {
		t.Fatalf("download timeout: expected 504, got %d", recDL.Code)
	}
}
