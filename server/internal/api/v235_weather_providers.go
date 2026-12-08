package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func (s *Server) SetWeatherHTTPClient(cli *http.Client) {
	s.weatherHTTP = cli
}

func (s *Server) weatherHTTPClient() *http.Client {
	if s.weatherHTTP != nil {
		return s.weatherHTTP
	}
	return netguard.NewHTTPClient(10*time.Second, netguard.AllowPrivateURLs())
}

func mapWeatherSymbolToCondition(sym string) string {
	l := strings.ToLower(strings.TrimSpace(sym))
	switch {
	case strings.Contains(l, "thunder") || strings.Contains(l, "storm"):
		return "storm"
	case strings.Contains(l, "snow") || strings.Contains(l, "sleet") || strings.Contains(l, "blizzard") || strings.Contains(l, "ice"):
		return "snow"
	case strings.Contains(l, "rain") || strings.Contains(l, "drizzle") || strings.Contains(l, "shower"):
		return "rain"
	case strings.Contains(l, "fog") || strings.Contains(l, "mist") || strings.Contains(l, "haze"):
		return "fog"
	case strings.Contains(l, "wind"):
		return "wind"
	case strings.Contains(l, "partly") || strings.Contains(l, "fair") || strings.Contains(l, "few") || strings.Contains(l, "scattered"):
		return "partly_cloudy"
	case strings.Contains(l, "cloud") || strings.Contains(l, "overcast"):
		return "cloudy"
	default:
		return "clear"
	}
}

func mapWMOCodeToCondition(code int) string {
	switch {
	case code == 0:
		return "clear"
	case code == 1 || code == 2:
		return "partly_cloudy"
	case code == 3:
		return "cloudy"
	case code == 45 || code == 48:
		return "fog"
	case (code >= 51 && code <= 67) || (code >= 80 && code <= 82):
		return "rain"
	case (code >= 71 && code <= 77) || code == 85 || code == 86:
		return "snow"
	case code >= 95:
		return "storm"
	default:
		return "partly_cloudy"
	}
}

func mapOWMIconToCondition(id int) string {
	switch {
	case id >= 200 && id < 300:
		return "storm"
	case id >= 300 && id < 600:
		return "rain"
	case id >= 600 && id < 700:
		return "snow"
	case id >= 700 && id < 800:
		return "fog"
	case id == 800:
		return "clear"
	case id == 801 || id == 802:
		return "partly_cloudy"
	default:
		return "cloudy"
	}
}

func (s *Server) weatherFetchJSON(ctx context.Context, targetURL string, headers map[string]string, allowCustom bool) ([]byte, error) {
	if allowCustom {
		if err := netguard.ValidateURL(targetURL, netguard.AllowPrivateURLs()); err != nil {
			return nil, fmt.Errorf("weather endpoint blocked: %w", err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "WhySignageWeather/2.35 (+https://whysignage.com)")
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.weatherHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("provider returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func (s *Server) fetchWeatherSnapshot(ctx context.Context, cfg *db.WeatherConfig) (*db.WeatherSnapshot, error) {
	nowStr := time.Now().UTC().Format(time.RFC3339)
	lat := fmt.Sprintf("%.4f", cfg.Latitude)
	lon := fmt.Sprintf("%.4f", cfg.Longitude)
	customBase := strings.TrimRight(strings.TrimSpace(cfg.CustomEndpoint), "/")

	switch cfg.Provider {
	case "met_norway":
		endpoint := fmt.Sprintf("https://api.met.no/weatherapi/locationforecast/2.0/compact?lat=%s&lon=%s", lat, lon)
		if customBase != "" {
			endpoint = customBase + "?lat=" + lat + "&lon=" + lon
		}
		raw, err := s.weatherFetchJSON(ctx, endpoint, nil, customBase != "")
		if err != nil {
			return nil, err
		}
		return parseMetNorwayCompact(raw, nowStr)

	case "bright_sky":
		endpoint := fmt.Sprintf("https://api.brightsky.dev/current_weather?lat=%s&lon=%s", lat, lon)
		if customBase != "" {
			endpoint = customBase + "?lat=" + lat + "&lon=" + lon
		}
		raw, err := s.weatherFetchJSON(ctx, endpoint, nil, customBase != "")
		if err != nil {
			return nil, err
		}
		return parseBrightSkyCurrent(raw, nowStr)

	case "noaa":
		endpoint := fmt.Sprintf("https://api.weather.gov/points/%s,%s", lat, lon)
		if customBase != "" {
			endpoint = customBase
		}
		ptsRaw, err := s.weatherFetchJSON(ctx, endpoint, nil, customBase != "")
		if err != nil {
			return nil, err
		}
		var pts struct {
			Properties struct {
				ForecastHourly string `json:"forecastHourly"`
				Forecast       string `json:"forecast"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(ptsRaw, &pts); err != nil {
			return nil, err
		}
		fcURL := pts.Properties.ForecastHourly
		if fcURL == "" {
			fcURL = pts.Properties.Forecast
		}
		if fcURL == "" {
			return nil, fmt.Errorf("noaa points response missing forecastHourly url")
		}
		fcRaw, err := s.weatherFetchJSON(ctx, fcURL, nil, true)
		if err != nil {
			return nil, err
		}
		return parseNOAAForecast(fcRaw, nowStr)

	case "openweathermap":
		if strings.TrimSpace(cfg.APIKey) == "" && customBase == "" {
			return nil, fmt.Errorf("openweathermap requires an API key")
		}
		endpoint := fmt.Sprintf("https://api.openweathermap.org/data/2.5/forecast?lat=%s&lon=%s&units=metric&appid=%s", lat, lon, url.QueryEscape(cfg.APIKey))
		if customBase != "" {
			endpoint = customBase
		}
		raw, err := s.weatherFetchJSON(ctx, endpoint, nil, customBase != "")
		if err != nil {
			return nil, err
		}
		return parseOpenWeatherMapForecast(raw, nowStr)

	case "weatherapi":
		if strings.TrimSpace(cfg.APIKey) == "" && customBase == "" {
			return nil, fmt.Errorf("weatherapi requires an API key")
		}
		endpoint := fmt.Sprintf("https://api.weatherapi.com/v1/forecast.json?key=%s&q=%s,%s&days=5&aqi=no", url.QueryEscape(cfg.APIKey), lat, lon)
		if customBase != "" {
			endpoint = customBase
		}
		raw, err := s.weatherFetchJSON(ctx, endpoint, nil, customBase != "")
		if err != nil {
			return nil, err
		}
		return parseWeatherAPIForecast(raw, nowStr)

	case "tomorrow_io":
		if strings.TrimSpace(cfg.APIKey) == "" && customBase == "" {
			return nil, fmt.Errorf("tomorrow_io requires an API key")
		}
		endpoint := fmt.Sprintf("https://api.tomorrow.io/v4/weather/forecast?location=%s,%s&units=metric&apikey=%s", lat, lon, url.QueryEscape(cfg.APIKey))
		if customBase != "" {
			endpoint = customBase
		}
		raw, err := s.weatherFetchJSON(ctx, endpoint, nil, customBase != "")
		if err != nil {
			return nil, err
		}
		return parseTomorrowIOForecast(raw, nowStr)

	case "open_meteo_commercial":
		base := "https://customer-api.open-meteo.com/v1/forecast"
		if customBase != "" {
			base = customBase
		}
		q := fmt.Sprintf("%s?latitude=%s&longitude=%s&current=temperature_2m,relative_humidity_2m,apparent_temperature,weather_code,wind_speed_10m,wind_direction_10m,surface_pressure&hourly=temperature_2m,weather_code,precipitation_probability,wind_speed_10m&daily=weather_code,temperature_2m_max,temperature_2m_min,precipitation_sum,wind_speed_10m_max&forecast_days=5",
			base, lat, lon)
		if strings.TrimSpace(cfg.APIKey) != "" {
			q += "&apikey=" + url.QueryEscape(cfg.APIKey)
		}
		raw, err := s.weatherFetchJSON(ctx, q, nil, customBase != "")
		if err != nil {
			return nil, err
		}
		return parseOpenMeteoCommercial(raw, nowStr)

	case "accuweather":
		if strings.TrimSpace(cfg.APIKey) == "" && customBase == "" {
			return nil, fmt.Errorf("accuweather requires an API key")
		}
		if customBase != "" {
			raw, err := s.weatherFetchJSON(ctx, customBase, nil, true)
			if err != nil {
				return nil, err
			}
			return parseAccuWeatherCurrent(raw, nowStr)
		}
		geoURL := fmt.Sprintf("https://dataservice.accuweather.com/locations/v1/cities/geoposition/search?apikey=%s&q=%s,%s", url.QueryEscape(cfg.APIKey), lat, lon)
		geoRaw, err := s.weatherFetchJSON(ctx, geoURL, nil, false)
		if err != nil {
			return nil, err
		}
		var loc struct {
			Key string `json:"Key"`
		}
		if err := json.Unmarshal(geoRaw, &loc); err != nil || loc.Key == "" {
			return nil, fmt.Errorf("accuweather location key missing")
		}
		curURL := fmt.Sprintf("https://dataservice.accuweather.com/currentconditions/v1/%s?apikey=%s&details=true", url.PathEscape(loc.Key), url.QueryEscape(cfg.APIKey))
		curRaw, err := s.weatherFetchJSON(ctx, curURL, nil, false)
		if err != nil {
			return nil, err
		}
		return parseAccuWeatherCurrent(curRaw, nowStr)

	case "visual_crossing":
		if strings.TrimSpace(cfg.APIKey) == "" && customBase == "" {
			return nil, fmt.Errorf("visual_crossing requires an API key")
		}
		endpoint := fmt.Sprintf("https://weather.visualcrossing.com/VisualCrossingWebServices/rest/services/timeline/%s,%s?unitGroup=metric&key=%s&contentType=json", lat, lon, url.QueryEscape(cfg.APIKey))
		if customBase != "" {
			endpoint = customBase
		}
		raw, err := s.weatherFetchJSON(ctx, endpoint, nil, customBase != "")
		if err != nil {
			return nil, err
		}
		return parseVisualCrossing(raw, nowStr)

	default:
		return nil, fmt.Errorf("unsupported weather provider %q", cfg.Provider)
	}
}

func parseMetNorwayCompact(raw []byte, fetchedAt string) (*db.WeatherSnapshot, error) {
	var doc struct {
		Properties struct {
			Timeseries []struct {
				Time string `json:"time"`
				Data struct {
					Instant struct {
						Details struct {
							AirTemperature    float64 `json:"air_temperature"`
							RelativeHumidity  float64 `json:"relative_humidity"`
							WindSpeed         float64 `json:"wind_speed"`
							WindFromDirection float64 `json:"wind_from_direction"`
							AirPressure       float64 `json:"air_pressure_at_sea_level"`
							UVIndexClearSky   float64 `json:"ultraviolet_index_clear_sky"`
						} `json:"details"`
					} `json:"instant"`
					Next1Hours *struct {
						Summary struct {
							SymbolCode string `json:"symbol_code"`
						} `json:"summary"`
						Details struct {
							PrecipitationAmount float64 `json:"precipitation_amount"`
						} `json:"details"`
					} `json:"next_1_hours"`
					Next6Hours *struct {
						Summary struct {
							SymbolCode string `json:"symbol_code"`
						} `json:"summary"`
						Details struct {
							AirTempMax float64 `json:"air_temperature_max"`
							AirTempMin float64 `json:"air_temperature_min"`
							Precip     float64 `json:"precipitation_amount"`
						} `json:"details"`
					} `json:"next_6_hours"`
				} `json:"data"`
			} `json:"timeseries"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	ts := doc.Properties.Timeseries
	if len(ts) == 0 {
		return nil, fmt.Errorf("met_norway returned empty timeseries")
	}
	cur := ts[0]
	sym := "clearsky_day"
	if cur.Data.Next1Hours != nil && cur.Data.Next1Hours.Summary.SymbolCode != "" {
		sym = cur.Data.Next1Hours.Summary.SymbolCode
	} else if cur.Data.Next6Hours != nil && cur.Data.Next6Hours.Summary.SymbolCode != "" {
		sym = cur.Data.Next6Hours.Summary.SymbolCode
	}
	snap := &db.WeatherSnapshot{
		Provider:    "met_norway",
		Attribution: "MET Norway (CC BY 4.0 / NLOD)",
		FetchedAt:   fetchedAt,
		Condition:   mapWeatherSymbolToCondition(sym),
		TempC:       cur.Data.Instant.Details.AirTemperature,
		FeelsLikeC:  cur.Data.Instant.Details.AirTemperature,
		HumidityPct: int(math.Round(cur.Data.Instant.Details.RelativeHumidity)),
		WindKmh:     math.Round(cur.Data.Instant.Details.WindSpeed*3.6*10) / 10,
		WindDeg:     int(math.Round(cur.Data.Instant.Details.WindFromDirection)),
		PressureHpa: int(math.Round(cur.Data.Instant.Details.AirPressure)),
		UVIndex:     cur.Data.Instant.Details.UVIndexClearSky,
	}
	dayAgg := map[string]*db.WeatherDailyPoint{}
	dayOrder := make([]string, 0, 6)
	for i, pt := range ts {
		hrSym := sym
		if pt.Data.Next1Hours != nil && pt.Data.Next1Hours.Summary.SymbolCode != "" {
			hrSym = pt.Data.Next1Hours.Summary.SymbolCode
		}
		if i < 12 {
			hh := pt.Time
			if len(hh) >= 16 {
				hh = hh[11:16]
			}
			snap.Hourly = append(snap.Hourly, db.WeatherHourlyPoint{
				Time:      hh,
				TempC:     pt.Data.Instant.Details.AirTemperature,
				Condition: mapWeatherSymbolToCondition(hrSym),
				WindKmh:   math.Round(pt.Data.Instant.Details.WindSpeed*3.6*10) / 10,
			})
		}
		if len(pt.Time) >= 10 {
			day := pt.Time[:10]
			d, ok := dayAgg[day]
			if !ok {
				d = &db.WeatherDailyPoint{
					Date:      day,
					TempMinC:  pt.Data.Instant.Details.AirTemperature,
					TempMaxC:  pt.Data.Instant.Details.AirTemperature,
					Condition: mapWeatherSymbolToCondition(hrSym),
					WindMaxKmh: math.Round(pt.Data.Instant.Details.WindSpeed*3.6*10) / 10,
				}
				dayAgg[day] = d
				dayOrder = append(dayOrder, day)
			} else {
				if pt.Data.Instant.Details.AirTemperature < d.TempMinC {
					d.TempMinC = pt.Data.Instant.Details.AirTemperature
				}
				if pt.Data.Instant.Details.AirTemperature > d.TempMaxC {
					d.TempMaxC = pt.Data.Instant.Details.AirTemperature
				}
				wk := math.Round(pt.Data.Instant.Details.WindSpeed*3.6*10) / 10
				if wk > d.WindMaxKmh {
					d.WindMaxKmh = wk
				}
			}
		}
	}
	for i, k := range dayOrder {
		if i >= 5 {
			break
		}
		snap.Daily = append(snap.Daily, *dayAgg[k])
	}
	return snap, nil
}

func parseBrightSkyCurrent(raw []byte, fetchedAt string) (*db.WeatherSnapshot, error) {
	var doc struct {
		Weather struct {
			Temperature      float64 `json:"temperature"`
			RelativeHumidity float64 `json:"relative_humidity"`
			WindSpeed        float64 `json:"wind_speed_10"`
			WindDirection    int     `json:"wind_direction_10"`
			Pressure         float64 `json:"pressure_msl"`
			Icon             string  `json:"icon"`
		} `json:"weather"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	return &db.WeatherSnapshot{
		Provider:    "bright_sky",
		Attribution: "DWD via Bright Sky (Open Data)",
		FetchedAt:   fetchedAt,
		Condition:   mapWeatherSymbolToCondition(doc.Weather.Icon),
		TempC:       doc.Weather.Temperature,
		FeelsLikeC:  doc.Weather.Temperature,
		HumidityPct: int(math.Round(doc.Weather.RelativeHumidity)),
		WindKmh:     doc.Weather.WindSpeed,
		WindDeg:     doc.Weather.WindDirection,
		PressureHpa: int(math.Round(doc.Weather.Pressure)),
	}, nil
}

func parseNOAAForecast(raw []byte, fetchedAt string) (*db.WeatherSnapshot, error) {
	var doc struct {
		Properties struct {
			Periods []struct {
				StartTime        string  `json:"startTime"`
				Temperature      float64 `json:"temperature"`
				TemperatureUnit  string  `json:"temperatureUnit"`
				ShortForecast    string  `json:"shortForecast"`
				RelativeHumidity struct {
					Value int `json:"value"`
				} `json:"relativeHumidity"`
			} `json:"periods"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if len(doc.Properties.Periods) == 0 {
		return nil, fmt.Errorf("noaa returned empty periods")
	}
	toC := func(v float64, unit string) float64 {
		if strings.EqualFold(unit, "F") {
			return math.Round(((v-32)*5/9)*10) / 10
		}
		return v
	}
	p0 := doc.Properties.Periods[0]
	snap := &db.WeatherSnapshot{
		Provider:    "noaa",
		Attribution: "NOAA / National Weather Service (US Gov Public Domain)",
		FetchedAt:   fetchedAt,
		Condition:   mapWeatherSymbolToCondition(p0.ShortForecast),
		TempC:       toC(p0.Temperature, p0.TemperatureUnit),
		FeelsLikeC:  toC(p0.Temperature, p0.TemperatureUnit),
		HumidityPct: p0.RelativeHumidity.Value,
	}
	for i, p := range doc.Properties.Periods {
		if i >= 12 {
			break
		}
		hh := p.StartTime
		if len(hh) >= 16 {
			hh = hh[11:16]
		}
		snap.Hourly = append(snap.Hourly, db.WeatherHourlyPoint{
			Time:      hh,
			TempC:     toC(p.Temperature, p.TemperatureUnit),
			Condition: mapWeatherSymbolToCondition(p.ShortForecast),
		})
	}
	return snap, nil
}

func parseOpenWeatherMapForecast(raw []byte, fetchedAt string) (*db.WeatherSnapshot, error) {
	var doc struct {
		List []struct {
			DtTxt string `json:"dt_txt"`
			Main  struct {
				Temp      float64 `json:"temp"`
				FeelsLike float64 `json:"feels_like"`
				TempMin   float64 `json:"temp_min"`
				TempMax   float64 `json:"temp_max"`
				Humidity  int     `json:"humidity"`
				Pressure  int     `json:"pressure"`
			} `json:"main"`
			Weather []struct {
				ID          int    `json:"id"`
				Description string `json:"description"`
			} `json:"weather"`
			Wind struct {
				Speed float64 `json:"speed"`
				Deg   int     `json:"deg"`
			} `json:"wind"`
			Pop float64 `json:"pop"`
		} `json:"list"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if len(doc.List) == 0 {
		return nil, fmt.Errorf("openweathermap returned empty list")
	}
	first := doc.List[0]
	cond := "clear"
	if len(first.Weather) > 0 {
		cond = mapOWMIconToCondition(first.Weather[0].ID)
	}
	snap := &db.WeatherSnapshot{
		Provider:    "openweathermap",
		Attribution: "OpenWeatherMap (BYO Key)",
		FetchedAt:   fetchedAt,
		Condition:   cond,
		TempC:       first.Main.Temp,
		FeelsLikeC:  first.Main.FeelsLike,
		HumidityPct: first.Main.Humidity,
		WindKmh:     math.Round(first.Wind.Speed*3.6*10) / 10,
		WindDeg:     first.Wind.Deg,
		PressureHpa: first.Main.Pressure,
	}
	dayAgg := map[string]*db.WeatherDailyPoint{}
	var order []string
	for i, item := range doc.List {
		ic := cond
		if len(item.Weather) > 0 {
			ic = mapOWMIconToCondition(item.Weather[0].ID)
		}
		if i < 8 {
			hh := item.DtTxt
			if len(hh) >= 16 {
				hh = hh[11:16]
			}
			snap.Hourly = append(snap.Hourly, db.WeatherHourlyPoint{
				Time:       hh,
				TempC:      item.Main.Temp,
				Condition:  ic,
				PrecipProb: int(math.Round(item.Pop * 100)),
				WindKmh:    math.Round(item.Wind.Speed*3.6*10) / 10,
			})
		}
		if len(item.DtTxt) >= 10 {
			dKey := item.DtTxt[:10]
			d, ok := dayAgg[dKey]
			if !ok {
				d = &db.WeatherDailyPoint{
					Date:       dKey,
					TempMinC:   item.Main.TempMin,
					TempMaxC:   item.Main.TempMax,
					Condition:  ic,
					WindMaxKmh: math.Round(item.Wind.Speed*3.6*10) / 10,
				}
				dayAgg[dKey] = d
				order = append(order, dKey)
			} else {
				if item.Main.TempMin < d.TempMinC {
					d.TempMinC = item.Main.TempMin
				}
				if item.Main.TempMax > d.TempMaxC {
					d.TempMaxC = item.Main.TempMax
				}
			}
		}
	}
	for i, k := range order {
		if i >= 5 {
			break
		}
		snap.Daily = append(snap.Daily, *dayAgg[k])
	}
	return snap, nil
}

func parseWeatherAPIForecast(raw []byte, fetchedAt string) (*db.WeatherSnapshot, error) {
	var doc struct {
		Current struct {
			TempC      float64 `json:"temp_c"`
			FeelslikeC float64 `json:"feelslike_c"`
			Humidity   int     `json:"humidity"`
			WindKph    float64 `json:"wind_kph"`
			WindDegree int     `json:"wind_degree"`
			PressureMb float64 `json:"pressure_mb"`
			UV         float64 `json:"uv"`
			Condition  struct {
				Text string `json:"text"`
			} `json:"condition"`
		} `json:"current"`
		Forecast struct {
			Forecastday []struct {
				Date string `json:"date"`
				Day  struct {
					MaxtempC      float64 `json:"maxtemp_c"`
					MintempC      float64 `json:"mintemp_c"`
					TotalprecipMm float64 `json:"totalprecip_mm"`
					MaxwindKph    float64 `json:"maxwind_kph"`
					Condition     struct {
						Text string `json:"text"`
					} `json:"condition"`
				} `json:"day"`
			} `json:"forecastday"`
		} `json:"forecast"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	snap := &db.WeatherSnapshot{
		Provider:    "weatherapi",
		Attribution: "WeatherAPI.com (BYO Key)",
		FetchedAt:   fetchedAt,
		Condition:   mapWeatherSymbolToCondition(doc.Current.Condition.Text),
		TempC:       doc.Current.TempC,
		FeelsLikeC:  doc.Current.FeelslikeC,
		HumidityPct: doc.Current.Humidity,
		WindKmh:     doc.Current.WindKph,
		WindDeg:     doc.Current.WindDegree,
		PressureHpa: int(math.Round(doc.Current.PressureMb)),
		UVIndex:     doc.Current.UV,
	}
	for _, fd := range doc.Forecast.Forecastday {
		snap.Daily = append(snap.Daily, db.WeatherDailyPoint{
			Date:       fd.Date,
			TempMinC:   fd.Day.MintempC,
			TempMaxC:   fd.Day.MaxtempC,
			Condition:  mapWeatherSymbolToCondition(fd.Day.Condition.Text),
			PrecipMM:   fd.Day.TotalprecipMm,
			WindMaxKmh: fd.Day.MaxwindKph,
		})
	}
	return snap, nil
}

func parseTomorrowIOForecast(raw []byte, fetchedAt string) (*db.WeatherSnapshot, error) {
	var doc struct {
		Timelines struct {
			Hourly []struct {
				Time   string `json:"time"`
				Values struct {
					Temperature     float64 `json:"temperature"`
					TempApparent    float64 `json:"temperatureApparent"`
					Humidity        float64 `json:"humidity"`
					WindSpeed       float64 `json:"windSpeed"`
					PressureSurface float64 `json:"pressureSurfaceLevel"`
					UVIndex         float64 `json:"uvIndex"`
					WeatherCode     int     `json:"weatherCode"`
				} `json:"values"`
			} `json:"hourly"`
		} `json:"timelines"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if len(doc.Timelines.Hourly) == 0 {
		return nil, fmt.Errorf("tomorrow.io returned empty timelines")
	}
	h0 := doc.Timelines.Hourly[0]
	snap := &db.WeatherSnapshot{
		Provider:    "tomorrow_io",
		Attribution: "Tomorrow.io (BYO Key)",
		FetchedAt:   fetchedAt,
		Condition:   "partly_cloudy",
		TempC:       h0.Values.Temperature,
		FeelsLikeC:  h0.Values.TempApparent,
		HumidityPct: int(math.Round(h0.Values.Humidity)),
		WindKmh:     math.Round(h0.Values.WindSpeed*3.6*10) / 10,
		PressureHpa: int(math.Round(h0.Values.PressureSurface)),
		UVIndex:     h0.Values.UVIndex,
	}
	if h0.Values.WeatherCode == 1000 {
		snap.Condition = "clear"
	} else if h0.Values.WeatherCode >= 4000 && h0.Values.WeatherCode < 5000 {
		snap.Condition = "rain"
	}
	return snap, nil
}

func parseOpenMeteoCommercial(raw []byte, fetchedAt string) (*db.WeatherSnapshot, error) {
	var doc struct {
		Current struct {
			TempC    float64 `json:"temperature_2m"`
			FeelsC   float64 `json:"apparent_temperature"`
			Humidity int     `json:"relative_humidity_2m"`
			Code     int     `json:"weather_code"`
			WindKmh  float64 `json:"wind_speed_10m"`
			WindDeg  int     `json:"wind_direction_10m"`
			Pressure float64 `json:"surface_pressure"`
		} `json:"current"`
		Daily struct {
			Time    []string  `json:"time"`
			Code    []int     `json:"weather_code"`
			TempMax []float64 `json:"temperature_2m_max"`
			TempMin []float64 `json:"temperature_2m_min"`
		} `json:"daily"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	snap := &db.WeatherSnapshot{
		Provider:    "open_meteo_commercial",
		Attribution: "Open-Meteo Commercial / Self-Hosted",
		FetchedAt:   fetchedAt,
		Condition:   mapWMOCodeToCondition(doc.Current.Code),
		TempC:       doc.Current.TempC,
		FeelsLikeC:  doc.Current.FeelsC,
		HumidityPct: doc.Current.Humidity,
		WindKmh:     doc.Current.WindKmh,
		WindDeg:     doc.Current.WindDeg,
		PressureHpa: int(math.Round(doc.Current.Pressure)),
	}
	for i, dt := range doc.Daily.Time {
		if i >= 5 {
			break
		}
		dp := db.WeatherDailyPoint{Date: dt}
		if i < len(doc.Daily.TempMin) {
			dp.TempMinC = doc.Daily.TempMin[i]
		}
		if i < len(doc.Daily.TempMax) {
			dp.TempMaxC = doc.Daily.TempMax[i]
		}
		if i < len(doc.Daily.Code) {
			dp.Condition = mapWMOCodeToCondition(doc.Daily.Code[i])
		}
		snap.Daily = append(snap.Daily, dp)
	}
	return snap, nil
}

func parseAccuWeatherCurrent(raw []byte, fetchedAt string) (*db.WeatherSnapshot, error) {
	var items []struct {
		WeatherText      string `json:"WeatherText"`
		RelativeHumidity int    `json:"RelativeHumidity"`
		UVIndex          float64 `json:"UVIndex"`
		Temperature      struct {
			Metric struct {
				Value float64 `json:"Value"`
			} `json:"Metric"`
		} `json:"Temperature"`
		RealFeelTemperature struct {
			Metric struct {
				Value float64 `json:"Value"`
			} `json:"Metric"`
		} `json:"RealFeelTemperature"`
		Wind struct {
			Speed struct {
				Metric struct {
					Value float64 `json:"Value"`
				} `json:"Metric"`
			} `json:"Speed"`
		} `json:"Wind"`
	}
	if err := json.Unmarshal(raw, &items); err != nil || len(items) == 0 {
		return nil, fmt.Errorf("accuweather returned empty response")
	}
	it := items[0]
	return &db.WeatherSnapshot{
		Provider:    "accuweather",
		Attribution: "AccuWeather (BYO Key)",
		FetchedAt:   fetchedAt,
		Condition:   mapWeatherSymbolToCondition(it.WeatherText),
		TempC:       it.Temperature.Metric.Value,
		FeelsLikeC:  it.RealFeelTemperature.Metric.Value,
		HumidityPct: it.RelativeHumidity,
		WindKmh:     it.Wind.Speed.Metric.Value,
		UVIndex:     it.UVIndex,
	}, nil
}

func parseVisualCrossing(raw []byte, fetchedAt string) (*db.WeatherSnapshot, error) {
	var doc struct {
		CurrentConditions struct {
			Temp       float64 `json:"temp"`
			Feelslike  float64 `json:"feelslike"`
			Humidity   float64 `json:"humidity"`
			Windspeed  float64 `json:"windspeed"`
			Winddir    float64 `json:"winddir"`
			Pressure   float64 `json:"pressure"`
			UVIndex    float64 `json:"uvindex"`
			Conditions string  `json:"conditions"`
		} `json:"currentConditions"`
		Days []struct {
			Datetime  string  `json:"datetime"`
			Tempmin   float64 `json:"tempmin"`
			Tempmax   float64 `json:"tempmax"`
			Precip    float64 `json:"precip"`
			Windspeed float64 `json:"windspeed"`
			Conditions string `json:"conditions"`
		} `json:"days"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	snap := &db.WeatherSnapshot{
		Provider:    "visual_crossing",
		Attribution: "Visual Crossing (BYO Key)",
		FetchedAt:   fetchedAt,
		Condition:   mapWeatherSymbolToCondition(doc.CurrentConditions.Conditions),
		TempC:       doc.CurrentConditions.Temp,
		FeelsLikeC:  doc.CurrentConditions.Feelslike,
		HumidityPct: int(math.Round(doc.CurrentConditions.Humidity)),
		WindKmh:     doc.CurrentConditions.Windspeed,
		WindDeg:     int(math.Round(doc.CurrentConditions.Winddir)),
		PressureHpa: int(math.Round(doc.CurrentConditions.Pressure)),
		UVIndex:     doc.CurrentConditions.UVIndex,
	}
	for i, d := range doc.Days {
		if i >= 5 {
			break
		}
		snap.Daily = append(snap.Daily, db.WeatherDailyPoint{
			Date:       d.Datetime,
			TempMinC:   d.Tempmin,
			TempMaxC:   d.Tempmax,
			Condition:  mapWeatherSymbolToCondition(d.Conditions),
			PrecipMM:   d.Precip,
			WindMaxKmh: d.Windspeed,
		})
	}
	return snap, nil
}
