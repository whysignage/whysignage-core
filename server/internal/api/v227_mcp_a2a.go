package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/tagexpr"
	"github.com/whysignage/whysignage-core/pkg/version"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV227AgenticRoutes(mux *http.ServeMux) {
	// Discovery (public read-only, RFC 9728 + A2A AgentCard)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", s.handleOAuthProtectedResource)
	mux.HandleFunc("GET /.well-known/agent-card.json", s.handleAgentCard)
	mux.HandleFunc("GET /.well-known/agent.json", s.handleAgentCard)

	// Native MCP 2025-03-26 Streamable HTTP + SSE
	mux.HandleFunc("POST /api/v1/mcp", s.handleMCPPost)
	mux.HandleFunc("GET /api/v1/mcp", s.handleMCPGetSSE)
	mux.HandleFunc("DELETE /api/v1/mcp", s.handleMCPDeleteSession)

	// A2A Task Protocol
	mux.HandleFunc("POST /api/v1/a2a", s.handleA2APost)

	// Admin Agent Governance API
	mux.HandleFunc("GET /api/v1/agents", s.requirePermission(rbac.PermAgentsManage, s.handleListAgents))
	mux.HandleFunc("POST /api/v1/agents", s.requirePermission(rbac.PermAgentsManage, s.handleCreateAgent))
	mux.HandleFunc("PUT /api/v1/agents/{id}", s.requirePermission(rbac.PermAgentsManage, s.handleUpdateAgent))
	mux.HandleFunc("POST /api/v1/agents/{id}/revoke", s.requirePermission(rbac.PermAgentsManage, s.handleRevokeAgent))
	mux.HandleFunc("POST /api/v1/agents/{id}/rotate", s.requirePermission(rbac.PermAgentsManage, s.handleRotateAgentToken))
	mux.HandleFunc("DELETE /api/v1/agents/{id}", s.requirePermission(rbac.PermAgentsManage, s.handleDeleteAgent))
	mux.HandleFunc("POST /api/v1/agents/freeze", s.requirePermission(rbac.PermAgentsManage, s.handleFreezeWorkspaceAgents))
	mux.HandleFunc("GET /api/v1/agents/changesets", s.requirePermission(rbac.PermAgentsManage, s.handleListAgentChangeSets))
	mux.HandleFunc("POST /api/v1/agents/changesets/{id}/rollback", s.requirePermission(rbac.PermAgentsManage, s.handleRollbackAgentChangeSet))
	mux.HandleFunc("GET /api/v1/agents/logs", s.requirePermission(rbac.PermAgentsManage, s.handleListAgentActionLogs))
}

func (s *Server) handleOAuthProtectedResource(w http.ResponseWriter, r *http.Request) {
	base := s.discoveryBaseURL(r)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 base + "/api/v1/mcp",
		"resource_name":            "WhySignage Palinsesto Control Plane",
		"authorization_servers":    []string{base},
		"bearer_methods_supported": []string{"header"},
		"scopes_supported":         allSupportedAgentScopes,
		"mcp_protocol_version":     mcpProtocolVersion,
		"a2a_agent_card":           base + "/.well-known/agent.json",
		"openapi_url":              base + "/api/v1/openapi.json",
		"documentation":            base + "/.well-known/agent.json",
	})
}

func (s *Server) handleAgentCard(w http.ResponseWriter, r *http.Request) {
	base := s.discoveryBaseURL(r)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"name":         "WhySignage Palinsesto Agent",
		"description":  "Zero-Trust Digital Signage control plane for playlist scheduling, declarative slides, plugin orchestration, Visual Dry-Run HITL drafts, and Hybrid PQC rollback.",
		"url":          base + "/api/v1/a2a",
		"mcp_endpoint": base + "/api/v1/mcp",
		"openapi_url":  base + "/api/v1/openapi.json",
		"version":      version.Normalized(),
		"capabilities": map[string]any{
			"streaming":              true,
			"pushNotifications":      true,
			"stateTransitionHistory": true,
			"asyncTasks":             true,
		},
		"authentication": map[string]any{
			"schemes": []string{"OAuth2", "Bearer", "HMAC-SHA256"},
			"oauth2": map[string]any{
				"authorizationUrl":     base + "/api/v1/oauth/authorize",
				"tokenUrl":             base + "/api/v1/oauth/token",
				"revocationUrl":        base + "/api/v1/oauth/revoke",
				"codeChallengeMethods": []string{"S256"},
				"scopes":               allSupportedAgentScopes,
			},
		},
		"securityPolicy": map[string]any{
			"defaultPublishMode":    "draft_only",
			"humanInTheLoop":        true,
			"visualDryRun":          true,
			"pqcRollback":           pqc.ProfileHybridV2,
			"intentReasonMinLength": minAgentIntentReasonRunes,
		},
		"defaultInputModes":  []string{"application/json", "text/plain"},
		"defaultOutputModes": []string{"application/json", "text/plain"},
		"skills": []map[string]any{
			{"id": "signage.create_slide", "name": "Create Declarative Slide Draft", "description": "Propose a strict JSON slide on pre-approved presets with Visual Dry-Run PNG preview (Draft-Only)."},
			{"id": "signage.update_playlist", "name": "Update Playlist Draft", "description": "Propose capability-checked playlist updates routed to Human-in-the-Loop approval."},
			{"id": "signage.assign_plugin", "name": "Assign Scoped Plugin", "description": "Assign allowlisted plugins with strict Easy/Pro declarative schemas."},
			{"id": "palinsesto.inspect", "name": "Inspect Palinsesto", "description": "Read fleet devices, capabilities, approved media, playlists, templates, schedules, and Proof-of-Play summaries."},
			{"id": "palinsesto.simulate", "name": "Simulate Palinsesto Plan", "description": "Dry-run conflict detection, media validity checks, and blast-radius verification."},
			{"id": "palinsesto.stage_commit", "name": "Stage & Commit ChangeSet", "description": "Transactional two-phase palinsesto deployment with human governance escalation."},
			{"id": "palinsesto.rollback", "name": "Rollback ChangeSet", "description": "Atomic 1-click restoration of prior palinsesto state."},
			{"id": "dooh.sov_plan", "name": "DOOH SoV Planner", "description": "Guaranteed Share-of-Voice DOOH scheduling capped at <= 100%."},
		},
	})
}

func (s *Server) writeAgentAuthFailure(w http.ResponseWriter, r *http.Request, authErr *agentAuthError) {
	if authErr.Status == http.StatusUnauthorized {
		base := s.discoveryBaseURL(r)
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s/.well-known/oauth-protected-resource"`, base))
	}
	writeJSON(w, authErr.Status, map[string]any{
		"error": authErr.Code,
		"msg":   authErr.Msg,
	})
}

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

func (s *Server) logAgentAction(ctx context.Context, agent *db.AgentIdentity, sessionID, protocolName, method, csID, decision, reason string, affected int, started time.Time) {
	if agent == nil {
		return
	}
	_ = s.repo.AddAgentActionLog(ctx, &db.AgentActionLog{
		WorkspaceID:     agent.WorkspaceID,
		AgentID:         agent.ID,
		AgentName:       agent.Name,
		SessionID:       sessionID,
		Protocol:        protocolName,
		Method:          method,
		ChangesetID:     csID,
		Decision:        decision,
		Reason:          sanitizeUntrustedText(reason),
		AffectedDevices: affected,
		DurationMs:      time.Since(started).Milliseconds(),
	})
}

func (s *Server) handleMCPPost(w http.ResponseWriter, r *http.Request) {
	body, err := readLimitedBody(r)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
		return
	}
	agent, authErr := s.authenticateAgentRequest(r, body)
	if authErr != nil {
		s.writeAgentAuthFailure(w, r, authErr)
		return
	}
	if !s.requireEntitlement(w, r, agent.WorkspaceID, "ai-agents:mcp_read_and_draft") {
		return
	}

	w.Header().Set("MCP-Protocol-Version", mcpProtocolVersion)
	sessionID := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		writeError(w, http.StatusBadRequest, "empty json-rpc body")
		return
	}

	if strings.HasPrefix(trimmed, "[") {
		var reqs []jsonRPCRequest
		if err := json.Unmarshal(body, &reqs); err != nil || len(reqs) == 0 {
			writeJSON(w, http.StatusBadRequest, jsonRPCResponse{JSONRPC: "2.0", Error: &jsonRPCError{Code: -32700, Message: "invalid json-rpc batch"}})
			return
		}
		var resps []jsonRPCResponse
		for _, req := range reqs {
			resp, newSid, isNotif := s.dispatchMCPRequest(r.Context(), agent, sessionID, req)
			if newSid != "" {
				sessionID = newSid
				w.Header().Set("Mcp-Session-Id", newSid)
			}
			if !isNotif {
				resps = append(resps, resp)
			}
		}
		if len(resps) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSON(w, http.StatusOK, resps)
		return
	}

	var req jsonRPCRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, jsonRPCResponse{JSONRPC: "2.0", Error: &jsonRPCError{Code: -32700, Message: "parse error"}})
		return
	}
	resp, newSid, isNotif := s.dispatchMCPRequest(r.Context(), agent, sessionID, req)
	if newSid != "" {
		w.Header().Set("Mcp-Session-Id", newSid)
	}
	if isNotif {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleMCPGetSSE(w http.ResponseWriter, r *http.Request) {
	agent, authErr := s.authenticateAgentRequest(r, nil)
	if authErr != nil {
		s.writeAgentAuthFailure(w, r, authErr)
		return
	}
	sessionID := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "Mcp-Session-Id header required")
		return
	}
	sess, ok := s.agentRuntime.getSession(sessionID, agent.WorkspaceID, agent.ID)
	if !ok {
		writeError(w, http.StatusNotFound, "unknown or expired MCP session")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("MCP-Protocol-Version", mcpProtocolVersion)
	w.Header().Set("Mcp-Session-Id", sessionID)
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-sess.EventCh:
			evName := ev.Event
			if evName == "" {
				evName = "message"
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", evName, ev.Data)
			flusher.Flush()
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handleMCPDeleteSession(w http.ResponseWriter, r *http.Request) {
	agent, authErr := s.authenticateAgentRequest(r, nil)
	if authErr != nil {
		s.writeAgentAuthFailure(w, r, authErr)
		return
	}
	sessionID := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	if sessionID == "" || !s.agentRuntime.deleteSession(sessionID, agent.WorkspaceID, agent.ID) {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) dispatchMCPRequest(ctx context.Context, agent *db.AgentIdentity, sessionID string, req jsonRPCRequest) (jsonRPCResponse, string, bool) {
	started := time.Now()
	if req.JSONRPC != "" && req.JSONRPC != "2.0" {
		return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32600, Message: "invalid jsonrpc version"}}, "", false
	}

	isNotif := len(req.ID) == 0 || string(req.ID) == "null"
	switch req.Method {
	case "initialize":
		sess := s.agentRuntime.createSession(agent.WorkspaceID, agent.ID, mcpProtocolVersion)
		s.logAgentAction(ctx, agent, sess.ID, "mcp", "initialize", "", "allowed", "", 0, started)
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": mcpProtocolVersion,
				"capabilities": map[string]any{
					"tools":     map[string]any{"listChanged": false},
					"resources": map[string]any{"subscribe": true, "listChanged": true},
					"prompts":   map[string]any{"listChanged": false},
				},
				"serverInfo": map[string]any{
					"name":    "whysignage-mcp",
					"version": "2.27.0",
				},
				"instructions": "Inspect workspace state, always dry-run with palinsesto_simulate_plan first, stage atomically via palinsesto_stage_changeset, and commit via palinsesto_commit_changeset.",
			},
		}, sess.ID, false

	case "notifications/initialized", "notifications/cancelled":
		return jsonRPCResponse{}, "", true

	case "ping":
		return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}, "", isNotif

	case "tools/list":
		return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": mcpToolCatalog()}}, "", false

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
			return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32602, Message: "invalid tools/call params"}}, "", false
		}
		res, csID, decision, affected, callErr := s.executeMCPTool(ctx, agent, params.Name, params.Arguments)
		reason := ""
		if callErr != nil {
			reason = callErr.Error()
		}
		s.logAgentAction(ctx, agent, sessionID, "mcp", "tools/call:"+params.Name, csID, decision, reason, affected, started)
		return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: res}, "", false

	case "resources/list":
		return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"resources": mcpStaticResources()}}, "", false

	case "resources/templates/list":
		return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"resourceTemplates": mcpResourceTemplates()}}, "", false

	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.URI) == "" {
			return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32602, Message: "uri required"}}, "", false
		}
		if !hasAgentResourceReadScope(agent, params.URI) {
			s.logAgentAction(ctx, agent, sessionID, "mcp", "resources/read:"+params.URI, "", "denied", "missing read scope for resource", 0, started)
			return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32003, Message: "missing read scope for resource"}}, "", false
		}
		payload, readErr := s.readMCPResource(ctx, agent, params.URI)
		if readErr != nil {
			s.logAgentAction(ctx, agent, sessionID, "mcp", "resources/read:"+params.URI, "", "error", readErr.Error(), 0, started)
			return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32602, Message: readErr.Error()}}, "", false
		}
		raw, _ := json.Marshal(payload)
		s.logAgentAction(ctx, agent, sessionID, "mcp", "resources/read:"+params.URI, "", "allowed", "", 0, started)
		return jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"contents": []map[string]any{
					{
						"uri":      params.URI,
						"mimeType": "application/json",
						"text":     string(raw),
					},
				},
			},
		}, "", false

	case "resources/subscribe":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.URI) == "" {
			return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32602, Message: "uri required"}}, "", false
		}
		if sessionID == "" || !s.agentRuntime.subscribeSession(sessionID, agent.WorkspaceID, agent.ID, params.URI) {
			return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32001, Message: "valid Mcp-Session-Id required for subscribe"}}, "", false
		}
		s.logAgentAction(ctx, agent, sessionID, "mcp", "resources/subscribe:"+params.URI, "", "allowed", "", 0, started)
		return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}, "", false

	case "resources/unsubscribe":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.URI) == "" {
			return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32602, Message: "uri required"}}, "", false
		}
		s.agentRuntime.unsubscribeSession(sessionID, agent.WorkspaceID, agent.ID, params.URI)
		return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}, "", false

	case "prompts/list":
		return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"prompts": mcpPromptCatalog()}}, "", false

	case "prompts/get":
		var params struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
			return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32602, Message: "prompt name required"}}, "", false
		}
		p, ok := buildMCPPrompt(params.Name, params.Arguments)
		if !ok {
			return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32602, Message: "unknown prompt"}}, "", false
		}
		return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: p}, "", false

	default:
		return jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}}, "", false
	}
}

func mcpToolResult(payload any, isError bool) map[string]any {
	raw, _ := json.Marshal(payload)
	return map[string]any{
		"content": []map[string]any{
			{
				"type": "text",
				"text": string(raw),
			},
		},
		"structuredContent": payload,
		"isError":           isError,
	}
}

func mcpErrorResult(msg string) map[string]any {
	return mcpToolResult(map[string]any{"error": msg}, true)
}

type planInputArgs struct {
	IdempotencyKey string              `json:"idempotency_key,omitempty"`
	Title          string              `json:"title"`
	Rationale      string              `json:"rationale,omitempty"`
	IntentReason   string              `json:"intent_reason,omitempty"`
	Operations     []db.AgentOperation `json:"operations"`
}

func hasAgentResourceReadScope(agent *db.AgentIdentity, uri string) bool {
	if hasAgentScope(agent, "palinsesto:read") {
		return true
	}
	switch {
	case strings.HasSuffix(uri, "/capabilities"):
		return hasAgentScope(agent, "read:capabilities", "read:devices")
	case strings.HasSuffix(uri, "/schedule"):
		return hasAgentScope(agent, "read:schedules", "read:devices")
	case uri == "whysignage://plugins/catalog":
		return hasAgentScope(agent, "read:plugins", "read:capabilities")
	case uri == "whysignage://analytics/proof-of-play/summary":
		return hasAgentScope(agent, "read:analytics")
	case strings.HasPrefix(uri, "whysignage://devices"):
		return hasAgentScope(agent, "read:devices")
	default:
		return hasAgentScope(agent, "read:devices")
	}
}

func (s *Server) executeMCPTool(ctx context.Context, agent *db.AgentIdentity, toolName string, rawArgs json.RawMessage) (map[string]any, string, string, int, error) {
	if len(rawArgs) == 0 {
		rawArgs = json.RawMessage(`{}`)
	}
	wsID := agent.WorkspaceID

	if cat, denied := isHardDenylistedAgentOperation(toolName); denied {
		err := fmt.Errorf("agent_denylist_forbidden: tool %q permanently forbidden (%s)", toolName, cat)
		_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
			WorkspaceID: wsID,
			ActorID:     "agent:" + agent.ID,
			Action:      "AGENT_DENYLIST_BLOCKED",
			TargetType:  "mcp_tool",
			TargetID:    toolName,
			Severity:    "critical",
			DetailsJSON: fmt.Sprintf(`{"agent_id":%q,"tool":%q,"category":%q}`, agent.ID, toolName, cat),
		})
		return mcpErrorResult(err.Error()), "", "denied", 0, err
	}

	switch toolName {
	case "create_slide", "update_playlist", "assign_plugin":
		res, _, _, err := s.submitAgentDeclarativeDraft(ctx, agent, "mcp", toolName, rawArgs)
		if err != nil {
			dec := "denied"
			if strings.Contains(err.Error(), "schema") || strings.Contains(err.Error(), "anti-injection") || strings.Contains(err.Error(), "intent_reason") || strings.Contains(err.Error(), "capability_mismatch") {
				dec = "error"
			}
			return mcpErrorResult(err.Error()), "", dec, 0, err
		}
		dec := "allowed"
		if res.Status == "pending_approval" {
			dec = "pending_approval"
		}
		affected := 0
		if res.Simulation != nil {
			affected = res.Simulation.AffectedDevices
		}
		return mcpToolResult(res, false), res.ChangesetID, dec, affected, nil
	case "palinsesto_get_summary":
		if !hasAgentScope(agent, "palinsesto:read") {
			err := fmt.Errorf("missing scope: palinsesto:read")
			return mcpErrorResult(err.Error()), "", "denied", 0, err
		}
		summary, err := s.buildWorkspacePalinsestoSummaryForAgent(ctx, agent)
		if err != nil {
			return mcpErrorResult(err.Error()), "", "error", 0, err
		}
		return mcpToolResult(wrapUntrustedResource("summary", summary), false), "", "allowed", 0, nil

	case "palinsesto_list_devices":
		if !hasAgentScope(agent, "palinsesto:read", "read:devices") {
			err := fmt.Errorf("missing scope: palinsesto:read")
			return mcpErrorResult(err.Error()), "", "denied", 0, err
		}
		var args struct {
			GroupID string `json:"group_id"`
			TagExpr string `json:"tag_expr"`
			Status  string `json:"status"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		if err := tagexpr.Validate(args.TagExpr); err != nil {
			return mcpErrorResult(err.Error()), "", "error", 0, err
		}
		devs, err := s.repo.ListDevices(ctx, wsID)
		if err != nil {
			return mcpErrorResult(err.Error()), "", "error", 0, err
		}
		var filtered []map[string]any
		for _, d := range devs {
			if !isDeviceVisibleToAgent(agent, d) {
				continue
			}
			if args.GroupID != "" && d.GroupID != args.GroupID {
				continue
			}
			if args.Status != "" && !strings.EqualFold(d.Status, args.Status) {
				continue
			}
			if args.TagExpr != "" {
				ok, mErr := tagexpr.Matches(args.TagExpr, d.Tags)
				if mErr != nil || !ok {
					continue
				}
			}
			filtered = append(filtered, sanitizeDeviceForAgent(d))
		}
		return mcpToolResult(wrapUntrustedResource("devices", filtered), false), "", "allowed", len(filtered), nil

	case "palinsesto_list_media":
		if !hasAgentScope(agent, "palinsesto:read") {
			err := fmt.Errorf("missing scope: palinsesto:read")
			return mcpErrorResult(err.Error()), "", "denied", 0, err
		}
		var args struct {
			Tag          string `json:"tag"`
			ApprovedOnly bool   `json:"approved_only"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		items, err := s.repo.ListMediaAssetsWithOptions(ctx, wsID, false)
		if err != nil {
			return mcpErrorResult(err.Error()), "", "error", 0, err
		}
		var out []map[string]any
		for _, m := range items {
			ap := strings.ToLower(strings.TrimSpace(m.ApprovalStatus))
			if args.ApprovedOnly && (ap == "pending" || ap == "rejected") {
				continue
			}
			if args.Tag != "" && !slices.Contains(m.Tags, args.Tag) {
				continue
			}
			out = append(out, sanitizeMediaForAgent(m))
		}
		return mcpToolResult(wrapUntrustedResource("media", out), false), "", "allowed", 0, nil

	case "palinsesto_list_playlists":
		if !hasAgentScope(agent, "palinsesto:read") {
			err := fmt.Errorf("missing scope: palinsesto:read")
			return mcpErrorResult(err.Error()), "", "denied", 0, err
		}
		pls, err := s.repo.ListPlaylists(ctx, wsID)
		if err != nil {
			return mcpErrorResult(err.Error()), "", "error", 0, err
		}
		out := make([]map[string]any, 0, len(pls))
		for _, p := range pls {
			out = append(out, map[string]any{
				"id":           p.ID,
				"name":         sanitizeUntrustedText(p.Name),
				"sync_enabled": p.SyncEnabled,
				"items_count":  len(p.Items),
				"items":        p.Items,
				"updated_at":   p.UpdatedAt,
			})
		}
		return mcpToolResult(wrapUntrustedResource("playlists", out), false), "", "allowed", 0, nil

	case "palinsesto_list_templates":
		if !hasAgentScope(agent, "palinsesto:read") {
			err := fmt.Errorf("missing scope: palinsesto:read")
			return mcpErrorResult(err.Error()), "", "denied", 0, err
		}
		tpls, err := s.repo.ListTemplates(ctx, wsID)
		if err != nil {
			return mcpErrorResult(err.Error()), "", "error", 0, err
		}
		out := make([]map[string]any, 0, len(tpls))
		for _, t := range tpls {
			out = append(out, map[string]any{
				"id":     t.ID,
				"name":   sanitizeUntrustedText(t.Name),
				"width":  t.Width,
				"height": t.Height,
				"zones":  t.Zones,
			})
		}
		return mcpToolResult(wrapUntrustedResource("templates", out), false), "", "allowed", 0, nil

	case "palinsesto_list_schedules":
		if !hasAgentScope(agent, "palinsesto:read") {
			err := fmt.Errorf("missing scope: palinsesto:read")
			return mcpErrorResult(err.Error()), "", "denied", 0, err
		}
		scheds, err := s.repo.ListTemplateSchedules(ctx, wsID)
		if err != nil {
			return mcpErrorResult(err.Error()), "", "error", 0, err
		}
		ovs, err := s.repo.ListZoneOverrides(ctx, wsID)
		if err != nil {
			return mcpErrorResult(err.Error()), "", "error", 0, err
		}
		return mcpToolResult(wrapUntrustedResource("schedules", map[string]any{
			"template_schedules": scheds,
			"zone_overrides":     ovs,
		}), false), "", "allowed", 0, nil

	case "palinsesto_simulate_plan":
		if !hasAgentScope(agent, "palinsesto:simulate", "palinsesto:read", "palinsesto:stage", "palinsesto:write") {
			err := fmt.Errorf("missing scope: palinsesto:simulate")
			return mcpErrorResult(err.Error()), "", "denied", 0, err
		}
		texts, sErr := validateAgentRawJSONSafety(rawArgs)
		if sErr != nil {
			s.recordAgentValidationFailure(ctx, agent, sErr.Error())
			return mcpErrorResult(sErr.Error()), "", "error", 0, sErr
		}
		if modErr := s.moderateAgentTexts(ctx, agent.WorkspaceID, agent.ID, texts); modErr != nil {
			s.recordAgentValidationFailure(ctx, agent, modErr.Error())
			return mcpErrorResult(modErr.Error()), "", "error", 0, modErr
		}
		var args planInputArgs
		if err := decodeStrictJSON(rawArgs, &args); err != nil {
			s.recordAgentValidationFailure(ctx, agent, err.Error())
			return mcpErrorResult(err.Error()), "", "error", 0, err
		}
		reason := args.IntentReason
		if strings.TrimSpace(reason) == "" {
			reason = args.Rationale
		}
		sim, err := s.simulatePalinsestoPlan(ctx, agent, args.Title, reason, args.Operations)
		if err != nil {
			return mcpErrorResult(err.Error()), "", "error", 0, err
		}
		dec := "allowed"
		if !sim.BlastRadiusOK {
			dec = "denied"
		}
		return mcpToolResult(sim, !sim.Valid), "", dec, sim.AffectedDevices, nil

	case "palinsesto_stage_changeset":
		texts, sErr := validateAgentRawJSONSafety(rawArgs)
		if sErr != nil {
			s.recordAgentValidationFailure(ctx, agent, sErr.Error())
			return mcpErrorResult(sErr.Error()), "", "error", 0, sErr
		}
		if modErr := s.moderateAgentTexts(ctx, agent.WorkspaceID, agent.ID, texts); modErr != nil {
			s.recordAgentValidationFailure(ctx, agent, modErr.Error())
			return mcpErrorResult(modErr.Error()), "", "error", 0, modErr
		}
		var args planInputArgs
		if err := decodeStrictJSON(rawArgs, &args); err != nil {
			s.recordAgentValidationFailure(ctx, agent, err.Error())
			return mcpErrorResult(err.Error()), "", "error", 0, err
		}
		reason := strings.TrimSpace(args.IntentReason)
		if reason == "" {
			reason = strings.TrimSpace(args.Rationale)
		}
		if _, rErr := validateIntentReason(reason); rErr != nil {
			s.recordAgentValidationFailure(ctx, agent, rErr.Error())
			return mcpErrorResult(rErr.Error()), "", "error", 0, rErr
		}
		if err := s.enforceAgentHourlyMutationLimit(ctx, agent); err != nil {
			return mcpErrorResult(err.Error()), "", "denied", 0, err
		}
		if strings.TrimSpace(args.Title) == "" {
			args.Title = "Agent staged palinsesto update"
		}
		cs, sim, err := s.stageAgentChangeSet(ctx, agent, "mcp", args.IdempotencyKey, args.Title, reason, args.Operations)
		if err != nil {
			return mcpErrorResult(err.Error()), "", "denied", 0, err
		}
		dec := "allowed"
		if !sim.Valid {
			dec = "denied"
		}
		return mcpToolResult(map[string]any{"draft_id": cs.DraftID, "changeset": cs, "simulation": sim}, !sim.Valid), cs.ID, dec, sim.AffectedDevices, nil

	case "palinsesto_commit_changeset":
		var args struct {
			ChangesetID string `json:"changeset_id"`
		}
		if err := decodeStrictJSON(rawArgs, &args); err != nil || strings.TrimSpace(args.ChangesetID) == "" {
			err := fmt.Errorf("changeset_id required")
			return mcpErrorResult(err.Error()), "", "error", 0, err
		}
		cs, sim, ar, err := s.commitAgentChangeSet(ctx, agent, args.ChangesetID)
		affected := 0
		if sim != nil {
			affected = sim.AffectedDevices
		}
		if err != nil {
			return mcpErrorResult(err.Error()), args.ChangesetID, "denied", affected, err
		}
		decision := "allowed"
		if cs.Status == "pending_approval" {
			decision = "pending_approval"
		}
		return mcpToolResult(map[string]any{
			"changeset":        cs,
			"simulation":       sim,
			"approval_request": ar,
		}, false), cs.ID, decision, affected, nil

	case "palinsesto_rollback_changeset":
		if !hasAgentScope(agent, "palinsesto:rollback") {
			err := fmt.Errorf("missing scope: palinsesto:rollback")
			return mcpErrorResult(err.Error()), "", "denied", 0, err
		}
		var args struct {
			ChangesetID  string `json:"changeset_id"`
			IntentReason string `json:"intent_reason,omitempty"`
		}
		if err := decodeStrictJSON(rawArgs, &args); err != nil || strings.TrimSpace(args.ChangesetID) == "" {
			err := fmt.Errorf("changeset_id required")
			return mcpErrorResult(err.Error()), "", "error", 0, err
		}
		cs, ar, err := s.agentRollbackChangeSet(ctx, agent, "mcp", args.ChangesetID, args.IntentReason)
		if err != nil {
			return mcpErrorResult(err.Error()), args.ChangesetID, "denied", 0, err
		}
		if ar != nil {
			return mcpToolResult(map[string]any{
				"status":           "pending_approval",
				"changeset":        cs,
				"approval_request": ar,
			}, false), cs.ID, "pending_approval", cs.AffectedDevices, nil
		}
		return mcpToolResult(cs, false), cs.ID, "allowed", cs.AffectedDevices, nil

	case "palinsesto_list_changesets":
		if !hasAgentScope(agent, "palinsesto:read") {
			err := fmt.Errorf("missing scope: palinsesto:read")
			return mcpErrorResult(err.Error()), "", "denied", 0, err
		}
		var args struct {
			Limit int `json:"limit"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		items, err := s.repo.ListAgentChangeSets(ctx, wsID, args.Limit)
		if err != nil {
			return mcpErrorResult(err.Error()), "", "error", 0, err
		}
		own := make([]db.AgentChangeSet, 0, len(items))
		for _, it := range items {
			if it.AgentID == agent.ID {
				own = append(own, it)
			}
		}
		return mcpToolResult(map[string]any{"changesets": own}, false), "", "allowed", 0, nil

	default:
		err := fmt.Errorf("unknown tool: %s", toolName)
		return mcpErrorResult(err.Error()), "", "error", 0, err
	}
}

func (s *Server) buildWorkspacePalinsestoSummaryForAgent(ctx context.Context, agent *db.AgentIdentity) (map[string]any, error) {
	wsID := agent.WorkspaceID
	devs, err := s.repo.ListDevices(ctx, wsID)
	if err != nil {
		return nil, err
	}
	visibleTotal := 0
	online := 0
	for _, d := range devs {
		if !isDeviceVisibleToAgent(agent, d) {
			continue
		}
		visibleTotal++
		if d.Status == "online" {
			online++
		}
	}
	groups, _ := s.repo.ListGroups(ctx, wsID)
	media, _ := s.repo.ListMediaAssetsWithOptions(ctx, wsID, false)
	pls, _ := s.repo.ListPlaylists(ctx, wsID)
	tpls, _ := s.repo.ListTemplates(ctx, wsID)
	scheds, _ := s.repo.ListTemplateSchedules(ctx, wsID)
	ovs, _ := s.repo.ListZoneOverrides(ctx, wsID)
	return map[string]any{
		"workspace_id":       wsID,
		"devices_total":      visibleTotal,
		"devices_online":     online,
		"groups_count":       len(groups),
		"active_media_count": len(media),
		"playlists_count":    len(pls),
		"templates_count":    len(tpls),
		"template_schedules": len(scheds),
		"zone_overrides":     len(ovs),
	}, nil
}

func sanitizeDeviceForAgent(d db.Device) map[string]any {
	tags := make([]string, len(d.Tags))
	for i, t := range d.Tags {
		tags[i] = sanitizeUntrustedText(t)
	}
	return map[string]any{
		"id":                d.ID,
		"name":              sanitizeUntrustedText(d.Name),
		"group_id":          d.GroupID,
		"template_id":       d.TemplateID,
		"status":            d.Status,
		"resolution":        d.Resolution,
		"tags":              tags,
		"assignment_locked": d.AssignmentLocked,
		"location_label":    sanitizeUntrustedText(d.LocationLabel),
	}
}

func sanitizeMediaForAgent(m db.MediaAsset) map[string]any {
	tags := make([]string, len(m.Tags))
	for i, t := range m.Tags {
		tags[i] = sanitizeUntrustedText(t)
	}
	return map[string]any{
		"id":              m.ID,
		"filename":        sanitizeUntrustedText(m.Filename),
		"mime_type":       m.MimeType,
		"duration_ms":     m.DurationMs,
		"tags":            tags,
		"approval_status": m.ApprovalStatus,
		"valid_from":      m.ValidFrom,
		"expires_at":      m.ExpiresAt,
	}
}

func (s *Server) readMCPResource(ctx context.Context, agent *db.AgentIdentity, uri string) (any, error) {
	wsID := agent.WorkspaceID
	switch uri {
	case "whysignage://workspace/summary":
		sum, err := s.buildWorkspacePalinsestoSummaryForAgent(ctx, agent)
		if err != nil {
			return nil, err
		}
		return wrapUntrustedResource("summary", sum), nil
	case "whysignage://devices":
		devs, err := s.repo.ListDevices(ctx, wsID)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0, len(devs))
		for _, d := range devs {
			if !isDeviceVisibleToAgent(agent, d) {
				continue
			}
			out = append(out, sanitizeDeviceForAgent(d))
		}
		return wrapUntrustedResource("devices", out), nil
	case "whysignage://groups":
		groups, err := s.repo.ListGroups(ctx, wsID)
		if err != nil {
			return nil, err
		}
		if len(agent.AllowedGroupIDs) > 0 {
			filtered := make([]db.DeviceGroup, 0, len(groups))
			for _, g := range groups {
				if slices.Contains(agent.AllowedGroupIDs, g.ID) {
					filtered = append(filtered, g)
				}
			}
			groups = filtered
		}
		return wrapUntrustedResource("groups", groups), nil
	case "whysignage://media":
		media, err := s.repo.ListMediaAssetsWithOptions(ctx, wsID, false)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0, len(media))
		for _, m := range media {
			out = append(out, sanitizeMediaForAgent(m))
		}
		return wrapUntrustedResource("media", out), nil
	case "whysignage://playlists":
		pls, err := s.repo.ListPlaylists(ctx, wsID)
		if err != nil {
			return nil, err
		}
		return wrapUntrustedResource("playlists", pls), nil
	case "whysignage://templates":
		tpls, err := s.repo.ListTemplates(ctx, wsID)
		if err != nil {
			return nil, err
		}
		return wrapUntrustedResource("templates", tpls), nil
	case "whysignage://schedules":
		scheds, err := s.repo.ListTemplateSchedules(ctx, wsID)
		if err != nil {
			return nil, err
		}
		return wrapUntrustedResource("schedules", scheds), nil
	case "whysignage://overrides":
		ovs, err := s.repo.ListZoneOverrides(ctx, wsID)
		if err != nil {
			return nil, err
		}
		return wrapUntrustedResource("overrides", ovs), nil
	case "whysignage://changesets":
		items, err := s.repo.ListAgentChangeSets(ctx, wsID, 50)
		if err != nil {
			return nil, err
		}
		own := make([]db.AgentChangeSet, 0, len(items))
		for _, it := range items {
			if it.AgentID == agent.ID {
				own = append(own, it)
			}
		}
		return map[string]any{"changesets": own}, nil
	case "whysignage://plugins/catalog":
		return s.buildPluginsCatalogResource(ctx, wsID)
	case "whysignage://analytics/proof-of-play/summary":
		return s.buildProofOfPlaySummaryResourceForAgent(ctx, agent)
	}

	if id, ok := strings.CutPrefix(uri, "whysignage://playlists/"); ok {
		pl, err := s.repo.GetPlaylist(ctx, id)
		if err != nil || pl.WorkspaceID != wsID {
			return nil, fmt.Errorf("playlist not found: %s", id)
		}
		return wrapUntrustedResource("playlist", pl), nil
	}
	if id, ok := strings.CutPrefix(uri, "whysignage://templates/"); ok {
		tpl, err := s.repo.GetTemplate(ctx, id)
		if err != nil || tpl.WorkspaceID != wsID {
			return nil, fmt.Errorf("template not found: %s", id)
		}
		return wrapUntrustedResource("template", tpl), nil
	}
	if rest, ok := strings.CutPrefix(uri, "whysignage://devices/"); ok {
		if devID, isCap := strings.CutSuffix(rest, "/capabilities"); isCap && devID != "" {
			return s.buildDeviceCapabilitiesResourceForAgent(ctx, agent, devID)
		}
		if devID, isSched := strings.CutSuffix(rest, "/schedule"); isSched && devID != "" {
			return s.buildDeviceScheduleResourceForAgent(ctx, agent, devID)
		}
		dev, err := s.repo.GetDevice(ctx, rest)
		if err != nil || dev.WorkspaceID != wsID {
			return nil, fmt.Errorf("device not found: %s", rest)
		}
		if !isDeviceVisibleToAgent(agent, *dev) {
			return nil, fmt.Errorf("blast_radius_tag_denied: device %s is outside agent allowed tags/groups", rest)
		}
		return wrapUntrustedResource("device", sanitizeDeviceForAgent(*dev)), nil
	}
	if id, ok := strings.CutPrefix(uri, "whysignage://changesets/"); ok {
		cs, err := s.repo.GetAgentChangeSet(ctx, id)
		if err != nil || cs.WorkspaceID != wsID || cs.AgentID != agent.ID {
			return nil, fmt.Errorf("changeset not found: %s", id)
		}
		return cs, nil
	}
	return nil, fmt.Errorf("unknown resource uri: %s", uri)
}

func (s *Server) persistA2ATask(ctx context.Context, rec *a2aTaskRecord) {
	s.agentRuntime.saveTask(rec)
	shRaw, _ := json.Marshal(rec.StatusHistory)
	hRaw, _ := json.Marshal(rec.History)
	aRaw, _ := json.Marshal(rec.Artifacts)
	_ = s.repo.SaveAgentA2ATask(ctx, &db.AgentA2ATask{
		ID:                rec.ID,
		ContextID:         rec.ContextID,
		WorkspaceID:       rec.WorkspaceID,
		AgentID:           rec.AgentID,
		ChangesetID:       rec.ChangesetID,
		DraftID:           rec.DraftID,
		State:             rec.Status.State,
		Message:           rec.Status.Message,
		IntentReason:      rec.IntentReason,
		StatusHistoryJSON: string(shRaw),
		HistoryJSON:       string(hRaw),
		ArtifactsJSON:     string(aRaw),
	})
}

func (s *Server) loadA2ATask(ctx context.Context, id, workspaceID string) (*a2aTaskRecord, bool) {
	if rec, ok := s.agentRuntime.getTask(id, workspaceID); ok {
		return rec, true
	}
	row, err := s.repo.GetAgentA2ATask(ctx, workspaceID, id)
	if err != nil || row == nil {
		return nil, false
	}
	rec := &a2aTaskRecord{
		ID:           row.ID,
		ContextID:    row.ContextID,
		WorkspaceID:  row.WorkspaceID,
		AgentID:      row.AgentID,
		ChangesetID:  row.ChangesetID,
		DraftID:      row.DraftID,
		IntentReason: row.IntentReason,
		Status:       a2aTaskStatus{State: row.State, Message: row.Message, Timestamp: row.UpdatedAt},
	}
	_ = json.Unmarshal([]byte(row.StatusHistoryJSON), &rec.StatusHistory)
	_ = json.Unmarshal([]byte(row.HistoryJSON), &rec.History)
	_ = json.Unmarshal([]byte(row.ArtifactsJSON), &rec.Artifacts)
	return rec, true
}

func (rec *a2aTaskRecord) transition(state, msg string) {
	st := a2aTaskStatus{State: state, Message: msg, Timestamp: time.Now().UTC().Format(time.RFC3339)}
	rec.Status = st
	rec.StatusHistory = append(rec.StatusHistory, st)
	rec.UpdatedAt = time.Now().UTC()
}

func (s *Server) handleA2APost(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	body, err := readLimitedBody(r)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
		return
	}
	agent, authErr := s.authenticateAgentRequest(r, body)
	if authErr != nil {
		s.writeAgentAuthFailure(w, r, authErr)
		return
	}
	if !s.requireEntitlement(w, r, agent.WorkspaceID, "ai-agents:a2a_killswitch_and_audit_10y") {
		return
	}

	var req jsonRPCRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, jsonRPCResponse{JSONRPC: "2.0", Error: &jsonRPCError{Code: -32700, Message: "parse error"}})
		return
	}

	switch req.Method {
	case "tasks/send":
		var params struct {
			ID        string     `json:"id"`
			ContextID string     `json:"contextId"`
			Async     bool       `json:"async"`
			Message   a2aMessage `json:"message"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeJSON(w, http.StatusOK, jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32602, Message: "invalid tasks/send params"}})
			return
		}
		taskID := strings.TrimSpace(params.ID)
		if taskID == "" {
			taskID = "a2a-" + uuid.NewString()[:8]
		}
		rec := &a2aTaskRecord{
			ID:          taskID,
			ContextID:   params.ContextID,
			WorkspaceID: agent.WorkspaceID,
			AgentID:     agent.ID,
			History:     []a2aMessage{params.Message},
			CreatedAt:   time.Now().UTC(),
			UpdatedAt:   time.Now().UTC(),
		}
		rec.transition("submitted", "Task accepted by WhySignage A2A orchestrator")

		var actionData struct {
			Action         string              `json:"action"`
			Async          bool                `json:"async"`
			Title          string              `json:"title"`
			Rationale      string              `json:"rationale"`
			IntentReason   string              `json:"intent_reason"`
			IdempotencyKey string              `json:"idempotency_key"`
			Operations     []db.AgentOperation `json:"operations"`
			ChangesetID    string              `json:"changeset_id"`
			Payload        json.RawMessage     `json:"payload"`
		}
		var rawDataPart []byte
		for _, part := range params.Message.Parts {
			if part.Data != nil {
				rawDataPart, _ = json.Marshal(part.Data)
				_ = json.Unmarshal(rawDataPart, &actionData)
				break
			}
		}
		if actionData.Action == "" {
			actionData.Action = "inspect"
		}
		isAsync := params.Async || actionData.Async
		effectiveReason := strings.TrimSpace(actionData.IntentReason)
		if effectiveReason == "" {
			effectiveReason = strings.TrimSpace(actionData.Rationale)
		}
		rec.IntentReason = effectiveReason

		if cat, denied := isHardDenylistedAgentOperation(actionData.Action); denied {
			reason := fmt.Sprintf("agent_denylist_forbidden: action %q permanently forbidden (%s)", actionData.Action, cat)
			rec.transition("failed", reason)
			s.persistA2ATask(r.Context(), rec)
			s.logAgentAction(r.Context(), agent, rec.ID, "a2a", "tasks/send:"+actionData.Action, "", "denied", reason, 0, started)
			writeJSON(w, http.StatusOK, jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: rec})
			return
		}

		executeTask := func(execCtx context.Context, taskRec *a2aTaskRecord) (string, string, int) {
			taskRec.transition("working", "Processing A2A action "+actionData.Action)
			s.persistA2ATask(execCtx, taskRec)

			decision := "allowed"
			reason := ""
			affected := 0

			switch actionData.Action {
			case "inspect":
				if !hasAgentScope(agent, "palinsesto:read", "read:devices") {
					decision, reason = "denied", "missing scope: palinsesto:read"
					taskRec.transition("failed", reason)
				} else if sum, err := s.buildWorkspacePalinsestoSummaryForAgent(execCtx, agent); err != nil {
					decision, reason = "error", err.Error()
					taskRec.transition("failed", reason)
				} else {
					taskRec.transition("completed", "Workspace palinsesto summary ready")
					taskRec.Artifacts = []a2aArtifact{{Name: "palinsesto_summary", Parts: []a2aPart{{Type: "data", Data: wrapUntrustedResource("summary", sum)}}}}
				}

			case "simulate":
				if !hasAgentScope(agent, "palinsesto:simulate", "palinsesto:read", "palinsesto:stage", "palinsesto:write") {
					decision, reason = "denied", "missing scope: palinsesto:simulate"
					taskRec.transition("failed", reason)
				} else if texts, sErr := validateAgentRawJSONSafety(rawDataPart); sErr != nil {
					s.recordAgentValidationFailure(execCtx, agent, sErr.Error())
					decision, reason = "error", sErr.Error()
					taskRec.transition("failed", reason)
				} else if modErr := s.moderateAgentTexts(execCtx, agent.WorkspaceID, agent.ID, texts); modErr != nil {
					s.recordAgentValidationFailure(execCtx, agent, modErr.Error())
					decision, reason = "error", modErr.Error()
					taskRec.transition("failed", reason)
				} else if sim, err := s.simulatePalinsestoPlan(execCtx, agent, actionData.Title, effectiveReason, actionData.Operations); err != nil {
					decision, reason = "error", err.Error()
					taskRec.transition("failed", reason)
				} else {
					affected = sim.AffectedDevices
					if !sim.BlastRadiusOK {
						decision = "denied"
					}
					taskRec.transition("completed", fmt.Sprintf("Simulated %d operations across %d devices", len(sim.Diffs), sim.AffectedDevices))
					taskRec.Artifacts = []a2aArtifact{{Name: "simulation", Parts: []a2aPart{{Type: "data", Data: structToMap(sim)}}}}
				}

			case "create_slide", "update_playlist", "assign_plugin":
				payloadBytes := actionData.Payload
				if len(payloadBytes) == 0 {
					var flat map[string]any
					_ = json.Unmarshal(rawDataPart, &flat)
					delete(flat, "action")
					delete(flat, "async")
					payloadBytes, _ = json.Marshal(flat)
				}
				res, _, _, dErr := s.submitAgentDeclarativeDraft(execCtx, agent, "a2a", actionData.Action, payloadBytes)
				if dErr != nil {
					decision, reason = "denied", dErr.Error()
					taskRec.transition("failed", reason)
					break
				}
				taskRec.ChangesetID = res.ChangesetID
				taskRec.DraftID = res.DraftID
				if res.Simulation != nil {
					affected = res.Simulation.AffectedDevices
				}
				if res.Status == "pending_approval" {
					decision = "pending_approval"
					taskRec.transition("input-required", fmt.Sprintf("Draft %s awaiting human approval (approval_id=%s)", res.DraftID, res.ApprovalRequestID))
				} else {
					taskRec.transition("completed", "Action completed ("+res.Status+")")
				}
				taskRec.Artifacts = []a2aArtifact{{Name: "draft", Parts: []a2aPart{{Type: "data", Data: structToMap(res)}}}}

			case "stage_and_commit":
				texts, sErr := validateAgentRawJSONSafety(rawDataPart)
				if sErr != nil {
					s.recordAgentValidationFailure(execCtx, agent, sErr.Error())
					decision, reason = "error", sErr.Error()
					taskRec.transition("failed", reason)
					break
				}
				if modErr := s.moderateAgentTexts(execCtx, agent.WorkspaceID, agent.ID, texts); modErr != nil {
					s.recordAgentValidationFailure(execCtx, agent, modErr.Error())
					decision, reason = "error", modErr.Error()
					taskRec.transition("failed", reason)
					break
				}
				if _, rErr := validateIntentReason(effectiveReason); rErr != nil {
					s.recordAgentValidationFailure(execCtx, agent, rErr.Error())
					decision, reason = "error", rErr.Error()
					taskRec.transition("failed", reason)
					break
				}
				if err := s.enforceAgentHourlyMutationLimit(execCtx, agent); err != nil {
					decision, reason = "denied", err.Error()
					taskRec.transition("failed", reason)
					break
				}
				if strings.TrimSpace(actionData.Title) == "" {
					actionData.Title = "A2A palinsesto task"
				}
				cs, sim, err := s.stageAgentChangeSet(execCtx, agent, "a2a", actionData.IdempotencyKey, actionData.Title, effectiveReason, actionData.Operations)
				if err != nil {
					decision, reason = "denied", err.Error()
					taskRec.transition("failed", reason)
					break
				}
				taskRec.ChangesetID = cs.ID
				taskRec.DraftID = cs.DraftID
				if !sim.Valid {
					decision, reason = "denied", cs.ErrorMessage
					taskRec.transition("failed", cs.ErrorMessage)
					taskRec.Artifacts = []a2aArtifact{{Name: "simulation", Parts: []a2aPart{{Type: "data", Data: structToMap(sim)}}}}
					break
				}
				csCommitted, simCommitted, ar, cErr := s.commitAgentChangeSet(execCtx, agent, cs.ID)
				if simCommitted != nil {
					affected = simCommitted.AffectedDevices
				}
				if cErr != nil {
					decision, reason = "denied", cErr.Error()
					taskRec.transition("failed", reason)
					break
				}
				taskRec.ChangesetID = csCommitted.ID
				taskRec.DraftID = csCommitted.DraftID
				if csCommitted.Status == "pending_approval" {
					decision = "pending_approval"
					msg := "Human governance approval required before committing palinsesto changeset"
					if ar != nil {
						msg += " (approval_id=" + ar.ID + ")"
					}
					taskRec.transition("input-required", msg)
				} else {
					taskRec.transition("completed", "Palinsesto changeset committed")
				}
				taskRec.Artifacts = []a2aArtifact{{
					Name: "changeset",
					Parts: []a2aPart{{Type: "data", Data: map[string]any{
						"draft_id":         csCommitted.DraftID,
						"changeset":        csCommitted,
						"simulation":       simCommitted,
						"approval_request": ar,
					}}},
				}}

			case "rollback":
				if !hasAgentScope(agent, "palinsesto:rollback") {
					decision, reason = "denied", "missing scope: palinsesto:rollback"
					taskRec.transition("failed", reason)
				} else if cs, ar, err := s.agentRollbackChangeSet(execCtx, agent, "a2a", actionData.ChangesetID, effectiveReason); err != nil {
					decision, reason = "denied", err.Error()
					taskRec.transition("failed", reason)
				} else if ar != nil {
					taskRec.ChangesetID = cs.ID
					taskRec.DraftID = cs.DraftID
					affected = cs.AffectedDevices
					decision = "pending_approval"
					taskRec.transition("input-required", fmt.Sprintf("Rollback of changeset %s awaiting human approval (approval_id=%s)", cs.ID, ar.ID))
					taskRec.Artifacts = []a2aArtifact{{Name: "rollback_request", Parts: []a2aPart{{Type: "data", Data: map[string]any{"changeset": cs, "approval_request": ar}}}}}
				} else {
					taskRec.ChangesetID = cs.ID
					taskRec.DraftID = cs.DraftID
					affected = cs.AffectedDevices
					taskRec.transition("completed", "Changeset rolled back")
					taskRec.Artifacts = []a2aArtifact{{Name: "changeset", Parts: []a2aPart{{Type: "data", Data: structToMap(cs)}}}}
				}

			default:
				decision, reason = "error", fmt.Sprintf("unsupported a2a action %q", actionData.Action)
				taskRec.transition("failed", reason)
			}

			s.persistA2ATask(execCtx, taskRec)
			s.logAgentAction(execCtx, agent, taskRec.ID, "a2a", "tasks/send:"+actionData.Action, taskRec.ChangesetID, decision, reason, affected, started)
			return decision, reason, affected
		}

		if isAsync {
			s.persistA2ATask(r.Context(), rec)
			cp := *rec
			go func() {
				bgCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				executeTask(bgCtx, &cp)
			}()
			writeJSON(w, http.StatusOK, jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: rec})
			return
		}

		executeTask(r.Context(), rec)
		writeJSON(w, http.StatusOK, jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: rec})

	case "tasks/get":
		var params struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.ID) == "" {
			writeJSON(w, http.StatusOK, jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32602, Message: "task id required"}})
			return
		}
		rec, ok := s.loadA2ATask(r.Context(), params.ID, agent.WorkspaceID)
		if !ok {
			writeJSON(w, http.StatusOK, jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32004, Message: "task not found"}})
			return
		}
		if rec.ChangesetID != "" {
			if cs, err := s.repo.GetAgentChangeSet(r.Context(), rec.ChangesetID); err == nil {
				switch cs.Status {
				case "committed":
					if rec.Status.State != "completed" {
						rec.transition("completed", "Approved and committed")
						s.persistA2ATask(r.Context(), rec)
					}
				case "rejected", "failed":
					if rec.Status.State != "failed" {
						rec.transition("failed", "Changeset "+cs.Status)
						s.persistA2ATask(r.Context(), rec)
					}
				case "rolled_back":
					if rec.Status.State != "completed" {
						rec.transition("completed", "Changeset rolled back")
						s.persistA2ATask(r.Context(), rec)
					}
				}
			}
		}
		writeJSON(w, http.StatusOK, jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: rec})

	case "tasks/cancel":
		var params struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.ID) == "" {
			writeJSON(w, http.StatusOK, jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32602, Message: "task id required"}})
			return
		}
		rec, ok := s.loadA2ATask(r.Context(), params.ID, agent.WorkspaceID)
		if !ok {
			writeJSON(w, http.StatusOK, jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32004, Message: "task not found"}})
			return
		}
		rec.transition("canceled", "Canceled by peer agent")
		s.persistA2ATask(r.Context(), rec)
		writeJSON(w, http.StatusOK, jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: rec})

	default:
		writeJSON(w, http.StatusOK, jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}})
	}
}

func structToMap(v any) map[string]any {
	raw, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

func mcpToolCatalog() []map[string]any {
	ro := map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	mut := map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": false}
	stageAnn := map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	emptyObj := map[string]any{"type": "object", "properties": map[string]any{}}
	opsSchema := map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"type":   map[string]any{"type": "string", "description": "Operation type: playlist.create | playlist.update_items | playlist.delete | template.upsert_zone_playlist | template_schedule.upsert | template_schedule.delete | zone_override.upsert | zone_override.delete | device.assign_template"},
				"params": map[string]any{"type": "object"},
			},
			"required": []string{"type", "params"},
		},
	}

	return []map[string]any{
		{"name": "palinsesto_get_summary", "description": "Get current workspace palinsesto overview counts.", "inputSchema": emptyObj, "annotations": ro},
		{"name": "palinsesto_list_devices", "description": "List display devices filtered optionally by group_id, tag_expr, or online/offline status.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"group_id": map[string]any{"type": "string"}, "tag_expr": map[string]any{"type": "string"}, "status": map[string]any{"type": "string"}}}, "annotations": ro},
		{"name": "palinsesto_list_media", "description": "List non-archived media assets ready for palinsesto scheduling.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"tag": map[string]any{"type": "string"}, "approved_only": map[string]any{"type": "boolean"}}}, "annotations": ro},
		{"name": "palinsesto_list_playlists", "description": "List all workspace playlists and items.", "inputSchema": emptyObj, "annotations": ro},
		{"name": "palinsesto_list_templates", "description": "List screen layout templates and zones.", "inputSchema": emptyObj, "annotations": ro},
		{"name": "palinsesto_list_schedules", "description": "List all dayparting template schedules and timed zone overrides.", "inputSchema": emptyObj, "annotations": ro},
		{"name": "palinsesto_simulate_plan", "description": "Dry-run a list of palinsesto operations, checking media validity, schedule conflicts, and blast-radius limits.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"title": map[string]any{"type": "string"}, "rationale": map[string]any{"type": "string"}, "operations": opsSchema}, "required": []string{"operations"}}, "annotations": ro},
		{"name": "palinsesto_stage_changeset", "description": "Persist and simulate an idempotent staged changeset before committing.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"idempotency_key": map[string]any{"type": "string"}, "title": map[string]any{"type": "string"}, "rationale": map[string]any{"type": "string"}, "operations": opsSchema}, "required": []string{"title", "operations"}}, "annotations": stageAnn},
		{"name": "palinsesto_commit_changeset", "description": "Commit a staged changeset atomically or escalate to human Approval Governance according to policy.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"changeset_id": map[string]any{"type": "string"}}, "required": []string{"changeset_id"}}, "annotations": mut},
		{"name": "palinsesto_rollback_changeset", "description": "Atomically restore workspace playlists, templates, schedules, overrides, and device assignments to their pre-commit snapshot.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"changeset_id": map[string]any{"type": "string"}}, "required": []string{"changeset_id"}}, "annotations": mut},
		{"name": "palinsesto_list_changesets", "description": "List recent agent changesets and their status.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"limit": map[string]any{"type": "integer"}}}, "annotations": ro},
		{"name": "create_slide", "description": "Create a strict declarative slide Draft on pre-approved presets with Visual Dry-Run PNG preview (Draft-Only HITL by default).", "inputSchema": map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{"intent_reason": map[string]any{"type": "string", "minLength": 10}, "title": map[string]any{"type": "string"}, "template_preset": map[string]any{"type": "string", "enum": []string{"promo_card", "price_board", "announcement", "event_poster", "kpi_metric", "qr_cta"}}, "headline": map[string]any{"type": "string"}, "subheadline": map[string]any{"type": "string"}, "body": map[string]any{"type": "string"}, "price_badge": map[string]any{"type": "string"}, "cta_label": map[string]any{"type": "string"}, "qr_url": map[string]any{"type": "string"}, "accent_color": map[string]any{"type": "string"}, "duration_ms": map[string]any{"type": "integer"}, "target_playlist_id": map[string]any{"type": "string"}, "target_template_id": map[string]any{"type": "string"}, "target_zone_id": map[string]any{"type": "string"}, "target_device_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "target_tags": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "dry_run": map[string]any{"type": "boolean"}}, "required": []string{"intent_reason", "headline"}}, "annotations": stageAnn},
		{"name": "update_playlist", "description": "Propose a capability-checked declarative playlist Draft with Visual Dry-Run PNG preview (Draft-Only HITL by default).", "inputSchema": map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{"intent_reason": map[string]any{"type": "string", "minLength": 10}, "playlist_id": map[string]any{"type": "string"}, "name": map[string]any{"type": "string"}, "items": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}, "target_tags": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "dry_run": map[string]any{"type": "boolean"}}, "required": []string{"intent_reason", "playlist_id", "items"}}, "annotations": stageAnn},
		{"name": "assign_plugin", "description": "Propose a scoped plugin assignment Draft validated against Easy/Pro declarative schemas and allowed_plugins policy.", "inputSchema": map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{"intent_reason": map[string]any{"type": "string", "minLength": 10}, "plugin_id": map[string]any{"type": "string"}, "template_id": map[string]any{"type": "string"}, "zone_id": map[string]any{"type": "string"}, "mode": map[string]any{"type": "string", "enum": []string{"easy", "pro"}}, "config": map[string]any{"type": "object"}, "target_device_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "target_tags": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "dry_run": map[string]any{"type": "boolean"}}, "required": []string{"intent_reason", "plugin_id", "template_id", "zone_id", "config"}}, "annotations": stageAnn},
	}
}

func mcpStaticResources() []map[string]any {
	return []map[string]any{
		{"uri": "whysignage://workspace/summary", "name": "Workspace Palinsesto Summary", "mimeType": "application/json"},
		{"uri": "whysignage://devices", "name": "Devices", "mimeType": "application/json"},
		{"uri": "whysignage://groups", "name": "Device Groups", "mimeType": "application/json"},
		{"uri": "whysignage://media", "name": "Media Library", "mimeType": "application/json"},
		{"uri": "whysignage://playlists", "name": "Playlists", "mimeType": "application/json"},
		{"uri": "whysignage://templates", "name": "Templates", "mimeType": "application/json"},
		{"uri": "whysignage://schedules", "name": "Template Schedules", "mimeType": "application/json"},
		{"uri": "whysignage://overrides", "name": "Zone Overrides", "mimeType": "application/json"},
		{"uri": "whysignage://changesets", "name": "Agent ChangeSets", "mimeType": "application/json"},
		{"uri": "whysignage://plugins/catalog", "name": "Plugins Catalog (Easy/Pro Schemas & Entitlements)", "mimeType": "application/json"},
		{"uri": "whysignage://analytics/proof-of-play/summary", "name": "Proof-of-Play & DOOH Summary", "mimeType": "application/json"},
	}
}

func mcpResourceTemplates() []map[string]any {
	return []map[string]any{
		{"uriTemplate": "whysignage://playlists/{id}", "name": "Playlist by ID", "mimeType": "application/json"},
		{"uriTemplate": "whysignage://templates/{id}", "name": "Template by ID", "mimeType": "application/json"},
		{"uriTemplate": "whysignage://devices/{id}", "name": "Device by ID", "mimeType": "application/json"},
		{"uriTemplate": "whysignage://devices/{id}/capabilities", "name": "Device Hardware & Codec Capabilities", "mimeType": "application/json"},
		{"uriTemplate": "whysignage://devices/{id}/schedule", "name": "Device Active Schedule & Online Status", "mimeType": "application/json"},
		{"uriTemplate": "whysignage://changesets/{id}", "name": "Agent ChangeSet by ID", "mimeType": "application/json"},
	}
}

func mcpPromptCatalog() []map[string]any {
	return []map[string]any{
		{"name": "plan_dayparting_palinsesto", "description": "Safely create playlists and dayparting template schedules via Simulate -> Stage -> Commit.", "arguments": []map[string]any{{"name": "goal", "required": true}}},
		{"name": "plan_emergency_override", "description": "Deploy a scoped temporary zone override without disrupting base playlists.", "arguments": []map[string]any{{"name": "target", "required": true}, {"name": "media_id", "required": false}}},
		{"name": "audit_palinsesto_conflicts", "description": "Inspect schedules, overrides, and expired media for conflicts.", "arguments": []map[string]any{}},
	}
}

func buildMCPPrompt(name string, args map[string]string) (map[string]any, bool) {
	goal := sanitizeUntrustedText(args["goal"])
	target := sanitizeUntrustedText(args["target"])
	var text string
	switch name {
	case "plan_dayparting_palinsesto":
		text = fmt.Sprintf("Goal: %s. Step 1: Read whysignage://media (approved only), whysignage://templates, whysignage://devices. Step 2: Run palinsesto_simulate_plan verifying valid=true, zero conflicts, and blast_radius_ok=true. Step 3: Stage with an idempotency_key using palinsesto_stage_changeset, then commit via palinsesto_commit_changeset.", goal)
	case "plan_emergency_override":
		text = fmt.Sprintf("Target: %s. Inspect whysignage://devices and whysignage://schedules first. Propose a zone_override.upsert with narrow target_device_ids or target_tag_expr, simulate blast radius, stage with idempotency_key, and commit.", target)
	case "audit_palinsesto_conflicts":
		text = "Read whysignage://schedules, whysignage://overrides, and whysignage://media. Report overlapping same-priority schedules and expired assets still in playlists."
	default:
		return nil, false
	}
	return map[string]any{
		"description": name,
		"messages": []map[string]any{
			{
				"role": "user",
				"content": map[string]any{
					"type": "text",
					"text": text,
				},
			},
		},
	}, true
}
