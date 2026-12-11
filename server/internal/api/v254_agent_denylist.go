package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

const (
	agentOAuthAccessPrefix  = "wsao_"
	agentOAuthRefreshPrefix = "wsar_"
)

// isAgentCredentialRequest reports whether the HTTP request carries an AI agent credential
// (static scoped agent token wsag_, OAuth 2.1 access token wsao_, refresh token wsar_, or X-WhySignage-Agent-Token).
func isAgentCredentialRequest(r *http.Request) (string, bool) {
	if h := strings.TrimSpace(r.Header.Get("X-WhySignage-Agent-Token")); h != "" {
		return h, true
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		tok := strings.TrimSpace(auth[7:])
		if strings.HasPrefix(tok, agentTokenPrefix) ||
			strings.HasPrefix(tok, agentOAuthAccessPrefix) ||
			strings.HasPrefix(tok, agentOAuthRefreshPrefix) {
			return tok, true
		}
	}
	return "", false
}

// isAllowedAgentHTTPPath defines the strict allowlist of HTTP routes reachable with an Agent Token.
// Everything else — and especially all hard-coded denylisted endpoints — is permanently blocked with 403 Forbidden.
func isAllowedAgentHTTPPath(method, path string) bool {
	switch {
	case path == "/healthz",
		strings.HasPrefix(path, "/.well-known/"),
		method == http.MethodGet && path == "/api/v1/openapi.json":
		return true
	case path == "/api/v1/mcp" && (method == http.MethodGet || method == http.MethodPost || method == http.MethodDelete):
		return true
	case path == "/api/v1/a2a" && method == http.MethodPost:
		return true
	case strings.HasPrefix(path, "/api/v1/agent/"):
		return true
	case method == http.MethodGet && strings.HasPrefix(path, "/api/v1/agents/drafts/") && strings.HasSuffix(path, "/preview.png"):
		return true
	case (path == "/api/v1/oauth/token" || path == "/api/v1/oauth/revoke") && method == http.MethodPost:
		return true
	default:
		return false
	}
}

// classifyAgentDenylistCategory classifies a forbidden HTTP request into a hard-coded security denylist category.
func classifyAgentDenylistCategory(method, path string) string {
	p := strings.ToLower(strings.TrimSpace(path))
	switch {
	case strings.HasPrefix(p, "/api/v1/ops/emergency"),
		strings.HasPrefix(p, "/api/v1/public/ops/emergency"),
		strings.HasPrefix(p, "/api/v1/overrides"),
		strings.Contains(p, "emergency-override"):
		return "emergency_override"
	case strings.HasPrefix(p, "/api/v1/workspace/rotate-keys"),
		strings.HasPrefix(p, "/api/v1/system/pqc"),
		strings.Contains(p, "rotate-keys"),
		strings.Contains(p, "/pqc"):
		return "pqc_key_management"
	case strings.HasPrefix(p, "/api/v1/users"),
		strings.HasPrefix(p, "/api/v1/roles"),
		strings.HasPrefix(p, "/api/v1/permissions"),
		strings.HasPrefix(p, "/api/v1/api-keys"),
		strings.HasPrefix(p, "/api/v1/sso"),
		strings.HasPrefix(p, "/api/v1/auth"),
		strings.HasPrefix(p, "/api/v1/notifications/smtp"),
		strings.HasPrefix(p, "/api/v1/webhooks"),
		strings.HasPrefix(p, "/api/v1/ai/providers"),
		strings.HasPrefix(p, "/api/v1/ops/proxy"):
		return "rbac_users_or_secret_vault"
	case strings.HasPrefix(p, "/api/v1/billing"),
		strings.HasPrefix(p, "/api/v1/stripe"),
		strings.HasPrefix(p, "/api/v1/cloud"),
		strings.HasPrefix(p, "/api/v1/entitlements"),
		strings.HasPrefix(p, "/api/v1/enterprise"),
		strings.HasPrefix(p, "/api/v1/workspace"):
		return "billing_or_workspace_admin"
	case strings.HasPrefix(p, "/api/v1/devices") && (method == http.MethodDelete ||
		strings.Contains(p, "/revoke") ||
		strings.Contains(p, "/reset") ||
		strings.Contains(p, "/factory-reset") ||
		strings.Contains(p, "/command") ||
		strings.Contains(p, "/bulk")):
		return "device_deletion_or_factory_reset"
	case strings.HasPrefix(p, "/api/v1/agents"),
		strings.HasPrefix(p, "/api/v1/approvals"),
		strings.HasPrefix(p, "/api/v1/system/updates"),
		strings.HasPrefix(p, "/api/v1/ota"):
		return "governance_or_system_escalation"
	default:
		return "hard_coded_agent_denylist"
	}
}

// isHardDenylistedAgentOperation blocks forbidden actions even if attempted via MCP tool names or A2A/changeset operations.
func isHardDenylistedAgentOperation(opName string) (string, bool) {
	lower := strings.ToLower(strings.TrimSpace(opName))
	switch {
	case strings.Contains(lower, "emergency_override"),
		strings.Contains(lower, "emergency-override"),
		strings.Contains(lower, "emergency.trigger"),
		strings.Contains(lower, "emergency.clear"):
		return "emergency_override", true
	case strings.Contains(lower, "pqc"),
		strings.Contains(lower, "rotate_key"),
		strings.Contains(lower, "revoke_key"),
		strings.Contains(lower, "mldsa"),
		strings.Contains(lower, "ed25519"):
		return "pqc_key_management", true
	case strings.Contains(lower, "rbac"),
		strings.Contains(lower, "user.create"),
		strings.Contains(lower, "user.delete"),
		strings.Contains(lower, "role.update"),
		strings.Contains(lower, "secret_vault"),
		strings.Contains(lower, "api_key"),
		strings.Contains(lower, "billing"),
		strings.Contains(lower, "stripe"):
		return "rbac_users_or_billing", true
	case strings.Contains(lower, "device.delete"),
		strings.Contains(lower, "device.revoke"),
		strings.Contains(lower, "factory_reset"),
		strings.Contains(lower, "factory-reset"):
		return "device_deletion_or_factory_reset", true
	default:
		return "", false
	}
}

// resolveAgentForAudit best-effort resolves an agent token (wsag_ or wsao_) so denied attempts are attributed accurately.
func (s *Server) resolveAgentForAudit(r *http.Request, rawToken string) (*db.AgentIdentity, string) {
	hash := sha256HexString(rawToken)
	if strings.HasPrefix(rawToken, agentOAuthAccessPrefix) {
		if tok, err := s.repo.GetAgentOAuthTokenByAccessHash(r.Context(), hash); err == nil && tok != nil {
			if ag, agErr := s.repo.GetAgentIdentity(r.Context(), tok.AgentID); agErr == nil && ag != nil {
				return ag, ag.WorkspaceID
			}
			return nil, tok.WorkspaceID
		}
	}
	if strings.HasPrefix(rawToken, agentTokenPrefix) {
		if ag, err := s.repo.GetAgentIdentityByTokenHash(r.Context(), hash); err == nil && ag != nil {
			return ag, ag.WorkspaceID
		}
	}
	if wsList, err := s.repo.ListWorkspaces(r.Context()); err == nil && len(wsList) > 0 {
		return nil, wsList[0].ID
	}
	return nil, ""
}

// withAgentHardDenylist is a non-overridable Go middleware that permanently denies AI Agent Tokens
// from reaching emergency-override, PQC key rotation, RBAC/users/secrets, billing, device deletion/reset,
// or any admin endpoint outside the strict Agent surface — always returning 403 Forbidden + audit event.
func (s *Server) withAgentHardDenylist(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawToken, isAgent := isAgentCredentialRequest(r)
		if !isAgent {
			next.ServeHTTP(w, r)
			return
		}
		if isAllowedAgentHTTPPath(r.Method, r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		category := classifyAgentDenylistCategory(r.Method, r.URL.Path)
		agent, wsID := s.resolveAgentForAudit(r, rawToken)
		actorID := "agent:unknown"
		agentID := ""
		agentName := ""
		if agent != nil {
			actorID = "agent:" + agent.ID
			agentID = agent.ID
			agentName = agent.Name
		}
		details, _ := json.Marshal(map[string]any{
			"agent_id":          agentID,
			"agent_name":        agentName,
			"denylist_category": category,
			"method":            r.Method,
			"path":              r.URL.Path,
			"timestamp_utc":     time.Now().UTC().Format(time.RFC3339),
		})
		if wsID != "" {
			_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
				WorkspaceID: wsID,
				ActorID:     actorID,
				Action:      "AGENT_DENYLIST_BLOCKED",
				TargetType:  "security_denylist",
				TargetID:    category,
				Severity:    "critical",
				DetailsJSON: string(details),
			})
			if agent != nil {
				_ = s.repo.AddAgentActionLog(r.Context(), &db.AgentActionLog{
					WorkspaceID: wsID,
					AgentID:     agent.ID,
					AgentName:   agent.Name,
					Protocol:    "http",
					Method:      r.Method + " " + r.URL.Path,
					Decision:    "denied",
					Reason:      "hard_coded_denylist:" + category,
				})
			}
		}
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error":    "agent_denylist_forbidden",
			"category": category,
			"msg":      "action permanently forbidden for AI agent tokens by hard-coded security denylist",
		})
	})
}
