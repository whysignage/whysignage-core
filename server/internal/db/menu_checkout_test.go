package db

import (
	"errors"
	"github.com/google/uuid"
	"testing"
)

func TestCheckoutSnapshot(t *testing.T) {
	r, ws := openTestQueueDB(t)
	ctx := t.Context()
	v := MenuVenue{WorkspaceID: ws, Slug: "qa-" + uuid.NewString()[:8], Name: "Payments", Currency: "EUR", Status: "open", OrderingEnabled: true}
	if e := r.CreateMenuVenue(ctx, &v, true); e != nil {
		t.Fatal(e)
	}
	detail, e := r.GetMenuVenueDetail(ctx, v.ID)
	if e != nil {
		t.Fatal(e)
	}
	o, e := r.CreateMenuOrder(ctx, CreateMenuOrderInput{Manual: true, VenueID: v.ID, Items: []CreateMenuOrderItemInput{{ItemID: detail.Items[0].ID, Quantity: 1}}})
	if e != nil {
		t.Fatal(e)
	}
	if e = r.SaveCheckout(ctx, o, "", "held", "unpaid"); e != nil {
		t.Fatal(e)
	}
	if e = r.SaveCheckout(ctx, o, "", "other", "unpaid"); !errors.Is(e, ErrCheckoutChanged) {
		t.Fatal("stale payment accepted")
	}
	if _, e = r.ApplyMenuOrderDiscount(ctx, o.ID, ws, 10, "test"); !errors.Is(e, ErrCheckoutChanged) {
		t.Fatal("discount not locked")
	}
	if _, e = r.UpdateMenuOrderStatus(ctx, o.ID, ws, "paid"); !errors.Is(e, ErrCheckoutChanged) {
		t.Fatal("manual charge during checkout")
	}
	if e = r.SaveCheckout(ctx, o, "held", "complete", "paid"); e != nil {
		t.Fatal(e)
	}
	list, e := r.PaymentRows(ctx, ws, 0)
	if e != nil || len(list) == 0 {
		t.Fatal("empty payment board", e)
	}
	if _, e = r.UpdateMenuOrderStatus(ctx, o.ID, ws, "served"); e != nil {
		t.Fatal(e)
	}
}
