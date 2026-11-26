package pairing

import (
	"sync"
	"time"
)

// RateLimiter implements a sliding-window IP rate limiter with temporary exponential ban backoff.
type RateLimiter struct {
	mu           sync.Mutex
	maxPerWindow int
	window       time.Duration
	hits         map[string][]time.Time
	bannedUntil  map[string]time.Time
	strikes      map[string]int
}

// NewRateLimiter creates an IP rate limiter allowing maxPerWindow requests per window.
func NewRateLimiter(maxPerWindow int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		maxPerWindow: maxPerWindow,
		window:       window,
		hits:         make(map[string][]time.Time),
		bannedUntil:  make(map[string]time.Time),
		strikes:      make(map[string]int),
	}
}

// Allow checks whether key (IP/subnet) may proceed.
func (l *RateLimiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if until, ok := l.bannedUntil[key]; ok {
		if now.Before(until) {
			return false
		}
		delete(l.bannedUntil, key)
	}

	cutoff := now.Add(-l.window)
	prev := l.hits[key]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}

	if len(kept) >= l.maxPerWindow {
		l.strikes[key]++
		backoff := time.Duration(1<<min(l.strikes[key], 5)) * 15 * time.Second
		l.bannedUntil[key] = now.Add(backoff)
		l.hits[key] = kept
		return false
	}

	kept = append(kept, now)
	l.hits[key] = kept
	return true
}
