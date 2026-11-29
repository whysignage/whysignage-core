package ratelimit

import (
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// Limiter implements a sliding-window IP and subnet (/24 IPv4, /48 IPv6)
// rate limiter with temporary exponential ban backoff.
type Limiter struct {
	mu           sync.Mutex
	maxPerIP     int
	maxPerSubnet int
	window       time.Duration
	hits         map[string][]time.Time
	bannedUntil  map[string]time.Time
	strikes      map[string]int
}

// New creates a rate limiter enforcing maxPerIP hits per IP and maxPerSubnet hits per /24 or /48 subnet.
func New(maxPerIP, maxPerSubnet int, window time.Duration) *Limiter {
	if maxPerIP <= 0 {
		maxPerIP = 1
	}
	if maxPerSubnet <= 0 {
		maxPerSubnet = maxPerIP * 3
	}
	if window <= 0 {
		window = time.Minute
	}
	return &Limiter{
		maxPerIP:     maxPerIP,
		maxPerSubnet: maxPerSubnet,
		window:       window,
		hits:         make(map[string][]time.Time),
		bannedUntil:  make(map[string]time.Time),
		strikes:      make(map[string]int),
	}
}

// SetSubnetLimit adjusts the per-subnet window quota at runtime.
func (l *Limiter) SetSubnetLimit(maxPerSubnet int) {
	if maxPerSubnet <= 0 {
		return
	}
	l.mu.Lock()
	l.maxPerSubnet = maxPerSubnet
	l.mu.Unlock()
}

// SubnetKey maps an IP (with optional port) to its masked /24 (IPv4) or /48 (IPv6) prefix key.
func SubnetKey(rawIP string) string {
	cleaned := strings.TrimSpace(rawIP)
	if host, _, err := net.SplitHostPort(cleaned); err == nil {
		cleaned = host
	}
	addr, err := netip.ParseAddr(cleaned)
	if err != nil {
		return ""
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return "subnet:" + netip.PrefixFrom(addr, 24).Masked().String()
	}
	return "subnet:" + netip.PrefixFrom(addr, 48).Masked().String()
}

// Allow returns true when key and its subnet are within rate limits and not temporarily banned.
func (l *Limiter) Allow(key string, now time.Time) bool {
	ok, _ := l.AllowWithRetryAfter(key, now)
	return ok
}

// AllowWithRetryAfter checks whether key and its subnet may proceed, returning the active backoff on denial.
func (l *Limiter) AllowWithRetryAfter(key string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	subKey := SubnetKey(key)
	for _, k := range []string{key, subKey} {
		if k == "" {
			continue
		}
		if until, ok := l.bannedUntil[k]; ok {
			if now.Before(until) {
				return false, until.Sub(now)
			}
			delete(l.bannedUntil, k)
		}
	}

	cutoff := now.Add(-l.window)
	prune := func(k string) []time.Time {
		prev := l.hits[k]
		kept := prev[:0]
		for _, ts := range prev {
			if ts.After(cutoff) {
				kept = append(kept, ts)
			}
		}
		return kept
	}

	ipKept := prune(key)
	if len(ipKept) >= l.maxPerIP {
		l.strikes[key]++
		backoff := time.Duration(1<<min(l.strikes[key], 5)) * 15 * time.Second
		l.bannedUntil[key] = now.Add(backoff)
		l.hits[key] = ipKept
		return false, backoff
	}

	var subKept []time.Time
	if subKey != "" {
		subKept = prune(subKey)
		if len(subKept) >= l.maxPerSubnet {
			l.strikes[subKey]++
			backoff := time.Duration(1<<min(l.strikes[subKey], 5)) * 15 * time.Second
			l.bannedUntil[subKey] = now.Add(backoff)
			l.hits[key] = ipKept
			l.hits[subKey] = subKept
			return false, backoff
		}
	}

	l.hits[key] = append(ipKept, now)
	if subKey != "" {
		l.hits[subKey] = append(subKept, now)
	}
	return true, 0
}

// ActiveBans returns the count of active IP or subnet temporary bans at now.
func (l *Limiter) ActiveBans(now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	count := 0
	for _, until := range l.bannedUntil {
		if now.Before(until) {
			count++
		}
	}
	return count
}
