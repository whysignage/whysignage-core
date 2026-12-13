package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/entitlements"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

const opsMaxFetchBytes = 5 << 20 // 5 MB anti-DoS cap per spec

// SetOpsHTTPClient overrides the HTTP client used by the v2.38 operational suite (for unit tests).
func (s *Server) SetOpsHTTPClient(c *http.Client) {
	if c != nil {
		s.opsHTTP = c
	}
}

// SetEntitlementResolver overrides the entitlement resolver on the server (for unit tests).
func (s *Server) SetEntitlementResolver(r *entitlements.EntitlementResolver) {
	s.entitlements = r
}

func (s *Server) registerV238OpsRoutes(mux *http.ServeMux) {
	// Entitlements API
	mux.HandleFunc("GET /api/v1/entitlements", s.requireUser(s.handleGetEntitlements))
	mux.HandleFunc("PUT /api/v1/entitlements", s.requirePermission(rbac.PermWorkspaceManage, s.handleUpdateEntitlements))

	// 1. sheets-sync
	mux.HandleFunc("GET /api/v1/ops/sheets", s.requireAnyPermission(s.handleListOpsSheets, rbac.PermOpsRead, rbac.PermTemplatesRead))
	mux.HandleFunc("POST /api/v1/ops/sheets", s.requireAnyPermission(s.handleCreateOpsSheets, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("PUT /api/v1/ops/sheets/{id}", s.requireAnyPermission(s.handleUpdateOpsSheets, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("DELETE /api/v1/ops/sheets/{id}", s.requireAnyPermission(s.handleDeleteOpsSheets, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/ops/sheets/{id}/sync", s.requireAnyPermission(s.handleSyncOpsSheets, rbac.PermOpsManage, rbac.PermOpsRead, rbac.PermTemplatesWrite))
	mux.HandleFunc("GET /api/v1/public/ops/sheets/{slug}/data", s.handlePublicOpsSheetsData)
	mux.HandleFunc("GET /ops/sheets/{slug}", s.handlePublicOpsSheetsPage)

	// 2. auth-dashboard-proxy
	mux.HandleFunc("GET /api/v1/ops/auth-proxies", s.requireAnyPermission(s.handleListOpsAuthProxies, rbac.PermOpsRead, rbac.PermTemplatesRead))
	mux.HandleFunc("POST /api/v1/ops/auth-proxies", s.requireAnyPermission(s.handleCreateOpsAuthProxy, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("PUT /api/v1/ops/auth-proxies/{id}", s.requireAnyPermission(s.handleUpdateOpsAuthProxy, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("DELETE /api/v1/ops/auth-proxies/{id}", s.requireAnyPermission(s.handleDeleteOpsAuthProxy, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/ops/auth-proxies/{id}/token", s.requireAnyPermission(s.handleIssueAuthProxyToken, rbac.PermOpsManage, rbac.PermOpsRead))
	mux.HandleFunc("POST /api/v1/ops/auth-proxies/{id}/snapshot", s.requireAnyPermission(s.handleUploadAuthProxySnapshot, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("GET /api/v1/public/ops/proxy/{slug}", s.handlePublicOpsAuthProxyFetch)
	mux.HandleFunc("GET /api/v1/public/ops/proxy/{slug}/snapshot", s.handlePublicOpsAuthProxySnapshot)

	// 3. room-signage
	mux.HandleFunc("GET /api/v1/ops/rooms", s.requireAnyPermission(s.handleListOpsRooms, rbac.PermOpsRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/ops/rooms", s.requireAnyPermission(s.handleCreateOpsRoom, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("PUT /api/v1/ops/rooms/{id}", s.requireAnyPermission(s.handleUpdateOpsRoom, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("DELETE /api/v1/ops/rooms/{id}", s.requireAnyPermission(s.handleDeleteOpsRoom, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/ops/rooms/{id}/sync", s.requireAnyPermission(s.handleSyncOpsRoom, rbac.PermOpsManage, rbac.PermOpsRead))
	mux.HandleFunc("GET /api/v1/public/ops/rooms/{slug}/state", s.handlePublicOpsRoomState)
	mux.HandleFunc("GET /api/v1/public/ops/rooms/{slug}/qr.svg", s.handlePublicOpsRoomQR)
	mux.HandleFunc("POST /api/v1/public/ops/rooms/{slug}/book", s.handlePublicOpsRoomInstantBook)
	mux.HandleFunc("GET /ops/room/{slug}", s.handlePublicOpsRoomPage)

	// 4. emergency-override
	mux.HandleFunc("GET /api/v1/ops/emergency/presets", s.requireAnyPermission(s.handleListEmergencyPresets, rbac.PermOpsRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/ops/emergency/presets", s.requireAnyPermission(s.handleCreateEmergencyPreset, rbac.PermOpsManage, rbac.PermEmergencyTrigger))
	mux.HandleFunc("PUT /api/v1/ops/emergency/presets/{id}", s.requireAnyPermission(s.handleUpdateEmergencyPreset, rbac.PermOpsManage, rbac.PermEmergencyTrigger))
	mux.HandleFunc("DELETE /api/v1/ops/emergency/presets/{id}", s.requireAnyPermission(s.handleDeleteEmergencyPreset, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("GET /api/v1/ops/emergency/logs", s.requireAnyPermission(s.handleListEmergencyLogs, rbac.PermOpsRead, rbac.PermAnalyticsRead))
	mux.HandleFunc("POST /api/v1/ops/emergency/trigger", s.requireAnyPermission(s.handleTriggerEmergencyOverride, rbac.PermEmergencyTrigger, rbac.PermOpsManage))
	mux.HandleFunc("POST /api/v1/ops/emergency/clear", s.requireAnyPermission(s.handleClearEmergencyOverride, rbac.PermEmergencyTrigger, rbac.PermOpsManage))
	mux.HandleFunc("POST /api/v1/ops/emergency/cap", s.requireAnyPermission(s.handleEmergencyCAPIngest, rbac.PermEmergencyTrigger, rbac.PermOpsManage))
	mux.HandleFunc("POST /api/v1/ops/emergency/mqtt-ingest", s.requireAnyPermission(s.handleEmergencyMQTTIngest, rbac.PermEmergencyTrigger, rbac.PermOpsManage))
	mux.HandleFunc("POST /api/v1/public/ops/emergency/webhook/{preset_id}", s.handlePublicEmergencyWebhook)

	// 5. quick-store-remote
	mux.HandleFunc("GET /api/v1/ops/remotes", s.requireAnyPermission(s.handleListStoreRemotes, rbac.PermOpsRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/ops/remotes", s.requireAnyPermission(s.handleCreateStoreRemote, rbac.PermOpsManage, rbac.PermDevicesWrite))
	mux.HandleFunc("PUT /api/v1/ops/remotes/{id}", s.requireAnyPermission(s.handleUpdateStoreRemote, rbac.PermOpsManage, rbac.PermDevicesWrite))
	mux.HandleFunc("DELETE /api/v1/ops/remotes/{id}", s.requireAnyPermission(s.handleDeleteStoreRemote, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/ops/remotes/{id}/pins", s.requireAnyPermission(s.handleCreateRemotePin, rbac.PermOpsManage, rbac.PermDevicesWrite))
	mux.HandleFunc("DELETE /api/v1/ops/remotes/{id}/pins/{pin_id}", s.requireAnyPermission(s.handleDeleteRemotePin, rbac.PermOpsManage, rbac.PermDevicesWrite))
	mux.HandleFunc("GET /api/v1/ops/remotes/{id}/audit", s.requireAnyPermission(s.handleListRemoteAudit, rbac.PermOpsRead, rbac.PermAnalyticsRead))
	mux.HandleFunc("GET /api/v1/ops/remotes/{id}/qr.svg", s.requireAnyPermission(s.handleGetRemoteQR, rbac.PermOpsRead, rbac.PermDevicesRead))
	mux.HandleFunc("GET /r/{short_token}", s.handlePublicStoreRemotePWA)
	mux.HandleFunc("POST /api/v1/public/ops/remote/{short_token}/activate", s.handlePublicRemoteActivate)
	mux.HandleFunc("POST /api/v1/public/ops/remote/{short_token}/restore", s.handlePublicRemoteRestore)

	// 6. social-reviews
	mux.HandleFunc("GET /api/v1/ops/reviews/sources", s.requireAnyPermission(s.handleListReviewSources, rbac.PermOpsRead, rbac.PermTemplatesRead))
	mux.HandleFunc("POST /api/v1/ops/reviews/sources", s.requireAnyPermission(s.handleCreateReviewSource, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("PUT /api/v1/ops/reviews/sources/{id}", s.requireAnyPermission(s.handleUpdateReviewSource, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("DELETE /api/v1/ops/reviews/sources/{id}", s.requireAnyPermission(s.handleDeleteReviewSource, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/ops/reviews/sources/{id}/sync", s.requireAnyPermission(s.handleSyncReviewSource, rbac.PermOpsManage, rbac.PermOpsRead))
	mux.HandleFunc("POST /api/v1/ops/reviews/sources/{id}/items", s.requireAnyPermission(s.handleAddManualReview, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("GET /api/v1/ops/reviews/sources/{id}/items", s.requireAnyPermission(s.handleListSourceReviews, rbac.PermOpsRead, rbac.PermTemplatesRead))
	mux.HandleFunc("PATCH /api/v1/ops/reviews/items/{item_id}", s.requireAnyPermission(s.handleModerateReview, rbac.PermOpsManage, rbac.PermApprovalsReview))
	mux.HandleFunc("DELETE /api/v1/ops/reviews/items/{item_id}", s.requireAnyPermission(s.handleDeleteReviewItem, rbac.PermOpsManage))
	mux.HandleFunc("GET /api/v1/public/ops/reviews/{slug}/data", s.handlePublicReviewsData)
	mux.HandleFunc("GET /api/v1/public/ops/reviews/{slug}/qr.svg", s.handlePublicReviewsQR)
	mux.HandleFunc("GET /ops/reviews/{slug}", s.handlePublicReviewsPage)

	// 7. sponsor-sov
	mux.HandleFunc("GET /api/v1/ops/sponsors/campaigns", s.requireAnyPermission(s.handleListSponsorCampaigns, rbac.PermOpsRead, rbac.PermAnalyticsRead))
	mux.HandleFunc("POST /api/v1/ops/sponsors/campaigns", s.requireAnyPermission(s.handleCreateSponsorCampaign, rbac.PermOpsManage, rbac.PermPlaylistsWrite))
	mux.HandleFunc("PUT /api/v1/ops/sponsors/campaigns/{id}", s.requireAnyPermission(s.handleUpdateSponsorCampaign, rbac.PermOpsManage, rbac.PermPlaylistsWrite))
	mux.HandleFunc("DELETE /api/v1/ops/sponsors/campaigns/{id}", s.requireAnyPermission(s.handleDeleteSponsorCampaign, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("GET /api/v1/ops/sponsors/campaigns/{id}/stats", s.requireAnyPermission(s.handleGetSponsorCampaignStats, rbac.PermOpsRead, rbac.PermAnalyticsRead))
	mux.HandleFunc("GET /api/v1/public/ops/sponsor-report/{token}", s.handlePublicSponsorReportJSON)
	mux.HandleFunc("GET /api/v1/public/ops/sponsor-report/{token}/csv", s.handlePublicSponsorReportCSV)
	mux.HandleFunc("GET /sponsor/report/{token}", s.handlePublicSponsorReportPage)

	// 8. weather-triggers
	mux.HandleFunc("GET /api/v1/ops/weather-triggers", s.requireAnyPermission(s.handleListWeatherTriggers, rbac.PermOpsRead, rbac.PermWeatherRead))
	mux.HandleFunc("POST /api/v1/ops/weather-triggers", s.requireAnyPermission(s.handleCreateWeatherTrigger, rbac.PermOpsManage, rbac.PermWeatherManage))
	mux.HandleFunc("PUT /api/v1/ops/weather-triggers/{id}", s.requireAnyPermission(s.handleUpdateWeatherTrigger, rbac.PermOpsManage, rbac.PermWeatherManage))
	mux.HandleFunc("DELETE /api/v1/ops/weather-triggers/{id}", s.requireAnyPermission(s.handleDeleteWeatherTrigger, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/ops/weather-triggers/evaluate", s.requireAnyPermission(s.handleEvaluateWeatherTriggers, rbac.PermOpsManage, rbac.PermWeatherManage))
	mux.HandleFunc("GET /api/v1/ops/weather-triggers/{id}/logs", s.requireAnyPermission(s.handleListWeatherTriggerLogs, rbac.PermOpsRead, rbac.PermWeatherRead))
}

func (s *Server) resolveEntitlementContext(ctx context.Context, workspaceID string) entitlements.EntitlementContext {
	base := entitlements.DefaultContextFromEnv()
	if rec, err := s.repo.GetWorkspaceEntitlements(ctx, workspaceID); err == nil && rec != nil {
		base.DeploymentMode = entitlements.NormalizeDeploymentMode(rec.DeploymentMode)
		base.PlanTier = entitlements.NormalizeTier(rec.PlanTier)
		base.ActiveAddons = rec.ActiveAddons
		if rec.OverrideFlags != nil {
			base.OverrideFlags = rec.OverrideFlags
		}
	}
	if policy := s.remoteWorkspacePolicy(); policy != nil {
		if rem, ok, _ := policy.ResolveEntitlements(ctx, workspaceID); ok {
			base.DeploymentMode = entitlements.DeploymentCloud
			base.PlanTier = entitlements.NormalizeTier(rem.PlanTier)
			base.OverrideFlags = map[string]bool{}
			seen := make(map[string]struct{}, len(rem.ActiveAddons))
			merged := make([]string, 0, len(rem.ActiveAddons))
			for _, a := range rem.ActiveAddons {
				if clean := strings.TrimSpace(a); clean != "" {
					if _, dup := seen[clean]; !dup {
						seen[clean] = struct{}{}
						merged = append(merged, clean)
					}
				}
			}
			base.ActiveAddons = merged
		}
	}
	return base
}

func (s *Server) checkFeatureAllowed(ctx context.Context, workspaceID, featureKey string) (bool, string) {
	if s.entitlements == nil {
		return true, entitlements.TierFreeSelfHosted
	}
	ectx := s.resolveEntitlementContext(ctx, workspaceID)
	return s.entitlements.CanUse(ectx, featureKey)
}

func (s *Server) requireEntitlement(w http.ResponseWriter, r *http.Request, workspaceID, featureKey string) bool {
	allowed, requiredTier := s.checkFeatureAllowed(r.Context(), workspaceID, featureKey)
	if allowed {
		return true
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusPaymentRequired)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":            "feature requires upgrade or add-on in cloud mode",
		"feature_key":      featureKey,
		"required_tier":    requiredTier,
		"upgrade_required": true,
	})
	return false
}

func (s *Server) handleGetEntitlements(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ectx := s.resolveEntitlementContext(r.Context(), claims.WorkspaceID)
	decisions := map[string]entitlements.FeatureDecision{}
	if s.entitlements != nil {
		decisions = s.entitlements.EvaluateAll(ectx)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"context":  ectx,
		"features": decisions,
		"managed":  s.remoteWorkspacePolicy() != nil,
	})
}

func (s *Server) handleUpdateEntitlements(w http.ResponseWriter, r *http.Request) {
	if s.remoteWorkspacePolicy() != nil {
		writeError(w, http.StatusForbidden, "entitlements are managed automatically by your WhySignage Cloud subscription")
		return
	}
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		DeploymentMode string          `json:"deployment_mode"`
		PlanTier       string          `json:"plan_tier"`
		ActiveAddons   []string        `json:"active_addons"`
		OverrideFlags  map[string]bool `json:"override_flags"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	rec := &db.WorkspaceEntitlementRecord{
		WorkspaceID:    claims.WorkspaceID,
		DeploymentMode: entitlements.NormalizeDeploymentMode(req.DeploymentMode),
		PlanTier:       entitlements.NormalizeTier(req.PlanTier),
		ActiveAddons:   req.ActiveAddons,
		OverrideFlags:  req.OverrideFlags,
	}
	if rec.DeploymentMode == entitlements.DeploymentSelfHosted && strings.TrimSpace(req.PlanTier) == "" {
		rec.PlanTier = entitlements.TierFreeSelfHosted
	}
	if rec.ActiveAddons == nil {
		rec.ActiveAddons = []string{}
	}
	if rec.OverrideFlags == nil {
		rec.OverrideFlags = map[string]bool{}
	}
	if err := s.repo.UpsertWorkspaceEntitlements(r.Context(), rec); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ectx := s.resolveEntitlementContext(r.Context(), claims.WorkspaceID)
	decisions := map[string]entitlements.FeatureDecision{}
	if s.entitlements != nil {
		decisions = s.entitlements.EvaluateAll(ectx)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"context":  ectx,
		"features": decisions,
	})
}

// retainIntegrationOrigin prevents custom headers from being forwarded to a
// different destination while preserving the original guarded redirect check.
func retainIntegrationOrigin(c *http.Client) *http.Client {
	scoped := *c
	origin := func(u *url.URL) string { return strings.ToLower(u.Scheme + "://" + u.Host) }
	scoped.CheckRedirect = func(next *http.Request, prior []*http.Request) error {
		if len(prior) == 0 || len(prior) >= 10 || origin(next.URL) != origin(prior[0].URL) {
			return errors.New("redirect blocked for authenticated integration")
		}
		if c.CheckRedirect != nil {
			return c.CheckRedirect(next, prior)
		}
		return nil
	}
	return &scoped
}

func (s *Server) safeFetchURL(ctx context.Context, rawURL string, headers map[string]string) ([]byte, int, http.Header, error) {
	if err := netguard.ValidateURL(rawURL, netguard.AllowPrivateURLs()); err != nil {
		return nil, 0, nil, err
	}
	c := s.opsHTTP
	if c == nil {
		c = netguard.NewHTTPClient(10*time.Second, netguard.AllowPrivateURLs())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, nil, err
	}
	req.Header.Set("User-Agent", "WhySignage-Core/2.38")
	for k, v := range headers {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}
	if len(headers) != 0 {
		c = retainIntegrationOrigin(c)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, opsMaxFetchBytes+1))
	if err != nil {
		return nil, resp.StatusCode, resp.Header, err
	}
	if len(body) > opsMaxFetchBytes {
		return nil, resp.StatusCode, resp.Header, errors.New("upstream response exceeds 5 MB limit")
	}
	return body, resp.StatusCode, resp.Header, nil
}

func sha256HexBytes(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func sha256JSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return sha256HexBytes(b)
}

// appendOpsDataSources embeds offline-first SHA-256 verified snapshots for sheets-sync, room-signage, and social-reviews
// directly inside the PQC-signed device manifest.
func (s *Server) appendOpsDataSources(ctx context.Context, workspaceID string, dst *[]protocol.DataSourceSnapshotSpec) {
	if dst == nil {
		return
	}
	if sheets, err := s.repo.ListOpsSheetsFeeds(ctx, workspaceID); err == nil {
		for _, sh := range sheets {
			if len(sh.CachedRows) == 0 && sh.PayloadSHA256 == "" {
				continue
			}
			rows := make([]map[string]any, 0, len(sh.CachedRows)+1)
			rows = append(rows, map[string]any{
				"_meta":          true,
				"slug":           sh.Slug,
				"theme_preset":   sh.ThemePreset,
				"payload_sha256": sh.PayloadSHA256,
			})
			rows = append(rows, sh.CachedRows...)
			*dst = append(*dst, protocol.DataSourceSnapshotSpec{
				ID:         "ops-sheet-" + sh.ID,
				Name:       sh.Name,
				Kind:       "ops_sheets",
				CachedRows: rows,
				SyncedAt:   sh.LastSyncedAt,
			})
		}
	}
	if rooms, err := s.repo.ListOpsMeetingRooms(ctx, workspaceID); err == nil {
		for _, rm := range rooms {
			bookings, _ := s.repo.ListOpsRoomBookings(ctx, rm.ID)
			timeline := mergeRoomTimeline(rm, bookings)
			rows := make([]map[string]any, 0, len(timeline)+1)
			rows = append(rows, map[string]any{
				"_meta":          true,
				"slug":           rm.Slug,
				"privacy_mode":   rm.PrivacyMode,
				"payload_sha256": sha256JSON(timeline),
			})
			for _, ev := range timeline {
				rows = append(rows, map[string]any{
					"uid":       ev.UID,
					"title":     ev.Title,
					"start_utc": ev.StartUTC,
					"end_utc":   ev.EndUTC,
					"source":    ev.Source,
				})
			}
			*dst = append(*dst, protocol.DataSourceSnapshotSpec{
				ID:         "ops-room-" + rm.ID,
				Name:       rm.Name,
				Kind:       "ops_room",
				CachedRows: rows,
				SyncedAt:   rm.LastSyncedAt,
			})
		}
	}
	if revSources, err := s.repo.ListOpsReviewSources(ctx, workspaceID); err == nil {
		for _, src := range revSources {
			items, _ := s.repo.ListOpsReviews(ctx, src.ID)
			filtered := filterPublicReviews(src, items, true)
			rows := make([]map[string]any, 0, len(filtered)+1)
			rows = append(rows, map[string]any{
				"_meta":          true,
				"slug":           src.Slug,
				"payload_sha256": sha256JSON(filtered),
			})
			for _, rv := range filtered {
				rows = append(rows, map[string]any{
					"id":           rv.ID,
					"author_name":  rv.AuthorName,
					"rating":       rv.Rating,
					"comment":      rv.Comment,
					"published_at": rv.PublishedAt,
				})
			}
			*dst = append(*dst, protocol.DataSourceSnapshotSpec{
				ID:         "ops-reviews-" + src.ID,
				Name:       src.Name,
				Kind:       "ops_reviews",
				CachedRows: rows,
				SyncedAt:   src.LastSyncedAt,
			})
		}
	}
}
