package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

const (
	agentOAuthCodePrefix  = "wscode_"
	agentOAuthCodeTTL     = 5 * time.Minute
	agentOAuthAccessTTL   = 15 * time.Minute
	agentOAuthRefreshTTL  = 7 * 24 * time.Hour
	minPKCEChallengeLen   = 43
	minPKCEVerifierLen    = 43
	maxPKCEVerifierLen    = 128
)

var allSupportedAgentScopes = []string{
	"read:devices",
	"read:capabilities",
	"read:schedules",
	"read:plugins",
	"read:analytics",
	"draft:playlists",
	"draft:media",
	"draft:slides",
	"draft:plugins",
	"palinsesto:read",
	"palinsesto:simulate",
	"palinsesto:stage",
	"palinsesto:write",
	"palinsesto:publish",
	"palinsesto:rollback",
}

func computePKCES256Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *Server) handleOAuthAuthorizationServerMetadata(w http.ResponseWriter, r *http.Request) {
	base := s.publicBaseURL(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                base,
		"authorization_endpoint":                base + "/api/v1/oauth/authorize",
		"token_endpoint":                        base + "/api/v1/oauth/token",
		"revocation_endpoint":                   base + "/api/v1/oauth/revoke",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none", "client_secret_post"},
		"scopes_supported":                      allSupportedAgentScopes,
		"mcp_protocol_version":                  mcpProtocolVersion,
	})
}

func (s *Server) handleOAuthAuthorizeGet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	respType := strings.TrimSpace(q.Get("response_type"))
	clientID := strings.TrimSpace(q.Get("client_id"))
	redirectURI := strings.TrimSpace(q.Get("redirect_uri"))
	challenge := strings.TrimSpace(q.Get("code_challenge"))
	method := strings.TrimSpace(q.Get("code_challenge_method"))
	if respType != "code" || clientID == "" || redirectURI == "" || len(challenge) < minPKCEChallengeLen || method != "S256" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":             "invalid_request",
			"error_description": "OAuth 2.1 requires response_type=code, client_id, redirect_uri, and PKCE S256 code_challenge",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":                "consent_required",
		"client_id":             clientID,
		"redirect_uri":          redirectURI,
		"scope":                 strings.TrimSpace(q.Get("scope")),
		"state":                 strings.TrimSpace(q.Get("state")),
		"code_challenge_method": "S256",
		"approve_endpoint":      "/api/v1/oauth/authorize",
	})
}

func (s *Server) handleOAuthAuthorizePost(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "ai-agents:cli_and_openapi") {
		return
	}
	var req struct {
		ResponseType        string   `json:"response_type"`
		ClientID            string   `json:"client_id"`
		AgentID             string   `json:"agent_id"`
		RedirectURI         string   `json:"redirect_uri"`
		Scope               string   `json:"scope"`
		Scopes              []string `json:"scopes"`
		State               string   `json:"state"`
		CodeChallenge       string   `json:"code_challenge"`
		CodeChallengeMethod string   `json:"code_challenge_method"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request", "error_description": "invalid json"})
		return
	}
	if req.ResponseType == "" {
		req.ResponseType = "code"
	}
	if req.ResponseType != "code" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unsupported_response_type", "error_description": "only response_type=code is supported in OAuth 2.1"})
		return
	}
	if strings.TrimSpace(req.CodeChallengeMethod) != "S256" || len(strings.TrimSpace(req.CodeChallenge)) < minPKCEChallengeLen {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request", "error_description": "OAuth 2.1 requires PKCE with code_challenge_method=S256"})
		return
	}
	clientID := strings.TrimSpace(req.ClientID)
	if clientID == "" {
		clientID = strings.TrimSpace(req.AgentID)
	}
	redirectURI := strings.TrimSpace(req.RedirectURI)
	if clientID == "" || redirectURI == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request", "error_description": "client_id and redirect_uri are required"})
		return
	}

	agent, err := s.repo.GetAgentIdentityByOAuthClient(r.Context(), claims.WorkspaceID, clientID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unauthorized_client", "error_description": "unknown agent oauth client"})
		return
	}
	if strings.TrimSpace(agent.RevokedAt) != "" || agent.Status == "revoked" || agent.Status == "quarantined" {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "access_denied", "error_description": "agent identity is revoked or quarantined"})
		return
	}

	requestedScopes := req.Scopes
	if len(requestedScopes) == 0 && strings.TrimSpace(req.Scope) != "" {
		requestedScopes = strings.Fields(req.Scope)
	}
	if len(requestedScopes) == 0 {
		requestedScopes = append([]string(nil), agent.Scopes...)
	} else {
		for _, sc := range requestedScopes {
			if !hasAgentScope(agent, sc) {
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"error":             "invalid_scope",
					"error_description": fmt.Sprintf("requested scope %q exceeds agent policy", sc),
				})
				return
			}
		}
	}

	hexPart, err := randomHexToken(24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "code generation failed")
		return
	}
	rawCode := agentOAuthCodePrefix + hexPart
	codeRec := &db.AgentOAuthCode{
		CodeHash:            sha256HexString(rawCode),
		WorkspaceID:         claims.WorkspaceID,
		AgentID:             agent.ID,
		DelegatingUserID:    claims.UserID,
		ClientID:            clientID,
		RedirectURI:         redirectURI,
		CodeChallenge:       strings.TrimSpace(req.CodeChallenge),
		CodeChallengeMethod: "S256",
		Scopes:              requestedScopes,
		ExpiresAt:           time.Now().UTC().Add(agentOAuthCodeTTL).Format(time.RFC3339),
	}
	if err := s.repo.CreateAgentOAuthCode(r.Context(), codeRec); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "AGENT_OAUTH_CODE_ISSUED",
		TargetType:  "agent_identity",
		TargetID:    agent.ID,
		DetailsJSON: fmt.Sprintf(`{"agent_id":%q,"delegating_user_id":%q,"client_id":%q,"scopes":%q}`, agent.ID, claims.UserID, clientID, strings.Join(requestedScopes, " ")),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"code":         rawCode,
		"state":        req.State,
		"redirect_uri": redirectURI,
		"expires_in":   int(agentOAuthCodeTTL.Seconds()),
		"scope":        strings.Join(requestedScopes, " "),
	})
}

func (s *Server) parseOAuthTokenParams(r *http.Request) map[string]string {
	out := map[string]string{}
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.Contains(ct, "application/x-www-form-urlencoded") {
		_ = r.ParseForm()
		for k, vals := range r.Form {
			if len(vals) > 0 {
				out[k] = strings.TrimSpace(vals[0])
			}
		}
		return out
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
		for k, v := range body {
			if str, ok := v.(string); ok {
				out[k] = strings.TrimSpace(str)
			}
		}
	}
	return out
}

func (s *Server) handleOAuthToken(w http.ResponseWriter, r *http.Request) {
	params := s.parseOAuthTokenParams(r)
	grantType := params["grant_type"]
	now := time.Now().UTC()

	switch grantType {
	case "authorization_code":
		rawCode := params["code"]
		clientID := params["client_id"]
		redirectURI := params["redirect_uri"]
		codeVerifier := params["code_verifier"]
		if rawCode == "" || clientID == "" || redirectURI == "" || len(codeVerifier) < minPKCEVerifierLen || len(codeVerifier) > maxPKCEVerifierLen {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":             "invalid_request",
				"error_description": "code, client_id, redirect_uri, and valid PKCE code_verifier (43-128 chars) are required",
			})
			return
		}
		codeHash := sha256HexString(rawCode)
		codeRec, err := s.repo.GetAgentOAuthCode(r.Context(), codeHash)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "invalid authorization code"})
			return
		}
		if codeRec.ConsumedAt != "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "authorization code already consumed"})
			return
		}
		if exp, pErr := time.Parse(time.RFC3339, codeRec.ExpiresAt); pErr != nil || now.After(exp) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "authorization code expired"})
			return
		}
		if codeRec.ClientID != clientID || codeRec.RedirectURI != redirectURI {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "client_id or redirect_uri mismatch"})
			return
		}
		computedChallenge := computePKCES256Challenge(codeVerifier)
		if !hmac.Equal([]byte(computedChallenge), []byte(codeRec.CodeChallenge)) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "PKCE S256 verification failed"})
			return
		}
		agent, agErr := s.repo.GetAgentIdentity(r.Context(), codeRec.AgentID)
		if agErr != nil || strings.TrimSpace(agent.RevokedAt) != "" || agent.Status == "revoked" || agent.Status == "quarantined" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "agent is revoked or quarantined"})
			return
		}
		consumed, cErr := s.repo.ConsumeAgentOAuthCode(r.Context(), codeHash)
		if cErr != nil || !consumed {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "authorization code already used"})
			return
		}
		s.issueOAuthTokenPair(w, r, agent, codeRec.DelegatingUserID, codeRec.Scopes)

	case "refresh_token":
		rawRefresh := params["refresh_token"]
		if rawRefresh == "" || !strings.HasPrefix(rawRefresh, agentOAuthRefreshPrefix) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request", "error_description": "valid refresh_token required"})
			return
		}
		refHash := sha256HexString(rawRefresh)
		tokRec, err := s.repo.GetAgentOAuthTokenByRefreshHash(r.Context(), refHash)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "invalid refresh token"})
			return
		}
		// OAuth 2.1 refresh token rotation replay protection: reuse of an already-rotated token revokes all tokens for the agent.
		if tokRec.RotatedAt != "" {
			_, _ = s.repo.RevokeAllAgentOAuthTokens(r.Context(), tokRec.WorkspaceID, tokRec.AgentID)
			_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
				WorkspaceID: tokRec.WorkspaceID,
				ActorID:     "agent:" + tokRec.AgentID,
				Action:      "AGENT_OAUTH_REFRESH_REPLAY_DETECTED",
				TargetType:  "agent_identity",
				TargetID:    tokRec.AgentID,
				Severity:    "critical",
				DetailsJSON: fmt.Sprintf(`{"agent_id":%q,"token_id":%q}`, tokRec.AgentID, tokRec.ID),
			})
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":             "invalid_grant",
				"error_description": "refresh token replay detected; all active agent OAuth tokens revoked",
			})
			return
		}
		if tokRec.RevokedAt != "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "refresh token revoked"})
			return
		}
		if exp, pErr := time.Parse(time.RFC3339, tokRec.RefreshExpiresAt); pErr != nil || now.After(exp) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "refresh token expired"})
			return
		}
		agent, agErr := s.repo.GetAgentIdentity(r.Context(), tokRec.AgentID)
		if agErr != nil || strings.TrimSpace(agent.RevokedAt) != "" || agent.Status == "revoked" || agent.Status == "quarantined" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "agent is revoked or quarantined"})
			return
		}
		rotated, rotErr := s.repo.MarkAgentOAuthTokenRotated(r.Context(), tokRec.ID)
		if rotErr != nil || !rotated {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "refresh token already rotated"})
			return
		}
		// Narrow scopes if requested scope is a subset of original scopes.
		nextScopes := tokRec.Scopes
		if reqScope := strings.TrimSpace(params["scope"]); reqScope != "" {
			narrowed := strings.Fields(reqScope)
			for _, sc := range narrowed {
				if !slices.Contains(tokRec.Scopes, sc) {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_scope", "error_description": "cannot widen scopes on refresh"})
					return
				}
			}
			nextScopes = narrowed
		}
		s.issueOAuthTokenPair(w, r, agent, tokRec.DelegatingUserID, nextScopes)

	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":             "unsupported_grant_type",
			"error_description": "supported grant types: authorization_code, refresh_token",
		})
	}
}

func (s *Server) issueOAuthTokenPair(w http.ResponseWriter, r *http.Request, agent *db.AgentIdentity, delegatingUserID string, scopes []string) {
	accHex, err1 := randomHexToken(24)
	refHex, err2 := randomHexToken(24)
	if err1 != nil || err2 != nil {
		writeError(w, http.StatusInternalServerError, "token generation failed")
		return
	}
	rawAccess := agentOAuthAccessPrefix + accHex
	rawRefresh := agentOAuthRefreshPrefix + refHex
	now := time.Now().UTC()
	tokRec := &db.AgentOAuthToken{
		WorkspaceID:      agent.WorkspaceID,
		AgentID:          agent.ID,
		DelegatingUserID: delegatingUserID,
		AccessTokenHash:  sha256HexString(rawAccess),
		RefreshTokenHash: sha256HexString(rawRefresh),
		Scopes:           scopes,
		AccessExpiresAt:  now.Add(agentOAuthAccessTTL).Format(time.RFC3339),
		RefreshExpiresAt: now.Add(agentOAuthRefreshTTL).Format(time.RFC3339),
	}
	if err := s.repo.CreateAgentOAuthToken(r.Context(), tokRec); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  rawAccess,
		"token_type":    "Bearer",
		"expires_in":    int(agentOAuthAccessTTL.Seconds()),
		"refresh_token": rawRefresh,
		"scope":         strings.Join(scopes, " "),
		"agent_id":      agent.ID,
		"publish_mode":  agent.PublishMode,
	})
}

func (s *Server) handleOAuthRevoke(w http.ResponseWriter, r *http.Request) {
	params := s.parseOAuthTokenParams(r)
	rawTok := params["token"]
	if rawTok != "" {
		_ = s.repo.RevokeAgentOAuthTokenByHash(r.Context(), sha256HexString(rawTok))
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}
