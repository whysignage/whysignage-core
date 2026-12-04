// SPDX-License-Identifier: AGPL-3.0-or-later

package hooks

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRemoteWorkspaceBrandingAndDeviceCapacity(t *testing.T) {
	secret := strings.Repeat("d", 32)
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Query().Get("workspace_id") {
		case "ws-agency":
			fmt.Fprint(w, `{"branding":{"brand_name":"Studio","primary_color":"#224488","hide_powered_by":true},"screens":2,"billing_active":true}`)
		case "ws-expired":
			fmt.Fprint(w, `{"branding":{"brand_name":"WhySignage","primary_color":"#6366f1"},"screens":0,"billing_active":false}`)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer service.Close()
	policy, err := NewRemoteWorkspacePolicy(service.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	branding, err := policy.ResolveBranding(ctx, "ws-agency", "unrelated.example")
	if err != nil || branding.BrandName != "Studio" || branding.WorkspaceID != "ws-agency" || !branding.HidePoweredBy {
		t.Fatalf("incorrect branding: %+v %v", branding, err)
	}
	if err := policy.CheckBillingActive(ctx, "ws-agency"); err != nil {
		t.Fatalf("active billing rejected: %v", err)
	}
	if err := policy.CheckBillingActive(ctx, "ws-expired"); err == nil {
		t.Fatal("expired billing allowed")
	}
	if err := policy.CheckBillingActive(ctx, "ws-unavailable"); err == nil {
		t.Fatal("unavailable policy allowed billing write")
	}
	if err := policy.CheckQuota(ctx, "ws-agency", "devices", 1); err != nil {
		t.Fatalf("included screen refused: %v", err)
	}
	if err := policy.CheckQuota(ctx, "ws-agency", "devices", 2); err == nil {
		t.Fatal("screen above quota approved")
	}
	if err := policy.CheckQuota(ctx, "ws-unavailable", "devices", 0); err == nil {
		t.Fatal("screen approved without authorization")
	}
	if err := policy.CheckQuota(ctx, "ws-unavailable", "storage_bytes", 0); err != nil {
		t.Fatalf("device policy affected existing storage: %v", err)
	}
	branding, err = policy.ResolveBranding(ctx, "ws-unavailable", "unrelated.example")
	if err != nil || branding.BrandName != "WhySignage" {
		t.Fatalf("default branding unavailable: %+v %v", branding, err)
	}

	if !policy.VerifyServiceSecret(secret) || policy.VerifyServiceSecret(secret+"x") {
		t.Fatal("service secret verification failed")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("signage.acme.test|ws-agency"))
	sig := hex.EncodeToString(mac.Sum(nil))
	if !policy.VerifyDomainHeader("SIGNAGE.ACME.TEST:443", "ws-agency", sig) {
		t.Fatal("valid domain header signature rejected")
	}
	if policy.VerifyDomainHeader("other.acme.test", "ws-agency", sig) {
		t.Fatal("wrong host accepted")
	}
	if policy.VerifyDomainHeader("signage.acme.test", "ws-agency", "deadbeef") {
		t.Fatal("tampered signature accepted")
	}
}
