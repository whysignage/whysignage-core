package db

import (
	"context"
	"testing"
)

func TestV238OperationalSuiteRepositoryLifecycle(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer d.Close()

	repo := NewRepository(d)
	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("workspace: %v", err)
	}

	// Entitlements upsert & read
	ent := &WorkspaceEntitlementRecord{
		WorkspaceID:    ws.ID,
		DeploymentMode: "cloud",
		PlanTier:       "business",
		ActiveAddons:   []string{"addon_dooh_sponsor"},
		OverrideFlags:  map[string]bool{"auth-dashboard-proxy:headless_snapshot_sso": true},
	}
	if err := repo.UpsertWorkspaceEntitlements(ctx, ent); err != nil {
		t.Fatalf("UpsertWorkspaceEntitlements: %v", err)
	}
	gotEnt, err := repo.GetWorkspaceEntitlements(ctx, ws.ID)
	if err != nil || gotEnt == nil || gotEnt.PlanTier != "business" || !gotEnt.OverrideFlags["auth-dashboard-proxy:headless_snapshot_sso"] {
		t.Fatalf("unexpected entitlements record: %+v err=%v", gotEnt, err)
	}

	// 1. sheets-sync
	sheet := &OpsSheetsFeed{
		WorkspaceID:    ws.ID,
		Name:           "Retail Price List",
		Slug:           "retail-prices",
		SourceURL:      "https://example.com/list.csv",
		HideOutOfStock: true,
		CachedRows:     []map[string]any{{"title": "Espresso", "price": "1.50"}},
	}
	if err := repo.CreateOpsSheetsFeed(ctx, sheet); err != nil {
		t.Fatalf("CreateOpsSheetsFeed: %v", err)
	}
	sheetsList, err := repo.ListOpsSheetsFeeds(ctx, ws.ID)
	if err != nil || len(sheetsList) != 1 || len(sheetsList[0].CachedRows) != 1 {
		t.Fatalf("unexpected sheets list: %+v err=%v", sheetsList, err)
	}

	// 2. auth-dashboard-proxy
	proxy := &OpsAuthProxy{
		WorkspaceID: ws.ID,
		Name:        "Grafana Ops",
		Slug:        "grafana-ops",
		TargetURL:   "https://grafana.example.com/d/ops",
		AuthType:    "bearer",
		SecretEnc:   "enc-token",
	}
	if err := repo.CreateOpsAuthProxy(ctx, proxy); err != nil {
		t.Fatalf("CreateOpsAuthProxy: %v", err)
	}
	if gotP, err := repo.GetOpsAuthProxyBySlug(ctx, proxy.Slug); err != nil || gotP == nil || !gotP.HasSecret {
		t.Fatalf("unexpected proxy: %+v err=%v", gotP, err)
	}

	// 3. room-signage
	room := &OpsMeetingRoom{
		WorkspaceID:   ws.ID,
		Name:          "Sala Marconi",
		Slug:          "sala-marconi",
		QRInstantBook: true,
	}
	if err := repo.CreateOpsMeetingRoom(ctx, room); err != nil {
		t.Fatalf("CreateOpsMeetingRoom: %v", err)
	}
	if err := repo.CreateOpsRoomBooking(ctx, &OpsRoomBooking{
		WorkspaceID: ws.ID,
		RoomID:      room.ID,
		Title:       "Quick Sync",
		StartUTC:    "2026-12-07T10:00:00Z",
		EndUTC:      "2026-12-07T10:30:00Z",
		DurationMin: 30,
	}); err != nil {
		t.Fatalf("CreateOpsRoomBooking: %v", err)
	}

	// 4. emergency-override
	preset := &OpsEmergencyPreset{
		WorkspaceID: ws.ID,
		Name:        "Evacuazione",
		Headline:    "EVACUATE NOW",
		MuteRadio:   true,
	}
	if err := repo.CreateOpsEmergencyPreset(ctx, preset); err != nil {
		t.Fatalf("CreateOpsEmergencyPreset: %v", err)
	}
	if err := repo.CreateOpsEmergencyLog(ctx, &OpsEmergencyLog{
		WorkspaceID:   ws.ID,
		PresetID:      preset.ID,
		TriggerSource: "manual",
		Headline:      preset.Headline,
		MuteRadio:     true,
	}); err != nil {
		t.Fatalf("CreateOpsEmergencyLog: %v", err)
	}

	// 5. quick-store-remote
	remote := &OpsStoreRemote{
		WorkspaceID: ws.ID,
		Name:        "Vetrina Principale",
		Presets:     []OpsRemotePresetCard{{ID: "brb", Label: "Torno subito", Message: "Torno tra 15 minuti", DurationMin: 15}},
	}
	if err := repo.CreateOpsStoreRemote(ctx, remote); err != nil {
		t.Fatalf("CreateOpsStoreRemote: %v", err)
	}
	if err := repo.CreateOpsRemotePin(ctx, &OpsRemotePin{
		WorkspaceID: ws.ID,
		RemoteID:    remote.ID,
		Label:       "Store Manager",
		PinHash:     "hashed-pin",
		Enabled:     true,
	}); err != nil {
		t.Fatalf("CreateOpsRemotePin: %v", err)
	}

	// 6. social-reviews
	revSrc := &OpsReviewSource{
		WorkspaceID:  ws.ID,
		Name:         "Google Reviews",
		Slug:         "google-reviews",
		MinStars:     4,
		ReviewCTAURL: "https://g.page/r/example/review",
	}
	if err := repo.CreateOpsReviewSource(ctx, revSrc); err != nil {
		t.Fatalf("CreateOpsReviewSource: %v", err)
	}
	if err := repo.UpsertOpsReview(ctx, &OpsReview{
		WorkspaceID: ws.ID,
		SourceID:    revSrc.ID,
		ExternalID:  "rev-1",
		AuthorName:  "Elena R.",
		Rating:      5,
		Comment:     "Servizio eccellente!",
	}); err != nil {
		t.Fatalf("UpsertOpsReview: %v", err)
	}

	// 7. sponsor-sov + PoP aggregation
	camp := &OpsSponsorCampaign{
		WorkspaceID:            ws.ID,
		Name:                   "Coffee Break Q4",
		SponsorName:            "Torrefazione Alpine",
		CampaignTag:            "alpine-coffee",
		GuaranteedPlaysPerHour: 4,
		Enabled:                true,
	}
	if err := repo.CreateOpsSponsorCampaign(ctx, camp); err != nil {
		t.Fatalf("CreateOpsSponsorCampaign: %v", err)
	}
	_, _ = d.Exec(ctx, `INSERT INTO devices (id, workspace_id, name, hardware_fingerprint, pairing_status, last_seen_at) VALUES ('dev-pop-1', ?, 'Screen 1', 'fp-1', 'approved', '')`, ws.ID)
	_, _ = d.Exec(ctx, `INSERT INTO proof_of_play (id, workspace_id, device_id, zone_id, media_id, filename, started_at_utc, ended_at_utc, played_ms, strategy_used, created_at)
		VALUES ('pop-1', ?, 'dev-pop-1', 'main', 'med-1', 'spot-alpine-coffee.mp4', '2026-12-07T10:05:00Z', '2026-12-07T10:05:15Z', 15000, 'alpine-coffee', '2026-12-07T10:05:15Z')`, ws.ID)
	stats, err := repo.AggregateSponsorProofOfPlay(ctx, *camp)
	if err != nil || stats.TotalPlays != 1 || stats.ActiveScreens != 1 {
		t.Fatalf("unexpected PoP stats: %+v err=%v", stats, err)
	}

	// 8. weather-triggers
	wt := &OpsWeatherTrigger{
		WorkspaceID:        ws.ID,
		Name:               "Hot Drinks",
		ActivateConditions: []OpsWeatherCondition{{Metric: "temp_c", Operator: "gte", Value: 28}},
		HysteresisHoldMin:  30,
		Enabled:            true,
	}
	if err := repo.CreateOpsWeatherTrigger(ctx, wt); err != nil {
		t.Fatalf("CreateOpsWeatherTrigger: %v", err)
	}
	if err := repo.CreateOpsWeatherTriggerLog(ctx, &OpsWeatherTriggerLog{
		WorkspaceID: ws.ID,
		TriggerID:   wt.ID,
		Event:       "activated",
		TempC:       29.5,
	}); err != nil {
		t.Fatalf("CreateOpsWeatherTriggerLog: %v", err)
	}
}
