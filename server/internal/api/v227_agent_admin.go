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
	Name               string   `json:"name"`
	Description        string   `json:"description"`
	RequireSignature   bool     `json:"require_signature"`
	Scopes             []string `json:"scopes"`
	AutonomyMode       string   `json:"autonomy_mode"`
	AllowedGroupIDs    []string `json:"allowed_group_ids"`
	AllowedTagExpr     string   `json:"allowed_tag_expr"`
	MaxAffectedDevices int      `json:"max_affected_devices"`
	RateLimitRPM       int      `json:"rate_limit_rpm"`
	DailyMutationQuota int      `json:"daily_mutation_quota"`
	ExpiresAt          string   `json:"expires_at"`
}

func validateAgentPolicyPayload(req *agentPolicyPayload) error {
	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	req.AutonomyMode = strings.TrimSpace(req.AutonomyMode)
	req.AllowedTagExpr = strings.TrimSpace(req.AllowedTagExpr)
	req.ExpiresAt = strings.TrimSpace(req.ExpiresAt)
	if req.Name == "" {
		return fmt.Errorf("agent name is required")
	}
	if req.AutonomyMode == "" {
		req.AutonomyMode = "approval_required"
	}
	if _, ok := validAutonomyModes[req.AutonomyMode]; !ok {
		return fmt.Errorf("invalid autonomy_mode %q (expected read_only, approval_required, or autonomous_guarded)", req.AutonomyMode)
	}
	if len(req.Scopes) == 0 {
		req.Scopes = []string{"palinsesto:read", "palinsesto:simulate"}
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
			"mcp_url":            base + "/api/v1/mcp",
			"a2a_url":            base + "/api/v1/a2a",
			"agent_card_url":     base + "/.well-known/agent-card.json",
			"oauth_metadata_url": base + "/.well-known/oauth-protected-resource",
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

	hexPart, err := randomHexToken(24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "token generation failed")
		return
	}
	rawToken := agentTokenPrefix + hexPart
	agent := &db.AgentIdentity{
		ID:                 "agt-" + uuid.NewString()[:8],
		WorkspaceID:        claims.WorkspaceID,
		Name:               req.Name,
		Description:        req.Description,
		TokenPrefix:        rawToken[:12],
		TokenHash:          sha256HexString(rawToken),
		RequireSignature:   req.RequireSignature,
		Scopes:             req.Scopes,
		AutonomyMode:       req.AutonomyMode,
		AllowedGroupIDs:    req.AllowedGroupIDs,
		AllowedTagExpr:     req.AllowedTagExpr,
		MaxAffectedDevices: req.MaxAffectedDevices,
		RateLimitRPM:       req.RateLimitRPM,
		DailyMutationQuota: req.DailyMutationQuota,
		ExpiresAt:          req.ExpiresAt,
		CreatedBy:          claims.UserID,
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

	existing.Name = req.Name
	existing.Description = req.Description
	existing.RequireSignature = req.RequireSignature
	existing.Scopes = req.Scopes
	existing.AutonomyMode = req.AutonomyMode
	existing.AllowedGroupIDs = req.AllowedGroupIDs
	existing.AllowedTagExpr = req.AllowedTagExpr
	existing.MaxAffectedDevices = req.MaxAffectedDevices
	existing.RateLimitRPM = req.RateLimitRPM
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
