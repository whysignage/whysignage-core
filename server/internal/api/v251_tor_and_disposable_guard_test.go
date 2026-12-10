// SPDX-License-Identifier: AGPL-3.0-or-later

package api_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/hooks"
	"github.com/whysignage/whysignage-core/pkg/netguard"
)

func TestV251CloudModeBlocksAllFunctionsFromTorAndDisposableSignups(t *testing.T) {
	t.Setenv("WHYSIGNAGE_DEPLOYMENT_MODE", "cloud")
	t.Setenv("TRUST_PROXY_HEADERS", "true")

	smtpHost, smtpPort, _ := startV250MockSMTP(t)
	t.Setenv("SMTP_HOST", smtpHost)
	t.Setenv("SMTP_PORT", smtpPort)
	t.Setenv("SMTP_FROM", "noreply@whysignage.test")

	secret := strings.Repeat("t", 32)
	policySrv, state := newTestRemotePolicyServer(t, secret)
	policy, err := hooks.NewRemoteWorkspacePolicy(policySrv.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	srv, _, _ := newTestServerInstance(t)
	srv.SetBrandingProvider(policy)
	srv.SetTenantResolver(policy)
	srv.SetTorGuard(netguard.NewTorGuard(netguard.TorGuardConfig{
		ExtraEntries: "198.51.100.250, 2001:db8:cafe::1/128",
		TrustProxy:   true,
	}))
	srv.SetDisposableEmailGuard(netguard.NewDisposableEmailGuard(netguard.DisposableGuardConfig{
		MXLookup: func(_ context.Context, domain string) ([]*net.MX, error) {
			if domain == "zeroday-temp.xyz" {
				return []*net.MX{{Host: "mx.mail.tm.", Pref: 10}}, nil
			}
			return []*net.MX{{Host: "aspmx.l.google.com.", Pref: 10}}, nil
		},
	}))
	h := srv.Handler()

	// 1. Provision a legitimate workspace over loopback (not Tor, not disposable).
	provOK := doJSON(t, h, http.MethodPost, "/internal/workspace-provision", secret, map[string]string{
		"email":          "owner@real-agency.it",
		"name":           "Agency Admin",
		"workspace_name": "Real Agency",
		"password":       "StrongPass123!",
		"locale":         "it",
	})
	if provOK.Code != http.StatusCreated {
		t.Fatalf("expected 201 for legitimate email provision, got %d %s", provOK.Code, provOK.Body.String())
	}
	var provOut struct {
		WorkspaceID string `json:"workspace_id"`
		Token       string `json:"token"`
	}
	_ = json.Unmarshal(provOK.Body.Bytes(), &provOut)

	state.mu.Lock()
	state.active[provOut.WorkspaceID] = true
	state.screens[provOut.WorkspaceID] = 50
	state.planTier[provOut.WorkspaceID] = "enterprise"
	state.brands[provOut.WorkspaceID] = hooks.BrandingInfo{
		BrandName: "Real Agency Signage",
		Domain:    "portal.real-agency.it",
	}
	state.mu.Unlock()

	// Enable tenant user registration so we can test disposable-email rejection on /api/v1/auth/register/request.
	if polRes := doJSON(t, h, http.MethodPut, "/api/v1/workspace/auth-policy", provOut.Token, map[string]any{
		"allow_user_registration":   true,
		"registration_default_role": "viewer",
	}); polRes.Code != http.StatusOK {
		t.Fatalf("failed enabling tenant registration: %d %s", polRes.Code, polRes.Body.String())
	}

	// 2. EVERY function in Cloud mode must reject Tor with 403 Forbidden (even with spoofed leftmost XFF & fake CF-IPCountry: IT)!
	torPaths := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/", ""},
		{http.MethodGet, "/api/v1/auth/status", ""},
		{http.MethodPost, "/api/v1/auth/login", `{"email":"owner@real-agency.it","password":"StrongPass123!"}`},
		{http.MethodPost, "/api/v1/auth/password-reset/request", `{"email":"owner@real-agency.it"}`},
		{http.MethodPost, "/api/v1/auth/register/request", `{"email":"new@real-agency.it","name":"Mario"}`},
		{http.MethodPost, "/api/v1/pair/request", `{}`},
		{http.MethodGet, "/api/v1/devices", ""},
		{http.MethodGet, "/api/v1/ws/device", ""},
		{http.MethodGet, "/api/v1/capabilities", ""},
	}
	for _, tc := range torPaths {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.RemoteAddr = "127.0.0.1:45555"
		// Spoofed leftmost 8.8.8.8 + fake Cloudflare hop, real Caddy-appended Tor exit at right end:
		req.Header.Set("X-Forwarded-For", "8.8.8.8, 172.64.10.5, 198.51.100.250")
		req.Header.Set("CF-Connecting-IP", "8.8.8.8")
		req.Header.Set("CF-IPCountry", "IT")
		req.Header.Set("Authorization", "Bearer "+provOut.Token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("Tor IPv4 not blocked on %s %s: got %d %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// IPv6 Tor exit & Cloudflare CF-IPCountry: T1 must also be blocked with 403!
	for _, testCase := range []struct {
		name string
		xff  string
		cf   string
	}{
		{"ipv6_tor", "2001:db8:cafe::1", ""},
		{"cf_t1", "203.0.113.55, 172.64.10.5", "T1"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/status", nil)
		req.RemoteAddr = "127.0.0.1:45556"
		req.Header.Set("X-Forwarded-For", testCase.xff)
		if testCase.cf != "" {
			req.Header.Set("CF-IPCountry", testCase.cf)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s not blocked: got %d %s", testCase.name, rec.Code, rec.Body.String())
		}
	}

	// 3. Disposable emails (exact, subdomain, zero-day MX -> mail.tm) must be rejected on BOTH
	//    internal workspace provisioning AND tenant self-registration!
	for _, badEmail := range []string{
		"throwaway@mailinator.com",
		"sub@deep.yopmail.com",
		"zeroday@zeroday-temp.xyz",
	} {
		provBad := doJSON(t, h, http.MethodPost, "/internal/workspace-provision", secret, map[string]string{
			"email":          badEmail,
			"name":           "Tmp User",
			"workspace_name": "Tmp WS",
			"password":       "StrongPass123!",
			"locale":         "it",
		})
		if provBad.Code != http.StatusUnprocessableEntity || !strings.Contains(provBad.Body.String(), `"disposable_email_not_allowed"`) {
			t.Errorf("provision did not reject disposable email %s: %d %s", badEmail, provBad.Code, provBad.Body.String())
		}

		sig := signDomainHeader(secret, "portal.real-agency.it", provOut.WorkspaceID)
		body, _ := json.Marshal(map[string]string{
			"email":  badEmail,
			"name":   "Tmp User",
			"locale": "it",
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register/request", strings.NewReader(string(body)))
		req.Host = "portal.real-agency.it"
		req.RemoteAddr = "127.0.0.1:45557"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", "203.0.113.10")
		req.Header.Set("X-WhySignage-Domain-Workspace", provOut.WorkspaceID)
		req.Header.Set("X-WhySignage-Domain-Signature", sig)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"disposable_email_not_allowed"`) {
			t.Errorf("tenant register did not reject disposable email %s: %d %s", badEmail, rec.Code, rec.Body.String())
		}
	}
}
