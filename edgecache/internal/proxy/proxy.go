package proxy

import (
	"bytes"
	"context"
	"crypto/sha256"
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
	done chan struct{}
	err  error
	code int
	body []byte
	mime string
}

// EdgeCache caches immutable SHA-256 media blobs on the LAN and deduplicates concurrent misses.
type EdgeCache struct {
	cas          *storage.LocalCAS
	cacheDir     string
	upstreamURL  *url.URL
	httpClient   *http.Client
	reverseProxy *httputil.ReverseProxy
	maxRateBPS   int64

	inflightMu sync.Mutex
	inflight   map[string]*inflightCall

	mediaHashMu sync.RWMutex
	mediaHashes map[string]string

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
		httpClient:   &http.Client{Timeout: 2 * time.Minute},
		reverseProxy: rp,
		maxRateBPS:   maxRateBPS,
		inflight:     make(map[string]*inflightCall),
		mediaHashes:  make(map[string]string),
		lruEntries:   make(map[string]*lruEntry),
	}
	ec.seedLRUFromDisk()
	return ec, nil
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
			if v == victim {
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
	mux.HandleFunc("GET /metrics", ec.handleMetrics)
	mux.HandleFunc("/", ec.handleAll)
	return mux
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
			ec.mediaHashMu.RLock()
			digest := ec.mediaHashes[r.URL.Path]
			ec.mediaHashMu.RUnlock()
			if digest != "" {
				ec.handleCachedBlob(w, r, digest)
				return
			}
			ec.handleMediaContentMiss(w, r)
			return
		}
	}
	w.Header().Set("X-WhySignage-Cache", "BYPASS")
	ec.reverseProxy.ServeHTTP(w, r)
}

func forwardAuthHeaders(dst, src *http.Request) {
	for _, h := range []string{"Authorization", "X-Device-ID", "X-Device-Timestamp", "X-Device-Signature"} {
		if v := src.Header.Get(h); v != "" {
			dst.Header.Set(h, v)
		}
	}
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
		raw, _ := io.ReadAll(resp.Body)
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(raw)
		return
	}

	reader := storage.NewThrottledReader(r.Context(), resp.Body, ec.maxRateBPS)
	payload, err := io.ReadAll(reader)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])
	meta, err := ec.cas.Put(r.Context(), bytes.NewReader(payload))
	if err == nil {
		ec.mediaHashMu.Lock()
		ec.mediaHashes[r.URL.Path] = meta.SHA256
		ec.mediaHashMu.Unlock()
		ec.misses.Add(1)
		ec.bytesUp.Add(meta.SizeBytes)
		ec.touchLRU(meta.SHA256, meta.SizeBytes)
		ec.evictLRU(r.Context(), meta.SHA256)
	}
	w.Header().Set("X-WhySignage-Cache", "MISS")
	w.Header().Set("X-Content-SHA256", digest)
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	_, _ = w.Write(payload)
}

func (ec *EdgeCache) handleCachedBlob(w http.ResponseWriter, r *http.Request, digest string) {
	if ec.serveFromCAS(w, r, digest, true) {
		return
	}

	// Singleflight deduplication per SHA-256 digest
	ec.inflightMu.Lock()
	if call, ok := ec.inflight[digest]; ok {
		ec.deduped.Add(1)
		ec.inflightMu.Unlock()
		<-call.done
		if call.err == nil && ec.serveFromCAS(w, r, digest, true) {
			return
		}
		if call.code != 0 {
			http.Error(w, string(call.body), call.code)
			return
		}
		http.Error(w, "upstream fetch failed", http.StatusBadGateway)
		return
	}

	call := &inflightCall{done: make(chan struct{})}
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
		raw, _ := io.ReadAll(resp.Body)
		call.code = resp.StatusCode
		call.body = raw
		w.Header().Set("X-WhySignage-Cache", "MISS")
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(raw)
		return
	}

	reader := storage.NewThrottledReader(r.Context(), resp.Body, ec.maxRateBPS)
	payload, err := io.ReadAll(reader)
	if err != nil {
		call.err = err
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	sum := sha256.Sum256(payload)
	actual := hex.EncodeToString(sum[:])
	if actual != digest {
		call.err = fmt.Errorf("sha256 mismatch: expected %s got %s", digest, actual)
		http.Error(w, call.err.Error(), http.StatusBadGateway)
		return
	}

	meta, err := ec.cas.Put(r.Context(), bytes.NewReader(payload))
	if err != nil {
		call.err = err
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	ec.misses.Add(1)
	ec.bytesUp.Add(meta.SizeBytes)
	ec.touchLRU(meta.SHA256, meta.SizeBytes)
	ec.evictLRU(r.Context(), meta.SHA256)
	call.mime = resp.Header.Get("Content-Type")
	if call.mime == "" {
		call.mime = "application/octet-stream"
	}

	w.Header().Set("X-WhySignage-Cache", "MISS")
	w.Header().Set("X-Content-SHA256", digest)
	w.Header().Set("Content-Type", call.mime)
	_, _ = w.Write(payload)
}

func (ec *EdgeCache) serveFromCAS(w http.ResponseWriter, r *http.Request, digest string, countHit bool) bool {
	ctx := r.Context()
	if ok, err := ec.cas.Verify(ctx, digest); err != nil || !ok {
		return false
	}
	meta, err := ec.cas.Stat(ctx, digest)
	if err != nil {
		return false
	}
	f, err := os.Open(meta.Path)
	if err != nil {
		return false
	}
	defer f.Close()

	modTime := time.Unix(0, 0).UTC()
	if fi, statErr := f.Stat(); statErr == nil {
		modTime = fi.ModTime().UTC()
	}

	ec.touchLRU(digest, meta.SizeBytes)
	if countHit {
		ec.hits.Add(1)
		ec.bytesHit.Add(meta.SizeBytes)
	}
	w.Header().Set("X-WhySignage-Cache", "HIT")
	w.Header().Set("X-Content-SHA256", digest)
	w.Header().Set("ETag", `"`+digest+`"`)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, digest, modTime, f)
	return true
}
