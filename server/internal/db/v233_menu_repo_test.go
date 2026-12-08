package db

import (
	"context"
	"errors"
	"testing"
)

func TestV233MenuRepositoryLifecycle(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite memory db: %v", err)
	}
	defer d.Close()

	repo := NewRepository(d)
	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("ensure default workspace: %v", err)
	}

	venue := &MenuVenue{
		WorkspaceID:     ws.ID,
		Slug:            "bistro-centrale",
		Name:            "Bistro Centrale",
		Timezone:        "Europe/Rome",
		Currency:        "EUR",
		DefaultLocale:   "it",
		Status:          "open",
		OrderingEnabled: true,
		Theme:           "dark",
	}
	if err := repo.CreateMenuVenue(ctx, venue, true); err != nil {
		t.Fatalf("create venue: %v", err)
	}

	detail, err := repo.GetMenuVenueDetail(ctx, venue.ID)
	if err != nil {
		t.Fatalf("get detail: %v", err)
	}
	if len(detail.Categories) != 2 || len(detail.Items) != 2 || len(detail.Tables) != 2 {
		t.Fatalf("expected seeded defaults, got %d cats %d items %d tables",
			len(detail.Categories), len(detail.Items), len(detail.Tables))
	}

	// Verify featured item filter on public state
	pubState, err := repo.GetPublicMenuStateBySlug(ctx, "bistro-centrale")
	if err != nil {
		t.Fatalf("public state: %v", err)
	}
	if len(pubState.FeaturedItems) != 2 {
		t.Fatalf("expected 2 featured items, got %d", len(pubState.FeaturedItems))
	}

	// Add promo code (20% off all)
	promo := &MenuPromotion{
		VenueID:          venue.ID,
		WorkspaceID:      ws.ID,
		Name:             "Sconto Cena 20%",
		PromoCode:        "CENA20",
		DiscountType:     "percent",
		DiscountValue:    20,
		AppliesTo:        "all",
		HighlightOnBoard: true,
		Active:           true,
	}
	if err := repo.CreateMenuPromotion(ctx, promo); err != nil {
		t.Fatalf("create promotion: %v", err)
	}

	// Create order with invalid promo -> ErrMenuInvalidPromo
	firstItem := detail.Items[0]  // 1500 promo price
	secondItem := detail.Items[1] // 700 price
	if _, err := repo.CreateMenuOrder(ctx, CreateMenuOrderInput{
		VenueID:   venue.ID,
		TableCode: "T01",
		PromoCode: "INVALID",
		Items:     []CreateMenuOrderItemInput{{ItemID: firstItem.ID, Quantity: 2}},
	}); !errors.Is(err, ErrMenuInvalidPromo) {
		t.Fatalf("expected ErrMenuInvalidPromo, got %v", err)
	}

	// Create valid order: 2*1500 + 2*700 = 4400 cents -> 20% = 880 cents -> total = 3520 cents
	order, err := repo.CreateMenuOrder(ctx, CreateMenuOrderInput{
		VenueID:      venue.ID,
		TableCode:    "t01",
		CustomerName: "Sara",
		PromoCode:    "cena20",
		Locale:       "it",
		Items: []CreateMenuOrderItemInput{
			{ItemID: firstItem.ID, Quantity: 2, Notes: "ben caldo"},
			{ItemID: secondItem.ID, Quantity: 2},
		},
	})
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if order.OrderCode != "#001" || order.SubtotalCents != 4400 || order.DiscountCents != 880 || order.TotalCents != 3520 {
		t.Fatalf("unexpected order totals: %+v", order)
	}

	// Track per-item delivery (+1, then deliver_all on second line -> auto-served)
	updated, err := repo.UpdateMenuOrderItemDelivery(ctx, order.Items[0].ID, ws.ID, 1, nil, false)
	if err != nil {
		t.Fatalf("partial delivery: %v", err)
	}
	if updated.Items[0].DeliveredQty != 1 || updated.Status != "preparing" {
		t.Fatalf("expected partial delivered_qty=1 and preparing, got qty=%d status=%s",
			updated.Items[0].DeliveredQty, updated.Status)
	}

	updated, err = repo.UpdateMenuOrderItemDelivery(ctx, order.Items[0].ID, ws.ID, 0, nil, true)
	if err != nil {
		t.Fatalf("deliver all first line: %v", err)
	}
	if updated.Items[0].DeliveredQty != 2 || updated.Status != "preparing" {
		t.Fatalf("expected line 0 delivered=2 still preparing, got %d %s", updated.Items[0].DeliveredQty, updated.Status)
	}

	updated, err = repo.UpdateMenuOrderItemDelivery(ctx, order.Items[1].ID, ws.ID, 0, nil, true)
	if err != nil {
		t.Fatalf("deliver all second line: %v", err)
	}
	if updated.Status != "served" || updated.Items[1].DeliveredQty != 2 {
		t.Fatalf("expected order status auto-advanced to served, got %s", updated.Status)
	}

	// Apply manual discount (1000 cents -> total 3400 cents) and mark paid
	updated, err = repo.ApplyMenuOrderDiscount(ctx, order.ID, ws.ID, 1000, "Omaggio tavola")
	if err != nil {
		t.Fatalf("apply discount: %v", err)
	}
	if updated.DiscountCents != 1000 || updated.TotalCents != 3400 {
		t.Fatalf("expected discounted total 3400, got %+v", updated)
	}

	updated, err = repo.UpdateMenuOrderStatus(ctx, order.ID, ws.ID, "paid")
	if err != nil {
		t.Fatalf("mark paid: %v", err)
	}
	if updated.Status != "paid" || updated.PaymentStatus != "paid" {
		t.Fatalf("expected paid status, got %s/%s", updated.Status, updated.PaymentStatus)
	}

	// Analytics
	an, err := repo.GetMenuAnalytics(ctx, venue.ID, "", "")
	if err != nil {
		t.Fatalf("analytics: %v", err)
	}
	if an.TotalOrders != 1 || an.NetCents != 3400 || an.ItemsDelivered != 4 {
		t.Fatalf("unexpected analytics: %+v", an)
	}
}
