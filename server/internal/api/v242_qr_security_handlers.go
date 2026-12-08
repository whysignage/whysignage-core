package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV242QRSecurityRoutes(mux *http.ServeMux) {
	// Public single-use per-screen QR token lifecycle & live rotation SSE
	mux.HandleFunc("GET /api/v1/public/qr-token/{scope}/{slug}", s.handlePublicIssueScreenQRToken)
	mux.HandleFunc("POST /api/v1/public/qr-token/claim", s.handlePublicClaimQRToken)
	mux.HandleFunc("GET /api/v1/public/qr-security/stream/{scope}/{slug}", s.handlePublicQRSecurityStream)

	// Staff static QR revocation / short-code rotation endpoints
	mux.HandleFunc("POST /api/v1/qr/campaigns/{id}/rotate-code", s.requireAnyPermission(s.handleRotateQRCampaignCode, rbac.PermQRManage, rbac.PermQROperate, rbac.PermTemplatesWrite))
	mux.HandleFunc("POST /api/v1/menu/venues/{id}/rotate-static-token", s.requireAnyPermission(s.handleRotateMenuStaticToken, rbac.PermMenuManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/queue/locations/{id}/rotate-static-token", s.requireAnyPermission(s.handleRotateQueueStaticToken, rbac.PermQueueManage, rbac.PermWorkspaceManage))
}

func qrSecurityTopic(scope, resourceSlug string) string {
	return db.NormalizeQRScope(scope) + ":" + strings.ToLower(strings.TrimSpace(resourceSlug))
}

func (s *Server) broadcastQRRotated(workspaceID, scope, resourceID, resourceSlug, screenID, nextToken, reason string) {
	normScope := db.NormalizeQRScope(scope)
	payload := map[string]any{
		"screen_id":     strings.TrimSpace(screenID),
		"scope":         normScope,
		"resource_id":   resourceID,
		"resource_slug": resourceSlug,
		"next_token":    nextToken,
		"reason":        reason,
		"rotated_at":    time.Now().UTC().Format(time.RFC3339Nano),
	}
	if s.qrSecuritySSE != nil {
		raw, _ := json.Marshal(payload)
		s.qrSecuritySSE.Publish(qrSecurityTopic(normScope, resourceSlug), string(raw))
	}
	if s.hub != nil && workspaceID != "" {
		s.hub.BroadcastWorkspace(workspaceID, "qr_rotated", payload)
	}
}

func (s *Server) writeQRTokenError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, db.ErrQRTokenAlreadyUsed):
		writeError(w, http.StatusConflict, "qr token already used")
	case errors.Is(err, db.ErrQRTokenExpired):
		writeError(w, http.StatusGone, "qr token expired")
	case errors.Is(err, db.ErrQRTokenInvalid):
		writeError(w, http.StatusForbidden, "invalid or missing qr token")
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

type qrScopeResource struct {
	Scope         string
	WorkspaceID   string
	ResourceID    string
	ResourceSlug  string
	QRMode        string
	OneTimeActive bool
	QRTTLSec      int
	SessionTTLSec int
	StaticToken   string
}

func (s *Server) resolveQRScopeResource(ctx context.Context, rawScope, slug string) (*qrScopeResource, error) {
	scope := db.NormalizeQRScope(rawScope)
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, db.ErrNotFound
	}
	switch scope {
	case db.QRScopeMenuOrder:
		v, err := s.repo.GetMenuVenueBySlug(ctx, slug)
		if err != nil {
			return nil, err
		}
		return &qrScopeResource{
			Scope:         scope,
			WorkspaceID:   v.WorkspaceID,
			ResourceID:    v.ID,
			ResourceSlug:  v.Slug,
			QRMode:        v.OrderQRMode,
			OneTimeActive: v.OrderQRMode == db.QRModeOneTimeDisplay,
			QRTTLSec:      v.OrderQRTTLSec,
			SessionTTLSec: v.OrderSessionTTLSec,
			StaticToken:   v.StaticAccessToken,
		}, nil
	case db.QRScopeQueueJoin:
		loc, err := s.repo.GetQueueLocationBySlug(ctx, slug)
		if err != nil {
			return nil, err
		}
		return &qrScopeResource{
			Scope:         scope,
			WorkspaceID:   loc.WorkspaceID,
			ResourceID:    loc.ID,
			ResourceSlug:  loc.Slug,
			QRMode:        loc.QRSecurityMode,
			OneTimeActive: loc.RequireQRToken && loc.QRSecurityMode == db.QRModeOneTimeDisplay,
			QRTTLSec:      loc.QRRotationSec,
			SessionTTLSec: 900,
			StaticToken:   loc.StaticAccessToken,
		}, nil
	case db.QRScopeQRHub:
		c, err := s.repo.GetQRCampaignByCode(ctx, slug)
		if err != nil {
			return nil, err
		}
		return &qrScopeResource{
			Scope:         scope,
			WorkspaceID:   c.WorkspaceID,
			ResourceID:    c.ID,
			ResourceSlug:  c.ShortCode,
			QRMode:        c.QRMode,
			OneTimeActive: c.QRMode == db.QRModeOneTimeDisplay,
			QRTTLSec:      c.OneTimeTTLSec,
			SessionTTLSec: 900,
		}, nil
	case db.QRScopeRoomBook:
		rm, err := s.repo.GetOpsMeetingRoomBySlug(ctx, slug)
		if err != nil {
			return nil, err
		}
		if rm == nil {
			return nil, db.ErrNotFound
		}
		return &qrScopeResource{
			Scope:         scope,
			WorkspaceID:   rm.WorkspaceID,
			ResourceID:    rm.ID,
			ResourceSlug:  rm.Slug,
			QRMode:        rm.QRMode,
			OneTimeActive: rm.QRInstantBook && rm.QRMode == db.QRModeOneTimeDisplay,
			QRTTLSec:      180,
			SessionTTLSec: 300,
		}, nil
	case db.QRScopeLocalizerSwitch:
		sl, err := s.repo.GetAdvLocalizerSlideBySlug(ctx, slug)
		if err != nil {
			return nil, err
		}
		return &qrScopeResource{
			Scope:         scope,
			WorkspaceID:   sl.WorkspaceID,
			ResourceID:    sl.ID,
			ResourceSlug:  sl.Slug,
			QRMode:        sl.QRMode,
			OneTimeActive: sl.QRSwitcherEnabled && sl.QRMode == db.QRModeOneTimeDisplay,
			QRTTLSec:      180,
			SessionTTLSec: 300,
		}, nil
	default:
		return nil, fmt.Errorf("unsupported qr scope %q", rawScope)
	}
}

func (s *Server) handlePublicIssueScreenQRToken(w http.ResponseWriter, r *http.Request) {
	resInfo, err := s.resolveQRScopeResource(r.Context(), r.PathValue("scope"), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr resource not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	screenID := db.NormalizeQRScreenID(r.URL.Query().Get("screen_id"))
	tableCode := ""
	if resInfo.Scope == db.QRScopeMenuOrder {
		tableCode = db.NormalizeMenuTableCode(r.URL.Query().Get("table"))
	}
	locale := ""
	if norm, ok := normalizeSupportedLocale(r.URL.Query().Get("locale")); ok {
		locale = norm
	}
	forceNew := r.URL.Query().Get("refresh") == "1"

	if !resInfo.OneTimeActive {
		writeJSON(w, http.StatusOK, map[string]any{
			"scope":     resInfo.Scope,
			"slug":      resInfo.ResourceSlug,
			"screen_id": screenID,
			"qr_mode":   resInfo.QRMode,
			"token":     "",
		})
		return
	}

	tok, err := s.repo.IssueOrGetScreenQRToken(
		r.Context(),
		resInfo.Scope,
		resInfo.WorkspaceID,
		resInfo.ResourceID,
		resInfo.ResourceSlug,
		screenID,
		tableCode,
		locale,
		resInfo.QRTTLSec,
		forceNew,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scope":      tok.Scope,
		"slug":       tok.ResourceSlug,
		"screen_id":  tok.ScreenID,
		"qr_mode":    resInfo.QRMode,
		"token":      tok.Token,
		"expires_at": tok.ExpiresAt,
	})
}

func (s *Server) handlePublicClaimQRToken(w http.ResponseWriter, r *http.Request) {
	if s.qrLimiter != nil && !s.qrLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	var req struct {
		Scope   string `json:"scope"`
		Slug    string `json:"slug"`
		QRToken string `json:"qr_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	resInfo, err := s.resolveQRScopeResource(r.Context(), req.Scope, req.Slug)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr resource not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !resInfo.OneTimeActive {
		writeError(w, http.StatusBadRequest, "resource is not using one-time display qr tokens")
		return
	}
	claimed, nextTok, err := s.repo.ClaimScreenQRToken(
		r.Context(),
		resInfo.Scope,
		resInfo.ResourceID,
		req.QRToken,
		resInfo.SessionTTLSec,
		resInfo.QRTTLSec,
	)
	if err != nil {
		s.writeQRTokenError(w, err)
		return
	}
	nextStr := ""
	if nextTok != nil {
		nextStr = nextTok.Token
	}
	s.broadcastQRRotated(resInfo.WorkspaceID, resInfo.Scope, resInfo.ResourceID, resInfo.ResourceSlug, claimed.ScreenID, nextStr, "claimed")
	writeJSON(w, http.StatusOK, map[string]any{
		"scope":            claimed.Scope,
		"slug":             claimed.ResourceSlug,
		"screen_id":        claimed.ScreenID,
		"claim_token":      claimed.ClaimToken,
		"claim_expires_at": claimed.ClaimExpiresAt,
		"table_code":       claimed.TableCode,
		"locale":           claimed.Locale,
	})
}

func (s *Server) handlePublicQRSecurityStream(w http.ResponseWriter, r *http.Request) {
	if s.qrSecuritySSE == nil {
		writeError(w, http.StatusServiceUnavailable, "sse broker unavailable")
		return
	}
	resInfo, err := s.resolveQRScopeResource(r.Context(), r.PathValue("scope"), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr resource not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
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

	ch, unsub := s.qrSecuritySSE.Subscribe(qrSecurityTopic(resInfo.Scope, resInfo.ResourceSlug))
	defer unsub()

	_, _ = fmt.Fprint(w, "event: connected\ndata: {\"ok\":true}\n\n")
	flusher.Flush()

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case payload := <-ch:
			_, _ = fmt.Fprintf(w, "event: qr_rotated\ndata: %s\n\n", payload)
			flusher.Flush()
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handleRotateQRCampaignCode(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	old, err := s.repo.GetQRCampaign(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr campaign not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if old.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	updated, err := s.repo.RotateQRCampaignShortCode(r.Context(), claims.WorkspaceID, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "QR_CAMPAIGN_CODE_ROTATED",
		TargetType:  "qr_campaign",
		TargetID:    updated.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"old_code":%q,"new_code":%q,"revoked_version":%d}`, old.ShortCode, updated.ShortCode, updated.RevokedVersion),
	})
	s.broadcastQRRotated(claims.WorkspaceID, db.QRScopeQRHub, updated.ID, old.ShortCode, "", updated.ShortCode, "static_code_revoked")
	s.broadcastQRRotated(claims.WorkspaceID, db.QRScopeQRHub, updated.ID, updated.ShortCode, "", "", "static_code_rotated")
	s.broadcastQRChanged(claims.WorkspaceID, updated.ID, "code_rotated", updated.TotalScans)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleRotateMenuStaticToken(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetMenuVenue(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "menu venue not found")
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
	updated, err := s.repo.RotateMenuStaticToken(r.Context(), claims.WorkspaceID, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "MENU_STATIC_QR_ROTATED",
		TargetType:  "menu_venue",
		TargetID:    updated.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"slug":%q}`, updated.Slug),
	})
	s.broadcastQRRotated(claims.WorkspaceID, db.QRScopeMenuOrder, updated.ID, updated.Slug, "", "", "static_token_rotated")
	s.broadcastMenuChanged(claims.WorkspaceID, updated.ID, "venue_updated", nil)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleRotateQueueStaticToken(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	if _, err := s.repo.GetQueueLocation(r.Context(), claims.WorkspaceID, id); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, err := s.repo.RotateQueueStaticToken(r.Context(), claims.WorkspaceID, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "QUEUE_STATIC_QR_ROTATED",
		TargetType:  "queue_location",
		TargetID:    updated.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"slug":%q}`, updated.Slug),
	})
	s.broadcastQRRotated(claims.WorkspaceID, db.QRScopeQueueJoin, updated.ID, updated.Slug, "", "", "static_token_rotated")
	s.broadcastQueueChanged(claims.WorkspaceID, updated.ID, "location_updated", nil)
	writeJSON(w, http.StatusOK, updated)
}
