package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/tagexpr"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

var errAgentDeviceOutOfScope = errors.New("blast_radius_tag_denied: device is outside agent allowed tags/groups")

func (s *Server) registerV254AgentSecurityRoutes(mux *http.ServeMux) {
	// OAuth 2.1 with PKCE (S256) discovery & token endpoints
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", s.handleOAuthAuthorizationServerMetadata)
	mux.HandleFunc("GET /api/v1/oauth/authorize", s.handleOAuthAuthorizeGet)
	mux.HandleFunc("POST /api/v1/oauth/authorize", s.requirePermission(rbac.PermAgentsManage, s.handleOAuthAuthorizePost))
	mux.HandleFunc("POST /api/v1/oauth/token", s.handleOAuthToken)
	mux.HandleFunc("POST /api/v1/oauth/revoke", s.handleOAuthRevoke)

	// OpenAPI 3.1 strict schema
	mux.HandleFunc("GET /api/v1/openapi.json", s.handleOpenAPI31Spec)

	// Visual Dry-Run PNG previews (console/agent authenticated & 1-click signed quick-approval token)
	mux.HandleFunc("GET /api/v1/agents/drafts/{draft_id}/preview.png", s.handleAgentDraftPreviewPNG)
	mux.HandleFunc("GET /approvals/quick/{id}/preview.png", s.handleQuickApprovalPreviewPNG)

	// Admin Kill-Switch 1-Click PQC Rollback & Quarantine Management
	mux.HandleFunc("POST /api/v1/agents/{id}/revoke-and-rollback", s.requirePermission(rbac.PermAgentsManage, s.handleRevokeAndRollbackAgent))
	mux.HandleFunc("POST /api/v1/agents/{id}/unquarantine", s.requirePermission(rbac.PermAgentsManage, s.handleUnquarantineAgent))

	// Agent-friendly REST endpoints backing whysignage-cli and OpenAPI 3.1 integrations
	mux.HandleFunc("GET /api/v1/agent/devices", s.handleAgentRESTListDevices)
	mux.HandleFunc("GET /api/v1/agent/devices/{id}/capabilities", s.handleAgentRESTDeviceCapabilities)
	mux.HandleFunc("GET /api/v1/agent/devices/{id}/schedule", s.handleAgentRESTDeviceSchedule)
	mux.HandleFunc("GET /api/v1/agent/plugins/catalog", s.handleAgentRESTPluginsCatalog)
	mux.HandleFunc("GET /api/v1/agent/playlists", s.handleAgentRESTListPlaylists)
	mux.HandleFunc("GET /api/v1/agent/templates", s.handleAgentRESTListTemplates)
	mux.HandleFunc("GET /api/v1/agent/analytics/proof-of-play/summary", s.handleAgentRESTProofOfPlaySummary)
	mux.HandleFunc("POST /api/v1/agent/drafts", s.handleAgentRESTCreateDraft)
	mux.HandleFunc("GET /api/v1/agent/drafts/{draft_id}", s.handleAgentRESTGetDraft)
}

// buildDeviceCapabilitiesResourceForAgent builds the whysignage://devices/{id}/capabilities read-only payload scoped to agent visibility.
func (s *Server) buildDeviceCapabilitiesResourceForAgent(ctx context.Context, agent *db.AgentIdentity, deviceID string) (map[string]any, error) {
	dev, err := s.repo.GetDevice(ctx, deviceID)
	if err != nil || dev == nil || dev.WorkspaceID != agent.WorkspaceID {
		return nil, fmt.Errorf("device not found: %s", deviceID)
	}
	if !isDeviceVisibleToAgent(agent, *dev) {
		return nil, errAgentDeviceOutOfScope
	}
	return s.buildDeviceCapabilitiesResource(ctx, agent.WorkspaceID, deviceID)
}

// buildDeviceCapabilitiesResource builds the whysignage://devices/{id}/capabilities read-only payload.
func (s *Server) buildDeviceCapabilitiesResource(ctx context.Context, wsID, deviceID string) (map[string]any, error) {
	dev, err := s.repo.GetDevice(ctx, deviceID)
	if err != nil || dev == nil || dev.WorkspaceID != wsID {
		return nil, fmt.Errorf("device not found: %s", deviceID)
	}
	caps := dev.DeviceCapabilities
	if caps == nil {
		env := protocol.DefaultCapabilitiesForPlatform(dev.OSType)
		caps = &env
	}
	targetW, targetH, orientation := s.resolveDeviceScreenGeometry(ctx, dev)
	rotDeg := 0
	if cfg, cErr := s.repo.GetDeviceConfig(ctx, dev.ID); cErr == nil && cfg != nil {
		rotDeg = cfg.RotationDegrees
	}
	outputs, _ := s.repo.ListDisplayOutputs(ctx, dev.ID)
	return wrapUntrustedResource("device_capabilities", map[string]any{
		"device_id":           dev.ID,
		"device_name":         sanitizeUntrustedText(dev.Name),
		"status":              dev.Status,
		"os_type":             dev.OSType,
		"platform":            caps.Platform,
		"runtime_engine":      caps.RuntimeEngine,
		"resolution":          fmt.Sprintf("%dx%d", targetW, targetH),
		"width":               targetW,
		"height":              targetH,
		"orientation":         orientation,
		"rotation_degrees":    rotDeg,
		"tags":                dev.Tags,
		"device_capabilities": caps.Capabilities,
		"display_outputs":     outputs,
	}), nil
}

// buildPluginsCatalogResource builds the whysignage://plugins/catalog read-only payload exposing Easy Mode / Pro Mode schemas and workspace entitlements.
func (s *Server) buildPluginsCatalogResource(ctx context.Context, wsID string) (map[string]any, error) {
	installedList, _ := s.repo.ListInstalledPlugins(ctx, wsID)
	installedMap := make(map[string]db.InstalledPlugin, len(installedList))
	for _, p := range installedList {
		installedMap[p.ID] = p
		installedMap[canonicalPluginSlug(p.ID)] = p
	}
	entCtx := s.resolveEntitlementContext(ctx, wsID)

	catalog := pluginstore.OfficialCatalog()
	pluginsOut := make([]map[string]any, 0, len(catalog))
	for _, entry := range catalog {
		easySchema := []plugin.SettingFieldSchema{}
		proSchema := []plugin.SettingFieldSchema{}
		for _, field := range entry.Manifest.SettingsSchema {
			if field.Type == "code_css" {
				// Never encourage agents to author raw CSS fields.
				continue
			}
			if field.TierUI == "pro" {
				proSchema = append(proSchema, field)
			} else {
				easySchema = append(easySchema, field)
			}
		}
		featureDecisions := map[string]any{}
		for _, feat := range entry.Manifest.Features {
			allowed, reqTier := s.entitlements.CanUse(entCtx, feat.Key)
			featureDecisions[feat.Key] = map[string]any{
				"allowed":       allowed,
				"required_tier": reqTier,
				"description":   feat.Description,
			}
		}
		slug := canonicalPluginSlug(entry.ID)
		inst, isInstalled := installedMap[entry.ID]
		if !isInstalled {
			inst, isInstalled = installedMap[slug]
		}
		pluginsOut = append(pluginsOut, map[string]any{
			"id":               entry.ID,
			"slug":             slug,
			"name":             sanitizeUntrustedText(entry.Name),
			"categories":       entry.Categories,
			"version":          entry.Version,
			"installed":        isInstalled,
			"enabled":          isInstalled && inst.Enabled,
			"easy_mode_schema": easySchema,
			"pro_mode_schema":  proSchema,
			"entitlements":     featureDecisions,
		})
	}

	wsEntSummary := map[string]any{
		"deployment_mode": entCtx.DeploymentMode,
		"plan_tier":       entCtx.PlanTier,
		"active_addons":   entCtx.ActiveAddons,
	}
	return wrapUntrustedResource("plugins_catalog", map[string]any{
		"workspace_entitlements": wsEntSummary,
		"plugins":                pluginsOut,
	}), nil
}

// buildDeviceScheduleResourceForAgent builds the whysignage://devices/{id}/schedule read-only payload scoped to agent visibility.
func (s *Server) buildDeviceScheduleResourceForAgent(ctx context.Context, agent *db.AgentIdentity, deviceID string) (map[string]any, error) {
	dev, err := s.repo.GetDevice(ctx, deviceID)
	if err != nil || dev == nil || dev.WorkspaceID != agent.WorkspaceID {
		return nil, fmt.Errorf("device not found: %s", deviceID)
	}
	if !isDeviceVisibleToAgent(agent, *dev) {
		return nil, errAgentDeviceOutOfScope
	}
	return s.buildDeviceScheduleResource(ctx, agent.WorkspaceID, deviceID)
}

// buildDeviceScheduleResource builds the whysignage://devices/{id}/schedule read-only payload.
func (s *Server) buildDeviceScheduleResource(ctx context.Context, wsID, deviceID string) (map[string]any, error) {
	dev, err := s.repo.GetDevice(ctx, deviceID)
	if err != nil || dev == nil || dev.WorkspaceID != wsID {
		return nil, fmt.Errorf("device not found: %s", deviceID)
	}
	var currentTpl any
	if dev.TemplateID != "" {
		if tpl, tErr := s.repo.GetTemplate(ctx, dev.TemplateID); tErr == nil && tpl.WorkspaceID == wsID {
			currentTpl = map[string]any{
				"id":     tpl.ID,
				"name":   sanitizeUntrustedText(tpl.Name),
				"width":  tpl.Width,
				"height": tpl.Height,
				"zones":  tpl.Zones,
			}
		}
	}
	allScheds, _ := s.repo.ListTemplateSchedules(ctx, wsID)
	matchingScheds := []db.TemplateSchedule{}
	for _, sc := range allScheds {
		if !sc.Enabled {
			continue
		}
		matched := len(sc.TargetDeviceIDs) == 0 && strings.TrimSpace(sc.TargetTagExpr) == ""
		if !matched && slices.Contains(sc.TargetDeviceIDs, dev.ID) {
			matched = true
		}
		if !matched && strings.TrimSpace(sc.TargetTagExpr) != "" {
			if ok, mErr := tagexpr.Matches(sc.TargetTagExpr, dev.Tags); mErr == nil && ok {
				matched = true
			}
		}
		if matched {
			matchingScheds = append(matchingScheds, sc)
		}
	}
	allOvs, _ := s.repo.ListZoneOverrides(ctx, wsID)
	matchingOvs := []db.ZoneOverride{}
	for _, ov := range allOvs {
		if !ov.Enabled {
			continue
		}
		matched := len(ov.TargetDeviceIDs) == 0 && strings.TrimSpace(ov.TargetTagExpr) == ""
		if !matched && slices.Contains(ov.TargetDeviceIDs, dev.ID) {
			matched = true
		}
		if !matched && strings.TrimSpace(ov.TargetTagExpr) != "" {
			if ok, mErr := tagexpr.Matches(ov.TargetTagExpr, dev.Tags); mErr == nil && ok {
				matched = true
			}
		}
		if matched {
			matchingOvs = append(matchingOvs, ov)
		}
	}

	return wrapUntrustedResource("device_schedule", map[string]any{
		"device_id":          dev.ID,
		"device_name":        sanitizeUntrustedText(dev.Name),
		"status":             dev.Status,
		"online":             strings.EqualFold(dev.Status, "online"),
		"last_heartbeat":     dev.LastHeartbeat,
		"assigned_template":  currentTpl,
		"template_schedules": matchingScheds,
		"zone_overrides":     matchingOvs,
	}), nil
}

// buildProofOfPlaySummaryResourceForAgent builds the whysignage://analytics/proof-of-play/summary read-only payload filtered to agent-visible devices.
func (s *Server) buildProofOfPlaySummaryResourceForAgent(ctx context.Context, agent *db.AgentIdentity) (map[string]any, error) {
	wsID := agent.WorkspaceID
	devs, err := s.repo.ListDevices(ctx, wsID)
	if err != nil {
		return nil, err
	}
	visibleDevIDs := make(map[string]struct{}, len(devs))
	for _, d := range devs {
		if isDeviceVisibleToAgent(agent, d) {
			visibleDevIDs[d.ID] = struct{}{}
		}
	}
	records, err := s.repo.ListProofOfPlay(ctx, wsID, "", 1000)
	if err != nil {
		return nil, err
	}
	var totalPlayedMs int64
	totalPlays := 0
	byDevice := map[string]int{}
	byMedia := map[string]int{}
	for _, rec := range records {
		if _, ok := visibleDevIDs[rec.DeviceID]; !ok {
			continue
		}
		totalPlays++
		totalPlayedMs += rec.PlayedMs
		byDevice[rec.DeviceID]++
		byMedia[rec.MediaID]++
	}
	campaignsSummary := []map[string]any{}
	if camps, cErr := s.repo.ListOpsSponsorCampaigns(ctx, wsID); cErr == nil {
		for _, c := range camps {
			agg, aErr := s.repo.AggregateSponsorProofOfPlay(ctx, c)
			entry := map[string]any{
				"campaign_id":    c.ID,
				"sponsor_name":   sanitizeUntrustedText(c.SponsorName),
				"campaign_tag":   sanitizeUntrustedText(c.CampaignTag),
				"target_sov_pct": c.SoVWeightPct,
				"active":         c.Enabled,
			}
			if aErr == nil {
				entry["impressions"] = agg.TotalPlays
				entry["total_played_ms"] = agg.TotalPlayedMs
				entry["fulfillment_pct"] = agg.FulfillmentPct
			}
			campaignsSummary = append(campaignsSummary, entry)
		}
	}
	return wrapUntrustedResource("proof_of_play_summary", map[string]any{
		"total_plays":       totalPlays,
		"total_played_ms":   totalPlayedMs,
		"plays_by_device":   byDevice,
		"plays_by_media":    byMedia,
		"sponsor_campaigns": campaignsSummary,
	}), nil
}
