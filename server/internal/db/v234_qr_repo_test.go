package db

import (
	"context"
	"testing"
)

func TestV234QRRepositoryLifecycle(t *testing.T) {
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

	c := &QRCampaign{
		WorkspaceID:  ws.ID,
		ShortCode:    "lobby-promo",
		Name:         "Vetrina Ingresso",
		TargetType:   "wifi",
		WifiSSID:     "GuestWifi",
		WifiPassword: "password123",
		Active:       true,
	}
	if err := repo.CreateQRCampaign(ctx, c); err != nil {
		t.Fatalf("create qr campaign: %v", err)
	}
	if err := repo.RecordQRScan(ctx, c, "hash-a", "iOS", "", "it"); err != nil {
		t.Fatalf("record scan 1: %v", err)
	}
	if err := repo.RecordQRScan(ctx, c, "hash-a", "iOS", "", "it"); err != nil {
		t.Fatalf("record scan 2: %v", err)
	}
	if err := repo.RecordQRScan(ctx, c, "hash-b", "Android", "", "en"); err != nil {
		t.Fatalf("record scan 3: %v", err)
	}

	// Switch destination to lead form while preserving immutable short_code
	c.TargetType = "form"
	c.FormSchema = QRFormSchema{Heading: "Richiedi Info", AskName: true, AskEmail: true, AskPhone: true}
	if err := repo.UpdateQRCampaign(ctx, c); err != nil {
		t.Fatalf("update qr campaign: %v", err)
	}
	reloaded, err := repo.GetQRCampaignByCode(ctx, "lobby-promo")
	if err != nil || reloaded.ShortCode != "lobby-promo" || reloaded.TargetType != "form" || reloaded.TotalScans != 3 {
		t.Fatalf("unexpected reloaded campaign: %+v err=%v", reloaded, err)
	}

	sub := &QRFormSubmission{
		CampaignID:  c.ID,
		WorkspaceID: ws.ID,
		Name:        "Marco",
		Email:       "marco@example.com",
		Consent:     true,
		Locale:      "it",
	}
	if err := repo.CreateQRFormSubmission(ctx, sub); err != nil {
		t.Fatalf("create submission: %v", err)
	}

	an, err := repo.GetQRAnalytics(ctx, c.ID, ws.ID, "", "")
	if err != nil {
		t.Fatalf("analytics: %v", err)
	}
	if an.TotalScans != 3 || an.UniqueScans != 2 || an.SubmissionsCount != 1 || an.ByOS["iOS"] != 2 {
		t.Fatalf("unexpected qr analytics: %+v", an)
	}
}
