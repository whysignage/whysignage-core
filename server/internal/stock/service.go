package stock

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	pathStockProviders = "/api/v1/media/stock/providers"
	pathStockSearch    = "/api/v1/media/stock/search"
	pathStockFile      = "/api/v1/media/stock/file"

	stockMaxJSONBytes     = 2048
	stockCacheTTL         = 24 * time.Hour
	stockMaxScopedQueries = 1024
	stockMaxLookups       = 4
	stockMaxDownloads     = 2
	stockBudgetHourly     = 160
	stockBudgetDaily      = 600
	stockMaxFileBytes     = 32 << 20
	stockLookupTimeout    = 15 * time.Second
	stockDownloadTimeout  = 30 * time.Second
)

var (
	errStockRedirectDisabled = errors.New("redirects disabled")
	errStockInvalidJSON      = errors.New("invalid json")
	errStockBodyTooLarge     = errors.New("body too large")
)

type stockCacheKey struct {
	scope       string
	provider    string
	kind        string
	orientation string
	query       string
}

type stockCacheEntry struct {
	items     []Item
	tokens    []string
	expiresAt time.Time
}

type stockTokenEntry struct {
	scope     string
	provider  string
	kind      string
	url       string
	expiresAt time.Time
}

type stockInflightCall struct {
	done           chan struct{}
	items          []Item
	errStatus      int
	errMsg         string
	leaderCanceled bool
}

type stockBudget struct {
	times []time.Time
}

func (b *stockBudget) pruneLocked(now time.Time) {
	dayCutoff := now.Add(-24 * time.Hour)
	keep := 0
	for _, ts := range b.times {
		if ts.After(dayCutoff) {
			b.times[keep] = ts
			keep++
		}
	}
	for i := keep; i < len(b.times); i++ {
		b.times[i] = time.Time{}
	}
	b.times = b.times[:keep]
}

func (b *stockBudget) allowLocked(now time.Time) bool {
	b.pruneLocked(now)
	if len(b.times) >= stockBudgetDaily {
		return false
	}
	hourCutoff := now.Add(-time.Hour)
	hourly := 0
	for _, ts := range b.times {
		if ts.After(hourCutoff) {
			hourly++
			if hourly >= stockBudgetHourly {
				return false
			}
		}
	}
	return true
}

func (b *stockBudget) recordLocked(now time.Time) {
	b.times = append(b.times, now)
}

type stockFileRequest struct {
	Token string `json:"token"`
}

type stockErrorResponse struct {
	Error string `json:"error"`
}

// Service implements stock media search and file retrieval for configured providers.
type Service struct {
	pexelsKey  string
	pixabayKey string

	apiClient *http.Client
	dlClient  *http.Client

	lookupFn  func(ctx context.Context, client *http.Client, key string, q Query) ([]Item, error)
	allowedFn func(raw, provider, kind string) bool
	nowFn     func() time.Time

	lookupTimeout   time.Duration
	downloadTimeout time.Duration
	maxFileBytes    int64

	mu              sync.Mutex
	cache           map[string]map[stockCacheKey]*stockCacheEntry
	tokens          map[string]stockTokenEntry
	inflight        map[stockCacheKey]*stockInflightCall
	budgets         map[string]*stockBudget
	lastPrune       time.Time
	activeLookups   int
	activeDownloads int
}

// New creates a Service, reading PEXELS_API_KEY and PIXABAY_API_KEY once from the environment.
func New() *Service {
	return newStockService(
		strings.TrimSpace(os.Getenv("PEXELS_API_KEY")),
		strings.TrimSpace(os.Getenv("PIXABAY_API_KEY")),
	)
}

func newStockService(pexelsKey, pixabayKey string) *Service {
	return &Service{
		pexelsKey:       pexelsKey,
		pixabayKey:      pixabayKey,
		apiClient:       newStockHTTPClient(stockLookupTimeout, nil),
		dlClient:        newStockHTTPClient(stockDownloadTimeout, nil),
		lookupFn:        lookup,
		allowedFn:       allowed,
		nowFn:           time.Now,
		lookupTimeout:   stockLookupTimeout,
		downloadTimeout: stockDownloadTimeout,
		maxFileBytes:    stockMaxFileBytes,
		cache:           make(map[string]map[stockCacheKey]*stockCacheEntry),
		tokens:          make(map[string]stockTokenEntry),
		inflight:        make(map[stockCacheKey]*stockInflightCall),
		budgets: map[string]*stockBudget{
			"pexels":  {},
			"pixabay": {},
		},
	}
}

func newStockHTTPClient(timeout time.Duration, transport http.RoundTripper) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return errStockRedirectDisabled
		},
	}
}

// Serve dispatches stock media HTTP requests by exact path and method under an opaque scope.
func (s *Service) Serve(w http.ResponseWriter, r *http.Request, scope string) {
	if s == nil {
		writeStockError(w, http.StatusServiceUnavailable, "service unavailable")
		return
	}
	switch r.URL.Path {
	case pathStockProviders:
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			writeStockError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		s.handleProviders(w)
	case pathStockSearch:
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeStockError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		s.handleSearch(w, r, scope)
	case pathStockFile:
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeStockError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		s.handleFile(w, r, scope)
	default:
		writeStockError(w, http.StatusNotFound, "not found")
	}
}

func (s *Service) providerKey(provider string) (string, bool) {
	switch provider {
	case "pexels":
		return s.pexelsKey, s.pexelsKey != ""
	case "pixabay":
		return s.pixabayKey, s.pixabayKey != ""
	default:
		return "", false
	}
}

func (s *Service) handleProviders(w http.ResponseWriter) {
	providers := make([]string, 0, 2)
	if s.pexelsKey != "" {
		providers = append(providers, "pexels")
	}
	if s.pixabayKey != "" {
		providers = append(providers, "pixabay")
	}
	writeStockJSON(w, http.StatusOK, providers)
}

func (s *Service) handleSearch(w http.ResponseWriter, r *http.Request, scope string) {
	var q Query
	if err := decodeStockJSON(r, &q); err != nil {
		if errors.Is(err, errStockBodyTooLarge) {
			writeStockError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		writeStockError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if errMsg := validateStockQuery(&q); errMsg != "" {
		writeStockError(w, http.StatusBadRequest, errMsg)
		return
	}
	apiKey, ok := s.providerKey(q.Provider)
	if !ok {
		writeStockError(w, http.StatusServiceUnavailable, "provider unavailable")
		return
	}

	key := stockCacheKey{
		scope:       scope,
		provider:    q.Provider,
		kind:        q.Kind,
		orientation: q.Orientation,
		query:       q.Query,
	}

	for {
		now := s.nowFn()
		s.mu.Lock()
		// Retire expired tokens even for users who no longer issue searches.
		if s.lastPrune.IsZero() || now.Sub(s.lastPrune) >= time.Hour {
			for owner := range s.cache {
				s.pruneScopeLocked(owner, now)
			}
			s.lastPrune = now
		}
		if items, hit := s.getCachedLocked(key, now); hit {
			s.mu.Unlock()
			writeStockJSON(w, http.StatusOK, items)
			return
		}
		if call, waiting := s.inflight[key]; waiting {
			s.mu.Unlock()
			select {
			case <-call.done:
				if call.leaderCanceled && r.Context().Err() == nil {
					continue
				}
				if call.errStatus != 0 {
					writeStockError(w, call.errStatus, call.errMsg)
					return
				}
				writeStockJSON(w, http.StatusOK, call.items)
				return
			case <-r.Context().Done():
				writeStockError(w, http.StatusGatewayTimeout, "request canceled")
				return
			}
		}

		if s.activeScopeQueriesLocked(scope) >= stockMaxScopedQueries {
			s.pruneScopeLocked(scope, now)
			if s.activeScopeQueriesLocked(scope) >= stockMaxScopedQueries {
				s.mu.Unlock()
				writeStockError(w, http.StatusTooManyRequests, "query cache limit exceeded")
				return
			}
		}
		if s.activeLookups >= stockMaxLookups {
			s.mu.Unlock()
			writeStockError(w, http.StatusTooManyRequests, "too many concurrent lookups")
			return
		}
		budget := s.budgets[q.Provider]
		if !budget.allowLocked(now) {
			s.mu.Unlock()
			writeStockError(w, http.StatusTooManyRequests, "provider rate limit exceeded")
			return
		}

		budget.recordLocked(now)
		s.activeLookups++
		call := &stockInflightCall{done: make(chan struct{})}
		s.inflight[key] = call
		s.mu.Unlock()

		s.runLookup(r.Context(), key, q, apiKey, call)

		if call.errStatus != 0 {
			writeStockError(w, call.errStatus, call.errMsg)
			return
		}
		writeStockJSON(w, http.StatusOK, call.items)
		return
	}
}

func (s *Service) runLookup(parentCtx context.Context, key stockCacheKey, q Query, apiKey string, call *stockInflightCall) {
	completed := false
	defer func() {
		if !completed {
			s.mu.Lock()
			s.activeLookups--
			delete(s.inflight, key)
			call.errStatus = http.StatusInternalServerError
			call.errMsg = "internal error"
			close(call.done)
			s.mu.Unlock()
		}
	}()

	ctx, cancel := context.WithTimeout(parentCtx, s.lookupTimeout)
	defer cancel()

	rawItems, err := s.lookupFn(ctx, s.apiClient, apiKey, q)
	if err != nil {
		status, msg := classifyStockLookupError(err)
		leaderCanceled := parentCtx.Err() != nil && errors.Is(err, context.Canceled)
		s.mu.Lock()
		s.activeLookups--
		delete(s.inflight, key)
		call.errStatus = status
		call.errMsg = msg
		call.leaderCanceled = leaderCanceled
		completed = true
		close(call.done)
		s.mu.Unlock()
		return
	}

	filtered := make([]Item, 0, len(rawItems))
	urls := make([]string, 0, len(rawItems))
	for _, it := range rawItems {
		if !isHTTPSURL(it.URL) || !s.allowedFn(it.URL, q.Provider, q.Kind) {
			continue
		}
		if it.Preview != "" && (!isHTTPSURL(it.Preview) || !s.allowedFn(it.Preview, q.Provider, "photo")) {
			it.Preview = ""
		}
		it.Provider = q.Provider
		it.Kind = q.Kind
		filtered = append(filtered, it)
		urls = append(urls, it.URL)
	}

	tokStrings := make([]string, len(filtered))
	for i := range filtered {
		tok, genErr := generateStockToken()
		if genErr != nil {
			s.mu.Lock()
			s.activeLookups--
			delete(s.inflight, key)
			call.errStatus = http.StatusInternalServerError
			call.errMsg = "internal error"
			completed = true
			close(call.done)
			s.mu.Unlock()
			return
		}
		tokStrings[i] = tok
	}

	now := s.nowFn()
	expiresAt := now.Add(stockCacheTTL)

	s.mu.Lock()
	for i := range filtered {
		tok := tokStrings[i]
		for {
			if _, exists := s.tokens[tok]; !exists {
				break
			}
			var genErr error
			tok, genErr = generateStockToken()
			if genErr != nil {
				for j := 0; j < i; j++ {
					delete(s.tokens, tokStrings[j])
				}
				s.activeLookups--
				delete(s.inflight, key)
				call.errStatus = http.StatusInternalServerError
				call.errMsg = "internal error"
				completed = true
				close(call.done)
				s.mu.Unlock()
				return
			}
		}
		tokStrings[i] = tok
		filtered[i].Token = tok
		s.tokens[tok] = stockTokenEntry{
			scope:     key.scope,
			provider:  q.Provider,
			kind:      q.Kind,
			url:       urls[i],
			expiresAt: expiresAt,
		}
	}

	sc := s.cache[key.scope]
	if sc == nil {
		sc = make(map[stockCacheKey]*stockCacheEntry)
		s.cache[key.scope] = sc
	}
	sc[key] = &stockCacheEntry{
		items:     filtered,
		tokens:    tokStrings,
		expiresAt: expiresAt,
	}
	s.activeLookups--
	delete(s.inflight, key)
	call.items = filtered
	completed = true
	close(call.done)
	s.mu.Unlock()
}

func (s *Service) handleFile(w http.ResponseWriter, r *http.Request, scope string) {
	var req stockFileRequest
	if err := decodeStockJSON(r, &req); err != nil {
		if errors.Is(err, errStockBodyTooLarge) {
			writeStockError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		writeStockError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !isValidStockTokenInput(req.Token) {
		writeStockError(w, http.StatusBadRequest, "invalid token")
		return
	}

	now := s.nowFn()
	s.mu.Lock()
	tok, ok := s.tokens[req.Token]
	if !ok || !now.Before(tok.expiresAt) || tok.scope != scope {
		if ok && !now.Before(tok.expiresAt) {
			delete(s.tokens, req.Token)
		}
		s.mu.Unlock()
		writeStockError(w, http.StatusNotFound, "file not found")
		return
	}
	if s.activeDownloads >= stockMaxDownloads {
		s.mu.Unlock()
		writeStockError(w, http.StatusTooManyRequests, "too many concurrent downloads")
		return
	}
	s.activeDownloads++
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.activeDownloads--
		s.mu.Unlock()
	}()

	if !isHTTPSURL(tok.url) || !s.allowedFn(tok.url, tok.provider, tok.kind) {
		writeStockError(w, http.StatusForbidden, "disallowed file host")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), s.downloadTimeout)
	defer cancel()

	upReq, err := http.NewRequestWithContext(ctx, http.MethodGet, tok.url, nil)
	if err != nil {
		writeStockError(w, http.StatusBadGateway, "download failed")
		return
	}

	resp, err := s.dlClient.Do(upReq)
	if err != nil {
		if errors.Is(err, errStockRedirectDisabled) {
			writeStockError(w, http.StatusBadGateway, "upstream redirect blocked")
			return
		}
		if errors.Is(err, context.DeadlineExceeded) || isStockTimeoutErr(err) {
			writeStockError(w, http.StatusGatewayTimeout, "download timeout")
			return
		}
		writeStockError(w, http.StatusBadGateway, "download failed")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		writeStockError(w, http.StatusBadGateway, "download failed")
		return
	}
	if resp.ContentLength > s.maxFileBytes {
		writeStockError(w, http.StatusRequestEntityTooLarge, "file too large")
		return
	}

	headBuf := make([]byte, 512)
	if s.maxFileBytes < int64(len(headBuf)) {
		headBuf = headBuf[:s.maxFileBytes]
	}
	n, readErr := io.ReadFull(resp.Body, headBuf)
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		if errors.Is(readErr, context.DeadlineExceeded) || isStockTimeoutErr(readErr) {
			writeStockError(w, http.StatusGatewayTimeout, "download timeout")
			return
		}
		writeStockError(w, http.StatusBadGateway, "download failed")
		return
	}
	if n == 0 {
		writeStockError(w, http.StatusUnsupportedMediaType, "unsupported media type")
		return
	}
	head := headBuf[:n]

	detected := http.DetectContentType(head)
	if !isAllowedDetectedMIME(detected, tok.kind) {
		writeStockError(w, http.StatusUnsupportedMediaType, "unsupported media type")
		return
	}

	var rest []byte
	if readErr == nil {
		remainingLimit := s.maxFileBytes - int64(len(head))
		var err2 error
		rest, err2 = io.ReadAll(io.LimitReader(resp.Body, remainingLimit+1))
		if err2 != nil {
			if errors.Is(err2, context.DeadlineExceeded) || isStockTimeoutErr(err2) {
				writeStockError(w, http.StatusGatewayTimeout, "download timeout")
				return
			}
			writeStockError(w, http.StatusBadGateway, "download failed")
			return
		}
		if int64(len(head))+int64(len(rest)) > s.maxFileBytes {
			writeStockError(w, http.StatusRequestEntityTooLarge, "file too large")
			return
		}
	}

	w.Header().Set("Content-Type", detected)
	w.Header().Set("Content-Length", strconv.Itoa(len(head)+len(rest)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(head)
	if len(rest) > 0 {
		_, _ = w.Write(rest)
	}
}

func (s *Service) getCachedLocked(key stockCacheKey, now time.Time) ([]Item, bool) {
	sc := s.cache[key.scope]
	if sc == nil {
		return nil, false
	}
	entry, ok := sc[key]
	if !ok {
		return nil, false
	}
	if !now.Before(entry.expiresAt) {
		s.deleteCacheEntryLocked(key.scope, key, entry)
		return nil, false
	}
	return entry.items, true
}

func (s *Service) activeScopeQueriesLocked(scope string) int {
	n := len(s.cache[scope])
	for k := range s.inflight {
		if k.scope == scope {
			n++
		}
	}
	return n
}

func (s *Service) pruneScopeLocked(scope string, now time.Time) {
	sc := s.cache[scope]
	if sc == nil {
		return
	}
	for k, entry := range sc {
		if !now.Before(entry.expiresAt) {
			s.deleteCacheEntryLocked(scope, k, entry)
		}
	}
}

func (s *Service) deleteCacheEntryLocked(scope string, key stockCacheKey, entry *stockCacheEntry) {
	for _, tok := range entry.tokens {
		delete(s.tokens, tok)
	}
	sc := s.cache[scope]
	if sc != nil {
		delete(sc, key)
		if len(sc) == 0 {
			delete(s.cache, scope)
		}
	}
}

func decodeStockJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return errStockInvalidJSON
	}
	if r.ContentLength > stockMaxJSONBytes {
		return errStockBodyTooLarge
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, stockMaxJSONBytes+1))
	if err != nil {
		return errStockInvalidJSON
	}
	if len(raw) > stockMaxJSONBytes {
		return errStockBodyTooLarge
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return errStockInvalidJSON
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return errStockInvalidJSON
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errStockInvalidJSON
	}
	return nil
}

func validateStockQuery(q *Query) string {
	switch q.Provider {
	case "pexels", "pixabay":
	default:
		return "invalid provider"
	}
	switch q.Kind {
	case "photo", "video":
	default:
		return "invalid kind"
	}
	switch q.Orientation {
	case "any", "landscape", "portrait":
	default:
		return "invalid orientation"
	}
	q.Query = strings.TrimSpace(q.Query)
	if !utf8.ValidString(q.Query) {
		return "invalid query"
	}
	n := utf8.RuneCountInString(q.Query)
	if n < 2 || n > 80 {
		return "invalid query"
	}
	for _, r := range q.Query {
		if r < 0x20 || r == 0x7f {
			return "invalid query"
		}
	}
	return ""
}

func isValidStockTokenInput(tok string) bool {
	if len(tok) == 0 || len(tok) > 256 {
		return false
	}
	for i := 0; i < len(tok); i++ {
		c := tok[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

func generateStockToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf[:]), nil
}

func isHTTPSURL(raw string) bool {
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.Scheme == "https" && u.Host != "" && u.User == nil
}

func isAllowedDetectedMIME(detected, kind string) bool {
	switch kind {
	case "photo":
		return detected == "image/jpeg" || detected == "image/png"
	case "video":
		return detected == "video/mp4"
	default:
		return false
	}
}

func classifyStockLookupError(err error) (int, string) {
	if errors.Is(err, errStockRedirectDisabled) {
		return http.StatusBadGateway, "upstream redirect blocked"
	}
	if errors.Is(err, context.DeadlineExceeded) || isStockTimeoutErr(err) {
		return http.StatusGatewayTimeout, "upstream timeout"
	}
	if errors.Is(err, context.Canceled) {
		return http.StatusGatewayTimeout, "request canceled"
	}
	return http.StatusBadGateway, "upstream lookup failed"
}

func isStockTimeoutErr(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Timeout() {
		return true
	}
	return false
}

func writeStockJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		writeStockError(w, http.StatusInternalServerError, "internal error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeStockError(w http.ResponseWriter, status int, msg string) {
	data, _ := json.Marshal(stockErrorResponse{Error: msg})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}
