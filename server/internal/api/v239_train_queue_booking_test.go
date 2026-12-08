package api_test

import (
	"bytes"
	"encoding/json"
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

func newV240JSONReq(t *testing.T, method, path string, body any) *http.Request {
	t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestV239TrainFIDSEndToEnd(t *testing.T) {
	srv, _, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	token := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminTokenOr(token), wsModel.ServerID, "v239 Train Display")

	// 1. Store catalog lists com.whysignage.train-fids
	catRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/store", token, nil)
	if catRec.Code != http.StatusOK || !strings.Contains(catRec.Body.String(), `"com.whysignage.train-fids"`) {
		t.Fatalf("expected com.whysignage.train-fids in store, got %d", catRec.Code)
	}

	// 2. Directory lookup returns Milano Centrale & Swiss Open Data stations
	dirRec := doJSON(t, h, http.MethodGet, "/api/v1/train/directory?q=Milano", token, nil)
	if dirRec.Code != http.StatusOK || !strings.Contains(dirRec.Body.String(), "Milano Centrale") {
		t.Fatalf("expected Milano Centrale in train directory, got %d %s", dirRec.Code, dirRec.Body.String())
	}

	// 3. Mock upstream HTTP feeds across free commercial open data sources + custom SSRF IP feed
	srv.SetTrainHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			u := r.URL.String()
			switch {
			case strings.Contains(u, "transport.opendata.ch"):
				body := `{"stationboard":[{"name":"EC 158","category":"EC","number":"158","operator":"SBB","to":"Zürich HB","stop":{"departure":"2026-12-07T14:25:00+01:00","delay":5,"platform":"4","prognosis":{"platform":"4"}}}]}`
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			case strings.Contains(u, "rata.digitraffic.fi"):
				body := `[{"trainNumber":27,"trainType":"IC","trainCategory":"Long-distance","cancelled":false,"timeTableRows":[{"stationShortCode":"HKI","type":"DEPARTURE","commercialStop":true,"commercialTrack":"7","scheduledTime":"2026-12-07T15:00:00Z","differenceInMinutes":0},{"stationShortCode":"TPE","type":"ARRIVAL","commercialStop":true,"scheduledTime":"2026-12-07T16:40:00Z"}]}]`
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			case strings.Contains(u, "api.irail.be"):
				body := `{"departures":{"departure":[{"station":"Antwerpen-Centraal","time":"1796730000","delay":"0","platform":"10","vehicle":"BE.NMBS.IC2031","canceled":"0"}]}}`
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			case strings.Contains(u, "api.entur.io"):
				body := `{"data":{"stopPlace":{"estimatedCalls":[{"realtime":true,"aimedDepartureTime":"2026-12-07T15:10:00+01:00","expectedDepartureTime":"2026-12-07T15:12:00+01:00","cancellation":false,"quay":{"publicCode":"11"},"destinationDisplay":{"frontText":"Bergen"},"serviceJourney":{"line":{"publicCode":"F4"}}}]}}}`
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			default:
				body := `{"departures":[{"train_number":"R 2550","train_category":"REG","destination":"Como S. Giovanni","scheduled_time":"16:05","platform":"18","status":"ON TIME"}]}`
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			}
		}),
	})

	// Test SSRF rejection on loopback custom_feed_url
	badRec := doJSON(t, h, http.MethodPost, "/api/v1/train/boards", token, map[string]any{
		"name":            "Blocked SSRF",
		"station_code":    "MI",
		"provider":        "custom_feed",
		"custom_feed_url": "http://127.0.0.1:8080/internal.json",
	})
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on loopback custom_feed_url, got %d", badRec.Code)
	}

	// Test Swiss Open Data board + manual shuttle + Solari HTML + Arabic RTL + Quick Playlist + Signed Manifest
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/train/boards", token, map[string]any{
		"name":                "Hotel Centrale Solari",
		"slug":                "hotel-centrale",
		"station_code":        "Milano Centrale",
		"station_name":        "Milano Centrale",
		"country":             "IT",
		"timezone":            "Europe/Rome",
		"direction":           "both",
		"provider":            "swiss_opendata",
		"display_style":       "splitflap",
		"theme":               "solari-classic",
		"hotel_name":          "Grand Hotel Stazione",
		"hotel_transfer_note": "3 min walk from Entrance East",
		"default_locale":      "it",
		"enable_flap_sound":   true,
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 train board, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)

	// Verify Digitraffic FI, iRail BE, Entur NO & public-IP custom_feed all parse cleanly
	for _, spec := range []map[string]any{
		{"name": "FI HKI", "station_code": "HKI", "provider": "digitraffic_fi", "display_style": "modern-rail"},
		{"name": "BE BRU", "station_code": "Brussels-Central", "provider": "irail_be", "display_style": "modern-rail"},
		{"name": "NO OSL", "station_code": "NSR:StopPlace:59872", "provider": "entur_no", "display_style": "modern-rail"},
		{"name": "Custom IP", "station_code": "MI", "provider": "custom_feed", "custom_feed_url": "https://93.184.216.34/trains.json", "display_style": "modern-rail"},
	} {
		r := doJSON(t, h, http.MethodPost, "/api/v1/train/boards", token, spec)
		if r.Code != http.StatusCreated {
			t.Fatalf("provider %v failed: %d %s", spec["provider"], r.Code, r.Body.String())
		}
	}

	// Add manual shuttle entry
	manRec := doJSON(t, h, http.MethodPost, "/api/v1/train/boards/"+created.ID+"/entries", token, map[string]any{
		"direction":      "departures",
		"train_number":   "SHU 01",
		"train_category": "SHUTTLE",
		"destination":    "STAZIONE NORD",
		"scheduled_time": "14:15",
		"platform":       "LOBBY",
		"status":         "ON TIME",
	})
	if manRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 manual train entry, got %d: %s", manRec.Code, manRec.Body.String())
	}

	// Public departures merges Swiss Open Data EC 158 + Manual SHU 01 with attribution
	pubRec := doJSON(t, h, http.MethodGet, "/api/v1/public/train/hotel-centrale/departures?locale=it", "", nil)
	if pubRec.Code != http.StatusOK ||
		!strings.Contains(pubRec.Body.String(), "EC 158") ||
		!strings.Contains(pubRec.Body.String(), "SHU 01") ||
		!strings.Contains(pubRec.Body.String(), "opentransportdata.swiss") {
		t.Fatalf("expected merged swiss_opendata + manual shuttle, got %d %s", pubRec.Code, pubRec.Body.String())
	}

	// Solari board HTML in Italian & Arabic RTL + embeddable CSP frame-ancestors (omits X-Frame-Options)
	boardRec := doJSON(t, h, http.MethodGet, "/train/board/hotel-centrale?locale=it", "", nil)
	if boardRec.Code != http.StatusOK || !strings.Contains(boardRec.Body.String(), "flap-char") || !strings.Contains(boardRec.Body.String(), "PARTENZE") {
		t.Fatalf("expected solari split-flap train page, got %d", boardRec.Code)
	}
	if boardRec.Header().Get("X-Frame-Options") != "" || !strings.Contains(boardRec.Header().Get("Content-Security-Policy"), "frame-ancestors") {
		t.Fatalf("expected embeddable CSP frame-ancestors without X-Frame-Options on /train/board, got xfo=%q csp=%q",
			boardRec.Header().Get("X-Frame-Options"), boardRec.Header().Get("Content-Security-Policy"))
	}
	rtlRec := doJSON(t, h, http.MethodGet, "/train/board/hotel-centrale?locale=ar", "", nil)
	if rtlRec.Code != http.StatusOK || !strings.Contains(rtlRec.Body.String(), `dir="rtl"`) {
		t.Fatalf("expected RTL dir on arabic train board, got %d", rtlRec.Code)
	}

	// Quick playlist creation
	plRec := doJSON(t, h, http.MethodPost, "/api/v1/train/boards/"+created.ID+"/quick-playlist", token, map[string]any{"locale": "en"})
	if plRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 quick playlist, got %d: %s", plRec.Code, plRec.Body.String())
	}

	// Signed Device Manifest embeds cached Train FIDS snapshots (Kind: "train_fids")
	manDevRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	if manDevRec.Code != http.StatusOK {
		t.Fatalf("device manifest failed: %d %s", manDevRec.Code, manDevRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manDevRec.Body.Bytes(), &env)
	pubBytes, _ := wscrypto.DecodeBase64(wsModel.ServerPubEd25519)
	man, err := protocol.VerifyManifest(env, pubBytes)
	if err != nil {
		t.Fatalf("VerifyManifest failed: %v", err)
	}
	foundTrainDS := false
	for _, ds := range man.DataSources {
		if ds.Kind == "train_fids" && len(ds.CachedRows) > 1 {
			foundTrainDS = true
			break
		}
	}
	if !foundTrainDS {
		t.Fatalf("expected train_fids DataSource snapshot embedded in device manifest, got %+v", man.DataSources)
	}
}

func adminTokenOr(t string) string { return t }

func TestV240QueueUltraSecureWebAndAppBookingEndToEnd(t *testing.T) {
	srv, _, _ := newTestServerInstance(t)
	srv.SetBookingRateLimiterForTest(25, time.Minute)
	h := srv.Handler()
	token := setupAdminToken(t, h)

	// Verify Store updates com.whysignage.queue to v2.40.0
	catRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/store", token, nil)
	if catRec.Code != http.StatusOK || !strings.Contains(catRec.Body.String(), `"queue:secure_app_embed_and_calendar"`) {
		t.Fatalf("expected v2.40 queue features in store catalog, got %d", catRec.Code)
	}

	// 1. Create Queue location, service, counter
	locRec := doJSON(t, h, http.MethodPost, "/api/v1/queue/locations", token, map[string]any{
		"name":           "Studio Medico Centrale",
		"slug":           "studio-centrale",
		"timezone":       "UTC",
		"default_locale": "it",
		"status":         "open",
	})
	if locRec.Code != http.StatusCreated {
		t.Fatalf("create queue location: %d %s", locRec.Code, locRec.Body.String())
	}
	var locDetail struct {
		Location struct {
			ID string `json:"id"`
		} `json:"location"`
	}
	_ = json.Unmarshal(locRec.Body.Bytes(), &locDetail)
	locID := locDetail.Location.ID

	svcRec := doJSON(t, h, http.MethodPost, "/api/v1/queue/locations/"+locID+"/services", token, map[string]any{
		"code":   "V",
		"name":   "Visita Specialistica",
		"active": true,
	})
	if svcRec.Code != http.StatusCreated {
		t.Fatalf("create service: %d", svcRec.Code)
	}
	var svcOut struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(svcRec.Body.Bytes(), &svcOut)

	// 2. Reject wildcard embed origin
	wildRec := doJSON(t, h, http.MethodPut, "/api/v1/queue/locations/"+locID+"/booking-config", token, map[string]any{
		"enabled":               true,
		"allowed_embed_origins": "https://*.example.com",
	})
	if wildRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting wildcard origin, got %d", wildRec.Code)
	}

	// Empty embed allowlist => strict SAMEORIGIN + CSP frame-ancestors 'self'
	allOpenWeek := make([]db.WeeklyDaySchedule, 7)
	for i := 0; i < 7; i++ {
		allOpenWeek[i] = db.WeeklyDaySchedule{
			DayOfWeek: i,
			Open:      true,
			Ranges:    []db.BookingTimeRange{{Start: "09:00", End: "12:00"}},
		}
	}
	cfgEmptyRec := doJSON(t, h, http.MethodPut, "/api/v1/queue/locations/"+locID+"/booking-config", token, map[string]any{
		"enabled":               true,
		"booking_mode":          "exact_time",
		"slot_duration_min":     30,
		"max_bookings_per_slot": 2,
		"weekly_schedule":       allOpenWeek,
		"allowed_embed_origins": "",
	})
	if cfgEmptyRec.Code != http.StatusOK {
		t.Fatalf("save initial config: %d %s", cfgEmptyRec.Code, cfgEmptyRec.Body.String())
	}
	selfPageRec := doJSON(t, h, http.MethodGet, "/queue/book/studio-centrale", "", nil)
	if selfPageRec.Header().Get("Content-Security-Policy") != "frame-ancestors 'self'" ||
		selfPageRec.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Fatalf("expected strict frame-ancestors 'self' & SAMEORIGIN, got CSP=%q XFO=%q",
			selfPageRec.Header().Get("Content-Security-Policy"), selfPageRec.Header().Get("X-Frame-Options"))
	}

	// 3. Configure allowlisted origin + mandatory HMAC app signature + holiday exception
	cfgRec := doJSON(t, h, http.MethodPut, "/api/v1/queue/locations/"+locID+"/booking-config", token, map[string]any{
		"enabled":               true,
		"booking_mode":          "time_window",
		"slot_duration_min":     30,
		"max_bookings_per_slot": 2,
		"weekly_schedule":       allOpenWeek,
		"allowed_embed_origins": "https://clinic.example.com",
		"require_app_signature": true,
		"require_email":         true,
	})
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("save allowlisted config: %d %s", cfgRec.Code, cfgRec.Body.String())
	}

	embedPageRec := doJSON(t, h, http.MethodGet, "/queue/book/studio-centrale?embed=1", "", nil)
	if embedPageRec.Header().Get("Content-Security-Policy") != "frame-ancestors 'self' https://clinic.example.com" {
		t.Fatalf("expected dynamic CSP allowlist, got %q", embedPageRec.Header().Get("Content-Security-Policy"))
	}

	tomorrow := time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")
	holiday := time.Now().UTC().AddDate(0, 0, 2).Format("2006-01-02")
	excRec := doJSON(t, h, http.MethodPost, "/api/v1/queue/locations/"+locID+"/booking-exceptions", token, map[string]any{
		"exception_date": holiday,
		"is_closed":      true,
		"note":           "Closed Holiday",
	})
	if excRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 holiday exception, got %d", excRec.Code)
	}

	// 4. Fetch calendar + challenge_token + mint signed HMAC Embed Token
	calRec := doJSON(t, h, http.MethodGet, "/api/v1/public/queue/studio-centrale/booking/calendar?from="+tomorrow+"&days=3", "", nil)
	if calRec.Code != http.StatusOK {
		t.Fatalf("calendar fetch failed: %d", calRec.Code)
	}
	var calOut struct {
		ChallengeToken string `json:"challenge_token"`
	}
	_ = json.Unmarshal(calRec.Body.Bytes(), &calOut)

	tokRec := doJSON(t, h, http.MethodPost, "/api/v1/queue/locations/"+locID+"/booking-embed-token", token, map[string]any{
		"ttl_minutes":  30,
		"external_ref": "app-user-77",
	})
	if tokRec.Code != http.StatusOK {
		t.Fatalf("embed token mint failed: %d", tokRec.Code)
	}
	var tokOut struct {
		EmbedToken string `json:"embed_token"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &tokOut)

	// 5. Security rejections: honeypot, unauthorized cross-origin, missing HMAC signature
	hpRec := doJSON(t, h, http.MethodPost, "/api/v1/public/queue/studio-centrale/appointments", "", map[string]any{
		"service_id":       svcOut.ID,
		"appointment_date": tomorrow,
		"slot_start":       "09:00",
		"customer_name":    "Bot",
		"customer_email":   "bot@example.com",
		"website_hp":       "http://spam.invalid",
		"challenge_token":  calOut.ChallengeToken,
	})
	if hpRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on honeypot trap, got %d", hpRec.Code)
	}

	evilOriginReq := newV240JSONReq(t, http.MethodPost, "/api/v1/public/queue/studio-centrale/appointments", map[string]any{
		"service_id":       svcOut.ID,
		"appointment_date": tomorrow,
		"slot_start":       "09:00",
		"customer_name":    "Evil Site",
		"customer_email":   "evil@example.com",
		"challenge_token":  calOut.ChallengeToken,
	})
	evilOriginReq.Header.Set("Origin", "https://phishing.invalid")
	evilRec := executeHTTPReq(h, evilOriginReq)
	if evilRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on unauthorized Origin, got %d", evilRec.Code)
	}

	unsignedReq := newV240JSONReq(t, http.MethodPost, "/api/v1/public/queue/studio-centrale/appointments", map[string]any{
		"service_id":       svcOut.ID,
		"appointment_date": tomorrow,
		"slot_start":       "09:00",
		"customer_name":    "Unsigned User",
		"customer_email":   "unsigned@example.com",
		"challenge_token":  calOut.ChallengeToken,
	})
	unsignedReq.Header.Set("Origin", "https://clinic.example.com")
	unsignedRec := executeHTTPReq(h, unsignedReq)
	if unsignedRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when require_app_signature=true and X-WhySignage-Embed-Token is missing, got %d", unsignedRec.Code)
	}

	// 6. Valid signed Embed/App Booking -> Check-in QR SVG -> Admin Check-in into Live Prioritized Queue -> CSV Export
	goodReq := newV240JSONReq(t, http.MethodPost, "/api/v1/public/queue/studio-centrale/appointments", map[string]any{
		"service_id":       svcOut.ID,
		"appointment_date": tomorrow,
		"slot_start":       "09:00",
		"customer_name":    "Mario Rossi",
		"customer_email":   "mario@example.com",
		"external_ref":     "app-user-77",
	})
	goodReq.Header.Set("Origin", "https://clinic.example.com")
	goodReq.Header.Set("X-WhySignage-Embed-Token", tokOut.EmbedToken)
	goodRec := executeHTTPReq(h, goodReq)
	if goodRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 signed app booking, got %d: %s", goodRec.Code, goodRec.Body.String())
	}
	if goodRec.Header().Get("Access-Control-Allow-Origin") != "https://clinic.example.com" {
		t.Fatalf("expected strict CORS echo for allowlisted origin, got %q", goodRec.Header().Get("Access-Control-Allow-Origin"))
	}
	var booked struct {
		Appointment db.QueueAppointment `json:"appointment"`
	}
	_ = json.Unmarshal(goodRec.Body.Bytes(), &booked)
	if !strings.HasPrefix(booked.Appointment.ReferenceCode, "BK-") || booked.Appointment.ManageToken == "" {
		t.Fatalf("expected reference code & manage token, got %+v", booked.Appointment)
	}

	qrRec := doJSON(t, h, http.MethodGet, "/api/v1/public/queue-appointment/"+booked.Appointment.ManageToken+"/qr.svg", "", nil)
	if qrRec.Code != http.StatusOK || !strings.Contains(qrRec.Body.String(), "<svg") {
		t.Fatalf("expected appointment QR SVG, got %d", qrRec.Code)
	}

	// Admin 1-click check-in converts appointment into prioritized live queue_ticket
	ciRec := doJSON(t, h, http.MethodPost, "/api/v1/queue/appointments/"+booked.Appointment.ID+"/checkin", token, map[string]any{})
	if ciRec.Code != http.StatusOK || !strings.Contains(ciRec.Body.String(), `"ticket_code":"V001"`) {
		t.Fatalf("expected 200 admin check-in with live ticket V001, got %d: %s", ciRec.Code, ciRec.Body.String())
	}

	// CSV Export includes reference code and live ticket
	csvRec := doJSON(t, h, http.MethodGet, "/api/v1/queue/locations/"+locID+"/appointments.csv", token, nil)
	if csvRec.Code != http.StatusOK || !strings.Contains(csvRec.Body.String(), booked.Appointment.ReferenceCode) {
		t.Fatalf("expected CSV export with booking reference, got %d", csvRec.Code)
	}
}
