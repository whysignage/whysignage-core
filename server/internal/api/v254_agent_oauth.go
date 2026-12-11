package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

const (
	agentOAuthCodePrefix = "wscode_"
	agentOAuthCodeTTL    = 5 * time.Minute
	agentOAuthAccessTTL  = 15 * time.Minute
	agentOAuthRefreshTTL = 7 * 24 * time.Hour
	minPKCEChallengeLen  = 43
	minPKCEVerifierLen   = 43
	maxPKCEVerifierLen   = 128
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

// intersectAgentScopes computes the live effective scopes (current agent policy ∩ OAuth token scopes)
// so downscoping an agent immediately restricts all already-issued OAuth access and refresh tokens.
func intersectAgentScopes(policyScopes, tokenScopes []string) []string {
	if len(policyScopes) == 0 || len(tokenScopes) == 0 {
		return []string{}
	}
	if slices.Contains(policyScopes, "*") {
		return slices.Clone(tokenScopes)
	}
	if slices.Contains(tokenScopes, "*") {
		return slices.Clone(policyScopes)
	}
	out := make([]string, 0, len(tokenScopes))
	for _, sc := range tokenScopes {
		if slices.Contains(policyScopes, sc) && !slices.Contains(out, sc) {
			out = append(out, sc)
		}
	}
	return out
}

func validateOAuthRedirectURIFormat(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("redirect_uri is required")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return errors.New("redirect_uri must be an absolute URI")
	}
	if u.Fragment != "" {
		return errors.New("redirect_uri must not contain a fragment")
	}
	if u.User != nil {
		return errors.New("redirect_uri must not contain userinfo")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "https" {
		return nil
	}
	if scheme == "http" && isLoopbackHostOnly(u.Host) {
		return nil
	}
	return errors.New("redirect_uri must use https:// or RFC 8252 loopback http://127.0.0.1|localhost|[::1]")
}

func isRegisteredOAuthRedirectURI(agent *db.AgentIdentity, rawURI string) bool {
	if agent == nil {
		return false
	}
	if err := validateOAuthRedirectURIFormat(rawURI); err != nil {
		return false
	}
	reqU, err := url.Parse(strings.TrimSpace(rawURI))
	if err != nil {
		return false
	}
	if len(agent.OAuthRedirectURIs) == 0 {
		// Unregistered clients may ONLY use RFC 8252 native/CLI loopback redirects.
		return strings.EqualFold(reqU.Scheme, "http") && isLoopbackHostOnly(reqU.Host)
	}
	for _, reg := range agent.OAuthRedirectURIs {
		regTrim := strings.TrimSpace(reg)
		if regTrim == strings.TrimSpace(rawURI) {
			return true
		}
		// RFC 8252 §7.3: loopback redirect URI registered without port matches any ephemeral port on the same loopback host & path.
		if regU, rErr := url.Parse(regTrim); rErr == nil &&
			strings.EqualFold(regU.Scheme, "http") &&
			strings.EqualFold(reqU.Scheme, "http") &&
			regU.Port() == "" &&
			isLoopbackHostOnly(regU.Host) &&
			strings.EqualFold(regU.Hostname(), reqU.Hostname()) &&
			regU.Path == reqU.Path &&
			regU.RawQuery == reqU.RawQuery {
			return true
		}
	}
	return false
}

var allowedResourcePaths = map[string]struct{}{
	"":              {},
	"/":             {},
	"/api/v1":       {},
	"/api/v1/mcp":   {},
	"/api/v1/a2a":   {},
	"/api/v1/agent": {},
}

func (s *Server) validateOAuthResourceIndicator(ctx context.Context, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Fragment != "" || u.RawQuery != "" || u.User != nil {
		return "", errors.New("resource must be a valid absolute URI without query, fragment, or userinfo")
	}
	cleanPath := strings.TrimRight(u.Path, "/")
	if _, ok := allowedResourcePaths[cleanPath]; !ok {
		return "", fmt.Errorf("unsupported resource indicator path %q", u.Path)
	}
	if base, ok := s.configuredPublicBaseURL(ctx, ""); ok {
		if baseU, bErr := url.Parse(base); bErr == nil && !strings.EqualFold(u.Host, baseU.Host) {
			return "", fmt.Errorf("resource host %q does not match server host %q", u.Host, baseU.Host)
		}
	}
	host := sanitizePortalHost(u.Host)
	if host == "" {
		return "", errors.New("invalid resource host")
	}
	return strings.ToLower(u.Scheme) + "://" + host + cleanPath, nil
}

func isResourceNarrowingAllowed(parentResource, requestedResource string) bool {
	parentResource = strings.TrimRight(strings.TrimSpace(parentResource), "/")
	requestedResource = strings.TrimRight(strings.TrimSpace(requestedResource), "/")
	if requestedResource == "" || parentResource == "" {
		return true
	}
	if parentResource == requestedResource {
		return true
	}
	pu, err1 := url.Parse(parentResource)
	ru, err2 := url.Parse(requestedResource)
	if err1 != nil || err2 != nil || !strings.EqualFold(pu.Scheme, ru.Scheme) || !strings.EqualFold(pu.Host, ru.Host) {
		return false
	}
	pPath := strings.TrimRight(pu.Path, "/")
	rPath := strings.TrimRight(ru.Path, "/")
	if pPath == "" || pPath == "/api/v1" {
		_, ok := allowedResourcePaths[rPath]
		return ok
	}
	return pPath == rPath
}

func isRequestPathAllowedForResource(boundResource, reqPath string) bool {
	boundResource = strings.TrimRight(strings.TrimSpace(boundResource), "/")
	if boundResource == "" {
		return true
	}
	u, err := url.Parse(boundResource)
	if err != nil {
		return false
	}
	resPath := strings.TrimRight(u.Path, "/")
	switch resPath {
	case "", "/api/v1":
		return true
	case "/api/v1/mcp":
		return reqPath == "/api/v1/mcp"
	case "/api/v1/a2a":
		return reqPath == "/api/v1/a2a"
	case "/api/v1/agent":
		return reqPath == "/api/v1/agent" || strings.HasPrefix(reqPath, "/api/v1/agent/") || strings.HasPrefix(reqPath, "/api/v1/agents/drafts/")
	default:
		return false
	}
}

func verifyOAuthClientSecret(agent *db.AgentIdentity, providedSecret string) bool {
	if agent == nil {
		return false
	}
	providedSecret = strings.TrimSpace(providedSecret)
	if agent.OAuthClientSecretHash == "" {
		// Public PKCE client: reject unexpected client_secret values rather than ignoring them.
		return providedSecret == ""
	}
	if providedSecret == "" {
		return false
	}
	return hmac.Equal([]byte(sha256HexString(providedSecret)), []byte(agent.OAuthClientSecretHash))
}

func (s *Server) handleOAuthAuthorizationServerMetadata(w http.ResponseWriter, r *http.Request) {
	base := s.discoveryBaseURL(r)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                base,
		"authorization_endpoint":                base + "/api/v1/oauth/authorize",
		"token_endpoint":                        base + "/api/v1/oauth/token",
		"revocation_endpoint":                   base + "/api/v1/oauth/revoke",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none", "client_secret_post"},
		"resource_indicators_supported":         true,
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
	resourceParam := strings.TrimSpace(q.Get("resource"))
	if respType != "code" || clientID == "" || redirectURI == "" || len(challenge) < minPKCEChallengeLen || method != "S256" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":             "invalid_request",
			"error_description": "OAuth 2.1 requires response_type=code, client_id, redirect_uri, and PKCE S256 code_challenge",
		})
		return
	}
	agent, err := s.repo.GetAgentIdentityByOAuthClientGlobal(r.Context(), clientID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unauthorized_client", "error_description": "unknown agent oauth client"})
		return
	}
	if !isRegisteredOAuthRedirectURI(agent, redirectURI) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request", "error_description": "redirect_uri is not registered for this agent client"})
		return
	}
	canonResource, resErr := s.validateOAuthResourceIndicator(r.Context(), resourceParam)
	if resErr != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_target", "error_description": resErr.Error()})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"status":                "consent_required",
		"client_id":             clientID,
		"redirect_uri":          redirectURI,
		"scope":                 strings.TrimSpace(q.Get("scope")),
		"resource":              canonResource,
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
		Resource            string   `json:"resource"`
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
	if !isRegisteredOAuthRedirectURI(agent, redirectURI) {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":             "invalid_request",
			"error_description": "redirect_uri is not registered for this agent client",
		})
		return
	}
	canonResource, resErr := s.validateOAuthResourceIndicator(r.Context(), req.Resource)
	if resErr != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":             "invalid_target",
			"error_description": resErr.Error(),
		})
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
		Resource:            canonResource,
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
		DetailsJSON: fmt.Sprintf(`{"agent_id":%q,"delegating_user_id":%q,"client_id":%q,"resource":%q,"scopes":%q}`, agent.ID, claims.UserID, clientID, canonResource, strings.Join(requestedScopes, " ")),
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"code":         rawCode,
		"state":        req.State,
		"redirect_uri": redirectURI,
		"resource":     canonResource,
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
		clientSecret := params["client_secret"]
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
		if !verifyOAuthClientSecret(agent, clientSecret) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_client", "error_description": "client_secret_post authentication failed"})
			return
		}
		effectiveResource := codeRec.Resource
		if reqResRaw := strings.TrimSpace(params["resource"]); reqResRaw != "" {
			canonRes, rErr := s.validateOAuthResourceIndicator(r.Context(), reqResRaw)
			if rErr != nil || (effectiveResource != "" && !isResourceNarrowingAllowed(effectiveResource, canonRes)) {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_target", "error_description": "requested resource does not match authorization grant"})
				return
			}
			effectiveResource = canonRes
		}
		effectiveScopes := intersectAgentScopes(agent.Scopes, codeRec.Scopes)
		if len(effectiveScopes) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_scope", "error_description": "no authorized scopes remain under current agent policy"})
			return
		}
		consumed, cErr := s.repo.ConsumeAgentOAuthCode(r.Context(), codeHash)
		if cErr != nil || !consumed {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "authorization code already used"})
			return
		}
		s.issueOAuthTokenPair(w, r, agent, codeRec.DelegatingUserID, effectiveScopes, effectiveResource)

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
		if cid := strings.TrimSpace(params["client_id"]); cid != "" && cid != agent.ID && cid != agent.OAuthClientID {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_client", "error_description": "client_id mismatch"})
			return
		}
		if !verifyOAuthClientSecret(agent, params["client_secret"]) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_client", "error_description": "client_secret_post authentication failed"})
			return
		}
		nextResource := tokRec.Resource
		if reqResRaw := strings.TrimSpace(params["resource"]); reqResRaw != "" {
			canonRes, rErr := s.validateOAuthResourceIndicator(r.Context(), reqResRaw)
			if rErr != nil || !isResourceNarrowingAllowed(tokRec.Resource, canonRes) {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_target", "error_description": "cannot widen or switch resource indicator on refresh"})
				return
			}
			nextResource = canonRes
		}
		// Intersect original token scopes with CURRENT live agent policy scopes!
		allowedScopes := intersectAgentScopes(agent.Scopes, tokRec.Scopes)
		nextScopes := allowedScopes
		if reqScope := strings.TrimSpace(params["scope"]); reqScope != "" {
			narrowed := strings.Fields(reqScope)
			for _, sc := range narrowed {
				if !slices.Contains(allowedScopes, sc) {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_scope", "error_description": "cannot widen scopes or re-acquire revoked scopes on refresh"})
					return
				}
			}
			nextScopes = narrowed
		}
		if len(nextScopes) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_scope", "error_description": "all previously granted scopes were removed from agent policy"})
			return
		}
		rotated, rotErr := s.repo.MarkAgentOAuthTokenRotated(r.Context(), tokRec.ID)
		if rotErr != nil || !rotated {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "refresh token already rotated"})
			return
		}
		s.issueOAuthTokenPair(w, r, agent, tokRec.DelegatingUserID, nextScopes, nextResource)

	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":             "unsupported_grant_type",
			"error_description": "supported grant types: authorization_code, refresh_token",
		})
	}
}

func (s *Server) issueOAuthTokenPair(w http.ResponseWriter, r *http.Request, agent *db.AgentIdentity, delegatingUserID string, scopes []string, resource string) {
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
		Resource:         resource,
		AccessExpiresAt:  now.Add(agentOAuthAccessTTL).Format(time.RFC3339),
		RefreshExpiresAt: now.Add(agentOAuthRefreshTTL).Format(time.RFC3339),
	}
	if err := s.repo.CreateAgentOAuthToken(r.Context(), tokRec); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	resp := map[string]any{
		"access_token":  rawAccess,
		"token_type":    "Bearer",
		"expires_in":    int(agentOAuthAccessTTL.Seconds()),
		"refresh_token": rawRefresh,
		"scope":         strings.Join(scopes, " "),
		"agent_id":      agent.ID,
		"publish_mode":  agent.PublishMode,
	}
	if resource != "" {
		resp["resource"] = resource
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleOAuthRevoke(w http.ResponseWriter, r *http.Request) {
	params := s.parseOAuthTokenParams(r)
	rawTok := params["token"]
	if rawTok != "" {
		tokHash := sha256HexString(rawTok)
		var tokRec *db.AgentOAuthToken
		if t, err := s.repo.GetAgentOAuthTokenByAccessHash(r.Context(), tokHash); err == nil {
			tokRec = t
		} else if t, err := s.repo.GetAgentOAuthTokenByRefreshHash(r.Context(), tokHash); err == nil {
			tokRec = t
		}
		if tokRec != nil {
			if ag, err := s.repo.GetAgentIdentity(r.Context(), tokRec.AgentID); err == nil {
				if !verifyOAuthClientSecret(ag, params["client_secret"]) {
					writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_client", "error_description": "client_secret_post authentication failed"})
					return
				}
			}
		}
		_ = s.repo.RevokeAgentOAuthTokenByHash(r.Context(), tokHash)
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}
