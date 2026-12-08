package api_test

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV242QRSecurityOneTimePerScreenAndRevocableStatic(t *testing.T) {
	h, _, _ := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	// 1. Digital Menu: per-screen one-time QR, live SSE rotation, read-only browsing, race CAS, static revocation
	vRec := doJSON(t, h, http.MethodPost, "/api/v1/menu/venues", adminToken, map[string]any{
		"name":             "Bistro Sicuro",
		"slug":             "bistro-sicuro",
		"ordering_enabled": true,
		"order_qr_mode":    "one_time_display",
		"order_qr_ttl_sec": 180,
		"seed_defaults":    true,
	})
	if vRec.Code != http.StatusCreated {
		t.Fatalf("create venue failed: %d %s", vRec.Code, vRec.Body.String())
	}
	var venueDetail db.MenuVenueDetail
	_ = json.Unmarshal(vRec.Body.Bytes(), &venueDetail)
	venueID := venueDetail.Venue.ID
	itemID := venueDetail.Items[0].ID

	// Different monitors receive independent tokens
	qrA := doJSON(t, h, http.MethodGet, "/api/v1/public/menu/bistro-sicuro/qr.svg?table=T01&screen_id=scr-a", "", nil)
	qrB := doJSON(t, h, http.MethodGet, "/api/v1/public/menu/bistro-sicuro/qr.svg?table=T01&screen_id=scr-b", "", nil)
	tokA := qrA.Header().Get("X-WhySignage-QR-Token")
	tokB := qrB.Header().Get("X-WhySignage-QR-Token")
	if tokA == "" || tokB == "" || tokA == tokB {
		t.Fatalf("expected distinct per-screen tokens, got A=%q B=%q", tokA, tokB)
	}

	// Read-only menu page remains browsable without QR token or with spent token
	browseNoTok := doJSON(t, h, http.MethodGet, "/menu/bistro-sicuro", "", nil)
	if browseNoTok.Code != http.StatusOK || !strings.Contains(browseNoTok.Body.String(), "Bistro Sicuro") {
		t.Fatalf("expected public menu read-only browse 200, got %d", browseNoTok.Code)
	}

	// Ordering without token fails (403)
	unauthOrder := doJSON(t, h, http.MethodPost, "/api/v1/public/menu/bistro-sicuro/orders", "", map[string]any{
		"table_code": "T01",
		"items":      []map[string]any{{"item_id": itemID, "quantity": 1}},
	})
	if unauthOrder.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without QR token, got %d %s", unauthOrder.Code, unauthOrder.Body.String())
	}

	// Start real HTTP test server to verify live per-screen SSE rotation on claim
	ts := httptest.NewServer(h)
	defer func() {
		ts.CloseClientConnections()
		ts.Close()
	}()

	sseResp, err := http.Get(ts.URL + "/api/v1/public/qr-security/stream/menu_order/bistro-sicuro")
	if err != nil {
		t.Fatalf("connect qr-security sse: %v", err)
	}
	defer sseResp.Body.Close()

	sseCh := make(chan string, 8)
	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "data: ") && strings.Contains(line, `"screen_id":"scr-a"`) {
				sseCh <- strings.TrimPrefix(line, "data: ")
			}
		}
	}()

	// Claim tokA -> consumes QR for scanning user and rotates ONLY scr-a immediately
	claimRec := doJSON(t, h, http.MethodPost, "/api/v1/public/qr-token/claim", "", map[string]any{
		"scope":    "menu_order",
		"slug":     "bistro-sicuro",
		"qr_token": tokA,
	})
	if claimRec.Code != http.StatusOK {
		t.Fatalf("claim tokA failed: %d %s", claimRec.Code, claimRec.Body.String())
	}
	var claimBody struct {
		ClaimToken string `json:"claim_token"`
		ScreenID   string `json:"screen_id"`
	}
	_ = json.Unmarshal(claimRec.Body.Bytes(), &claimBody)
	if claimBody.ClaimToken == "" || claimBody.ScreenID != "scr-a" {
		t.Fatalf("unexpected claim payload: %+v", claimBody)
	}

	select {
	case evRaw := <-sseCh:
		if !strings.Contains(evRaw, `"screen_id":"scr-a"`) || !strings.Contains(evRaw, `"next_token":"qrt_`) {
			t.Fatalf("unexpected qr_rotated SSE payload: %s", evRaw)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for qr_rotated SSE event for scr-a")
	}

	// Second user scanning same QR screenshot fails (409 Conflict)
	claimReplay := doJSON(t, h, http.MethodPost, "/api/v1/public/qr-token/claim", "", map[string]any{
		"scope":    "menu_order",
		"slug":     "bistro-sicuro",
		"qr_token": tokA,
	})
	if claimReplay.Code != http.StatusConflict {
		t.Fatalf("expected 409 on QR replay claim, got %d %s", claimReplay.Code, claimReplay.Body.String())
	}

	// Claimed session allows strictly ONE order, then consumes claim_token
	ord1 := doJSON(t, h, http.MethodPost, "/api/v1/public/menu/bistro-sicuro/orders", "", map[string]any{
		"table_code":     "T01",
		"qr_claim_token": claimBody.ClaimToken,
		"items":          []map[string]any{{"item_id": itemID, "quantity": 1}},
	})
	if ord1.Code != http.StatusCreated {
		t.Fatalf("expected claimed order 201, got %d %s", ord1.Code, ord1.Body.String())
	}
	ordReplay := doJSON(t, h, http.MethodPost, "/api/v1/public/menu/bistro-sicuro/orders", "", map[string]any{
		"table_code":     "T01",
		"qr_claim_token": claimBody.ClaimToken,
		"items":          []map[string]any{{"item_id": itemID, "quantity": 1}},
	})
	if ordReplay.Code != http.StatusConflict {
		t.Fatalf("expected 409 reusing consumed claim_token, got %d %s", ordReplay.Code, ordReplay.Body.String())
	}

	// Screen B's independent token tokB is still valid; test 10-way concurrent race -> strictly 1 winner
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins, conflicts := 0, 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := doJSON(t, h, http.MethodPost, "/api/v1/public/menu/bistro-sicuro/orders", "", map[string]any{
				"table_code": "T02",
				"qr_token":   tokB,
				"items":      []map[string]any{{"item_id": itemID, "quantity": 1}},
			})
			mu.Lock()
			defer mu.Unlock()
			if r.Code == http.StatusCreated {
				wins++
			} else if r.Code == http.StatusConflict {
				conflicts++
			} else {
				t.Errorf("unexpected race status %d: %s", r.Code, r.Body.String())
			}
		}()
	}
	wg.Wait()
	if wins != 1 || conflicts != 9 {
		t.Fatalf("expected 1 winner and 9 conflicts in race, got wins=%d conflicts=%d", wins, conflicts)
	}

	// Switch menu to static_revocable and verify static QR works repeatedly until staff revokes it
	updStatic := doJSON(t, h, http.MethodPut, "/api/v1/menu/venues/"+venueID, adminToken, map[string]any{
		"order_qr_mode": "static_revocable",
	})
	if updStatic.Code != http.StatusOK {
		t.Fatalf("switch menu to static failed: %d %s", updStatic.Code, updStatic.Body.String())
	}
	var updVenue db.MenuVenue
	_ = json.Unmarshal(updStatic.Body.Bytes(), &updVenue)
	staticTok1 := updVenue.StaticAccessToken
	if staticTok1 == "" {
		t.Fatalf("expected static_access_token on venue")
	}
	for i := 0; i < 2; i++ {
		sr := doJSON(t, h, http.MethodPost, "/api/v1/public/menu/bistro-sicuro/orders", "", map[string]any{
			"table_code":   "T01",
			"static_token": staticTok1,
			"items":        []map[string]any{{"item_id": itemID, "quantity": 1}},
		})
		if sr.Code != http.StatusCreated {
			t.Fatalf("expected static token reuse #%d to succeed, got %d %s", i+1, sr.Code, sr.Body.String())
		}
	}
	rotMenu := doJSON(t, h, http.MethodPost, "/api/v1/menu/venues/"+venueID+"/rotate-static-token", adminToken, nil)
	if rotMenu.Code != http.StatusOK {
		t.Fatalf("rotate menu static token failed: %d %s", rotMenu.Code, rotMenu.Body.String())
	}
	var rotVenue db.MenuVenue
	_ = json.Unmarshal(rotMenu.Body.Bytes(), &rotVenue)
	if rotVenue.StaticAccessToken == "" || rotVenue.StaticAccessToken == staticTok1 {
		t.Fatalf("expected new menu static token, got %q", rotVenue.StaticAccessToken)
	}
	revokedOrd := doJSON(t, h, http.MethodPost, "/api/v1/public/menu/bistro-sicuro/orders", "", map[string]any{
		"table_code":   "T01",
		"static_token": staticTok1,
		"items":        []map[string]any{{"item_id": itemID, "quantity": 1}},
	})
	if revokedOrd.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone after menu static token revoked, got %d %s", revokedOrd.Code, revokedOrd.Body.String())
	}
	freshStaticOrd := doJSON(t, h, http.MethodPost, "/api/v1/public/menu/bistro-sicuro/orders", "", map[string]any{
		"table_code":   "T01",
		"static_token": rotVenue.StaticAccessToken,
		"items":        []map[string]any{{"item_id": itemID, "quantity": 1}},
	})
	if freshStaticOrd.Code != http.StatusCreated {
		t.Fatalf("expected new menu static token 201, got %d %s", freshStaticOrd.Code, freshStaticOrd.Body.String())
	}

	// 2. Smart Queue: single-use per screen vs revocable static token
	qRec := doJSON(t, h, http.MethodPost, "/api/v1/queue/locations", adminToken, map[string]any{
		"name":             "Cassa Sicura",
		"slug":             "cassa-sicura",
		"require_qr_token": true,
		"qr_security_mode": "one_time_display",
		"seed_defaults":    true,
	})
	if qRec.Code != http.StatusCreated {
		t.Fatalf("create queue failed: %d %s", qRec.Code, qRec.Body.String())
	}
	var qDet db.QueueLocationDetail
	_ = json.Unmarshal(qRec.Body.Bytes(), &qDet)
	qLocID := qDet.Location.ID
	qSvcID := qDet.Services[0].ID

	qSVG := doJSON(t, h, http.MethodGet, "/api/v1/public/queue/cassa-sicura/qr.svg?screen_id=q-mon-1", "", nil)
	qTok := qSVG.Header().Get("X-WhySignage-QR-Token")
	if qTok == "" {
		t.Fatalf("expected queue one-time token header")
	}
	tkt1 := doJSON(t, h, http.MethodPost, "/api/v1/public/queue/cassa-sicura/tickets", "", map[string]any{
		"service_id": qSvcID,
		"qr_token":   qTok,
	})
	if tkt1.Code != http.StatusCreated {
		t.Fatalf("queue ticket with valid token failed: %d %s", tkt1.Code, tkt1.Body.String())
	}
	tktReplay := doJSON(t, h, http.MethodPost, "/api/v1/public/queue/cassa-sicura/tickets", "", map[string]any{
		"service_id": qSvcID,
		"qr_token":   qTok,
	})
	if tktReplay.Code != http.StatusConflict {
		t.Fatalf("expected 409 replaying queue QR token, got %d %s", tktReplay.Code, tktReplay.Body.String())
	}

	// Switch queue to static_revocable and revoke
	updQ := doJSON(t, h, http.MethodPut, "/api/v1/queue/locations/"+qLocID, adminToken, map[string]any{
		"qr_security_mode": "static_revocable",
	})
	if updQ.Code != http.StatusOK {
		t.Fatalf("switch queue to static failed: %d %s", updQ.Code, updQ.Body.String())
	}
	var qUpdated db.QueueLocationDetail
	_ = json.Unmarshal(updQ.Body.Bytes(), &qUpdated)
	qStatic1 := qUpdated.Location.StaticAccessToken
	if qStatic1 == "" {
		t.Fatalf("expected queue static_access_token")
	}
	rotQRec := doJSON(t, h, http.MethodPost, "/api/v1/queue/locations/"+qLocID+"/rotate-static-token", adminToken, nil)
	if rotQRec.Code != http.StatusOK {
		t.Fatalf("rotate queue static token failed: %d %s", rotQRec.Code, rotQRec.Body.String())
	}
	var rotQ db.QueueLocation
	_ = json.Unmarshal(rotQRec.Body.Bytes(), &rotQ)
	if rotQ.StaticAccessToken == "" || rotQ.StaticAccessToken == qStatic1 {
		t.Fatalf("expected new rotated queue static token, got %q", rotQ.StaticAccessToken)
	}
	qRevoked := doJSON(t, h, http.MethodPost, "/api/v1/public/queue/cassa-sicura/tickets", "", map[string]any{
		"service_id":   qSvcID,
		"static_token": qStatic1,
	})
	if qRevoked.Code != http.StatusGone {
		t.Fatalf("expected 410 on revoked queue static token, got %d %s", qRevoked.Code, qRevoked.Body.String())
	}
	qNewStatic := doJSON(t, h, http.MethodPost, "/api/v1/public/queue/cassa-sicura/tickets", "", map[string]any{
		"service_id":   qSvcID,
		"static_token": rotQ.StaticAccessToken,
	})
	if qNewStatic.Code != http.StatusCreated {
		t.Fatalf("expected 201 on new queue static token, got %d %s", qNewStatic.Code, qNewStatic.Body.String())
	}

	// 3. QR Hub: static persists across destination edits until staff rotates short_code; one_time_display single-use
	qrStaticRec := doJSON(t, h, http.MethodPost, "/api/v1/qr/campaigns", adminToken, map[string]any{
		"name":        "Volantino Statico",
		"short_code":  "flyer-242",
		"target_type": "url",
		"target_url":  "https://example.org/promo-v1",
		"qr_mode":     "static_revocable",
	})
	if qrStaticRec.Code != http.StatusCreated {
		t.Fatalf("create static QR campaign failed: %d %s", qrStaticRec.Code, qrStaticRec.Body.String())
	}
	var campStatic db.QRCampaign
	_ = json.Unmarshal(qrStaticRec.Body.Bytes(), &campStatic)

	// Edit destination without changing short_code -> static QR still resolves seamlessly
	_ = doJSON(t, h, http.MethodPut, "/api/v1/qr/campaigns/"+campStatic.ID, adminToken, map[string]any{
		"target_url": "https://example.org/promo-v2",
	})
	if res := doJSON(t, h, http.MethodGet, "/q/flyer-242", "", nil); res.Code != http.StatusFound || res.Header().Get("Location") != "https://example.org/promo-v2" {
		t.Fatalf("expected static QR to resolve updated URL, got %d loc=%q", res.Code, res.Header().Get("Location"))
	}
	if res := doJSON(t, h, http.MethodGet, "/q/flyer-242", "", nil); res.Code != http.StatusFound {
		t.Fatalf("expected static QR second scan 302, got %d", res.Code)
	}

	// Staff revokes/rotates short_code -> old short_code stops working (404), new code works (302)
	rotCampRec := doJSON(t, h, http.MethodPost, "/api/v1/qr/campaigns/"+campStatic.ID+"/rotate-code", adminToken, nil)
	if rotCampRec.Code != http.StatusOK {
		t.Fatalf("rotate campaign short_code failed: %d %s", rotCampRec.Code, rotCampRec.Body.String())
	}
	var rotCamp db.QRCampaign
	_ = json.Unmarshal(rotCampRec.Body.Bytes(), &rotCamp)
	if rotCamp.ShortCode == "" || rotCamp.ShortCode == "flyer-242" || rotCamp.RevokedVersion < 2 {
		t.Fatalf("expected rotated short_code & incremented version, got %+v", rotCamp)
	}
	if oldRes := doJSON(t, h, http.MethodGet, "/q/flyer-242", "", nil); oldRes.Code != http.StatusNotFound {
		t.Fatalf("expected revoked short_code 404, got %d", oldRes.Code)
	}
	if newRes := doJSON(t, h, http.MethodGet, "/q/"+rotCamp.ShortCode, "", nil); newRes.Code != http.StatusFound {
		t.Fatalf("expected new rotated short_code 302, got %d", newRes.Code)
	}

	// One-time QR Hub campaign
	qrOneRec := doJSON(t, h, http.MethodPost, "/api/v1/qr/campaigns", adminToken, map[string]any{
		"name":        "Coupon Monouso Monitor",
		"short_code":  "otp-242",
		"target_type": "url",
		"target_url":  "https://example.org/vip-pass",
		"qr_mode":     "one_time_display",
	})
	if qrOneRec.Code != http.StatusCreated {
		t.Fatalf("create one-time QR failed: %d %s", qrOneRec.Code, qrOneRec.Body.String())
	}
	otpSVG := doJSON(t, h, http.MethodGet, "/api/v1/public/qr/otp-242/qr.svg?screen_id=otp-scr-1", "", nil)
	otpTok := otpSVG.Header().Get("X-WhySignage-QR-Token")
	if otpTok == "" {
		t.Fatalf("expected one-time QR Hub token header")
	}
	if ok1 := doJSON(t, h, http.MethodGet, "/q/otp-242?qt="+otpTok, "", nil); ok1.Code != http.StatusFound {
		t.Fatalf("expected first one-time QR scan 302, got %d %s", ok1.Code, ok1.Body.String())
	}
	if rep := doJSON(t, h, http.MethodGet, "/q/otp-242?qt="+otpTok, "", nil); rep.Code != http.StatusConflict {
		t.Fatalf("expected 409 on replay of one-time QR Hub token, got %d %s", rep.Code, rep.Body.String())
	}

	// 4. Room Signage & Auto-Localizer enforce single-use QR tokens
	rmRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/rooms", adminToken, map[string]any{
		"name":            "Boardroom 242",
		"slug":            "boardroom-242",
		"qr_instant_book": true,
		"qr_mode":         "one_time_display",
	})
	if rmRec.Code != http.StatusCreated {
		t.Fatalf("create room failed: %d %s", rmRec.Code, rmRec.Body.String())
	}
	if badBook := doJSON(t, h, http.MethodPost, "/api/v1/public/ops/rooms/boardroom-242/book", "", map[string]any{"duration_min": 15}); badBook.Code != http.StatusForbidden {
		t.Fatalf("expected 403 booking without QR token, got %d", badBook.Code)
	}
	rmSVG := doJSON(t, h, http.MethodGet, "/api/v1/public/ops/rooms/boardroom-242/qr.svg?screen_id=rm-1", "", nil)
	rmTok := rmSVG.Header().Get("X-WhySignage-QR-Token")
	if goodBook := doJSON(t, h, http.MethodPost, "/api/v1/public/ops/rooms/boardroom-242/book", "", map[string]any{"duration_min": 15, "qr_token": rmTok}); goodBook.Code != http.StatusCreated {
		t.Fatalf("expected 201 booking with valid QR token, got %d %s", goodBook.Code, goodBook.Body.String())
	}
	if repBook := doJSON(t, h, http.MethodPost, "/api/v1/public/ops/rooms/boardroom-242/book", "", map[string]any{"duration_min": 15, "qr_token": rmTok}); repBook.Code != http.StatusConflict {
		t.Fatalf("expected 409 replaying room booking QR token, got %d", repBook.Code)
	}

	locRec := doJSON(t, h, http.MethodPost, "/api/v1/adv/localizer", adminToken, map[string]any{
		"name":                "Welcome 242",
		"slug":                "welcome-242",
		"source_locale":       "en",
		"target_locales":      []string{"it", "en"},
		"source_title":        "Welcome",
		"source_body":         "Hello",
		"qr_switcher_enabled": true,
		"qr_mode":             "one_time_display",
	})
	if locRec.Code != http.StatusCreated {
		t.Fatalf("create localizer failed: %d %s", locRec.Code, locRec.Body.String())
	}
	if badSw := doJSON(t, h, http.MethodPost, "/api/v1/public/adv/localizer/welcome-242/switch", "", map[string]any{"locale": "it"}); badSw.Code != http.StatusForbidden {
		t.Fatalf("expected 403 switching localizer without QR token, got %d", badSw.Code)
	}
	locSVG := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/localizer/welcome-242/qr.svg?screen_id=loc-1", "", nil)
	locTok := locSVG.Header().Get("X-WhySignage-QR-Token")
	if goodSw := doJSON(t, h, http.MethodPost, "/api/v1/public/adv/localizer/welcome-242/switch", "", map[string]any{"locale": "it", "qr_token": locTok}); goodSw.Code != http.StatusOK {
		t.Fatalf("expected 200 switching localizer with valid QR token, got %d %s", goodSw.Code, goodSw.Body.String())
	}
	if repSw := doJSON(t, h, http.MethodPost, "/api/v1/public/adv/localizer/welcome-242/switch", "", map[string]any{"locale": "en", "qr_token": locTok}); repSw.Code != http.StatusConflict {
		t.Fatalf("expected 409 replaying localizer QR token, got %d", repSw.Code)
	}
}
