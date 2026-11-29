package hub

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRelayHubIPAndSubnetRateLimitBackoff(t *testing.T) {
	t.Setenv("TRUST_PROXY_HEADERS", "true")
	relayHub := NewHub(5, 2, nil)
	relayHub.SetSubnetRateLimit(3)
	srv := httptest.NewServer(relayHub.Handler())
	defer srv.Close()

	sendClientAttempt := func(xff string) *http.Response {
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/ws/client?server_id=srv-nonexistent", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Forwarded-For", xff)
		// Not a WS upgrade; allowIPWithRetryAfter runs BEFORE upgrader.Upgrade!
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// 2 allowed hits from .10 -> 3rd triggers IP ban (HTTP 429 + Retry-After)
	for i := 0; i < 2; i++ {
		r := sendClientAttempt("198.51.100.10")
		_ = r.Body.Close()
		if r.StatusCode == http.StatusTooManyRequests {
			t.Fatalf("unexpected 429 on attempt %d", i)
		}
	}
	r3 := sendClientAttempt("198.51.100.10")
	_ = r3.Body.Close()
	if r3.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 3rd attempt from same IP, got %d", r3.StatusCode)
	}
	if r3.Header.Get("Retry-After") == "" {
		t.Fatal("expected non-empty Retry-After header on 429 response")
	}

	// 1 more allowed hit in 198.51.100.0/24 (.11 hits subnet count=3) -> .12 hits subnet cap -> 429
	r4 := sendClientAttempt("198.51.100.11")
	_ = r4.Body.Close()
	if r4.StatusCode == http.StatusTooManyRequests {
		t.Fatalf("expected .11 within subnet cap 3, got 429")
	}
	r5 := sendClientAttempt("198.51.100.12")
	_ = r5.Body.Close()
	if r5.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on /24 subnet cap reached (.12), got %d", r5.StatusCode)
	}

	statsResp, err := http.Get(srv.URL + "/api/v1/relay/stats")
	if err != nil {
		t.Fatal(err)
	}
	defer statsResp.Body.Close()
	var stats map[string]any
	if err := json.NewDecoder(statsResp.Body).Decode(&stats); err != nil {
		t.Fatal(err)
	}
	if bans, _ := stats["active_bans"].(float64); bans < 2 {
		t.Fatalf("expected >= 2 active bans in stats, got %+v", stats)
	}
}

func TestRelayHubIgnoresUntrustedXForwardedFor(t *testing.T) {
	relayHub := NewHub(5, 2, nil)
	srv := httptest.NewServer(relayHub.Handler())
	defer srv.Close()

	for i := 0; i < 3; i++ {
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/ws/client?server_id=srv-nonexistent", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Forwarded-For", "203.0.113."+string(rune('1'+i)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if i < 2 && resp.StatusCode == http.StatusTooManyRequests {
			t.Fatalf("unexpected 429 on attempt %d", i)
		}
		if i == 2 && resp.StatusCode != http.StatusTooManyRequests {
			t.Fatalf("expected spoofed X-Forwarded-For to be ignored when TRUST_PROXY_HEADERS is unset, got %d", resp.StatusCode)
		}
	}
}
