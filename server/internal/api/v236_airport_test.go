package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestV236AirportFIDSEndToEnd(t *testing.T) {
	srv, _, _ := newTestServerInstance(t)
	h := srv.Handler()
	token := setupAdminToken(t, h)

	// Verify Store contains com.whysignage.airport-fids
	catRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/store", token, nil)
	if catRec.Code != http.StatusOK || !strings.Contains(catRec.Body.String(), `"com.whysignage.airport-fids"`) {
		t.Fatalf("expected com.whysignage.airport-fids in store, got %d", catRec.Code)
	}

	// 1. Airport Directory lookup
	dirRec := doJSON(t, h, http.MethodGet, "/api/v1/airport/directory?q=MXP", token, nil)
	if dirRec.Code != http.StatusOK || !strings.Contains(dirRec.Body.String(), "Malpensa") {
		t.Fatalf("expected Malpensa in directory, got %d %s", dirRec.Code, dirRec.Body.String())
	}

	// 2. Inject in-memory RoundTripper for Avinor XML feed
	srv.SetAirportHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			xmlBody := `<?xml version="1.0" encoding="UTF-8"?>
<airport name="OSL">
  <flights>
    <flight uniqueID="av1">
      <airline>SK</airline>
      <flight_id>SK 456</flight_id>
      <arr_dep>D</arr_dep>
      <schedule_time>2026-12-07T14:30:00Z</schedule_time>
      <airport>CPH</airport>
      <gate>D4</gate>
      <status code="E" time="2026-12-07T14:30:00Z"/>
    </flight>
  </flights>
</airport>`
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/xml"}},
				Body:       io.NopCloser(strings.NewReader(xmlBody)),
			}, nil
		}),
	})

	// Create Solari Split-Flap board for Hotel Concierge
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/airport/boards", token, map[string]any{
		"name":                "Grand Hotel Terminal FIDS",
		"slug":                "hotel-solari",
		"airport_iata":        "OSL",
		"airport_name":        "Oslo Gardermoen",
		"direction":           "both",
		"provider":            "avinor",
		"display_style":       "splitflap",
		"theme":               "solari-classic",
		"hotel_name":          "Grand Hotel Terminal",
		"hotel_transfer_note": "Shuttle leaves every 20 min from Bay 3",
		"default_locale":      "it",
		"enable_flap_sound":   true,
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)

	// 3. Add manual VIP flight / shuttle override
	manRec := doJSON(t, h, http.MethodPost, "/api/v1/airport/boards/"+created.ID+"/flights", token, map[string]any{
		"direction":      "departures",
		"flight_number":  "VIP 01",
		"airline":        "Hotel Shuttle",
		"city":           "TERMINAL 1",
		"airport_code":   "OSL",
		"scheduled_time": "14:15",
		"estimated_time": "14:15",
		"gate":           "BAY3",
		"status":         "ON TIME",
	})
	if manRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 manual flight, got %d: %s", manRec.Code, manRec.Body.String())
	}

	// 4. Fetch public flights -> merges Avinor SK 456 + Manual VIP 01
	pubRec := doJSON(t, h, http.MethodGet, "/api/v1/public/airport/hotel-solari/flights?locale=it", "", nil)
	if pubRec.Code != http.StatusOK || !strings.Contains(pubRec.Body.String(), "SK 456") || !strings.Contains(pubRec.Body.String(), "VIP 01") {
		t.Fatalf("expected merged avinor + manual flights, got %d %s", pubRec.Code, pubRec.Body.String())
	}

	// 5. Render Solari Split-Flap FIDS board HTML in Italian & Arabic RTL
	boardRec := doJSON(t, h, http.MethodGet, "/airport/board/hotel-solari?locale=it", "", nil)
	if boardRec.Code != http.StatusOK || !strings.Contains(boardRec.Body.String(), "flap-char") || !strings.Contains(boardRec.Body.String(), "PARTENZE") {
		t.Fatalf("expected solari splitflap board HTML, got %d", boardRec.Code)
	}

	rtlRec := doJSON(t, h, http.MethodGet, "/airport/board/hotel-solari?locale=ar", "", nil)
	if rtlRec.Code != http.StatusOK || !strings.Contains(rtlRec.Body.String(), `dir="rtl"`) {
		t.Fatalf("expected dir=rtl for Arabic, got %d", rtlRec.Code)
	}

	// 6. Quick playlist
	qpRec := doJSON(t, h, http.MethodPost, "/api/v1/airport/boards/"+created.ID+"/quick-playlist", token, map[string]any{
		"locale":        "it",
		"display_style": "splitflap",
	})
	if qpRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 playlist, got %d", qpRec.Code)
	}
}
