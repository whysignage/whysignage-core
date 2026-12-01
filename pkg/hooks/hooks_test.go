// SPDX-License-Identifier: AGPL-3.0-or-later

package hooks

import (
	"context"
	"testing"
)

func TestCommunityDefaults(t *testing.T) {
	ctx := context.Background()

	var auth AuthProvider = CommunityAuthProvider{}
	provs, err := auth.ListPublicProviders(ctx, "ws-default")
	if err != nil || len(provs) != 0 {
		t.Fatalf("expected empty public SSO providers in community, got %+v err=%v", provs, err)
	}

	var tenant TenantResolver = CommunityTenantResolver{}
	if err := tenant.CheckBillingActive(ctx, "ws-default"); err != nil {
		t.Fatalf("expected active billing in community: %v", err)
	}
	if err := tenant.CheckQuota(ctx, "ws-default", "devices", 9999); err != nil {
		t.Fatalf("expected unlimited devices in community: %v", err)
	}

	var branding BrandingProvider = CommunityBrandingProvider{}
	b, err := branding.ResolveBranding(ctx, "ws-default", "localhost")
	if err != nil || b.BrandName != "WhySignage" || b.HidePoweredBy {
		t.Fatalf("unexpected community branding: %+v err=%v", b, err)
	}

	var relay RelayTierValidator = CommunityRelayTierValidator{}
	if tier, capMbps := relay.ResolveTier("claims", "sig", 0); tier != "self_hosted" || capMbps != 0 {
		t.Fatalf("expected self_hosted/0, got %s/%d", tier, capMbps)
	}
	if tier, capMbps := relay.ResolveTier("claims", "sig", 10); tier != "community" || capMbps != 10 {
		t.Fatalf("expected community/10, got %s/%d", tier, capMbps)
	}

	var plugins PluginLoader = CommunityPluginLoader{}
	if err := plugins.AuthorizePlugin(ctx, "ws-default", "com.whysignage.grafana"); err != nil {
		t.Fatalf("expected community plugin allowed: %v", err)
	}
}
