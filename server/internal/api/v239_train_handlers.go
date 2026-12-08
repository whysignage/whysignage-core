package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV239TrainRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/train/directory", s.requireAnyPermission(s.handleTrainDirectorySearch, rbac.PermTrainRead, rbac.PermDevicesRead))
	mux.HandleFunc("GET /api/v1/train/boards", s.requireAnyPermission(s.handleListTrainBoards, rbac.PermTrainRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/train/boards", s.requireAnyPermission(s.handleCreateTrainBoard, rbac.PermTrainManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("GET /api/v1/train/boards/{id}", s.requireAnyPermission(s.handleGetTrainBoard, rbac.PermTrainRead, rbac.PermDevicesRead))
	mux.HandleFunc("PUT /api/v1/train/boards/{id}", s.requireAnyPermission(s.handleUpdateTrainBoard, rbac.PermTrainManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("DELETE /api/v1/train/boards/{id}", s.requireAnyPermission(s.handleDeleteTrainBoard, rbac.PermTrainManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/train/boards/{id}/refresh", s.requireAnyPermission(s.handleRefreshTrainBoard, rbac.PermTrainManage, rbac.PermTrainRead, rbac.PermDevicesWrite))

	mux.HandleFunc("GET /api/v1/train/boards/{id}/entries", s.requireAnyPermission(s.handleListTrainManualEntries, rbac.PermTrainRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/train/boards/{id}/entries", s.requireAnyPermission(s.handleCreateTrainManualEntry, rbac.PermTrainManage, rbac.PermDevicesWrite))
	mux.HandleFunc("DELETE /api/v1/train/entries/{id}", s.requireAnyPermission(s.handleDeleteTrainManualEntry, rbac.PermTrainManage, rbac.PermDevicesWrite))
	mux.HandleFunc("POST /api/v1/train/boards/{id}/quick-playlist", s.requireAnyPermission(s.handleTrainQuickPlaylist, rbac.PermPlaylistsWrite, rbac.PermTrainManage))

	// Public Train FIDS JSON, SSE Stream & Monitor Board Page
	mux.HandleFunc("GET /api/v1/public/train/{slug}/departures", s.handlePublicTrainDepartures)
	mux.HandleFunc("GET /api/v1/public/train/{slug}/stream", s.handlePublicTrainStream)
	mux.HandleFunc("GET /train/board/{slug}", s.handleTrainBoardPage)
}

func sanitizeTrainBoardResponse(b *db.TrainBoard) *db.TrainBoard {
	cp := *b
	if cp.APIKeyEnc != "" {
		cp.APIKeyMasked = "••••••••"
	}
	return &cp
}

func (s *Server) broadcastTrainChanged(workspaceID, boardID, event string) {
	if s.trainSSE != nil && boardID != "" {
		s.trainSSE.Publish("train:"+boardID, event)
	}
	s.hub.BroadcastWorkspace(workspaceID, "train_updated", map[string]any{
		"board_id": boardID,
		"event":    event,
	})
}

func isTrainCacheFresh(b *db.TrainBoard, now time.Time) bool {
	if b.CachedSnapshot == nil || strings.TrimSpace(b.LastFetchedAt) == "" {
		return false
	}
	ts, err := time.Parse(time.RFC3339, b.LastFetchedAt)
	if err != nil {
		ts, err = time.Parse(time.RFC3339Nano, b.LastFetchedAt)
		if err != nil {
			return false
		}
	}
	ttl := b.CacheTTLSec
	if ttl < 30 {
		ttl = 30
	}
	return now.Sub(ts) < time.Duration(ttl)*time.Second
}

func requiresTrainProEntitlement(provider, displayStyle string) bool {
	p := strings.ToLower(strings.TrimSpace(provider))
	if p == "sncf_byo" || p == "db_byo" || p == "ns_byo" || p == "custom_feed" {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(displayStyle), "splitflap")
}

func (s *Server) handleTrainDirectorySearch(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, SearchTrainStationDirectory(r.URL.Query().Get("q")))
}

func (s *Server) handleListTrainBoards(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListTrainBoards(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]*db.TrainBoard, 0, len(list))
	for i := range list {
		out = append(out, sanitizeTrainBoardResponse(&list[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetTrainBoard(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	b, err := s.repo.GetTrainBoard(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "train board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sanitizeTrainBoardResponse(b))
}

func (s *Server) handleCreateTrainBoard(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "train-fids:base") {
		return
	}
	var req struct {
		Name              string   `json:"name"`
		Slug              string   `json:"slug"`
		StationCode       string   `json:"station_code"`
		StationName       string   `json:"station_name"`
		Country           string   `json:"country"`
		OperatorName      string   `json:"operator_name"`
		Timezone          string   `json:"timezone"`
		Direction         string   `json:"direction"`
		Provider          string   `json:"provider"`
		APIKey            string   `json:"api_key"`
		APIClientID       string   `json:"api_client_id"`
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
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.StationCode) == "" {
		writeError(w, http.StatusBadRequest, "name and station_code are required")
		return
	}
	if req.Provider == "custom_feed" && strings.TrimSpace(req.CustomFeedURL) != "" {
		if err := netguard.ValidateURL(req.CustomFeedURL, netguard.AllowPrivateURLs()); err != nil {
			writeError(w, http.StatusBadRequest, "blocked custom_feed_url: "+err.Error())
			return
		}
	}
	if requiresTrainProEntitlement(req.Provider, req.DisplayStyle) {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "train-fids:pro_connectors_and_solari") {
			return
		}
	}
	loc := "it"
	if norm, ok := normalizeSupportedLocale(req.DefaultLocale); ok {
		loc = norm
	}
	b := &db.TrainBoard{
		WorkspaceID:       claims.WorkspaceID,
		Name:              strings.TrimSpace(req.Name),
		Slug:              strings.TrimSpace(req.Slug),
		StationCode:       strings.TrimSpace(req.StationCode),
		StationName:       strings.TrimSpace(req.StationName),
		Country:           strings.TrimSpace(req.Country),
		OperatorName:      strings.TrimSpace(req.OperatorName),
		Timezone:          strings.TrimSpace(req.Timezone),
		Direction:         req.Direction,
		Provider:          req.Provider,
		APIClientID:       strings.TrimSpace(req.APIClientID),
		CustomFeedURL:     strings.TrimSpace(req.CustomFeedURL),
		DisplayStyle:      req.DisplayStyle,
		Theme:             req.Theme,
		AccentColor:       sanitizeHexColor(req.AccentColor, "#f59e0b"),
		BackgroundColor:   sanitizeHexColor(req.BackgroundColor, "#090b0f"),
		HotelName:         strings.TrimSpace(req.HotelName),
		HotelTransferNote: strings.TrimSpace(req.HotelTransferNote),
		DefaultLocale:     loc,
		MaxRows:           req.MaxRows,
		RotationSec:       req.RotationSec,
		EnableFlapSound:   req.EnableFlapSound,
		Columns:           req.Columns,
		CacheTTLSec:       req.CacheTTLSec,
	}
	if err := s.repo.CreateTrainBoard(r.Context(), b); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if strings.TrimSpace(req.APIKey) != "" {
		if enc, encErr := s.encryptTrainKey(claims.WorkspaceID, b.ID, req.APIKey); encErr == nil && enc != "" {
			b.APIKeyEnc = enc
			_ = s.repo.UpdateTrainBoard(r.Context(), b)
		}
	}
	// Populate initial cached snapshot (falls back cleanly to demo or empty on upstream error)
	if snap, fetchErr := s.fetchTrainBoardSnapshot(r.Context(), b); fetchErr == nil && snap != nil {
		_ = s.repo.UpdateTrainBoardCache(r.Context(), b.ID, snap, "")
		b.CachedSnapshot = snap
		b.PayloadSHA256 = snap.PayloadSHA256
		b.LastFetchedAt = snap.FetchedAt
	}
	s.broadcastTrainChanged(claims.WorkspaceID, b.ID, "board_created")
	writeJSON(w, http.StatusCreated, sanitizeTrainBoardResponse(b))
}

func (s *Server) handleUpdateTrainBoard(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetTrainBoard(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "train board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		Name              *string  `json:"name"`
		Slug              *string  `json:"slug"`
		StationCode       *string  `json:"station_code"`
		StationName       *string  `json:"station_name"`
		Country           *string  `json:"country"`
		OperatorName      *string  `json:"operator_name"`
		Timezone          *string  `json:"timezone"`
		Direction         *string  `json:"direction"`
		Provider          *string  `json:"provider"`
		APIKey            *string  `json:"api_key"`
		APIClientID       *string  `json:"api_client_id"`
		CustomFeedURL     *string  `json:"custom_feed_url"`
		DisplayStyle      *string  `json:"display_style"`
		Theme             *string  `json:"theme"`
		AccentColor       *string  `json:"accent_color"`
		BackgroundColor   *string  `json:"background_color"`
		HotelName         *string  `json:"hotel_name"`
		HotelTransferNote *string  `json:"hotel_transfer_note"`
		DefaultLocale     *string  `json:"default_locale"`
		MaxRows           *int     `json:"max_rows"`
		RotationSec       *int     `json:"rotation_sec"`
		EnableFlapSound   *bool    `json:"enable_flap_sound"`
		Columns           []string `json:"columns"`
		CacheTTLSec       *int     `json:"cache_ttl_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.Slug != nil {
		existing.Slug = strings.TrimSpace(*req.Slug)
	}
	if req.StationCode != nil {
		existing.StationCode = strings.TrimSpace(*req.StationCode)
	}
	if req.StationName != nil {
		existing.StationName = strings.TrimSpace(*req.StationName)
	}
	if req.Country != nil {
		existing.Country = strings.TrimSpace(*req.Country)
	}
	if req.OperatorName != nil {
		existing.OperatorName = strings.TrimSpace(*req.OperatorName)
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
	if req.APIClientID != nil {
		existing.APIClientID = strings.TrimSpace(*req.APIClientID)
	}
	if req.CustomFeedURL != nil {
		existing.CustomFeedURL = strings.TrimSpace(*req.CustomFeedURL)
	}
	if existing.Provider == "custom_feed" && existing.CustomFeedURL != "" {
		if err := netguard.ValidateURL(existing.CustomFeedURL, netguard.AllowPrivateURLs()); err != nil {
			writeError(w, http.StatusBadRequest, "blocked custom_feed_url: "+err.Error())
			return
		}
	}
	if req.DisplayStyle != nil {
		existing.DisplayStyle = *req.DisplayStyle
	}
	if requiresTrainProEntitlement(existing.Provider, existing.DisplayStyle) {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "train-fids:pro_connectors_and_solari") {
			return
		}
	}
	if req.Theme != nil {
		existing.Theme = *req.Theme
	}
	if req.AccentColor != nil {
		existing.AccentColor = sanitizeHexColor(*req.AccentColor, "#f59e0b")
	}
	if req.BackgroundColor != nil {
		existing.BackgroundColor = sanitizeHexColor(*req.BackgroundColor, "#090b0f")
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
	if len(req.Columns) > 0 {
		existing.Columns = req.Columns
	}
	if req.CacheTTLSec != nil {
		existing.CacheTTLSec = *req.CacheTTLSec
	}
	if req.APIKey != nil && strings.TrimSpace(*req.APIKey) != "" && *req.APIKey != "••••••••" {
		if enc, encErr := s.encryptTrainKey(claims.WorkspaceID, existing.ID, *req.APIKey); encErr == nil && enc != "" {
			existing.APIKeyEnc = enc
		}
	}
	if err := s.repo.UpdateTrainBoard(r.Context(), existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastTrainChanged(claims.WorkspaceID, existing.ID, "board_updated")
	writeJSON(w, http.StatusOK, sanitizeTrainBoardResponse(existing))
}

func (s *Server) handleDeleteTrainBoard(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	if err := s.repo.DeleteTrainBoard(r.Context(), claims.WorkspaceID, id); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "train board not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleRefreshTrainBoard(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	b, err := s.repo.GetTrainBoard(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "train board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	snap, fetchErr := s.fetchTrainBoardSnapshot(r.Context(), b)
	if fetchErr != nil {
		_ = s.repo.UpdateTrainBoardCache(r.Context(), b.ID, b.CachedSnapshot, fetchErr.Error())
		writeError(w, http.StatusBadGateway, fetchErr.Error())
		return
	}
	if err := s.repo.UpdateTrainBoardCache(r.Context(), b.ID, snap, ""); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastTrainChanged(claims.WorkspaceID, b.ID, "trains_refreshed")
	updated, _ := s.repo.GetTrainBoard(r.Context(), claims.WorkspaceID, b.ID)
	if updated == nil {
		updated = b
		updated.CachedSnapshot = snap
	}
	writeJSON(w, http.StatusOK, sanitizeTrainBoardResponse(updated))
}

func (s *Server) handleListTrainManualEntries(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	b, err := s.repo.GetTrainBoard(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "train board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rows, err := s.repo.ListTrainManualEntries(r.Context(), b.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleCreateTrainManualEntry(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	b, err := s.repo.GetTrainBoard(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "train board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req db.TrainDepartureRow
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	req.BoardID = b.ID
	req.Active = true
	if err := s.repo.CreateTrainManualEntry(r.Context(), claims.WorkspaceID, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastTrainChanged(claims.WorkspaceID, b.ID, "manual_entry_created")
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handleDeleteTrainManualEntry(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteTrainManualEntry(r.Context(), claims.WorkspaceID, r.PathValue("id")); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "train entry not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastTrainChanged(claims.WorkspaceID, r.URL.Query().Get("board_id"), "manual_entry_deleted")
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleTrainQuickPlaylist(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	b, err := s.repo.GetTrainBoard(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "train board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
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
	boardURL := "/train/board/" + url.PathEscape(b.Slug) + "?locale=" + url.QueryEscape(loc)
	if strings.TrimSpace(req.DisplayStyle) != "" {
		boardURL += "&style=" + url.QueryEscape(strings.TrimSpace(req.DisplayStyle))
	}
	p := &db.Playlist{
		WorkspaceID: claims.WorkspaceID,
		Name:        "Train FIDS · " + b.StationCode + " " + b.Name,
		Items: []protocol.PlaylistItemSpec{
			{
				ID:         "train-fids-" + b.Slug,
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

func (s *Server) resolvePublicTrainPayload(r *http.Request, b *db.TrainBoard) map[string]any {
	var snap *db.TrainSnapshot
	cached := false
	if isTrainCacheFresh(b, time.Now().UTC()) {
		snap = b.CachedSnapshot
		cached = true
	} else {
		fresh, err := s.fetchTrainBoardSnapshot(r.Context(), b)
		if err == nil && fresh != nil {
			_ = s.repo.UpdateTrainBoardCache(r.Context(), b.ID, fresh, "")
			snap = fresh
		} else if b.CachedSnapshot != nil {
			errMsg := ""
			if err != nil {
				errMsg = err.Error()
			}
			_ = s.repo.UpdateTrainBoardCache(r.Context(), b.ID, b.CachedSnapshot, errMsg)
			snap = b.CachedSnapshot
			cached = true
		}
	}
	manual, _ := s.repo.ListTrainManualEntries(r.Context(), b.ID)
	dir := b.Direction
	if qd := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("direction"))); qd == "departures" || qd == "arrivals" || qd == "both" {
		dir = qd
	}
	rows := mergeTrainRows(snap, manual, dir, b.MaxRows)
	attr := ""
	fetchedAt := b.LastFetchedAt
	sha := b.PayloadSHA256
	if snap != nil {
		attr = snap.Attribution
		if snap.FetchedAt != "" {
			fetchedAt = snap.FetchedAt
		}
		if snap.PayloadSHA256 != "" {
			sha = snap.PayloadSHA256
		}
	}
	return map[string]any{
		"board":          sanitizeTrainBoardResponse(b),
		"departures":     rows,
		"attribution":    attr,
		"fetched_at":     fetchedAt,
		"payload_sha256": sha,
		"cached":         cached,
		"locale":         detectPublicLocale(r, b.DefaultLocale),
	}
}

func (s *Server) handlePublicTrainDepartures(w http.ResponseWriter, r *http.Request) {
	b, err := s.repo.GetTrainBoardBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "train board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.resolvePublicTrainPayload(r, b))
}

func (s *Server) handlePublicTrainStream(w http.ResponseWriter, r *http.Request) {
	b, err := s.repo.GetTrainBoardBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "train board not found")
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

	ch, unsub := s.trainSSE.Subscribe("train:" + b.ID)
	defer unsub()

	sendSnapshot := func(ev string) {
		latest, gErr := s.repo.GetTrainBoard(r.Context(), b.WorkspaceID, b.ID)
		if gErr != nil {
			latest = b
		}
		raw, _ := json.Marshal(s.resolvePublicTrainPayload(r, latest))
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, raw)
		flusher.Flush()
	}

	sendSnapshot("train_departures")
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

func (s *Server) handleTrainBoardPage(w http.ResponseWriter, r *http.Request) {
	b, err := s.repo.GetTrainBoardBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "train board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if qs := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("style"))); qs == "splitflap" || qs == "modern-rail" || qs == "hotel-concierge" || qs == "compact" {
		b.DisplayStyle = qs
	}
	payload := s.resolvePublicTrainPayload(r, b)
	loc := payload["locale"].(string)
	rows, _ := payload["departures"].([]db.TrainDepartureRow)
	attr, _ := payload["attribution"].(string)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(renderTrainBoardPage(b, rows, attr, loc)))
}

// appendTrainDataSources embeds cached offline-first train snapshots into signed device manifests.
func (s *Server) appendTrainDataSources(ctx context.Context, workspaceID string, dst *[]protocol.DataSourceSnapshotSpec) {
	if dst == nil {
		return
	}
	boards, err := s.repo.ListTrainBoards(ctx, workspaceID)
	if err != nil {
		return
	}
	for _, b := range boards {
		manual, _ := s.repo.ListTrainManualEntries(ctx, b.ID)
		merged := mergeTrainRows(b.CachedSnapshot, manual, b.Direction, b.MaxRows)
		rows := make([]map[string]any, 0, len(merged)+1)
		attr := ""
		if b.CachedSnapshot != nil {
			attr = b.CachedSnapshot.Attribution
		}
		rows = append(rows, map[string]any{
			"_meta":          true,
			"slug":           b.Slug,
			"station_code":   b.StationCode,
			"station_name":   b.StationName,
			"provider":       b.Provider,
			"attribution":    attr,
			"payload_sha256": b.PayloadSHA256,
		})
		for _, r := range merged {
			rows = append(rows, map[string]any{
				"direction":      r.Direction,
				"train_number":   r.TrainNumber,
				"train_category": r.TrainCategory,
				"operator":       r.Operator,
				"destination":    r.Destination,
				"scheduled_time": r.ScheduledTime,
				"estimated_time": r.EstimatedTime,
				"platform":       r.Platform,
				"status":         r.Status,
				"delay_minutes":  r.DelayMinutes,
			})
		}
		*dst = append(*dst, protocol.DataSourceSnapshotSpec{
			ID:         "train-board-" + b.ID,
			Name:       b.Name,
			Kind:       "train_fids",
			CachedRows: rows,
			SyncedAt:   b.LastFetchedAt,
		})
	}
}
