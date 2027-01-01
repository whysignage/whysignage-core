package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/stripe/stripe-go/v87"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func safeHTTPS(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func (b *bill) minor(n int) int64 {
	if b.Config.Currency == "JPY" {
		return int64(n / 100)
	}
	return int64(n)
}

func (b *bill) stripeCall(ctx context.Context, o *db.MenuOrder, c *charge, action string) error {
	key := os.Getenv("WHY_STRIPE_KEY")
	if key == "" || b.Account == "" || venueSecret(o.VenueID, "ACCOUNT") != b.Account {
		return errors.New("account mismatch")
	}
	client := stripe.NewClient(key)
	if action == "refund" {
		if time.Now().Unix()-c.RefundStarted > 23*3600 {
			return errors.New("manual refund reconciliation required")
		}
		if c.Intent == "" {
			return errors.New("missing payment intent")
		}
		params := &stripe.RefundCreateParams{PaymentIntent: stripe.String(c.Intent), Amount: stripe.Int64(b.minor(c.RefundPending))}
		params.SetStripeAccount(b.Account)
		params.SetIdempotencyKey(fmt.Sprintf("refund-%s-%d", c.ID, c.Refunded))
		refund, err := client.V1Refunds.Create(ctx, params)
		if err != nil {
			return err
		}
		if refund.Status != "succeeded" {
			p := &stripe.RefundRetrieveParams{}
			p.SetStripeAccount(b.Account)
			refund, err = client.V1Refunds.Retrieve(ctx, refund.ID, p)
			if err != nil {
				return err
			}
		}
		if refund.Status != "succeeded" || refund.Amount != b.minor(c.RefundPending) {
			return errors.New("refund not settled")
		}
		c.RefundID = refund.ID
		c.Refunded += c.RefundPending
		c.RefundPending = 0
		return nil
	}
	var session *stripe.CheckoutSession
	var err error
	if c.Session == "" {
		if time.Now().Unix()-c.Started > 3600 {
			return errors.New("manual reconciliation required")
		}
		origin := strings.TrimRight(os.Getenv("WHY_MENU_ORIGIN"), "/")
		if !safeHTTPS(origin) {
			return errors.New("invalid public origin")
		}
		back := origin + "/menu/order/" + url.PathEscape(o.PublicToken)
		params := &stripe.CheckoutSessionCreateParams{
			AdaptivePricing: &stripe.CheckoutSessionCreateAdaptivePricingParams{Enabled: stripe.Bool(false)}, Mode: stripe.String("payment"), SuccessURL: stripe.String(back), CancelURL: stripe.String(back),
			ExpiresAt: stripe.Int64(c.Started + 2100),
			Metadata:  map[string]string{"why_order": o.ID, "why_charge": c.ID},
			LineItems: []*stripe.CheckoutSessionCreateLineItemParams{{
				Quantity: stripe.Int64(1), PriceData: &stripe.CheckoutSessionCreateLineItemPriceDataParams{
					Currency: stripe.String(strings.ToLower(b.Config.Currency)), UnitAmount: stripe.Int64(b.minor(c.Base + c.Tip)),
					ProductData: &stripe.CheckoutSessionCreateLineItemPriceDataProductDataParams{Name: stripe.String("Order " + o.OrderCode)},
				}}},
		}
		params.SetIdempotencyKey(c.ID)
		params.SetStripeAccount(b.Account)
		session, err = client.V1CheckoutSessions.Create(ctx, params)
	} else if action == "cancel" {
		p := &stripe.CheckoutSessionExpireParams{}
		p.SetStripeAccount(b.Account)
		session, err = client.V1CheckoutSessions.Expire(ctx, c.Session, p)
	} else {
		p := &stripe.CheckoutSessionRetrieveParams{}
		p.SetStripeAccount(b.Account)
		session, err = client.V1CheckoutSessions.Retrieve(ctx, c.Session, p)
	}
	if err != nil {
		return err
	}
	return b.applyStripe(o, c, session)
}

func (b *bill) applyStripe(o *db.MenuOrder, c *charge, s *stripe.CheckoutSession) error {
	if s.ID == "" || c.Session != "" && s.ID != c.Session || s.Metadata["why_charge"] != c.ID || s.Metadata["why_order"] != o.ID ||
		s.AmountTotal != b.minor(c.Base+c.Tip) || !strings.EqualFold(string(s.Currency), b.Config.Currency) {
		return errors.New("checkout reconciliation mismatch")
	}
	c.Session = s.ID
	c.URL = ""
	switch {
	case s.PaymentStatus == "paid" && s.PaymentIntent != nil && s.PaymentIntent.ID != "":
		c.Intent = s.PaymentIntent.ID
		c.Status = "paid"
	case s.Status == "expired":
		c.Status = "failed"
	case s.Status == "open" && safeHTTPS(s.URL):
		c.URL = s.URL
	}
	return nil
}

type posLine struct {
	Product, Name       string
	Quantity, UnitCents int
}
type posPayment struct {
	ID, Method, Reference string
	Base, Tip, Refunded   int
}
type posMessage struct {
	Version                                                  int
	Operation, Key, Venue, Order, Country, Currency, Profile string
	Invoice                                                  bool
	Lines                                                    []posLine
	Payments                                                 []posPayment
	Total, Discount, Service, Amount                         int
	Charge, Method, Original                                 string
}
type posResult struct {
	Key, Status, Reference, URL, Currency string
	Amount                                int
}

// Only the operator provisions a destination. Never forward a public order
// token, staff credentials, customer notes or card data to the POS.
func (b *bill) posCall(ctx context.Context, o *db.MenuOrder, c *charge, action string) error {
	dest, key := venueSecret(o.VenueID, "POS_URL"), venueSecret(o.VenueID, "POS_KEY")
	odoo := c == nil && b.Config.Fiscal == "odoo"
	if odoo {
		dest = strings.TrimRight(venueSecret(o.VenueID, "ODOO_URL"), "/") + "/json/2/account.move/whysignage_document"
		key = venueSecret(o.VenueID, "ODOO_KEY")
	}
	if !safeHTTPS(dest) || key == "" {
		return errors.New("missing POS binding")
	}
	msg := posMessage{Version: 1, Operation: action, Venue: o.VenueID, Order: o.ID, Country: b.Config.Country,
		Currency: b.Config.Currency, Profile: fiscalProfiles[b.Config.Country], Invoice: b.Invoice,
		Total: o.TotalCents, Discount: o.DiscountCents, Service: o.ServiceChargeCents, Original: b.Reference}
	for _, it := range o.Items {
		msg.Lines = append(msg.Lines, posLine{it.ItemID, it.ItemName, it.Quantity, it.UnitPriceCents})
	}
	for _, p := range b.Charges {
		if p.Status == "paid" {
			msg.Payments = append(msg.Payments, posPayment{p.ID, p.Method, p.Intent, p.Base, p.Tip, p.Refunded})
		}
	}
	msg.Key = fmt.Sprintf("%s-document-%d", o.ID, b.Revision)
	if c != nil {
		msg.Charge = c.ID
		msg.Method = c.Method
		msg.Amount = c.Base + c.Tip
		msg.Original = c.Intent
		msg.Key = c.ID + "-" + action
		if action == "refund" {
			msg.Amount = c.RefundPending
			msg.Key += fmt.Sprint("-", c.Refunded)
		}
	}
	var body any = msg
	if odoo {
		body = map[string]any{"message": msg}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", dest, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	if odoo {
		req.Header.Set("X-Odoo-Database", venueSecret(o.VenueID, "ODOO_DB"))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Idempotency-Key", msg.Key)
	client := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var out posResult
	if res.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(res.Body, 32768)).Decode(&out) != nil ||
		out.Key != msg.Key || out.Currency != msg.Currency || out.Amount != msg.Amount || len(out.Reference) > 256 || len(out.URL) > 2048 || out.URL != "" && !safeHTTPS(out.URL) {
		return errors.New("invalid POS response")
	}
	switch {
	case c == nil && out.Status == "issued" && out.Reference != "":
		b.Document = "issued"
		b.Reference = out.Reference
		b.DocumentURL = out.URL
	case c == nil:
		return errors.New("document pending")
	case action == "refund" && out.Status == "refunded" && out.Reference != "":
		c.RefundID = out.Reference
		c.Refunded += c.RefundPending
		c.RefundPending = 0
	case action == "refund":
		return errors.New("refund pending")
	case out.Status == "paid" && out.Reference != "":
		c.Status = "paid"
		c.Intent = out.Reference
		c.URL = ""
	case out.Status == "failed":
		c.Status = "failed"
		c.URL = ""
	case out.Status == "pending":
		c.URL = out.URL
	default:
		return errors.New("unknown POS response")
	}
	return nil
}
