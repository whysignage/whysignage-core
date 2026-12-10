// SPDX-License-Identifier: AGPL-3.0-or-later

package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestClientIPRightToLeftAntiSpoofingAndCloudflare(t *testing.T) {
	// 1. Direct connection from Tor IP with forged XFF / CF-Connecting-IP / CF-IPCountry:
	//    must ignore all spoofed headers when RemoteAddr is not a trusted proxy!
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/status", nil)
	req.RemoteAddr = "185.220.101.1:54321"
	req.Header.Set("X-Forwarded-For", "8.8.8.8, 172.64.10.5")
	req.Header.Set("CF-Connecting-IP", "8.8.8.8")
	req.Header.Set("CF-IPCountry", "IT")
	ip, cfTor := ExtractClientIP(req, false)
	if ip.String() != "185.220.101.1" || cfTor {
		t.Fatalf("direct peer spoofed: got ip=%v cfTor=%v", ip, cfTor)
	}

	// 2. Behind local Caddy (127.0.0.1), attacker sends forged XFF "8.8.8.8, 172.64.10.5"
	//    and connects directly to Caddy from Tor IP 185.220.101.1.
	//    Caddy appends 185.220.101.1 at the right end of XFF!
	//    Right-to-left walk MUST stop at 185.220.101.1 (ignoring fake 172.64.10.5 & 8.8.8.8).
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/cloud/signup", nil)
	req2.RemoteAddr = "127.0.0.1:44444"
	req2.Header.Set("X-Forwarded-For", "8.8.8.8, 172.64.10.5, 185.220.101.1")
	req2.Header.Set("CF-Connecting-IP", "8.8.8.8")
	req2.Header.Set("CF-IPCountry", "IT")
	ip2, _ := ExtractClientIP(req2, true)
	if ip2.String() != "185.220.101.1" {
		t.Fatalf("Caddy right-to-left walk defeated by spoofed XFF: got %v", ip2)
	}

	// 3. Behind Cloudflare -> Caddy: Cloudflare appends real visitor 185.220.101.1,
	//    Caddy appends Cloudflare edge 172.64.10.5, and Cloudflare sets CF-IPCountry: T1.
	req3 := httptest.NewRequest(http.MethodGet, "/", nil)
	req3.RemoteAddr = "127.0.0.1:44445"
	req3.Header.Set("X-Forwarded-For", "8.8.8.8, 185.220.101.1, 172.64.10.5")
	req3.Header.Set("CF-Connecting-IP", "185.220.101.1")
	req3.Header.Set("CF-IPCountry", "T1")
	ip3, cfTor3 := ExtractClientIP(req3, true)
	if ip3.String() != "185.220.101.1" || !cfTor3 {
		t.Fatalf("Cloudflare path failed: got ip=%v cfTor=%v", ip3, cfTor3)
	}

	// 4. IPv4-mapped IPv6 address must unmap cleanly to IPv4.
	req4 := httptest.NewRequest(http.MethodGet, "/", nil)
	req4.RemoteAddr = "[::ffff:185.220.101.1]:12345"
	ip4, _ := ExtractClientIP(req4, false)
	if ip4.String() != "185.220.101.1" || !ip4.Is4() {
		t.Fatalf("expected unmapped IPv4 185.220.101.1, got %v", ip4)
	}
}

func TestTorGuardSeedFeedRefreshDNSELAndResponses(t *testing.T) {
	// Verify real embedded seed loaded >= 1000 IPv4+IPv6 exits.
	base := NewTorGuard(TorGuardConfig{ExtraEntries: "198.51.100.77, 2001:db8:dead::beef/128"})
	if base.Count() < 1000 {
		t.Fatalf("expected >= 1000 embedded Tor exits, got %d", base.Count())
	}

	// Pick one real IPv4 and one real IPv6 from embedded seed.
	var seedV4, seedV6 netip.Addr
	for addr := range base.snapshot.Load().ips {
		if addr.Is4() && !seedV4.IsValid() {
			seedV4 = addr
		}
		if addr.Is6() && !seedV6.IsValid() {
			seedV6 = addr
		}
		if seedV4.IsValid() && seedV6.IsValid() {
			break
		}
	}
	if !seedV4.IsValid() || !seedV6.IsValid() {
		t.Fatalf("embedded seed must contain both IPv4 and IPv6 Tor exits")
	}

	okHandler := base.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))

	// 1. Seed IPv4 blocked on API -> 403 JSON with localized IT message.
	r1 := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	r1.RemoteAddr = "127.0.0.1:12345"
	r1.Header.Set("X-Forwarded-For", "8.8.8.8, "+seedV4.String())
	r1.Header.Set("Accept-Language", "it-IT,it;q=0.9")
	w1 := httptest.NewRecorder()
	okHandler.ServeHTTP(w1, r1)
	if w1.Code != http.StatusForbidden || !strings.Contains(w1.Body.String(), `"tor_access_forbidden"`) || !strings.Contains(w1.Body.String(), "rete Tor") {
		t.Fatalf("expected 403 localized IT JSON for Tor IPv4, got %d %s", w1.Code, w1.Body.String())
	}

	// 2. Seed IPv6 blocked on browser HTML page -> 403 HTML with strict CSP.
	r2 := httptest.NewRequest(http.MethodGet, "/", nil)
	r2.RemoteAddr = "127.0.0.1:12345"
	r2.Header.Set("X-Forwarded-For", seedV6.String())
	r2.Header.Set("Accept", "text/html,application/xhtml+xml")
	r2.Header.Set("Accept-Language", "en-US,en;q=0.9")
	w2 := httptest.NewRecorder()
	okHandler.ServeHTTP(w2, r2)
	if w2.Code != http.StatusForbidden || !strings.Contains(w2.Header().Get("Content-Type"), "text/html") || !strings.Contains(w2.Body.String(), "Tor network") {
		t.Fatalf("expected 403 HTML for Tor IPv6, got %d ct=%s body=%s", w2.Code, w2.Header().Get("Content-Type"), w2.Body.String())
	}

	// 3. IPv4-mapped IPv6 form of Tor exit IPv4 also blocked!
	r3 := httptest.NewRequest(http.MethodGet, "/api/v1/devices", nil)
	r3.RemoteAddr = "[::ffff:" + seedV4.String() + "]:4433"
	w3 := httptest.NewRecorder()
	okHandler.ServeHTTP(w3, r3)
	if w3.Code != http.StatusForbidden {
		t.Fatalf("IPv4-mapped IPv6 Tor exit bypassed guard: %d", w3.Code)
	}

	// 4. CF-IPCountry: T1 blocks even an unseen IP!
	r4 := httptest.NewRequest(http.MethodGet, "/api/v1/playlists", nil)
	r4.RemoteAddr = "127.0.0.1:50000"
	r4.Header.Set("X-Forwarded-For", "198.51.100.200, 172.64.10.5")
	r4.Header.Set("CF-IPCountry", "T1")
	w4 := httptest.NewRecorder()
	okHandler.ServeHTTP(w4, r4)
	if w4.Code != http.StatusForbidden {
		t.Fatalf("CF-IPCountry: T1 should be blocked with 403, got %d", w4.Code)
	}

	// 5. Normal public IP & loopback /healthz allowed.
	r5 := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	r5.RemoteAddr = "127.0.0.1:50001"
	w5 := httptest.NewRecorder()
	okHandler.ServeHTTP(w5, r5)
	if w5.Code != http.StatusOK {
		t.Fatalf("loopback /healthz blocked unexpectedly: %d", w5.Code)
	}

	// 6. Tor DNSEL fallback catches unseen IPv4 returning 127.0.0.2 and caches result.
	dnselCalls := 0
	dnselGuard := NewTorGuard(TorGuardConfig{
		DNSELLookup: func(_ context.Context, host string) ([]string, error) {
			dnselCalls++
			if host == "99.100.51.198.dnsel.torproject.org" {
				return []string{"127.0.0.2"}, nil
			}
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		},
	})
	unseenTor := netip.MustParseAddr("198.51.100.99")
	if !dnselGuard.IsTorAddr(context.Background(), unseenTor) {
		t.Fatal("expected DNSEL 127.0.0.2 to flag Tor exit")
	}
	if !dnselGuard.IsTorAddr(context.Background(), unseenTor) || dnselCalls != 1 {
		t.Fatalf("expected cached DNSEL result (calls=%d)", dnselCalls)
	}
	cleanIP := netip.MustParseAddr("198.51.100.88")
	if dnselGuard.IsTorAddr(context.Background(), cleanIP) {
		t.Fatal("clean IP falsely flagged by DNSEL")
	}

	// 7. Live feed refresh (bulk + Onionoo IPv4/IPv6) & fail-safe retention on upstream 500.
	failFeeds := false
	feedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failFeeds {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if r.URL.Path == "/bulk" {
			for i := 1; i <= 110; i++ {
				fmt.Fprintf(w, "198.51.100.%d\n", i)
			}
			return
		}
		fmt.Fprint(w, `{"relays":[{"a":["203.0.113.10","[2606:4700:dead::1]:9001"]}]}`)
	}))
	defer feedSrv.Close()

	live := NewTorGuard(TorGuardConfig{
		BulkExitURL: feedSrv.URL + "/bulk",
		OnionooURL:  feedSrv.URL + "/onionoo",
		HTTPClient:  feedSrv.Client(),
	})
	if err := live.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh failed: %v", err)
	}
	if !live.IsTorAddr(context.Background(), netip.MustParseAddr("203.0.113.10")) ||
		!live.IsTorAddr(context.Background(), netip.MustParseAddr("2606:4700:dead::1")) {
		t.Fatal("expected Onionoo IPv4 and bracketed IPv6 exits to be loaded")
	}
	// Upstream outage must retain existing snapshot!
	failFeeds = true
	if err := live.Refresh(context.Background()); err == nil {
		t.Fatal("expected refresh error when feeds return 500")
	}
	if !live.IsTorAddr(context.Background(), netip.MustParseAddr("203.0.113.10")) {
		t.Fatal("fail-safe snapshot lost after upstream 500")
	}
}

func TestDisposableEmailGuardLayers(t *testing.T) {
	mxCalls := 0
	guard := NewDisposableEmailGuard(DisposableGuardConfig{
		ExtraDomains: "custom-burner.test",
		MXLookup: func(_ context.Context, domain string) ([]*net.MX, error) {
			mxCalls++
			switch domain {
			case "fresh-zero-day-burner.xyz":
				// Zero-day burner domain whose MX points to YOPmail!
				return []*net.MX{{Host: "mail.yopmail.com.", Pref: 10}}, nil
			case "null-mx-domain.com":
				// RFC 7505 Null MX
				return []*net.MX{{Host: ".", Pref: 0}}, nil
			case "does-not-exist-9999.com":
				return nil, &net.DNSError{Err: "no such host", Name: domain, IsNotFound: true}
			case "dns-timeout-corp.it":
				return nil, errors.New("i/o timeout")
			case "azienda-vera.it":
				return []*net.MX{{Host: "aspmx.l.google.com.", Pref: 1}}, nil
			default:
				return []*net.MX{{Host: "mx." + domain + ".", Pref: 10}}, nil
			}
		},
	})
	if guard.Count() < 3500 {
		t.Fatalf("expected >= 3500 embedded disposable domains, got %d", guard.Count())
	}

	blockedCases := []string{
		"test@mailinator.com",
		"user+tag@YOPMAIL.COM.",
		"abc@sub.deep.mailinator.com",
		"anon@10minutemail.com",
		"tmp@mail.tm",
		"burner@custom-burner.test",
		"smuggle@yopmail\u3002com",
		"hidden@secret.onion",
		"zero@fresh-zero-day-burner.xyz",
		"nobody@null-mx-domain.com",
		"ghost@does-not-exist-9999.com",
	}
	for _, em := range blockedCases {
		if err := guard.ValidateEmail(context.Background(), em, "it"); err == nil {
			t.Errorf("expected disposable/invalid email %q to be blocked", em)
		}
	}

	allowedCases := []string{
		"mario@azienda-vera.it",
		"billing+whysignage@azienda-vera.it",
		"owner@gmail.com",
		"info@advixy.com",
		"timeout@dns-timeout-corp.it", // transient DNS timeout fails open
	}
	for _, em := range allowedCases {
		if err := guard.ValidateEmail(context.Background(), em, "en"); err != nil {
			t.Errorf("expected legitimate email %q to be allowed, got: %v", em, err)
		}
	}
	// Verify MX caching worked for azienda-vera.it (2 calls above should hit cache once)
	before := mxCalls
	if err := guard.ValidateEmail(context.Background(), "other@azienda-vera.it", "it"); err != nil {
		t.Fatalf("unexpected error on cached domain: %v", err)
	}
	if mxCalls != before {
		t.Fatalf("expected MX lookup cache hit for azienda-vera.it, calls jumped %d -> %d", before, mxCalls)
	}
}
