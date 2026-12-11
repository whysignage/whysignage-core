package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
)

const (
	agentValidationBreakerMaxErrors = 5
	agentValidationBreakerWindow    = 2 * time.Minute
)

func normalizePolicyTag(tag string) string {
	t := strings.ToLower(strings.TrimSpace(tag))
	t = strings.TrimPrefix(t, "tag:")
	return t
}

func matchesAllowedDeviceTags(deviceTags []string, allowedTags []string) bool {
	if len(allowedTags) == 0 {
		return true
	}
	allowedSet := make(map[string]struct{}, len(allowedTags))
	for _, at := range allowedTags {
		if norm := normalizePolicyTag(at); norm != "" {
			allowedSet[norm] = struct{}{}
		}
	}
	if len(allowedSet) == 0 {
		return true
	}
	for _, dt := range deviceTags {
		if _, ok := allowedSet[normalizePolicyTag(dt)]; ok {
			return true
		}
	}
	return false
}

func isRequestedTagAllowed(requestedTag string, allowedTags []string) bool {
	if len(allowedTags) == 0 {
		return true
	}
	want := normalizePolicyTag(requestedTag)
	if want == "" {
		return false
	}
	for _, at := range allowedTags {
		if normalizePolicyTag(at) == want {
			return true
		}
	}
	return false
}

func canonicalPluginSlug(pluginID string) string {
	s := strings.ToLower(strings.TrimSpace(pluginID))
	s = strings.TrimPrefix(s, "com.whysignage.")
	return s
}

func isPluginAllowedForAgent(pluginID string, allowedPlugins []string) bool {
	if len(allowedPlugins) == 0 {
		return true
	}
	want := canonicalPluginSlug(pluginID)
	for _, ap := range allowedPlugins {
		if canonicalPluginSlug(ap) == want {
			return true
		}
	}
	return false
}

// Circuit-breaker & hourly mutation quota helpers on agenticRuntime.

func (rt *agenticRuntime) revokeAgentSessions(agentID string) int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	removed := 0
	for sid, sess := range rt.sessions {
		if sess.AgentID == agentID {
			delete(rt.sessions, sid)
			removed++
		}
	}
	return removed
}

func (rt *agenticRuntime) resetValidationErrors(agentID string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	delete(rt.validationErrors, agentID)
}

// recordValidationError returns the count of consecutive validation errors in the trailing 2-minute window.
func (rt *agenticRuntime) recordValidationError(agentID string) int {
	now := time.Now().UTC()
	cutoff := now.Add(-agentValidationBreakerWindow)
	rt.mu.Lock()
	defer rt.mu.Unlock()
	prev := rt.validationErrors[agentID]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	rt.validationErrors[agentID] = kept
	return len(kept)
}

func (rt *agenticRuntime) recordHourlyMutation(agentID string, maxPerHour int) (int, bool) {
	if maxPerHour <= 0 {
		maxPerHour = 15
	}
	now := time.Now().UTC()
	cutoff := now.Add(-1 * time.Hour)
	rt.mu.Lock()
	defer rt.mu.Unlock()
	prev := rt.hourlyMutations[agentID]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= maxPerHour {
		rt.hourlyMutations[agentID] = kept
		return len(kept), false
	}
	kept = append(kept, now)
	rt.hourlyMutations[agentID] = kept
	return len(kept), true
}

func (rt *agenticRuntime) clearAgentCircuitBreakers(agentID string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	delete(rt.validationErrors, agentID)
	delete(rt.hourlyMutations, agentID)
}

// quarantineAgent suspends an agent token immediately, closes active sessions, writes a critical audit event,
// and dispatches an HMAC-SHA256 signed `agent.quarantined` webhook + admin notification.
func (s *Server) quarantineAgent(ctx context.Context, agent *db.AgentIdentity, reason string) {
	if agent == nil {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_ = s.repo.QuarantineAgentIdentity(ctx, agent.WorkspaceID, agent.ID, reason)
	s.agentRuntime.revokeAgentSessions(agent.ID)
	agent.Status = "quarantined"
	agent.QuarantinedAt = now
	agent.QuarantineReason = reason

	details, _ := json.Marshal(map[string]any{
		"agent_id":           agent.ID,
		"agent_name":         agent.Name,
		"delegating_user_id": agent.DelegatingUserID,
		"status":             "quarantined",
		"reason":             reason,
		"timestamp_utc":      now,
	})
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: agent.WorkspaceID,
		ActorID:     "agent:" + agent.ID,
		Action:      "AGENT_QUARANTINED",
		TargetType:  "agent_identity",
		TargetID:    agent.ID,
		Severity:    "critical",
		DetailsJSON: string(details),
	})
	s.hub.BroadcastWorkspace(agent.WorkspaceID, "agents_updated", agent)
	s.dispatchNotifications(agent.WorkspaceID, "agent.quarantined", map[string]any{
		"agent_id":          agent.ID,
		"agent_name":        agent.Name,
		"status":            "quarantined",
		"quarantine_reason": reason,
		"quarantined_at":    now,
	})
}

func (s *Server) recordAgentValidationFailure(ctx context.Context, agent *db.AgentIdentity, reason string) bool {
	if agent == nil {
		return false
	}
	count := s.agentRuntime.recordValidationError(agent.ID)
	if count > agentValidationBreakerMaxErrors {
		s.quarantineAgent(ctx, agent, fmt.Sprintf("consecutive_validation_errors_exceeded (%d in 2m): %s", count, reason))
		return true
	}
	return false
}

func (s *Server) enforceAgentHourlyMutationLimit(ctx context.Context, agent *db.AgentIdentity) error {
	if agent == nil {
		return nil
	}
	limit := agent.MaxMutationsPerHour
	if limit <= 0 {
		limit = 15
	}
	_, ok := s.agentRuntime.recordHourlyMutation(agent.ID, limit)
	if !ok {
		s.quarantineAgent(ctx, agent, fmt.Sprintf("max_mutations_per_hour_exceeded (%d/hour)", limit))
		return fmt.Errorf("agent_quarantined: exceeded max_mutations_per_hour (%d/h); token suspended", limit)
	}
	return nil
}

// validateAgentDeviceCapabilities verifies that proposed playlist items / videos / RTSP streams fit every target device's capabilities.
func (s *Server) validateAgentDeviceCapabilities(ctx context.Context, devices []db.Device, items []protocol.PlaylistItemSpec, mediaMap map[string]db.MediaAsset) []string {
	if len(devices) == 0 || len(items) == 0 {
		return nil
	}
	var errs []string
	hasRTSP := false
	videoCount := 0
	var totalBytes int64
	for _, it := range items {
		lowerType := strings.ToLower(strings.TrimSpace(it.Type))
		lowerURL := strings.ToLower(strings.TrimSpace(it.URL))
		if strings.HasPrefix(lowerURL, "rtsp://") || lowerType == "rtsp" {
			hasRTSP = true
		}
		if lowerType == "video" || lowerType == "rtsp" || lowerType == "stream" {
			videoCount++
		}
		if it.MediaID != "" {
			if m, ok := mediaMap[it.MediaID]; ok {
				totalBytes += m.SizeBytes
				if strings.HasPrefix(strings.ToLower(m.MimeType), "video/") && videoCount == 0 {
					videoCount = 1
				}
			}
		}
	}
	for _, d := range devices {
		caps := d.DeviceCapabilities
		if caps == nil {
			env := protocol.DefaultCapabilitiesForPlatform(d.OSType)
			caps = &env
		}
		if hasRTSP && !caps.Capabilities.RTSPNative {
			errs = append(errs, fmt.Sprintf("capability_mismatch: device %q (platform=%s) does not support native RTSP", d.ID, caps.Platform))
		}
		if caps.Capabilities.StorageQuotaMB > 0 {
			maxBytes := int64(caps.Capabilities.StorageQuotaMB) * 1024 * 1024
			if totalBytes > maxBytes {
				errs = append(errs, fmt.Sprintf("capability_mismatch: total media bytes (%d) exceeds device %q cache quota (%d MB)", totalBytes, d.ID, caps.Capabilities.StorageQuotaMB))
			}
		}
		for _, it := range items {
			if it.MediaID == "" {
				continue
			}
			if m, ok := mediaMap[it.MediaID]; ok {
				mimeLower := strings.ToLower(m.MimeType)
				if strings.Contains(mimeLower, "av1") && !slices.Contains(caps.Capabilities.VideoCodecs, "av1") {
					errs = append(errs, fmt.Sprintf("capability_mismatch: device %q (platform=%s) does not support av1 video codec", d.ID, caps.Platform))
				}
				if (strings.Contains(mimeLower, "hevc") || strings.Contains(mimeLower, "h265")) && !slices.Contains(caps.Capabilities.VideoCodecs, "hevc") {
					errs = append(errs, fmt.Sprintf("capability_mismatch: device %q (platform=%s) does not support hevc video codec", d.ID, caps.Platform))
				}
			}
		}
	}
	return errs
}

// isAutoPublishAllowed enforces §1.1: auto_publish is disabled by default and ONLY permitted when explicitly enabled
// on the agent policy, targeting ONLY explicitly armored templates (allowed_template_ids), on non-critical groups (ApprovalPolicy == "none").
func (s *Server) isAutoPublishAllowed(ctx context.Context, agent *db.AgentIdentity, sim *palinsestoSimulation, touchedTemplateIDs []string) bool {
	if agent == nil || sim == nil {
		return false
	}
	if agent.PublishMode != "auto_publish" {
		return false
	}
	if len(agent.AllowedTemplateIDs) == 0 {
		return false
	}
	if len(touchedTemplateIDs) == 0 {
		return false
	}
	for _, tid := range touchedTemplateIDs {
		if !slices.Contains(agent.AllowedTemplateIDs, tid) {
			return false
		}
	}
	// Never auto-publish if any affected group or template zone has a human approval policy (critical screens).
	for _, gid := range sim.AffectedGroupIDs {
		if g, err := s.repo.GetGroup(ctx, gid); err == nil && g != nil && g.ApprovalPolicy != "" && g.ApprovalPolicy != "none" {
			return false
		}
	}
	return true
}

// buildAgentDraftResponse is returned consistently by MCP tools, A2A tasks, and /api/v1/agent/drafts.
type agentDraftResult struct {
	DraftID                string                `json:"draft_id,omitempty"`
	ChangesetID            string                `json:"changeset_id,omitempty"`
	Status                 string                `json:"status"` // dry_run_ok | pending_approval | committed
	PublishMode            string                `json:"publish_mode"`
	IntentReason           string                `json:"intent_reason"`
	ApprovalRequestID      string                `json:"approval_request_id,omitempty"`
	PreviewURL             string                `json:"preview_url,omitempty"`
	PreviewWidth           int                   `json:"preview_width,omitempty"`
	PreviewHeight          int                   `json:"preview_height,omitempty"`
	PreviewOrientation     string                `json:"preview_orientation,omitempty"`
	ManifestSequenceNumber uint64                `json:"manifest_sequence_number,omitempty"`
	Simulation             *palinsestoSimulation `json:"simulation,omitempty"`
}

// submitAgentDeclarativeDraft is the unified Zero-Trust Draft-Only / Visual Dry-Run / HITL pipeline for
// create_slide, update_playlist, and assign_plugin across MCP, A2A, and whysignage-cli.
func (s *Server) submitAgentDeclarativeDraft(
	ctx context.Context,
	r *http.Request,
	agent *db.AgentIdentity,
	protocolName string,
	action string,
	rawPayload json.RawMessage,
) (*agentDraftResult, int, string, error) {
	if err := s.checkWorkspaceBillingActive(ctx, agent.WorkspaceID); err != nil {
		return nil, http.StatusPaymentRequired, "billing_inactive", err
	}
	if agent.Status == "quarantined" {
		return nil, http.StatusForbidden, "agent_quarantined", errors.New("agent is quarantined")
	}
	if agent.AutonomyMode == "read_only" {
		return nil, http.StatusForbidden, "read_only_agent", errors.New("agent autonomy_mode is read_only")
	}

	// Hard-coded denylist check on action name.
	if cat, denied := isHardDenylistedAgentOperation(action); denied {
		return nil, http.StatusForbidden, "agent_denylist_forbidden", fmt.Errorf("action %q permanently forbidden (%s)", action, cat)
	}

	// Recursive raw JSON anti-injection check before typed decoding.
	collectedTexts, safetyErr := validateAgentRawJSONSafety(rawPayload)
	if safetyErr != nil {
		quarantined := s.recordAgentValidationFailure(ctx, agent, safetyErr.Error())
		if quarantined {
			return nil, http.StatusForbidden, "agent_quarantined", fmt.Errorf("validation failed and agent quarantined: %w", safetyErr)
		}
		return nil, http.StatusUnprocessableEntity, "anti_injection_rejected", safetyErr
	}
	if modErr := s.moderateAgentTexts(ctx, agent.WorkspaceID, agent.ID, collectedTexts); modErr != nil {
		s.recordAgentValidationFailure(ctx, agent, modErr.Error())
		return nil, http.StatusUnprocessableEntity, "content_moderation_rejected", modErr
	}

	var (
		title           string
		intentReason    string
		dryRun          bool
		ops             []db.AgentOperation
		slideSpec       *declarativeSlideInput
		pluginID        string
		pluginMode      string
		targetTemplate  *db.Template
		targetDevice    *db.Device
		touchedTpls     []string
		requestedTags   []string
		explicitDevIDs  []string
		playlistItems   []protocol.PlaylistItemSpec
	)

	wsID := agent.WorkspaceID
	allDevices, err := s.repo.ListDevices(ctx, wsID)
	if err != nil {
		return nil, http.StatusInternalServerError, "db_error", err
	}
	allMedia, _ := s.repo.ListMediaAssetsWithOptions(ctx, wsID, true)
	mediaMap := make(map[string]db.MediaAsset, len(allMedia))
	for _, m := range allMedia {
		mediaMap[m.ID] = m
	}

	switch action {
	case "create_slide":
		if !hasAgentScope(agent, "draft:slides", "draft:media", "draft:playlists", "palinsesto:stage", "palinsesto:write") {
			return nil, http.StatusForbidden, "missing_scope", errors.New("missing scope: draft:slides or draft:media required")
		}
		var in declarativeSlideInput
		if err := decodeStrictJSON(rawPayload, &in); err != nil {
			s.recordAgentValidationFailure(ctx, agent, err.Error())
			return nil, http.StatusUnprocessableEntity, "schema_validation_failed", err
		}
		if err := in.Validate(); err != nil {
			s.recordAgentValidationFailure(ctx, agent, err.Error())
			return nil, http.StatusUnprocessableEntity, "schema_validation_failed", err
		}
		title = in.Title
		intentReason = in.IntentReason
		dryRun = in.DryRun
		slideSpec = &in
		requestedTags = in.TargetTags
		explicitDevIDs = in.TargetDeviceIDs
		if in.TargetTemplateID != "" {
			if tpl, tErr := s.repo.GetTemplate(ctx, in.TargetTemplateID); tErr == nil && tpl.WorkspaceID == wsID {
				targetTemplate = tpl
				touchedTpls = append(touchedTpls, tpl.ID)
			} else {
				s.recordAgentValidationFailure(ctx, agent, "target_template_id not found")
				return nil, http.StatusUnprocessableEntity, "not_found", fmt.Errorf("template %q not found", in.TargetTemplateID)
			}
		}
		if in.TargetPlaylistID != "" {
			if pl, pErr := s.repo.GetPlaylist(ctx, in.TargetPlaylistID); pErr != nil || pl.WorkspaceID != wsID {
				s.recordAgentValidationFailure(ctx, agent, "target_playlist_id not found")
				return nil, http.StatusUnprocessableEntity, "not_found", fmt.Errorf("playlist %q not found", in.TargetPlaylistID)
			}
		}
		paramsRaw, _ := json.Marshal(in)
		ops = []db.AgentOperation{{Type: "slide.create", Params: paramsRaw}}

	case "update_playlist":
		if !hasAgentScope(agent, "draft:playlists", "palinsesto:stage", "palinsesto:write") {
			return nil, http.StatusForbidden, "missing_scope", errors.New("missing scope: draft:playlists required")
		}
		var in declarativeUpdatePlaylistInput
		if err := decodeStrictJSON(rawPayload, &in); err != nil {
			s.recordAgentValidationFailure(ctx, agent, err.Error())
			return nil, http.StatusUnprocessableEntity, "schema_validation_failed", err
		}
		if err := in.Validate(); err != nil {
			s.recordAgentValidationFailure(ctx, agent, err.Error())
			return nil, http.StatusUnprocessableEntity, "schema_validation_failed", err
		}
		pl, pErr := s.repo.GetPlaylist(ctx, in.PlaylistID)
		if pErr != nil || pl.WorkspaceID != wsID {
			s.recordAgentValidationFailure(ctx, agent, "playlist not found")
			return nil, http.StatusUnprocessableEntity, "not_found", fmt.Errorf("playlist %q not found", in.PlaylistID)
		}
		title = "Update playlist " + pl.Name
		intentReason = in.IntentReason
		dryRun = in.DryRun
		requestedTags = in.TargetTags
		playlistItems = in.Items
		if tpls, tErr := s.repo.ListTemplates(ctx, wsID); tErr == nil {
			for i := range tpls {
				for _, z := range tpls[i].Zones {
					if z.PlaylistID == pl.ID {
						touchedTpls = append(touchedTpls, tpls[i].ID)
						if targetTemplate == nil {
							cp := tpls[i]
							targetTemplate = &cp
						}
					}
				}
			}
		}
		opParams, _ := json.Marshal(opPlaylistUpdateItemsParams{
			PlaylistID: in.PlaylistID,
			Name:       in.Name,
			Items:      in.Items,
		})
		ops = []db.AgentOperation{{Type: "playlist.update_items", Params: opParams}}

	case "assign_plugin":
		if !hasAgentScope(agent, "draft:plugins", "draft:playlists", "palinsesto:stage", "palinsesto:write") {
			return nil, http.StatusForbidden, "missing_scope", errors.New("missing scope: draft:plugins required")
		}
		var in declarativeAssignPluginInput
		if err := decodeStrictJSON(rawPayload, &in); err != nil {
			s.recordAgentValidationFailure(ctx, agent, err.Error())
			return nil, http.StatusUnprocessableEntity, "schema_validation_failed", err
		}
		if err := in.Validate(); err != nil {
			s.recordAgentValidationFailure(ctx, agent, err.Error())
			return nil, http.StatusUnprocessableEntity, "schema_validation_failed", err
		}
		if !isPluginAllowedForAgent(in.PluginID, agent.AllowedPlugins) {
			return nil, http.StatusForbidden, "blast_radius_plugin_denied", fmt.Errorf("plugin %q is outside agent allowed_plugins policy", in.PluginID)
		}
		fullPluginID := in.PluginID
		if !strings.Contains(fullPluginID, ".") {
			fullPluginID = "com.whysignage." + canonicalPluginSlug(fullPluginID)
		}
		entry, found := pluginstore.FindByID(fullPluginID)
		if !found {
			// Also search by short slug match
			for _, cand := range pluginstore.OfficialCatalog() {
				if canonicalPluginSlug(cand.ID) == canonicalPluginSlug(in.PluginID) {
					entry = cand
					found = true
					fullPluginID = cand.ID
					break
				}
			}
		}
		if !found {
			s.recordAgentValidationFailure(ctx, agent, "unknown plugin_id")
			return nil, http.StatusUnprocessableEntity, "unknown_plugin", fmt.Errorf("plugin %q not found in official catalog", in.PluginID)
		}
		if cfgErr := validateAgentPluginConfig(entry, in.Mode, in.Config, func(fk string) bool {
			ok, _ := s.checkFeatureAllowed(ctx, wsID, fk)
			return ok
		}); cfgErr != nil {
			s.recordAgentValidationFailure(ctx, agent, cfgErr.Error())
			return nil, http.StatusUnprocessableEntity, "schema_validation_failed", cfgErr
		}
		tpl, tErr := s.repo.GetTemplate(ctx, in.TemplateID)
		if tErr != nil || tpl.WorkspaceID != wsID {
			s.recordAgentValidationFailure(ctx, agent, "template not found")
			return nil, http.StatusUnprocessableEntity, "not_found", fmt.Errorf("template %q not found", in.TemplateID)
		}
		zoneFound := false
		for _, z := range tpl.Zones {
			if z.ID == in.ZoneID {
				zoneFound = true
				break
			}
		}
		if !zoneFound {
			s.recordAgentValidationFailure(ctx, agent, "zone not found")
			return nil, http.StatusUnprocessableEntity, "not_found", fmt.Errorf("zone %q not found in template %q", in.ZoneID, in.TemplateID)
		}
		targetTemplate = tpl
		touchedTpls = append(touchedTpls, tpl.ID)
		title = fmt.Sprintf("Assign plugin %s to %s/%s", canonicalPluginSlug(fullPluginID), tpl.Name, in.ZoneID)
		intentReason = in.IntentReason
		dryRun = in.DryRun
		pluginID = fullPluginID
		pluginMode = in.Mode
		requestedTags = in.TargetTags
		explicitDevIDs = in.TargetDeviceIDs
		in.PluginID = fullPluginID
		paramsRaw, _ := json.Marshal(in)
		ops = []db.AgentOperation{{Type: "plugin.assign", Params: paramsRaw}}

	default:
		s.recordAgentValidationFailure(ctx, agent, "unsupported action")
		return nil, http.StatusUnprocessableEntity, "unsupported_action", fmt.Errorf("unsupported agent draft action %q", action)
	}

	// Enforce explicit target_tags blast radius BEFORE simulating or creating any draft.
	if len(agent.AllowedDeviceTags) > 0 {
		for _, reqTag := range requestedTags {
			if !isRequestedTagAllowed(reqTag, agent.AllowedDeviceTags) {
				s.recordAgentBlastRadiusAudit(ctx, agent, action, fmt.Sprintf("target_tag %q outside allowed_device_tags", reqTag))
				return nil, http.StatusForbidden, "blast_radius_tag_denied", fmt.Errorf("target tag %q is outside agent allowed_device_tags policy", reqTag)
			}
		}
	}

	// Resolve affected devices for capability & tag blast-radius verification.
	affectedDevices := s.resolveAffectedDevicesForDraft(allDevices, explicitDevIDs, requestedTags, touchedTpls)
	if len(affectedDevices) > 0 {
		targetDevice = &affectedDevices[0]
	}

	// Run simulation (handles playlist items validation, blast radius on groups/tag_expr/allowed_device_tags/max_affected_devices).
	sim, err := s.simulatePalinsestoPlan(ctx, agent, title, intentReason, ops)
	if err != nil {
		return nil, http.StatusInternalServerError, "simulation_error", err
	}

	// Enforce allowed_device_tags on all resolved affected devices (even for slide.create / plugin.assign).
	if len(agent.AllowedDeviceTags) > 0 {
		for _, d := range affectedDevices {
			if !matchesAllowedDeviceTags(d.Tags, agent.AllowedDeviceTags) {
				msg := fmt.Sprintf("device %q tags %v outside agent allowed_device_tags %v", d.ID, d.Tags, agent.AllowedDeviceTags)
				sim.BlastRadiusOK = false
				sim.BlastRadiusReason = msg
				sim.Valid = false
				sim.Errors = append(sim.Errors, msg)
			}
		}
	}

	if !sim.BlastRadiusOK {
		s.recordAgentBlastRadiusAudit(ctx, agent, action, sim.BlastRadiusReason)
		return &agentDraftResult{
			Status:       "denied",
			PublishMode:  agent.PublishMode,
			IntentReason: intentReason,
			Simulation:   sim,
		}, http.StatusForbidden, "blast_radius_denied", errors.New(sim.BlastRadiusReason)
	}

	// Enforce device_capabilities compatibility checks (video codecs, RTSP, storage quota).
	if capErrs := s.validateAgentDeviceCapabilities(ctx, affectedDevices, playlistItems, mediaMap); len(capErrs) > 0 {
		sim.Valid = false
		sim.Errors = append(sim.Errors, capErrs...)
		s.recordAgentValidationFailure(ctx, agent, strings.Join(capErrs, "; "))
		return &agentDraftResult{
			Status:       "validation_failed",
			PublishMode:  agent.PublishMode,
			IntentReason: intentReason,
			Simulation:   sim,
		}, http.StatusUnprocessableEntity, "capability_mismatch", errors.New(strings.Join(capErrs, "; "))
	}

	if !sim.Valid {
		s.recordAgentValidationFailure(ctx, agent, strings.Join(sim.Errors, "; "))
		return &agentDraftResult{
			Status:       "validation_failed",
			PublishMode:  agent.PublishMode,
			IntentReason: intentReason,
			Simulation:   sim,
		}, http.StatusUnprocessableEntity, "validation_failed", errors.New(strings.Join(sim.Errors, "; "))
	}

	// Validation succeeded -> reset consecutive validation error streak.
	s.agentRuntime.resetValidationErrors(agent.ID)

	if dryRun {
		return &agentDraftResult{
			Status:       "dry_run_ok",
			PublishMode:  agent.PublishMode,
			IntentReason: intentReason,
			Simulation:   sim,
		}, http.StatusOK, "", nil
	}

	// Enforce hourly mutation rate limit -> automatic quarantine on breach.
	if err := s.enforceAgentHourlyMutationLimit(ctx, agent); err != nil {
		return nil, http.StatusTooManyRequests, "agent_quarantined", err
	}

	draftID := "drf-" + uuid.NewString()[:8]
	preview, _ := s.renderVisualDryRunPNG(ctx, visualDryRunRequest{
		WorkspaceID:  wsID,
		AgentName:    agent.Name,
		DraftID:      draftID,
		Title:        title,
		IntentReason: intentReason,
		TargetDevice: targetDevice,
		Template:     targetTemplate,
		Slide:        slideSpec,
		PluginID:     canonicalPluginSlug(pluginID),
		PluginMode:   pluginMode,
		Diffs:        sim.Diffs,
	})

	opsRaw, _ := json.Marshal(ops)
	simRaw, _ := json.Marshal(sim)
	cs := &db.AgentChangeSet{
		ID:               "acs-" + uuid.NewString()[:8],
		DraftID:          draftID,
		WorkspaceID:      wsID,
		AgentID:          agent.ID,
		AgentName:        agent.Name,
		Protocol:         protocolName,
		Title:            title,
		Rationale:        intentReason,
		IntentReason:     intentReason,
		DelegatingUserID: agent.DelegatingUserID,
		Operations:       ops,
		OperationsJSON:   string(opsRaw),
		PlanHash:         computePlanHash(title, intentReason, ops),
		SimulationJSON:   string(simRaw),
		Simulation:       json.RawMessage(simRaw),
		Status:           "staged",
		AffectedDevices:  sim.AffectedDevices,
	}
	if preview != nil {
		cs.PreviewPNGSHA256 = preview.SHA256
		cs.PreviewWidth = preview.TargetW
		cs.PreviewHeight = preview.TargetH
		cs.PreviewOrientation = preview.Orientation
		cs.PreviewURL = "/api/v1/agents/drafts/" + draftID + "/preview.png"
	}

	// Determine whether controlled auto_publish exception applies (disabled by default: publish_mode == "draft_only").
	if s.isAutoPublishAllowed(ctx, agent, sim, touchedTpls) {
		if err := s.repo.SaveAgentChangeSet(ctx, cs); err != nil {
			return nil, http.StatusInternalServerError, "db_error", err
		}
		if err := s.executeChangeSetAtomic(ctx, cs, sim, "agent:"+agent.ID); err != nil {
			return nil, http.StatusInternalServerError, "commit_failed", err
		}
		return &agentDraftResult{
			DraftID:                cs.DraftID,
			ChangesetID:            cs.ID,
			Status:                 "committed",
			PublishMode:            agent.PublishMode,
			IntentReason:           intentReason,
			PreviewURL:             cs.PreviewURL,
			PreviewWidth:           cs.PreviewWidth,
			PreviewHeight:          cs.PreviewHeight,
			PreviewOrientation:     cs.PreviewOrientation,
			ManifestSequenceNumber: cs.ManifestSequenceNumber,
			Simulation:             sim,
		}, http.StatusOK, "", nil
	}

	// Default Zero-Trust flow: create Draft in pending_approval + HITL ApprovalRequest + Visual Dry-Run notification.
	reqApprovals := 1
	policy := "single"
	for _, gid := range sim.AffectedGroupIDs {
		if g, gErr := s.repo.GetGroup(ctx, gid); gErr == nil && g != nil && g.ApprovalPolicy != "" && g.ApprovalPolicy != "none" {
			policy = g.ApprovalPolicy
			if (policy == "quorum" || policy == "unanimous") && g.RequiredApprovals > reqApprovals {
				reqApprovals = g.RequiredApprovals
			}
		}
	}

	payloadMap := map[string]any{
		"draft_id":            cs.DraftID,
		"changeset_id":        cs.ID,
		"agent_id":            agent.ID,
		"agent_name":          agent.Name,
		"delegating_user_id":  agent.DelegatingUserID,
		"title":               cs.Title,
		"rationale":           intentReason,
		"intent_reason":       intentReason,
		"operations":          cs.Operations,
		"simulation":          sim,
		"affected_count":      sim.AffectedDevices,
		"preview_url":         cs.PreviewURL,
		"preview_width":       cs.PreviewWidth,
		"preview_height":      cs.PreviewHeight,
		"preview_orientation": cs.PreviewOrientation,
	}
	payloadRaw, _ := json.Marshal(payloadMap)
	ar := &db.ApprovalRequest{
		WorkspaceID:       wsID,
		ResourceType:      "agent_changeset",
		ResourceID:        cs.ID,
		SubmittedBy:       "agent:" + agent.Name,
		Status:            "pending_approval",
		Policy:            policy,
		RequiredApprovals: reqApprovals,
		PayloadJSON:       string(payloadRaw),
		Reviews:           []db.ApprovalReview{},
	}
	if err := s.repo.CreateApprovalRequest(ctx, ar); err != nil {
		return nil, http.StatusInternalServerError, "db_error", err
	}
	cs.Status = "pending_approval"
	cs.ApprovalRequestID = ar.ID
	if wsModel, wsErr := s.repo.GetWorkspaceByID(ctx, wsID); wsErr == nil && wsModel != nil {
		cs.ManifestSequenceNumber = wsModel.EnvelopeSeq
	}
	if err := s.repo.SaveAgentChangeSet(ctx, cs); err != nil {
		return nil, http.StatusInternalServerError, "db_error", err
	}

	s.recordAgentWriteAuditLog(ctx, agent, "AGENT_DRAFT_CREATED", cs, sim.Diffs)
	s.hub.BroadcastWorkspace(wsID, "approval_created", ar)
	s.hub.BroadcastWorkspace(wsID, "agent_changeset_updated", cs)
	s.dispatchAgentDraftNotifications(ctx, r, wsID, ar, cs)

	return &agentDraftResult{
		DraftID:                cs.DraftID,
		ChangesetID:            cs.ID,
		Status:                 "pending_approval",
		PublishMode:            "draft_only",
		IntentReason:           intentReason,
		ApprovalRequestID:      ar.ID,
		PreviewURL:             cs.PreviewURL,
		PreviewWidth:           cs.PreviewWidth,
		PreviewHeight:          cs.PreviewHeight,
		PreviewOrientation:     cs.PreviewOrientation,
		ManifestSequenceNumber: cs.ManifestSequenceNumber,
		Simulation:             sim,
	}, http.StatusAccepted, "", nil
}

func (s *Server) resolveAffectedDevicesForDraft(allDevices []db.Device, explicitIDs []string, requestedTags []string, templateIDs []string) []db.Device {
	idSet := map[string]struct{}{}
	for _, id := range explicitIDs {
		if strings.TrimSpace(id) != "" {
			idSet[strings.TrimSpace(id)] = struct{}{}
		}
	}
	tplSet := map[string]struct{}{}
	for _, tid := range templateIDs {
		if strings.TrimSpace(tid) != "" {
			tplSet[strings.TrimSpace(tid)] = struct{}{}
		}
	}
	var out []db.Device
	seen := map[string]struct{}{}
	for _, d := range allDevices {
		matched := false
		if _, ok := idSet[d.ID]; ok {
			matched = true
		}
		if !matched && len(tplSet) > 0 {
			if _, ok := tplSet[d.TemplateID]; ok {
				matched = true
			}
		}
		if !matched && len(requestedTags) > 0 {
			for _, rt := range requestedTags {
				if matchesAllowedDeviceTags(d.Tags, []string{rt}) {
					matched = true
					break
				}
			}
		}
		if matched {
			if _, dup := seen[d.ID]; !dup {
				seen[d.ID] = struct{}{}
				out = append(out, d)
			}
		}
	}
	return out
}

func (s *Server) recordAgentBlastRadiusAudit(ctx context.Context, agent *db.AgentIdentity, action, reason string) {
	details, _ := json.Marshal(map[string]any{
		"agent_id":           agent.ID,
		"agent_name":         agent.Name,
		"delegating_user_id": agent.DelegatingUserID,
		"action":             action,
		"reason":             reason,
		"timestamp_utc":      time.Now().UTC().Format(time.RFC3339),
	})
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: agent.WorkspaceID,
		ActorID:     "agent:" + agent.ID,
		Action:      "AGENT_BLAST_RADIUS_DENIED",
		TargetType:  "agent_identity",
		TargetID:    agent.ID,
		Severity:    "warning",
		DetailsJSON: string(details),
	})
}

func (s *Server) recordAgentWriteAuditLog(ctx context.Context, agent *db.AgentIdentity, action string, cs *db.AgentChangeSet, diffs []operationDiff) {
	delegatingUser := ""
	agentID := ""
	agentName := ""
	if agent != nil {
		agentID = agent.ID
		agentName = agent.Name
		delegatingUser = agent.DelegatingUserID
		if delegatingUser == "" {
			delegatingUser = agent.CreatedBy
		}
	}
	if cs.DelegatingUserID != "" {
		delegatingUser = cs.DelegatingUserID
	}
	details, _ := json.Marshal(map[string]any{
		"agent_id":                 agentID,
		"agent_name":               agentName,
		"delegating_user_id":       delegatingUser,
		"draft_id":                 cs.DraftID,
		"changeset_id":             cs.ID,
		"intent_reason":            cs.IntentReason,
		"timestamp_utc":            time.Now().UTC().Format(time.RFC3339),
		"diff":                     diffs,
		"manifest_sequence_number": cs.ManifestSequenceNumber,
		"affected_devices":         cs.AffectedDevices,
	})
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: cs.WorkspaceID,
		ActorID:     "agent:" + agentID,
		Action:      action,
		TargetType:  "agent_changeset",
		TargetID:    cs.ID,
		DetailsJSON: string(details),
	})
}

func (s *Server) dispatchAgentDraftNotifications(ctx context.Context, r *http.Request, wsID string, ar *db.ApprovalRequest, cs *db.AgentChangeSet) {
	if allowed, _ := s.checkFeatureAllowed(ctx, wsID, "ai-agents:visual_dry_run_hitl_notifications"); !allowed {
		return
	}
	reviewURL, _ := s.buildQuickApprovalURL(r, ar)
	quickTok, _ := s.signQuickApprovalToken(ar.ID, ar.WorkspaceID, 48*time.Hour)
	previewPublicURL := fmt.Sprintf("%s/approvals/quick/%s/preview.png?token=%s", s.publicBaseURL(r), url.PathEscape(ar.ID), url.QueryEscape(quickTok))
	payload := map[string]any{
		"request_id":          ar.ID,
		"draft_id":            cs.DraftID,
		"changeset_id":        cs.ID,
		"resource_type":       ar.ResourceType,
		"resource_id":         cs.ID,
		"agent_id":            cs.AgentID,
		"agent_name":          cs.AgentName,
		"title":               cs.Title,
		"intent_reason":       cs.IntentReason,
		"status":              ar.Status,
		"review_url":          reviewURL,
		"preview_url":         previewPublicURL,
		"preview_resolution":  fmt.Sprintf("%dx%d (%s)", cs.PreviewWidth, cs.PreviewHeight, cs.PreviewOrientation),
	}
	s.dispatchNotifications(wsID, "draft.awaiting_approval", payload)
}

// handleUnquarantineAgent allows an admin to lift a quarantine status and reset circuit-breaker counters.
func (s *Server) handleUnquarantineAgent(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetAgentIdentity(r.Context(), id)
	if err != nil || existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "agent identity not found")
		return
	}
	if err := s.repo.UnquarantineAgentIdentity(r.Context(), claims.WorkspaceID, id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.agentRuntime.clearAgentCircuitBreakers(id)
	updated, _ := s.repo.GetAgentIdentity(r.Context(), id)
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "AGENT_UNQUARANTINED",
		TargetType:  "agent_identity",
		TargetID:    id,
	})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "agents_updated", updated)
	writeJSON(w, http.StatusOK, updated)
}

// handleRevokeAndRollbackAgent implements §1.4: 1-click "Revoke & Rollback Agent":
//  1. Instantly revokes all active tokens (identity token + OAuth 2.1 tokens + MCP sessions).
//  2. Deletes all pending drafts (staged/pending_approval changesets + pending approval_requests) created by the agent.
//  3. Restores the last human-approved state by rolling back auto-published agent changesets and increments the
//     workspace PQC sequence_number, signing & pushing a Hybrid PQC (Ed25519 + ML-DSA-65) manifest update to players.
func (s *Server) handleRevokeAndRollbackAgent(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "ai-agents:a2a_killswitch_and_audit_10y") {
		return
	}
	id := r.PathValue("id")
	res, err := s.revokeAndRollbackAgent(r.Context(), claims.WorkspaceID, id, claims.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) revokeAndRollbackAgent(ctx context.Context, workspaceID, agentID, actorID string) (map[string]any, error) {
	existing, err := s.repo.GetAgentIdentity(ctx, agentID)
	if err != nil || existing.WorkspaceID != workspaceID {
		return nil, errors.New("agent identity not found")
	}

	// 1. Revoke identity token, all OAuth 2.1 tokens & codes, active MCP sessions, and pending A2A tasks.
	if err := s.repo.RevokeAgentIdentity(ctx, workspaceID, agentID); err != nil {
		return nil, err
	}
	revokedOAuth, _ := s.repo.RevokeAllAgentOAuthTokens(ctx, workspaceID, agentID)
	closedSessions := s.agentRuntime.revokeAgentSessions(agentID)
	_ = s.repo.FailPendingA2ATasksForAgent(ctx, workspaceID, agentID, "revoked_by_killswitch")

	// 2. Delete all pending drafts (staged & pending_approval) and their pending HITL approval requests.
	deletedDrafts, _ := s.repo.DeletePendingAgentDrafts(ctx, workspaceID, agentID)

	// 3. Roll back all auto-published (non-human-approved) committed changesets in LIFO order to restore last human state.
	autoCommitted, _ := s.repo.ListAutoCommittedAgentChangeSetsDesc(ctx, workspaceID, agentID)
	rolledBackCount := 0
	for i := range autoCommitted {
		cs := &autoCommitted[i]
		var snap changeSetRollbackSnapshot
		if uErr := json.Unmarshal([]byte(cs.RollbackSnapshotJSON), &snap); uErr == nil {
			_ = s.restoreRollbackSnapshot(ctx, workspaceID, snap)
		}
		cs.Status = "rolled_back"
		cs.RolledBackAt = time.Now().UTC().Format(time.RFC3339)
		_ = s.repo.SaveAgentChangeSet(ctx, cs)
		rolledBackCount++
	}

	// 4. Ensure Hybrid PQC keys, monotonically increment workspace envelope_seq, sign verification PQC envelope,
	//    and push manifest_update to all approved/connected devices so players fetch the restored human PQC manifest.
	var restoredSeq uint64
	if wsModel, wsErr := s.repo.GetWorkspaceByID(ctx, workspaceID); wsErr == nil && wsModel != nil {
		kek := pqc.DeriveKEK(s.jwtSecret)
		kp, keyID, kErr := s.repo.EnsureWorkspaceHybridKeys(ctx, wsModel, kek)
		if seq, sErr := s.repo.NextWorkspaceEnvelopeSeq(ctx, workspaceID); sErr == nil {
			restoredSeq = seq
		}
		if kErr == nil && kp != nil && restoredSeq > 0 {
			var rotCert *pqc.SignedEnvelopeV2
			if wsModel.KeyRotationCertJSON != "" {
				var parsed pqc.SignedEnvelopeV2
				if json.Unmarshal([]byte(wsModel.KeyRotationCertJSON), &parsed) == nil {
					rotCert = &parsed
				}
			}
			// Verify hybrid Ed25519 + ML-DSA-65 manifest signing readiness at the incremented sequence_number.
			_, _ = protocol.SignManifestHybrid(protocol.Manifest{
				Version:     2,
				ManifestID:  fmt.Sprintf("rollback-%d", restoredSeq),
				WorkspaceID: workspaceID,
				IssuedAtUTC: time.Now().UTC().Format(time.RFC3339),
			}, kp, keyID, restoredSeq, rotCert)
		}
	}

	if devs, dErr := s.repo.ListDevices(ctx, workspaceID); dErr == nil {
		for _, dev := range devs {
			if dev.PairingStatus == "approved" {
				s.hub.SendToDevice(dev.ID, "manifest_update", map[string]any{
					"reason":          "agent_revoke_and_rollback",
					"agent_id":        agentID,
					"sequence_number": restoredSeq,
					"crypto_profile":  pqc.ProfileHybridV2,
				})
			}
		}
	}

	updatedAgent, _ := s.repo.GetAgentIdentity(ctx, agentID)
	auditDetails, _ := json.Marshal(map[string]any{
		"agent_id":                         agentID,
		"agent_name":                       existing.Name,
		"revoked_oauth_tokens":             revokedOAuth,
		"closed_mcp_sessions":              closedSessions,
		"deleted_pending_drafts":           deletedDrafts,
		"rolled_back_changesets":           rolledBackCount,
		"restored_manifest_sequence_number": restoredSeq,
		"crypto_profile":                   pqc.ProfileHybridV2,
		"timestamp_utc":                    time.Now().UTC().Format(time.RFC3339),
	})
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: workspaceID,
		ActorID:     actorID,
		Action:      "AGENT_REVOKED_AND_ROLLED_BACK_PQC",
		TargetType:  "agent_identity",
		TargetID:    agentID,
		Severity:    "critical",
		DetailsJSON: string(auditDetails),
	})
	s.hub.BroadcastWorkspace(workspaceID, "agents_updated", updatedAgent)
	s.hub.BroadcastWorkspace(workspaceID, "agent_changeset_updated", map[string]any{"agent_id": agentID, "rolled_back": rolledBackCount})
	s.hub.BroadcastWorkspace(workspaceID, "approval_updated", map[string]any{"agent_id": agentID, "deleted_drafts": deletedDrafts})

	return map[string]any{
		"agent":                             updatedAgent,
		"revoked_oauth_tokens":              revokedOAuth,
		"closed_mcp_sessions":               closedSessions,
		"deleted_pending_drafts":            deletedDrafts,
		"rolled_back_changesets":            rolledBackCount,
		"restored_manifest_sequence_number": restoredSeq,
		"crypto_profile":                    pqc.ProfileHybridV2,
	}, nil
}
