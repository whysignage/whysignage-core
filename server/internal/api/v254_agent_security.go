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
	"github.com/whysignage/whysignage-core/pkg/tagexpr"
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

// isDeviceVisibleToAgent enforces tag/group blast-radius visibility on all read resources and tools.
func isDeviceVisibleToAgent(agent *db.AgentIdentity, d db.Device) bool {
	if agent == nil {
		return false
	}
	if len(agent.AllowedGroupIDs) > 0 && !slices.Contains(agent.AllowedGroupIDs, d.GroupID) {
		return false
	}
	if strings.TrimSpace(agent.AllowedTagExpr) != "" {
		ok, err := tagexpr.Matches(agent.AllowedTagExpr, d.Tags)
		if err != nil || !ok {
			return false
		}
	}
	if len(agent.AllowedDeviceTags) > 0 && !matchesAllowedDeviceTags(d.Tags, agent.AllowedDeviceTags) {
		return false
	}
	return true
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
	_ = s.repo.RecordAgentValidationEvent(ctx, agent.WorkspaceID, agent.ID, reason)
	cutoff := time.Now().UTC().Add(-agentValidationBreakerWindow).Format(time.RFC3339)
	count, err := s.repo.CountAgentValidationEventsSince(ctx, agent.WorkspaceID, agent.ID, cutoff)
	if err != nil {
		count = s.agentRuntime.recordValidationError(agent.ID)
	}
	if count > agentValidationBreakerMaxErrors {
		s.quarantineAgent(ctx, agent, fmt.Sprintf("consecutive_validation_errors_exceeded (%d in 2m): %s", count, reason))
		return true
	}
	return false
}

func (s *Server) resetAgentValidationFailures(ctx context.Context, agent *db.AgentIdentity) {
	if agent == nil {
		return
	}
	_ = s.repo.ClearAgentValidationEvents(ctx, agent.WorkspaceID, agent.ID)
	s.agentRuntime.resetValidationErrors(agent.ID)
}

func (s *Server) enforceAgentHourlyMutationLimit(ctx context.Context, agent *db.AgentIdentity) error {
	if agent == nil {
		return nil
	}
	limit := agent.MaxMutationsPerHour
	if limit <= 0 {
		limit = 15
	}
	cutoff := time.Now().UTC().Add(-1 * time.Hour).Format(time.RFC3339)
	count, err := s.repo.CountAgentMutationEventsSince(ctx, agent.WorkspaceID, agent.ID, cutoff)
	if err != nil {
		_, ok := s.agentRuntime.recordHourlyMutation(agent.ID, limit)
		if !ok {
			s.quarantineAgent(ctx, agent, fmt.Sprintf("max_mutations_per_hour_exceeded (%d/hour)", limit))
			return fmt.Errorf("agent_quarantined: exceeded max_mutations_per_hour (%d/h); token suspended", limit)
		}
		return nil
	}
	if count >= limit {
		s.quarantineAgent(ctx, agent, fmt.Sprintf("max_mutations_per_hour_exceeded (%d/hour)", limit))
		return fmt.Errorf("agent_quarantined: exceeded max_mutations_per_hour (%d/h); token suspended", limit)
	}
	_ = s.repo.RecordAgentMutationEvent(ctx, agent.WorkspaceID, agent.ID, "mutation")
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
// on the agent policy, with palinsesto:publish scope, autonomy_mode != approval_required, targeting ONLY explicitly
// armored templates (allowed_template_ids), with zero zone ApprovalPolicy and zero group ApprovalPolicy.
func (s *Server) isAutoPublishAllowed(ctx context.Context, agent *db.AgentIdentity, sim *palinsestoSimulation, touchedTemplateIDs []string) bool {
	if agent == nil || sim == nil {
		return false
	}
	if agent.PublishMode != "auto_publish" || agent.AutonomyMode == "approval_required" {
		return false
	}
	if !hasAgentScope(agent, "palinsesto:publish") {
		return false
	}
	if sim.PolicyRequiresApproval || sim.HasNonTemplateOps {
		return false
	}
	if len(agent.AllowedTemplateIDs) == 0 || len(touchedTemplateIDs) == 0 {
		return false
	}
	for _, tid := range touchedTemplateIDs {
		if !slices.Contains(agent.AllowedTemplateIDs, tid) {
			return false
		}
		tpl, tErr := s.repo.GetTemplate(ctx, tid)
		if tErr != nil || tpl == nil || tpl.WorkspaceID != agent.WorkspaceID {
			return false
		}
		for _, z := range tpl.Zones {
			if z.ApprovalPolicy != "" && z.ApprovalPolicy != "none" {
				return false
			}
		}
	}
	// Never auto-publish if any affected group has a human approval policy (critical screens).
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
// Intentionally takes NO *http.Request so untrusted agent Host/X-Forwarded-Proto headers can never poison notification URLs.
func (s *Server) submitAgentDeclarativeDraft(
	ctx context.Context,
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

	// Validation succeeded -> reset consecutive validation error streak (DB + memory).
	s.resetAgentValidationFailures(ctx, agent)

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
	s.dispatchAgentDraftNotifications(ctx, wsID, ar, cs)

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

func (s *Server) dispatchAgentDraftNotifications(ctx context.Context, wsID string, ar *db.ApprovalRequest, cs *db.AgentChangeSet) {
	if allowed, _ := s.checkFeatureAllowed(ctx, wsID, "ai-agents:visual_dry_run_hitl_notifications"); !allowed {
		return
	}
	// SECURITY: Never derive notification or quick-approval URLs from an agent's HTTP request headers.
	// Only mint external signed quick-approval tokens when a trusted server-side PUBLIC_BASE_URL (or verified branding domain) is configured.
	base, configured := s.configuredPublicBaseURL(ctx, wsID)
	reviewURL := ""
	previewPublicURL := cs.PreviewURL
	if configured {
		quickTok, _ := s.signQuickApprovalToken(ar.ID, ar.WorkspaceID, 48*time.Hour)
		reviewURL = fmt.Sprintf("%s/approvals/quick/%s?token=%s", base, url.PathEscape(ar.ID), url.QueryEscape(quickTok))
		previewPublicURL = fmt.Sprintf("%s/approvals/quick/%s/preview.png?token=%s", base, url.PathEscape(ar.ID), url.QueryEscape(quickTok))
	}
	payload := map[string]any{
		"request_id":                 ar.ID,
		"draft_id":                   cs.DraftID,
		"changeset_id":               cs.ID,
		"resource_type":              ar.ResourceType,
		"resource_id":                cs.ID,
		"agent_id":                   cs.AgentID,
		"agent_name":                 cs.AgentName,
		"title":                      cs.Title,
		"intent_reason":              cs.IntentReason,
		"status":                     ar.Status,
		"review_url":                 reviewURL,
		"preview_url":                previewPublicURL,
		"public_base_url_configured": configured,
		"preview_resolution":         fmt.Sprintf("%dx%d (%s)", cs.PreviewWidth, cs.PreviewHeight, cs.PreviewOrientation),
	}
	s.dispatchNotifications(wsID, "draft.awaiting_approval", payload)
}

// agentRollbackChangeSet enforces ownership, blast-radius, and Draft-Only HITL governance whenever an AI agent
// invokes palinsesto_rollback_changeset (MCP) or rollback (A2A).
func (s *Server) agentRollbackChangeSet(ctx context.Context, agent *db.AgentIdentity, protocolName, csID, intentReason string) (*db.AgentChangeSet, *db.ApprovalRequest, error) {
	if err := s.checkWorkspaceBillingActive(ctx, agent.WorkspaceID); err != nil {
		return nil, nil, err
	}
	if agent.Status == "quarantined" {
		return nil, nil, errors.New("agent is quarantined")
	}
	if agent.AutonomyMode == "read_only" {
		return nil, nil, errors.New("agent autonomy_mode is read_only; rollback is denied")
	}
	if !hasAgentScope(agent, "palinsesto:rollback") {
		return nil, nil, errors.New("missing scope: palinsesto:rollback")
	}
	cs, err := s.repo.GetAgentChangeSet(ctx, csID)
	if err != nil || cs.WorkspaceID != agent.WorkspaceID {
		return nil, nil, errors.New("changeset not found")
	}
	if cs.AgentID != agent.ID {
		s.recordAgentBlastRadiusAudit(ctx, agent, "rollback", fmt.Sprintf("attempted rollback of changeset %s owned by %s", cs.ID, cs.AgentID))
		return nil, nil, errors.New("forbidden: an agent can only roll back its own changesets")
	}
	if cs.Status != "committed" {
		return nil, nil, fmt.Errorf("only committed changesets can be rolled back (status=%q)", cs.Status)
	}
	if err := s.enforceAgentHourlyMutationLimit(ctx, agent); err != nil {
		return nil, nil, err
	}
	var snap changeSetRollbackSnapshot
	if err := json.Unmarshal([]byte(cs.RollbackSnapshotJSON), &snap); err != nil {
		return nil, nil, fmt.Errorf("invalid rollback snapshot: %w", err)
	}
	// Verify current agent blast-radius covers all affected devices & plugins of this changeset.
	affectedGroupSet := map[string]struct{}{}
	for _, devID := range snap.AffectedDeviceIDs {
		dev, dErr := s.repo.GetDevice(ctx, devID)
		if dErr != nil || dev == nil {
			continue
		}
		if !isDeviceVisibleToAgent(agent, *dev) {
			s.recordAgentBlastRadiusAudit(ctx, agent, "rollback", fmt.Sprintf("device %s outside current agent blast-radius policy", dev.ID))
			return nil, nil, fmt.Errorf("blast_radius_denied: device %q is outside current agent policy", dev.ID)
		}
		if dev.GroupID != "" {
			affectedGroupSet[dev.GroupID] = struct{}{}
		}
	}
	for _, pid := range snap.CreatedPluginIDs {
		if !isPluginAllowedForAgent(pid, agent.AllowedPlugins) {
			return nil, nil, fmt.Errorf("blast_radius_plugin_denied: plugin %q outside agent allowed_plugins", pid)
		}
	}
	for _, p := range snap.PreviousInstalledPlugins {
		if !isPluginAllowedForAgent(p.ID, agent.AllowedPlugins) {
			return nil, nil, fmt.Errorf("blast_radius_plugin_denied: plugin %q outside agent allowed_plugins", p.ID)
		}
	}

	simCheck := &palinsestoSimulation{
		AffectedDeviceIDs: snap.AffectedDeviceIDs,
		AffectedDevices:   len(snap.AffectedDeviceIDs),
		HasNonTemplateOps: len(snap.TouchedTemplateIDs) == 0,
	}
	for gid := range affectedGroupSet {
		simCheck.AffectedGroupIDs = append(simCheck.AffectedGroupIDs, gid)
	}

	// Human-approved changesets or draft_only agents CANNOT roll back live directly; escalate to HITL approval.
	canDirectRollback := cs.ApprovalRequestID == "" && s.isAutoPublishAllowed(ctx, agent, simCheck, snap.TouchedTemplateIDs)
	if !canDirectRollback {
		reason := strings.TrimSpace(intentReason)
		if reason == "" {
			reason = "Agent requested rollback of changeset " + cs.ID
		}
		payloadRaw, _ := json.Marshal(map[string]any{
			"changeset_id":       cs.ID,
			"draft_id":           cs.DraftID,
			"agent_id":           agent.ID,
			"agent_name":         agent.Name,
			"delegating_user_id": agent.DelegatingUserID,
			"title":              "Rollback: " + cs.Title,
			"intent_reason":      reason,
			"protocol":           protocolName,
			"affected_count":     cs.AffectedDevices,
		})
		ar := &db.ApprovalRequest{
			WorkspaceID:       agent.WorkspaceID,
			ResourceType:      "agent_changeset_rollback",
			ResourceID:        cs.ID,
			SubmittedBy:       "agent:" + agent.Name,
			Status:            "pending_approval",
			Policy:            "single",
			RequiredApprovals: 1,
			PayloadJSON:       string(payloadRaw),
			Reviews:           []db.ApprovalReview{},
		}
		if err := s.repo.CreateApprovalRequest(ctx, ar); err != nil {
			return nil, nil, err
		}
		s.hub.BroadcastWorkspace(agent.WorkspaceID, "approval_created", ar)
		s.dispatchAgentDraftNotifications(ctx, agent.WorkspaceID, ar, cs)
		return cs, ar, nil
	}

	rolled, rErr := s.rollbackAgentChangeSetWithOptions(ctx, agent.WorkspaceID, cs.ID, "agent:"+agent.ID, true)
	if rErr != nil {
		return nil, nil, rErr
	}
	return rolled, nil, nil
}

func (s *Server) executeApprovedAgentRollback(ctx context.Context, ar *db.ApprovalRequest) {
	if ar == nil {
		return
	}
	_, _ = s.rollbackAgentChangeSetWithOptions(ctx, ar.WorkspaceID, ar.ResourceID, "approval:"+ar.ID, true)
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
		if res != nil {
			res["error"] = err.Error()
			writeJSON(w, http.StatusInternalServerError, res)
			return
		}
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

	// 3. Roll back all auto-published (non-human-approved) committed changesets in LIFO order to restore last human state,
	//    preserving any human edits performed AFTER the agent's commit and NEVER marking a failed restore as rolled_back.
	autoCommitted, _ := s.repo.ListAutoCommittedAgentChangeSetsDesc(ctx, workspaceID, agentID)
	rolledBackCount := 0
	var preservedHumanEdits []string
	var rollbackErrs []string
	for i := range autoCommitted {
		cs := &autoCommitted[i]
		var snap changeSetRollbackSnapshot
		if uErr := json.Unmarshal([]byte(cs.RollbackSnapshotJSON), &snap); uErr != nil {
			cs.ErrorMessage = "invalid rollback snapshot: " + uErr.Error()
			_ = s.repo.SaveAgentChangeSet(ctx, cs)
			rollbackErrs = append(rollbackErrs, fmt.Sprintf("%s: %s", cs.ID, cs.ErrorMessage))
			continue
		}
		preserved, rErr := s.restoreRollbackSnapshotWithOptions(ctx, workspaceID, snap, true)
		if len(preserved) > 0 {
			preservedHumanEdits = append(preservedHumanEdits, preserved...)
		}
		if rErr != nil {
			cs.ErrorMessage = "rollback restore failed: " + rErr.Error()
			_ = s.repo.SaveAgentChangeSet(ctx, cs)
			rollbackErrs = append(rollbackErrs, fmt.Sprintf("%s: %s", cs.ID, rErr.Error()))
			continue
		}
		cs.Status = "rolled_back"
		cs.RolledBackAt = time.Now().UTC().Format(time.RFC3339)
		cs.ErrorMessage = ""
		if saveErr := s.repo.SaveAgentChangeSet(ctx, cs); saveErr != nil {
			rollbackErrs = append(rollbackErrs, fmt.Sprintf("%s: save status failed: %v", cs.ID, saveErr))
			continue
		}
		rolledBackCount++
	}

	// 4. Rebuild, dual-sign with Hybrid PQC (Ed25519 + ML-DSA-65) at monotonically incremented sequence_number,
	//    and push the actual restored human manifest envelope to every approved device.
	var restoredSeq uint64
	signedManifestCount := 0
	if wsModel, wsErr := s.repo.GetWorkspaceByID(ctx, workspaceID); wsErr == nil && wsModel != nil {
		kek := pqc.DeriveKEK(s.jwtSecret)
		kp, keyID, kErr := s.repo.EnsureWorkspaceHybridKeys(ctx, wsModel, kek)
		devs, dErr := s.repo.ListDevices(ctx, workspaceID)
		if dErr == nil {
			for i := range devs {
				dev := &devs[i]
				if dev.PairingStatus != "approved" {
					continue
				}
				manifest := s.buildDeviceManifest(ctx, wsModel, dev, "", "")
				var env protocol.SignedManifestEnvelope
				var signStatus int
				var signErr string
				if dev.CryptoProfile == pqc.ProfileHybridV2 {
					env, signStatus, signErr = s.dualSignManifestForDevice(ctx, wsModel, dev, manifest)
				} else if kErr == nil && kp != nil {
					if seq, sErr := s.repo.NextWorkspaceEnvelopeSeq(ctx, workspaceID); sErr == nil {
						rotCert := parseKeyRotationCert(wsModel.KeyRotationCertJSON)
						if signedEnv, hErr := protocol.SignManifestHybrid(manifest, kp, keyID, seq, rotCert); hErr == nil {
							env = signedEnv
							signStatus = http.StatusOK
						}
					}
				}
				if signStatus == http.StatusOK && signErr == "" {
					if env.EnvelopeV2 != nil && env.EnvelopeV2.SequenceNumber > restoredSeq {
						restoredSeq = env.EnvelopeV2.SequenceNumber
					}
					signedManifestCount++
					s.hub.SendToDevice(dev.ID, "manifest_update", map[string]any{
						"reason":          "agent_revoke_and_rollback",
						"agent_id":        agentID,
						"sequence_number": restoredSeq,
						"crypto_profile":  pqc.ProfileHybridV2,
						"signed_manifest": env,
					})
				} else {
					s.hub.SendToDevice(dev.ID, "manifest_update", map[string]any{
						"reason":          "agent_revoke_and_rollback",
						"agent_id":        agentID,
						"sequence_number": restoredSeq,
						"crypto_profile":  pqc.ProfileHybridV2,
					})
				}
			}
		}
		if restoredSeq == 0 {
			if seq, sErr := s.repo.NextWorkspaceEnvelopeSeq(ctx, workspaceID); sErr == nil {
				restoredSeq = seq
			}
			if kErr == nil && kp != nil && restoredSeq > 0 {
				rotCert := parseKeyRotationCert(wsModel.KeyRotationCertJSON)
				if _, hErr := protocol.SignManifestHybrid(protocol.Manifest{
					Version:     2,
					ManifestID:  fmt.Sprintf("rollback-%d", restoredSeq),
					WorkspaceID: workspaceID,
					IssuedAtUTC: time.Now().UTC().Format(time.RFC3339),
				}, kp, keyID, restoredSeq, rotCert); hErr == nil {
					signedManifestCount++
				}
			}
		}
	}

	updatedAgent, _ := s.repo.GetAgentIdentity(ctx, agentID)
	auditDetails, _ := json.Marshal(map[string]any{
		"agent_id":                          agentID,
		"agent_name":                        existing.Name,
		"revoked_oauth_tokens":              revokedOAuth,
		"closed_mcp_sessions":               closedSessions,
		"deleted_pending_drafts":            deletedDrafts,
		"rolled_back_changesets":            rolledBackCount,
		"preserved_human_edits":             preservedHumanEdits,
		"rollback_errors":                   rollbackErrs,
		"signed_manifest_count":             signedManifestCount,
		"restored_manifest_sequence_number": restoredSeq,
		"crypto_profile":                    pqc.ProfileHybridV2,
		"timestamp_utc":                     time.Now().UTC().Format(time.RFC3339),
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

	if preservedHumanEdits == nil {
		preservedHumanEdits = []string{}
	}
	res := map[string]any{
		"agent":                             updatedAgent,
		"revoked_oauth_tokens":              revokedOAuth,
		"closed_mcp_sessions":               closedSessions,
		"deleted_pending_drafts":            deletedDrafts,
		"rolled_back_changesets":            rolledBackCount,
		"preserved_human_edits":             preservedHumanEdits,
		"signed_manifest_count":             signedManifestCount,
		"restored_manifest_sequence_number": restoredSeq,
		"crypto_profile":                    pqc.ProfileHybridV2,
	}
	if len(rollbackErrs) > 0 {
		res["rollback_errors"] = rollbackErrs
		return res, fmt.Errorf("agent revoked but %d changeset rollback(s) failed: %s", len(rollbackErrs), strings.Join(rollbackErrs, "; "))
	}
	return res, nil
}
