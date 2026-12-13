package api_test

import (
	"archive/zip"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func buildMinimalXLSXBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	sstXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="4" uniqueCount="4">
  <si><t>prodotto</t></si>
  <si><t>prezzo</t></si>
  <si><t>stato</t></si>
  <si><t>Espresso</t></si>
</sst>`
	sheetXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c></row>
    <row r="2"><c r="A2" t="s"><v>3</v></c><c r="B2" t="inlineStr"><is><t>1.40</t></is></c><c r="C2" t="inlineStr"><is><t>Disponibile</t></is></c></row>
  </sheetData>
</worksheet>`

	for name, content := range map[string]string{
		"xl/sharedStrings.xml":     sstXML,
		"xl/worksheets/sheet1.xml": sheetXML,
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create xlsx zip entry %s: %v", name, err)
		}
		_, _ = io.WriteString(w, content)
	}
	_ = zw.Close()
	return buf.Bytes()
}

func TestV238OperationalSuiteEndToEnd(t *testing.T) {
	srv, repo, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "v238 Offline Display")

	proxyStatusCode := http.StatusOK
	xlsxPayload := buildMinimalXLSXBytes(t)

	srv.SetOpsHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			u := r.URL.String()
			switch {
			case strings.Contains(u, "/sheets/menu.csv"):
				csvBody := "titolo,prezzo,stato,sconto\nLatte,2.50,Disponibile,10\nMuffin,3.00,Esaurito,0\nCroissant,1.80,Disponibile,0\n"
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/csv"}},
					Body:       io.NopCloser(strings.NewReader(csvBody)),
				}, nil
			case strings.Contains(u, "/sheets/list.xlsx"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"}},
					Body:       io.NopCloser(bytes.NewReader(xlsxPayload)),
				}, nil
			case strings.Contains(u, "/grafana/d/ops"):
				if proxyStatusCode == http.StatusUnauthorized {
					return &http.Response{
						StatusCode: http.StatusUnauthorized,
						Header:     http.Header{"Content-Type": []string{"text/plain"}},
						Body:       io.NopCloser(strings.NewReader("session expired")),
					}, nil
				}
				if r.Header.Get("Authorization") != "Bearer secret-grafana-123" {
					return &http.Response{
						StatusCode: http.StatusForbidden,
						Body:       io.NopCloser(strings.NewReader("missing auth")),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header: http.Header{
						"Content-Type":            []string{"text/html"},
						"X-Frame-Options":         []string{"DENY"},
						"Content-Security-Policy": []string{"frame-ancestors 'none'"},
					},
					Body: io.NopCloser(strings.NewReader("<html><body>Grafana KPI OK</body></html>")),
				}, nil
			case strings.Contains(u, "/cal/room.ics"):
				now := time.Now().UTC()
				st := now.Add(-10 * time.Minute).Format("20060102T150405Z")
				en := now.Add(20 * time.Minute).Format("20060102T150405Z")
				ics := fmt.Sprintf("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:ics-ev-1\r\nSUMMARY:Board Confidential Budget\r\nDTSTART:%s\r\nDTEND:%s\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n", st, en)
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/calendar"}},
					Body:       io.NopCloser(strings.NewReader(ics)),
				}, nil
			case strings.Contains(u, "/reviews/feed.json"):
				revJSON := `{"reviews":[{"id":"g1","author_name":"Marco B.","rating":5,"text":"Servizio impeccabile e veloce"},{"id":"g2","author_name":"Luca T.","rating":2,"text":"Troppo rumore"},{"id":"g3","author_name":"Sara V.","rating":4,"text":"Ottimo caffè, spamword da escludere"}]}`
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(revJSON)),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Body:       io.NopCloser(strings.NewReader("not mocked: " + u)),
				}, nil
			}
		}),
	})

	// 1. Entitlements: Self-Hosted unlocks all 16 features; Cloud Starter gates Business/Enterprise with 402
	entRec := doJSON(t, h, http.MethodGet, "/api/v1/entitlements", adminToken, nil)
	if entRec.Code != http.StatusOK || !strings.Contains(entRec.Body.String(), `"deployment_mode":"self_hosted"`) {
		t.Fatalf("expected self_hosted default entitlements, got %d %s", entRec.Code, entRec.Body.String())
	}

	cloudStarter := doJSON(t, h, http.MethodPut, "/api/v1/entitlements", adminToken, map[string]any{
		"deployment_mode": "cloud",
		"plan_tier":       "starter",
		"active_addons":   []string{},
	})
	if cloudStarter.Code != http.StatusOK {
		t.Fatalf("switch to cloud starter failed: %d", cloudStarter.Code)
	}
	gatedProxy := doJSON(t, h, http.MethodPost, "/api/v1/ops/auth-proxies", adminToken, map[string]any{
		"name":       "Blocked Proxy",
		"target_url": "https://93.184.216.34/grafana/d/ops",
		"secret":     "tok",
	})
	if gatedProxy.Code != http.StatusPaymentRequired || !strings.Contains(gatedProxy.Body.String(), `"upgrade_required":true`) {
		t.Fatalf("expected 402 Payment Required on cloud starter for auth-dashboard-proxy, got %d %s", gatedProxy.Code, gatedProxy.Body.String())
	}

	// Switch back to self_hosted -> 100% unlocked
	backSH := doJSON(t, h, http.MethodPut, "/api/v1/entitlements", adminToken, map[string]any{
		"deployment_mode": "self_hosted",
		"plan_tier":       "free_selfhosted",
	})
	if backSH.Code != http.StatusOK {
		t.Fatalf("switch back to self_hosted failed: %d", backSH.Code)
	}

	// 2. sheets-sync: SSRF blocked + CSV out-of-stock + conditional rule + SHA-256 unchanged + XLSX parse
	ssrfSheet := doJSON(t, h, http.MethodPost, "/api/v1/ops/sheets", adminToken, map[string]any{
		"name":       "SSRF",
		"source_url": "http://127.0.0.1/secret.csv",
	})
	if ssrfSheet.Code != http.StatusBadRequest {
		t.Fatalf("expected SSRF loopback source_url rejected with 400, got %d", ssrfSheet.Code)
	}

	sheetRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/sheets", adminToken, map[string]any{
		"name":              "Menu Bar Live",
		"slug":              "menu-bar-live",
		"source_url":        "https://93.184.216.34/sheets/menu.csv",
		"source_format":     "csv",
		"hide_out_of_stock": true,
		"stock_column":      "stato",
		"conditional_rules": []map[string]any{
			{"column": "sconto", "operator": "gt", "value": 0, "highlight_color": "#b91c1c", "badge": "PROMO"},
		},
	})
	if sheetRec.Code != http.StatusCreated {
		t.Fatalf("create sheet failed: %d %s", sheetRec.Code, sheetRec.Body.String())
	}
	var createdSheet db.OpsSheetsFeed
	_ = json.Unmarshal(sheetRec.Body.Bytes(), &createdSheet)

	sync1 := doJSON(t, h, http.MethodPost, "/api/v1/ops/sheets/"+createdSheet.ID+"/sync", adminToken, nil)
	if sync1.Code != http.StatusOK || !strings.Contains(sync1.Body.String(), `"changed":true`) || !strings.Contains(sync1.Body.String(), `"row_count":2`) {
		t.Fatalf("expected changed=true row_count=2 (Esaurito filtered), got %d %s", sync1.Code, sync1.Body.String())
	}
	if !strings.Contains(sync1.Body.String(), `"_highlight_color":"#b91c1c"`) {
		t.Fatalf("expected conditional highlight rule applied: %s", sync1.Body.String())
	}
	sync2 := doJSON(t, h, http.MethodPost, "/api/v1/ops/sheets/"+createdSheet.ID+"/sync", adminToken, nil)
	if sync2.Code != http.StatusOK || !strings.Contains(sync2.Body.String(), `"changed":false`) {
		t.Fatalf("expected unchanged second sync SHA-256 short-circuit, got %s", sync2.Body.String())
	}

	xlsxRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/sheets", adminToken, map[string]any{
		"name":          "Excel Listino",
		"slug":          "excel-listino",
		"source_url":    "https://93.184.216.34/sheets/list.xlsx",
		"source_format": "xlsx",
	})
	if xlsxRec.Code != http.StatusCreated {
		t.Fatalf("create xlsx sheet failed: %d", xlsxRec.Code)
	}
	var createdXLSX db.OpsSheetsFeed
	_ = json.Unmarshal(xlsxRec.Body.Bytes(), &createdXLSX)
	syncXLSX := doJSON(t, h, http.MethodPost, "/api/v1/ops/sheets/"+createdXLSX.ID+"/sync", adminToken, nil)
	if syncXLSX.Code != http.StatusOK || !strings.Contains(syncXLSX.Body.String(), "Espresso") {
		t.Fatalf("expected XLSX parsed Espresso row, got %d %s", syncXLSX.Code, syncXLSX.Body.String())
	}

	// 3. auth-dashboard-proxy: AES-256-GCM vault never leaks, X-Frame-Options stripped, 401 snapshot fallback
	proxyRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/auth-proxies", adminToken, map[string]any{
		"name":                "Grafana KPI",
		"slug":                "grafana-kpi",
		"target_url":          "https://93.184.216.34/grafana/d/ops",
		"auth_type":           "bearer",
		"secret":              "secret-grafana-123",
		"strip_frame_headers": true,
	})
	if proxyRec.Code != http.StatusCreated {
		t.Fatalf("create auth proxy failed: %d %s", proxyRec.Code, proxyRec.Body.String())
	}
	if strings.Contains(proxyRec.Body.String(), "secret-grafana-123") {
		t.Fatalf("plaintext secret must never appear in API response")
	}
	var createdProxy db.OpsAuthProxy
	_ = json.Unmarshal(proxyRec.Body.Bytes(), &createdProxy)

	tokRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/auth-proxies/"+createdProxy.ID+"/token", adminToken, nil)
	var tokResp struct {
		ProxyPath string `json:"proxy_path"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &tokResp)
	fetchProxy := doJSON(t, h, http.MethodGet, tokResp.ProxyPath, "", nil)
	if fetchProxy.Code != http.StatusOK || !strings.Contains(fetchProxy.Body.String(), "Grafana KPI OK") {
		t.Fatalf("expected proxy fetch OK, got %d %s", fetchProxy.Code, fetchProxy.Body.String())
	}
	if fetchProxy.Header().Get("X-Frame-Options") != "" || fetchProxy.Header().Get("X-Content-SHA256") == "" {
		t.Fatalf("expected X-Frame-Options stripped and X-Content-SHA256 set, got headers %+v", fetchProxy.Header())
	}

	pngB64 := base64.StdEncoding.EncodeToString(makeTinyTestPNG(16, 16, color.RGBA{R: 10, G: 20, B: 30, A: 255}))
	snapUp := doJSON(t, h, http.MethodPost, "/api/v1/ops/auth-proxies/"+createdProxy.ID+"/snapshot", adminToken, map[string]any{
		"snapshot_b64": pngB64,
	})
	if snapUp.Code != http.StatusOK {
		t.Fatalf("snapshot upload failed: %d %s", snapUp.Code, snapUp.Body.String())
	}
	proxyStatusCode = http.StatusUnauthorized
	fetchFallback := doJSON(t, h, http.MethodGet, tokResp.ProxyPath, "", nil)
	if fetchFallback.Code != http.StatusOK || fetchFallback.Header().Get("X-WhySignage-Fallback") != "snapshot" {
		t.Fatalf("expected 401 snapshot fallback, got %d headers=%+v", fetchFallback.Code, fetchFallback.Header())
	}

	// 4. room-signage: ICS parse + privacy mode + QR instant book (15m + 409 conflict)
	roomRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/rooms", adminToken, map[string]any{
		"name":            "Sala Leonardo",
		"slug":            "sala-leonardo",
		"ics_url":         "https://93.184.216.34/cal/room.ics",
		"privacy_mode":    true,
		"qr_instant_book": true,
	})
	if roomRec.Code != http.StatusCreated {
		t.Fatalf("create room failed: %d %s", roomRec.Code, roomRec.Body.String())
	}
	var createdRoom db.OpsMeetingRoom
	_ = json.Unmarshal(roomRec.Body.Bytes(), &createdRoom)
	roomSync := doJSON(t, h, http.MethodPost, "/api/v1/ops/rooms/"+createdRoom.ID+"/sync", adminToken, nil)
	if roomSync.Code != http.StatusOK {
		t.Fatalf("room sync failed: %d %s", roomSync.Code, roomSync.Body.String())
	}
	roomState := doJSON(t, h, http.MethodGet, "/api/v1/public/ops/rooms/sala-leonardo/state", "", nil)
	if roomState.Code != http.StatusOK || !strings.Contains(roomState.Body.String(), `"status":"busy"`) || strings.Contains(roomState.Body.String(), "Board Confidential Budget") {
		t.Fatalf("expected busy status with masked title under privacy_mode, got %s", roomState.Body.String())
	}

	// Second free room for instant QR booking + overlap test
	room2Rec := doJSON(t, h, http.MethodPost, "/api/v1/ops/rooms", adminToken, map[string]any{
		"name":            "Focus Pod B",
		"slug":            "focus-pod-b",
		"qr_instant_book": true,
	})
	if room2Rec.Code != http.StatusCreated {
		t.Fatalf("create room 2 failed: %d", room2Rec.Code)
	}
	roomQR1 := doJSON(t, h, http.MethodGet, "/api/v1/public/ops/rooms/focus-pod-b/qr.svg?screen_id=scr-1", "", nil)
	if roomQR1.Code != http.StatusOK || roomQR1.Header().Get("X-WhySignage-QR-Token") == "" {
		t.Fatalf("expected room QR token header, got %d", roomQR1.Code)
	}
	book1 := doJSON(t, h, http.MethodPost, "/api/v1/public/ops/rooms/focus-pod-b/book", "", map[string]any{
		"duration_min": 15,
		"title":        "Ad-hoc Call",
		"qr_token":     roomQR1.Header().Get("X-WhySignage-QR-Token"),
	})
	if book1.Code != http.StatusCreated {
		t.Fatalf("instant QR booking failed: %d %s", book1.Code, book1.Body.String())
	}
	roomQR2 := doJSON(t, h, http.MethodGet, "/api/v1/public/ops/rooms/focus-pod-b/qr.svg?screen_id=scr-1&refresh=1", "", nil)
	bookOverlap := doJSON(t, h, http.MethodPost, "/api/v1/public/ops/rooms/focus-pod-b/book", "", map[string]any{
		"duration_min": 30,
		"qr_token":     roomQR2.Header().Get("X-WhySignage-QR-Token"),
	})
	if bookOverlap.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on double booking, got %d", bookOverlap.Code)
	}
	roomQR := doJSON(t, h, http.MethodGet, "/api/v1/public/ops/rooms/focus-pod-b/qr.svg", "", nil)
	if roomQR.Code != http.StatusOK || !strings.Contains(roomQR.Body.String(), "<svg") {
		t.Fatalf("expected room QR SVG, got %d", roomQR.Code)
	}

	// 5. emergency-override: confirm guard, manual trigger, HMAC webhook, CAP XML, MQTT, clear
	presetRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/emergency/presets", adminToken, map[string]any{
		"name":           "Fire Evacuation",
		"headline":       "EVACUATE BUILDING",
		"message":        "Use nearest stairs immediately",
		"severity":       "Extreme",
		"mute_radio":     true,
		"webhook_secret": "hmac-secret-999",
		"mqtt_topic":     "whysignage/alerts/fire",
	})
	if presetRec.Code != http.StatusCreated {
		t.Fatalf("create emergency preset failed: %d %s", presetRec.Code, presetRec.Body.String())
	}
	var preset db.OpsEmergencyPreset
	_ = json.Unmarshal(presetRec.Body.Bytes(), &preset)

	noConfirm := doJSON(t, h, http.MethodPost, "/api/v1/ops/emergency/trigger", adminToken, map[string]any{
		"preset_id": preset.ID,
		"confirm":   false,
	})
	if noConfirm.Code != http.StatusBadRequest {
		t.Fatalf("expected double-confirm guard 400 when confirm=false, got %d", noConfirm.Code)
	}

	trigOK := doJSON(t, h, http.MethodPost, "/api/v1/ops/emergency/trigger", adminToken, map[string]any{
		"preset_id": preset.ID,
		"confirm":   true,
	})
	if trigOK.Code != http.StatusCreated || !strings.Contains(trigOK.Body.String(), `"effective_priority":999`) {
		t.Fatalf("manual emergency trigger failed: %d %s", trigOK.Code, trigOK.Body.String())
	}

	clearOK := doJSON(t, h, http.MethodPost, "/api/v1/ops/emergency/clear", adminToken, map[string]any{})
	if clearOK.Code != http.StatusOK {
		t.Fatalf("clear emergency failed: %d", clearOK.Code)
	}

	// Webhook HMAC check (bad sig -> 401, valid sig -> 201)
	whBody := `{"headline":"SMOKE SENSOR","message":"Floor 2","severity":"Extreme"}`
	badReq, _ := http.NewRequest(http.MethodPost, "/api/v1/public/ops/emergency/webhook/"+preset.ID, strings.NewReader(whBody))
	badReq.Header.Set("X-WhySignage-Signature", "sha256=deadbeef")
	badRec := executeHTTPReq(h, badReq)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid webhook signature, got %d", badRec.Code)
	}
	mac := hmac.New(sha256.New, []byte("hmac-secret-999"))
	_, _ = mac.Write([]byte(whBody))
	goodSig := hex.EncodeToString(mac.Sum(nil))
	goodReq, _ := http.NewRequest(http.MethodPost, "/api/v1/public/ops/emergency/webhook/"+preset.ID, strings.NewReader(whBody))
	goodReq.Header.Set("X-WhySignage-Signature", "sha256="+goodSig)
	goodRec := executeHTTPReq(h, goodReq)
	if goodRec.Code != http.StatusCreated {
		t.Fatalf("expected valid HMAC webhook trigger 201, got %d %s", goodRec.Code, goodRec.Body.String())
	}
	_ = doJSON(t, h, http.MethodPost, "/api/v1/ops/emergency/clear", adminToken, map[string]any{})

	// CAP XML + MQTT ingest checks
	capXML := `<?xml version="1.0" encoding="UTF-8"?><alert xmlns="urn:oasis:names:tc:emergency:cap:1.2"><identifier>CAP-2026-01</identifier><sender>protezionecivile@gov.it</sender><sent>2026-12-07T20:00:00Z</sent><status>Actual</status><msgType>Alert</msgType><scope>Public</scope><info><category>Met</category><event>Severe Storm</event><urgency>Immediate</urgency><severity>Extreme</severity><certainty>Observed</certainty><headline>SEVERE STORM WARNING</headline><description>Seek shelter immediately</description></info></alert>`
	capReq, _ := http.NewRequest(http.MethodPost, "/api/v1/ops/emergency/cap", strings.NewReader(capXML))
	capReq.Header.Set("Authorization", "Bearer "+adminToken)
	capRec := executeHTTPReq(h, capReq)
	if capRec.Code != http.StatusCreated {
		t.Fatalf("expected CAP ingest 201, got %d %s", capRec.Code, capRec.Body.String())
	}
	_ = doJSON(t, h, http.MethodPost, "/api/v1/ops/emergency/clear", adminToken, map[string]any{})

	mqttRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/emergency/mqtt-ingest", adminToken, map[string]any{
		"topic":    "whysignage/alerts/fire",
		"headline": "MQTT SMOKE DETECTOR",
		"severity": "Extreme",
	})
	if mqttRec.Code != http.StatusCreated {
		t.Fatalf("expected MQTT ingest 201, got %d %s", mqttRec.Code, mqttRec.Body.String())
	}
	_ = doJSON(t, h, http.MethodPost, "/api/v1/ops/emergency/clear", adminToken, map[string]any{})

	// 6. quick-store-remote: PWA, PIN brute-force rate limit (5 fail -> 6th 429), valid PIN & restore
	remRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/remotes", adminToken, map[string]any{
		"name":              "Vetrina Centro",
		"target_type":       "all",
		"initial_pin":       "2468",
		"initial_pin_label": "Manager",
		"allow_custom_text": true,
	})
	if remRec.Code != http.StatusCreated {
		t.Fatalf("create store remote failed: %d %s", remRec.Code, remRec.Body.String())
	}
	var remCreated struct {
		Remote db.OpsStoreRemote `json:"remote"`
	}
	_ = json.Unmarshal(remRec.Body.Bytes(), &remCreated)

	pwaRec := doJSON(t, h, http.MethodGet, "/r/"+remCreated.Remote.ShortToken, "", nil)
	if pwaRec.Code != http.StatusOK || !strings.Contains(pwaRec.Body.String(), "Vetrina Centro") {
		t.Fatalf("expected PWA 200, got %d", pwaRec.Code)
	}

	// Activate validly first on this remote (different IP header)
	actReq, _ := http.NewRequest(http.MethodPost, "/api/v1/public/ops/remote/"+remCreated.Remote.ShortToken+"/activate", strings.NewReader(`{"pin":"2468","preset_id":"brb"}`))
	actReq.Header.Set("Content-Type", "application/json")
	actReq.RemoteAddr = "198.51.100.10:1234"
	actRec := executeHTTPReq(h, actReq)
	if actRec.Code != http.StatusCreated || !strings.Contains(actRec.Body.String(), `"pin_label":"Manager"`) {
		t.Fatalf("expected valid remote activation, got %d %s", actRec.Code, actRec.Body.String())
	}

	// Now test brute-force lockout from 198.51.100.20 (5 failures -> 6th blocked with 429)
	for i := 0; i < 5; i++ {
		badPinReq, _ := http.NewRequest(http.MethodPost, "/api/v1/public/ops/remote/"+remCreated.Remote.ShortToken+"/activate", strings.NewReader(`{"pin":"0000","preset_id":"brb"}`))
		badPinReq.Header.Set("Content-Type", "application/json")
		badPinReq.RemoteAddr = "198.51.100.20:5555"
		rFail := executeHTTPReq(h, badPinReq)
		if rFail.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 on wrong PIN attempt %d, got %d", i+1, rFail.Code)
		}
	}
	lockedReq, _ := http.NewRequest(http.MethodPost, "/api/v1/public/ops/remote/"+remCreated.Remote.ShortToken+"/activate", strings.NewReader(`{"pin":"2468","preset_id":"brb"}`))
	lockedReq.Header.Set("Content-Type", "application/json")
	lockedReq.RemoteAddr = "198.51.100.20:5555"
	lockedRec := executeHTTPReq(h, lockedReq)
	if lockedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 lockout after 5 wrong PIN attempts even with valid PIN, got %d", lockedRec.Code)
	}

	// 7. social-reviews: feed import, min_stars >= 4 & keyword exclude, QR SVG & moderation
	revSrcRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/reviews/sources", adminToken, map[string]any{
		"name":             "Google Reception",
		"slug":             "google-reception",
		"provider":         "json_feed",
		"feed_url":         "https://93.184.216.34/reviews/feed.json",
		"min_stars":        4,
		"exclude_keywords": "spamword",
		"review_cta_url":   "https://reviews.example.com/leave",
		"auto_sync_daily":  true,
	})
	if revSrcRec.Code != http.StatusCreated {
		t.Fatalf("create review source failed: %d %s", revSrcRec.Code, revSrcRec.Body.String())
	}
	var revSrc db.OpsReviewSource
	_ = json.Unmarshal(revSrcRec.Body.Bytes(), &revSrc)
	_ = doJSON(t, h, http.MethodPost, "/api/v1/ops/reviews/sources/"+revSrc.ID+"/sync", adminToken, nil)

	pubRev := doJSON(t, h, http.MethodGet, "/api/v1/public/ops/reviews/google-reception/data", "", nil)
	if pubRev.Code != http.StatusOK || !strings.Contains(pubRev.Body.String(), "Marco B.") || strings.Contains(pubRev.Body.String(), "Luca T.") || strings.Contains(pubRev.Body.String(), "Sara V.") {
		t.Fatalf("expected filtered 5-star review only without excluded keyword, got %s", pubRev.Body.String())
	}
	var pubRevDecoded struct {
		QRSVG string `json:"qr_svg"`
	}
	_ = json.Unmarshal(pubRev.Body.Bytes(), &pubRevDecoded)
	if !strings.Contains(pubRevDecoded.QRSVG, "<svg") {
		t.Fatalf("expected offline QR SVG in review payload, got %q", pubRevDecoded.QRSVG)
	}

	// 8. sponsor-sov: PoP aggregation + public tokenized report (JSON, CSV, HTML)
	campRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/sponsors/campaigns", adminToken, map[string]any{
		"name":                      "Espresso Sponsor",
		"sponsor_name":              "Caffè Dolomiti",
		"campaign_tag":              "dolomiti-spot",
		"guaranteed_plays_per_hour": 10,
	})
	if campRec.Code != http.StatusCreated {
		t.Fatalf("create sponsor campaign failed: %d %s", campRec.Code, campRec.Body.String())
	}
	var campCreated struct {
		Campaign db.OpsSponsorCampaign `json:"campaign"`
	}
	_ = json.Unmarshal(campRec.Body.Bytes(), &campCreated)

	_ = repo.InsertProofOfPlayBatch(t.Context(), wsModel.ID, []protocol.ProofOfPlayRecord{
		{
			DeviceID:     devID,
			ZoneID:       "main",
			MediaID:      "med-dolomiti",
			Filename:     "dolomiti-spot-4k.mp4",
			StrategyUsed: "dolomiti-spot",
			StartedAtUTC: "2026-12-07T09:10:00Z",
			EndedAtUTC:   "2026-12-07T09:10:15Z",
			PlayedMs:     15000,
		},
		{
			DeviceID:     devID,
			ZoneID:       "main",
			MediaID:      "med-dolomiti",
			Filename:     "dolomiti-spot-4k.mp4",
			StrategyUsed: "dolomiti-spot",
			StartedAtUTC: "2026-12-07T09:20:00Z",
			EndedAtUTC:   "2026-12-07T09:20:15Z",
			PlayedMs:     15000,
		},
	})

	statsRec := doJSON(t, h, http.MethodGet, "/api/v1/ops/sponsors/campaigns/"+campCreated.Campaign.ID+"/stats", adminToken, nil)
	if statsRec.Code != http.StatusOK || !strings.Contains(statsRec.Body.String(), `"total_plays":2`) || !strings.Contains(statsRec.Body.String(), `"under_delivery":true`) {
		t.Fatalf("unexpected sponsor stats: %d %s", statsRec.Code, statsRec.Body.String())
	}
	csvRec := doJSON(t, h, http.MethodGet, "/api/v1/public/ops/sponsor-report/"+campCreated.Campaign.ReportToken+"/csv", "", nil)
	if csvRec.Code != http.StatusOK || !strings.Contains(csvRec.Body.String(), "dolomiti-spot") {
		t.Fatalf("unexpected sponsor CSV: %d %s", csvRec.Code, csvRec.Body.String())
	}
	htmlRep := doJSON(t, h, http.MethodGet, "/sponsor/report/"+campCreated.Campaign.ReportToken, "", nil)
	if htmlRep.Code != http.StatusOK || !strings.Contains(htmlRep.Body.String(), "Caffè Dolomiti") {
		t.Fatalf("unexpected sponsor HTML portal: %d", htmlRep.Code)
	}

	// 9. weather-triggers: hysteresis anti-flapping verification
	wtRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/weather-triggers", adminToken, map[string]any{
		"name":      "Cold Drinks >= 28C",
		"device_id": devID,
		"logic_op":  "AND",
		"activate_conditions": []db.OpsWeatherCondition{
			{Metric: "temp_c", Operator: "gte", Value: 28},
		},
		"deactivate_conditions": []db.OpsWeatherCondition{
			{Metric: "temp_c", Operator: "lt", Value: 26.5},
		},
		"hysteresis_hold_min": 30,
	})
	if wtRec.Code != http.StatusCreated {
		t.Fatalf("create weather trigger failed: %d %s", wtRec.Code, wtRec.Body.String())
	}
	var wt db.OpsWeatherTrigger
	_ = json.Unmarshal(wtRec.Body.Bytes(), &wt)

	t0 := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)
	eval1 := doJSON(t, h, http.MethodPost, "/api/v1/ops/weather-triggers/evaluate", adminToken, map[string]any{
		"now_utc":           t0.Format(time.RFC3339),
		"snapshot_override": map[string]any{"temp_c": 29.0, "condition": "clear"},
	})
	if !strings.Contains(eval1.Body.String(), `"event":"activated"`) {
		t.Fatalf("expected weather trigger activated at 29C: %s", eval1.Body.String())
	}
	eval2 := doJSON(t, h, http.MethodPost, "/api/v1/ops/weather-triggers/evaluate", adminToken, map[string]any{
		"now_utc":           t0.Add(10 * time.Minute).Format(time.RFC3339),
		"snapshot_override": map[string]any{"temp_c": 25.0, "condition": "cloudy"},
	})
	if !strings.Contains(eval2.Body.String(), `"event":"held_hysteresis"`) {
		t.Fatalf("expected hysteresis hold within 30m at T0+10m: %s", eval2.Body.String())
	}
	eval3 := doJSON(t, h, http.MethodPost, "/api/v1/ops/weather-triggers/evaluate", adminToken, map[string]any{
		"now_utc":           t0.Add(40 * time.Minute).Format(time.RFC3339),
		"snapshot_override": map[string]any{"temp_c": 27.0, "condition": "partly_cloudy"},
	})
	if !strings.Contains(eval3.Body.String(), `"event":"held_hysteresis"`) {
		t.Fatalf("expected hysteresis hold above 26.5C at 27.0C: %s", eval3.Body.String())
	}
	eval4 := doJSON(t, h, http.MethodPost, "/api/v1/ops/weather-triggers/evaluate", adminToken, map[string]any{
		"now_utc":           t0.Add(45 * time.Minute).Format(time.RFC3339),
		"snapshot_override": map[string]any{"temp_c": 25.5, "condition": "rain"},
	})
	if !strings.Contains(eval4.Body.String(), `"event":"deactivated"`) {
		t.Fatalf("expected deactivation below 26.5C after hold window: %s", eval4.Body.String())
	}

	// 10. Signed Device Manifest includes offline ops DataSources
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("device manifest failed: %d %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	pubBytes, _ := wscrypto.DecodeBase64(wsModel.ServerPubEd25519)
	man, err := protocol.VerifyManifest(env, pubBytes)
	if err != nil {
		t.Fatalf("VerifyManifest failed: %v", err)
	}
	seenKinds := map[string]bool{}
	for _, ds := range man.DataSources {
		seenKinds[ds.Kind] = true
	}
	for _, want := range []string{"ops_sheets", "ops_room", "ops_reviews"} {
		if !seenKinds[want] {
			t.Fatalf("expected offline manifest DataSources to embed %q, saw %+v", want, seenKinds)
		}
	}
}

func executeHTTPReq(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}
