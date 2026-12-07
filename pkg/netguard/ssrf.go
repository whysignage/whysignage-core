package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/pqc"
)

// AllowPrivateURLs reports whether explicit opt-in allows private/loopback outbound HTTP targets (for local testing/LAN labs).
func AllowPrivateURLs() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS")))
	return v == "1" || v == "true" || v == "yes"
}

// IsBlockedIP reports whether ip belongs to loopback, private RFC1918/ULA, link-local (cloud metadata 169.254.169.254), unspecified, or multicast space.
func IsBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		// CGNAT 100.64.0.0/10
		if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			return true
		}
	}
	return false
}

// ValidateURL validates that rawURL is http/https and does not target blocked private/loopback hosts unless allowPrivate is true.
func ValidateURL(rawURL string, allowPrivate bool) error {
	clean := strings.TrimSpace(rawURL)
	u, err := url.Parse(clean)
	if err != nil {
		return fmt.Errorf("invalid url: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return errors.New("unsupported URL scheme: only http and https are allowed")
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("URL host is required")
	}
	if allowPrivate {
		return nil
	}
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".local") {
		return fmt.Errorf("blocked private host: %s", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if IsBlockedIP(ip) {
			return fmt.Errorf("blocked private IP: %s", ip.String())
		}
		return nil
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return fmt.Errorf("failed resolving host %s", host)
	}
	for _, ip := range ips {
		if IsBlockedIP(ip) {
			return fmt.Errorf("blocked private resolved IP %s for host %s", ip.String(), host)
		}
	}
	return nil
}

// NewHTTPClient builds an HTTP client that enforces SSRF IP validation at dial time and on HTTP redirects.
func NewHTTPClient(timeout time.Duration, allowPrivate bool) *http.Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		TLSClientConfig: pqc.M2MClientTLSConfig(nil),
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if !allowPrivate {
				if ip := net.ParseIP(host); ip != nil {
					if IsBlockedIP(ip) {
						return nil, fmt.Errorf("blocked private dial IP: %s", ip.String())
					}
					return dialer.DialContext(ctx, network, addr)
				}
				ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
				if err != nil || len(ips) == 0 {
					return nil, fmt.Errorf("dns lookup failed for %s", host)
				}
				for _, ipa := range ips {
					if !IsBlockedIP(ipa.IP) {
						return dialer.DialContext(ctx, network, net.JoinHostPort(ipa.IP.String(), port))
					}
				}
				return nil, fmt.Errorf("blocked private dial target for host: %s", host)
			}
			return dialer.DialContext(ctx, network, addr)
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			return ValidateURL(req.URL.String(), allowPrivate)
		},
	}
}
