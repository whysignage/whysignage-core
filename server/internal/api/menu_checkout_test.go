package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

type checkoutJSON = map[string]any

func TestCheckout(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)
	call := func(method, path, auth string, data any, status int) []byte {
		t.Helper()
		r := doJSON(t, h, method, path, auth, data)
		if r.Code != status {
			t.Fatalf("%s %s got %d expected %d: %.200s", method, path, r.Code, status, r.Body.String())
		}
		return r.Body.Bytes()
	}
	var d db.MenuVenueDetail
	if e := json.Unmarshal(call("POST", "/api/v1/menu/venues", token, checkoutJSON{"name": "QA", "slug": "pay-qa", "currency": "EUR", "ordering_enabled": true, "seed_defaults": true}, 201), &d); e != nil {
		t.Fatal(e)
	}
	base := "/api/v1/menu/venues/" + d.Venue.ID
	create := func() db.MenuOrder {
		var o db.MenuOrder
		if e := json.Unmarshal(call("POST", base+"/orders", token, checkoutJSON{"table_code": "T01", "items": []checkoutJSON{{"item_id": d.Items[0].ID, "quantity": 2}}}, 201), &o); e != nil {
			t.Fatal(e)
		}
		return o
	}
	o := create()
	pub := "/api/v1/public/menu-order/" + o.PublicToken + "/checkout"
	admin := "/api/v1/menu/orders/" + o.ID + "/checkout"
	settings := base + "/checkout"
	first := (o.TotalCents + 2) / 3
	req := checkoutJSON{"Action": "pay", "Amount": first, "Currency": "EUR", "Kind": "equal", "Count": 3, "Parts": []int{0}, "Method": "Cards", "Tip": 50}
	call("POST", pub, "", req, 409)
	call("PUT", settings, token, checkoutJSON{"Mode": "stripe"}, 400)
	call("PUT", settings, token, checkoutJSON{"Mode": "demo", "Tips": true}, 200)
	call("POST", pub, "", checkoutJSON{"Action": "decline"}, 409)
	call("POST", pub, "", checkoutJSON{"Action": "pay", "Method": "Cash", "Kind": "full", "Parts": []int{0}}, 409)
	call("POST", pub, "", checkoutJSON{"Action": "pay", "Method": "Cards", "Kind": "equal", "Count": 3, "Parts": []int{0, 0}}, 409)
	var wg sync.WaitGroup
	codes := make(chan int, 6)
	for range 6 {
		wg.Add(1)
		go func() { defer wg.Done(); codes <- doJSON(t, h, "POST", pub, "", req).Code }()
	}
	wg.Wait()
	close(codes)
	wins := 0
	for code := range codes {
		if code == 200 {
			wins++
		} else if code != 409 {
			t.Fatalf("race %d", code)
		}
	}
	if wins != 1 {
		t.Fatalf("race %d winners", wins)
	}
	call("POST", pub, "", req, 409)
	req["Parts"] = []int{1, 2}
	req["Amount"] = o.TotalCents - first
	var bill struct {
		Amounts  []int
		Document string
		Charges  []struct {
			ID                  string
			Base, Tip, Refunded int
		}
	}
	if err := json.Unmarshal(call("POST", pub, "", req, 200), &bill); err != nil {
		t.Fatal(err)
	}
	if bill.Document != "simulated" || len(bill.Charges) != 2 || bill.Charges[0].Base+bill.Charges[1].Base != o.TotalCents {
		t.Fatalf("wrong split %+v", bill)
	}
	refund := checkoutJSON{"Action": "refund", "Amount": 20, "ID": bill.Charges[0].ID}
	call("POST", pub, "", refund, 409)
	call("POST", admin, token, refund, 200)
	call("POST", admin, token, refund, 409)
	refund["Amount"] = o.TotalCents * 2
	call("POST", admin, token, refund, 409)
	if !strings.Contains(string(call("GET", strings.TrimSuffix(pub, "/checkout"), "", nil, 200)), `"payment_status":"unpaid"`) {
		t.Fatal("simulation marked paid")
	}
	call("POST", admin, token, checkoutJSON{"Action": "reset"}, 200)
	call("POST", pub, "", checkoutJSON{"Action": "pay", "Kind": "items", "Parts": []int{0, 1}, "Method": "Pix", "Currency": "EUR", "Amount": o.TotalCents, "Invoice": true}, 200)
	call("POST", admin, token, checkoutJSON{"Action": "reset"}, 200)

	// A local TLS server stands in for the merchant POS. Fail the first fiscal
	// request, then retry with the same document key without replaying payment.
	var mu sync.Mutex
	payments, docs := 0, 0
	var firstKey string
	pos := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var m struct {
			Key, Operation, Country, Currency string
			Amount                            int
			Invoice                           bool
		}
		if json.NewDecoder(r.Body).Decode(&m) != nil || r.Header.Get("Authorization") != "Bearer local-test" || r.Header.Get("Idempotency-Key") != m.Key || m.Country != "ES" || !m.Invoice {
			t.Error("wrong POS envelope")
			w.WriteHeader(400)
			return
		}
		status := "paid"
		switch m.Operation {
		case "document":
			docs++
			status = "issued"
			if docs == 1 {
				firstKey = m.Key
				w.WriteHeader(503)
				return
			}
			if docs == 2 && firstKey != m.Key {
				t.Error("document replay key changed")
			}
		case "pay":
			payments++
		case "refund":
			status = "refunded"
		default:
			t.Errorf("unexpected %s", m.Operation)
		}
		_ = json.NewEncoder(w).Encode(checkoutJSON{"Status": status, "Reference": fmt.Sprint("TEST-", docs), "Currency": m.Currency, "Key": m.Key, "Amount": m.Amount})
	}))
	defer pos.Close()
	old := http.DefaultTransport
	http.DefaultTransport = pos.Client().Transport
	defer func() { http.DefaultTransport = old }()
	prefix := "WHY_MENU_" + strings.ToUpper(strings.ReplaceAll(d.Venue.ID, "-", "_")) + "_"
	t.Setenv(prefix+"POS_URL", pos.URL)
	t.Setenv(prefix+"POS_KEY", "local-test")
	call("PUT", settings, token, checkoutJSON{"Mode": "pos", "Methods": []string{"Bizum"}, "Country": "ES", "Fiscal": "pos"}, 200)
	req = checkoutJSON{"Action": "pay", "Kind": "full", "Parts": []int{0}, "Method": "Bizum", "Currency": "EUR", "Amount": o.TotalCents, "Invoice": true}
	r := call("POST", pub, "", req, 200)
	if !strings.Contains(string(r), `"Document":"pending"`) {
		t.Fatal(string(r))
	}
	if e := json.Unmarshal(r, &bill); e != nil {
		t.Fatal(e)
	}
	call("POST", pub, "", req, 409)
	call("POST", admin, token, checkoutJSON{"Action": "document"}, 200)
	var updated struct{ Order db.MenuOrder }
	if e := json.Unmarshal(call("GET", strings.TrimSuffix(pub, "/checkout"), "", nil, 200), &updated); e != nil || updated.Order.PaymentStatus != "paid" || updated.Order.Status != o.Status || updated.Order.Items[0].DeliveredQty != 0 {
		t.Fatal("incorrect kitchen/payment state")
	}
	board := "/api/v1/menu/payment-board"
	call("GET", board, "", nil, 401)
	call("POST", "/api/v1/users", token, checkoutJSON{"email": "viewer@whysignage.com", "name": "Viewer", "password": "password123", "role": "viewer"}, 201)
	viewer := loginUserToken(t, h, "viewer@whysignage.com", "password123")
	call("GET", board, viewer, nil, 403)
	call("GET", admin, viewer, nil, 403)
	var role db.Role
	if e := json.Unmarshal(call("POST", "/api/v1/roles", token, checkoutJSON{"name": "Desk reader", "permissions": []string{"menu.payments.read"}}, 201), &role); e != nil {
		t.Fatal(e)
	}
	call("POST", "/api/v1/users", token, checkoutJSON{"email": "desk@whysignage.com", "name": "Desk", "password": "password123", "role": role.Slug}, 201)
	reader := loginUserToken(t, h, "desk@whysignage.com", "password123")
	call("GET", board, reader, nil, 200)
	call("GET", admin, reader, nil, 403)
	call("PUT", settings, reader, checkoutJSON{"Mode": "off"}, 403)
	snapshot := string(call("GET", board, token, nil, 200))
	if strings.Contains(snapshot, o.PublicToken) || strings.Contains(snapshot, "checkout_state") || !strings.Contains(snapshot, "issued") {
		t.Fatal("board disclosure or missing document")
	}
	host, port, mail, stop := startLocalMockSMTPServer(t)
	defer stop()
	call("PUT", "/api/v1/notifications/smtp", token, checkoutJSON{"host": host, "port": port, "from_addr": "WhySignage <security@whysignage.local>", "enabled": true}, 200)
	payment := checkoutJSON{"Action": "refund", "ID": bill.Charges[0].ID, "Amount": o.TotalCents}
	call("POST", admin, token, payment, 403)
	payment["Action"] = "authorize-refund"
	call("POST", admin, token, payment, 200)
	select {
	case body := <-mail:
		m := regexp.MustCompile(`OTP ([0-9]{6})`).FindStringSubmatch(body)
		if len(m) != 2 {
			t.Fatal("missing verification code")
		}
		payment["Code"] = m[1]
	case <-time.After(4 * time.Second):
		t.Fatal("missing refund confirmation")
	}
	payment["Action"] = "refund"
	payment["Amount"] = o.TotalCents - 1
	call("POST", admin, token, payment, 403)
	payment["Amount"] = o.TotalCents
	call("POST", admin, token, payment, 200)
	call("POST", admin, token, payment, 409)
	mu.Lock()
	defer mu.Unlock()
	if payments != 1 || docs != 3 {
		t.Fatalf("POS calls %d %d", payments, docs)
	}
}

func TestCheckoutStripeOdoo(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)
	do := func(verb, path, auth string, data any, out any) {
		t.Helper()
		r := doJSON(t, h, verb, path, auth, data)
		if r.Code/100 != 2 || json.Unmarshal(r.Body.Bytes(), out) != nil {
			t.Fatalf("%s %d %.150s", path, r.Code, r.Body.String())
		}
	}
	var venue db.MenuVenueDetail
	do("POST", "/api/v1/menu/venues", token, checkoutJSON{"name": "Stripe demo", "slug": "stripe-demo", "currency": "EUR", "ordering_enabled": true, "seed_defaults": true}, &venue)
	id := venue.Venue.ID
	var order db.MenuOrder
	do("POST", "/api/v1/menu/venues/"+id+"/orders", token, checkoutJSON{"items": []checkoutJSON{{"item_id": venue.Items[0].ID, "quantity": 1}}}, &order)
	prefix := "WHY_MENU_" + strings.ToUpper(strings.ReplaceAll(id, "-", "_")) + "_"
	t.Setenv(prefix+"ACCOUNT", "acct_test")
	t.Setenv("WHY_STRIPE_KEY", "sk_test_local")
	t.Setenv("WHY_STRIPE_WEBHOOK", "whsec_local")
	t.Setenv("WHY_MENU_ORIGIN", "https://example.test")
	t.Setenv(prefix+"ODOO_KEY", "local-test")
	t.Setenv(prefix+"ODOO_DB", "demo")
	var mu sync.Mutex
	var metadata checkoutJSON
	var hits int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/json/2/account.move/whysignage_document" {
			hits++
			var m struct {
				Message struct {
					Key, Venue, Country string
					Total               int
				}
			}
			if json.NewDecoder(r.Body).Decode(&m) != nil || m.Message.Total != order.TotalCents || m.Message.Venue != id || m.Message.Country != "DE" || r.Header.Get("X-Odoo-Database") != "demo" {
				t.Error("wrong Odoo request")
			}
			_ = json.NewEncoder(w).Encode(checkoutJSON{"Key": m.Message.Key, "Reference": "INV-QA", "Currency": "EUR", "Amount": 0, "Status": "issued"})
			return
		}
		if r.Header.Get("Stripe-Account") != "acct_test" {
			t.Error("missing direct account")
		}
		session := checkoutJSON{"id": "cs_test_local", "amount_total": order.TotalCents, "currency": "eur", "status": "open", "payment_status": "unpaid", "url": "https://checkout.stripe.test/demo"}
		switch r.URL.Path {
		case "/v1/checkout/sessions":
			if r.FormValue("line_items[0][price_data][unit_amount]") != fmt.Sprint(order.TotalCents) || r.Header.Get("Idempotency-Key") == "" {
				t.Error("wrong amount or idempotency")
			}
			metadata = checkoutJSON{"why_order": r.FormValue("metadata[why_order]"), "why_charge": r.FormValue("metadata[why_charge]")}
		case "/v1/checkout/sessions/cs_test_local":
			session["payment_status"] = "paid"
			session["status"] = "complete"
			session["payment_intent"] = "pi_test"
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		session["metadata"] = metadata
		_ = json.NewEncoder(w).Encode(session)
	}))
	defer server.Close()
	t.Setenv(prefix+"ODOO_URL", server.URL)
	transport := http.DefaultTransport
	http.DefaultTransport = server.Client().Transport
	defer func() { http.DefaultTransport = transport }()
	previous := stripe.GetBackend(stripe.APIBackend)
	stripe.SetBackend(stripe.APIBackend, stripe.GetBackendWithConfig(stripe.APIBackend, &stripe.BackendConfig{URL: stripe.String(server.URL), HTTPClient: server.Client()}))
	defer stripe.SetBackend(stripe.APIBackend, previous)
	var result checkoutJSON
	do("PUT", "/api/v1/menu/venues/"+id+"/checkout", token, checkoutJSON{"Mode": "stripe", "Fiscal": "odoo", "Country": "DE"}, &result)
	path := "/api/v1/public/menu-order/" + order.PublicToken + "/checkout"
	do("POST", path, "", checkoutJSON{"Action": "pay", "Kind": "full", "Parts": []int{0}, "Method": "Stripe", "Currency": "EUR", "Amount": order.TotalCents}, &result)
	mu.Lock()
	data, _ := json.Marshal(checkoutJSON{"type": "checkout.session.completed", "account": "acct_test", "data": checkoutJSON{"object": checkoutJSON{"id": "cs_test_local", "metadata": metadata}}})
	mu.Unlock()
	for _, secret := range []string{"wrong", "whsec_local", "whsec_local"} {
		req := httptest.NewRequest("POST", "/api/v1/public/menu-stripe", bytes.NewReader(data))
		req.Header.Set("Stripe-Signature", webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: data, Secret: secret}).Header)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if secret == "wrong" && rec.Code != 400 || secret != "wrong" && rec.Code != 204 {
			t.Fatalf("signature response %d", rec.Code)
		}
	}
	do("GET", path, "", nil, &result)
	mu.Lock()
	defer mu.Unlock()
	if hits != 1 || result["Reference"] != "INV-QA" {
		t.Fatalf("issuances %d, reference %v", hits, result["Reference"])
	}
}
