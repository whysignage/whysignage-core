package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV237AIRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/ai/catalog", s.requireAnyPermission(s.handleAICatalog, rbac.PermAIUse, rbac.PermAIManage, rbac.PermMediaRead))
	mux.HandleFunc("GET /api/v1/ai/providers", s.requireAnyPermission(s.handleListAIProviders, rbac.PermAIUse, rbac.PermAIManage, rbac.PermMediaRead))
	mux.HandleFunc("POST /api/v1/ai/providers", s.requireAnyPermission(s.handleCreateAIProvider, rbac.PermAIManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("PUT /api/v1/ai/providers/{id}", s.requireAnyPermission(s.handleUpdateAIProvider, rbac.PermAIManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("DELETE /api/v1/ai/providers/{id}", s.requireAnyPermission(s.handleDeleteAIProvider, rbac.PermAIManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/ai/providers/{id}/test", s.requireAnyPermission(s.handleTestAIProvider, rbac.PermAIManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/ai/providers/{id}/oauth/start", s.requireAnyPermission(s.handleStartAIOAuth, rbac.PermAIManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("GET /api/v1/ai/oauth/callback", s.handleAIOAuthCallback)

	mux.HandleFunc("POST /api/v1/ai/generate", s.requireAnyPermission(s.handleAIGenerate, rbac.PermAIUse, rbac.PermMediaWrite))
	mux.HandleFunc("GET /api/v1/ai/generations", s.requireAnyPermission(s.handleListAIGenerations, rbac.PermAIUse, rbac.PermMediaRead))
	mux.HandleFunc("GET /api/v1/ai/generations/{id}/image", s.requireAnyPermission(s.handleGetAIGenerationImage, rbac.PermAIUse, rbac.PermMediaRead))
	mux.HandleFunc("POST /api/v1/ai/generations/{id}/save-media", s.requireAnyPermission(s.handleSaveAIGenerationToMedia, rbac.PermAIUse, rbac.PermMediaWrite))
	mux.HandleFunc("POST /api/v1/ai/generations/{id}/add-to-playlist", s.requireAnyPermission(s.handleAddAIGenerationToPlaylist, rbac.PermPlaylistsWrite, rbac.PermAIUse))
	mux.HandleFunc("DELETE /api/v1/ai/generations/{id}", s.requireAnyPermission(s.handleDeleteAIGeneration, rbac.PermAIUse, rbac.PermMediaWrite))
}

func (s *Server) broadcastAIChanged(workspaceID, event, id string) {
	s.hub.BroadcastWorkspace(workspaceID, "ai_updated", map[string]any{
		"event": event,
		"id":    id,
	})
}

func (s *Server) handleAICatalog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, BuildAICatalog())
}

func (s *Server) enrichAIUsageCounters(ctx context.Context, list []db.AIProviderConnection) {
	now := time.Now().UTC()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
	for i := range list {
		list[i].UsedToday, _ = s.repo.CountAIGenerationsSince(ctx, list[i].ID, dayStart)
		list[i].UsedMonth, _ = s.repo.CountAIGenerationsSince(ctx, list[i].ID, monthStart)
	}
}

func (s *Server) handleListAIProviders(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListAIProviderConnections(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.enrichAIUsageCounters(r.Context(), list)
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateAIProvider(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Name               string `json:"name"`
		ProviderType       string `json:"provider_type"`
		AuthMode           string `json:"auth_mode"`
		APIKey             string `json:"api_key"`
		OAuthClientID      string `json:"oauth_client_id"`
		OAuthClientSecret  string `json:"oauth_client_secret"`
		OAuthAuthURL       string `json:"oauth_auth_url"`
		OAuthTokenURL      string `json:"oauth_token_url"`
		OAuthScope         string `json:"oauth_scope"`
		ServiceAccountJSON string `json:"service_account_json"`
		ProjectID          string `json:"project_id"`
		Region             string `json:"region"`
		EndpointURL        string `json:"endpoint_url"`
		DefaultModel       string `json:"default_model"`
		OrgID              string `json:"org_id"`
		DailyLimit         int    `json:"daily_limit"`
		MonthlyLimit       int    `json:"monthly_limit"`
		Enabled            *bool  `json:"enabled"`
		IsDefault          bool   `json:"is_default"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "provider connection name is required")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	id := uuid.NewString()
	conn := &db.AIProviderConnection{
		ID:                    id,
		WorkspaceID:           claims.WorkspaceID,
		Name:                  strings.TrimSpace(req.Name),
		ProviderType:          req.ProviderType,
		AuthMode:              req.AuthMode,
		APIKeyEnc:             s.sealAISecret(claims.WorkspaceID, id, req.APIKey),
		OAuthClientID:         strings.TrimSpace(req.OAuthClientID),
		OAuthClientSecretEnc:  s.sealAISecret(claims.WorkspaceID, id, req.OAuthClientSecret),
		OAuthAuthURL:          strings.TrimSpace(req.OAuthAuthURL),
		OAuthTokenURL:         strings.TrimSpace(req.OAuthTokenURL),
		OAuthScope:            strings.TrimSpace(req.OAuthScope),
		ServiceAccountJSONEnc: s.sealAISecret(claims.WorkspaceID, id, req.ServiceAccountJSON),
		ProjectID:             strings.TrimSpace(req.ProjectID),
		Region:                strings.TrimSpace(req.Region),
		EndpointURL:           strings.TrimSpace(req.EndpointURL),
		DefaultModel:          strings.TrimSpace(req.DefaultModel),
		OrgID:                 strings.TrimSpace(req.OrgID),
		DailyLimit:            req.DailyLimit,
		MonthlyLimit:          req.MonthlyLimit,
		Enabled:               enabled,
		IsDefault:             req.IsDefault,
	}
	if conn.DefaultModel == "" {
		for _, p := range BuildAICatalog().Providers {
			if p.ID == req.ProviderType {
				conn.DefaultModel = p.DefaultModel
				break
			}
		}
	}
	if err := s.repo.CreateAIProviderConnection(r.Context(), conn); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastAIChanged(claims.WorkspaceID, "provider_created", conn.ID)
	writeJSON(w, http.StatusCreated, conn)
}

func (s *Server) handleUpdateAIProvider(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetAIProviderConnection(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ai provider connection not found")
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
		Name               *string `json:"name"`
		ProviderType       *string `json:"provider_type"`
		AuthMode           *string `json:"auth_mode"`
		APIKey             *string `json:"api_key"`
		OAuthClientID      *string `json:"oauth_client_id"`
		OAuthClientSecret  *string `json:"oauth_client_secret"`
		OAuthAuthURL       *string `json:"oauth_auth_url"`
		OAuthTokenURL      *string `json:"oauth_token_url"`
		OAuthScope         *string `json:"oauth_scope"`
		ServiceAccountJSON *string `json:"service_account_json"`
		ProjectID          *string `json:"project_id"`
		Region             *string `json:"region"`
		EndpointURL        *string `json:"endpoint_url"`
		DefaultModel       *string `json:"default_model"`
		OrgID              *string `json:"org_id"`
		DailyLimit         *int    `json:"daily_limit"`
		MonthlyLimit       *int    `json:"monthly_limit"`
		Enabled            *bool   `json:"enabled"`
		IsDefault          *bool   `json:"is_default"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.ProviderType != nil {
		existing.ProviderType = *req.ProviderType
	}
	if req.AuthMode != nil {
		existing.AuthMode = *req.AuthMode
	}
	if req.APIKey != nil && strings.TrimSpace(*req.APIKey) != "" && *req.APIKey != "••••••••" {
		existing.APIKeyEnc = s.sealAISecret(claims.WorkspaceID, existing.ID, *req.APIKey)
	}
	if req.OAuthClientID != nil {
		existing.OAuthClientID = strings.TrimSpace(*req.OAuthClientID)
	}
	if req.OAuthClientSecret != nil && strings.TrimSpace(*req.OAuthClientSecret) != "" && *req.OAuthClientSecret != "••••••••" {
		existing.OAuthClientSecretEnc = s.sealAISecret(claims.WorkspaceID, existing.ID, *req.OAuthClientSecret)
	}
	if req.OAuthAuthURL != nil {
		existing.OAuthAuthURL = strings.TrimSpace(*req.OAuthAuthURL)
	}
	if req.OAuthTokenURL != nil {
		existing.OAuthTokenURL = strings.TrimSpace(*req.OAuthTokenURL)
	}
	if req.OAuthScope != nil {
		existing.OAuthScope = strings.TrimSpace(*req.OAuthScope)
	}
	if req.ServiceAccountJSON != nil && strings.TrimSpace(*req.ServiceAccountJSON) != "" && *req.ServiceAccountJSON != "••••••••" {
		existing.ServiceAccountJSONEnc = s.sealAISecret(claims.WorkspaceID, existing.ID, *req.ServiceAccountJSON)
	}
	if req.ProjectID != nil {
		existing.ProjectID = strings.TrimSpace(*req.ProjectID)
	}
	if req.Region != nil {
		existing.Region = strings.TrimSpace(*req.Region)
	}
	if req.EndpointURL != nil {
		existing.EndpointURL = strings.TrimSpace(*req.EndpointURL)
	}
	if req.DefaultModel != nil {
		existing.DefaultModel = strings.TrimSpace(*req.DefaultModel)
	}
	if req.OrgID != nil {
		existing.OrgID = strings.TrimSpace(*req.OrgID)
	}
	if req.DailyLimit != nil {
		existing.DailyLimit = *req.DailyLimit
	}
	if req.MonthlyLimit != nil {
		existing.MonthlyLimit = *req.MonthlyLimit
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if req.IsDefault != nil {
		existing.IsDefault = *req.IsDefault
	}
	if err := s.repo.UpdateAIProviderConnection(r.Context(), existing); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastAIChanged(claims.WorkspaceID, "provider_updated", existing.ID)
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteAIProvider(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteAIProviderConnection(r.Context(), r.PathValue("id"), claims.WorkspaceID); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ai provider connection not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastAIChanged(claims.WorkspaceID, "provider_deleted", r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleTestAIProvider(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	conn, err := s.repo.GetAIProviderConnection(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ai provider connection not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if conn.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if conn.EndpointURL != "" {
		if err := netguard.ValidateURL(conn.EndpointURL, netguard.AllowPrivateURLs()); err != nil {
			_ = s.repo.UpdateAIProviderTestStatus(r.Context(), conn.ID, conn.WorkspaceID, err.Error())
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	apiKey, bearer, err := s.resolveBearerOrAPIKey(r.Context(), conn)
	if err != nil {
		_ = s.repo.UpdateAIProviderTestStatus(r.Context(), conn.ID, conn.WorkspaceID, err.Error())
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if conn.AuthMode == "api_key" && apiKey == "" && bearer == "" && conn.ProviderType != "local_openai" {
		errMsg := "API key is missing"
		_ = s.repo.UpdateAIProviderTestStatus(r.Context(), conn.ID, conn.WorkspaceID, errMsg)
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	_ = s.repo.UpdateAIProviderTestStatus(r.Context(), conn.ID, conn.WorkspaceID, "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "provider_type": conn.ProviderType, "auth_mode": conn.AuthMode})
}

func (s *Server) handleStartAIOAuth(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	conn, err := s.repo.GetAIProviderConnection(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ai provider connection not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if conn.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if strings.TrimSpace(conn.OAuthClientID) == "" {
		writeError(w, http.StatusBadRequest, "oauth_client_id must be configured on the connection before starting OAuth")
		return
	}
	authURL, _, scope := resolveOAuthEndpoints(conn)
	if authURL == "" {
		writeError(w, http.StatusBadRequest, "oauth authorization URL is not supported for this provider")
		return
	}
	verifier, challenge, err := generatePKCEPair()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	stBuf := make([]byte, 24)
	_, _ = rand.Read(stBuf)
	state := hex.EncodeToString(stBuf)

	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	redirectURI := scheme + "://" + r.Host + "/api/v1/ai/oauth/callback"

	if err := s.repo.SaveAIOAuthState(r.Context(), &db.AIOAuthState{
		State:        state,
		WorkspaceID:  claims.WorkspaceID,
		ConnectionID: conn.ID,
		CodeVerifier: verifier,
		RedirectURI:  redirectURI,
		CreatedBy:    claims.UserID,
		ExpiresAt:    time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339),
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	u, err := url.Parse(authURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid oauth_auth_url")
		return
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", conn.OAuthClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	if scope != "" {
		q.Set("scope", scope)
	}
	if conn.ProviderType == "google_vertex" {
		q.Set("access_type", "offline")
		q.Set("prompt", "consent")
	}
	u.RawQuery = q.Encode()
	writeJSON(w, http.StatusOK, map[string]string{
		"authorize_url": u.String(),
		"redirect_uri":  redirectURI,
		"state":         state,
	})
}

func (s *Server) handleAIOAuthCallback(w http.ResponseWriter, r *http.Request) {
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	oauthErr := strings.TrimSpace(r.URL.Query().Get("error"))
	if state == "" {
		writeError(w, http.StatusBadRequest, "missing state")
		return
	}
	st, err := s.repo.ConsumeAIOAuthState(r.Context(), state)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid or expired oauth state")
		return
	}
	if oauthErr != "" {
		_ = s.repo.UpdateAIProviderTestStatus(r.Context(), st.ConnectionID, st.WorkspaceID, oauthErr)
		writeError(w, http.StatusBadRequest, "oauth authorization denied: "+oauthErr)
		return
	}
	conn, err := s.repo.GetAIProviderConnection(r.Context(), st.ConnectionID)
	if err != nil {
		writeError(w, http.StatusNotFound, "connection not found")
		return
	}
	access, refresh, expiresAt, exErr := s.exchangeOAuthCode(r.Context(), conn, code, st.CodeVerifier, st.RedirectURI)
	if exErr != nil {
		_ = s.repo.UpdateAIProviderTestStatus(r.Context(), conn.ID, conn.WorkspaceID, exErr.Error())
		writeError(w, http.StatusBadGateway, exErr.Error())
		return
	}
	if err := s.repo.UpdateAIProviderOAuthTokens(
		r.Context(),
		conn.ID,
		conn.WorkspaceID,
		s.sealAISecret(conn.WorkspaceID, conn.ID, access),
		s.sealAISecret(conn.WorkspaceID, conn.ID, refresh),
		expiresAt,
	); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastAIChanged(conn.WorkspaceID, "oauth_connected", conn.ID)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(fmt.Sprintf(`<!doctype html><html><body style="font-family:system-ui;background:#0a0c10;color:#f3f4f6;padding:32px;text-align:center"><h2>Account collegato / Connected</h2><p>%s</p><script>try{if(window.opener){window.opener.postMessage({type:'whysignage:ai_oauth_done',connection_id:%s,ok:true},window.location.origin);}setTimeout(()=>window.close(),900);}catch(_){}</script></body></html>`,
		html.EscapeString(conn.Name), safeJSONForScript(conn.ID))))
}

func (s *Server) createMediaAssetFromAIGeneration(ctx context.Context, g *db.AIGeneration, wsID, actorID string) (*db.MediaAsset, error) {
	ext := "png"
	if strings.Contains(strings.ToLower(g.OutputMimeType), "jpeg") {
		ext = "jpg"
	} else if strings.Contains(strings.ToLower(g.OutputMimeType), "svg") {
		ext = "svg"
	} else if strings.Contains(strings.ToLower(g.OutputMimeType), "webp") {
		ext = "webp"
	}
	ratioTag := "aspect:" + strings.ReplaceAll(g.AspectRatio, ":", "x")
	tags := []string{"ai-generated", ratioTag, "provider:" + g.ProviderType}
	if g.StylePreset != "" {
		tags = append(tags, "style:"+g.StylePreset)
	}
	shortID := g.ID
	if len(shortID) > 8 {
		shortID = shortID[:8]
	}
	asset := &db.MediaAsset{
		WorkspaceID: wsID,
		Filename:    fmt.Sprintf("ai-%s-%s.%s", strings.ReplaceAll(g.AspectRatio, ":", "x"), shortID, ext),
		MimeType:    g.OutputMimeType,
		SizeBytes:   g.OutputBytes,
		DurationMs:  10000,
		SHA256Hash:  g.OutputSHA256,
		Tags:        tags,
	}
	if err := s.repo.CreateMediaAsset(ctx, asset); err != nil {
		return nil, err
	}
	_ = s.repo.ClearPurgedMediaHash(ctx, wsID, g.OutputSHA256)
	_ = s.repo.AttachAIGenerationMedia(ctx, g.ID, wsID, asset.ID)
	g.OutputMediaID = asset.ID
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: wsID,
		ActorID:     actorID,
		Action:      "MEDIA_UPLOADED",
		TargetType:  "media_asset",
		TargetID:    asset.ID,
		DetailsJSON: fmt.Sprintf(`{"source":"ai_studio","generation_id":%q,"filename":%q}`, g.ID, asset.Filename),
	})
	s.notifySmartPlaylistDevices(ctx, wsID)
	return asset, nil
}

func decodeBase64SourceImage(raw string) ([]byte, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, "", nil
	}
	declaredMime := ""
	b64Part := trimmed
	if strings.HasPrefix(trimmed, "data:") {
		idx := strings.Index(trimmed, ",")
		if idx < 0 {
			return nil, "", fmt.Errorf("invalid source data URL")
		}
		hdr := trimmed[:idx]
		if semi := strings.Index(hdr, ";"); semi > 5 {
			declaredMime = hdr[5:semi]
		}
		b64Part = trimmed[idx+1:]
	}
	decoded, err := base64.StdEncoding.DecodeString(b64Part)
	if err != nil {
		return nil, "", err
	}
	if len(decoded) > (16 << 20) {
		return nil, "", fmt.Errorf("source image exceeds 16 MiB limit")
	}
	canonicalMime, magicErr := ValidateRasterOrSVGImageBytes(decoded, declaredMime)
	if magicErr != nil {
		return nil, "", magicErr
	}
	if canonicalMime == "image/svg+xml" {
		return nil, "", fmt.Errorf("raster image required for AI source_image_base64")
	}
	return decoded, canonicalMime, nil
}

func (s *Server) handleAIGenerate(w http.ResponseWriter, r *http.Request) {
	if s.aiLimiter != nil && !s.aiLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		ConnectionID      string  `json:"connection_id"`
		Model             string  `json:"model"`
		Prompt            string  `json:"prompt"`
		NegativePrompt    string  `json:"negative_prompt"`
		StylePreset       string  `json:"style_preset"`
		AspectRatio       string  `json:"aspect_ratio"`
		TargetWidth       int     `json:"target_width"`
		TargetHeight      int     `json:"target_height"`
		FitExactCanvas    *bool   `json:"fit_exact_canvas"`
		Strength          float64 `json:"strength"`
		SourceMediaID     string  `json:"source_media_id"`
		SourceImageBase64 string  `json:"source_image_base64"`
		SaveToMedia       *bool   `json:"save_to_media"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeError(w, http.StatusBadRequest, "prompt is required")
		return
	}

	var conn *db.AIProviderConnection
	if strings.TrimSpace(req.ConnectionID) != "" {
		c, err := s.repo.GetAIProviderConnection(r.Context(), req.ConnectionID)
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "ai connection not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		conn = c
	} else {
		list, err := s.repo.ListAIProviderConnections(r.Context(), claims.WorkspaceID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for i := range list {
			if list[i].Enabled {
				conn = &list[i]
				break
			}
		}
		if conn == nil {
			writeError(w, http.StatusBadRequest, "no enabled AI provider connection configured in this workspace")
			return
		}
	}
	if conn.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if !conn.Enabled {
		writeError(w, http.StatusBadRequest, "selected AI provider connection is disabled")
		return
	}

	now := time.Now().UTC()
	if conn.DailyLimit > 0 {
		dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
		if usedToday, _ := s.repo.CountAIGenerationsSince(r.Context(), conn.ID, dayStart); usedToday >= conn.DailyLimit {
			writeError(w, http.StatusTooManyRequests, "daily generation quota reached for this provider connection")
			return
		}
	}
	if conn.MonthlyLimit > 0 {
		monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
		if usedMonth, _ := s.repo.CountAIGenerationsSince(r.Context(), conn.ID, monthStart); usedMonth >= conn.MonthlyLimit {
			writeError(w, http.StatusTooManyRequests, "monthly generation quota reached for this provider connection")
			return
		}
	}

	aspect, defW, defH := resolveAspectDimensions(req.AspectRatio)
	targetW, targetH := defW, defH
	if req.TargetWidth >= 256 && req.TargetWidth <= 4096 && req.TargetHeight >= 256 && req.TargetHeight <= 4096 {
		targetW, targetH = req.TargetWidth, req.TargetHeight
	}
	fitExact := true
	if req.FitExactCanvas != nil {
		fitExact = *req.FitExactCanvas
	}
	saveToMedia := true
	if req.SaveToMedia != nil {
		saveToMedia = *req.SaveToMedia
	}
	strength := req.Strength
	if strength <= 0 || strength > 1 {
		strength = 0.65
	}

	var sourceBytes []byte
	sourceMime := ""
	mode := "text2img"
	if strings.TrimSpace(req.SourceMediaID) != "" {
		srcAsset, mErr := s.repo.GetMediaAsset(r.Context(), req.SourceMediaID)
		if errors.Is(mErr, db.ErrNotFound) || srcAsset.WorkspaceID != claims.WorkspaceID {
			writeError(w, http.StatusNotFound, "source media asset not found")
			return
		}
		if mErr != nil {
			writeError(w, http.StatusInternalServerError, mErr.Error())
			return
		}
		rc, _, oErr := s.cas.Open(r.Context(), srcAsset.SHA256Hash)
		if oErr != nil {
			writeError(w, http.StatusNotFound, "source media blob missing from CAS")
			return
		}
		sourceBytes, _ = io.ReadAll(io.LimitReader(rc, 16<<20))
		_ = rc.Close()
		sourceMime = srcAsset.MimeType
		mode = "img2img"
	} else if strings.TrimSpace(req.SourceImageBase64) != "" {
		dec, mt, dErr := decodeBase64SourceImage(req.SourceImageBase64)
		if dErr != nil {
			writeError(w, http.StatusBadRequest, dErr.Error())
			return
		}
		sourceBytes = dec
		sourceMime = mt
		if len(sourceBytes) > 0 {
			mode = "img2img"
		}
	}

	effectivePrompt := strings.TrimSpace(req.Prompt)
	if suffix := resolveStyleSuffix(req.StylePreset); suffix != "" {
		effectivePrompt += ", " + suffix
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = conn.DefaultModel
	}

	rawImg, outMime, pErr := s.invokeAIImageProvider(
		r.Context(), conn, model, effectivePrompt, req.NegativePrompt, aspect, targetW, targetH, strength, sourceBytes, sourceMime,
	)
	if pErr != nil {
		_ = s.repo.CreateAIGeneration(r.Context(), &db.AIGeneration{
			WorkspaceID:    claims.WorkspaceID,
			ConnectionID:   conn.ID,
			ProviderType:   conn.ProviderType,
			Model:          model,
			Mode:           mode,
			Prompt:         strings.TrimSpace(req.Prompt),
			NegativePrompt: strings.TrimSpace(req.NegativePrompt),
			StylePreset:    req.StylePreset,
			AspectRatio:    aspect,
			TargetWidth:    targetW,
			TargetHeight:   targetH,
			FitExactCanvas: fitExact,
			Strength:       strength,
			SourceMediaID:  strings.TrimSpace(req.SourceMediaID),
			Status:         "failed",
			ErrorMessage:   pErr.Error(),
			CreatedBy:      claims.UserID,
		})
		writeError(w, http.StatusBadGateway, pErr.Error())
		return
	}

	if fitExact {
		if fitted, fMime, fw, fh, fErr := fitImageToCanvas(rawImg, outMime, targetW, targetH); fErr == nil {
			rawImg = fitted
			outMime = fMime
			targetW = fw
			targetH = fh
		}
	}

	canonicalOutMime, magicErr := ValidateRasterOrSVGImageBytes(rawImg, "")
	if magicErr != nil {
		writeError(w, http.StatusBadGateway, "upstream AI provider returned invalid image bytes: "+magicErr.Error())
		return
	}
	outMime = canonicalOutMime

	usedBytes, _ := s.repo.GetWorkspaceStorageBytes(r.Context(), claims.WorkspaceID)
	if qErr := s.checkWorkspaceQuota(r.Context(), claims.WorkspaceID, "max_file_bytes", int64(len(rawImg))); qErr != nil {
		writeError(w, http.StatusPaymentRequired, qErr.Error())
		return
	}
	if qErr := s.checkWorkspaceQuota(r.Context(), claims.WorkspaceID, "storage_bytes", usedBytes+int64(len(rawImg))); qErr != nil {
		writeError(w, http.StatusPaymentRequired, qErr.Error())
		return
	}
	blobMeta, casErr := s.cas.Put(r.Context(), bytes.NewReader(rawImg))
	if casErr != nil {
		writeError(w, http.StatusInternalServerError, casErr.Error())
		return
	}

	gen := &db.AIGeneration{
		WorkspaceID:    claims.WorkspaceID,
		ConnectionID:   conn.ID,
		ProviderType:   conn.ProviderType,
		Model:          model,
		Mode:           mode,
		Prompt:         strings.TrimSpace(req.Prompt),
		NegativePrompt: strings.TrimSpace(req.NegativePrompt),
		StylePreset:    req.StylePreset,
		AspectRatio:    aspect,
		TargetWidth:    targetW,
		TargetHeight:   targetH,
		FitExactCanvas: fitExact,
		Strength:       strength,
		SourceMediaID:  strings.TrimSpace(req.SourceMediaID),
		OutputSHA256:   blobMeta.SHA256,
		OutputMimeType: outMime,
		OutputBytes:    blobMeta.SizeBytes,
		Status:         "completed",
		CreatedBy:      claims.UserID,
	}
	if err := s.repo.CreateAIGeneration(r.Context(), gen); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var savedAsset *db.MediaAsset
	if saveToMedia {
		savedAsset, _ = s.createMediaAssetFromAIGeneration(r.Context(), gen, claims.WorkspaceID, claims.UserID)
	}
	s.broadcastAIChanged(claims.WorkspaceID, "image_generated", gen.ID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"generation":  gen,
		"media_asset": savedAsset,
	})
}

func (s *Server) handleListAIGenerations(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	limit := 60
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	items, err := s.repo.ListAIGenerations(r.Context(), claims.WorkspaceID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleGetAIGenerationImage(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	gen, err := s.repo.GetAIGeneration(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ai generation not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if gen.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if gen.OutputSHA256 == "" {
		writeError(w, http.StatusNotFound, "no image stored for this generation")
		return
	}
	rc, _, oErr := s.cas.Open(r.Context(), gen.OutputSHA256)
	if oErr != nil {
		writeError(w, http.StatusNotFound, "blob missing from CAS")
		return
	}
	defer rc.Close()
	mt := gen.OutputMimeType
	if mt == "" {
		mt = "image/png"
	}
	w.Header().Set("Content-Type", mt)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = io.Copy(w, rc)
}

func (s *Server) handleSaveAIGenerationToMedia(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	gen, err := s.repo.GetAIGeneration(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ai generation not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if gen.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if gen.OutputMediaID != "" {
		if existing, mErr := s.repo.GetMediaAsset(r.Context(), gen.OutputMediaID); mErr == nil {
			writeJSON(w, http.StatusOK, existing)
			return
		}
	}
	asset, cErr := s.createMediaAssetFromAIGeneration(r.Context(), gen, claims.WorkspaceID, claims.UserID)
	if cErr != nil {
		writeError(w, http.StatusInternalServerError, cErr.Error())
		return
	}
	s.broadcastAIChanged(claims.WorkspaceID, "media_saved", gen.ID)
	writeJSON(w, http.StatusCreated, asset)
}

func (s *Server) handleAddAIGenerationToPlaylist(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	gen, err := s.repo.GetAIGeneration(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ai generation not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if gen.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		PlaylistID         string `json:"playlist_id"`
		CreatePlaylistName string `json:"create_playlist_name"`
		DurationMs         int64  `json:"duration_ms"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	dur := req.DurationMs
	if dur <= 0 {
		dur = 10000
	}

	var asset *db.MediaAsset
	if gen.OutputMediaID != "" {
		asset, _ = s.repo.GetMediaAsset(r.Context(), gen.OutputMediaID)
	}
	if asset == nil {
		var cErr error
		asset, cErr = s.createMediaAssetFromAIGeneration(r.Context(), gen, claims.WorkspaceID, claims.UserID)
		if cErr != nil {
			writeError(w, http.StatusInternalServerError, cErr.Error())
			return
		}
	}

	var playlist *db.Playlist
	if strings.TrimSpace(req.PlaylistID) != "" {
		p, pErr := s.repo.GetPlaylist(r.Context(), req.PlaylistID)
		if errors.Is(pErr, db.ErrNotFound) || p.WorkspaceID != claims.WorkspaceID {
			writeError(w, http.StatusNotFound, "playlist not found")
			return
		}
		if pErr != nil {
			writeError(w, http.StatusInternalServerError, pErr.Error())
			return
		}
		playlist = p
	} else {
		pName := strings.TrimSpace(req.CreatePlaylistName)
		if pName == "" {
			pName = fmt.Sprintf("AI Creative · %s", gen.AspectRatio)
		}
		playlist = &db.Playlist{
			WorkspaceID: claims.WorkspaceID,
			Name:        pName,
			Items:       []protocol.PlaylistItemSpec{},
		}
	}

	playlist.Items = append(playlist.Items, protocol.PlaylistItemSpec{
		ID:         uuid.NewString(),
		MediaID:    asset.ID,
		Type:       "image",
		DurationMs: dur,
		Order:      len(playlist.Items) + 1,
	})
	if err := s.repo.SavePlaylist(r.Context(), playlist); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifySmartPlaylistDevices(r.Context(), claims.WorkspaceID)
	s.broadcastAIChanged(claims.WorkspaceID, "added_to_playlist", playlist.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"playlist":    playlist,
		"media_asset": asset,
	})
}

func (s *Server) handleDeleteAIGeneration(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteAIGeneration(r.Context(), r.PathValue("id"), claims.WorkspaceID); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ai generation not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastAIChanged(claims.WorkspaceID, "generation_deleted", r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
