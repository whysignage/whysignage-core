package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV236AirportRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/airport/directory", s.requireAnyPermission(s.handleAirportDirectorySearch, rbac.PermAirportRead, rbac.PermDevicesRead))
	mux.HandleFunc("GET /api/v1/airport/boards", s.requireAnyPermission(s.handleListAirportBoards, rbac.PermAirportRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/airport/boards", s.requireAnyPermission(s.handleCreateAirportBoard, rbac.PermAirportManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("GET /api/v1/airport/boards/{id}", s.requireAnyPermission(s.handleGetAirportBoard, rbac.PermAirportRead, rbac.PermDevicesRead))
	mux.HandleFunc("PUT /api/v1/airport/boards/{id}", s.requireAnyPermission(s.handleUpdateAirportBoard, rbac.PermAirportManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("DELETE /api/v1/airport/boards/{id}", s.requireAnyPermission(s.handleDeleteAirportBoard, rbac.PermAirportManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/airport/boards/{id}/refresh", s.requireAnyPermission(s.handleRefreshAirportBoard, rbac.PermAirportManage, rbac.PermAirportRead, rbac.PermDevicesWrite))

	mux.HandleFunc("GET /api/v1/airport/boards/{id}/flights", s.requireAnyPermission(s.handleListAirportManualFlights, rbac.PermAirportRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/airport/boards/{id}/flights", s.requireAnyPermission(s.handleCreateAirportManualFlight, rbac.PermAirportManage, rbac.PermDevicesWrite))
	mux.HandleFunc("DELETE /api/v1/airport/flights/{id}", s.requireAnyPermission(s.handleDeleteAirportManualFlight, rbac.PermAirportManage, rbac.PermDevicesWrite))
	mux.HandleFunc("POST /api/v1/airport/boards/{id}/quick-playlist", s.requireAnyPermission(s.handleAirportQuickPlaylist, rbac.PermPlaylistsWrite, rbac.PermAirportManage))

	// Public FIDS JSON, SSE Stream & Monitor Board Page
	mux.HandleFunc("GET /api/v1/public/airport/{slug}/flights", s.handlePublicAirportFlights)
	mux.HandleFunc("GET /api/v1/public/airport/{slug}/stream", s.handlePublicAirportStream)
	mux.HandleFunc("GET /airport/board/{slug}", s.handleAirportBoardPage)
}

func sanitizeAirportResponse(b *db.AirportBoard) *db.AirportBoard {
	cp := *b
	if cp.APIKey != "" {
		cp.APIKey = "••••••••"
	}
	return &cp
}

func (s *Server) broadcastAirportChanged(workspaceID, boardID, event string) {
	if s.airportSSE != nil && boardID != "" {
		s.airportSSE.Publish("airport:"+boardID, event)
	}
	s.hub.BroadcastWorkspace(workspaceID, "airport_updated", map[string]any{
		"board_id": boardID,
		"event":    event,
	})
}

func isAirportCacheFresh(b *db.AirportBoard, now time.Time) bool {
	if b.CachedSnapshot == nil || strings.TrimSpace(b.LastFetchedAt) == "" {
		return false
	}
	ts, err := time.Parse(time.RFC3339, b.LastFetchedAt)
	if err != nil {
		return false
	}
	ttl := b.CacheTTLSec
	if ttl < 30 {
		ttl = 30
	}
	return now.Sub(ts) < time.Duration(ttl)*time.Second
}

func (s *Server) handleAirportDirectorySearch(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, SearchAirportDirectory(r.URL.Query().Get("q")))
}

func (s *Server) handleListAirportBoards(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListAirportBoards(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]*db.AirportBoard, 0, len(list))
	for i := range list {
		out = append(out, sanitizeAirportResponse(&list[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateAirportBoard(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Name              string   `json:"name"`
		Slug              string   `json:"slug"`
		AirportIATA       string   `json:"airport_iata"`
		AirportICAO       string   `json:"airport_icao"`
		AirportName       string   `json:"airport_name"`
		Timezone          string   `json:"timezone"`
		Direction         string   `json:"direction"`
		Provider          string   `json:"provider"`
		APIKey            string   `json:"api_key"`
		CustomFeedURL     string   `json:"custom_feed_url"`
		DisplayStyle      string   `json:"display_style"`
		Theme             string   `json:"theme"`
		AccentColor       string   `json:"accent_color"`
		BackgroundColor   string   `json:"background_color"`
		HotelName         string   `json:"hotel_name"`
		HotelTransferNote string   `json:"hotel_transfer_note"`
		DefaultLocale     string   `json:"default_locale"`
		MaxRows           int      `json:"max_rows"`
		RotationSec       int      `json:"rotation_sec"`
		EnableFlapSound   bool     `json:"enable_flap_sound"`
		Columns           []string `json:"columns"`
		CacheTTLSec       int      `json:"cache_ttl_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "board name is required")
		return
	}
	loc := "en"
	if norm, ok := normalizeSupportedLocale(req.DefaultLocale); ok {
		loc = norm
	}
	b := &db.AirportBoard{
		WorkspaceID:       claims.WorkspaceID,
		Name:              strings.TrimSpace(req.Name),
		Slug:              strings.TrimSpace(req.Slug),
		AirportIATA:       strings.TrimSpace(req.AirportIATA),
		AirportICAO:       strings.TrimSpace(req.AirportICAO),
		AirportName:       strings.TrimSpace(req.AirportName),
		Timezone:          strings.TrimSpace(req.Timezone),
		Direction:         req.Direction,
		Provider:          req.Provider,
		APIKey:            strings.TrimSpace(req.APIKey),
		CustomFeedURL:     strings.TrimSpace(req.CustomFeedURL),
		DisplayStyle:      req.DisplayStyle,
		Theme:             req.Theme,
		AccentColor:       sanitizeHexColor(req.AccentColor, "#f59e0b"),
		BackgroundColor:   sanitizeHexColor(req.BackgroundColor, "#0a0c10"),
		HotelName:         strings.TrimSpace(req.HotelName),
		HotelTransferNote: strings.TrimSpace(req.HotelTransferNote),
		DefaultLocale:     loc,
		MaxRows:           req.MaxRows,
		RotationSec:       req.RotationSec,
		EnableFlapSound:   req.EnableFlapSound,
		Columns:           req.Columns,
		CacheTTLSec:       req.CacheTTLSec,
	}
	if err := s.repo.CreateAirportBoard(r.Context(), b); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastAirportChanged(claims.WorkspaceID, b.ID, "board_created")
	writeJSON(w, http.StatusCreated, sanitizeAirportResponse(b))
}

func (s *Server) handleGetAirportBoard(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	b, err := s.repo.GetAirportBoard(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "airport board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if b.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	writeJSON(w, http.StatusOK, sanitizeAirportResponse(b))
}

func (s *Server) handleUpdateAirportBoard(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetAirportBoard(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "airport board not found")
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
		Name              *string   `json:"name"`
		AirportIATA       *string   `json:"airport_iata"`
		AirportICAO       *string   `json:"airport_icao"`
		AirportName       *string   `json:"airport_name"`
		Timezone          *string   `json:"timezone"`
		Direction         *string   `json:"direction"`
		Provider          *string   `json:"provider"`
		APIKey            *string   `json:"api_key"`
		CustomFeedURL     *string   `json:"custom_feed_url"`
		DisplayStyle      *string   `json:"display_style"`
		Theme             *string   `json:"theme"`
		AccentColor       *string   `json:"accent_color"`
		BackgroundColor   *string   `json:"background_color"`
		HotelName         *string   `json:"hotel_name"`
		HotelTransferNote *string   `json:"hotel_transfer_note"`
		DefaultLocale     *string   `json:"default_locale"`
		MaxRows           *int      `json:"max_rows"`
		RotationSec       *int      `json:"rotation_sec"`
		EnableFlapSound   *bool     `json:"enable_flap_sound"`
		Columns           *[]string `json:"columns"`
		CacheTTLSec       *int      `json:"cache_ttl_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.AirportIATA != nil {
		existing.AirportIATA = strings.TrimSpace(*req.AirportIATA)
	}
	if req.AirportICAO != nil {
		existing.AirportICAO = strings.TrimSpace(*req.AirportICAO)
	}
	if req.AirportName != nil {
		existing.AirportName = strings.TrimSpace(*req.AirportName)
	}
	if req.Timezone != nil {
		existing.Timezone = strings.TrimSpace(*req.Timezone)
	}
	if req.Direction != nil {
		existing.Direction = *req.Direction
	}
	if req.Provider != nil {
		existing.Provider = *req.Provider
	}
	if req.APIKey != nil && *req.APIKey != "••••••••" {
		existing.APIKey = strings.TrimSpace(*req.APIKey)
	}
	if req.CustomFeedURL != nil {
		existing.CustomFeedURL = strings.TrimSpace(*req.CustomFeedURL)
	}
	if req.DisplayStyle != nil {
		existing.DisplayStyle = *req.DisplayStyle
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
	if req.HotelName != nil {
		existing.HotelName = strings.TrimSpace(*req.HotelName)
	}
	if req.HotelTransferNote != nil {
		existing.HotelTransferNote = strings.TrimSpace(*req.HotelTransferNote)
	}
	if req.DefaultLocale != nil {
		if norm, ok := normalizeSupportedLocale(*req.DefaultLocale); ok {
			existing.DefaultLocale = norm
		}
	}
	if req.MaxRows != nil {
		existing.MaxRows = *req.MaxRows
	}
	if req.RotationSec != nil {
		existing.RotationSec = *req.RotationSec
	}
	if req.EnableFlapSound != nil {
		existing.EnableFlapSound = *req.EnableFlapSound
	}
	if req.Columns != nil {
		existing.Columns = *req.Columns
	}
	if req.CacheTTLSec != nil {
		existing.CacheTTLSec = *req.CacheTTLSec
	}
	if err := s.repo.UpdateAirportBoard(r.Context(), existing); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastAirportChanged(claims.WorkspaceID, existing.ID, "board_updated")
	writeJSON(w, http.StatusOK, sanitizeAirportResponse(existing))
}

func (s *Server) handleDeleteAirportBoard(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetAirportBoard(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "airport board not found")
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
	if err := s.repo.DeleteAirportBoard(r.Context(), existing.ID, claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastAirportChanged(claims.WorkspaceID, existing.ID, "board_deleted")
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleRefreshAirportBoard(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	b, err := s.repo.GetAirportBoard(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "airport board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if b.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	snap, fetchErr := s.fetchAirportSnapshot(r.Context(), b)
	if fetchErr != nil {
		_ = s.repo.SaveAirportSnapshot(r.Context(), b.ID, b.CachedSnapshot, fetchErr.Error())
		writeError(w, http.StatusBadGateway, fetchErr.Error())
		return
	}
	_ = s.repo.SaveAirportSnapshot(r.Context(), b.ID, snap, "")
	b.CachedSnapshot = snap
	b.LastFetchedAt = snap.FetchedAt
	b.LastError = ""
	s.broadcastAirportChanged(claims.WorkspaceID, b.ID, "flights_refreshed")
	writeJSON(w, http.StatusOK, sanitizeAirportResponse(b))
}

func (s *Server) handleListAirportManualFlights(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	b, err := s.repo.GetAirportBoard(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "airport board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if b.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	rows, err := s.repo.ListAirportManualFlights(r.Context(), b.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleCreateAirportManualFlight(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	b, err := s.repo.GetAirportBoard(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "airport board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if b.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req db.AirportFlight
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	req.BoardID = b.ID
	req.Active = true
	if err := s.repo.CreateAirportManualFlight(r.Context(), claims.WorkspaceID, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastAirportChanged(claims.WorkspaceID, b.ID, "manual_flight_created")
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handleDeleteAirportManualFlight(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteAirportManualFlight(r.Context(), r.PathValue("id"), claims.WorkspaceID); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "flight not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastAirportChanged(claims.WorkspaceID, r.URL.Query().Get("board_id"), "manual_flight_deleted")
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleAirportQuickPlaylist(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	b, err := s.repo.GetAirportBoard(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "airport board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if b.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Locale       string `json:"locale"`
		DisplayStyle string `json:"display_style"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	loc := b.DefaultLocale
	if norm, ok := normalizeSupportedLocale(req.Locale); ok {
		loc = norm
	}
	boardURL := "/airport/board/" + url.PathEscape(b.Slug) + "?locale=" + url.QueryEscape(loc)
	if strings.TrimSpace(req.DisplayStyle) != "" {
		boardURL += "&style=" + url.QueryEscape(strings.TrimSpace(req.DisplayStyle))
	}
	p := &db.Playlist{
		WorkspaceID: claims.WorkspaceID,
		Name:        "Airport FIDS · " + b.AirportIATA + " " + b.Name,
		Items: []protocol.PlaylistItemSpec{
			{
				ID:         "airport-fids-" + b.Slug,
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

func (s *Server) resolvePublicAirportPayload(r *http.Request, b *db.AirportBoard) map[string]any {
	var snap *db.AirportSnapshot
	cached := false
	if isAirportCacheFresh(b, time.Now().UTC()) {
		snap = b.CachedSnapshot
		cached = true
	} else {
		fresh, err := s.fetchAirportSnapshot(r.Context(), b)
		if err == nil {
			_ = s.repo.SaveAirportSnapshot(r.Context(), b.ID, fresh, "")
			snap = fresh
		} else if b.CachedSnapshot != nil {
			_ = s.repo.SaveAirportSnapshot(r.Context(), b.ID, b.CachedSnapshot, err.Error())
			snap = b.CachedSnapshot
			cached = true
		}
	}
	manual, _ := s.repo.ListAirportManualFlights(r.Context(), b.ID)
	dir := b.Direction
	if qd := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("direction"))); qd == "departures" || qd == "arrivals" || qd == "both" {
		dir = qd
	}
	flights := mergeBoardFlights(snap, manual, dir, b.MaxRows)
	attr := ""
	fetchedAt := b.LastFetchedAt
	if snap != nil {
		attr = snap.Attribution
		if snap.FetchedAt != "" {
			fetchedAt = snap.FetchedAt
		}
	}
	return map[string]any{
		"board":       sanitizeAirportResponse(b),
		"flights":     flights,
		"attribution": attr,
		"fetched_at":  fetchedAt,
		"cached":      cached,
		"locale":      detectPublicLocale(r, b.DefaultLocale),
	}
}

func (s *Server) handlePublicAirportFlights(w http.ResponseWriter, r *http.Request) {
	b, err := s.repo.GetAirportBoardBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "airport board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.resolvePublicAirportPayload(r, b))
}

func (s *Server) handlePublicAirportStream(w http.ResponseWriter, r *http.Request) {
	b, err := s.repo.GetAirportBoardBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "airport board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := s.airportSSE.Subscribe("airport:" + b.ID)
	defer unsub()

	sendSnapshot := func(ev string) {
		latest, gErr := s.repo.GetAirportBoard(r.Context(), b.ID)
		if gErr != nil {
			latest = b
		}
		raw, _ := json.Marshal(s.resolvePublicAirportPayload(r, latest))
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, raw)
		flusher.Flush()
	}

	sendSnapshot("airport_flights")
	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev := <-ch:
			sendSnapshot(ev)
		}
	}
}

func (s *Server) handleAirportBoardPage(w http.ResponseWriter, r *http.Request) {
	b, err := s.repo.GetAirportBoardBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "airport board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if qs := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("style"))); qs == "splitflap" || qs == "modern-fids" || qs == "hotel-concierge" || qs == "compact" {
		b.DisplayStyle = qs
	}
	payload := s.resolvePublicAirportPayload(r, b)
	loc := payload["locale"].(string)
	flights, _ := payload["flights"].([]db.AirportFlight)
	attr, _ := payload["attribution"].(string)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(renderAirportBoardPage(b, flights, attr, loc)))
}
