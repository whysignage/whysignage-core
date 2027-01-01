package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV235WeatherRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/weather/configs", s.requireAnyPermission(s.handleListWeatherConfigs, rbac.PermWeatherRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/weather/configs", s.requireAnyPermission(s.handleCreateWeatherConfig, rbac.PermWeatherManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("GET /api/v1/weather/configs/{id}", s.requireAnyPermission(s.handleGetWeatherConfig, rbac.PermWeatherRead, rbac.PermDevicesRead))
	mux.HandleFunc("PUT /api/v1/weather/configs/{id}", s.requireAnyPermission(s.handleUpdateWeatherConfig, rbac.PermWeatherManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("DELETE /api/v1/weather/configs/{id}", s.requireAnyPermission(s.handleDeleteWeatherConfig, rbac.PermWeatherManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/weather/configs/{id}/refresh", s.requireAnyPermission(s.handleRefreshWeatherConfig, rbac.PermWeatherManage, rbac.PermWeatherRead, rbac.PermDevicesWrite))
	mux.HandleFunc("POST /api/v1/weather/configs/{id}/quick-playlist", s.requireAnyPermission(s.handleWeatherQuickPlaylist, rbac.PermPlaylistsWrite, rbac.PermWeatherManage))

	// Public Player / Browser Display Endpoints
	mux.HandleFunc("GET /api/v1/public/weather/{slug}/data", s.handlePublicWeatherData)
	mux.HandleFunc("GET /api/v1/public/reference-rates/ecb", s.handleReferenceRates)
	mux.HandleFunc("GET /api/v1/public/boards/{source}/{area}", s.handlePublicBoard)
	mux.HandleFunc("GET /weather/board/{slug}", s.handleWeatherBoardPage)
}

func (s *Server) broadcastWeatherChanged(workspaceID, configID, event string) {
	s.hub.BroadcastWorkspace(workspaceID, "weather_updated", map[string]any{
		"config_id": configID,
		"event":     event,
	})
}

func sanitizeWeatherResponse(cfg *db.WeatherConfig) *db.WeatherConfig {
	cp := *cfg
	if cp.APIKey != "" {
		cp.APIKey = "••••••••"
	}
	return &cp
}

func isWeatherCacheFresh(cfg *db.WeatherConfig, now time.Time) bool {
	if cfg.CachedSnapshot == nil || strings.TrimSpace(cfg.LastFetchedAt) == "" {
		return false
	}
	ts, err := time.Parse(time.RFC3339, cfg.LastFetchedAt)
	if err != nil {
		return false
	}
	ttl := cfg.CacheTTLSec
	// MET Locationforecast recommends three hours between identical requests outside the Nordic region.
	if cfg.Provider == "met_norway" && cfg.CustomEndpoint == "" && ttl < 10800 {
		ttl = 10800
	}
	if ttl < 60 {
		ttl = 60
	}
	return now.Sub(ts) < time.Duration(ttl)*time.Second
}

func (s *Server) handleListWeatherConfigs(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListWeatherConfigs(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]*db.WeatherConfig, 0, len(list))
	for i := range list {
		out = append(out, sanitizeWeatherResponse(&list[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateWeatherConfig(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Name            string  `json:"name"`
		Slug            string  `json:"slug"`
		City            string  `json:"city"`
		Country         string  `json:"country"`
		Latitude        float64 `json:"latitude"`
		Longitude       float64 `json:"longitude"`
		Timezone        string  `json:"timezone"`
		Provider        string  `json:"provider"`
		APIKey          string  `json:"api_key"`
		CustomEndpoint  string  `json:"custom_endpoint"`
		Units           string  `json:"units"`
		ClockFormat     string  `json:"clock_format"`
		DefaultLocale   string  `json:"default_locale"`
		Layout          string  `json:"layout"`
		Theme           string  `json:"theme"`
		AccentColor     string  `json:"accent_color"`
		BackgroundColor string  `json:"background_color"`
		ShowHourly      *bool   `json:"show_hourly"`
		ShowDaily       *bool   `json:"show_daily"`
		ShowWind        *bool   `json:"show_wind"`
		ShowHumidity    *bool   `json:"show_humidity"`
		ShowPressure    *bool   `json:"show_pressure"`
		ShowUV          *bool   `json:"show_uv"`
		ShowFeelsLike   *bool   `json:"show_feels_like"`
		CacheTTLSec     int     `json:"cache_ttl_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "weather config name is required")
		return
	}
	boolOr := func(p *bool, def bool) bool {
		if p != nil {
			return *p
		}
		return def
	}
	loc := "en"
	if norm, ok := normalizeSupportedLocale(req.DefaultLocale); ok {
		loc = norm
	}
	cfg := &db.WeatherConfig{
		WorkspaceID:     claims.WorkspaceID,
		Name:            strings.TrimSpace(req.Name),
		Slug:            strings.TrimSpace(req.Slug),
		City:            strings.TrimSpace(req.City),
		Country:         strings.TrimSpace(req.Country),
		Latitude:        req.Latitude,
		Longitude:       req.Longitude,
		Timezone:        strings.TrimSpace(req.Timezone),
		Provider:        req.Provider,
		APIKey:          strings.TrimSpace(req.APIKey),
		CustomEndpoint:  strings.TrimSpace(req.CustomEndpoint),
		Units:           req.Units,
		ClockFormat:     req.ClockFormat,
		DefaultLocale:   loc,
		Layout:          req.Layout,
		Theme:           req.Theme,
		AccentColor:     sanitizeHexColor(req.AccentColor, "#2563eb"),
		BackgroundColor: sanitizeHexColor(req.BackgroundColor, "#0a0c10"),
		ShowHourly:      boolOr(req.ShowHourly, true),
		ShowDaily:       boolOr(req.ShowDaily, true),
		ShowWind:        boolOr(req.ShowWind, true),
		ShowHumidity:    boolOr(req.ShowHumidity, true),
		ShowPressure:    boolOr(req.ShowPressure, false),
		ShowUV:          boolOr(req.ShowUV, false),
		ShowFeelsLike:   boolOr(req.ShowFeelsLike, true),
		CacheTTLSec:     req.CacheTTLSec,
	}
	if err := s.repo.CreateWeatherConfig(r.Context(), cfg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastWeatherChanged(claims.WorkspaceID, cfg.ID, "config_created")
	writeJSON(w, http.StatusCreated, sanitizeWeatherResponse(cfg))
}

func (s *Server) handleGetWeatherConfig(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cfg, err := s.repo.GetWeatherConfig(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "weather config not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if cfg.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	writeJSON(w, http.StatusOK, sanitizeWeatherResponse(cfg))
}

func (s *Server) handleUpdateWeatherConfig(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetWeatherConfig(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "weather config not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Name            *string  `json:"name"`
		City            *string  `json:"city"`
		Country         *string  `json:"country"`
		Latitude        *float64 `json:"latitude"`
		Longitude       *float64 `json:"longitude"`
		Timezone        *string  `json:"timezone"`
		Provider        *string  `json:"provider"`
		APIKey          *string  `json:"api_key"`
		CustomEndpoint  *string  `json:"custom_endpoint"`
		Units           *string  `json:"units"`
		ClockFormat     *string  `json:"clock_format"`
		DefaultLocale   *string  `json:"default_locale"`
		Layout          *string  `json:"layout"`
		Theme           *string  `json:"theme"`
		AccentColor     *string  `json:"accent_color"`
		BackgroundColor *string  `json:"background_color"`
		ShowHourly      *bool    `json:"show_hourly"`
		ShowDaily       *bool    `json:"show_daily"`
		ShowWind        *bool    `json:"show_wind"`
		ShowHumidity    *bool    `json:"show_humidity"`
		ShowPressure    *bool    `json:"show_pressure"`
		ShowUV          *bool    `json:"show_uv"`
		ShowFeelsLike   *bool    `json:"show_feels_like"`
		CacheTTLSec     *int     `json:"cache_ttl_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.City != nil {
		existing.City = strings.TrimSpace(*req.City)
	}
	if req.Country != nil {
		existing.Country = strings.TrimSpace(*req.Country)
	}
	if req.Latitude != nil {
		existing.Latitude = *req.Latitude
	}
	if req.Longitude != nil {
		existing.Longitude = *req.Longitude
	}
	if req.Timezone != nil {
		existing.Timezone = strings.TrimSpace(*req.Timezone)
	}
	if req.Provider != nil {
		existing.Provider = *req.Provider
	}
	if req.APIKey != nil && *req.APIKey != "••••••••" {
		existing.APIKey = strings.TrimSpace(*req.APIKey)
	}
	if req.CustomEndpoint != nil {
		existing.CustomEndpoint = strings.TrimSpace(*req.CustomEndpoint)
	}
	if req.Units != nil {
		existing.Units = *req.Units
	}
	if req.ClockFormat != nil {
		existing.ClockFormat = *req.ClockFormat
	}
	if req.DefaultLocale != nil {
		if norm, ok := normalizeSupportedLocale(*req.DefaultLocale); ok {
			existing.DefaultLocale = norm
		}
	}
	if req.Layout != nil {
		existing.Layout = *req.Layout
	}
	if req.Theme != nil {
		existing.Theme = *req.Theme
	}
	if req.AccentColor != nil {
		existing.AccentColor = sanitizeHexColor(*req.AccentColor, existing.AccentColor)
	}
	if req.BackgroundColor != nil {
		existing.BackgroundColor = sanitizeHexColor(*req.BackgroundColor, existing.BackgroundColor)
	}
	if req.ShowHourly != nil {
		existing.ShowHourly = *req.ShowHourly
	}
	if req.ShowDaily != nil {
		existing.ShowDaily = *req.ShowDaily
	}
	if req.ShowWind != nil {
		existing.ShowWind = *req.ShowWind
	}
	if req.ShowHumidity != nil {
		existing.ShowHumidity = *req.ShowHumidity
	}
	if req.ShowPressure != nil {
		existing.ShowPressure = *req.ShowPressure
	}
	if req.ShowUV != nil {
		existing.ShowUV = *req.ShowUV
	}
	if req.ShowFeelsLike != nil {
		existing.ShowFeelsLike = *req.ShowFeelsLike
	}
	if req.CacheTTLSec != nil {
		existing.CacheTTLSec = *req.CacheTTLSec
	}
	if err := s.repo.UpdateWeatherConfig(r.Context(), existing); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastWeatherChanged(claims.WorkspaceID, existing.ID, "config_updated")
	writeJSON(w, http.StatusOK, sanitizeWeatherResponse(existing))
}

func (s *Server) handleDeleteWeatherConfig(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetWeatherConfig(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "weather config not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteWeatherConfig(r.Context(), existing.ID, claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastWeatherChanged(claims.WorkspaceID, existing.ID, "config_deleted")
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleRefreshWeatherConfig(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cfg, err := s.repo.GetWeatherConfig(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "weather config not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if cfg.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	snap, fetchErr := s.fetchWeatherSnapshot(r.Context(), cfg)
	if fetchErr != nil {
		_ = s.repo.SaveWeatherSnapshot(r.Context(), cfg.ID, cfg.CachedSnapshot, fetchErr.Error())
		writeError(w, http.StatusBadGateway, fetchErr.Error())
		return
	}
	_ = s.repo.SaveWeatherSnapshot(r.Context(), cfg.ID, snap, "")
	cfg.CachedSnapshot = snap
	cfg.LastFetchedAt = snap.FetchedAt
	cfg.LastError = ""
	s.broadcastWeatherChanged(claims.WorkspaceID, cfg.ID, "snapshot_refreshed")
	writeJSON(w, http.StatusOK, sanitizeWeatherResponse(cfg))
}

func (s *Server) handleWeatherQuickPlaylist(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cfg, err := s.repo.GetWeatherConfig(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "weather config not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if cfg.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Locale string `json:"locale"`
		Layout string `json:"layout"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	loc := cfg.DefaultLocale
	if norm, ok := normalizeSupportedLocale(req.Locale); ok {
		loc = norm
	}
	boardURL := "/weather/board/" + url.PathEscape(cfg.Slug) + "?locale=" + url.QueryEscape(loc)
	if strings.TrimSpace(req.Layout) != "" {
		boardURL += "&layout=" + url.QueryEscape(strings.TrimSpace(req.Layout))
	}
	p := &db.Playlist{
		WorkspaceID: claims.WorkspaceID,
		Name:        "Weather · " + cfg.Name,
		Items: []protocol.PlaylistItemSpec{
			{
				ID:         "weather-" + cfg.Slug,
				Type:       "url",
				URL:        boardURL,
				DurationMs: 3600000,
				Infinite:   true,
				Order:      1,
			},
		},
	}
	if err := s.repo.SavePlaylist(r.Context(), p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) resolveWeatherSnapshotForPublic(r *http.Request, cfg *db.WeatherConfig) (*db.WeatherSnapshot, bool) {
	if isWeatherCacheFresh(cfg, time.Now().UTC()) {
		return cfg.CachedSnapshot, true
	}
	snap, err := s.fetchWeatherSnapshot(r.Context(), cfg)
	if err == nil {
		_ = s.repo.SaveWeatherSnapshot(r.Context(), cfg.ID, snap, "")
		return snap, false
	}
	// Graceful stale fallback if provider is unreachable
	if cfg.CachedSnapshot != nil {
		_ = s.repo.SaveWeatherSnapshot(r.Context(), cfg.ID, cfg.CachedSnapshot, err.Error())
		return cfg.CachedSnapshot, true
	}
	return nil, false
}

func (s *Server) handlePublicWeatherData(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.repo.GetWeatherConfigBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "weather config not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	snap, cached := s.resolveWeatherSnapshotForPublic(r, cfg)
	loc := detectPublicLocale(r, cfg.DefaultLocale)
	writeJSON(w, http.StatusOK, map[string]any{
		"config":   sanitizeWeatherResponse(cfg),
		"snapshot": snap,
		"cached":   cached,
		"locale":   loc,
	})
}

func (s *Server) handleWeatherBoardPage(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.repo.GetWeatherConfigBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "weather config not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	snap, _ := s.resolveWeatherSnapshotForPublic(r, cfg)
	loc := detectPublicLocale(r, cfg.DefaultLocale)
	if lq := strings.TrimSpace(r.URL.Query().Get("layout")); lq != "" {
		cfg.Layout = lq
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(renderWeatherBoardPage(cfg, snap, loc)))
}
