package db

import (
	"context"
	"testing"
	"time"
)

func TestV241AdvancedSuiteRepositoryLifecycle(t *testing.T) {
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

	// 9. eco-power-cec
	eco := &AdvEcoPowerConfig{
		WorkspaceID:   ws.ID,
		Name:          "Shop Window Display",
		Slug:          "shop-window",
		AutoSunsetDim: true,
		PanelWattage:  75,
	}
	if err := repo.CreateAdvEcoPowerConfig(ctx, eco); err != nil {
		t.Fatalf("CreateAdvEcoPowerConfig: %v", err)
	}
	if err := repo.InsertAdvEcoPowerLog(ctx, &AdvEcoPowerLog{
		WorkspaceID:   ws.ID,
		ConfigID:      eco.ID,
		Action:        "power_off",
		ProtocolUsed:  "hdmi_cec",
		DurationHours: 8,
		KwhSaved:      0.6,
		EurSaved:      0.168,
		CO2KgSaved:    0.1536,
	}); err != nil {
		t.Fatalf("InsertAdvEcoPowerLog: %v", err)
	}
	esg, err := repo.GetAdvEcoESGSummary(ctx, ws.ID)
	if err != nil || esg.TotalKwhSaved < 0.59 || esg.ConfigCount != 1 {
		t.Fatalf("unexpected ESG summary: %+v err=%v", esg, err)
	}

	zone := time.FixedZone("UTC+1", 3600)
	for i, stamp := range []string{"2019-12-31T22:59:59Z", "2019-12-31T23:00:00Z", "2020-01-31T23:00:00Z", "2020-01-10T00:00:00Z"} {
		if err := repo.InsertAdvEcoPowerLog(ctx, &AdvEcoPowerLog{WorkspaceID: ws.ID, ConfigID: eco.ID, CreatedAt: stamp, Action: "dim", ProtocolUsed: "ddc_ci", KwhSaved: 2, FallbackApplied: i == 3}); err != nil {
			t.Fatal(err)
		}
	}
	month, err := repo.EcoMonth(ctx, eco, time.Date(2020, 1, 15, 0, 0, 0, 0, zone))
	if err != nil || month.TotalKwhSaved != 2 {
		t.Fatalf("monthly savings %+v %v", month, err)
	}
	// 10. internal-comms-bridge
	bridge := &AdvCommsBridge{
		WorkspaceID:       ws.ID,
		Name:              "HR Slack Feed",
		Slug:              "hr-slack",
		Provider:          "slack",
		RequireModeration: true,
	}
	if err := repo.CreateAdvCommsBridge(ctx, bridge); err != nil {
		t.Fatalf("CreateAdvCommsBridge: %v", err)
	}
	msg := &AdvCommsMessage{
		WorkspaceID: ws.ID,
		BridgeID:    bridge.ID,
		AuthorName:  "Giulia",
		Title:       "Townhall Friday",
		BodyText:    "15:00 in Aula Magna #milano",
		Status:      "pending",
	}
	if err := repo.InsertAdvCommsMessage(ctx, msg); err != nil {
		t.Fatalf("InsertAdvCommsMessage: %v", err)
	}
	if err := repo.UpdateAdvCommsMessageStatus(ctx, ws.ID, msg.ID, "approved"); err != nil {
		t.Fatalf("UpdateAdvCommsMessageStatus: %v", err)
	}

	// 11. auto-localizer
	loc := &AdvLocalizerSlide{
		WorkspaceID:       ws.ID,
		Name:              "Check-In Welcome",
		Slug:              "hotel-checkin",
		SourceLocale:      "en",
		SourceTitle:       "Welcome to Grand Hotel",
		SourceBody:        "Breakfast is served on floor 1.",
		TargetLocales:     []string{"en", "it", "es", "fr", "de"},
		QRSwitcherEnabled: true,
	}
	if err := repo.CreateAdvLocalizerSlide(ctx, loc); err != nil {
		t.Fatalf("CreateAdvLocalizerSlide: %v", err)
	}

	// 12. transit-departures
	tr := &AdvTransitBoard{
		WorkspaceID: ws.ID,
		Name:        "Duomo Metro",
		Slug:        "duomo-metro",
		MaxLines:    8,
	}
	if err := repo.CreateAdvTransitBoard(ctx, tr); err != nil {
		t.Fatalf("CreateAdvTransitBoard: %v", err)
	}

	// 13. smart-web-clipper
	clip := &AdvWebClipper{
		WorkspaceID:       ws.ID,
		Name:              "Alpine Webcam",
		Slug:              "alpine-cam",
		TargetURL:         "https://example.org/cam",
		HideCookieBanners: true,
	}
	if err := repo.CreateAdvWebClipper(ctx, clip); err != nil {
		t.Fatalf("CreateAdvWebClipper: %v", err)
	}

	// 14. scan-and-check
	kiosk := &AdvScanKiosk{
		WorkspaceID: ws.ID,
		Name:        "Aisle 4 Scanner",
		Slug:        "aisle-4",
	}
	if err := repo.CreateAdvScanKiosk(ctx, kiosk); err != nil {
		t.Fatalf("CreateAdvScanKiosk: %v", err)
	}
	if err := repo.UpsertAdvScanProducts(ctx, ws.ID, kiosk.ID, []AdvScanProduct{{
		Barcode:         "8001234567890",
		SKU:             "SKU-101",
		Name:            "Organic Espresso Beans 1kg",
		PriceCents:      1890,
		PromoPriceCents: 1490,
		StockQty:        24,
	}}); err != nil {
		t.Fatalf("UpsertAdvScanProducts: %v", err)
	}
	prod, err := repo.LookupAdvScanProduct(ctx, kiosk.ID, "8001234567890")
	if err != nil || prod.PromoPriceCents != 1490 {
		t.Fatalf("LookupAdvScanProduct failed: %+v err=%v", prod, err)
	}

	// 15. programmatic-dooh
	vast := &AdvDOOHVastConfig{
		WorkspaceID: ws.ID,
		Name:        "Lobby Unsold Slot",
		Slug:        "lobby-dooh",
		VastTagURL:  "https://ads.example.com/vast4.xml",
	}
	if err := repo.CreateAdvDOOHVastConfig(ctx, vast); err != nil {
		t.Fatalf("CreateAdvDOOHVastConfig: %v", err)
	}

	// 16. smart-hours-duty
	hd := &AdvHoursDutyConfig{
		WorkspaceID:       ws.ID,
		Name:              "Farmacia Centrale",
		Slug:              "farmacia-centrale",
		FallbackVenueName: "Farmacia Notturna Duomo",
		FallbackAddress:   "Piazza Duomo 12, Milano",
	}
	if err := repo.CreateAdvHoursDutyConfig(ctx, hd); err != nil {
		t.Fatalf("CreateAdvHoursDutyConfig: %v", err)
	}
	if err := repo.UpsertAdvHoursDutyRosters(ctx, ws.ID, hd.ID, []AdvHoursDutyRosterEntry{{
		DutyDate:  "2026-12-08",
		VenueName: "Farmacia San Marco",
		Address:   "Via San Marco 5, Milano",
		Latitude:  45.475,
		Longitude: 9.188,
	}}); err != nil {
		t.Fatalf("UpsertAdvHoursDutyRosters: %v", err)
	}
	duty, err := repo.GetAdvHoursDutyForDate(ctx, hd.ID, "2026-12-08")
	if err != nil || duty == nil || duty.VenueName != "Farmacia San Marco" {
		t.Fatalf("GetAdvHoursDutyForDate failed: %+v err=%v", duty, err)
	}
}
