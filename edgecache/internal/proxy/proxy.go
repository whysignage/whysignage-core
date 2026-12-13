package proxy

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/whysignage/whysignage-core/pkg/storage"
)

var (
	blobRoutePattern    = regexp.MustCompile(`^/api/v1/(?:device/blobs/([a-fA-F0-9]{64})|media/([a-fA-F0-9]{64})/blob)$`)
	contentRoutePattern = regexp.MustCompile(`^/api/v1/media/([^/]+)/content$`)
	sha256HexPattern    = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// Stats summarizes LAN edge cache performance.
type Stats struct {
	CacheHits       int64 `json:"cache_hits"`
	CacheMisses     int64 `json:"cache_misses"`
	InflightDeduped int64 `json:"inflight_deduped"`
	BytesServedHit  int64 `json:"bytes_served_hit"`
	BytesUpstream   int64 `json:"bytes_upstream"`
	CacheBytes      int64 `json:"cache_bytes"`
	MaxCacheBytes   int64 `json:"max_cache_bytes"`
	Evictions       int64 `json:"evictions"`
}

type lruEntry struct {
	sizeBytes    int64
	lastUsedNano int64
}

type inflightCall struct {
	done   chan struct{}
	err    error
	digest string
	mime   string
}

type statHashEntry struct {
	size    int64
	modNano int64
	sha256  string
}

type mediaHashEntry struct {
	sha256    string
	expiresAt time.Time
}

// EdgeCache caches immutable SHA-256 media blobs on the LAN and deduplicates concurrent misses.
type EdgeCache struct {
	cas          *storage.LocalCAS
	cacheDir     string
	upstreamURL  *url.URL
	httpClient   *http.Client
	reverseProxy *httputil.ReverseProxy
	maxRateBPS   int64
	authToken    string

	inflightMu sync.Mutex
	inflight   map[string]*inflightCall

	mediaHashMu sync.RWMutex
	mediaHashes map[string]mediaHashEntry

	statHashMu sync.RWMutex
	statHashes map[string]statHashEntry

	lruMu      sync.Mutex
	lruEntries map[string]*lruEntry

	hits          atomic.Int64
	misses        atomic.Int64
	deduped       atomic.Int64
	bytesHit      atomic.Int64
	bytesUp       atomic.Int64
	cacheBytes    atomic.Int64
	maxCacheBytes atomic.Int64
	evictions     atomic.Int64
}

// New creates an EdgeCache proxy fronting upstreamURL using a verified LocalCAS directory.
func New(cacheDir string, upstream string, maxRateBPS int64) (*EdgeCache, error) {
	u, err := url.Parse(strings.TrimRight(upstream, "/"))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid upstream URL: %q", upstream)
	}
	cas, err := storage.NewLocalCAS(cacheDir)
	if err != nil {
		return nil, err
	}
	rp := httputil.NewSingleHostReverseProxy(u)
	ec := &EdgeCache{
		cas:          cas,
		cacheDir:     cacheDir,
		upstreamURL:  u,
		httpClient:   &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		reverseProxy: rp,
		maxRateBPS:   maxRateBPS,
		authToken:    strings.TrimSpace(os.Getenv("EDGECACHE_AUTH_TOKEN")),
		inflight:     make(map[string]*inflightCall),
		mediaHashes:  make(map[string]mediaHashEntry),
		statHashes:   make(map[string]statHashEntry),
		lruEntries:   make(map[string]*lruEntry),
	}
	ec.seedLRUFromDisk()
	return ec, nil
}

// SetAuthToken configures an optional static shared bearer/header token required on EdgeCache endpoints.
func (ec *EdgeCache) SetAuthToken(tok string) {
	ec.authToken = strings.TrimSpace(tok)
}

// SetMaxCacheBytes configures the disk cache byte budget (0 disables eviction) and prunes oldest blobs immediately if needed.
func (ec *EdgeCache) SetMaxCacheBytes(maxBytes int64) {
	if maxBytes < 0 {
		maxBytes = 0
	}
	ec.maxCacheBytes.Store(maxBytes)
	if maxBytes > 0 {
		ec.evictLRU(context.Background(), "")
	}
}

func (ec *EdgeCache) seedLRUFromDisk() {
	blobsDir := filepath.Join(ec.cacheDir, "blobs")
	var total int64
	entries := make(map[string]*lruEntry)
	_ = filepath.WalkDir(blobsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := strings.ToLower(d.Name())
		if !sha256HexPattern.MatchString(name) {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		entries[name] = &lruEntry{
			sizeBytes:    info.Size(),
			lastUsedNano: info.ModTime().UnixNano(),
		}
		total += info.Size()
		return nil
	})
	ec.lruMu.Lock()
	ec.lruEntries = entries
	ec.cacheBytes.Store(total)
	ec.lruMu.Unlock()
}

func (ec *EdgeCache) touchLRU(digest string, sizeBytes int64) {
	if digest == "" {
		return
	}
	nowNano := time.Now().UnixNano()
	ec.lruMu.Lock()
	defer ec.lruMu.Unlock()
	if existing, ok := ec.lruEntries[digest]; ok {
		if nowNano <= existing.lastUsedNano {
			nowNano = existing.lastUsedNano + 1
		}
		existing.lastUsedNano = nowNano
		if existing.sizeBytes != sizeBytes {
			ec.cacheBytes.Add(sizeBytes - existing.sizeBytes)
			existing.sizeBytes = sizeBytes
		}
		return
	}
	ec.lruEntries[digest] = &lruEntry{
		sizeBytes:    sizeBytes,
		lastUsedNano: nowNano,
	}
	ec.cacheBytes.Add(sizeBytes)
}

func (ec *EdgeCache) evictLRU(ctx context.Context, protectedDigest string) {
	for {
		maxBytes := ec.maxCacheBytes.Load()
		if maxBytes <= 0 {
			return
		}
		ec.lruMu.Lock()
		if ec.cacheBytes.Load() <= maxBytes {
			ec.lruMu.Unlock()
			return
		}
		var victim string
		var oldestNano int64
		var victimSize int64
		for digest, entry := range ec.lruEntries {
			if digest == protectedDigest {
				continue
			}
			if victim == "" || entry.lastUsedNano < oldestNano {
				victim = digest
				oldestNano = entry.lastUsedNano
				victimSize = entry.sizeBytes
			}
		}
		if victim == "" {
			ec.lruMu.Unlock()
			return
		}
		delete(ec.lruEntries, victim)
		ec.cacheBytes.Add(-victimSize)
		ec.lruMu.Unlock()

		_ = ec.cas.Delete(ctx, victim)
		ec.evictions.Add(1)

		ec.mediaHashMu.Lock()
		for k, v := range ec.mediaHashes {
			if v.sha256 == victim {
				delete(ec.mediaHashes, k)
			}
		}
		ec.mediaHashMu.Unlock()
	}
}

// Stats returns a snapshot of cache counters.
func (ec *EdgeCache) Stats() Stats {
	return Stats{
		CacheHits:       ec.hits.Load(),
		CacheMisses:     ec.misses.Load(),
		InflightDeduped: ec.deduped.Load(),
		BytesServedHit:  ec.bytesHit.Load(),
		BytesUpstream:   ec.bytesUp.Load(),
		CacheBytes:      ec.cacheBytes.Load(),
		MaxCacheBytes:   ec.maxCacheBytes.Load(),
		Evictions:       ec.evictions.Load(),
	}
}

// Handler returns the HTTP handler for the LAN edge cache.
func (ec *EdgeCache) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", ec.handleHealthz)
	mux.HandleFunc("GET /metrics", ec.requireEdgeAuth(ec.handleMetrics))
	mux.HandleFunc("POST /api/cache/purge", ec.requireEdgeAuth(func(w http.ResponseWriter, r *http.Request) {
		if ec.authToken == "" {
			http.Error(w, "edge management token required", http.StatusUnauthorized)
			return
		}
		ec.handlePurge(w, r)
	}))
	mux.HandleFunc("/", ec.requireEdgeAuth(ec.handleAll))
	return mux
}

func (ec *EdgeCache) requireEdgeAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ec.authToken != "" {
			got := strings.TrimSpace(r.Header.Get("X-EdgeCache-Token"))
			if got == "" {
				if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
					got = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
				}
			}
			if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(ec.authToken)) != 1 {
				http.Error(w, "unauthorized edgecache access", http.StatusUnauthorized)
				return
			}
		}
		next(w, r)
	}
}

func (ec *EdgeCache) handlePurge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SHA256       string   `json:"sha256"`
		SHA256Hashes []string `json:"sha256_hashes"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil && err != io.EOF {
			http.Error(w, "invalid purge json", http.StatusBadRequest)
			return
		}
	}
	targets := append([]string(nil), req.SHA256Hashes...)
	if strings.TrimSpace(req.SHA256) != "" {
		targets = append(targets, req.SHA256)
	}
	purged := 0
	if len(targets) == 0 {
		ec.mediaHashMu.Lock()
		purged = len(ec.mediaHashes)
		ec.mediaHashes = make(map[string]mediaHashEntry)
		ec.mediaHashMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "purged", "count": purged})
		return
	}
	for _, raw := range targets {
		digest := strings.ToLower(strings.TrimSpace(raw))
		if !sha256HexPattern.MatchString(digest) {
			continue
		}
		ec.lruMu.Lock()
		if entry, ok := ec.lruEntries[digest]; ok {
			ec.cacheBytes.Add(-entry.sizeBytes)
			delete(ec.lruEntries, digest)
		}
		ec.lruMu.Unlock()
		ec.statHashMu.Lock()
		delete(ec.statHashes, digest)
		ec.statHashMu.Unlock()
		if ec.cas.Delete(r.Context(), digest) == nil {
			purged++
		}
		ec.mediaHashMu.Lock()
		for k, v := range ec.mediaHashes {
			if v.sha256 == digest {
				delete(ec.mediaHashes, k)
			}
		}
		ec.mediaHashMu.Unlock()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "purged", "count": purged})
}

func (ec *EdgeCache) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":   "ok",
		"service":  "whysignage-edge-cache",
		"upstream": ec.upstreamURL.String(),
		"stats":    ec.Stats(),
	})
}

func (ec *EdgeCache) handleMetrics(w http.ResponseWriter, _ *http.Request) {
	st := ec.Stats()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = fmt.Fprintf(w,
		"# TYPE whysignage_edge_cache_hits_total counter\nwhysignage_edge_cache_hits_total %d\n"+
			"# TYPE whysignage_edge_cache_misses_total counter\nwhysignage_edge_cache_misses_total %d\n"+
			"# TYPE whysignage_edge_cache_inflight_deduped_total counter\nwhysignage_edge_cache_inflight_deduped_total %d\n"+
			"# TYPE whysignage_edge_cache_bytes_hit_total counter\nwhysignage_edge_cache_bytes_hit_total %d\n"+
			"# TYPE whysignage_edge_cache_bytes_upstream_total counter\nwhysignage_edge_cache_bytes_upstream_total %d\n"+
			"# TYPE whysignage_edge_cache_bytes_stored gauge\nwhysignage_edge_cache_bytes_stored %d\n"+
			"# TYPE whysignage_edge_cache_evictions_total counter\nwhysignage_edge_cache_evictions_total %d\n",
		st.CacheHits, st.CacheMisses, st.InflightDeduped, st.BytesServedHit, st.BytesUpstream, st.CacheBytes, st.Evictions,
	)
}

func (ec *EdgeCache) handleAll(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		if m := blobRoutePattern.FindStringSubmatch(r.URL.Path); m != nil {
			digest := m[1]
			if digest == "" {
				digest = m[2]
			}
			ec.handleCachedBlob(w, r, strings.ToLower(digest))
			return
		}
		if contentRoutePattern.MatchString(r.URL.Path) {
			now := time.Now()
			ec.mediaHashMu.RLock()
			entry, ok := ec.mediaHashes[r.URL.Path]
			ec.mediaHashMu.RUnlock()
			if ok && now.Before(entry.expiresAt) && entry.sha256 != "" {
				ec.handleCachedBlob(w, r, entry.sha256)
				return
			}
			if ok && !now.Before(entry.expiresAt) {
				ec.mediaHashMu.Lock()
				if cur, exists := ec.mediaHashes[r.URL.Path]; exists && !now.Before(cur.expiresAt) {
					delete(ec.mediaHashes, r.URL.Path)
				}
				ec.mediaHashMu.Unlock()
			}
			ec.handleMediaContentMiss(w, r)
			return
		}
	}
	w.Header().Set("X-WhySignage-Cache", "BYPASS")
	ec.reverseProxy.ServeHTTP(w, r)
}

func forwardAuthHeaders(dst, src *http.Request) {
	for _, h := range []string{"Authorization", "Cookie", "X-Device-ID", "X-Device-Timestamp", "X-Device-Signature"} {
		if v := src.Header.Get(h); v != "" {
			dst.Header.Set(h, v)
		}
	}
}

func (ec *EdgeCache) streamUpstreamToTemp(ctx context.Context, body io.Reader) (*os.File, string, int64, error) {
	tmp, err := os.CreateTemp(ec.cacheDir, ".edge-dl-*")
	if err != nil {
		return nil, "", 0, err
	}
	h := sha256.New()
	reader := storage.NewThrottledReader(ctx, io.TeeReader(body, h), ec.maxRateBPS)
	n, copyErr := io.Copy(tmp, reader)
	if copyErr != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return nil, "", 0, copyErr
	}
	if _, sErr := tmp.Seek(0, io.SeekStart); sErr != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return nil, "", 0, sErr
	}
	return tmp, hex.EncodeToString(h.Sum(nil)), n, nil
}

func (ec *EdgeCache) handleMediaContentMiss(w http.ResponseWriter, r *http.Request) {
	targetURL := ec.upstreamURL.String() + r.URL.RequestURI()
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, targetURL, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	forwardAuthHeaders(req, r)
	resp, err := ec.httpClient.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(raw)
		return
	}

	tmp, digest, _, err := ec.streamUpstreamToTemp(r.Context(), resp.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	meta, err := ec.cas.Put(r.Context(), tmp)
	if err == nil {
		ec.mediaHashMu.Lock()
		ec.mediaHashes[r.URL.Path] = mediaHashEntry{sha256: meta.SHA256, expiresAt: time.Now().Add(60 * time.Second)}
		ec.mediaHashMu.Unlock()
		ec.misses.Add(1)
		ec.bytesUp.Add(meta.SizeBytes)
		ec.touchLRU(meta.SHA256, meta.SizeBytes)
		ec.evictLRU(r.Context(), meta.SHA256)
		if fi, sErr := os.Stat(meta.Path); sErr == nil {
			ec.statHashMu.Lock()
			ec.statHashes[meta.SHA256] = statHashEntry{size: fi.Size(), modNano: fi.ModTime().UnixNano(), sha256: meta.SHA256}
			ec.statHashMu.Unlock()
		}
	}
	_, _ = tmp.Seek(0, io.SeekStart)
	w.Header().Set("X-WhySignage-Cache", "MISS")
	w.Header().Set("X-Content-SHA256", digest)
	copyCachedContentPolicy(w, resp.Header)
	http.ServeContent(w, r, digest, time.Time{}, tmp)
}

// A digest identifies bytes, never permission to read them.
// Keep the edge's browser-facing response at least as restrictive as the origin.
func copyCachedContentPolicy(w http.ResponseWriter, headers http.Header) {
	for _, h := range []string{"Content-Type", "Content-Disposition", "Content-Security-Policy"} {
		if v := headers.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if w.Header().Get("Content-Security-Policy") == "" {
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	}
}

func (ec *EdgeCache) authorizeCachedRequest(w http.ResponseWriter, r *http.Request, digest string) bool {
	target := ec.upstreamURL.String() + r.URL.RequestURI()
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		http.Error(w, "could not validate cache authorization", http.StatusBadGateway)
		return false
	}
	forwardAuthHeaders(req, r)
	req.Header.Set("Range", "bytes=0-0")
	req.Header.Set("X-WhySignage-Authorize-Only", "1")
	client := *ec.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "upstream authorization unavailable", http.StatusBadGateway)
		return false
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusPartialContent, http.StatusOK:
		if current := resp.Header.Get("X-Content-SHA256"); current != "" && !strings.EqualFold(current, digest) {
			if contentRoutePattern.MatchString(r.URL.Path) {
				ec.handleMediaContentMiss(w, r)
			} else {
				http.Error(w, "upstream content changed", http.StatusBadGateway)
			}
			return false
		}
		if resp.Header.Get("X-RateLimit-BytesPerSec") != "" {
			w.Header().Set("X-WhySignage-Cache", "BYPASS")
			ec.reverseProxy.ServeHTTP(w, r)
			return false
		}
		copyCachedContentPolicy(w, resp.Header)
		return true
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests:
		http.Error(w, "cache access denied by origin", resp.StatusCode)
	default:
		http.Error(w, "upstream authorization unavailable", http.StatusBadGateway)
	}
	return false
}

func (ec *EdgeCache) handleCachedBlob(w http.ResponseWriter, r *http.Request, digest string) {
	if _, err := ec.cas.Stat(r.Context(), digest); err == nil {
		if !ec.authorizeCachedRequest(w, r, digest) || ec.serveFromCAS(w, r, digest, true) {
			return
		}
	}

	// Singleflight deduplication per SHA-256 digest
	ec.inflightMu.Lock()
	if call, ok := ec.inflight[digest]; ok {
		ec.deduped.Add(1)
		ec.inflightMu.Unlock()
		select {
		case <-call.done:
		case <-r.Context().Done():
			return
		}
		if !ec.authorizeCachedRequest(w, r, digest) {
			return
		}
		if call.err == nil && ec.serveFromCAS(w, r, digest, true) {
			return
		}
		http.Error(w, "upstream fetch failed", http.StatusBadGateway)
		return
	}

	call := &inflightCall{done: make(chan struct{}), digest: digest}
	ec.inflight[digest] = call
	ec.inflightMu.Unlock()

	defer func() {
		close(call.done)
		ec.inflightMu.Lock()
		delete(ec.inflight, digest)
		ec.inflightMu.Unlock()
	}()

	targetURL := ec.upstreamURL.String() + r.URL.RequestURI()
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, targetURL, nil)
	if err != nil {
		call.err = err
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	forwardAuthHeaders(req, r)

	resp, err := ec.httpClient.Do(req)
	if err != nil {
		call.err = err
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		call.err = fmt.Errorf("upstream fetch returned status %d", resp.StatusCode)
		w.Header().Set("X-WhySignage-Cache", "MISS")
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(raw)
		return
	}

	tmp, actual, _, err := ec.streamUpstreamToTemp(r.Context(), resp.Body)
	if err != nil {
		call.err = err
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	if actual != digest {
		call.err = fmt.Errorf("sha256 mismatch: expected %s got %s", digest, actual)
		http.Error(w, call.err.Error(), http.StatusBadGateway)
		return
	}

	meta, err := ec.cas.Put(r.Context(), tmp)
	if err != nil {
		call.err = err
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	ec.misses.Add(1)
	ec.bytesUp.Add(meta.SizeBytes)
	ec.touchLRU(meta.SHA256, meta.SizeBytes)
	ec.evictLRU(r.Context(), meta.SHA256)
	if fi, sErr := os.Stat(meta.Path); sErr == nil {
		ec.statHashMu.Lock()
		ec.statHashes[meta.SHA256] = statHashEntry{size: fi.Size(), modNano: fi.ModTime().UnixNano(), sha256: meta.SHA256}
		ec.statHashMu.Unlock()
	}
	call.mime = resp.Header.Get("Content-Type")
	if call.mime == "" {
		call.mime = "application/octet-stream"
	}

	_, _ = tmp.Seek(0, io.SeekStart)
	w.Header().Set("X-WhySignage-Cache", "MISS")
	w.Header().Set("X-Content-SHA256", digest)
	copyCachedContentPolicy(w, resp.Header)
	w.Header().Set("Content-Type", call.mime)
	http.ServeContent(w, r, digest, time.Time{}, tmp)
}

func (ec *EdgeCache) serveFromCAS(w http.ResponseWriter, r *http.Request, digest string, countHit bool) bool {
	ctx := r.Context()
	meta, err := ec.cas.Stat(ctx, digest)
	if err != nil {
		return false
	}
	f, err := os.Open(meta.Path)
	if err != nil {
		return false
	}
	defer f.Close()

	fi, statErr := f.Stat()
	modTime := time.Unix(0, 0).UTC()
	verifiedFast := false
	if statErr == nil {
		modTime = fi.ModTime().UTC()
		ec.statHashMu.RLock()
		cached, ok := ec.statHashes[digest]
		ec.statHashMu.RUnlock()
		if ok && cached.size == fi.Size() && cached.modNano == fi.ModTime().UnixNano() && cached.sha256 == digest {
			verifiedFast = true
		}
	}
	if !verifiedFast {
		ok, vErr := ec.cas.Verify(ctx, digest)
		if vErr != nil || !ok {
			return false
		}
		if statErr == nil {
			ec.statHashMu.Lock()
			ec.statHashes[digest] = statHashEntry{size: fi.Size(), modNano: fi.ModTime().UnixNano(), sha256: digest}
			ec.statHashMu.Unlock()
		}
	}

	ec.touchLRU(digest, meta.SizeBytes)
	if countHit {
		ec.hits.Add(1)
		ec.bytesHit.Add(meta.SizeBytes)
	}
	w.Header().Set("X-WhySignage-Cache", "HIT")
	w.Header().Set("X-Content-SHA256", digest)
	w.Header().Set("ETag", `"`+digest+`"`)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Accept-Ranges", "bytes")
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	http.ServeContent(w, r, digest, modTime, f)
	return true
}
