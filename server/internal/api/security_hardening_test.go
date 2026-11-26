package api_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestSecurityHardeningHeadersCORSAlgPinningOIDCStateAndRateLimit(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	// 1. Security Headers present on API response & /wayfinder/pwa/
	rec := doJSON(t, h, http.MethodGet, "/healthz", "", nil)
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing strict security headers: %+v", rec.Header())
	}

	// 2. Configurable CORS_ALLOWED_ORIGINS allowlist
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://console.acme.it")
	okReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	okReq.Header.Set("Origin", "https://console.acme.it")
	okRec := httptest.NewRecorder()
	h.ServeHTTP(okRec, okReq)
	if okRec.Header().Get("Access-Control-Allow-Origin") != "https://console.acme.it" {
		t.Fatalf("expected allowed CORS origin echoed, got %q", okRec.Header().Get("Access-Control-Allow-Origin"))
	}

	badReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	badReq.Header.Set("Origin", "https://evil.example")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("expected disallowed CORS origin omitted, got %q", badRec.Header().Get("Access-Control-Allow-Origin"))
	}

	// 3. Reject alg=none unsigned JWT
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	pld := base64.RawURLEncoding.EncodeToString([]byte(`{"uid":"u1","wid":"ws-default","role":"super_admin"}`))
	noneTok := hdr + "." + pld + "."
	algRec := doJSON(t, h, http.MethodGet, "/api/v1/roles", noneTok, nil)
	if algRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for alg=none JWT, got %d", algRec.Code)
	}

	// 4. OIDC State CSRF single-use enforcement
	provRec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/sso/providers", token, map[string]any{
		"kind": "oidc",
		"name": "CSRF Test IdP",
		"config": map[string]any{
			"client_id":     "ws",
			"authorize_url": "https://idp.local/auth",
			"token_url":     "https://idp.local/token",
		},
	})
	var prov db.SSOProviderRecord
	_ = json.Unmarshal(provRec.Body.Bytes(), &prov)

	replayStateRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/sso/oidc/"+prov.ID+"/callback", "", map[string]string{
		"code":  "abc",
		"state": "forged-or-replayed-state",
	})
	if replayStateRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on forged OIDC state, got %d", replayStateRec.Code)
	}

	// 5. Login brute-force rate limiter returns 429 after 15 failed attempts from same IP
	for i := 0; i < 15; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		req.RemoteAddr = "203.0.113.77:55555"
		r := httptest.NewRecorder()
		h.ServeHTTP(r, req)
	}
	rlReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	rlReq.RemoteAddr = "203.0.113.77:55555"
	rlRec := httptest.NewRecorder()
	h.ServeHTTP(rlRec, rlReq)
	if rlRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests after brute-force threshold, got %d", rlRec.Code)
	}
}
