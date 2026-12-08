package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/qrcode"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

type queueSSEBroker struct {
	mu      sync.RWMutex
	clients map[string]map[chan string]struct{}
}

func newQueueSSEBroker() *queueSSEBroker {
	return &queueSSEBroker{
		clients: make(map[string]map[chan string]struct{}),
	}
}

func (b *queueSSEBroker) Subscribe(locationID string) (chan string, func()) {
	ch := make(chan string, 16)
	b.mu.Lock()
	if b.clients[locationID] == nil {
		b.clients[locationID] = make(map[chan string]struct{})
	}
	b.clients[locationID][ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		if subs := b.clients[locationID]; subs != nil {
			delete(subs, ch)
			if len(subs) == 0 {
				delete(b.clients, locationID)
			}
		}
		b.mu.Unlock()
		close(ch)
	}
}

func (b *queueSSEBroker) Publish(locationID, event string) {
	b.mu.RLock()
	subs := b.clients[locationID]
	targets := make([]chan string, 0, len(subs))
	for ch := range subs {
		targets = append(targets, ch)
	}
	b.mu.RUnlock()
	for _, ch := range targets {
		select {
		case ch <- event:
		default:
		}
	}
}

func (s *Server) registerV232QueueRoutes(mux *http.ServeMux) {
	// Authenticated Backoffice & Operator endpoints (fallback permissions keep upgraded RBAC roles working)
	mux.HandleFunc("GET /api/v1/queue/locations", s.requireAnyPermission(s.handleListQueueLocations, rbac.PermQueueRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/queue/locations", s.requireAnyPermission(s.handleCreateQueueLocation, rbac.PermQueueManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("GET /api/v1/queue/locations/{id}", s.requireAnyPermission(s.handleGetQueueLocation, rbac.PermQueueRead, rbac.PermDevicesRead))
	mux.HandleFunc("PUT /api/v1/queue/locations/{id}", s.requireAnyPermission(s.handleUpdateQueueLocation, rbac.PermQueueManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("DELETE /api/v1/queue/locations/{id}", s.requireAnyPermission(s.handleDeleteQueueLocation, rbac.PermQueueManage, rbac.PermWorkspaceManage))

	mux.HandleFunc("POST /api/v1/queue/locations/{id}/services", s.requireAnyPermission(s.handleCreateQueueService, rbac.PermQueueManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("PUT /api/v1/queue/services/{id}", s.requireAnyPermission(s.handleUpdateQueueService, rbac.PermQueueManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("DELETE /api/v1/queue/services/{id}", s.requireAnyPermission(s.handleDeleteQueueService, rbac.PermQueueManage, rbac.PermWorkspaceManage))

	mux.HandleFunc("POST /api/v1/queue/locations/{id}/counters", s.requireAnyPermission(s.handleCreateQueueCounter, rbac.PermQueueManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("PUT /api/v1/queue/counters/{id}", s.requireAnyPermission(s.handleUpdateQueueCounter, rbac.PermQueueManage, rbac.PermQueueOperate, rbac.PermWorkspaceManage))
	mux.HandleFunc("DELETE /api/v1/queue/counters/{id}", s.requireAnyPermission(s.handleDeleteQueueCounter, rbac.PermQueueManage, rbac.PermWorkspaceManage))

	mux.HandleFunc("POST /api/v1/queue/locations/{id}/tickets", s.requireAnyPermission(s.handleIssueManualQueueTicket, rbac.PermQueueOperate, rbac.PermTemplatesWrite, rbac.PermDevicesWrite))
	mux.HandleFunc("POST /api/v1/queue/counters/{id}/call-next", s.requireAnyPermission(s.handleCallNextQueueTicket, rbac.PermQueueOperate, rbac.PermTemplatesWrite, rbac.PermDevicesWrite))
	mux.HandleFunc("POST /api/v1/queue/tickets/{id}/call", s.requireAnyPermission(s.handleCallSpecificQueueTicket, rbac.PermQueueOperate, rbac.PermTemplatesWrite, rbac.PermDevicesWrite))
	mux.HandleFunc("POST /api/v1/queue/tickets/{id}/recall", s.requireAnyPermission(s.handleRecallQueueTicket, rbac.PermQueueOperate, rbac.PermTemplatesWrite, rbac.PermDevicesWrite))
	mux.HandleFunc("POST /api/v1/queue/tickets/{id}/serve", s.requireAnyPermission(s.handleServeQueueTicket, rbac.PermQueueOperate, rbac.PermTemplatesWrite, rbac.PermDevicesWrite))
	mux.HandleFunc("POST /api/v1/queue/tickets/{id}/complete", s.requireAnyPermission(s.handleCompleteQueueTicket, rbac.PermQueueOperate, rbac.PermTemplatesWrite, rbac.PermDevicesWrite))
	mux.HandleFunc("POST /api/v1/queue/tickets/{id}/no-show", s.requireAnyPermission(s.handleNoShowQueueTicket, rbac.PermQueueOperate, rbac.PermTemplatesWrite, rbac.PermDevicesWrite))
	mux.HandleFunc("POST /api/v1/queue/tickets/{id}/cancel", s.requireAnyPermission(s.handleCancelQueueTicket, rbac.PermQueueOperate, rbac.PermTemplatesWrite, rbac.PermDevicesWrite))
	mux.HandleFunc("POST /api/v1/queue/tickets/{id}/transfer", s.requireAnyPermission(s.handleTransferQueueTicket, rbac.PermQueueOperate, rbac.PermTemplatesWrite, rbac.PermDevicesWrite))

	mux.HandleFunc("POST /api/v1/queue/locations/{id}/reset", s.requireAnyPermission(s.handleResetQueueLocation, rbac.PermQueueManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("GET /api/v1/queue/locations/{id}/analytics", s.requireAnyPermission(s.handleQueueAnalytics, rbac.PermQueueRead, rbac.PermAnalyticsRead, rbac.PermDevicesRead))
	mux.HandleFunc("GET /api/v1/queue/locations/{id}/export.csv", s.requireAnyPermission(s.handleQueueExportCSV, rbac.PermQueueRead, rbac.PermAnalyticsRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/queue/locations/{id}/quick-playlist", s.requireAnyPermission(s.handleQueueQuickPlaylist, rbac.PermPlaylistsWrite, rbac.PermQueueManage))

	// Public Customer Mobile PWA, Waiting Room Board & Real-time Endpoints
	mux.HandleFunc("GET /api/v1/public/queue/{slug}/state", s.handlePublicQueueState)
	mux.HandleFunc("GET /api/v1/public/queue/{slug}/stream", s.handlePublicQueueStream)
	mux.HandleFunc("GET /api/v1/public/queue/{slug}/qr.svg", s.handlePublicQueueQRSVG)
	mux.HandleFunc("POST /api/v1/public/queue/{slug}/tickets", s.handlePublicIssueQueueTicket)
	mux.HandleFunc("GET /api/v1/public/queue-ticket/{token}", s.handlePublicQueueTicketStatus)
	mux.HandleFunc("POST /api/v1/public/queue-ticket/{token}/cancel", s.handlePublicCancelQueueTicket)

	mux.HandleFunc("GET /queue/join/{slug}", s.handleQueueJoinPage)
	mux.HandleFunc("GET /queue/ticket/{token}", s.handleQueueTicketPage)
	mux.HandleFunc("GET /queue/board/{slug}", s.handleQueueBoardPage)
}

func (s *Server) signQueueQRToken(locationID string, rotationSec int, now time.Time) string {
	if rotationSec < 30 {
		rotationSec = 120
	}
	bucket := now.UTC().Unix() / int64(rotationSec)
	return s.signQueueQRTokenBucket(locationID, bucket)
}

func (s *Server) signQueueQRTokenBucket(locationID string, bucket int64) string {
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = mac.Write([]byte("ws-queue-qr-v1:" + locationID + ":" + strconv.FormatInt(bucket, 10)))
	return strconv.FormatInt(bucket, 36) + "." + hex.EncodeToString(mac.Sum(nil)[:8])
}

func (s *Server) verifyQueueQRToken(locationID, tok string, rotationSec int, now time.Time) bool {
	if rotationSec < 30 {
		rotationSec = 120
	}
	parts := strings.Split(strings.TrimSpace(tok), ".")
	if len(parts) != 2 {
		return false
	}
	bucket, err := strconv.ParseInt(parts[0], 36, 64)
	if err != nil {
		return false
	}
	cur := now.UTC().Unix() / int64(rotationSec)
	if bucket < cur-1 || bucket > cur+1 {
		return false
	}
	expected := s.signQueueQRTokenBucket(locationID, bucket)
	return hmac.Equal([]byte(strings.ToLower(strings.TrimSpace(tok))), []byte(strings.ToLower(expected)))
}

func (s *Server) broadcastQueueChanged(workspaceID, locationID, event string, ticket *db.QueueTicket) {
	if s.queueSSE != nil {
		s.queueSSE.Publish(locationID, event)
	}
	payload := map[string]any{
		"location_id": locationID,
		"event":       event,
	}
	if ticket != nil {
		payload["ticket_id"] = ticket.ID
		payload["ticket_code"] = ticket.TicketCode
		payload["counter_name"] = ticket.CounterName
		payload["status"] = ticket.Status
		payload["recall_count"] = ticket.RecallCount
	}
	s.hub.BroadcastWorkspace(workspaceID, "queue_updated", payload)
}

func (s *Server) resolveQueueJoinURL(r *http.Request, loc *db.QueueLocation, includeQRToken bool) string {
	base := strings.TrimRight(strings.TrimSpace(loc.PublicBaseURL), "/")
	if base == "" {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		if host := strings.TrimSpace(r.Host); host != "" {
			base = scheme + "://" + host
		}
	}
	u := base + "/queue/join/" + url.PathEscape(loc.Slug)
	q := url.Values{}
	if includeQRToken && loc.RequireQRToken {
		q.Set("qt", s.signQueueQRToken(loc.ID, loc.QRRotationSec, time.Now().UTC()))
	}
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

func (s *Server) handleListQueueLocations(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	locs, err := s.repo.ListQueueLocations(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, locs)
}

func (s *Server) handleCreateQueueLocation(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Name           string `json:"name"`
		Slug           string `json:"slug"`
		Description    string `json:"description"`
		Timezone       string `json:"timezone"`
		DefaultLocale  string `json:"default_locale"`
		Status         string `json:"status"`
		MaxWaiting     int    `json:"max_waiting"`
		AvgServiceSec  int    `json:"avg_service_sec"`
		RequireQRToken bool   `json:"require_qr_token"`
		QRRotationSec  int    `json:"qr_rotation_sec"`
		EnableSound    *bool  `json:"enable_sound"`
		EnableTTS      bool   `json:"enable_tts"`
		VoiceLocale    string `json:"voice_locale"`
		AccentColor    string `json:"accent_color"`
		WelcomeMessage string `json:"welcome_message"`
		BoardFooter    string `json:"board_footer"`
		AutoResetDaily *bool  `json:"auto_reset_daily"`
		PublicBaseURL  string `json:"public_base_url"`
		QRSecurityMode string `json:"qr_security_mode"`
		SeedDefaults   *bool  `json:"seed_defaults"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	sound := true
	if req.EnableSound != nil {
		sound = *req.EnableSound
	}
	autoReset := true
	if req.AutoResetDaily != nil {
		autoReset = *req.AutoResetDaily
	}
	seedDefaults := true
	if req.SeedDefaults != nil {
		seedDefaults = *req.SeedDefaults
	}
	defLocale := req.DefaultLocale
	if norm, ok := normalizeSupportedLocale(defLocale); ok {
		defLocale = norm
	} else {
		defLocale = "it"
	}
	voiceLocale := req.VoiceLocale
	if norm, ok := normalizeSupportedLocale(voiceLocale); ok {
		voiceLocale = norm
	} else {
		voiceLocale = defLocale
	}

	loc := &db.QueueLocation{
		WorkspaceID:    claims.WorkspaceID,
		Slug:           req.Slug,
		Name:           req.Name,
		Description:    req.Description,
		Timezone:       req.Timezone,
		DefaultLocale:  defLocale,
		Status:         req.Status,
		MaxWaiting:     req.MaxWaiting,
		AvgServiceSec:  req.AvgServiceSec,
		RequireQRToken: req.RequireQRToken,
		QRRotationSec:  req.QRRotationSec,
		EnableSound:    sound,
		EnableTTS:      req.EnableTTS,
		VoiceLocale:    voiceLocale,
		AccentColor:    req.AccentColor,
		WelcomeMessage: req.WelcomeMessage,
		BoardFooter:    req.BoardFooter,
		AutoResetDaily: autoReset,
		PublicBaseURL:  req.PublicBaseURL,
		QRSecurityMode: req.QRSecurityMode,
	}
	if err := s.repo.CreateQueueLocation(r.Context(), loc, seedDefaults); err != nil {
		if errors.Is(err, db.ErrQueueConflict) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "QUEUE_LOCATION_CREATED",
		TargetType:  "queue_location",
		TargetID:    loc.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"slug":%q,"name":%q}`, loc.Slug, loc.Name),
	})
	detail, err := s.repo.GetQueueLocationDetail(r.Context(), claims.WorkspaceID, loc.ID)
	if err != nil {
		writeJSON(w, http.StatusCreated, loc)
		return
	}
	writeJSON(w, http.StatusCreated, detail)
}

func (s *Server) handleGetQueueLocation(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	detail, err := s.repo.GetQueueLocationDetail(r.Context(), claims.WorkspaceID, id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleUpdateQueueLocation(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetQueueLocation(r.Context(), claims.WorkspaceID, id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		Name           *string `json:"name"`
		Slug           *string `json:"slug"`
		Description    *string `json:"description"`
		Timezone       *string `json:"timezone"`
		DefaultLocale  *string `json:"default_locale"`
		Status         *string `json:"status"`
		MaxWaiting     *int    `json:"max_waiting"`
		AvgServiceSec  *int    `json:"avg_service_sec"`
		RequireQRToken *bool   `json:"require_qr_token"`
		QRRotationSec  *int    `json:"qr_rotation_sec"`
		EnableSound    *bool   `json:"enable_sound"`
		EnableTTS      *bool   `json:"enable_tts"`
		VoiceLocale    *string `json:"voice_locale"`
		AccentColor    *string `json:"accent_color"`
		WelcomeMessage *string `json:"welcome_message"`
		BoardFooter    *string `json:"board_footer"`
		AutoResetDaily *bool   `json:"auto_reset_daily"`
		PublicBaseURL  *string `json:"public_base_url"`
		QRSecurityMode *string `json:"qr_security_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.Slug != nil {
		existing.Slug = *req.Slug
	}
	if req.Description != nil {
		existing.Description = *req.Description
	}
	if req.Timezone != nil {
		existing.Timezone = *req.Timezone
	}
	if req.DefaultLocale != nil {
		if norm, ok := normalizeSupportedLocale(*req.DefaultLocale); ok {
			existing.DefaultLocale = norm
		}
	}
	if req.Status != nil {
		existing.Status = *req.Status
	}
	if req.MaxWaiting != nil {
		existing.MaxWaiting = *req.MaxWaiting
	}
	if req.AvgServiceSec != nil {
		existing.AvgServiceSec = *req.AvgServiceSec
	}
	if req.RequireQRToken != nil {
		existing.RequireQRToken = *req.RequireQRToken
	}
	if req.QRRotationSec != nil {
		existing.QRRotationSec = *req.QRRotationSec
	}
	if req.EnableSound != nil {
		existing.EnableSound = *req.EnableSound
	}
	if req.EnableTTS != nil {
		existing.EnableTTS = *req.EnableTTS
	}
	if req.VoiceLocale != nil {
		if norm, ok := normalizeSupportedLocale(*req.VoiceLocale); ok {
			existing.VoiceLocale = norm
		}
	}
	if req.AccentColor != nil {
		existing.AccentColor = *req.AccentColor
	}
	if req.WelcomeMessage != nil {
		existing.WelcomeMessage = *req.WelcomeMessage
	}
	if req.BoardFooter != nil {
		existing.BoardFooter = *req.BoardFooter
	}
	if req.AutoResetDaily != nil {
		existing.AutoResetDaily = *req.AutoResetDaily
	}
	if req.PublicBaseURL != nil {
		existing.PublicBaseURL = *req.PublicBaseURL
	}
	if req.QRSecurityMode != nil {
		existing.QRSecurityMode = db.NormalizeQRSecurityMode(*req.QRSecurityMode, existing.QRSecurityMode)
	}
	if err := s.repo.UpdateQueueLocation(r.Context(), existing); err != nil {
		if errors.Is(err, db.ErrQueueConflict) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, existing.ID, "location_updated", nil)
	detail, err := s.repo.GetQueueLocationDetail(r.Context(), claims.WorkspaceID, existing.ID)
	if err != nil {
		writeJSON(w, http.StatusOK, existing)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleDeleteQueueLocation(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	if err := s.repo.DeleteQueueLocation(r.Context(), claims.WorkspaceID, id); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "queue_updated", map[string]any{"location_id": id, "event": "location_deleted"})
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleCreateQueueService(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	locID := r.PathValue("id")
	if _, err := s.repo.GetQueueLocation(r.Context(), claims.WorkspaceID, locID); err != nil {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	var req struct {
		Code                string `json:"code"`
		Name                string `json:"name"`
		Description         string `json:"description"`
		Color               string `json:"color"`
		PriorityWeight      int    `json:"priority_weight"`
		EstimatedServiceSec int    `json:"estimated_service_sec"`
		Active              *bool  `json:"active"`
		SortOrder           int    `json:"sort_order"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	svc := &db.QueueService{
		LocationID:          locID,
		WorkspaceID:         claims.WorkspaceID,
		Code:                req.Code,
		Name:                req.Name,
		Description:         req.Description,
		Color:               req.Color,
		PriorityWeight:      req.PriorityWeight,
		EstimatedServiceSec: req.EstimatedServiceSec,
		Active:              active,
		SortOrder:           req.SortOrder,
	}
	if err := s.repo.CreateQueueService(r.Context(), svc); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, locID, "service_created", nil)
	writeJSON(w, http.StatusCreated, svc)
}

func (s *Server) handleUpdateQueueService(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetQueueService(r.Context(), claims.WorkspaceID, id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue service not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		Code                *string `json:"code"`
		Name                *string `json:"name"`
		Description         *string `json:"description"`
		Color               *string `json:"color"`
		PriorityWeight      *int    `json:"priority_weight"`
		EstimatedServiceSec *int    `json:"estimated_service_sec"`
		Active              *bool   `json:"active"`
		SortOrder           *int    `json:"sort_order"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Code != nil {
		existing.Code = *req.Code
	}
	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.Description != nil {
		existing.Description = *req.Description
	}
	if req.Color != nil {
		existing.Color = *req.Color
	}
	if req.PriorityWeight != nil {
		existing.PriorityWeight = *req.PriorityWeight
	}
	if req.EstimatedServiceSec != nil {
		existing.EstimatedServiceSec = *req.EstimatedServiceSec
	}
	if req.Active != nil {
		existing.Active = *req.Active
	}
	if req.SortOrder != nil {
		existing.SortOrder = *req.SortOrder
	}
	if err := s.repo.UpdateQueueService(r.Context(), existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, existing.LocationID, "service_updated", nil)
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteQueueService(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetQueueService(r.Context(), claims.WorkspaceID, id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue service not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.repo.DeleteQueueService(r.Context(), claims.WorkspaceID, id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, existing.LocationID, "service_deleted", nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleCreateQueueCounter(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	locID := r.PathValue("id")
	if _, err := s.repo.GetQueueLocation(r.Context(), claims.WorkspaceID, locID); err != nil {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	var req struct {
		Code           string   `json:"code"`
		Name           string   `json:"name"`
		ServiceIDs     []string `json:"service_ids"`
		Status         string   `json:"status"`
		OperatorUserID string   `json:"operator_user_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	cnt := &db.QueueCounter{
		LocationID:     locID,
		WorkspaceID:    claims.WorkspaceID,
		Code:           req.Code,
		Name:           req.Name,
		ServiceIDs:     req.ServiceIDs,
		Status:         req.Status,
		OperatorUserID: req.OperatorUserID,
	}
	if err := s.repo.CreateQueueCounter(r.Context(), cnt); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, locID, "counter_created", nil)
	writeJSON(w, http.StatusCreated, cnt)
}

func (s *Server) handleUpdateQueueCounter(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetQueueCounter(r.Context(), claims.WorkspaceID, id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue counter not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		Code           *string   `json:"code"`
		Name           *string   `json:"name"`
		ServiceIDs     *[]string `json:"service_ids"`
		Status         *string   `json:"status"`
		OperatorUserID *string   `json:"operator_user_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Code != nil {
		existing.Code = *req.Code
	}
	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.ServiceIDs != nil {
		existing.ServiceIDs = *req.ServiceIDs
	}
	if req.Status != nil {
		existing.Status = *req.Status
	}
	if req.OperatorUserID != nil {
		existing.OperatorUserID = *req.OperatorUserID
	}
	if err := s.repo.UpdateQueueCounter(r.Context(), existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, existing.LocationID, "counter_updated", nil)
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteQueueCounter(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetQueueCounter(r.Context(), claims.WorkspaceID, id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue counter not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.repo.DeleteQueueCounter(r.Context(), claims.WorkspaceID, id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, existing.LocationID, "counter_deleted", nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleIssueManualQueueTicket(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	locID := r.PathValue("id")
	if _, err := s.repo.GetQueueLocation(r.Context(), claims.WorkspaceID, locID); err != nil {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	var req struct {
		ServiceID    string `json:"service_id"`
		CustomerName string `json:"customer_name"`
		CustomerNote string `json:"customer_note"`
		Locale       string `json:"locale"`
		Priority     int    `json:"priority"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.ServiceID) == "" {
		writeError(w, http.StatusBadRequest, "service_id required")
		return
	}
	issued, err := s.repo.IssueQueueTicket(r.Context(), db.IssueQueueTicketInput{
		LocationID:   locID,
		ServiceID:    req.ServiceID,
		CustomerName: req.CustomerName,
		CustomerNote: req.CustomerNote,
		Locale:       req.Locale,
		Priority:     req.Priority,
		Manual:       true,
	})
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, db.ErrNotFound) {
			status = http.StatusNotFound
		} else if errors.Is(err, db.ErrQueueServiceInactive) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, locID, "ticket_issued", &issued.Ticket)
	writeJSON(w, http.StatusCreated, issued)
}

func (s *Server) handleCallNextQueueTicket(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	counterID := r.PathValue("id")
	var req struct {
		ServiceID string `json:"service_id"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	tkt, err := s.repo.CallNextQueueTicket(r.Context(), claims.WorkspaceID, counterID, req.ServiceID, claims.UserID)
	if err != nil {
		switch {
		case errors.Is(err, db.ErrNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, db.ErrQueueNoWaiting):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, tkt.LocationID, "ticket_called", tkt)
	s.dispatchNotifications(claims.WorkspaceID, "queue", map[string]any{
		"event":        "ticket_called",
		"location_id":  tkt.LocationID,
		"ticket_code":  tkt.TicketCode,
		"counter_name": tkt.CounterName,
	})
	writeJSON(w, http.StatusOK, tkt)
}

func (s *Server) handleCallSpecificQueueTicket(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ticketID := r.PathValue("id")
	var req struct {
		CounterID string `json:"counter_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.CounterID) == "" {
		writeError(w, http.StatusBadRequest, "counter_id required")
		return
	}
	tkt, err := s.repo.CallSpecificQueueTicket(r.Context(), claims.WorkspaceID, ticketID, req.CounterID, claims.UserID)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, tkt.LocationID, "ticket_called", tkt)
	writeJSON(w, http.StatusOK, tkt)
}

func (s *Server) handleRecallQueueTicket(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	tkt, err := s.repo.RecallQueueTicket(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "active ticket not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, tkt.LocationID, "ticket_recalled", tkt)
	writeJSON(w, http.StatusOK, tkt)
}

func (s *Server) handleServeQueueTicket(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	tkt, err := s.repo.StartServingQueueTicket(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "active ticket not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, tkt.LocationID, "ticket_serving", tkt)
	writeJSON(w, http.StatusOK, tkt)
}

func (s *Server) finishTicketHandler(w http.ResponseWriter, r *http.Request, status string) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	tkt, err := s.repo.FinishQueueTicket(r.Context(), claims.WorkspaceID, r.PathValue("id"), status)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ticket not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, tkt.LocationID, "ticket_"+status, tkt)
	writeJSON(w, http.StatusOK, tkt)
}

func (s *Server) handleCompleteQueueTicket(w http.ResponseWriter, r *http.Request) {
	s.finishTicketHandler(w, r, "completed")
}

func (s *Server) handleNoShowQueueTicket(w http.ResponseWriter, r *http.Request) {
	s.finishTicketHandler(w, r, "no_show")
}

func (s *Server) handleCancelQueueTicket(w http.ResponseWriter, r *http.Request) {
	s.finishTicketHandler(w, r, "cancelled")
}

func (s *Server) handleTransferQueueTicket(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		TargetServiceID string `json:"target_service_id"`
		PriorityBoost   int    `json:"priority_boost"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.TargetServiceID) == "" {
		writeError(w, http.StatusBadRequest, "target_service_id required")
		return
	}
	tkt, err := s.repo.TransferQueueTicket(r.Context(), claims.WorkspaceID, r.PathValue("id"), req.TargetServiceID, req.PriorityBoost)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, tkt.LocationID, "ticket_transferred", tkt)
	writeJSON(w, http.StatusOK, tkt)
}

func (s *Server) handleResetQueueLocation(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	locID := r.PathValue("id")
	if err := s.repo.ResetQueueLocation(r.Context(), claims.WorkspaceID, locID); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "QUEUE_LOCATION_RESET",
		TargetType:  "queue_location",
		TargetID:    locID,
		Severity:    "info",
		DetailsJSON: `{}`,
	})
	s.broadcastQueueChanged(claims.WorkspaceID, locID, "queue_reset", nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "reset"})
}

func (s *Server) handleQueueAnalytics(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	out, err := s.repo.GetQueueAnalytics(
		r.Context(),
		claims.WorkspaceID,
		r.PathValue("id"),
		r.URL.Query().Get("from"),
		r.URL.Query().Get("to"),
	)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleQueueExportCSV(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	out, err := s.repo.GetQueueAnalytics(
		r.Context(),
		claims.WorkspaceID,
		r.PathValue("id"),
		r.URL.Query().Get("from"),
		r.URL.Query().Get("to"),
	)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="queue-%s-%s.csv"`, out.LocationID, out.DateFrom))
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"ticket_code", "service_date", "service_code", "service_name", "status", "priority", "customer_name", "counter_name", "recall_count", "created_at", "called_at", "serving_at", "completed_at"})
	for _, t := range out.Tickets {
		_ = cw.Write([]string{
			t.TicketCode, t.ServiceDate, t.ServiceCode, t.ServiceName, t.Status,
			strconv.Itoa(t.Priority), t.CustomerName, t.CounterName, strconv.Itoa(t.RecallCount),
			t.CreatedAt, t.CalledAt, t.ServingAt, t.CompletedAt,
		})
	}
	cw.Flush()
}

func (s *Server) handleQueueQuickPlaylist(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	loc, err := s.repo.GetQueueLocation(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		Layout string `json:"layout"`
		Locale string `json:"locale"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	boardPath := "/queue/board/" + url.PathEscape(loc.Slug)
	q := url.Values{}
	if strings.EqualFold(strings.TrimSpace(req.Layout), "compact") {
		q.Set("layout", "compact")
	}
	if norm, ok := normalizeSupportedLocale(req.Locale); ok {
		q.Set("locale", norm)
	} else {
		q.Set("locale", loc.DefaultLocale)
	}
	if len(q) > 0 {
		boardPath += "?" + q.Encode()
	}
	p := &db.Playlist{
		WorkspaceID: claims.WorkspaceID,
		Name:        "Elimina Code · " + loc.Name,
		Items: []protocol.PlaylistItemSpec{
			{
				ID:         "queue-board-" + loc.Slug,
				Type:       "url",
				URL:        boardPath,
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

func (s *Server) handlePublicQueueState(w http.ResponseWriter, r *http.Request) {
	state, err := s.repo.GetQueuePublicStateBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	state.Location.StaticAccessToken = ""
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handlePublicQueueStream(w http.ResponseWriter, r *http.Request) {
	loc, err := s.repo.GetQueueLocationBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue not found")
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

	ch, unsub := s.queueSSE.Subscribe(loc.ID)
	defer unsub()

	sendSnapshot := func(ev string) {
		state, sErr := s.repo.GetQueuePublicStateByID(r.Context(), loc.ID)
		if sErr != nil {
			return
		}
		state.Location.StaticAccessToken = ""
		raw, _ := json.Marshal(state)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, raw)
		flusher.Flush()
	}

	sendSnapshot("queue_state")
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			sendSnapshot(ev)
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handlePublicQueueQRSVG(w http.ResponseWriter, r *http.Request) {
	loc, err := s.repo.GetQueueLocationBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	screenID := db.NormalizeQRScreenID(r.URL.Query().Get("screen_id"))
	download := r.URL.Query().Get("download") == "1"
	joinURL := s.resolveQueueJoinURL(r, loc, false)
	if loc.RequireQRToken && loc.QRSecurityMode == db.QRModeOneTimeDisplay && !download {
		tok, tErr := s.repo.IssueOrGetScreenQRToken(
			r.Context(), db.QRScopeQueueJoin, loc.WorkspaceID, loc.ID, loc.Slug,
			screenID, "", "", loc.QRRotationSec, r.URL.Query().Get("refresh") == "1",
		)
		if tErr != nil {
			writeError(w, http.StatusInternalServerError, tErr.Error())
			return
		}
		joinURL = appendURLQueryParam(joinURL, "qt", tok.Token)
		w.Header().Set("X-WhySignage-QR-Token", tok.Token)
		w.Header().Set("X-WhySignage-Screen-ID", tok.ScreenID)
	} else if loc.QRSecurityMode == db.QRModeStaticRevocable && loc.StaticAccessToken != "" {
		joinURL = appendURLQueryParam(joinURL, "st", loc.StaticAccessToken)
		w.Header().Set("X-WhySignage-Screen-ID", screenID)
	}
	svg, err := qrcode.RenderSVG(joinURL, 4)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(svg))
}

func (s *Server) handlePublicIssueQueueTicket(w http.ResponseWriter, r *http.Request) {
	if !s.queueLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	loc, err := s.repo.GetQueueLocationBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		ServiceID    string `json:"service_id"`
		CustomerName string `json:"customer_name"`
		CustomerNote string `json:"customer_note"`
		Locale       string `json:"locale"`
		QRToken      string `json:"qr_token"`
		QRClaimToken string `json:"qr_claim_token"`
		StaticToken  string `json:"static_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	st := strings.TrimSpace(req.StaticToken)
	if st == "" {
		st = strings.TrimSpace(r.URL.Query().Get("st"))
	}
	if loc.RequireQRToken {
		if loc.QRSecurityMode == db.QRModeOneTimeDisplay {
			qt := strings.TrimSpace(req.QRToken)
			if qt == "" {
				qt = strings.TrimSpace(r.URL.Query().Get("qt"))
			}
			_, nextTok, qErr := s.repo.ConsumeQRTokenOrClaim(
				r.Context(), db.QRScopeQueueJoin, loc.ID, qt, strings.TrimSpace(req.QRClaimToken), loc.QRRotationSec,
			)
			if qErr != nil {
				s.writeQRTokenError(w, qErr)
				return
			}
			if nextTok != nil {
				s.broadcastQRRotated(loc.WorkspaceID, db.QRScopeQueueJoin, loc.ID, loc.Slug, nextTok.ScreenID, nextTok.Token, "consumed")
			}
		} else {
			if st == "" {
				writeError(w, http.StatusForbidden, "missing static queue token")
				return
			}
			if loc.StaticAccessToken != "" && st != loc.StaticAccessToken {
				writeError(w, http.StatusGone, "static queue qr revoked or invalid")
				return
			}
		}
	} else if st != "" && loc.StaticAccessToken != "" && st != loc.StaticAccessToken {
		writeError(w, http.StatusGone, "static queue qr revoked or invalid")
		return
	}
	svcID := strings.TrimSpace(req.ServiceID)
	if svcID == "" {
		services, _ := s.repo.ListQueueServices(r.Context(), loc.ID)
		for _, sv := range services {
			if sv.Active {
				svcID = sv.ID
				break
			}
		}
	}
	if svcID == "" {
		writeError(w, http.StatusBadRequest, "no active service available")
		return
	}
	if norm, ok := normalizeSupportedLocale(req.Locale); ok {
		req.Locale = norm
	} else {
		req.Locale = detectPublicLocale(r, loc.DefaultLocale)
	}
	issued, err := s.repo.IssueQueueTicket(r.Context(), db.IssueQueueTicketInput{
		LocationID:   loc.ID,
		ServiceID:    svcID,
		CustomerName: req.CustomerName,
		CustomerNote: req.CustomerNote,
		Locale:       req.Locale,
		Manual:       false,
	})
	if err != nil {
		switch {
		case errors.Is(err, db.ErrNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, db.ErrQueueClosed), errors.Is(err, db.ErrQueueFull), errors.Is(err, db.ErrQueueServiceInactive):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.broadcastQueueChanged(loc.WorkspaceID, loc.ID, "ticket_issued", &issued.Ticket)
	s.dispatchNotifications(loc.WorkspaceID, "queue", map[string]any{
		"event":       "ticket_issued",
		"location_id": loc.ID,
		"ticket_code": issued.Ticket.TicketCode,
		"service":     issued.Service.Name,
	})
	writeJSON(w, http.StatusCreated, issued)
}

func (s *Server) handlePublicQueueTicketStatus(w http.ResponseWriter, r *http.Request) {
	status, err := s.repo.GetQueueTicketStatusByToken(r.Context(), r.PathValue("token"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ticket not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handlePublicCancelQueueTicket(w http.ResponseWriter, r *http.Request) {
	if !s.queueLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	tkt, err := s.repo.CancelQueueTicketByToken(r.Context(), r.PathValue("token"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ticket not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQueueChanged(tkt.WorkspaceID, tkt.LocationID, "ticket_cancelled", tkt)
	writeJSON(w, http.StatusOK, tkt)
}
