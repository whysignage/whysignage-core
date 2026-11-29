package pairing

import (
	"testing"
	"time"
)

func TestRateLimiterIPAndSubnetBackoff(t *testing.T) {
	base := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	lim := NewRateLimiterWithSubnet(2, 4, time.Minute)

	// Per-IP cap triggers exponential temporary ban (1st strike: 30s)
	if ok, _ := lim.AllowWithRetryAfter("203.0.113.10", base); !ok {
		t.Fatal("1st IP request should be allowed")
	}
	if ok, _ := lim.AllowWithRetryAfter("203.0.113.10", base.Add(time.Second)); !ok {
		t.Fatal("2nd IP request should be allowed")
	}
	if ok, retry := lim.AllowWithRetryAfter("203.0.113.10", base.Add(2*time.Second)); ok || retry != 30*time.Second {
		t.Fatalf("expected 3rd IP request denied with 30s backoff, got ok=%v retry=%v", ok, retry)
	}
	if bans := lim.ActiveBans(base.Add(5 * time.Second)); bans != 1 {
		t.Fatalf("expected 1 active ban, got %d", bans)
	}

	// Distinct IPs inside same /24 trigger subnet quota (max 4 per /24 -> 1st, 2nd consumed 2 subnet slots above)
	if ok, _ := lim.AllowWithRetryAfter("203.0.113.11", base.Add(3*time.Second)); !ok {
		t.Fatal("3rd subnet request should be allowed")
	}
	if ok, _ := lim.AllowWithRetryAfter("203.0.113.12", base.Add(4*time.Second)); !ok {
		t.Fatal("4th subnet request should be allowed")
	}
	if ok, retry := lim.AllowWithRetryAfter("203.0.113.13", base.Add(5*time.Second)); ok || retry != 30*time.Second {
		t.Fatalf("expected /24 subnet cap reached for .13, got ok=%v retry=%v", ok, retry)
	}

	// IPv6 /48 subnet blocking across distinct /128 addresses
	for idx, ip := range []string{"2001:db8:abcd::1", "2001:db8:abcd::2", "2001:db8:abcd::3", "2001:db8:abcd::4"} {
		if ok, _ := lim.AllowWithRetryAfter(ip, base.Add(time.Duration(idx+10)*time.Second)); !ok {
			t.Fatalf("IPv6 request %d (%s) should be allowed", idx, ip)
		}
	}
	if ok, retry := lim.AllowWithRetryAfter("2001:db8:abcd::5", base.Add(15*time.Second)); ok || retry != 30*time.Second {
		t.Fatalf("expected /48 IPv6 subnet cap reached, got ok=%v retry=%v", ok, retry)
	}
}
