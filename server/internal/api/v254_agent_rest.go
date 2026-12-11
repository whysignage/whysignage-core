package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/whysignage/whysignage-core/pkg/tagexpr"
)

func (s *Server) handleAgentRESTListDevices(w http.ResponseWriter, r *http.Request) {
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
	if !s.requireEntitlement(w, r, agent.WorkspaceID, "ai-agents:cli_and_openapi") {
		return
	}
	if !hasAgentScope(agent, "read:devices", "palinsesto:read") {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "missing_scope", "msg": "missing scope: read:devices"})
		return
	}
	tagFilter := strings.TrimSpace(r.URL.Query().Get("tag_expr"))
	if err := tagexpr.Validate(tagFilter); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "invalid_tag_expr", "msg": err.Error()})
		return
	}
	devs, err := s.repo.ListDevices(r.Context(), agent.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(devs))
	for _, d := range devs {
		if !isDeviceVisibleToAgent(agent, d) {
			continue
		}
		if tagFilter != "" {
			ok, mErr := tagexpr.Matches(tagFilter, d.Tags)
			if mErr != nil || !ok {
				continue
			}
		}
		out = append(out, sanitizeDeviceForAgent(d))
	}
	writeJSON(w, http.StatusOK, wrapUntrustedResource("devices", out))
}

func (s *Server) handleAgentRESTDeviceCapabilities(w http.ResponseWriter, r *http.Request) {
	agent, authErr := s.authenticateAgentRequest(r, nil)
	if authErr != nil {
		s.writeAgentAuthFailure(w, r, authErr)
		return
	}
	if !s.requireEntitlement(w, r, agent.WorkspaceID, "ai-agents:cli_and_openapi") {
		return
	}
	if !hasAgentScope(agent, "read:capabilities", "read:devices", "palinsesto:read") {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "missing_scope", "msg": "missing scope: read:capabilities"})
		return
	}
	payload, err := s.buildDeviceCapabilitiesResourceForAgent(r.Context(), agent, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, errAgentDeviceOutOfScope) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "blast_radius_tag_denied", "msg": err.Error()})
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not_found", "msg": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleAgentRESTDeviceSchedule(w http.ResponseWriter, r *http.Request) {
	agent, authErr := s.authenticateAgentRequest(r, nil)
	if authErr != nil {
		s.writeAgentAuthFailure(w, r, authErr)
		return
	}
	if !s.requireEntitlement(w, r, agent.WorkspaceID, "ai-agents:cli_and_openapi") {
		return
	}
	if !hasAgentScope(agent, "read:schedules", "read:devices", "palinsesto:read") {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "missing_scope", "msg": "missing scope: read:schedules"})
		return
	}
	payload, err := s.buildDeviceScheduleResourceForAgent(r.Context(), agent, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, errAgentDeviceOutOfScope) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "blast_radius_tag_denied", "msg": err.Error()})
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not_found", "msg": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleAgentRESTPluginsCatalog(w http.ResponseWriter, r *http.Request) {
	agent, authErr := s.authenticateAgentRequest(r, nil)
	if authErr != nil {
		s.writeAgentAuthFailure(w, r, authErr)
		return
	}
	if !s.requireEntitlement(w, r, agent.WorkspaceID, "ai-agents:cli_and_openapi") {
		return
	}
	if !hasAgentScope(agent, "read:plugins", "read:capabilities", "palinsesto:read") {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "missing_scope", "msg": "missing scope: read:plugins"})
		return
	}
	payload, err := s.buildPluginsCatalogResource(r.Context(), agent.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleAgentRESTListPlaylists(w http.ResponseWriter, r *http.Request) {
	agent, authErr := s.authenticateAgentRequest(r, nil)
	if authErr != nil {
		s.writeAgentAuthFailure(w, r, authErr)
		return
	}
	if !s.requireEntitlement(w, r, agent.WorkspaceID, "ai-agents:cli_and_openapi") {
		return
	}
	if !hasAgentScope(agent, "read:devices", "draft:playlists", "palinsesto:read") {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "missing_scope", "msg": "missing scope: palinsesto:read"})
		return
	}
	pls, err := s.repo.ListPlaylists(r.Context(), agent.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, wrapUntrustedResource("playlists", pls))
}

func (s *Server) handleAgentRESTListTemplates(w http.ResponseWriter, r *http.Request) {
	agent, authErr := s.authenticateAgentRequest(r, nil)
	if authErr != nil {
		s.writeAgentAuthFailure(w, r, authErr)
		return
	}
	if !s.requireEntitlement(w, r, agent.WorkspaceID, "ai-agents:cli_and_openapi") {
		return
	}
	if !hasAgentScope(agent, "read:devices", "draft:playlists", "palinsesto:read") {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "missing_scope", "msg": "missing scope: palinsesto:read"})
		return
	}
	tpls, err := s.repo.ListTemplates(r.Context(), agent.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, wrapUntrustedResource("templates", tpls))
}

func (s *Server) handleAgentRESTProofOfPlaySummary(w http.ResponseWriter, r *http.Request) {
	agent, authErr := s.authenticateAgentRequest(r, nil)
	if authErr != nil {
		s.writeAgentAuthFailure(w, r, authErr)
		return
	}
	if !s.requireEntitlement(w, r, agent.WorkspaceID, "ai-agents:cli_and_openapi") {
		return
	}
	if !hasAgentScope(agent, "read:analytics", "palinsesto:read") {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "missing_scope", "msg": "missing scope: read:analytics"})
		return
	}
	payload, err := s.buildProofOfPlaySummaryResourceForAgent(r.Context(), agent)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleAgentRESTCreateDraft(w http.ResponseWriter, r *http.Request) {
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
	if !s.requireEntitlement(w, r, agent.WorkspaceID, "ai-agents:cli_and_openapi") {
		return
	}
	var env struct {
		Action  string          `json:"action"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := decodeStrictJSON(body, &env); err != nil {
		s.recordAgentValidationFailure(r.Context(), agent, err.Error())
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "schema_validation_failed", "msg": err.Error()})
		return
	}
	res, status, code, submitErr := s.submitAgentDeclarativeDraft(r.Context(), agent, "cli", env.Action, env.Payload)
	if submitErr != nil {
		writeJSON(w, status, map[string]any{
			"error":      code,
			"msg":        submitErr.Error(),
			"simulation": func() any { if res != nil { return res.Simulation }; return nil }(),
		})
		return
	}
	writeJSON(w, status, res)
}

func (s *Server) handleAgentRESTGetDraft(w http.ResponseWriter, r *http.Request) {
	agent, authErr := s.authenticateAgentRequest(r, nil)
	if authErr != nil {
		s.writeAgentAuthFailure(w, r, authErr)
		return
	}
	if !s.requireEntitlement(w, r, agent.WorkspaceID, "ai-agents:cli_and_openapi") {
		return
	}
	cs, err := s.repo.GetAgentChangeSetByDraftID(r.Context(), agent.WorkspaceID, r.PathValue("draft_id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not_found", "msg": "draft not found"})
		return
	}
	if cs.AgentID != agent.ID {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden", "msg": "draft belongs to another agent"})
		return
	}
	writeJSON(w, http.StatusOK, cs)
}
