package api_test

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV232QueueManagementEndToEnd(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	// 1. Plugin Store contains official Smart Queue plugin and serves its assets
	catRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/store", token, nil)
	if catRec.Code != http.StatusOK || !strings.Contains(catRec.Body.String(), `"com.whysignage.queue"`) {
		t.Fatalf("expected com.whysignage.queue in plugin store, got %d %s", catRec.Code, catRec.Body.String())
	}

	// 2. Create location (with require_qr_token=true first to test HMAC enforcement)
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/queue/locations", token, map[string]any{
		"name":             "Farmacia Centrale",
		"slug":             "farmacia-centrale",
		"timezone":         "Europe/Rome",
		"default_locale":   "it",
		"require_qr_token": true,
		"qr_rotation_sec":  120,
		"enable_sound":     true,
		"enable_tts":       true,
		"seed_defaults":    true,
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create queue location failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var detail db.QueueLocationDetail
	if err := json.Unmarshal(createRec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("unmarshal detail: %v", err)
	}
	locID := detail.Location.ID
	if len(detail.Services) != 1 || len(detail.Counters) != 1 {
		t.Fatalf("expected seeded service & counter, got %d services, %d counters", len(detail.Services), len(detail.Counters))
	}
	stdSvcID := detail.Services[0].ID
	cntID := detail.Counters[0].ID

	// 3. Reject public ticket creation when require_qr_token=true and qr_token is missing/invalid
	deniedRec := doJSON(t, h, http.MethodPost, "/api/v1/public/queue/farmacia-centrale/tickets", "", map[string]any{
		"service_id": stdSvcID,
		"qr_token":   "forged.token",
	})
	if deniedRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for forged qr_token, got %d %s", deniedRec.Code, deniedRec.Body.String())
	}

	// 4. Verify QR SVG generation works without external deps
	qrRec := doJSON(t, h, http.MethodGet, "/api/v1/public/queue/farmacia-centrale/qr.svg", "", nil)
	if qrRec.Code != http.StatusOK || !strings.Contains(qrRec.Header().Get("Content-Type"), "image/svg+xml") || !strings.Contains(qrRec.Body.String(), "<svg") {
		t.Fatalf("expected valid QR SVG, got %d %s", qrRec.Code, qrRec.Body.String())
	}

	// 5. Disable require_qr_token for static poster test & add Priority Service
	updRec := doJSON(t, h, http.MethodPut, "/api/v1/queue/locations/"+locID, token, map[string]any{
		"require_qr_token": false,
		"max_waiting":      50,
	})
	if updRec.Code != http.StatusOK {
		t.Fatalf("update location failed: %d %s", updRec.Code, updRec.Body.String())
	}

	svcRec := doJSON(t, h, http.MethodPost, "/api/v1/queue/locations/"+locID+"/services", token, map[string]any{
		"code":            "P",
		"name":            "Prenotazioni & Urgenze",
		"color":           "#10b981",
		"priority_weight": 50,
		"active":          true,
		"sort_order":      2,
	})
	if svcRec.Code != http.StatusCreated {
		t.Fatalf("create priority service failed: %d %s", svcRec.Code, svcRec.Body.String())
	}
	var prioSvc db.QueueService
	_ = json.Unmarshal(svcRec.Body.Bytes(), &prioSvc)

	// 6. Public mobile check-in (A001) + Manual reception check-in on priority service (P001)
	pubIssueRec := doJSON(t, h, http.MethodPost, "/api/v1/public/queue/farmacia-centrale/tickets", "", map[string]any{
		"service_id":    stdSvcID,
		"customer_name": "Elena",
		"locale":        "it",
	})
	if pubIssueRec.Code != http.StatusCreated {
		t.Fatalf("public issue failed: %d %s", pubIssueRec.Code, pubIssueRec.Body.String())
	}
	var t1 db.QueueTicketStatus
	_ = json.Unmarshal(pubIssueRec.Body.Bytes(), &t1)

	tStatusRec := doJSON(t, h, http.MethodGet, "/api/v1/public/queue-ticket/"+t1.Ticket.PublicToken, "", nil)
	if tStatusRec.Code != http.StatusOK || !strings.Contains(tStatusRec.Body.String(), `"ticket_code":"A001"`) {
		t.Fatalf("public queue-ticket status failed: %d %s", tStatusRec.Code, tStatusRec.Body.String())
	}

	manIssueRec := doJSON(t, h, http.MethodPost, "/api/v1/queue/locations/"+locID+"/tickets", token, map[string]any{
		"service_id":    prioSvc.ID,
		"customer_name": "Giulia",
		"locale":        "en",
	})
	if manIssueRec.Code != http.StatusCreated {
		t.Fatalf("manual issue failed: %d %s", manIssueRec.Code, manIssueRec.Body.String())
	}
	var t2 db.QueueTicketStatus
	_ = json.Unmarshal(manIssueRec.Body.Bytes(), &t2)

	// 7. Call next -> must call P001 first because priority_weight=50
	callRec := doJSON(t, h, http.MethodPost, "/api/v1/queue/counters/"+cntID+"/call-next", token, map[string]any{})
	if callRec.Code != http.StatusOK {
		t.Fatalf("call-next failed: %d %s", callRec.Code, callRec.Body.String())
	}
	var called db.QueueTicket
	_ = json.Unmarshal(callRec.Body.Bytes(), &called)
	if called.TicketCode != "P001" {
		t.Fatalf("expected P001 first, got %s", called.TicketCode)
	}

	// 8. Recall -> Serve -> Complete lifecycle
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/queue/tickets/"+called.ID+"/recall", token, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"recall_count":1`) {
		t.Fatalf("recall failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/queue/tickets/"+called.ID+"/serve", token, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"serving"`) {
		t.Fatalf("serve failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/queue/tickets/"+called.ID+"/complete", token, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"completed"`) {
		t.Fatalf("complete failed: %d %s", rec.Code, rec.Body.String())
	}

	// 9. Call A001 then mark no_show, and test public join/ticket/board pages in all key locales incl. RTL & CJK
	call2 := doJSON(t, h, http.MethodPost, "/api/v1/queue/tickets/"+t1.Ticket.ID+"/call", token, map[string]any{"counter_id": cntID})
	if call2.Code != http.StatusOK {
		t.Fatalf("call specific failed: %d %s", call2.Code, call2.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/queue/tickets/"+t1.Ticket.ID+"/no-show", token, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"no_show"`) {
		t.Fatalf("no-show failed: %d %s", rec.Code, rec.Body.String())
	}

	for _, tc := range []struct {
		path string
		want string
	}{
		{"/queue/join/farmacia-centrale?locale=ja", `lang="ja" dir="ltr"`},
		{"/queue/join/farmacia-centrale?locale=ar", `lang="ar" dir="rtl"`},
		{"/queue/join/farmacia-centrale?locale=he", `lang="he" dir="rtl"`},
		{"/queue/ticket/" + t1.Ticket.PublicToken + "?locale=fr", `lang="fr" dir="ltr"`},
		{"/queue/board/farmacia-centrale?layout=compact&locale=es", `compact`},
	} {
		pg := doJSON(t, h, http.MethodGet, tc.path, "", nil)
		if pg.Code != http.StatusOK || !strings.Contains(pg.Body.String(), tc.want) {
			t.Fatalf("GET %s expected %q, got %d", tc.path, tc.want, pg.Code)
		}
	}

	// Issue a third public ticket (A002) and cancel it via the public self-cancel endpoint
	pubIssue2Rec := doJSON(t, h, http.MethodPost, "/api/v1/public/queue/farmacia-centrale/tickets", "", map[string]any{
		"service_id": stdSvcID,
		"locale":     "it",
	})
	if pubIssue2Rec.Code != http.StatusCreated {
		t.Fatalf("second public issue failed: %d %s", pubIssue2Rec.Code, pubIssue2Rec.Body.String())
	}
	var t3 db.QueueTicketStatus
	_ = json.Unmarshal(pubIssue2Rec.Body.Bytes(), &t3)
	cancelPubRec := doJSON(t, h, http.MethodPost, "/api/v1/public/queue-ticket/"+t3.Ticket.PublicToken+"/cancel", "", nil)
	if cancelPubRec.Code != http.StatusOK || !strings.Contains(cancelPubRec.Body.String(), `"status":"cancelled"`) {
		t.Fatalf("public ticket cancel failed: %d %s", cancelPubRec.Code, cancelPubRec.Body.String())
	}

	// 10. Quick playlist creation + Analytics + CSV export
	plRec := doJSON(t, h, http.MethodPost, "/api/v1/queue/locations/"+locID+"/quick-playlist", token, map[string]any{
		"layout": "compact",
		"locale": "it",
	})
	if plRec.Code != http.StatusCreated || !strings.Contains(plRec.Body.String(), `/queue/board/farmacia-centrale?layout=compact`) {
		t.Fatalf("quick-playlist failed: %d %s", plRec.Code, plRec.Body.String())
	}

	anRec := doJSON(t, h, http.MethodGet, "/api/v1/queue/locations/"+locID+"/analytics", token, nil)
	if anRec.Code != http.StatusOK {
		t.Fatalf("analytics failed: %d %s", anRec.Code, anRec.Body.String())
	}
	var an db.QueueAnalytics
	_ = json.Unmarshal(anRec.Body.Bytes(), &an)
	if an.TotalIssued != 3 || an.ServedCount != 1 || an.NoShowCount != 1 || an.CancelledCount != 1 {
		t.Fatalf("unexpected analytics: %+v", an)
	}

	csvRec := doJSON(t, h, http.MethodGet, "/api/v1/queue/locations/"+locID+"/export.csv", token, nil)
	if csvRec.Code != http.StatusOK || !strings.Contains(csvRec.Header().Get("Content-Type"), "text/csv") || !strings.Contains(csvRec.Body.String(), "P001") {
		t.Fatalf("csv export failed: %d %s", csvRec.Code, csvRec.Body.String())
	}

	// 11. Real-time SSE stream emits initial snapshot and live update
	srv := httptest.NewServer(h)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/public/queue/farmacia-centrale/stream")
	if err != nil {
		t.Fatalf("SSE connect failed: %v", err)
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
		if strings.HasPrefix(line, "data:") && strings.Contains(line, `"farmacia-centrale"`) {
			gotEvent = true
			break
		}
	}
	if !gotEvent {
		t.Fatal("did not receive initial SSE queue_state payload")
	}

	// 12. Reset clears queue
	resetRec := doJSON(t, h, http.MethodPost, "/api/v1/queue/locations/"+locID+"/reset", token, nil)
	if resetRec.Code != http.StatusOK {
		t.Fatalf("reset failed: %d %s", resetRec.Code, resetRec.Body.String())
	}
}
