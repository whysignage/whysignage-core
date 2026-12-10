// SPDX-License-Identifier: AGPL-3.0-or-later

package netguard

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed tor_exit_seed.txt
var embeddedTorExitSeed string

const (
	DefaultTorBulkExitURL    = "https://check.torproject.org/torbulkexitlist"
	DefaultTorOnionooExitURL = "https://onionoo.torproject.org/summary?search=flag:Exit%20running:true"
	DefaultTorRefreshEvery   = 30 * time.Minute
	defaultDNSELCacheMax     = 16384
	defaultDNSELCacheTTL     = 15 * time.Minute
	defaultDNSELTimeout      = 350 * time.Millisecond
)

type torSnapshot struct {
	ips      map[netip.Addr]struct{}
	prefixes []netip.Prefix
	updated  time.Time
}

type dnselCacheEntry struct {
	isTor     bool
	expiresAt time.Time
}

// TorGuardConfig configures Tor exit node blocking.
type TorGuardConfig struct {
	BulkExitURL     string
	OnionooURL      string
	RefreshInterval time.Duration
	ExtraEntries    string // comma/whitespace-separated IPs or CIDRs (defaults to TOR_EXIT_EXTRA_IPS)
	TrustProxy      bool
	HTTPClient      *http.Client
	DNSELLookup     func(ctx context.Context, host string) ([]string, error)
	EnableDNSEL     bool
	Logger          *slog.Logger
}

// TorGuard blocks requests originating from Tor exit nodes using an embedded baseline seed,
// periodic official Tor Project IPv4+IPv6 feed synchronization, Cloudflare CF-IPCountry: T1,
// and an optional bounded cached Tor DNSEL fallback.
type TorGuard struct {
	cfg      TorGuardConfig
	snapshot atomic.Pointer[torSnapshot]

	dnselMu    sync.RWMutex
	dnselCache map[netip.Addr]dnselCacheEntry
	dnselFn    atomic.Pointer[func(context.Context, string) ([]string, error)]

	logger *slog.Logger
}

// NewTorGuard constructs a TorGuard pre-loaded with the embedded IPv4+IPv6 Tor exit seed.
// It performs no network or DNS I/O until Start(ctx) is called (or DNSELLookup is injected).
func NewTorGuard(cfg TorGuardConfig) *TorGuard {
	if strings.TrimSpace(cfg.BulkExitURL) == "" {
		if v := strings.TrimSpace(os.Getenv("TOR_EXIT_LIST_URL")); v != "" {
			cfg.BulkExitURL = v
		} else {
			cfg.BulkExitURL = DefaultTorBulkExitURL
		}
	}
	if strings.TrimSpace(cfg.OnionooURL) == "" {
		cfg.OnionooURL = DefaultTorOnionooExitURL
	}
	if cfg.RefreshInterval <= 0 {
		if raw := strings.TrimSpace(os.Getenv("TOR_EXIT_REFRESH_INTERVAL")); raw != "" {
			if d, err := time.ParseDuration(raw); err == nil && d >= time.Minute {
				cfg.RefreshInterval = d
			}
		}
		if cfg.RefreshInterval <= 0 {
			cfg.RefreshInterval = DefaultTorRefreshEvery
		}
	}
	if strings.TrimSpace(cfg.ExtraEntries) == "" {
		cfg.ExtraEntries = os.Getenv("TOR_EXIT_EXTRA_IPS")
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	g := &TorGuard{
		cfg:        cfg,
		dnselCache: make(map[netip.Addr]dnselCacheEntry),
		logger:     logger,
	}
	if cfg.DNSELLookup != nil {
		fn := cfg.DNSELLookup
		g.dnselFn.Store(&fn)
	}

	ips, prefixes := parseTorSeedAndExtra(embeddedTorExitSeed, cfg.ExtraEntries)
	g.snapshot.Store(&torSnapshot{
		ips:      ips,
		prefixes: prefixes,
		updated:  time.Now().UTC(),
	})
	return g
}

// Count returns the number of Tor exit IPs currently loaded in memory.
func (g *TorGuard) Count() int {
	snap := g.snapshot.Load()
	if snap == nil {
		return 0
	}
	return len(snap.ips)
}

// Start activates background live refresh from Tor Project feeds and enables the cached Tor DNSEL
// fallback (unless TOR_DNSEL_ENABLED=false). Safe to cancel via ctx.
func (g *TorGuard) Start(ctx context.Context) {
	if g == nil {
		return
	}
	if g.dnselFn.Load() == nil && !strings.EqualFold(strings.TrimSpace(os.Getenv("TOR_DNSEL_ENABLED")), "false") {
		fn := net.DefaultResolver.LookupHost
		g.dnselFn.Store(&fn)
	}
	go func() {
		refreshCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		_ = g.Refresh(refreshCtx)
		cancel()

		ticker := time.NewTicker(g.cfg.RefreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tickCtx, tickCancel := context.WithTimeout(ctx, 20*time.Second)
				_ = g.Refresh(tickCtx)
				tickCancel()
			}
		}
	}()
}

// Refresh fetches official Tor Project bulk exit list and Onionoo IPv4+IPv6 exit relays.
// If feeds fail or yield fewer than 100 entries, the existing snapshot is retained (fail-safe).
func (g *TorGuard) Refresh(ctx context.Context) error {
	if g == nil {
		return nil
	}
	merged := make(map[netip.Addr]struct{}, 2500)
	var lastErr error

	if bulkURL := strings.TrimSpace(g.cfg.BulkExitURL); bulkURL != "" {
		if body, err := g.fetchURL(ctx, bulkURL, 2<<20); err == nil {
			parsePlainIPList(body, merged)
		} else {
			lastErr = err
		}
	}
	if onionooURL := strings.TrimSpace(g.cfg.OnionooURL); onionooURL != "" {
		if body, err := g.fetchURL(ctx, onionooURL, 8<<20); err == nil {
			parseOnionooExitSummary(body, merged)
		} else {
			lastErr = err
		}
	}

	if len(merged) < 100 {
		if lastErr != nil {
			g.logger.Warn("tor exit feed refresh incomplete; keeping previous snapshot", "fetched", len(merged), "err", lastErr)
			return lastErr
		}
		return fmt.Errorf("tor exit feed returned too few entries (%d)", len(merged))
	}

	extraIPs, extraPrefixes := parseExtraTorEntries(g.cfg.ExtraEntries)
	for ip := range extraIPs {
		merged[ip] = struct{}{}
	}
	g.snapshot.Store(&torSnapshot{
		ips:      merged,
		prefixes: extraPrefixes,
		updated:  time.Now().UTC(),
	})
	return nil
}

func (g *TorGuard) fetchURL(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "WhySignage-TorGuard/1.0")
	resp, err := g.cfg.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}

func parseTorSeedAndExtra(seed, extra string) (map[netip.Addr]struct{}, []netip.Prefix) {
	ips := make(map[netip.Addr]struct{}, 2500)
	parsePlainIPList([]byte(seed), ips)
	extraIPs, prefixes := parseExtraTorEntries(extra)
	for ip := range extraIPs {
		ips[ip] = struct{}{}
	}
	return ips, prefixes
}

func parseExtraTorEntries(extra string) (map[netip.Addr]struct{}, []netip.Prefix) {
	ips := make(map[netip.Addr]struct{})
	var prefixes []netip.Prefix
	fields := strings.FieldsFunc(extra, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\r' || r == '\n'
	})
	for _, f := range fields {
		s := strings.TrimSpace(f)
		if s == "" {
			continue
		}
		if strings.Contains(s, "/") {
			if p, err := netip.ParsePrefix(s); err == nil {
				prefixes = append(prefixes, p.Masked())
			}
			continue
		}
		if addr, ok := parseTorToken(s); ok {
			ips[addr] = struct{}{}
		}
	}
	return ips, prefixes
}

func parsePlainIPList(data []byte, dst map[netip.Addr]struct{}) {
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if addr, ok := parseTorToken(line); ok {
			dst[addr] = struct{}{}
		}
	}
}

func parseOnionooExitSummary(data []byte, dst map[netip.Addr]struct{}) {
	var payload struct {
		Relays []struct {
			Addresses []string `json:"a"`
		} `json:"relays"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return
	}
	for _, relay := range payload.Relays {
		for _, raw := range relay.Addresses {
			if addr, ok := parseTorToken(raw); ok {
				dst[addr] = struct{}{}
			}
		}
	}
}

func parseTorToken(raw string) (netip.Addr, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Addr{}, false
	}
	if strings.HasPrefix(s, "[") {
		if idx := strings.IndexByte(s, ']'); idx > 1 {
			s = s[1:idx]
		}
	} else if strings.Count(s, ":") == 1 {
		s = strings.SplitN(s, ":", 2)[0]
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() {
		return netip.Addr{}, false
	}
	return addr, true
}

// IsTorAddr checks whether addr is a known Tor exit node (snapshot + optional cached DNSEL).
func (g *TorGuard) IsTorAddr(ctx context.Context, addr netip.Addr) bool {
	if g == nil || !addr.IsValid() {
		return false
	}
	a := addr.Unmap()
	if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || !a.IsGlobalUnicast() {
		return false
	}
	if snap := g.snapshot.Load(); snap != nil {
		if _, ok := snap.ips[a]; ok {
			return true
		}
		for _, p := range snap.prefixes {
			if p.Contains(a) {
				return true
			}
		}
	}
	// Optional cached Tor DNSEL fallback for unseen IPv4 addresses.
	if a.Is4() {
		if fnPtr := g.dnselFn.Load(); fnPtr != nil && *fnPtr != nil {
			return g.checkDNSEL(ctx, a, *fnPtr)
		}
	}
	return false
}

func (g *TorGuard) checkDNSEL(ctx context.Context, a netip.Addr, lookup func(context.Context, string) ([]string, error)) bool {
	now := time.Now().UTC()
	g.dnselMu.RLock()
	if ent, ok := g.dnselCache[a]; ok && now.Before(ent.expiresAt) {
		g.dnselMu.RUnlock()
		return ent.isTor
	}
	g.dnselMu.RUnlock()

	oct := a.As4()
	query := fmt.Sprintf("%d.%d.%d.%d.dnsel.torproject.org", oct[3], oct[2], oct[1], oct[0])
	qCtx, cancel := context.WithTimeout(ctx, defaultDNSELTimeout)
	defer cancel()
	addrs, err := lookup(qCtx, query)
	isTor := false
	if err == nil {
		for _, res := range addrs {
			if strings.TrimSpace(res) == "127.0.0.2" {
				isTor = true
				break
			}
		}
	} else {
		// Only cache definitive NXDOMAIN; do not cache transient timeouts.
		var dnsErr *net.DNSError
		if !isDNSErrorNotFound(err, &dnsErr) {
			return false
		}
	}

	g.dnselMu.Lock()
	if len(g.dnselCache) >= defaultDNSELCacheMax {
		for k, v := range g.dnselCache {
			if !now.Before(v.expiresAt) || len(g.dnselCache) >= defaultDNSELCacheMax {
				delete(g.dnselCache, k)
				if len(g.dnselCache) < defaultDNSELCacheMax*3/4 {
					break
				}
			}
		}
	}
	g.dnselCache[a] = dnselCacheEntry{isTor: isTor, expiresAt: now.Add(defaultDNSELCacheTTL)}
	g.dnselMu.Unlock()
	return isTor
}

func isDNSErrorNotFound(err error, out **net.DNSError) bool {
	if err == nil {
		return false
	}
	if de, ok := err.(*net.DNSError); ok {
		*out = de
		return de.IsNotFound
	}
	return false
}

// IsTorRequest evaluates an incoming HTTP request against Tor exit intelligence
// using anti-spoofing right-to-left proxy extraction and CF-IPCountry: T1.
func (g *TorGuard) IsTorRequest(r *http.Request) (bool, string) {
	if g == nil || r == nil {
		return false, ""
	}
	trustProxy := g.cfg.TrustProxy || strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_PROXY_HEADERS")), "true")
	ip, cfTor := ExtractClientIP(r, trustProxy)
	if cfTor {
		return true, "cf_ipcountry_t1"
	}
	if ip.IsValid() && g.IsTorAddr(r.Context(), ip) {
		return true, "tor_exit_ip"
	}
	return false, ""
}

// Wrap returns an http.Handler middleware that rejects ALL requests arriving from Tor
// with 403 Forbidden (localized JSON for APIs/WebSockets, minimal CSP-hardened HTML for browsers).
func (g *TorGuard) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if blocked, reason := g.IsTorRequest(r); blocked {
			g.logger.Warn("blocked request from Tor exit node", "reason", reason, "method", r.Method, "path", r.URL.Path)
			writeTorForbiddenResponse(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

var torBlockedMessages = map[string]string{
	"it":    "L'accesso tramite rete Tor non è consentito su WhySignage Cloud.",
	"en":    "Access over the Tor network is not permitted on WhySignage Cloud.",
	"es":    "El acceso a través de la red Tor no está permitido en WhySignage Cloud.",
	"fr":    "L'accès via le réseau Tor n'est pas autorisé sur WhySignage Cloud.",
	"de":    "Der Zugriff über das Tor-Netzwerk ist auf WhySignage Cloud nicht zulässig.",
	"pt-PT": "O acesso através da rede Tor não é permitido no WhySignage Cloud.",
	"pt-BR": "O acesso pela rede Tor não é permitido no WhySignage Cloud.",
	"pl":    "Dostęp przez sieć Tor nie jest dozwolony w WhySignage Cloud.",
	"ru":    "Доступ через сеть Tor запрещён в WhySignage Cloud.",
	"zh":    "WhySignage Cloud 不允许通过 Tor 网络访问。",
	"hi":    "WhySignage Cloud पर Tor नेटवर्क के माध्यम से एक्सेस की अनुमति नहीं है।",
	"ja":    "WhySignage Cloud では Tor ネットワーク経由のアクセスは許可されていません。",
	"ar":    "غير مسموح بالوصول عبر شبكة Tor على WhySignage Cloud.",
	"he":    "הגישה דרך רשת Tor אינה מותרת ב-WhySignage Cloud.",
}

func detectLocaleFromRequest(r *http.Request, explicit string) string {
	candidates := []string{explicit}
	if r != nil {
		if q := strings.TrimSpace(r.URL.Query().Get("lang")); q != "" {
			candidates = append(candidates, q)
		}
		if al := strings.TrimSpace(r.Header.Get("Accept-Language")); al != "" {
			for _, part := range strings.Split(al, ",") {
				tag := strings.TrimSpace(strings.SplitN(part, ";", 2)[0])
				if tag != "" {
					candidates = append(candidates, tag)
				}
			}
		}
	}
	for _, raw := range candidates {
		l := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, "_", "-")))
		if l == "" {
			continue
		}
		switch {
		case l == "pt-br" || strings.HasPrefix(l, "pt-br-"):
			return "pt-BR"
		case l == "pt-pt" || l == "pt" || strings.HasPrefix(l, "pt-"):
			return "pt-PT"
		case strings.HasPrefix(l, "it"):
			return "it"
		case strings.HasPrefix(l, "es"):
			return "es"
		case strings.HasPrefix(l, "fr"):
			return "fr"
		case strings.HasPrefix(l, "de"):
			return "de"
		case strings.HasPrefix(l, "pl"):
			return "pl"
		case strings.HasPrefix(l, "ru"):
			return "ru"
		case strings.HasPrefix(l, "zh"):
			return "zh"
		case strings.HasPrefix(l, "hi"):
			return "hi"
		case strings.HasPrefix(l, "ja"):
			return "ja"
		case strings.HasPrefix(l, "ar"):
			return "ar"
		case strings.HasPrefix(l, "he") || strings.HasPrefix(l, "iw"):
			return "he"
		case strings.HasPrefix(l, "en"):
			return "en"
		}
	}
	return "en"
}

func writeTorForbiddenResponse(w http.ResponseWriter, r *http.Request) {
	loc := detectLocaleFromRequest(r, "")
	msg := torBlockedMessages[loc]
	if msg == "" {
		msg = torBlockedMessages["en"]
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	accept := strings.ToLower(r.Header.Get("Accept"))
	isAPI := strings.HasPrefix(r.URL.Path, "/api/") ||
		strings.HasPrefix(r.URL.Path, "/internal/") ||
		strings.HasPrefix(r.URL.Path, "/mcp") ||
		strings.HasPrefix(r.URL.Path, "/a2a") ||
		strings.EqualFold(r.Header.Get("Upgrade"), "websocket")

	if !isAPI && strings.Contains(accept, "text/html") && !strings.Contains(accept, "application/json") {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprintf(w, `<!doctype html><html lang="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>403 Forbidden · WhySignage Cloud</title><style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#0b1120;color:#e2e8f0;font-family:system-ui,-apple-system,sans-serif;padding:24px}main{max-width:460px;background:#111827;border:1px solid #1e293b;border-radius:16px;padding:28px;box-shadow:0 20px 50px rgba(0,0,0,.45)}h1{margin:0 0 12px;font-size:20px;color:#f8fafc}p{margin:0;line-height:1.55;color:#cbd5e1;font-size:15px}</style></head><body><main><h1>403 Forbidden</h1><p>%s</p></main></body></html>`, loc, msg)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error": msg,
		"code":  "tor_access_forbidden",
	})
}
