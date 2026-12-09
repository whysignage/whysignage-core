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

func TestRemoteWorkspaceStorageFileQuotasAndEntitlements(t *testing.T) {
	secret := strings.Repeat("e", 32)
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Query().Get("workspace_id") {
		case "ws-starter":
			fmt.Fprint(w, `{"branding":{"brand_name":"WhySignage","primary_color":"#6366f1"},"screens":2,"billing_active":true,"plan":"starter","plan_tier":"starter","storage_bytes":6000000000,"max_file_bytes":150000000}`)
		case "ws-business":
			fmt.Fprint(w, `{"branding":{"brand_name":"WhySignage","primary_color":"#6366f1"},"screens":5,"billing_active":true,"plan":"business","plan_tier":"business","storage_bytes":150000000000,"max_file_bytes":500000000,"active_addons":["addon_dooh_sponsor"]}`)
		case "ws-agency":
			fmt.Fprint(w, `{"branding":{"brand_name":"Studio","primary_color":"#224488"},"screens":50,"billing_active":true,"plan":"agency","plan_tier":"enterprise","storage_bytes":500000000000,"max_file_bytes":2000000000}`)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer service.Close()

	policy, err := NewRemoteWorkspacePolicy(service.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// Storage & file size quota enforcement
	if err := policy.CheckQuota(ctx, "ws-starter", "storage_bytes", 5_900_000_000); err != nil {
		t.Fatalf("storage within quota rejected: %v", err)
	}
	if err := policy.CheckQuota(ctx, "ws-starter", "storage_bytes", 6_000_000_001); err == nil {
		t.Fatal("storage above quota accepted")
	}
	if err := policy.CheckQuota(ctx, "ws-starter", "max_file_bytes", 150_000_000); err != nil {
		t.Fatalf("file at max size rejected: %v", err)
	}
	if err := policy.CheckQuota(ctx, "ws-starter", "max_file_bytes", 150_000_001); err == nil {
		t.Fatal("file above max size accepted")
	}

	// Entitlement tier resolution
	stEnt, ok, err := policy.ResolveEntitlements(ctx, "ws-starter")
	if err != nil || !ok || stEnt.DeploymentMode != "cloud" || stEnt.PlanTier != "starter" {
		t.Fatalf("unexpected starter entitlements: %+v ok=%v err=%v", stEnt, ok, err)
	}
	busEnt, ok, err := policy.ResolveEntitlements(ctx, "ws-business")
	if err != nil || !ok || busEnt.PlanTier != "business" || len(busEnt.ActiveAddons) != 1 || busEnt.ActiveAddons[0] != "addon_dooh_sponsor" {
		t.Fatalf("unexpected business entitlements: %+v ok=%v err=%v", busEnt, ok, err)
	}
	agEnt, ok, err := policy.ResolveEntitlements(ctx, "ws-agency")
	if err != nil || !ok || agEnt.PlanTier != "enterprise" {
		t.Fatalf("unexpected agency entitlements: %+v ok=%v err=%v", agEnt, ok, err)
	}

	// Fail closed to cloud/starter when WHYSIGNAGE_DEPLOYMENT_MODE=cloud and policy service errors
	t.Setenv("WHYSIGNAGE_DEPLOYMENT_MODE", "cloud")
	failEnt, ok, err := policy.ResolveEntitlements(ctx, "ws-down")
	if err == nil || !ok || failEnt.DeploymentMode != "cloud" || failEnt.PlanTier != "starter" {
		t.Fatalf("expected fail-closed cloud starter on error, got %+v ok=%v err=%v", failEnt, ok, err)
	}
}
