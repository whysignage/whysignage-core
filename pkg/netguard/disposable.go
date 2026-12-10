// SPDX-License-Identifier: AGPL-3.0-or-later

package netguard

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

//go:embed disposable_domains.txt
var embeddedDisposableDomains string

const (
	DefaultDisposableDomainsURL    = "https://raw.githubusercontent.com/disposable-email-domains/disposable-email-domains/main/disposable_email_blocklist.conf"
	DefaultDisposableRefreshEvery  = 12 * time.Hour
	defaultMXCacheMax              = 8192
	defaultMXCacheTTL              = 30 * time.Minute
	defaultMXLookupTimeout         = 2500 * time.Millisecond
)

var neverBlockAllowlist = map[string]struct{}{
	"gmail.com": {}, "googlemail.com": {}, "google.com": {},
	"outlook.com": {}, "hotmail.com": {}, "hotmail.it": {}, "hotmail.es": {}, "hotmail.fr": {}, "hotmail.de": {},
	"live.com": {}, "live.it": {}, "msn.com": {},
	"icloud.com": {}, "me.com": {}, "mac.com": {},
	"yahoo.com": {}, "yahoo.it": {}, "yahoo.es": {}, "yahoo.fr": {}, "yahoo.de": {}, "yahoo.co.uk": {}, "ymail.com": {},
	"proton.me": {}, "protonmail.com": {}, "protonmail.ch": {}, "pm.me": {},
	"tuta.com": {}, "tutanota.com": {}, "tutanota.de": {}, "tutamail.com": {}, "keemail.me": {},
	"fastmail.com": {}, "fastmail.fm": {},
	"zoho.com": {}, "zohomail.eu": {}, "zohomail.com": {},
	"aol.com": {}, "gmx.com": {}, "gmx.de": {}, "gmx.net": {}, "web.de": {}, "mail.com": {}, "yandex.com": {}, "yandex.ru": {},
	"libero.it": {}, "virgilio.it": {}, "tin.it": {}, "alice.it": {}, "tim.it": {}, "tiscali.it": {}, "fastwebnet.it": {},
	"pec.it": {}, "legalmail.it": {}, "arubapec.it": {}, "aruba.it": {}, "postecert.it": {}, "poste.it": {},
	"orange.fr": {}, "wanadoo.fr": {}, "free.fr": {}, "laposte.net": {}, "sfr.fr": {},
	"t-online.de": {}, "telefonica.net": {}, "movistar.es": {},
	"example.com": {}, "example.org": {}, "example.net": {}, "example.jp": {},
	"whysignage.com": {}, "advixy.com": {},
}

var disposableEmailMessages = map[string]string{
	"it":    "Gli indirizzi email temporanei o usa-e-getta non sono consentiti. Utilizza un indirizzo email aziendale o permanente.",
	"en":    "Temporary or disposable email addresses are not allowed. Please use a permanent business email address.",
	"es":    "No se permiten correos electrónicos temporales o desechables. Utiliza un correo profesional permanente.",
	"fr":    "Les adresses e-mail temporaires ou jetables ne sont pas autorisées. Veuillez utiliser une adresse e-mail professionnelle permanente.",
	"de":    "Temporäre oder Wegwerf-E-Mail-Adressen sind nicht zulässig. Bitte verwenden Sie eine dauerhafte geschäftliche E-Mail-Adresse.",
	"pt-PT": "Endereços de e-mail temporários ou descartáveis não são permitidos. Utilize um endereço de e-mail profissional permanente.",
	"pt-BR": "Endereços de e-mail temporários ou descartáveis não são permitidos. Use um endereço de e-mail corporativo permanente.",
	"pl":    "Tymczasowe lub jednorazowe adresy e-mail są niedozwolone. Użyj stałego służbowego adresu e-mail.",
	"ru":    "Временные или одноразовые адреса электронной почты запрещены. Используйте постоянный корпоративный адрес.",
	"zh":    "不允许使用临时或一次性电子邮箱地址，请使用永久的企业邮箱。",
	"hi":    "अस्थायी या डिस्पोजेबल ईमेल पते की अनुमति नहीं है। कृपया स्थायी व्यावसायिक ईमेल पता उपयोग करें।",
	"ja":    "一時的または使い捨てのメールアドレスは使用できません。永続的なビジネス用メールアドレスをご使用ください。",
	"ar":    "عناوين البريد الإلكتروني المؤقتة أو القابلة للاستخدام مرة واحدة غير مسموح بها. يرجى استخدام بريد عمل دائم.",
	"he":    "כתובות דוא\"ל זמניות או חד-פעמיות אינן מותרות. אנא השתמש בכתובת דוא\"ל עסקית קבועה.",
}

// DisposableEmailError is returned when an email fails temporary/disposable or MX checks.
type DisposableEmailError struct {
	Reason  string
	Message string
	Locale  string
}

func (e *DisposableEmailError) Error() string { return e.Message }

// DisposableGuardConfig configures disposable email blocking.
type DisposableGuardConfig struct {
	FeedURL         string
	RefreshInterval time.Duration
	ExtraDomains    string // comma/whitespace-separated extra domains (defaults to DISPOSABLE_EXTRA_DOMAINS)
	HTTPClient      *http.Client
	MXLookup        func(ctx context.Context, name string) ([]*net.MX, error)
	Logger          *slog.Logger
}

type mxCacheEntry struct {
	blocked   bool
	reason    string
	expiresAt time.Time
}

// DisposableEmailGuard blocks temporary/disposable email addresses via canonicalization,
// parent-suffix matching against 11,000+ embedded + auto-updated disposable domains,
// and cached DNS MX target verification (catching zero-day burner domains & Null MX/NXDOMAIN).
type DisposableEmailGuard struct {
	cfg     DisposableGuardConfig
	domains atomic.Pointer[map[string]struct{}]

	mxMu    sync.RWMutex
	mxCache map[string]mxCacheEntry
	mxFn    atomic.Pointer[func(context.Context, string) ([]*net.MX, error)]

	logger *slog.Logger
}

// NewDisposableEmailGuard creates a DisposableEmailGuard loaded with the embedded domain list.
// It performs no network or DNS I/O until Start(ctx) is called (or MXLookup is injected).
func NewDisposableEmailGuard(cfg DisposableGuardConfig) *DisposableEmailGuard {
	if strings.TrimSpace(cfg.FeedURL) == "" {
		if v := strings.TrimSpace(os.Getenv("DISPOSABLE_DOMAINS_URL")); v != "" {
			cfg.FeedURL = v
		} else {
			cfg.FeedURL = DefaultDisposableDomainsURL
		}
	}
	if cfg.RefreshInterval <= 0 {
		if raw := strings.TrimSpace(os.Getenv("DISPOSABLE_REFRESH_INTERVAL")); raw != "" {
			if d, err := time.ParseDuration(raw); err == nil && d >= 5*time.Minute {
				cfg.RefreshInterval = d
			}
		}
		if cfg.RefreshInterval <= 0 {
			cfg.RefreshInterval = DefaultDisposableRefreshEvery
		}
	}
	if strings.TrimSpace(cfg.ExtraDomains) == "" {
		cfg.ExtraDomains = os.Getenv("DISPOSABLE_EXTRA_DOMAINS")
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	g := &DisposableEmailGuard{
		cfg:     cfg,
		mxCache: make(map[string]mxCacheEntry),
		logger:  logger,
	}
	if cfg.MXLookup != nil {
		fn := cfg.MXLookup
		g.mxFn.Store(&fn)
	}
	base := buildDisposableDomainMap(embeddedDisposableDomains, cfg.ExtraDomains)
	g.domains.Store(&base)
	return g
}

// Count returns the number of disposable domains currently loaded.
func (g *DisposableEmailGuard) Count() int {
	m := g.domains.Load()
	if m == nil {
		return 0
	}
	return len(*m)
}

// Start activates live periodic disposable-domain feed refresh and DNS MX verification
// (unless DISPOSABLE_VERIFY_MX=false).
func (g *DisposableEmailGuard) Start(ctx context.Context) {
	if g == nil {
		return
	}
	if g.mxFn.Load() == nil && !strings.EqualFold(strings.TrimSpace(os.Getenv("DISPOSABLE_VERIFY_MX")), "false") {
		fn := net.DefaultResolver.LookupMX
		g.mxFn.Store(&fn)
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

// Refresh downloads the configured disposable domain blocklist, merges with the embedded baseline,
// applies the neverBlockAllowlist, and swaps the map atomically.
func (g *DisposableEmailGuard) Refresh(ctx context.Context) error {
	if g == nil || strings.TrimSpace(g.cfg.FeedURL) == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.cfg.FeedURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "WhySignage-DisposableGuard/1.0")
	resp, err := g.cfg.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, g.cfg.FeedURL)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	merged := buildDisposableDomainMap(embeddedDisposableDomains+"\n"+string(body), g.cfg.ExtraDomains)
	if len(merged) < 1000 {
		return fmt.Errorf("disposable feed merged set unexpectedly small (%d)", len(merged))
	}
	g.domains.Store(&merged)
	return nil
}

func buildDisposableDomainMap(rawList, extra string) map[string]struct{} {
	out := make(map[string]struct{}, 12000)
	addDomain := func(s string) {
		d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
		if d == "" || strings.HasPrefix(d, "#") || !isValidASCIIDomain(d) {
			return
		}
		if _, safe := neverBlockAllowlist[d]; safe {
			return
		}
		out[d] = struct{}{}
	}
	sc := bufio.NewScanner(strings.NewReader(rawList))
	for sc.Scan() {
		addDomain(sc.Text())
	}
	for _, f := range strings.FieldsFunc(extra, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\r' || r == '\n'
	}) {
		addDomain(f)
	}
	return out
}

func isValidASCIIDomain(domain string) bool {
	if len(domain) < 3 || len(domain) > 253 {
		return false
	}
	if net.ParseIP(domain) != nil {
		return false
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return false
	}
	for _, lbl := range labels {
		if len(lbl) == 0 || len(lbl) > 63 || lbl[0] == '-' || lbl[len(lbl)-1] == '-' {
			return false
		}
		for i := 0; i < len(lbl); i++ {
			c := lbl[i]
			if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
				return false
			}
		}
	}
	tld := labels[len(labels)-1]
	if len(tld) < 2 {
		return false
	}
	allDigits := true
	for i := 0; i < len(tld); i++ {
		if tld[i] < '0' || tld[i] > '9' {
			allDigits = false
			break
		}
	}
	return !allDigits
}

// IsDisposableDomain checks whether domain or any of its parent domain suffixes
// belongs to the disposable email blocklist (respecting neverBlockAllowlist).
func (g *DisposableEmailGuard) IsDisposableDomain(rawDomain string) bool {
	if g == nil {
		return false
	}
	d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(rawDomain)), ".")
	if d == "" {
		return false
	}
	if strings.HasSuffix(d, ".onion") || d == "onion" {
		return true
	}
	if _, safe := neverBlockAllowlist[d]; safe {
		return false
	}
	domPtr := g.domains.Load()
	if domPtr == nil {
		return false
	}
	domMap := *domPtr
	// Suffix walk defeats wildcard subdomains like random123.mailinator.com.
	cur := d
	for {
		if _, safe := neverBlockAllowlist[cur]; safe {
			return false
		}
		if _, blocked := domMap[cur]; blocked {
			return true
		}
		dot := strings.IndexByte(cur, '.')
		if dot < 0 || dot >= len(cur)-1 {
			break
		}
		cur = cur[dot+1:]
		if !strings.Contains(cur, ".") {
			break
		}
	}
	return false
}

// ValidateEmail checks email syntax, ASCII domain safety, disposable domain/subdomain list,
// and (when MX lookup is enabled) DNS MX existence, Null MX, and zero-day disposable MX targets.
func (g *DisposableEmailGuard) ValidateEmail(ctx context.Context, email, locale string) error {
	if g == nil {
		return nil
	}
	loc := detectLocaleFromRequest(nil, locale)
	msg := disposableEmailMessages[loc]
	if msg == "" {
		msg = disposableEmailMessages["en"]
	}

	clean := strings.ToLower(strings.TrimSpace(email))
	if len(clean) < 3 || len(clean) > 254 || strings.ContainsFunc(clean, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return &DisposableEmailError{Reason: "invalid_email", Message: msg, Locale: loc}
	}
	at := strings.IndexByte(clean, '@')
	if at <= 0 || at >= len(clean)-3 || strings.IndexByte(clean[at+1:], '@') >= 0 {
		return &DisposableEmailError{Reason: "invalid_email", Message: msg, Locale: loc}
	}
	domain := strings.TrimSuffix(clean[at+1:], ".")
	if !isValidASCIIDomain(domain) {
		return &DisposableEmailError{Reason: "invalid_domain", Message: msg, Locale: loc}
	}
	if g.IsDisposableDomain(domain) {
		return &DisposableEmailError{Reason: "disposable_domain", Message: msg, Locale: loc}
	}

	if fnPtr := g.mxFn.Load(); fnPtr != nil && *fnPtr != nil {
		if _, safe := neverBlockAllowlist[domain]; !safe {
			if blocked, reason := g.checkDomainMX(ctx, domain, *fnPtr); blocked {
				return &DisposableEmailError{Reason: reason, Message: msg, Locale: loc}
			}
		}
	}
	return nil
}

func (g *DisposableEmailGuard) checkDomainMX(ctx context.Context, domain string, lookup func(context.Context, string) ([]*net.MX, error)) (bool, string) {
	now := time.Now().UTC()
	g.mxMu.RLock()
	if ent, ok := g.mxCache[domain]; ok && now.Before(ent.expiresAt) {
		g.mxMu.RUnlock()
		return ent.blocked, ent.reason
	}
	g.mxMu.RUnlock()

	qCtx, cancel := context.WithTimeout(ctx, defaultMXLookupTimeout)
	defer cancel()
	mxs, err := lookup(qCtx, domain)
	blocked := false
	reason := ""
	if err != nil {
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			blocked = true
			reason = "mx_not_found"
		} else {
			// Transient DNS timeout / servfail: fail open without caching so real B2B signups aren't broken.
			return false, ""
		}
	} else if len(mxs) == 0 {
		blocked = true
		reason = "no_mx_records"
	} else {
		validHostCount := 0
		for _, mx := range mxs {
			host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(mx.Host)), ".")
			if host == "" {
				continue
			}
			validHostCount++
			if g.IsDisposableDomain(host) {
				blocked = true
				reason = "disposable_mx_host"
				break
			}
		}
		if !blocked && validHostCount == 0 {
			// RFC 7505 Null MX ("0 .") explicitly indicates domain does not accept email.
			blocked = true
			reason = "null_mx"
		}
	}

	g.mxMu.Lock()
	if len(g.mxCache) >= defaultMXCacheMax {
		for k, v := range g.mxCache {
			if !now.Before(v.expiresAt) || len(g.mxCache) >= defaultMXCacheMax {
				delete(g.mxCache, k)
				if len(g.mxCache) < defaultMXCacheMax*3/4 {
					break
				}
			}
		}
	}
	g.mxCache[domain] = mxCacheEntry{blocked: blocked, reason: reason, expiresAt: now.Add(defaultMXCacheTTL)}
	g.mxMu.Unlock()
	return blocked, reason
}
