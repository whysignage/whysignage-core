package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/stripe/stripe-go/v87/webhook"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

var menuMethods = []string{"Cards", "Apple Pay", "Google Pay", "PayPal", "iDEAL / Wero", "Bancontact", "BLIK", "MB WAY", "Bizum", "Satispay", "TWINT", "Pix", "UPI", "Alipay", "WeChat Pay", "Room"}

func (s *Server) registerCheckout(m *http.ServeMux) {
	manage := func(f http.HandlerFunc) http.HandlerFunc {
		return s.requireAnyPermission(f, rbac.PermWorkspaceManage)
	}
	m.HandleFunc("GET /api/v1/menu/payment-board", s.requireAnyPermission(s.paymentBoard, rbac.PermWorkspaceManage, rbac.PermPaymentsRead, rbac.PermPaymentsOperate))
	for _, verb := range []string{"GET", "PUT"} {
		m.HandleFunc(verb+" /api/v1/menu/venues/{id}/checkout", manage(s.checkoutSettings))
	}
	for _, verb := range []string{"GET", "POST"} {
		m.HandleFunc(verb+" /api/v1/public/menu-order/{token}/checkout", s.checkoutOrder)
		m.HandleFunc(verb+" /api/v1/menu/orders/{id}/checkout", s.requireAnyPermission(s.checkoutOrder, rbac.PermPaymentsOperate, rbac.PermWorkspaceManage))
	}
	m.HandleFunc("POST /api/v1/public/menu-stripe", s.checkoutWebhook)
}

func (s *Server) checkoutSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v, e := s.repo.GetMenuVenue(ctx, r.PathValue("id"))
	if e != nil || v.WorkspaceID != ctx.Value(ctxUserClaims).(*UserClaims).WorkspaceID {
		writeError(w, 404, "venue not found")
		return
	}
	raw, e := s.repo.CheckoutConfig(ctx, v.ID)
	c, err := readConfig(raw)
	if e != nil || err != nil {
		writeError(w, 500, "checkout unavailable")
		return
	}
	if r.Method == "PUT" {
		c = checkoutDefaults()
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&c) != nil {
			writeError(w, 400, "invalid configuration")
			return
		}
		c.Currency = v.Currency
		if err = c.validate(v.ID); err != nil {
			writeError(w, 400, err.Error())
			return
		}
		switch c.Mode {
		case "demo":
			c.Methods = menuMethods
		case "stripe":
			c.Methods = []string{"Stripe"}
		case "pos":
			if len(c.Methods) == 0 {
				writeError(w, 400, "choose POS methods")
				return
			}
			for _, method := range c.Methods {
				if !slices.Contains(menuMethods, method) {
					writeError(w, 400, "invalid method")
					return
				}
			}
		default:
			c.Methods = nil
		}
		s.checkoutAudit(r, "settings", v.ID, 0)
		data, _ := json.Marshal(c)
		if s.repo.SetCheckoutConfig(ctx, v.ID, v.WorkspaceID, string(data)) != nil {
			writeError(w, 500, "save failed")
			return
		}
	}
	ready := map[string]bool{}
	for _, provider := range []string{"stripe", "pos", "odoo"} {
		probe := checkoutDefaults()
		probe.Currency = v.Currency
		probe.Mode = provider
		if provider == "odoo" {
			ready[provider] = safeHTTPS(venueSecret(v.ID, "ODOO_URL")) && venueSecret(v.ID, "ODOO_KEY") != "" && venueSecret(v.ID, "ODOO_DB") != ""
			continue
		}
		ready[provider] = probe.validate(v.ID) == nil
	}
	writeJSON(w, 200, map[string]any{"config": c, "countries": fiscalProfiles, "methods": menuMethods, "ready": ready})
}

func (s *Server) loadBill(ctx context.Context, o *db.MenuOrder) (*bill, string, error) {
	raw, e := s.repo.CheckoutState(ctx, o.ID)
	if e != nil {
		return nil, "", e
	}
	b := new(bill)
	if raw != "" {
		return b, raw, json.Unmarshal([]byte(raw), b)
	}
	cfg, e := s.repo.CheckoutConfig(ctx, o.VenueID)
	if e != nil {
		return nil, "", e
	}
	b.Config, e = readConfig(cfg)
	if b.Config.Mode == "stripe" {
		b.Account = venueSecret(o.VenueID, "ACCOUNT")
	}
	return b, raw, e
}

func (s *Server) storeBill(ctx context.Context, o *db.MenuOrder, raw *string, b *bill) error {
	data, e := json.Marshal(b)
	if e != nil {
		return e
	}
	next := string(data)
	if len(b.Charges) == 0 {
		next = ""
	}
	payment := b.payment(o)
	if e = s.repo.SaveCheckout(ctx, o, *raw, next, payment); e != nil {
		return e
	}
	*raw = next
	o.PaymentStatus = payment
	return nil
}

func (s *Server) checkoutOrder(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	staff := r.PathValue("id") != ""
	var o *db.MenuOrder
	var err error
	if staff {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			writeError(w, 401, "authentication required")
			return
		}
		o, err = s.repo.GetMenuOrder(ctx, r.PathValue("id"))
		if err == nil && o.WorkspaceID != ctx.Value(ctxUserClaims).(*UserClaims).WorkspaceID {
			err = db.ErrNotFound
		}
	} else {
		if r.Method == "POST" && !s.checkoutLimiter.Allow(clientIP(r)) {
			writeError(w, 429, "slow down")
			return
		}
		o, err = s.repo.GetMenuOrderByToken(ctx, r.PathValue("token"))
	}
	if err != nil {
		writeError(w, 404, "order not found")
		return
	}
	b, raw, err := s.loadBill(ctx, o)
	if err != nil {
		writeError(w, 500, "checkout unavailable")
		return
	}
	q := checkoutRequest{}
	if r.Method == "POST" {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&q) != nil {
			writeError(w, 400, "invalid request")
			return
		}
		if staff && (q.Action == "authorize-refund" || q.Action == "refund") && !s.confirmRefund(w, r, o, b, q) {
			return
		}
		if staff && q.Action == "pay" && q.Method != "Cash" {
			writeError(w, 409, "customer payment required")
			return
		}
		if q.Action == "async-failed" {
			writeError(w, 400, "invalid operation")
			return
		}
		if q.Action == "preview" {
			if err = b.plan(o, q.Kind, q.Count); err != nil {
				writeError(w, 409, err.Error())
				return
			}
		} else {
			if err = s.changeBill(ctx, o, &raw, b, q, staff); err != nil {
				writeError(w, 409, err.Error())
				return
			}
			if staff {
				s.checkoutAudit(r, q.Action, o.ID, q.Amount)
			}
			s.broadcastMenuChanged(o.WorkspaceID, o.VenueID, "order_updated", o)
		}
	}
	b.Account = ""
	for i := range b.Charges {
		p := &b.Charges[i]
		if staff {
			p.URL = ""
		}
		p.Session = ""
		p.Intent = ""
		p.RefundID = ""
	}
	writeJSON(w, 200, b)
}

func (s *Server) changeBill(ctx context.Context, o *db.MenuOrder, raw *string, b *bill, q checkoutRequest, staff bool) error {
	invalid := errors.New("operation unavailable")
	if b.Config.Mode == "off" {
		return invalid
	}
	save := func() error { return s.storeBill(ctx, o, raw, b) }
	var c *charge
	for i := range b.Charges {
		if b.Charges[i].ID == q.ID {
			c = &b.Charges[i]
		}
	}
	demo := b.Config.Mode == "demo"
	switch q.Action {
	case "reset":
		if !staff || !demo {
			return invalid
		}
		b.Charges = nil
		b.Document = ""
		b.Reference = ""
		b.Amounts = nil
		b.Kind = ""
		return save()
	case "document":
		if !staff || b.Document != "pending" {
			return invalid
		}
		_, refunded := b.totals()
		if (b.Config.Fiscal == "manual" || b.Config.Fiscal == "odoo" && refunded > 0) && !demo {
			if strings.TrimSpace(q.Reference) == "" || len(q.Reference) > 128 {
				return invalid
			}
			b.Reference = q.Reference
			b.Document = "issued"
		} else if err := b.issue(ctx, o); err != nil {
			return errors.New("document pending")
		}
		return save()
	case "pay":
		rawConfig, e := s.repo.CheckoutConfig(ctx, o.VenueID)
		if e != nil {
			return invalid
		}
		current, e := readConfig(rawConfig)
		if e != nil || current.Mode != b.Config.Mode || q.Method != "Cash" && !slices.Contains(current.Methods, q.Method) || q.Method == "Cash" && !current.Cash {
			return invalid
		}
		if !slices.Contains(b.Config.Methods, q.Method) && !(staff && q.Method == "Cash" && b.Config.Cash) {
			return invalid
		}
		v, e := s.repo.GetMenuVenue(ctx, o.VenueID)
		if e != nil || v.Currency != b.Config.Currency || b.Config.validate(v.ID) != nil {
			return invalid
		}
		var err error
		c, err = b.reserve(o, q)
		if err != nil {
			return err
		}
		if q.Method == "Cash" {
			c.Status = "paid"
			c.Intent = "cash"
		}
		if demo {
			c.Status = "paid"
			c.Intent = "demo-" + c.ID
		}
		if c.Status == "pending" {
			if err = save(); err != nil {
				return err
			}
		}
	case "decline":
		if !demo {
			return invalid
		}
		return errors.New("simulated decline")
	case "sync", "cancel", "async-failed":
		if c == nil || c.Status != "pending" {
			return invalid
		}
		if q.Action == "cancel" && !staff {
			return invalid
		}
	case "refund":
		if !staff || c == nil || c.Status != "paid" || q.AlreadyRefunded != c.Refunded || q.Amount <= 0 || q.Amount > c.Base+c.Tip-c.Refunded || b.Config.Currency == "JPY" && q.Amount%100 != 0 {
			return invalid
		}
		for _, other := range b.Charges {
			if other.Status == "pending" || other.ID != c.ID && other.RefundPending > 0 {
				return invalid
			}
		}
		if c.RefundPending != 0 && c.RefundPending != q.Amount {
			return invalid
		}
		if c.RefundPending == 0 {
			c.RefundPending = q.Amount
			c.RefundStarted = time.Now().Unix()
			if err := save(); err != nil {
				return err
			}
		}
	default:
		return invalid
	}
	if c.Status == "pending" || q.Action == "refund" {
		var err error
		switch {
		case demo || c.Method == "Cash":
			c.Refunded += c.RefundPending
			c.RefundPending = 0
		case b.Config.Mode == "stripe":
			err = b.stripeCall(ctx, o, c, q.Action)
			if err == nil && c.Status == "pending" && q.Action == "async-failed" {
				c.Status = "failed"
			}
		case b.Config.Mode == "pos":
			err = b.posCall(ctx, o, c, q.Action)
		default:
			return invalid
		}
		if err != nil {
			return errors.New("provider pending, reconcile before retrying")
		}
	}
	failed := c.Status == "failed"
	if failed {
		b.Charges = slices.DeleteFunc(b.Charges, func(p charge) bool { return p.ID == c.ID })
		if len(b.Charges) == 0 {
			b.Amounts = nil
			b.Kind = ""
			b.Names = nil
			b.Invoice = false
		}
	}
	paid, _ := b.totals()
	issue := !failed && c.Status == "paid" && (paid == o.TotalCents || q.Action == "refund")
	if issue {
		b.Revision++
		b.Document = "pending"
		b.DocumentURL = ""
	}
	if err := save(); err != nil {
		return err
	}
	if issue && (demo || b.Config.Fiscal != "manual") {
		if err := b.issue(ctx, o); err == nil {
			return save()
		}
	}
	return nil
}
func (b *bill) issue(ctx context.Context, o *db.MenuOrder) error {
	if b.Config.Mode == "demo" {
		b.Document = "simulated"
		b.Reference = "DEMO-" + o.OrderCode
		return nil
	}
	return b.posCall(ctx, o, nil, "document")
}

func (s *Server) checkoutWebhook(w http.ResponseWriter, r *http.Request) {
	key := os.Getenv("WHY_STRIPE_WEBHOOK")
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024*1024))
	if err != nil || key == "" || webhook.ValidatePayload(data, r.Header.Get("Stripe-Signature"), key) != nil {
		w.WriteHeader(400)
		return
	}
	var event struct {
		Type, Account string
		Data          struct {
			Object struct {
				ID       string
				Metadata map[string]string
			}
		}
	}
	if json.Unmarshal(data, &event) != nil {
		w.WriteHeader(400)
		return
	}
	if !strings.HasPrefix(event.Type, "checkout.session.") {
		w.WriteHeader(204)
		return
	}
	obj := event.Data.Object
	if obj.Metadata["why_order"] == "" {
		w.WriteHeader(204)
		return
	}
	ctx := r.Context()
	o, e := s.repo.GetMenuOrder(ctx, obj.Metadata["why_order"])
	if e != nil {
		w.WriteHeader(503)
		return
	}
	b, raw, e := s.loadBill(ctx, o)
	if e != nil {
		w.WriteHeader(503)
		return
	}
	if b.Config.Mode != "stripe" || b.Account == "" || event.Account != b.Account {
		w.WriteHeader(204)
		return
	}
	for i := range b.Charges {
		c := &b.Charges[i]
		if c.ID != obj.Metadata["why_charge"] || c.Status != "pending" {
			continue
		}
		if c.Session != "" && c.Session != obj.ID {
			w.WriteHeader(400)
			return
		}
		c.Session = obj.ID
		// Re-read Stripe instead of trusting redirect parameters or event ordering.
		action := "sync"
		if event.Type == "checkout.session.async_payment_failed" {
			action = "async-failed"
		}
		if e = s.changeBill(ctx, o, &raw, b, checkoutRequest{Action: action, ID: c.ID}, false); e != nil {
			w.WriteHeader(503)
			return
		}
		s.broadcastMenuChanged(o.WorkspaceID, o.VenueID, "order_updated", o)
		break
	}
	w.WriteHeader(204)
}
