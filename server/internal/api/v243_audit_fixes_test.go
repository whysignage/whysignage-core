package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/api"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/workers"
)

func pbVarintField(fieldNum uint64, val uint64) []byte {
	var b bytes.Buffer
	var tmp [16]byte
	n := binary.PutUvarint(tmp[:], (fieldNum<<3)|0)
	b.Write(tmp[:n])
	n = binary.PutUvarint(tmp[:], val)
	b.Write(tmp[:n])
	return b.Bytes()
}

func pbBytesField(fieldNum uint64, payload []byte) []byte {
	var b bytes.Buffer
	var tmp [16]byte
	n := binary.PutUvarint(tmp[:], (fieldNum<<3)|2)
	b.Write(tmp[:n])
	n = binary.PutUvarint(tmp[:], uint64(len(payload)))
	b.Write(tmp[:n])
	b.Write(payload)
	return b.Bytes()
}

func buildTestGTFSRTProtobuf(routeID, stopID string, delaySec uint64, depEpoch uint64, alertHeader string) []byte {
	// FeedHeader { gtfs_realtime_version = "2.0" }
	header := pbBytesField(1, []byte("2.0"))

	// TripDescriptor { trip_id = "T1", route_id = routeID }
	tripDesc := append(pbBytesField(1, []byte("T1")), pbBytesField(5, []byte(routeID))...)
	// StopTimeEvent { delay = delaySec, time = depEpoch }
	ste := append(pbVarintField(1, delaySec), pbVarintField(2, depEpoch)...)
	// StopTimeUpdate { stop_id = stopID, arrival = ste }
	stu := append(pbBytesField(4, []byte(stopID)), pbBytesField(2, ste)...)
	// TripUpdate { trip = tripDesc, stop_time_update = stu }
	tu := append(pbBytesField(1, tripDesc), pbBytesField(2, stu)...)
	entTrip := append(pbBytesField(1, []byte("ent-1")), pbBytesField(3, tu)...)

	// TranslatedString { translation { text = alertHeader } }
	tr := pbBytesField(1, []byte(alertHeader))
	ts := pbBytesField(1, tr)
	al := pbBytesField(10, ts)
	entAlert := append(pbBytesField(1, []byte("ent-2")), pbBytesField(5, al)...)

	var feed bytes.Buffer
	feed.Write(pbBytesField(1, header))
	feed.Write(pbBytesField(2, entTrip))
	feed.Write(pbBytesField(2, entAlert))
	return feed.Bytes()
}

func buildCalendarGTFSZip(t *testing.T, depHHMM string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string]string{
		"stops.txt":          "stop_id,stop_name,stop_lat,stop_lon\nST1,Duomo M1,45.4642,9.1900\n",
		"routes.txt":         "route_id,route_short_name,route_color\nR1,M1,E11D48\nR2,M3,F59E0B\n",
		"trips.txt":          "trip_id,route_id,service_id,trip_headsign\nT1,R1,SVC_ACTIVE,Sesto FS\nT2,R2,SVC_INACTIVE,Comasina\n",
		"stop_times.txt":     "trip_id,arrival_time,departure_time,stop_id,stop_sequence\nT1," + depHHMM + ":00," + depHHMM + ":00,ST1,1\nT2," + depHHMM + ":00," + depHHMM + ":00,ST1,1\n",
		"calendar.txt":       "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\nSVC_ACTIVE,1,1,1,1,1,1,1,20200101,20351231\nSVC_INACTIVE,0,0,0,0,0,0,0,20200101,20351231\n",
		"calendar_dates.txt": "service_id,date,exception_type\n",
	}
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip %s: %v", name, err)
		}
		_, _ = io.WriteString(w, content)
	}
	_ = zw.Close()
	return buf.Bytes()
}

func TestV243AuditFixesAllEndpointsAndScheduler(t *testing.T) {
	srv, repo, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "Audit Display #1")

	ctx := t.Context()

	// Mock DeepL & OpenAI servers for real BYOK localizer HTTP verification (Item #18)
	var deepLHits, openAIHits int
	mockDeepL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deepLHits++
		if r.Header.Get("Authorization") != "DeepL-Auth-Key deepl-real-test-key:fx" {
			http.Error(w, "bad auth", http.StatusForbidden)
			return
		}
		var req struct {
			Text []string `json:"text"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"translations": []map[string]string{{"text": "DE: " + req.Text[0]}},
		})
	}))
	defer mockDeepL.Close()
	mockOpenAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		openAIHits++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": "FR: Bienvenue a __WS_GLOSS_0__ & __WS_GLOSS_1__"}},
			},
		})
	}))
	defer mockOpenAI.Close()
	t.Setenv("DEEPL_API_BASE_URL", mockDeepL.URL)
	t.Setenv("OPENAI_API_BASE_URL", mockOpenAI.URL)

	depTime := time.Now().UTC().Add(18 * time.Minute)
	calZip := buildCalendarGTFSZip(t, depTime.Format("15:04"))
	pbRT := buildTestGTFSRTProtobuf("R1", "ST1", 180, uint64(depTime.Add(3*time.Minute).Unix()), "Sciopero trasporti dalle 21:00")
	clipHTML := `<html><body><div id="kpi-board">Orders 912 · Revenue EUR 19,400 · All systems operational</div></body></html>`

	srv.SetOpsHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			u := r.URL.String()
			switch {
			case strings.Contains(u, "/gtfs/cal-static.zip"):
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/zip"}}, Body: io.NopCloser(bytes.NewReader(calZip))}, nil
			case strings.Contains(u, "/gtfs/rt.pb"):
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/x-protobuf"}}, Body: io.NopCloser(bytes.NewReader(pbRT))}, nil
			case strings.Contains(u, "/graph/teams/messages"):
				if r.Header.Get("Authorization") != "Bearer graph-token-123" {
					return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader("unauthorized"))}, nil
				}
				payload := `{"value":[{"id":"tm-1","messageType":"message","subject":"All-Hands #lobby","body":{"contentType":"html","content":"<p>Update with <b>Safety</b> briefing</p>"},"from":{"user":{"displayName":"Maria Rossi"}}},{"id":"tm-sys","messageType":"systemEventMessage","body":{"content":"joined"}}]}`
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
			case strings.Contains(u, "/graph/sharepoint/items"):
				payload := `{"value":[{"id":"sp-1","fields":{"Title":"SharePoint News","Description":"<div>Cafeteria menu updated #hq</div>","Author":"Ops Team","BannerImageUrl":"https://cdn.example.com/sp.jpg"}}]}`
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
			case strings.Contains(u, "/clipper/chromium.html"):
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/html"}}, Body: io.NopCloser(strings.NewReader(clipHTML))}, nil
			case strings.Contains(u, "/vast/public.xml"):
				vXML := `<VAST version="4.2"><Ad id="ad-pub"><InLine><AdTitle>Coffee Spotlight</AdTitle><Category>IAB8</Category><Pricing>15.0</Pricing><Creatives><Creative id="cr-pub"><Linear><Duration>00:00:12</Duration><MediaFiles><MediaFile type="image/jpeg">https://cdn.example.com/ad.jpg</MediaFile></MediaFiles></Linear></Creative></Creatives></InLine></Ad></VAST>`
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/xml"}}, Body: io.NopCloser(strings.NewReader(vXML))}, nil
			default:
				if strings.HasPrefix(u, mockDeepL.URL) || strings.HasPrefix(u, mockOpenAI.URL) {
					return http.DefaultTransport.RoundTrip(r)
				}
				return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("unmocked: " + u))}, nil
			}
		}),
	})

	// Item #6 & #7: Automatic National Holidays + Upcoming Shifts + Offline QR + Manifest Playlist Switching (Item #5)
	holidays := api.ComputeNationalHolidays("IT", 2026)
	if holidays["2026-08-15"] != "Ferragosto" || holidays["2026-04-06"] == "" {
		t.Fatalf("expected Italian holidays Ferragosto & Pasquetta, got %+v", holidays)
	}
	openPl := &db.Playlist{WorkspaceID: wsModel.ID, Name: "Open Day Playlist"}
	if err := repo.SavePlaylist(ctx, openPl); err != nil {
		t.Fatalf("create open playlist: %v", err)
	}
	closedPl := &db.Playlist{WorkspaceID: wsModel.ID, Name: "Closed Duty Playlist"}
	if err := repo.SavePlaylist(ctx, closedPl); err != nil {
		t.Fatalf("create closed playlist: %v", err)
	}
	tpl := &db.Template{
		WorkspaceID: wsModel.ID,
		Name:        "Storefront Hours Template",
		Width:       1920,
		Height:      1080,
		Zones: []protocol.ZoneSpec{
			{ID: "main", Name: "Main", X: 0, Y: 0, W: 1, H: 1, ZIndex: 1, PlaylistID: openPl.ID},
		},
	}
	if err := repo.SaveTemplate(ctx, tpl); err != nil {
		t.Fatalf("create template: %v", err)
	}
	if err := repo.UpdateDeviceAssignment(ctx, devID, "Audit Display #1", "", tpl.ID); err != nil {
		t.Fatalf("assign template: %v", err)
	}

	// Configure Store closed 24/7 (so evaluated state is guaranteed CLOSED -> switched to closedPl.ID in manifest!)
	hrCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/hours-duty", adminToken, map[string]any{
		"name":         "Farmacia Auto",
		"slug":         "farmacia-auto",
		"country_code": "IT",
		"timezone":     "Europe/Rome",
		"weekly_hours": map[string]any{
			"mon": map[string]any{"closed": true}, "tue": map[string]any{"closed": true},
			"wed": map[string]any{"closed": true}, "thu": map[string]any{"closed": true},
			"fri": map[string]any{"closed": true}, "sat": map[string]any{"closed": true},
			"sun": map[string]any{"closed": true},
		},
		"open_playlist_id":    openPl.ID,
		"closed_playlist_id":  closedPl.ID,
		"fallback_venue_name": "Farmacia Notturna",
		"fallback_address":    "Via Roma 10",
		"fallback_lat":        45.4642,
		"fallback_lon":        9.1900,
	})
	if hrCreate.Code != http.StatusCreated {
		t.Fatalf("create hours duty: %d %s", hrCreate.Code, hrCreate.Body.String())
	}
	var hrCfg db.AdvHoursDutyConfig
	_ = json.Unmarshal(hrCreate.Body.Bytes(), &hrCfg)

	tomorrow := time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")
	nextDay := time.Now().UTC().AddDate(0, 0, 2).Format("2006-01-02")
	_ = doJSON(t, h, http.MethodPost, "/api/v1/adv/hours-duty/"+hrCfg.ID+"/roster/import", adminToken, map[string]any{
		"csv_text": "duty_date,venue_name,address,phone,latitude,longitude,open_hours\n" +
			tomorrow + ",Farmacia Nord,Via Nord 1,+3902001,45.47,9.18,24h\n" +
			nextDay + ",Farmacia Sud,Via Sud 2,+3902002,45.45,9.19,24h\n",
	})
	// Check automatic Italian holiday on 2026-08-15 without manual holidays[]!
	stFerragosto := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/hours-duty/farmacia-auto/state?at=2026-08-15T10:00:00Z", "", nil)
	if stFerragosto.Code != http.StatusOK || !strings.Contains(stFerragosto.Body.String(), `"holiday_name":"Ferragosto"`) {
		t.Fatalf("expected auto Ferragosto holiday name, got %d %s", stFerragosto.Code, stFerragosto.Body.String())
	}
	stNow := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/hours-duty/farmacia-auto/state", "", nil)
	if !strings.Contains(stNow.Body.String(), `"upcoming_shifts"`) || !strings.Contains(stNow.Body.String(), "Farmacia Nord") || !strings.Contains(stNow.Body.String(), "BEGIN:VCARD") || !strings.Contains(stNow.Body.String(), "geo:45.") {
		t.Fatalf("expected upcoming shifts + offline vCard + geo URI, got %s", stNow.Body.String())
	}
	// Verify signed device manifest actually switched zone playlist from openPl.ID -> closedPl.ID!
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	pubBytes, _ := wscrypto.DecodeBase64(wsModel.ServerPubEd25519)
	man, err := protocol.VerifyManifest(env, pubBytes)
	if err != nil {
		t.Fatalf("VerifyManifest: %v", err)
	}
	if len(man.Template.Zones) == 0 || man.Template.Zones[0].PlaylistID != closedPl.ID {
		t.Fatalf("expected manifest zone playlist switched to closedPl (%s), got %+v", closedPl.ID, man.Template.Zones)
	}

	// Item #8 & #11: Eco-Power public status + valid PDF ESG report
	ecoRec := doJSON(t, h, http.MethodPost, "/api/v1/adv/eco-power", adminToken, map[string]any{
		"name": "Lobby Screen Eco", "slug": "lobby-eco", "device_id": devID, "auto_sunset_dim": true, "night_dim_pct": 25,
	})
	var ecoCreated struct {
		Config db.AdvEcoPowerConfig `json:"config"`
	}
	_ = json.Unmarshal(ecoRec.Body.Bytes(), &ecoCreated)
	_ = doJSON(t, h, http.MethodPost, "/api/v1/adv/eco-power/"+ecoCreated.Config.ID+"/record", adminToken, map[string]any{
		"device_id": devID, "action": "dim", "protocol_used": "ddc_ci", "brightness_pct": 25, "duration_hours": 4.0,
	})
	ecoStatus := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/eco-power/lobby-eco/status", "", nil)
	if ecoStatus.Code != http.StatusOK || !strings.Contains(ecoStatus.Body.String(), `"sunrise_utc"`) || !strings.Contains(ecoStatus.Body.String(), `"total_kwh_saved"`) {
		t.Fatalf("eco status failed: %d %s", ecoStatus.Code, ecoStatus.Body.String())
	}
	ecoPDF := doJSON(t, h, http.MethodGet, "/api/v1/adv/eco-power/esg-report.pdf", adminToken, nil)
	if ecoPDF.Code != http.StatusOK || ecoPDF.Header().Get("Content-Type") != "application/pdf" || !strings.HasPrefix(ecoPDF.Body.String(), "%PDF-1.4") || !strings.Contains(ecoPDF.Body.String(), "%%EOF") {
		t.Fatalf("expected valid PDF ESG report, got code=%d ct=%s", ecoPDF.Code, ecoPDF.Header().Get("Content-Type"))
	}

	// Item #14: Scan & Check related cross-sell products
	skCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/scan-kiosks", adminToken, map[string]any{
		"name": "Cross-Sell Scanner", "slug": "cross-sell-1", "enable_cross_sell": true,
	})
	var skCfg db.AdvScanKiosk
	_ = json.Unmarshal(skCreate.Body.Bytes(), &skCfg)
	_ = doJSON(t, h, http.MethodPost, "/api/v1/adv/scan-kiosks/"+skCfg.ID+"/import", adminToken, map[string]any{
		"csv_text": "barcode,sku,name,price_cents,promo_price_cents,stock_qty,cross_sell_barcodes\n" +
			"8001001,COF-1,Espresso Pods,890,690,10,8001002\n" +
			"8001002,COF-2,Cappuccino Cups,450,0,8,\n",
	})
	skLook := doJSON(t, h, http.MethodPost, "/api/v1/public/adv/scan/cross-sell-1/lookup", "", map[string]any{"barcode": "8001001"})
	if skLook.Code != http.StatusOK || !strings.Contains(skLook.Body.String(), "Cappuccino Cups") {
		t.Fatalf("expected related_products cross-sell Cappuccino Cups, got %d %s", skLook.Code, skLook.Body.String())
	}

	// Item #15, #16, #17: Transit GTFS calendar.txt filtering + Binary GTFS-RT Protobuf decoding + departure_epoch
	trCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/transit", adminToken, map[string]any{
		"name":            "Protobuf Transit",
		"slug":            "pb-transit",
		"gtfs_static_url": "https://93.184.216.34/gtfs/cal-static.zip",
		"gtfs_rt_url":     "https://93.184.216.34/gtfs/rt.pb",
		"latitude":        45.4642,
		"longitude":       9.1900,
	})
	var trBoard db.AdvTransitBoard
	_ = json.Unmarshal(trCreate.Body.Bytes(), &trBoard)

	// Item #18: Auto-Localizer real DeepL & OpenAI API calls preserving protected glossary
	locDeepL := doJSON(t, h, http.MethodPost, "/api/v1/adv/localizer", adminToken, map[string]any{
		"name": "DeepL Slide", "slug": "deepl-slide", "source_locale": "en", "target_locales": []string{"de"},
		"source_title": "Welcome to WhySignage", "source_body": "Radio Granellìk live",
		"glossary": []string{"WhySignage", "Radio Granellìk"}, "provider": "deepl", "api_key": "deepl-real-test-key:fx",
	})
	var locDL db.AdvLocalizerSlide
	_ = json.Unmarshal(locDeepL.Body.Bytes(), &locDL)
	dlResp := doJSON(t, h, http.MethodPost, "/api/v1/adv/localizer/"+locDL.ID+"/translate", adminToken, nil)
	if dlResp.Code != http.StatusOK || deepLHits == 0 || !strings.Contains(dlResp.Body.String(), "DE: Welcome to WhySignage") || !strings.Contains(dlResp.Body.String(), "Radio Granellìk") {
		t.Fatalf("expected real DeepL call with preserved glossary, got %d hits=%d %s", dlResp.Code, deepLHits, dlResp.Body.String())
	}
	locOAI := doJSON(t, h, http.MethodPost, "/api/v1/adv/localizer", adminToken, map[string]any{
		"name": "OpenAI Slide", "slug": "oai-slide", "source_locale": "en", "target_locales": []string{"fr"},
		"source_title": "WhySignage & Radio Granellìk", "glossary": []string{"WhySignage", "Radio Granellìk"},
		"provider": "openai", "api_key": "sk-test-oai-999",
	})
	var locOA db.AdvLocalizerSlide
	_ = json.Unmarshal(locOAI.Body.Bytes(), &locOA)
	oaResp := doJSON(t, h, http.MethodPost, "/api/v1/adv/localizer/"+locOA.ID+"/translate", adminToken, nil)
	if oaResp.Code != http.StatusOK || openAIHits == 0 || !strings.Contains(oaResp.Body.String(), "FR: Bienvenue a WhySignage \\u0026 Radio Granellìk") && !strings.Contains(oaResp.Body.String(), "WhySignage & Radio Granellìk") {
		t.Fatalf("expected real OpenAI call preserving glossary, got %d hits=%d %s", oaResp.Code, openAIHits, oaResp.Body.String())
	}

	// Item #20: Smart Web Clipper using executable mock Chromium script -> real image/png capture
	tmpScriptDir := t.TempDir()
	fakeChrome := filepath.Join(tmpScriptDir, "fake-chrome.sh")
	scriptBody := "#!/bin/sh\nfor a in \"$@\"; do\n  case \"$a\" in --screenshot=*) out=\"${a#--screenshot=}\"; printf '\\x89PNG\\r\\n\\x1a\\nMOCKPNGDATA1234567890' > \"$out\"; exit 0 ;; esac\ndone\nexit 1\n"
	if err := os.WriteFile(fakeChrome, []byte(scriptBody), 0755); err != nil {
		t.Fatalf("write fake chrome: %v", err)
	}
	t.Setenv("CHROMIUM_BIN", fakeChrome)
	wcRec := doJSON(t, h, http.MethodPost, "/api/v1/adv/clippers", adminToken, map[string]any{
		"name": "Chromium Clipper", "slug": "chromium-clip", "target_url": "https://93.184.216.34/clipper/chromium.html", "refresh_interval_min": 5,
	})
	var wcCfg db.AdvWebClipper
	_ = json.Unmarshal(wcRec.Body.Bytes(), &wcCfg)

	// Item #21: Programmatic DOOH public /creative fill endpoint
	doohRec := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast", adminToken, map[string]any{
		"name": "Public VAST Slot", "slug": "pub-vast", "vast_tag_url": "https://93.184.216.34/vast/public.xml", "floor_cpm": 5.0,
	})
	if doohRec.Code != http.StatusCreated {
		t.Fatalf("create dooh: %d", doohRec.Code)
	}
	doohCreative := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/dooh/pub-vast/creative?device_id="+devID, "", nil)
	if doohCreative.Code != http.StatusOK || !strings.Contains(doohCreative.Body.String(), `"filled":true`) || !strings.Contains(doohCreative.Body.String(), "Coffee Spotlight") {
		t.Fatalf("expected public DOOH creative fill, got %d %s", doohCreative.Code, doohCreative.Body.String())
	}

	// Item #23: Internal Comms Bridge Teams Graph + SharePoint Graph parsing
	cbTeams := doJSON(t, h, http.MethodPost, "/api/v1/adv/comms-bridges", adminToken, map[string]any{
		"name": "MS Teams Bridge", "slug": "ms-teams", "provider": "teams",
		"feed_url": "https://93.184.216.34/graph/teams/messages", "auth_token": "graph-token-123",
	})
	var teamsBridge db.AdvCommsBridge
	_ = json.Unmarshal(cbTeams.Body.Bytes(), &teamsBridge)
	cbSP := doJSON(t, h, http.MethodPost, "/api/v1/adv/comms-bridges", adminToken, map[string]any{
		"name": "SharePoint Graph Bridge", "slug": "ms-sp", "provider": "sharepoint",
		"feed_url": "https://93.184.216.34/graph/sharepoint/items", "auth_token": "graph-token-123",
	})
	var spBridge db.AdvCommsBridge
	_ = json.Unmarshal(cbSP.Body.Bytes(), &spBridge)

	// Item #4, #5, #8: Background Scheduler automatic pass runs Transit, Clipper, Comms, Eco-Power, Hours-Duty!
	sched := workers.NewScheduler(repo, srv.Hub(), nil)
	sched.SetAdvancedSyncHook(srv.RunAdvancedSuiteBackgroundTick)
	count1 := sched.SyncAdvancedSuiteAll(context.Background())
	if count1 < 5 {
		t.Fatalf("expected scheduler pass to process >= 5 adv items, got %d", count1)
	}

	// Verify Transit Protobuf + calendar.txt worked via scheduler
	trPub := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/transit/pb-transit/board", "", nil)
	trBody := trPub.Body.String()
	if trPub.Code != http.StatusOK || !strings.Contains(trBody, `"mode":"realtime"`) || !strings.Contains(trBody, "Sciopero trasporti dalle 21:00") || !strings.Contains(trBody, `"route_short":"M1"`) || strings.Contains(trBody, `"route_short":"M3"`) || !strings.Contains(trBody, `"departure_epoch":`) {
		t.Fatalf("transit protobuf + calendar filter + live epoch failed: %d %s", trPub.Code, trBody)
	}

	// Verify Clipper produced PNG via Chromium mock binary
	wcPub := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/clippers/chromium-clip/snapshot", "", nil)
	if !strings.Contains(wcPub.Body.String(), `"snapshot_mime":"image/png"`) {
		t.Fatalf("expected PNG snapshot from headless chromium, got %s", wcPub.Body.String())
	}

	// Verify Teams Graph (ignoring systemEventMessage, stripping HTML) & SharePoint Graph ingested via scheduler
	teamsFeed := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/comms/ms-teams/feed", "", nil)
	if !strings.Contains(teamsFeed.Body.String(), "Maria Rossi") || !strings.Contains(teamsFeed.Body.String(), "Update with Safety briefing") || strings.Contains(teamsFeed.Body.String(), "joined") {
		t.Fatalf("unexpected Teams Graph feed: %s", teamsFeed.Body.String())
	}
	spFeed := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/comms/ms-sp/feed", "", nil)
	if !strings.Contains(spFeed.Body.String(), "SharePoint News") || !strings.Contains(spFeed.Body.String(), "Cafeteria menu updated") {
		t.Fatalf("unexpected SharePoint Graph feed: %s", spFeed.Body.String())
	}

	// Force re-sync Teams manually -> deduplication must insert 0 duplicates!
	reSync := doJSON(t, h, http.MethodPost, "/api/v1/adv/comms-bridges/"+teamsBridge.ID+"/sync", adminToken, nil)
	if !strings.Contains(reSync.Body.String(), `"ingested":0`) {
		t.Fatalf("expected deduplication ingested=0 on repeated poll, got %s", reSync.Body.String())
	}
	_ = trBoard
	_ = wcCfg
	_ = spBridge
}
