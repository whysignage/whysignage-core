package entitlements

import "testing"

func TestEntitlementsSelfHostedUnlocksAll16Features(t *testing.T) {
	r, err := NewDefaultResolver()
	if err != nil {
		t.Fatalf("NewDefaultResolver failed: %v", err)
	}
	rules := r.ListRules()
	if len(rules) != 20 {
		t.Fatalf("expected 20 declared feature rules across 10 plugins, got %d", len(rules))
	}

	ctx := EntitlementContext{
		DeploymentMode: DeploymentSelfHosted,
		PlanTier:       TierFreeSelfHosted,
	}
	for _, rule := range rules {
		allowed, req := r.CanUse(ctx, rule.Key)
		if !allowed {
			t.Fatalf("expected self_hosted to unlock %q, got denied (required=%q)", rule.Key, req)
		}
		if req != TierFreeSelfHosted {
			t.Fatalf("expected requiredTier=%q in self_hosted for %q, got %q", TierFreeSelfHosted, rule.Key, req)
		}
	}
}

func TestEntitlementsCloudTiersAddonsAndOverrides(t *testing.T) {
	r, err := NewDefaultResolver()
	if err != nil {
		t.Fatalf("NewDefaultResolver failed: %v", err)
	}

	starterCtx := EntitlementContext{
		DeploymentMode: DeploymentCloud,
		PlanTier:       TierStarter,
	}
	cases := []struct {
		key         string
		wantAllowed bool
		wantTier    string
	}{
		{"sheets-sync:base", true, TierStarter},
		{"sheets-sync:private_oauth_and_rules", false, TierBusiness},
		{"auth-dashboard-proxy:header_token", false, TierBusiness},
		{"auth-dashboard-proxy:headless_snapshot_sso", false, TierEnterprise},
		{"room-signage:ics_standard", true, TierStarter},
		{"room-signage:qr_instant_book", false, TierBusiness},
		{"emergency-override:manual_and_webhook", true, TierStarter},
		{"emergency-override:cap_mqtt_multizone", false, TierBusiness},
		{"quick-store-remote:basic_presets", true, TierStarter},
		{"quick-store-remote:custom_cards_and_multi_pin", false, TierBusiness},
		{"social-reviews:manual_and_feed", true, TierStarter},
		{"social-reviews:auto_sync_and_moderation", false, TierBusiness},
		{"sponsor-sov:basic_tagging", false, TierBusiness},
		{"sponsor-sov:client_portal_and_pdf", false, TierEnterprise},
		{"weather-triggers:single_rule", true, TierStarter},
		{"weather-triggers:advanced_matrix", false, TierBusiness},
	}

	for _, tc := range cases {
		allowed, req := r.CanUse(starterCtx, tc.key)
		if allowed != tc.wantAllowed || req != tc.wantTier {
			t.Errorf("starter %s: got (%v, %q), want (%v, %q)", tc.key, allowed, req, tc.wantAllowed, tc.wantTier)
		}
	}

	businessCtx := EntitlementContext{
		DeploymentMode: DeploymentCloud,
		PlanTier:       TierBusiness,
		ActiveAddons:   []string{"addon_dooh_sponsor"},
	}
	if ok, _ := r.CanUse(businessCtx, "sheets-sync:private_oauth_and_rules"); !ok {
		t.Fatalf("expected business tier to unlock sheets-sync:private_oauth_and_rules")
	}
	if ok, _ := r.CanUse(businessCtx, "sponsor-sov:client_portal_and_pdf"); !ok {
		t.Fatalf("expected addon_dooh_sponsor to unlock sponsor-sov:client_portal_and_pdf on business tier")
	}
	if ok, req := r.CanUse(businessCtx, "auth-dashboard-proxy:headless_snapshot_sso"); ok || req != TierEnterprise {
		t.Fatalf("expected headless_snapshot_sso locked without enterprise or addon_auth_proxy, got (%v, %q)", ok, req)
	}

	overrideCtx := EntitlementContext{
		DeploymentMode: DeploymentCloud,
		PlanTier:       TierStarter,
		OverrideFlags: map[string]bool{
			"auth-dashboard-proxy:headless_snapshot_sso": true,
			"sheets-sync:base":                           false,
		},
	}
	if ok, req := r.CanUse(overrideCtx, "auth-dashboard-proxy:headless_snapshot_sso"); !ok || req != "override" {
		t.Fatalf("expected OverrideFlags=true to force-unlock feature, got (%v, %q)", ok, req)
	}
	if ok, _ := r.CanUse(overrideCtx, "sheets-sync:base"); ok {
		t.Fatalf("expected OverrideFlags=false to deny feature")
	}
}
