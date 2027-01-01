package api_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func uploadMenuTestSVG(t *testing.T, h http.Handler, token, name, body string) db.MediaAsset {
	t.Helper()
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, err := mw.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte(body))
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media", &mpBuf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload media failed: %d %s", rec.Code, rec.Body.String())
	}
	var m db.MediaAsset
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("decode uploaded media: %v", err)
	}
	return m
}

func TestV233DigitalMenuEndToEnd(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	// 1. Plugin Store contains Smart Digital Menu
	catRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/store", token, nil)
	if catRec.Code != http.StatusOK || !strings.Contains(catRec.Body.String(), `"com.whysignage.menu"`) {
		t.Fatalf("expected com.whysignage.menu in store, got %d %s", catRec.Code, catRec.Body.String())
	}

	// Upload one linked image and one unrelated image to verify scoped public media access
	linkedAsset := uploadMenuTestSVG(t, h, token, "dish.svg", `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`)
	unlinkedAsset := uploadMenuTestSVG(t, h, token, "secret.svg", `<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20"></svg>`)

	// 2. Create Menu Venue with seeded defaults
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/menu/venues", token, map[string]any{
		"name":             "Osteria Moderno",
		"slug":             "osteria-moderno",
		"currency":         "EUR",
		"default_locale":   "it",
		"ordering_enabled": true,
		"seed_defaults":    true,
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create menu venue failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var detail db.MenuVenueDetail
	if err := json.Unmarshal(createRec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("unmarshal detail: %v", err)
	}
	venueID := detail.Venue.ID
	if len(detail.Items) < 2 || len(detail.Categories) < 2 || len(detail.Tables) < 2 {
		t.Fatalf("expected seeded venue defaults, got %+v", detail)
	}

	// Attach linked CAS image to SPEC-01 item & toggle featured
	firstItem := detail.Items[0]
	for _, cand := range detail.Items {
		if cand.SKU == "SPEC-01" {
			firstItem = cand
			break
		}
	}
	updItemRec := doJSON(t, h, http.MethodPut, "/api/v1/menu/items/"+firstItem.ID, token, map[string]any{
		"image_media_id": linkedAsset.ID,
		"featured":       true,
	})
	if updItemRec.Code != http.StatusOK {
		t.Fatalf("update item failed: %d %s", updItemRec.Code, updItemRec.Body.String())
	}

	// 3. Public QR SVG (download attachment & table query param) + scoped media access check
	qrRec := doJSON(t, h, http.MethodGet, "/api/v1/public/menu/osteria-moderno/qr.svg?table=T01&download=1", "", nil)
	if qrRec.Code != http.StatusOK || !strings.Contains(qrRec.Header().Get("Content-Disposition"), "menu-osteria-moderno-t01.svg") || !strings.Contains(qrRec.Body.String(), "<svg") {
		t.Fatalf("expected downloadable table QR SVG, got %d disp=%q", qrRec.Code, qrRec.Header().Get("Content-Disposition"))
	}

	okMediaRec := doJSON(t, h, http.MethodGet, "/api/v1/public/menu/osteria-moderno/media/"+linkedAsset.ID, "", nil)
	if okMediaRec.Code != http.StatusOK {
		t.Fatalf("expected linked menu image 200, got %d %s", okMediaRec.Code, okMediaRec.Body.String())
	}
	denyMediaRec := doJSON(t, h, http.MethodGet, "/api/v1/public/menu/osteria-moderno/media/"+unlinkedAsset.ID, "", nil)
	if denyMediaRec.Code != http.StatusNotFound {
		t.Fatalf("expected unlinked media 404, got %d", denyMediaRec.Code)
	}

	// 4. Create promo code & submit public table order
	promoRec := doJSON(t, h, http.MethodPost, "/api/v1/menu/venues/"+venueID+"/promotions", token, map[string]any{
		"name":               "Sconto Tavolo 10%",
		"promo_code":         "VIP10",
		"discount_type":      "percent",
		"discount_value":     10,
		"applies_to":         "all",
		"highlight_on_board": true,
		"active":             true,
	})
	if promoRec.Code != http.StatusCreated {
		t.Fatalf("create promotion failed: %d %s", promoRec.Code, promoRec.Body.String())
	}

	ordQRRec := doJSON(t, h, http.MethodGet, "/api/v1/public/menu/osteria-moderno/qr.svg?table=T01&screen_id=scr-t1", "", nil)
	if ordQRRec.Code != http.StatusOK || ordQRRec.Header().Get("X-WhySignage-QR-Token") == "" {
		t.Fatalf("expected one-time menu QR token header, got %d hdr=%q", ordQRRec.Code, ordQRRec.Header().Get("X-WhySignage-QR-Token"))
	}
	ordRec := doJSON(t, h, http.MethodPost, "/api/v1/public/menu/osteria-moderno/orders", "", map[string]any{
		"table_code":    "T01",
		"customer_name": "Luca",
		"promo_code":    "vip10",
		"locale":        "it",
		"qr_token":      ordQRRec.Header().Get("X-WhySignage-QR-Token"),
		"items": []map[string]any{
			{"item_id": firstItem.ID, "quantity": 2, "notes": "senza pepe"},
		},
	})
	if ordRec.Code != http.StatusCreated {
		t.Fatalf("public order create failed: %d %s", ordRec.Code, ordRec.Body.String())
	}
	var createdOrder db.MenuOrder
	if err := json.Unmarshal(ordRec.Body.Bytes(), &createdOrder); err != nil {
		t.Fatalf("unmarshal order: %v", err)
	}
	// firstItem seeded at 1500 promo price -> 2 * 1500 = 3000 - 10% (300) = 2700
	if createdOrder.OrderCode != "#001" || createdOrder.DiscountCents != 300 || createdOrder.TotalCents != 2700 {
		t.Fatalf("unexpected order totals: %+v", createdOrder)
	}

	// Public order status JSON endpoint
	stRec := doJSON(t, h, http.MethodGet, "/api/v1/public/menu-order/"+createdOrder.PublicToken, "", nil)
	if stRec.Code != http.StatusOK || !strings.Contains(stRec.Body.String(), `"#001"`) {
		t.Fatalf("public menu-order status failed: %d %s", stRec.Code, stRec.Body.String())
	}

	// 5. Track table delivery item-by-item + manual discount + paid status
	del1 := doJSON(t, h, http.MethodPost, "/api/v1/menu/order-items/"+createdOrder.Items[0].ID+"/deliver", token, map[string]any{"delta": 1})
	if del1.Code != http.StatusOK || !strings.Contains(del1.Body.String(), `"delivered_qty":1`) {
		t.Fatalf("partial delivery failed: %d %s", del1.Code, del1.Body.String())
	}
	del2 := doJSON(t, h, http.MethodPost, "/api/v1/menu/order-items/"+createdOrder.Items[0].ID+"/deliver", token, map[string]any{"deliver_all": true})
	if del2.Code != http.StatusOK || !strings.Contains(del2.Body.String(), `"status":"served"`) {
		t.Fatalf("complete delivery failed: %d %s", del2.Code, del2.Body.String())
	}

	discRec := doJSON(t, h, http.MethodPost, "/api/v1/menu/orders/"+createdOrder.ID+"/discount", token, map[string]any{
		"discount_cents": 500,
		"label":          "Sconto Fedeltà",
	})
	if discRec.Code != http.StatusOK || !strings.Contains(discRec.Body.String(), `"total_cents":2500`) {
		t.Fatalf("manual discount failed: %d %s", discRec.Code, discRec.Body.String())
	}

	paidRec := doJSON(t, h, http.MethodPost, "/api/v1/menu/orders/"+createdOrder.ID+"/status", token, map[string]any{"status": "paid"})
	if paidRec.Code != http.StatusOK || !strings.Contains(paidRec.Body.String(), `"payment_status":"paid"`) {
		t.Fatalf("mark paid failed: %d %s", paidRec.Code, paidRec.Body.String())
	}

	for _, path := range []string{"/menu/order/", "/api/v1/public/menu-order/"} {
		rec := doJSON(t, h, http.MethodGet, path+createdOrder.PublicToken, "", nil)
		if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "mst_") {
			t.Fatalf("public receipt must be private and omit venue credentials: %s", path)
		}
	}
	stream := doJSON(t, h, http.MethodGet, "/api/v1/public/menu-order/"+createdOrder.PublicToken+"/stream", "", nil)
	if stream.Code != http.StatusNoContent {
		t.Fatalf("paid stream status: %d", stream.Code)
	}

	// 6. Verify Public Pages (regular, website iframe ?embed=1 headers, board featured, order tracker, RTL)
	embedPg := doJSON(t, h, http.MethodGet, "/menu/osteria-moderno?embed=1&table=T01&locale=it", "", nil)
	if embedPg.Code != http.StatusOK || !strings.Contains(embedPg.Header().Get("Content-Security-Policy"), "frame-ancestors *") || embedPg.Header().Get("X-Frame-Options") != "" {
		t.Fatalf("expected embeddable CSP and omitted X-Frame-Options, got code=%d csp=%q xfo=%q",
			embedPg.Code, embedPg.Header().Get("Content-Security-Policy"), embedPg.Header().Get("X-Frame-Options"))
	}

	for _, tc := range []struct {
		path string
		want string
	}{
		{"/menu/osteria-moderno?locale=ar", `lang="ar" dir="rtl"`},
		{"/menu/osteria-moderno?locale=ja", `lang="ja" dir="ltr"`},
		{"/menu/board/osteria-moderno?mode=featured&locale=es", `Osteria Moderno`},
		{"/menu/order/" + createdOrder.PublicToken + "?locale=fr", `lang="fr" dir="ltr"`},
	} {
		pg := doJSON(t, h, http.MethodGet, tc.path, "", nil)
		if pg.Code != http.StatusOK || !strings.Contains(pg.Body.String(), tc.want) {
			t.Fatalf("GET %s expected %q, got %d", tc.path, tc.want, pg.Code)
		}
	}

	// 7. Quick Playlist, Analytics & CSV export
	plRec := doJSON(t, h, http.MethodPost, "/api/v1/menu/venues/"+venueID+"/quick-playlist", token, map[string]any{
		"mode":   "featured",
		"layout": "compact",
		"locale": "it",
	})
	if plRec.Code != http.StatusCreated || !strings.Contains(plRec.Body.String(), `/menu/board/osteria-moderno`) {
		t.Fatalf("quick-playlist failed: %d %s", plRec.Code, plRec.Body.String())
	}

	anRec := doJSON(t, h, http.MethodGet, "/api/v1/menu/venues/"+venueID+"/analytics", token, nil)
	if anRec.Code != http.StatusOK || !strings.Contains(anRec.Body.String(), `"net_cents":2500`) {
		t.Fatalf("analytics failed: %d %s", anRec.Code, anRec.Body.String())
	}

	csvRec := doJSON(t, h, http.MethodGet, "/api/v1/menu/venues/"+venueID+"/export.csv", token, nil)
	if csvRec.Code != http.StatusOK || !strings.Contains(csvRec.Header().Get("Content-Type"), "text/csv") || !strings.Contains(csvRec.Body.String(), "#001") {
		t.Fatalf("csv export failed: %d %s", csvRec.Code, csvRec.Body.String())
	}

	// 8. Real-time SSE stream on menu board
	srv := httptest.NewServer(h)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/public/menu/osteria-moderno/stream")
	if err != nil {
		t.Fatalf("menu SSE connect failed: %v", err)
	}
	defer resp.Body.Close()

	reader := bufio.NewReader(resp.Body)
	gotEvent := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		if strings.HasPrefix(line, "data:") && strings.Contains(line, `"osteria-moderno"`) {
			gotEvent = true
			break
		}
	}
	if !gotEvent {
		t.Fatal("did not receive initial SSE menu_state payload")
	}
}
