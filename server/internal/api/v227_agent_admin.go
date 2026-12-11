package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/whysignage/whysignage-core/pkg/tagexpr"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/workers"
)

type agentPolicyPayload struct {
	Name                string   `json:"name"`
	Description         string   `json:"description"`
	RequireSignature    bool     `json:"require_signature"`
	Scopes              []string `json:"scopes"`
	AllowedScopes       []string `json:"allowed_scopes"`
	AutonomyMode        string   `json:"autonomy_mode"`
	PublishMode         string   `json:"publish_mode"`
	AllowedGroupIDs     []string `json:"allowed_group_ids"`
	AllowedTagExpr      string   `json:"allowed_tag_expr"`
	AllowedDeviceTags   []string `json:"allowed_device_tags"`
	AllowedPlugins      []string `json:"allowed_plugins"`
	AllowedTemplateIDs  []string `json:"allowed_template_ids"`
	MaxAffectedDevices  int      `json:"max_affected_devices"`
	RateLimitRPM        int      `json:"rate_limit_rpm"`
	MaxMutationsPerHour int      `json:"max_mutations_per_hour"`
	DailyMutationQuota        int      `json:"daily_mutation_quota"`
	OAuthClientID             string   `json:"oauth_client_id"`
	OAuthRedirectURIs         []string `json:"oauth_redirect_uris"`
	GenerateOAuthClientSecret bool     `json:"generate_oauth_client_secret"`
	ExpiresAt                 string   `json:"expires_at"`
}

func validateAgentPolicyPayload(req *agentPolicyPayload) error {
	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	req.AutonomyMode = strings.TrimSpace(req.AutonomyMode)
	req.PublishMode = strings.TrimSpace(req.PublishMode)
	req.AllowedTagExpr = strings.TrimSpace(req.AllowedTagExpr)
	req.OAuthClientID = strings.TrimSpace(req.OAuthClientID)
	req.ExpiresAt = strings.TrimSpace(req.ExpiresAt)
	if len(req.Scopes) == 0 && len(req.AllowedScopes) > 0 {
		req.Scopes = req.AllowedScopes
	}
	if req.Name == "" {
		return fmt.Errorf("agent name is required")
	}
	if req.PublishMode == "" {
		req.PublishMode = "draft_only"
	}
	if req.PublishMode != "draft_only" && req.PublishMode != "auto_publish" {
		return fmt.Errorf("invalid publish_mode %q (expected draft_only or auto_publish)", req.PublishMode)
	}
	if req.AutonomyMode == "" {
		if req.PublishMode == "auto_publish" {
			req.AutonomyMode = "autonomous_guarded"
		} else {
			req.AutonomyMode = "approval_required"
		}
	}
	if _, ok := validAutonomyModes[req.AutonomyMode]; !ok {
		return fmt.Errorf("invalid autonomy_mode %q (expected read_only, approval_required, or autonomous_guarded)", req.AutonomyMode)
	}
	if len(req.Scopes) == 0 {
		req.Scopes = []string{"read:devices", "read:capabilities", "palinsesto:read", "palinsesto:simulate"}
	}
	cleanScopes := make([]string, 0, len(req.Scopes))
	seen := make(map[string]struct{}, len(req.Scopes))
	for _, sc := range req.Scopes {
		sc = strings.TrimSpace(sc)
		if sc == "" {
			continue
		}
		if _, ok := validAgentScopes[sc]; !ok {
			return fmt.Errorf("unsupported scope %q", sc)
		}
		if _, dup := seen[sc]; !dup {
			seen[sc] = struct{}{}
			cleanScopes = append(cleanScopes, sc)
		}
	}
	req.Scopes = cleanScopes
	if err := tagexpr.Validate(req.AllowedTagExpr); err != nil {
		return fmt.Errorf("invalid allowed_tag_expr: %w", err)
	}
	if req.MaxAffectedDevices < 0 {
		return fmt.Errorf("max_affected_devices cannot be negative")
	}
	if req.RateLimitRPM <= 0 {
		req.RateLimitRPM = 60
	}
	if req.MaxMutationsPerHour <= 0 {
		req.MaxMutationsPerHour = 15
	}
	if req.DailyMutationQuota <= 0 {
		req.DailyMutationQuota = 100
	}
	if req.ExpiresAt != "" {
		if _, err := time.Parse(time.RFC3339, req.ExpiresAt); err != nil {
			return fmt.Errorf("expires_at must be RFC3339 timestamp")
		}
	}
	if req.AllowedGroupIDs == nil {
		req.AllowedGroupIDs = []string{}
	}
	if req.AllowedDeviceTags == nil {
		req.AllowedDeviceTags = []string{}
	}
	if req.AllowedPlugins == nil {
		req.AllowedPlugins = []string{}
	}
	if req.AllowedTemplateIDs == nil {
		req.AllowedTemplateIDs = []string{}
	}
	cleanRedirectURIs := make([]string, 0, len(req.OAuthRedirectURIs))
	seenRedirect := make(map[string]struct{}, len(req.OAuthRedirectURIs))
	for _, ru := range req.OAuthRedirectURIs {
		ru = strings.TrimSpace(ru)
		if ru == "" {
			continue
		}
		if err := validateOAuthRedirectURIFormat(ru); err != nil {
			return fmt.Errorf("invalid oauth_redirect_uri %q: %w", ru, err)
		}
		if _, dup := seenRedirect[ru]; !dup {
			seenRedirect[ru] = struct{}{}
			cleanRedirectURIs = append(cleanRedirectURIs, ru)
		}
	}
	req.OAuthRedirectURIs = cleanRedirectURIs
	return nil
}

func (s *Server) handleListAgents(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	agents, err := s.repo.ListAgentIdentities(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ws, _ := s.repo.GetWorkspaceByID(r.Context(), claims.WorkspaceID)
	frozen := ws != nil && ws.AgentsFrozen
	base := s.publicBaseURL(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"agents":        agents,
		"agents_frozen": frozen,
		"endpoints": map[string]string{
			"mcp_url":                  base + "/api/v1/mcp",
			"a2a_url":                  base + "/api/v1/a2a",
			"agent_card_url":           base + "/.well-known/agent.json",
			"oauth_metadata_url":       base + "/.well-known/oauth-protected-resource",
			"oauth_auth_server_url":    base + "/.well-known/oauth-authorization-server",
			"openapi_url":              base + "/api/v1/openapi.json",
		},
	})
}

func (s *Server) handleCreateAgent(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req agentPolicyPayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := validateAgentPolicyPayload(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(req.AllowedDeviceTags) > 1 || len(req.AllowedPlugins) > 0 || req.PublishMode == "auto_publish" {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "ai-agents:oauth_blast_radius_granular") {
			return
		}
	}

	hexPart, err := randomHexToken(24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "token generation failed")
		return
	}
	rawToken := agentTokenPrefix + hexPart
	agent := &db.AgentIdentity{
		ID:                  "agt-" + uuid.NewString()[:8],
		WorkspaceID:         claims.WorkspaceID,
		Name:                req.Name,
		Description:         req.Description,
		TokenPrefix:         rawToken[:12],
		TokenHash:           sha256HexString(rawToken),
		RequireSignature:    req.RequireSignature,
		Scopes:              req.Scopes,
		AutonomyMode:        req.AutonomyMode,
		PublishMode:         req.PublishMode,
		Status:              "active",
		AllowedGroupIDs:     req.AllowedGroupIDs,
		AllowedTagExpr:      req.AllowedTagExpr,
		AllowedDeviceTags:   req.AllowedDeviceTags,
		AllowedPlugins:      req.AllowedPlugins,
		AllowedTemplateIDs:  req.AllowedTemplateIDs,
		MaxAffectedDevices:  req.MaxAffectedDevices,
		RateLimitRPM:        req.RateLimitRPM,
		MaxMutationsPerHour: req.MaxMutationsPerHour,
		DailyMutationQuota:  req.DailyMutationQuota,
		DelegatingUserID:    claims.UserID,
		OAuthClientID:       req.OAuthClientID,
		OAuthRedirectURIs:   req.OAuthRedirectURIs,
		ExpiresAt:           req.ExpiresAt,
		CreatedBy:           claims.UserID,
	}

	var plainOAuthSecret string
	if req.GenerateOAuthClientSecret {
		secHex, sErr := randomHexToken(24)
		if sErr != nil {
			writeError(w, http.StatusInternalServerError, "oauth client secret generation failed")
			return
		}
		plainOAuthSecret = "wsacs_" + secHex
		agent.OAuthClientSecretHash = sha256HexString(plainOAuthSecret)
		agent.HasOAuthClientSecret = true
	}

	var plainSecret string
	if req.RequireSignature {
		plainSecret, err = randomHexToken(32)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "signing secret generation failed")
			return
		}
		enc, encErr := workers.EncryptVaultSecret(s.jwtSecret, claims.WorkspaceID, agent.ID, plainSecret)
		if encErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to seal signing secret")
			return
		}
		agent.SigningSecretEnc = enc
		agent.HasSigningSecret = true
	}

	if err := s.repo.CreateAgentIdentity(r.Context(), agent); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "AGENT_IDENTITY_CREATED",
		TargetType:  "agent_identity",
		TargetID:    agent.ID,
		DetailsJSON: fmt.Sprintf(`{"name":%q,"autonomy_mode":%q,"require_signature":%v}`, agent.Name, agent.AutonomyMode, agent.RequireSignature),
	})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "agents_updated", agent)

	resp := map[string]any{
		"agent": agent,
		"token": rawToken,
	}
	if plainSecret != "" {
		resp["signing_secret"] = plainSecret
	}
	if plainOAuthSecret != "" {
		resp["oauth_client_secret"] = plainOAuthSecret
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleUpdateAgent(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetAgentIdentity(r.Context(), id)
	if err != nil || existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "agent identity not found")
		return
	}
	var req agentPolicyPayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := validateAgentPolicyPayload(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var rotatedSecret string
	if req.RequireSignature && !existing.HasSigningSecret {
		plainSecret, gErr := randomHexToken(32)
		if gErr != nil {
			writeError(w, http.StatusInternalServerError, "signing secret generation failed")
			return
		}
		enc, eErr := workers.EncryptVaultSecret(s.jwtSecret, claims.WorkspaceID, existing.ID, plainSecret)
		if eErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to seal signing secret")
			return
		}
		if err := s.repo.RotateAgentCredentials(r.Context(), claims.WorkspaceID, existing.ID, existing.TokenPrefix, existing.TokenHash, enc); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		existing.HasSigningSecret = true
		rotatedSecret = plainSecret
	}

	var newOAuthSecret string
	if req.GenerateOAuthClientSecret {
		secHex, sErr := randomHexToken(24)
		if sErr != nil {
			writeError(w, http.StatusInternalServerError, "oauth client secret generation failed")
			return
		}
		newOAuthSecret = "wsacs_" + secHex
		newHash := sha256HexString(newOAuthSecret)
		if err := s.repo.UpdateAgentOAuthClientSecretHash(r.Context(), claims.WorkspaceID, existing.ID, newHash); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		existing.OAuthClientSecretHash = newHash
		existing.HasOAuthClientSecret = true
	}

	existing.Name = req.Name
	existing.Description = req.Description
	existing.RequireSignature = req.RequireSignature
	existing.Scopes = req.Scopes
	existing.AutonomyMode = req.AutonomyMode
	existing.PublishMode = req.PublishMode
	existing.AllowedGroupIDs = req.AllowedGroupIDs
	existing.AllowedTagExpr = req.AllowedTagExpr
	existing.AllowedDeviceTags = req.AllowedDeviceTags
	existing.AllowedPlugins = req.AllowedPlugins
	existing.AllowedTemplateIDs = req.AllowedTemplateIDs
	existing.OAuthRedirectURIs = req.OAuthRedirectURIs
	existing.MaxAffectedDevices = req.MaxAffectedDevices
	existing.RateLimitRPM = req.RateLimitRPM
	existing.MaxMutationsPerHour = req.MaxMutationsPerHour
	existing.DailyMutationQuota = req.DailyMutationQuota
	existing.ExpiresAt = req.ExpiresAt

	if err := s.repo.UpdateAgentIdentityPolicy(r.Context(), existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "AGENT_POLICY_UPDATED",
		TargetType:  "agent_identity",
		TargetID:    existing.ID,
		DetailsJSON: fmt.Sprintf(`{"name":%q,"autonomy_mode":%q,"max_affected_devices":%d}`, existing.Name, existing.AutonomyMode, existing.MaxAffectedDevices),
	})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "agents_updated", existing)

	resp := map[string]any{"agent": existing}
	if rotatedSecret != "" {
		resp["signing_secret"] = rotatedSecret
	}
	if newOAuthSecret != "" {
		resp["oauth_client_secret"] = newOAuthSecret
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRotateAgentToken(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetAgentIdentity(r.Context(), id)
	if err != nil || existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "agent identity not found")
		return
	}
	hexPart, err := randomHexToken(24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "token generation failed")
		return
	}
	rawToken := agentTokenPrefix + hexPart
	sigEnc := existing.SigningSecretEnc
	var plainSecret string
	if existing.RequireSignature || existing.HasSigningSecret {
		plainSecret, err = randomHexToken(32)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "signing secret generation failed")
			return
		}
		sigEnc, err = workers.EncryptVaultSecret(s.jwtSecret, claims.WorkspaceID, existing.ID, plainSecret)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to seal signing secret")
			return
		}
	}
	if err := s.repo.RotateAgentCredentials(r.Context(), claims.WorkspaceID, existing.ID, rawToken[:12], sha256HexString(rawToken), sigEnc); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var rotatedOAuthSecret string
	if existing.HasOAuthClientSecret {
		secHex, sErr := randomHexToken(24)
		if sErr != nil {
			writeError(w, http.StatusInternalServerError, "oauth client secret generation failed")
			return
		}
		rotatedOAuthSecret = "wsacs_" + secHex
		if err := s.repo.UpdateAgentOAuthClientSecretHash(r.Context(), claims.WorkspaceID, existing.ID, sha256HexString(rotatedOAuthSecret)); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	updated, _ := s.repo.GetAgentIdentity(r.Context(), existing.ID)
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "AGENT_CREDENTIALS_ROTATED",
		TargetType:  "agent_identity",
		TargetID:    existing.ID,
	})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "agents_updated", updated)
	resp := map[string]any{"agent": updated, "token": rawToken}
	if plainSecret != "" {
		resp["signing_secret"] = plainSecret
	}
	if rotatedOAuthSecret != "" {
		resp["oauth_client_secret"] = rotatedOAuthSecret
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRevokeAgent(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetAgentIdentity(r.Context(), id)
	if err != nil || existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "agent identity not found")
		return
	}
	if err := s.repo.RevokeAgentIdentity(r.Context(), claims.WorkspaceID, id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, _ := s.repo.GetAgentIdentity(r.Context(), id)
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "AGENT_IDENTITY_REVOKED",
		TargetType:  "agent_identity",
		TargetID:    id,
	})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "agents_updated", updated)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteAgent(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetAgentIdentity(r.Context(), id)
	if err != nil || existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "agent identity not found")
		return
	}
	if err := s.repo.DeleteAgentIdentity(r.Context(), claims.WorkspaceID, id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "AGENT_IDENTITY_DELETED",
		TargetType:  "agent_identity",
		TargetID:    id,
	})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "agents_updated", map[string]string{"deleted_id": id})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleFreezeWorkspaceAgents(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Frozen    bool `json:"frozen"`
		RevokeAll bool `json:"revoke_all"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := s.repo.SetWorkspaceAgentsFrozen(r.Context(), claims.WorkspaceID, req.Frozen); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.Frozen && req.RevokeAll {
		if err := s.repo.RevokeAllWorkspaceAgents(r.Context(), claims.WorkspaceID); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Severity:    "warning",
		Action:      "WORKSPACE_AGENTS_FREEZE_TOGGLED",
		TargetType:  "workspace",
		TargetID:    claims.WorkspaceID,
		DetailsJSON: fmt.Sprintf(`{"frozen":%v,"revoke_all":%v}`, req.Frozen, req.RevokeAll),
	})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "agents_updated", map[string]any{"agents_frozen": req.Frozen})
	writeJSON(w, http.StatusOK, map[string]any{
		"agents_frozen": req.Frozen,
		"revoked_all":   req.Frozen && req.RevokeAll,
	})
}

func (s *Server) handleListAgentChangeSets(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.repo.ListAgentChangeSets(r.Context(), claims.WorkspaceID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleRollbackAgentChangeSet(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	cs, err := s.rollbackAgentChangeSet(r.Context(), claims.WorkspaceID, id, claims.UserID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cs)
}

func (s *Server) handleListAgentActionLogs(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.repo.ListAgentActionLogs(r.Context(), claims.WorkspaceID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}
