package api

import (
	"github.com/stripe/stripe-go/v87"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"testing"
)

func TestCheckoutAllocations(t *testing.T) {
	for _, currency := range []string{"EUR", "JPY"} {
		unit := 1
		if currency == "JPY" {
			unit = 100
		}
		for count := 2; count <= 32; count++ {
			o := &db.MenuOrder{TotalCents: 1001 * unit, SubtotalCents: 1200 * unit, DiscountCents: 299 * unit, ServiceChargeCents: 100 * unit, Items: []db.MenuOrderItem{{ItemName: "A", UnitPriceCents: 450 * unit, Quantity: 2}, {ItemName: "B", UnitPriceCents: 300 * unit, Quantity: 1}}}
			for _, kind := range []string{"full", "equal", "items"} {
				b := bill{Config: checkoutDefaults()}
				b.Config.Mode = "demo"
				b.Config.Currency = currency
				if err := b.plan(o, kind, count); err != nil {
					t.Fatal(err)
				}
				total := 0
				for _, amount := range b.Amounts {
					if amount <= 0 || amount%unit != 0 {
						t.Fatal("invalid currency unit")
					}
					total += amount
				}
				if total != o.TotalCents || kind == "items" && len(b.Amounts) != 3 || kind == "equal" && len(b.Amounts) != count {
					t.Fatal("allocation error")
				}
				if _, err := b.reserve(o, checkoutRequest{Kind: kind, Count: count, Amount: b.Amounts[0] + 1, Currency: currency, Parts: []int{0}}); err == nil {
					t.Fatal("stale quote accepted")
				}
			}
		}
	}
}

func TestCheckoutProfiles(t *testing.T) {
	for code := range fiscalProfiles {
		for _, method := range menuMethods {
			b := bill{Config: checkoutDefaults()}
			b.Config.Mode = "demo"
			b.Config.Country = code
			b.Config.Currency = "EUR"
			if e := b.Config.validate("test"); e != nil {
				t.Fatal(e)
			}
			o := &db.MenuOrder{TotalCents: 1203}
			c, e := b.reserve(o, checkoutRequest{Kind: "full", Currency: "EUR", Amount: 1203, Method: method, Parts: []int{0}})
			if e != nil || c.Method != method {
				t.Fatalf("%s %s: %v", code, method, e)
			}
			if err := b.issue(t.Context(), o); err != nil || b.Document != "simulated" {
				t.Fatal("invalid demo receipt")
			}
		}
	}
}

func TestCheckoutStripeMismatches(t *testing.T) {
	b := bill{Config: checkoutConfig{Currency: "EUR"}}
	o := &db.MenuOrder{ID: "order"}
	c := &charge{Base: 1500, ID: "charge", Session: "cs_local", Status: "pending"}
	s := &stripe.CheckoutSession{ID: "cs_local", AmountTotal: 1501, Currency: "eur", PaymentStatus: "paid", PaymentIntent: &stripe.PaymentIntent{ID: "pi_local"}, Metadata: map[string]string{"why_order": "order", "why_charge": "charge"}}
	if b.applyStripe(o, c, s) == nil {
		t.Fatal("wrong amount accepted")
	}
	s.AmountTotal = 1500
	s.Currency = "usd"
	if b.applyStripe(o, c, s) == nil {
		t.Fatal("wrong currency accepted")
	}
	s.Currency = "eur"
	s.ID = "cs_other"
	if b.applyStripe(o, c, s) == nil {
		t.Fatal("wrong session accepted")
	}
	s.ID = "cs_local"
	s.PaymentStatus = "unpaid"
	s.Status = "expired"
	if b.applyStripe(o, c, s) != nil || c.Status != "failed" {
		t.Fatal("expired session not released")
	}
}
