package entitlements

import "testing"

func TestEntitlementsSelfHostedUnlocksAll16Features(t *testing.T) {
	r, err := NewDefaultResolver()
	if err != nil {
		t.Fatalf("NewDefaultResolver failed: %v", err)
	}
	rules := r.ListRules()
	if len(rules) != 40 {
		t.Fatalf("expected 40 declared feature rules across 19 plugins, got %d", len(rules))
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

	// Block-2 cloud tier & add-on verification
	block2Starter := []struct {
		key         string
		wantAllowed bool
		wantTier    string
	}{
		{"eco-power-cec:schedule_and_dimming", true, TierStarter},
		{"eco-power-cec:esg_carbon_report", false, TierBusiness},
		{"internal-comms-bridge:webhook_single_channel", false, TierBusiness},
		{"internal-comms-bridge:moderation_and_sharepoint", false, TierEnterprise},
		{"auto-localizer:static_rotation", false, TierBusiness},
		{"auto-localizer:qr_interactive_and_glossary", false, TierEnterprise},
		{"transit-departures:gtfs_standard", true, TierStarter},
		{"transit-departures:multi_stop_and_alerts", false, TierBusiness},
		{"smart-web-clipper:basic_snapshot", true, TierStarter},
		{"smart-web-clipper:css_crop_and_scripts", false, TierBusiness},
		{"scan-and-check:offline_catalog", false, TierBusiness},
		{"scan-and-check:erp_webhook_and_analytics", false, TierEnterprise},
		{"programmatic-dooh:vast_tag", false, TierEnterprise},
		{"smart-hours-duty:weekly_and_holidays", true, TierStarter},
		{"smart-hours-duty:duty_roster_sync", false, TierBusiness},
	}
	for _, tc := range block2Starter {
		allowed, req := r.CanUse(starterCtx, tc.key)
		if allowed != tc.wantAllowed || req != tc.wantTier {
			t.Errorf("block2 starter %s: got (%v, %q), want (%v, %q)", tc.key, allowed, req, tc.wantAllowed, tc.wantTier)
		}
	}

	addonCtx := EntitlementContext{
		DeploymentMode: DeploymentCloud,
		PlanTier:       TierBusiness,
		ActiveAddons:   []string{"addon_auto_localizer", "addon_scan_and_check", "addon_programmatic_dooh"},
	}
	for _, k := range []string{
		"auto-localizer:qr_interactive_and_glossary",
		"scan-and-check:erp_webhook_and_analytics",
		"programmatic-dooh:vast_tag",
	} {
		if ok, _ := r.CanUse(addonCtx, k); !ok {
			t.Fatalf("expected active addon to unlock %s on business plan", k)
		}
	}

	// v2.54 Zero-Trust AI Agents entitlements verification
	aiStarterCases := []struct {
		key         string
		wantAllowed bool
		wantTier    string
	}{
		{"ai-agents:mcp_read_and_draft", true, TierStarter},
		{"ai-agents:cli_and_openapi", true, TierStarter},
		{"ai-agents:oauth_blast_radius_granular", false, TierBusiness},
		{"ai-agents:visual_dry_run_hitl_notifications", false, TierBusiness},
		{"ai-agents:a2a_killswitch_and_audit_10y", false, TierEnterprise},
	}
	for _, tc := range aiStarterCases {
		allowed, req := r.CanUse(starterCtx, tc.key)
		if allowed != tc.wantAllowed || req != tc.wantTier {
			t.Errorf("ai-agents starter %s: got (%v, %q), want (%v, %q)", tc.key, allowed, req, tc.wantAllowed, tc.wantTier)
		}
	}
	if ok, _ := r.CanUse(businessCtx, "ai-agents:oauth_blast_radius_granular"); !ok {
		t.Fatalf("expected business tier to unlock ai-agents:oauth_blast_radius_granular")
	}
	if ok, _ := r.CanUse(businessCtx, "ai-agents:visual_dry_run_hitl_notifications"); !ok {
		t.Fatalf("expected business tier to unlock ai-agents:visual_dry_run_hitl_notifications")
	}
	if ok, req := r.CanUse(businessCtx, "ai-agents:a2a_killswitch_and_audit_10y"); ok || req != TierEnterprise {
		t.Fatalf("expected ai-agents:a2a_killswitch_and_audit_10y locked on business without addon, got (%v, %q)", ok, req)
	}
	entCtx := EntitlementContext{
		DeploymentMode: DeploymentCloud,
		PlanTier:       TierEnterprise,
	}
	if ok, _ := r.CanUse(entCtx, "ai-agents:a2a_killswitch_and_audit_10y"); !ok {
		t.Fatalf("expected enterprise tier to unlock ai-agents:a2a_killswitch_and_audit_10y")
	}
	aiAddonCtx := EntitlementContext{
		DeploymentMode: DeploymentCloud,
		PlanTier:       TierBusiness,
		ActiveAddons:   []string{"addon_ai_governance"},
	}
	if ok, _ := r.CanUse(aiAddonCtx, "ai-agents:a2a_killswitch_and_audit_10y"); !ok {
		t.Fatalf("expected addon_ai_governance to unlock ai-agents:a2a_killswitch_and_audit_10y")
	}
}
