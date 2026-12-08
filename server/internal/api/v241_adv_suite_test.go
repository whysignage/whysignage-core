package api_test

import (
	"archive/zip"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func buildMinimalGTFSZipBytes(t *testing.T, depHHMM string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string]string{
		"stops.txt": "stop_id,stop_name,stop_lat,stop_lon\nST1,Duomo M1,45.4642,9.1900\nST2,Far Away Stop,46.1000,10.0000\n",
		"routes.txt": "route_id,route_short_name,route_color\nR1,M1,E11D48\nR2,Tram1,2563EB\n",
		"trips.txt": "trip_id,route_id,trip_headsign\nT1,R1,Sesto FS\nT2,R2,Rosales\n",
		"stop_times.txt": fmt.Sprintf("trip_id,arrival_time,departure_time,stop_id,stop_sequence\nT1,%s:00,%s:00,ST1,1\nT2,%s:00,%s:00,ST2,1\n", depHHMM, depHHMM, depHHMM, depHHMM),
	}
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create gtfs zip %s: %v", name, err)
		}
		_, _ = io.WriteString(w, content)
	}
	_ = zw.Close()
	return buf.Bytes()
}

func TestV241AdvancedSuiteEndToEnd(t *testing.T) {
	srv, repo, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "v241 Store Display")

	// Force a WebOS capability profile on devID so capability-check flags missing HDMI-CEC, DDC/CI, and USB HID
	webosCaps := protocol.DefaultCapabilitiesForPlatform("webos")
	if err := repo.UpdateDeviceCapabilities(t.Context(), devID, webosCaps); err != nil {
		t.Fatalf("UpdateDeviceCapabilities failed: %v", err)
	}

	gtfsNow := time.Now().UTC().Add(15 * time.Minute)
	gtfsZip := buildMinimalGTFSZipBytes(t, gtfsNow.Format("15:04"))
	rtOnline := true
	clipperMode := "ok"
	vastMode := "ok"

	srv.SetOpsHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			u := r.URL.String()
			switch {
			case strings.Contains(u, "/comms/sharepoint.json"):
				body := `[{"id":"sp1","title":"Townhall #lobby","body":"Weekly kickoff at 10:00 #all"}]`
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
				}, nil
			case strings.Contains(u, "/gtfs/static.zip"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/zip"}},
					Body:       io.NopCloser(bytes.NewReader(gtfsZip)),
				}, nil
			case strings.Contains(u, "/gtfs/rt.json"):
				if !rtOnline {
					return &http.Response{
						StatusCode: http.StatusServiceUnavailable,
						Body:       io.NopCloser(strings.NewReader("gtfs-rt offline")),
					}, nil
				}
				rtBody := `{"alerts":["Escalator maintenance at Exit B"],"updates":[{"stop_id":"ST1","route_short":"M1","delay_minutes":2,"minutes_away":17}]}`
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(rtBody)),
				}, nil
			case strings.Contains(u, "/clipper/page.html"):
				switch clipperMode {
				case "404":
					return &http.Response{
						StatusCode: http.StatusNotFound,
						Header:     http.Header{"Content-Type": []string{"text/html"}},
						Body:       io.NopCloser(strings.NewReader("<html><body>404 Not Found</body></html>")),
					}, nil
				case "cloudflare":
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"text/html"}},
						Body:       io.NopCloser(strings.NewReader("<html><title>Attention Required! | Cloudflare</title><body>Access denied</body></html>")),
					}, nil
				case "mono":
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"text/html"}},
						Body:       io.NopCloser(strings.NewReader(strings.Repeat("A", 120))),
					}, nil
				default:
					htmlBody := `<html><body><div id="onetrust-banner-sdk">Cookies</div><div id="kpi-board">Revenue +18% · 412 Orders Today</div></body></html>`
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"text/html"}},
						Body:       io.NopCloser(strings.NewReader(htmlBody)),
					}, nil
				}
			case strings.Contains(u, "/erp/price"):
				if r.Header.Get("Authorization") != "Bearer erp-secret-999" {
					return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader("unauthorized"))}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"stock_qty":42,"price_cents":1290,"name":"Live Espresso Grinder"}`)),
				}, nil
			case strings.Contains(u, "/vast/tag.xml"):
				if vastMode == "blocked_iab" {
					vXML := `<VAST version="4.2"><Ad id="ad-bad"><InLine><AdTitle>Casino Promo</AdTitle><Category>IAB26-1</Category><Pricing>14.0</Pricing><Creatives><Creative id="cr-bad"><Linear><Duration>00:00:15</Duration><MediaFiles><MediaFile type="video/mp4">https://cdn.example.com/bad.mp4</MediaFile></MediaFiles></Linear></Creative></Creatives></InLine></Ad></VAST>`
					return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/xml"}}, Body: io.NopCloser(strings.NewReader(vXML))}, nil
				}
				if vastMode == "low_cpm" {
					vXML := `<VAST version="4.2"><Ad id="ad-low"><InLine><AdTitle>Cheap Promo</AdTitle><Category>IAB1</Category><Pricing>2.5</Pricing><Creatives><Creative id="cr-low"><Linear><Duration>00:00:10</Duration><MediaFiles><MediaFile type="video/mp4">https://cdn.example.com/low.mp4</MediaFile></MediaFiles></Linear></Creative></Creatives></InLine></Ad></VAST>`
					return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/xml"}}, Body: io.NopCloser(strings.NewReader(vXML))}, nil
				}
				vXML := `<VAST version="4.2"><Ad id="ad-ok"><InLine><AdTitle>Coffee Roasters</AdTitle><Category>IAB8</Category><Pricing>18.5</Pricing><Impression>https://dsp.example.com/imp</Impression><Creatives><Creative id="cr-ok"><Linear><Duration>00:00:15</Duration><MediaFiles><MediaFile type="video/mp4">https://cdn.example.com/ok.mp4</MediaFile></MediaFiles></Linear></Creative></Creatives></InLine></Ad></VAST>`
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/xml"}}, Body: io.NopCloser(strings.NewReader(vXML))}, nil
			case strings.Contains(u, "/v2/translate"):
				rawReq, _ := io.ReadAll(r.Body)
				var dlReq struct {
					Text       []string `json:"text"`
					TargetLang string   `json:"target_lang"`
				}
				_ = json.Unmarshal(rawReq, &dlReq)
				txt := ""
				if len(dlReq.Text) > 0 {
					txt = dlReq.Text[0]
				}
				switch strings.ToUpper(dlReq.TargetLang) {
				case "IT":
					txt = strings.ReplaceAll(txt, "Welcome", "Benvenuto")
				case "ES":
					txt = strings.ReplaceAll(txt, "Welcome", "Bienvenido")
				case "FR":
					txt = strings.ReplaceAll(txt, "Welcome", "Bienvenue")
				case "DE":
					txt = strings.ReplaceAll(txt, "Welcome", "Willkommen")
				}
				respJSON, _ := json.Marshal(map[string]any{
					"translations": []map[string]string{{"text": txt}},
				})
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(bytes.NewReader(respJSON)),
				}, nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("unmocked: " + u))}, nil
			}
		}),
	})

	// 1. Entitlements: Self-Hosted unlocked vs Cloud Starter 402 gating on Pro Block-2 features
	entCloud := doJSON(t, h, http.MethodPut, "/api/v1/entitlements", adminToken, map[string]any{
		"deployment_mode": "cloud",
		"plan_tier":       "starter",
	})
	if entCloud.Code != http.StatusOK {
		t.Fatalf("switch to cloud starter failed: %d", entCloud.Code)
	}
	gatedComms := doJSON(t, h, http.MethodPost, "/api/v1/adv/comms-bridges", adminToken, map[string]any{
		"name":               "HR Slack",
		"require_moderation": true,
	})
	if gatedComms.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 on Cloud Starter comms moderation, got %d %s", gatedComms.Code, gatedComms.Body.String())
	}
	gatedDOOH := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast", adminToken, map[string]any{
		"name":         "Retail Backfill",
		"vast_tag_url": "https://93.184.216.34/vast/tag.xml?d=[DEVICE_ID]",
	})
	if gatedDOOH.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 on Cloud Starter programmatic-dooh, got %d", gatedDOOH.Code)
	}
	// Restore Self-Hosted: 100% unlocked
	entSH := doJSON(t, h, http.MethodPut, "/api/v1/entitlements", adminToken, map[string]any{
		"deployment_mode": "self_hosted",
		"plan_tier":       "free_selfhosted",
	})
	if entSH.Code != http.StatusOK {
		t.Fatalf("restore self_hosted failed: %d", entSH.Code)
	}

	// 2. Hardware Capability Checks (HDMI-CEC, DDC/CI, USB HID Scanner warnings on webos)
	capEco := doJSON(t, h, http.MethodGet, "/api/v1/adv/capabilities/check?plugin=eco-power-cec&device_id="+devID, adminToken, nil)
	if capEco.Code != http.StatusOK || !strings.Contains(capEco.Body.String(), "HDMI_CEC_UNAVAILABLE") || !strings.Contains(capEco.Body.String(), "DDC_CI_UNAVAILABLE") {
		t.Fatalf("expected HDMI_CEC_UNAVAILABLE and DDC_CI_UNAVAILABLE warnings, got %d %s", capEco.Code, capEco.Body.String())
	}
	capScan := doJSON(t, h, http.MethodGet, "/api/v1/adv/capabilities/check?plugin=scan-and-check&device_id="+devID, adminToken, nil)
	if capScan.Code != http.StatusOK || !strings.Contains(capScan.Body.String(), "USB_HID_UNAVAILABLE") {
		t.Fatalf("expected USB_HID_UNAVAILABLE warning, got %d %s", capScan.Code, capScan.Body.String())
	}

	// 3. Plugin 9: eco-power-cec (NOAA sunrise/sunset + capability fallback + ESG CSV)
	ecoCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/eco-power", adminToken, map[string]any{
		"name":             "Milan Store Night Eco",
		"device_id":        devID,
		"screen_inches":    55,
		"latitude":         45.4642,
		"longitude":        9.1900,
		"auto_sunset_dim":  true,
		"night_dim_pct":    25,
		"kwh_tariff_eur":   0.30,
		"co2_kg_per_kwh":   0.256,
		"blackout_fallback": true,
	})
	if ecoCreate.Code != http.StatusCreated || !strings.Contains(ecoCreate.Body.String(), `"sunrise_utc":`) || !strings.Contains(ecoCreate.Body.String(), `"sunset_utc":`) {
		t.Fatalf("eco-power create failed: %d %s", ecoCreate.Code, ecoCreate.Body.String())
	}
	var ecoResp struct {
		Config db.AdvEcoPowerConfig `json:"config"`
	}
	_ = json.Unmarshal(ecoCreate.Body.Bytes(), &ecoResp)
	ecoApply := doJSON(t, h, http.MethodPost, "/api/v1/adv/eco-power/"+ecoResp.Config.ID+"/apply", adminToken, map[string]any{
		"action":    "power_off",
		"device_id": devID,
	})
	if ecoApply.Code != http.StatusOK || !strings.Contains(ecoApply.Body.String(), `"protocol_used":"blackout_fallback"`) || !strings.Contains(ecoApply.Body.String(), `"fallback":true`) {
		t.Fatalf("expected blackout_fallback on webos lacking HDMI-CEC, got %d %s", ecoApply.Code, ecoApply.Body.String())
	}
	ecoRec := doJSON(t, h, http.MethodPost, "/api/v1/adv/eco-power/"+ecoResp.Config.ID+"/record", adminToken, map[string]any{
		"device_id":      devID,
		"action":         "power_off",
		"protocol_used":  "blackout_fallback",
		"duration_hours": 10.0,
	})
	if ecoRec.Code != http.StatusCreated {
		t.Fatalf("eco record failed: %d %s", ecoRec.Code, ecoRec.Body.String())
	}
	ecoESG := doJSON(t, h, http.MethodGet, "/api/v1/adv/eco-power/esg-report", adminToken, nil)
	if ecoESG.Code != http.StatusOK || !strings.Contains(ecoESG.Body.String(), `"total_kwh_saved":0.65`) {
		t.Fatalf("expected 0.65 kWh saved in ESG report, got %d %s", ecoESG.Code, ecoESG.Body.String())
	}
	ecoCSV := doJSON(t, h, http.MethodGet, "/api/v1/adv/eco-power/esg-report.csv", adminToken, nil)
	if ecoCSV.Code != http.StatusOK || !strings.Contains(ecoCSV.Body.String(), "kwh_saved,eur_saved,co2_kg_saved") {
		t.Fatalf("expected ESG CSV headers, got %d %s", ecoCSV.Code, ecoCSV.Body.String())
	}

	// 4. Plugin 10: internal-comms-bridge (HMAC webhook + #routing + moderation + SharePoint sync)
	cbCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/comms-bridges", adminToken, map[string]any{
		"name":               "Ops Slack & SharePoint",
		"slug":               "ops-slack",
		"provider":           "sharepoint",
		"feed_url":           "https://93.184.216.34/comms/sharepoint.json",
		"webhook_secret":     "slack-hmac-secret-42",
		"emoji_trigger":      ":tv:",
		"require_moderation": true,
		"hashtag_routes":     map[string]string{"#warehouse": "WarehouseDisplays"},
	})
	if cbCreate.Code != http.StatusCreated || strings.Contains(cbCreate.Body.String(), "slack-hmac-secret-42") {
		t.Fatalf("comms bridge create failed or leaked secret: %d %s", cbCreate.Code, cbCreate.Body.String())
	}
	var bridge db.AdvCommsBridge
	_ = json.Unmarshal(cbCreate.Body.Bytes(), &bridge)

	// Invalid HMAC rejected
	badWH := doJSON(t, h, http.MethodPost, "/api/v1/public/adv/comms/ops-slack/webhook", "", map[string]any{"text": "Invalid sig"})
	if badWH.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on missing HMAC webhook signature, got %d", badWH.Code)
	}
	whBody := []byte(`{"title":"Shift Alert","text":"Conveyor B cleared :tv: #warehouse","author":"Alice","channel":"#ops"}`)
	mac := hmac.New(sha256.New, []byte("slack-hmac-secret-42"))
	_, _ = mac.Write(whBody)
	sigHeader := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	reqWH, _ := http.NewRequest(http.MethodPost, "/api/v1/public/adv/comms/ops-slack/webhook", bytes.NewReader(whBody))
	reqWH.Header.Set("Content-Type", "application/json")
	reqWH.Header.Set("X-WhySignage-Signature", sigHeader)
	whRec := executeHTTPReq(h, reqWH)
	if whRec.Code != http.StatusCreated || !strings.Contains(whRec.Body.String(), `"target_group":"WarehouseDisplays"`) || !strings.Contains(whRec.Body.String(), `"status":"pending"`) {
		t.Fatalf("expected pending routed message on valid HMAC, got %d %s", whRec.Code, whRec.Body.String())
	}
	var msg db.AdvCommsMessage
	_ = json.Unmarshal(whRec.Body.Bytes(), &msg)

	modRec := doJSON(t, h, http.MethodPatch, "/api/v1/adv/comms-messages/"+msg.ID, adminToken, map[string]any{"status": "approved"})
	if modRec.Code != http.StatusOK {
		t.Fatalf("moderation approve failed: %d", modRec.Code)
	}
	cbSync := doJSON(t, h, http.MethodPost, "/api/v1/adv/comms-bridges/"+bridge.ID+"/sync", adminToken, nil)
	if cbSync.Code != http.StatusOK || !strings.Contains(cbSync.Body.String(), `"ingested":1`) {
		t.Fatalf("sharepoint comms sync failed: %d %s", cbSync.Code, cbSync.Body.String())
	}
	cbFeed := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/comms/ops-slack/feed", "", nil)
	if cbFeed.Code != http.StatusOK || !strings.Contains(cbFeed.Body.String(), "Conveyor B cleared") {
		t.Fatalf("expected approved message in public comms feed, got %d %s", cbFeed.Code, cbFeed.Body.String())
	}

	// 5. Plugin 11: auto-localizer (requires API key, protected glossary preserving Radio Granellìk & WhySignage + QR switch)
	locNoKeyCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/localizer", adminToken, map[string]any{
		"name":           "Lobby Without Key",
		"slug":           "lobby-no-key",
		"source_locale":  "en",
		"target_locales": []string{"de"},
		"source_title":   "Daily Specials",
		"source_body":    "Fresh pastries",
	})
	if locNoKeyCreate.Code != http.StatusCreated {
		t.Fatalf("create keyless localizer failed: %d %s", locNoKeyCreate.Code, locNoKeyCreate.Body.String())
	}
	var locNoKeySlide db.AdvLocalizerSlide
	_ = json.Unmarshal(locNoKeyCreate.Body.Bytes(), &locNoKeySlide)
	locNoKeyTrans := doJSON(t, h, http.MethodPost, "/api/v1/adv/localizer/"+locNoKeySlide.ID+"/translate", adminToken, nil)
	if locNoKeyTrans.Code != http.StatusBadRequest || !strings.Contains(locNoKeyTrans.Body.String(), "translation_api_key_required") || strings.Contains(locNoKeyTrans.Body.String(), "[DE] ") {
		t.Fatalf("expected 400 translation_api_key_required without fake [DE] fallback, got %d %s", locNoKeyTrans.Code, locNoKeyTrans.Body.String())
	}

	locCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/localizer", adminToken, map[string]any{
		"name":                "Lobby Welcome",
		"slug":                "lobby-welcome",
		"source_locale":       "en",
		"target_locales":      []string{"it", "es", "fr", "de"},
		"source_title":        "Welcome to WhySignage featuring Radio Granellìk",
		"source_body":         "Open today with Radio Granellìk live stream",
		"source_cta":          "Scan QR",
		"glossary":            []string{"WhySignage", "Radio Granellìk"},
		"provider":            "deepl",
		"api_key":             "test-deepl-fx",
		"qr_switcher_enabled": true,
		"qr_override_sec":     45,
	})
	if locCreate.Code != http.StatusCreated {
		t.Fatalf("create localizer failed: %d %s", locCreate.Code, locCreate.Body.String())
	}
	var locSlide db.AdvLocalizerSlide
	_ = json.Unmarshal(locCreate.Body.Bytes(), &locSlide)
	locTrans := doJSON(t, h, http.MethodPost, "/api/v1/adv/localizer/"+locSlide.ID+"/translate", adminToken, nil)
	if locTrans.Code != http.StatusOK || !strings.Contains(locTrans.Body.String(), "Benvenuto") || !strings.Contains(locTrans.Body.String(), "Radio Granellìk") || !strings.Contains(locTrans.Body.String(), "WhySignage") {
		t.Fatalf("localizer translate failed or mangled protected brand terms: %d %s", locTrans.Code, locTrans.Body.String())
	}
	locQRInit := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/localizer/lobby-welcome/qr.svg?screen_id=scr-1", "", nil)
	if locQRInit.Code != http.StatusOK || locQRInit.Header().Get("X-WhySignage-QR-Token") == "" {
		t.Fatalf("expected localizer QR token header, got %d", locQRInit.Code)
	}
	locSwitch := doJSON(t, h, http.MethodPost, "/api/v1/public/adv/localizer/lobby-welcome/switch", "", map[string]any{
		"locale":   "it",
		"qr_token": locQRInit.Header().Get("X-WhySignage-QR-Token"),
	})
	if locSwitch.Code != http.StatusOK || !strings.Contains(locSwitch.Body.String(), `"active_override_locale":"it"`) {
		t.Fatalf("localizer QR switch failed: %d %s", locSwitch.Code, locSwitch.Body.String())
	}
	locQR := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/localizer/lobby-welcome/qr.svg", "", nil)
	if locQR.Code != http.StatusOK || !strings.Contains(locQR.Body.String(), "<svg") {
		t.Fatalf("localizer qr.svg failed: %d", locQR.Code)
	}
	locPage := doJSON(t, h, http.MethodGet, "/adv/lang/lobby-welcome", "", nil)
	if locPage.Code != http.StatusOK || !strings.Contains(locPage.Body.String(), "Lobby Welcome") {
		t.Fatalf("localizer mobile selector page failed: %d", locPage.Code)
	}

	// 6. Plugin 12: transit-departures (GTFS ZIP + RT realtime + RT 503 static fallback)
	trCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/transit", adminToken, map[string]any{
		"name":             "Hotel Duomo Transit",
		"slug":             "hotel-duomo-transit",
		"gtfs_static_url":  "https://93.184.216.34/gtfs/static.zip",
		"gtfs_rt_url":      "https://93.184.216.34/gtfs/rt.json",
		"latitude":         45.4642,
		"longitude":        9.1900,
		"radius_meters":    500,
		"min_walk_minutes": 1,
		"multi_stop":       true,
	})
	if trCreate.Code != http.StatusCreated {
		t.Fatalf("create transit board failed: %d %s", trCreate.Code, trCreate.Body.String())
	}
	var trBoard db.AdvTransitBoard
	_ = json.Unmarshal(trCreate.Body.Bytes(), &trBoard)
	trSyncRT := doJSON(t, h, http.MethodPost, "/api/v1/adv/transit/"+trBoard.ID+"/sync", adminToken, nil)
	if trSyncRT.Code != http.StatusOK || !strings.Contains(trSyncRT.Body.String(), `"mode":"realtime"`) || !strings.Contains(trSyncRT.Body.String(), "Duomo M1") {
		t.Fatalf("expected realtime GTFS board matching Duomo M1, got %d %s", trSyncRT.Code, trSyncRT.Body.String())
	}
	// Simulate RT outage -> must fall back to static GTFS departures seamlessly
	rtOnline = false
	trSyncFB := doJSON(t, h, http.MethodPost, "/api/v1/adv/transit/"+trBoard.ID+"/sync", adminToken, nil)
	if trSyncFB.Code != http.StatusOK || !strings.Contains(trSyncFB.Body.String(), `"mode":"static_fallback"`) || !strings.Contains(trSyncFB.Body.String(), "Duomo M1") {
		t.Fatalf("expected static_fallback retaining Duomo M1 when GTFS-RT returns 503, got %d %s", trSyncFB.Code, trSyncFB.Body.String())
	}

	// 7. Plugin 13: smart-web-clipper (healthy SVG snapshot + Anti-404 / Cloudflare / entropy watchdog)
	wcCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/clippers", adminToken, map[string]any{
		"name":                "Shopify Live KPI",
		"slug":                "shopify-kpi",
		"target_url":          "https://93.184.216.34/clipper/page.html",
		"clip_selector":       "#kpi-board",
		"hide_cookie_banners": true,
		"failure_threshold":   3,
	})
	if wcCreate.Code != http.StatusCreated {
		t.Fatalf("create web clipper failed: %d %s", wcCreate.Code, wcCreate.Body.String())
	}
	var clipper db.AdvWebClipper
	_ = json.Unmarshal(wcCreate.Body.Bytes(), &clipper)
	wcOK := doJSON(t, h, http.MethodPost, "/api/v1/adv/clippers/"+clipper.ID+"/capture", adminToken, nil)
	if wcOK.Code != http.StatusOK || !strings.Contains(wcOK.Body.String(), `"updated":true`) {
		t.Fatalf("healthy clipper capture failed: %d %s", wcOK.Code, wcOK.Body.String())
	}
	var wcCaptureResp struct {
		Clipper db.AdvWebClipper `json:"clipper"`
	}
	_ = json.Unmarshal(wcOK.Body.Bytes(), &wcCaptureResp)
	goodB64 := wcCaptureResp.Clipper.SnapshotB64

	// Simulate 404, Cloudflare challenge, and monochromatic entropy fail -> all 3 preserve last valid snapshot!
	for idx, mode := range []string{"404", "cloudflare", "mono"} {
		clipperMode = mode
		badCap := doJSON(t, h, http.MethodPost, "/api/v1/adv/clippers/"+clipper.ID+"/capture", adminToken, nil)
		if badCap.Code != http.StatusOK || !strings.Contains(badCap.Body.String(), `"updated":false`) || !strings.Contains(badCap.Body.String(), `"watchdog_kept_last_good":true`) {
			t.Fatalf("watchdog failed on mode=%s (iter=%d): %d %s", mode, idx, badCap.Code, badCap.Body.String())
		}
	}
	pubClip := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/clippers/shopify-kpi/snapshot", "", nil)
	if pubClip.Code != http.StatusOK || !strings.Contains(pubClip.Body.String(), goodB64) || !strings.Contains(pubClip.Body.String(), `"skip_slide":true`) {
		t.Fatalf("expected public snapshot to keep last good capture and set skip_slide=true at threshold=3, got %d %s", pubClip.Code, pubClip.Body.String())
	}

	// 8. Plugin 14: scan-and-check (CSV catalog <20ms offline lookup + vaulted ERP live proxy + analytics)
	skCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/scan-kiosks", adminToken, map[string]any{
		"name":            "Grocery Scanner #1",
		"slug":            "grocery-1",
		"erp_webhook_url": "https://93.184.216.34/erp/price",
		"erp_auth":        "Bearer erp-secret-999",
		"currency":        "EUR",
	})
	if skCreate.Code != http.StatusCreated || strings.Contains(skCreate.Body.String(), "erp-secret-999") {
		t.Fatalf("create scan kiosk failed or leaked erp_auth: %d %s", skCreate.Code, skCreate.Body.String())
	}
	var kiosk db.AdvScanKiosk
	_ = json.Unmarshal(skCreate.Body.Bytes(), &kiosk)
	skImport := doJSON(t, h, http.MethodPost, "/api/v1/adv/scan-kiosks/"+kiosk.ID+"/import", adminToken, map[string]any{
		"csv_text": "barcode,sku,name,price_cents,promo_price_cents,stock_qty\n8001120001234,SKU1,Espresso Pods,890,690,12\n",
	})
	if skImport.Code != http.StatusOK || !strings.Contains(skImport.Body.String(), `"total_skus":1`) {
		t.Fatalf("import scan catalog failed: %d %s", skImport.Code, skImport.Body.String())
	}
	skLookup := doJSON(t, h, http.MethodPost, "/api/v1/public/adv/scan/grocery-1/lookup", "", map[string]any{
		"barcode":   "8001120001234",
		"device_id": devID,
	})
	if skLookup.Code != http.StatusOK || !strings.Contains(skLookup.Body.String(), `"source_mode":"erp_live_proxy"`) || !strings.Contains(skLookup.Body.String(), `"stock_qty":42`) {
		t.Fatalf("expected erp_live_proxy lookup updating stock_qty=42, got %d %s", skLookup.Code, skLookup.Body.String())
	}
	skAnalytics := doJSON(t, h, http.MethodGet, "/api/v1/adv/scan-kiosks/"+kiosk.ID+"/analytics", adminToken, nil)
	if skAnalytics.Code != http.StatusOK || !strings.Contains(skAnalytics.Body.String(), `"total_scans":1`) {
		t.Fatalf("scan analytics failed: %d %s", skAnalytics.Code, skAnalytics.Body.String())
	}

	// 9. Plugin 15: programmatic-dooh (VAST macro expansion + IAB blocklist + Floor CPM + PoP reconciliation)
	doohCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast", adminToken, map[string]any{
		"name":                   "Galleria Screen VAST",
		"slug":                   "galleria-vast",
		"vast_tag_url":           "https://93.184.216.34/vast/tag.xml?dev=[DEVICE_ID]&lat=[LAT]",
		"blocked_iab_categories": []string{"IAB26-1", "IAB25"},
		"floor_cpm":              8.0,
		"custom_macros":          map[string]string{"[DEVICE_ID]": devID},
	})
	if doohCreate.Code != http.StatusCreated {
		t.Fatalf("create dooh vast failed: %d %s", doohCreate.Code, doohCreate.Body.String())
	}
	var doohCfg db.AdvDOOHVastConfig
	_ = json.Unmarshal(doohCreate.Body.Bytes(), &doohCfg)

	vastMode = "blocked_iab"
	vBad := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast/"+doohCfg.ID+"/fetch", adminToken, nil)
	if vBad.Code != http.StatusOK || !strings.Contains(vBad.Body.String(), `"blocked":true`) || !strings.Contains(vBad.Body.String(), "blocked IAB category") {
		t.Fatalf("expected IAB blocklist rejection, got %d %s", vBad.Code, vBad.Body.String())
	}
	vastMode = "low_cpm"
	vLow := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast/"+doohCfg.ID+"/fetch", adminToken, nil)
	if vLow.Code != http.StatusOK || !strings.Contains(vLow.Body.String(), `"blocked":true`) || !strings.Contains(vLow.Body.String(), "below floor_cpm") {
		t.Fatalf("expected floor CPM rejection, got %d %s", vLow.Code, vLow.Body.String())
	}
	vastMode = "ok"
	vOK := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast/"+doohCfg.ID+"/fetch", adminToken, nil)
	if vOK.Code != http.StatusOK || !strings.Contains(vOK.Body.String(), `"blocked":false`) || !strings.Contains(vOK.Body.String(), devID) {
		t.Fatalf("expected macro-expanded VAST creative ok, got %d %s", vOK.Code, vOK.Body.String())
	}
	impRec := doJSON(t, h, http.MethodPost, "/api/v1/public/adv/dooh/galleria-vast/impression", "", map[string]any{"device_id": devID})
	if impRec.Code != http.StatusCreated {
		t.Fatalf("record dooh impression failed: %d %s", impRec.Code, impRec.Body.String())
	}
	recRep := doJSON(t, h, http.MethodGet, "/api/v1/adv/dooh-vast/"+doohCfg.ID+"/reconciliation", adminToken, nil)
	if recRep.Code != http.StatusOK || !strings.Contains(recRep.Body.String(), `"verified_reconciled":1`) {
		t.Fatalf("expected verified_reconciled=1 in reconciliation report, got %d %s", recRep.Code, recRep.Body.String())
	}

	// 10. Plugin 16: smart-hours-duty (Weekly schedule + Holiday + Duty Roster + Maps QR SVG)
	hrCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/hours-duty", adminToken, map[string]any{
		"name":         "Farmacia Centrale",
		"slug":         "farmacia-centrale",
		"country_code": "IT",
		"timezone":     "Europe/Rome",
		"weekly_hours": map[string]any{
			"mon": map[string]any{"open": "08:30", "close": "19:30", "closed": false},
		},
		"holidays":            []string{"2026-12-25"},
		"fallback_venue_name": "Farmacia Notturna Duomo",
		"fallback_address":    "Piazza Duomo 21, Milano",
		"fallback_lat":        45.4642,
		"fallback_lon":        9.1900,
		"closed_headline":     "Chiuso — Farmacia di Turno aperta:",
	})
	if hrCreate.Code != http.StatusCreated {
		t.Fatalf("create hours duty failed: %d %s", hrCreate.Code, hrCreate.Body.String())
	}
	var hrCfg db.AdvHoursDutyConfig
	_ = json.Unmarshal(hrCreate.Body.Bytes(), &hrCfg)
	hrRoster := doJSON(t, h, http.MethodPost, "/api/v1/adv/hours-duty/"+hrCfg.ID+"/roster/import", adminToken, map[string]any{
		"csv_text": "duty_date,venue_name,address,phone,latitude,longitude,open_hours\n2026-12-25,Farmacia San Marco,Via Solferino 18,+3902123456,45.4751,9.1889,24h\n",
	})
	if hrRoster.Code != http.StatusOK || !strings.Contains(hrRoster.Body.String(), "Farmacia San Marco") {
		t.Fatalf("import duty roster failed: %d %s", hrRoster.Code, hrRoster.Body.String())
	}
	// Check Open Monday at 10:00 Europe/Rome
	stOpen := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/hours-duty/farmacia-centrale/state?at=2026-12-21T09:30:00Z", "", nil)
	if stOpen.Code != http.StatusOK || !strings.Contains(stOpen.Body.String(), `"is_open":true`) {
		t.Fatalf("expected is_open=true on Monday 10:30 Rome, got %d %s", stOpen.Code, stOpen.Body.String())
	}
	// Check Christmas holiday -> Closed + switches to Farmacia San Marco + Maps QR SVG
	stHol := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/hours-duty/farmacia-centrale/state?at=2026-12-25T10:00:00Z", "", nil)
	if stHol.Code != http.StatusOK || !strings.Contains(stHol.Body.String(), `"is_open":false`) || !strings.Contains(stHol.Body.String(), "Farmacia San Marco") || !strings.Contains(stHol.Body.String(), `\u003csvg`) {
		t.Fatalf("expected closed holiday state with Farmacia San Marco and Maps QR SVG, got %d %s", stHol.Code, stHol.Body.String())
	}
	hrQR := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/hours-duty/farmacia-centrale/qr.svg", "", nil)
	if hrQR.Code != http.StatusOK || !strings.Contains(hrQR.Body.String(), "<svg") {
		t.Fatalf("hours duty qr.svg failed: %d", hrQR.Code)
	}

	// 11. Signed Device Manifest includes offline Block-2 DataSources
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
	for _, want := range []string{"adv_transit", "adv_hours_duty", "adv_scan_catalog", "adv_comms"} {
		if !seenKinds[want] {
			t.Fatalf("expected offline manifest DataSources to embed %q, saw %+v", want, seenKinds)
		}
	}
}
