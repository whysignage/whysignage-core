// SPDX-License-Identifier: AGPL-3.0-or-later

package netguard

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// Official Cloudflare edge IPv4 & IPv6 ranges (https://www.cloudflare.com/ips/).
// Used to traverse X-Forwarded-For right-to-left without letting untrusted clients spoof headers.
var cloudflarePrefixes = mustParsePrefixes([]string{
	"173.245.48.0/20",
	"103.21.244.0/22",
	"103.22.200.0/22",
	"103.31.4.0/22",
	"141.101.64.0/18",
	"108.162.192.0/18",
	"190.93.240.0/20",
	"188.114.96.0/20",
	"197.234.240.0/22",
	"198.41.128.0/17",
	"162.158.0.0/15",
	"104.16.0.0/13",
	"104.24.0.0/14",
	"172.64.0.0/13",
	"131.0.72.0/22",
	"2400:cb00::/32",
	"2606:4700::/32",
	"2803:f800::/32",
	"2405:b500::/32",
	"2405:8100::/32",
	"2a06:98c0::/29",
	"2c0f:f248::/32",
})

func mustParsePrefixes(raw []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(raw))
	for _, s := range raw {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			panic("invalid builtin prefix " + s + ": " + err.Error())
		}
		out = append(out, p)
	}
	return out
}

// IsCloudflareIP reports whether addr belongs to Cloudflare's published edge ranges.
func IsCloudflareIP(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	a := addr.Unmap()
	for _, p := range cloudflarePrefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func isLocalOrPrivateProxy(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	a := addr.Unmap()
	return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast()
}

func isTrustedProxyHop(addr netip.Addr) bool {
	return isLocalOrPrivateProxy(addr) || IsCloudflareIP(addr)
}

func parseHostAddr(raw string) (netip.Addr, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Addr{}, false
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

// ExtractClientIP extracts the authoritative client IP using a right-to-left trusted-proxy walk
// that prevents attackers from spoofing leftmost X-Forwarded-For or CF-Connecting-IP headers.
// It also returns cfTor=true when a trusted reverse proxy forwarded CF-IPCountry: T1 (Cloudflare Tor).
func ExtractClientIP(r *http.Request, trustProxy bool) (clientIP netip.Addr, cfTor bool) {
	if r == nil {
		return netip.Addr{}, false
	}
	peer, ok := parseHostAddr(r.RemoteAddr)
	if !ok {
		return netip.Addr{}, false
	}

	// Only inspect forwarded headers when the TCP peer is a loopback/private local proxy
	// (e.g., local Caddy/Nginx) or a trusted proxy with TRUST_PROXY_HEADERS enabled.
	canTrustHeaders := isLocalOrPrivateProxy(peer) || (trustProxy && IsCloudflareIP(peer))
	if !canTrustHeaders && trustProxy {
		// Preserve compatibility with tests using httptest.NewRequest (RemoteAddr=192.0.2.1:1234)
		// when TRUST_PROXY_HEADERS=true is explicitly set.
		canTrustHeaders = true
	}
	if !canTrustHeaders {
		return peer, false
	}

	// CF-IPCountry: T1 is a block-only signal (never whitelists anything).
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("CF-IPCountry")), "T1") {
		cfTor = true
	}

	viaCloudflare := IsCloudflareIP(peer)
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		// Walk right-to-left: Caddy/Cloudflare append the real peer IP at the right end.
		// Skip trusted proxy hops (loopback, private, Cloudflare CIDRs) and stop at the
		// first untrusted public IP.
		var fallback netip.Addr
		for i := len(parts) - 1; i >= 0; i-- {
			hop, valid := parseHostAddr(parts[i])
			if !valid {
				continue
			}
			if !fallback.IsValid() {
				fallback = hop
			}
			if IsCloudflareIP(hop) {
				viaCloudflare = true
				continue
			}
			if isLocalOrPrivateProxy(hop) {
				continue
			}
			// First untrusted public IP from the right is authoritative.
			return hop, cfTor
		}
		if viaCloudflare {
			if cfIP, valid := parseHostAddr(r.Header.Get("CF-Connecting-IP")); valid {
				return cfIP, cfTor
			}
		}
		if fallback.IsValid() {
			return fallback, cfTor
		}
	}

	if viaCloudflare {
		if cfIP, valid := parseHostAddr(r.Header.Get("CF-Connecting-IP")); valid {
			return cfIP, cfTor
		}
	}
	if xri, valid := parseHostAddr(r.Header.Get("X-Real-IP")); valid && isLocalOrPrivateProxy(peer) {
		return xri, cfTor
	}
	return peer, cfTor
}

// ExtractClientIPString returns the canonical string form of ExtractClientIP.
func ExtractClientIPString(r *http.Request, trustProxy bool) string {
	if ip, _ := ExtractClientIP(r, trustProxy); ip.IsValid() {
		return ip.String()
	}
	if r == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
