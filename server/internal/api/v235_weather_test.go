package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestV235WeatherProEndToEnd(t *testing.T) {
	srv, _, _ := newTestServerInstance(t)
	h := srv.Handler()
	token := setupAdminToken(t, h)

	// Verify upgraded Weather Pro entry in Plugin Store
	catRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/store", token, nil)
	if catRec.Code != http.StatusOK || !strings.Contains(catRec.Body.String(), `"2.35.0"`) {
		t.Fatalf("expected weather-widget 2.35.0 in store, got %d", catRec.Code)
	}

	// Inject deterministic in-memory RoundTripper for MET Norway + OpenWeatherMap
	var metCalls int
	srv.SetWeatherHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.Contains(r.URL.Host, "met.no") {
				metCalls++
				body := `{
					"properties": {
						"timeseries": [
							{
								"time": "2026-12-07T12:00:00Z",
								"data": {
									"instant": {
										"details": {
											"air_temperature": 21.4,
											"relative_humidity": 52.0,
											"wind_speed": 3.5,
											"wind_from_direction": 180.0,
											"air_pressure_at_sea_level": 1018.0,
											"ultraviolet_index_clear_sky": 4.2
										}
									},
									"next_1_hours": { "summary": { "symbol_code": "clearsky_day" } }
								}
							},
							{
								"time": "2026-12-07T15:00:00Z",
								"data": {
									"instant": { "details": { "air_temperature": 19.2, "wind_speed": 2.8 } },
									"next_1_hours": { "summary": { "symbol_code": "partlycloudy_day" } }
								}
							}
						]
					}
				}`
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
				}, nil
			}
			body := `{
				"list": [
					{
						"dt_txt": "2026-12-07 12:00:00",
						"main": { "temp": 16.5, "feels_like": 15.8, "temp_min": 14.0, "temp_max": 18.0, "humidity": 70, "pressure": 1012 },
						"weather": [{ "id": 500, "description": "light rain" }],
						"wind": { "speed": 5.0, "deg": 240 },
						"pop": 0.65
					}
				]
			}`
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		}),
	})

	// 1. Create MET Norway config (no custom endpoint needed — official MET Norway host intercepted in-memory)
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/weather/configs", token, map[string]any{
		"name":           "Milan Lobby Weather",
		"slug":           "milan-lobby",
		"city":           "Milan",
		"country":        "IT",
		"latitude":       45.4642,
		"longitude":      9.1900,
		"provider":       "met_norway",
		"units":          "metric",
		"default_locale": "it",
		"layout":         "fullscreen",
		"theme":          "broadcast-navy",
		"cache_ttl_sec":  600,
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)

	// 2. Public fetch populates cache (call 1 -> hits metMock)
	pub1Rec := doJSON(t, h, http.MethodGet, "/api/v1/public/weather/milan-lobby/data?locale=it", "", nil)
	var pub1 struct {
		Cached   bool `json:"cached"`
		Snapshot *struct {
			Provider string  `json:"provider"`
			TempC    float64 `json:"temp_c"`
		} `json:"snapshot"`
	}
	_ = json.Unmarshal(pub1Rec.Body.Bytes(), &pub1)
	if pub1.Snapshot == nil || pub1.Snapshot.TempC != 21.4 || pub1.Cached {
		t.Fatalf("expected fresh met_norway snapshot, got %+v", pub1)
	}

	// 3. Second public fetch uses server-side cache (metCalls still 1)
	pub2Rec := doJSON(t, h, http.MethodGet, "/api/v1/public/weather/milan-lobby/data", "", nil)
	var pub2 struct {
		Cached bool `json:"cached"`
	}
	_ = json.Unmarshal(pub2Rec.Body.Bytes(), &pub2)
	if !pub2.Cached || metCalls != 1 {
		t.Fatalf("expected cache hit (cached=%v, metCalls=%d)", pub2.Cached, metCalls)
	}

	// 4. Render Weather Board HTML in Italian
	boardRec := doJSON(t, h, http.MethodGet, "/weather/board/milan-lobby?locale=it", "", nil)
	if boardRec.Code != http.StatusOK || !strings.Contains(boardRec.Body.String(), "Sereno") || !strings.Contains(boardRec.Body.String(), "21°C") {
		t.Fatalf("unexpected board html: %d %s", boardRec.Code, boardRec.Body.String())
	}

	// 5. Update config to OpenWeatherMap BYO key & trigger explicit refresh
	updRec := doJSON(t, h, http.MethodPut, "/api/v1/weather/configs/"+created.ID, token, map[string]any{
		"provider": "openweathermap",
		"api_key":  "owm-secret-test-key",
	})
	var sanitized struct {
		APIKey string `json:"api_key"`
	}
	_ = json.Unmarshal(updRec.Body.Bytes(), &sanitized)
	if sanitized.APIKey == "owm-secret-test-key" {
		t.Fatalf("api_key must be masked in API responses")
	}

	refRec := doJSON(t, h, http.MethodPost, "/api/v1/weather/configs/"+created.ID+"/refresh", token, nil)
	var refOut struct {
		CachedSnapshot *struct {
			Provider  string  `json:"provider"`
			Condition string  `json:"condition"`
			TempC     float64 `json:"temp_c"`
		} `json:"cached_snapshot"`
	}
	_ = json.Unmarshal(refRec.Body.Bytes(), &refOut)
	if refOut.CachedSnapshot == nil || refOut.CachedSnapshot.Condition != "rain" || refOut.CachedSnapshot.TempC != 16.5 {
		t.Fatalf("unexpected refreshed owm snapshot: %+v", refOut)
	}

	// 6. Quick playlist
	qpRec := doJSON(t, h, http.MethodPost, "/api/v1/weather/configs/"+created.ID+"/quick-playlist", token, map[string]any{"locale": "it"})
	if qpRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 playlist, got %d", qpRec.Code)
	}
}
