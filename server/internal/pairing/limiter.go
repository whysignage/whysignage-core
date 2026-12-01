package pairing

import (
	"time"

	"github.com/whysignage/whysignage-core/pkg/ratelimit"
)

// RateLimiter implements a sliding-window IP and subnet (/24 IPv4, /48 IPv6)
// rate limiter with temporary exponential ban backoff.
type RateLimiter struct {
	*ratelimit.Limiter
}

// NewRateLimiter creates an IP/subnet rate limiter allowing maxPerWindow requests per IP
// and 3x maxPerWindow per /24 IPv4 or /48 IPv6 subnet per window.
func NewRateLimiter(maxPerWindow int, window time.Duration) *RateLimiter {
	return &RateLimiter{Limiter: ratelimit.New(maxPerWindow, maxPerWindow*3, window)}
}

// NewRateLimiterWithSubnet creates a sliding-window IP and subnet rate limiter with explicit caps.
func NewRateLimiterWithSubnet(maxPerIP, maxPerSubnet int, window time.Duration) *RateLimiter {
	return &RateLimiter{Limiter: ratelimit.New(maxPerIP, maxPerSubnet, window)}
}
