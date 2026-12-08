package db

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
)

type WeatherHourlyPoint struct {
	Time        string  `json:"time"`
	TempC       float64 `json:"temp_c"`
	Condition   string  `json:"condition"` // clear|partly_cloudy|cloudy|rain|storm|snow|fog|wind
	PrecipProb  int     `json:"precip_prob"`
	WindKmh     float64 `json:"wind_kmh"`
}

type WeatherDailyPoint struct {
	Date       string  `json:"date"`
	TempMinC   float64 `json:"temp_min_c"`
	TempMaxC   float64 `json:"temp_max_c"`
	Condition  string  `json:"condition"`
	PrecipMM   float64 `json:"precip_mm"`
	WindMaxKmh float64 `json:"wind_max_kmh"`
}

type WeatherSnapshot struct {
	Provider      string               `json:"provider"`
	Attribution   string               `json:"attribution"`
	FetchedAt     string               `json:"fetched_at"`
	Condition     string               `json:"condition"`
	TempC         float64              `json:"temp_c"`
	FeelsLikeC    float64              `json:"feels_like_c"`
	HumidityPct   int                  `json:"humidity_pct"`
	WindKmh       float64              `json:"wind_kmh"`
	WindDeg       int                  `json:"wind_deg"`
	PressureHpa   int                  `json:"pressure_hpa"`
	UVIndex       float64              `json:"uv_index"`
	Hourly        []WeatherHourlyPoint `json:"hourly"`
	Daily         []WeatherDailyPoint  `json:"daily"`
}

type WeatherConfig struct {
	ID              string           `json:"id"`
	WorkspaceID     string           `json:"workspace_id"`
	Slug            string           `json:"slug"`
	Name            string           `json:"name"`
	City            string           `json:"city"`
	Country         string           `json:"country"`
	Latitude        float64          `json:"latitude"`
	Longitude       float64          `json:"longitude"`
	Timezone        string           `json:"timezone"`
	Provider        string           `json:"provider"` // met_norway | bright_sky | noaa | openweathermap | weatherapi | tomorrow_io | open_meteo_commercial | accuweather | visual_crossing
	APIKey          string           `json:"api_key,omitempty"`
	CustomEndpoint  string           `json:"custom_endpoint"`
	Units           string           `json:"units"`        // metric | imperial
	ClockFormat     string           `json:"clock_format"` // 24h | 12h
	DefaultLocale   string           `json:"default_locale"`
	Layout          string           `json:"layout"` // fullscreen | card | sidebar | ticker | forecast-wall
	Theme           string           `json:"theme"`  // glass-dark | broadcast-navy | daylight | minimal-mono
	AccentColor     string           `json:"accent_color"`
	BackgroundColor string           `json:"background_color"`
	ShowHourly      bool             `json:"show_hourly"`
	ShowDaily       bool             `json:"show_daily"`
	ShowWind        bool             `json:"show_wind"`
	ShowHumidity    bool             `json:"show_humidity"`
	ShowPressure    bool             `json:"show_pressure"`
	ShowUV          bool             `json:"show_uv"`
	ShowFeelsLike   bool             `json:"show_feels_like"`
	CacheTTLSec     int              `json:"cache_ttl_sec"`
	CachedSnapshot  *WeatherSnapshot `json:"cached_snapshot,omitempty"`
	LastFetchedAt   string           `json:"last_fetched_at"`
	LastError       string           `json:"last_error"`
	CreatedAt       string           `json:"created_at"`
	UpdatedAt       string           `json:"updated_at"`
}

func normalizeWeatherProvider(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "bright_sky", "noaa", "openweathermap", "weatherapi", "tomorrow_io", "open_meteo_commercial", "accuweather", "visual_crossing":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "met_norway"
	}
}

func normalizeWeatherLayout(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "card", "sidebar", "ticker", "forecast-wall":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "fullscreen"
	}
}

func scanWeatherConfig(sc interface{ Scan(...any) error }) (*WeatherConfig, error) {
	var w WeatherConfig
	var shHourly, shDaily, shWind, shHum, shPres, shUV, shFeels flexBool
	var snapRaw string
	if err := sc.Scan(
		&w.ID, &w.WorkspaceID, &w.Slug, &w.Name, &w.City, &w.Country,
		&w.Latitude, &w.Longitude, &w.Timezone, &w.Provider, &w.APIKey, &w.CustomEndpoint,
		&w.Units, &w.ClockFormat, &w.DefaultLocale, &w.Layout, &w.Theme,
		&w.AccentColor, &w.BackgroundColor,
		&shHourly, &shDaily, &shWind, &shHum, &shPres, &shUV, &shFeels,
		&w.CacheTTLSec, &snapRaw, &w.LastFetchedAt, &w.LastError, &w.CreatedAt, &w.UpdatedAt,
	); err != nil {
		return nil, menuMapErr(err)
	}
	w.ShowHourly = shHourly.val
	w.ShowDaily = shDaily.val
	w.ShowWind = shWind.val
	w.ShowHumidity = shHum.val
	w.ShowPressure = shPres.val
	w.ShowUV = shUV.val
	w.ShowFeelsLike = shFeels.val
	if strings.TrimSpace(snapRaw) != "" && strings.TrimSpace(snapRaw) != "{}" {
		var snap WeatherSnapshot
		if json.Unmarshal([]byte(snapRaw), &snap) == nil && snap.Provider != "" {
			w.CachedSnapshot = &snap
		}
	}
	return &w, nil
}

const weatherConfigCols = `id, workspace_id, slug, name, city, country, latitude, longitude, timezone, provider, api_key, custom_endpoint, units, clock_format, default_locale, layout, theme, accent_color, background_color, show_hourly, show_daily, show_wind, show_humidity, show_pressure, show_uv, show_feels_like, cache_ttl_sec, cached_snapshot_json, last_fetched_at, last_error, created_at, updated_at`

func (r *Repository) ensureUniqueWeatherSlug(ctx context.Context, requested, excludeID string) (string, error) {
	base := NormalizeQueueSlug(requested)
	if base == "" {
		base = "weather-" + uuid.NewString()[:6]
	}
	cand := base
	for i := 2; i < 100; i++ {
		var existing string
		err := r.db.QueryRow(ctx, `SELECT id FROM weather_configs WHERE slug = ?`, cand).Scan(&existing)
		if err != nil || existing == excludeID {
			if err != nil && err.Error() != "" && !strings.Contains(err.Error(), "no rows") {
				return "", err
			}
			return cand, nil
		}
		cand = base + "-" + string(rune('a'+i%25))
	}
	return base + "-" + uuid.NewString()[:4], nil
}

func (r *Repository) CreateWeatherConfig(ctx context.Context, w *WeatherConfig) error {
	if w == nil || strings.TrimSpace(w.City) == "" {
		return errors.New("weather city is required")
	}
	if strings.TrimSpace(w.Name) == "" {
		w.Name = w.City
	}
	slugSrc := w.Slug
	if strings.TrimSpace(slugSrc) == "" {
		slugSrc = w.Name
	}
	slug, err := r.ensureUniqueWeatherSlug(ctx, slugSrc, w.ID)
	if err != nil {
		return err
	}
	now := nowRFC3339()
	if w.ID == "" {
		w.ID = uuid.NewString()
	}
	w.Slug = slug
	w.Provider = normalizeWeatherProvider(w.Provider)
	w.Layout = normalizeWeatherLayout(w.Layout)
	if w.Units != "imperial" {
		w.Units = "metric"
	}
	if w.ClockFormat != "12h" {
		w.ClockFormat = "24h"
	}
	if strings.TrimSpace(w.DefaultLocale) == "" {
		w.DefaultLocale = "it"
	}
	if strings.TrimSpace(w.Timezone) == "" {
		w.Timezone = "Europe/Rome"
	}
	if strings.TrimSpace(w.Theme) == "" {
		w.Theme = "glass-dark"
	}
	if strings.TrimSpace(w.AccentColor) == "" {
		w.AccentColor = "#38bdf8"
	}
	if strings.TrimSpace(w.BackgroundColor) == "" {
		w.BackgroundColor = "#0a0c10"
	}
	if w.CacheTTLSec < 60 {
		w.CacheTTLSec = 900
	}
	w.CreatedAt = now
	w.UpdatedAt = now

	_, err = r.db.Exec(ctx, `
		INSERT INTO weather_configs (
			id, workspace_id, slug, name, city, country, latitude, longitude, timezone,
			provider, api_key, custom_endpoint, units, clock_format, default_locale,
			layout, theme, accent_color, background_color, show_hourly, show_daily,
			show_wind, show_humidity, show_pressure, show_uv, show_feels_like,
			cache_ttl_sec, cached_snapshot_json, last_fetched_at, last_error, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '{}', '', '', ?, ?)`,
		w.ID, w.WorkspaceID, w.Slug, strings.TrimSpace(w.Name), strings.TrimSpace(w.City), w.Country,
		w.Latitude, w.Longitude, w.Timezone, w.Provider, w.APIKey, w.CustomEndpoint,
		w.Units, w.ClockFormat, w.DefaultLocale, w.Layout, w.Theme, w.AccentColor, w.BackgroundColor,
		boolToInt(w.ShowHourly), boolToInt(w.ShowDaily), boolToInt(w.ShowWind), boolToInt(w.ShowHumidity),
		boolToInt(w.ShowPressure), boolToInt(w.ShowUV), boolToInt(w.ShowFeelsLike),
		w.CacheTTLSec, w.CreatedAt, w.UpdatedAt,
	)
	return menuMapErr(err)
}

func (r *Repository) ListWeatherConfigs(ctx context.Context, workspaceID string) ([]WeatherConfig, error) {
	rows, err := r.db.Query(ctx, `SELECT `+weatherConfigCols+` FROM weather_configs WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WeatherConfig{}
	for rows.Next() {
		cfg, err := scanWeatherConfig(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *cfg)
	}
	return out, rows.Err()
}

func (r *Repository) GetWeatherConfig(ctx context.Context, id string) (*WeatherConfig, error) {
	return scanWeatherConfig(r.db.QueryRow(ctx, `SELECT `+weatherConfigCols+` FROM weather_configs WHERE id = ?`, id))
}

func (r *Repository) GetWeatherConfigBySlug(ctx context.Context, slug string) (*WeatherConfig, error) {
	return scanWeatherConfig(r.db.QueryRow(ctx, `SELECT `+weatherConfigCols+` FROM weather_configs WHERE slug = ?`, NormalizeQueueSlug(slug)))
}

func (r *Repository) UpdateWeatherConfig(ctx context.Context, w *WeatherConfig) error {
	w.Provider = normalizeWeatherProvider(w.Provider)
	w.Layout = normalizeWeatherLayout(w.Layout)
	if w.Units != "imperial" {
		w.Units = "metric"
	}
	if w.ClockFormat != "12h" {
		w.ClockFormat = "24h"
	}
	if w.CacheTTLSec < 60 {
		w.CacheTTLSec = 900
	}
	w.UpdatedAt = nowRFC3339()

	res, err := r.db.Exec(ctx, `
		UPDATE weather_configs SET
			name=?, city=?, country=?, latitude=?, longitude=?, timezone=?, provider=?,
			api_key=?, custom_endpoint=?, units=?, clock_format=?, default_locale=?,
			layout=?, theme=?, accent_color=?, background_color=?,
			show_hourly=?, show_daily=?, show_wind=?, show_humidity=?,
			show_pressure=?, show_uv=?, show_feels_like=?, cache_ttl_sec=?, updated_at=?
		WHERE id=? AND workspace_id=?`,
		strings.TrimSpace(w.Name), strings.TrimSpace(w.City), w.Country,
		w.Latitude, w.Longitude, w.Timezone, w.Provider, w.APIKey, w.CustomEndpoint,
		w.Units, w.ClockFormat, w.DefaultLocale, w.Layout, w.Theme, w.AccentColor, w.BackgroundColor,
		boolToInt(w.ShowHourly), boolToInt(w.ShowDaily), boolToInt(w.ShowWind), boolToInt(w.ShowHumidity),
		boolToInt(w.ShowPressure), boolToInt(w.ShowUV), boolToInt(w.ShowFeelsLike),
		w.CacheTTLSec, w.UpdatedAt, w.ID, w.WorkspaceID,
	)
	if err != nil {
		return menuMapErr(err)
	}
	return menuCheckAffected(res)
}

func (r *Repository) SaveWeatherSnapshot(ctx context.Context, id string, snap *WeatherSnapshot, fetchErr string) error {
	now := nowRFC3339()
	if snap != nil {
		raw, _ := json.Marshal(snap)
		_, err := r.db.Exec(ctx, `UPDATE weather_configs SET cached_snapshot_json=?, last_fetched_at=?, last_error=?, updated_at=? WHERE id=?`,
			string(raw), snap.FetchedAt, fetchErr, now, id)
		return err
	}
	_, err := r.db.Exec(ctx, `UPDATE weather_configs SET last_error=?, updated_at=? WHERE id=?`, fetchErr, now, id)
	return err
}

func (r *Repository) DeleteWeatherConfig(ctx context.Context, id, workspaceID string) error {
	res, err := r.db.Exec(ctx, `DELETE FROM weather_configs WHERE id=? AND workspace_id=?`, id, workspaceID)
	if err != nil {
		return err
	}
	return menuCheckAffected(res)
}
