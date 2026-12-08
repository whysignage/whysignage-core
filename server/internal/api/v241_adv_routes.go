package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
	"github.com/whysignage/whysignage-core/server/internal/workers"
)

func (s *Server) registerV241AdvancedRoutes(mux *http.ServeMux) {
	// Pre-publish capability check for hardware plugins (eco-power-cec, scan-and-check)
	mux.HandleFunc("GET /api/v1/adv/capabilities/check", s.requireAnyPermission(s.handleAdvCapabilitiesCheck, rbac.PermOpsRead, rbac.PermDevicesRead))

	// Plugin 9: eco-power-cec
	mux.HandleFunc("GET /api/v1/adv/eco-power", s.requireAnyPermission(s.handleListAdvEcoPower, rbac.PermOpsRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/adv/eco-power", s.requireAnyPermission(s.handleCreateAdvEcoPower, rbac.PermOpsManage, rbac.PermDevicesWrite))
	mux.HandleFunc("PUT /api/v1/adv/eco-power/{id}", s.requireAnyPermission(s.handleUpdateAdvEcoPower, rbac.PermOpsManage, rbac.PermDevicesWrite))
	mux.HandleFunc("DELETE /api/v1/adv/eco-power/{id}", s.requireAnyPermission(s.handleDeleteAdvEcoPower, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/adv/eco-power/{id}/apply", s.requireAnyPermission(s.handleApplyAdvEcoPower, rbac.PermOpsManage, rbac.PermDevicesWrite))
	mux.HandleFunc("POST /api/v1/adv/eco-power/{id}/record", s.requireAnyPermission(s.handleRecordAdvEcoPower, rbac.PermOpsManage, rbac.PermDevicesWrite))
	mux.HandleFunc("GET /api/v1/adv/eco-power/esg-report", s.requireAnyPermission(s.handleGetAdvEcoESGReport, rbac.PermOpsRead, rbac.PermAnalyticsRead))
	mux.HandleFunc("GET /api/v1/adv/eco-power/esg-report.csv", s.requireAnyPermission(s.handleGetAdvEcoESGCSV, rbac.PermOpsRead, rbac.PermAnalyticsRead))
	mux.HandleFunc("GET /api/v1/adv/eco-power/esg-report.pdf", s.requireAnyPermission(s.handleGetAdvEcoESGPDF, rbac.PermOpsRead, rbac.PermAnalyticsRead))
	mux.HandleFunc("GET /api/v1/public/adv/eco-power/{slug}/status", s.handlePublicAdvEcoPowerStatus)

	// Plugin 10: internal-comms-bridge
	mux.HandleFunc("GET /api/v1/adv/comms-bridges", s.requireAnyPermission(s.handleListAdvCommsBridges, rbac.PermOpsRead, rbac.PermTemplatesRead))
	mux.HandleFunc("POST /api/v1/adv/comms-bridges", s.requireAnyPermission(s.handleCreateAdvCommsBridge, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("PUT /api/v1/adv/comms-bridges/{id}", s.requireAnyPermission(s.handleUpdateAdvCommsBridge, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("DELETE /api/v1/adv/comms-bridges/{id}", s.requireAnyPermission(s.handleDeleteAdvCommsBridge, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/adv/comms-bridges/{id}/sync", s.requireAnyPermission(s.handleSyncAdvCommsBridge, rbac.PermOpsManage, rbac.PermOpsRead))
	mux.HandleFunc("GET /api/v1/adv/comms-bridges/{id}/messages", s.requireAnyPermission(s.handleListAdvCommsMessages, rbac.PermOpsRead, rbac.PermTemplatesRead))
	mux.HandleFunc("PATCH /api/v1/adv/comms-messages/{msg_id}", s.requireAnyPermission(s.handleModerateAdvCommsMessage, rbac.PermOpsManage, rbac.PermApprovalsReview))
	mux.HandleFunc("POST /api/v1/public/adv/comms/{slug}/webhook", s.handlePublicAdvCommsWebhook)
	mux.HandleFunc("GET /api/v1/public/adv/comms/{slug}/feed", s.handlePublicAdvCommsFeed)

	// Plugin 11: auto-localizer
	mux.HandleFunc("GET /api/v1/adv/localizer", s.requireAnyPermission(s.handleListAdvLocalizer, rbac.PermOpsRead, rbac.PermTemplatesRead))
	mux.HandleFunc("POST /api/v1/adv/localizer", s.requireAnyPermission(s.handleCreateAdvLocalizer, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("PUT /api/v1/adv/localizer/{id}", s.requireAnyPermission(s.handleUpdateAdvLocalizer, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("DELETE /api/v1/adv/localizer/{id}", s.requireAnyPermission(s.handleDeleteAdvLocalizer, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/adv/localizer/{id}/translate", s.requireAnyPermission(s.handleTranslateAdvLocalizer, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("PUT /api/v1/adv/localizer/{id}/translations", s.requireAnyPermission(s.handleSaveAdvLocalizerTranslations, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("GET /api/v1/public/adv/localizer/{slug}/data", s.handlePublicAdvLocalizerData)
	mux.HandleFunc("GET /api/v1/public/adv/localizer/{slug}/qr.svg", s.handlePublicAdvLocalizerQR)
	mux.HandleFunc("POST /api/v1/public/adv/localizer/{slug}/switch", s.handlePublicAdvLocalizerSwitch)
	mux.HandleFunc("GET /adv/lang/{slug}", s.handlePublicAdvLocalizerPage)

	// Plugin 12: transit-departures
	mux.HandleFunc("GET /api/v1/adv/transit", s.requireAnyPermission(s.handleListAdvTransit, rbac.PermOpsRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/adv/transit", s.requireAnyPermission(s.handleCreateAdvTransit, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("PUT /api/v1/adv/transit/{id}", s.requireAnyPermission(s.handleUpdateAdvTransit, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("DELETE /api/v1/adv/transit/{id}", s.requireAnyPermission(s.handleDeleteAdvTransit, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/adv/transit/{id}/sync", s.requireAnyPermission(s.handleSyncAdvTransit, rbac.PermOpsManage, rbac.PermOpsRead))
	mux.HandleFunc("GET /api/v1/public/adv/transit/{slug}/board", s.handlePublicAdvTransitBoard)

	// Plugin 13: smart-web-clipper
	mux.HandleFunc("GET /api/v1/adv/clippers", s.requireAnyPermission(s.handleListAdvClippers, rbac.PermOpsRead, rbac.PermTemplatesRead))
	mux.HandleFunc("POST /api/v1/adv/clippers", s.requireAnyPermission(s.handleCreateAdvClipper, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("PUT /api/v1/adv/clippers/{id}", s.requireAnyPermission(s.handleUpdateAdvClipper, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("DELETE /api/v1/adv/clippers/{id}", s.requireAnyPermission(s.handleDeleteAdvClipper, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/adv/clippers/{id}/capture", s.requireAnyPermission(s.handleCaptureAdvClipper, rbac.PermOpsManage, rbac.PermOpsRead))
	mux.HandleFunc("GET /api/v1/public/adv/clippers/{slug}/snapshot", s.handlePublicAdvClipperSnapshot)

	// Plugin 14: scan-and-check
	mux.HandleFunc("GET /api/v1/adv/scan-kiosks", s.requireAnyPermission(s.handleListAdvScanKiosks, rbac.PermOpsRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/adv/scan-kiosks", s.requireAnyPermission(s.handleCreateAdvScanKiosk, rbac.PermOpsManage, rbac.PermDevicesWrite))
	mux.HandleFunc("PUT /api/v1/adv/scan-kiosks/{id}", s.requireAnyPermission(s.handleUpdateAdvScanKiosk, rbac.PermOpsManage, rbac.PermDevicesWrite))
	mux.HandleFunc("DELETE /api/v1/adv/scan-kiosks/{id}", s.requireAnyPermission(s.handleDeleteAdvScanKiosk, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/adv/scan-kiosks/{id}/import", s.requireAnyPermission(s.handleImportAdvScanCatalog, rbac.PermOpsManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("GET /api/v1/adv/scan-kiosks/{id}/analytics", s.requireAnyPermission(s.handleGetAdvScanAnalytics, rbac.PermOpsRead, rbac.PermAnalyticsRead))
	mux.HandleFunc("GET /api/v1/public/adv/scan/{slug}/catalog", s.handlePublicAdvScanCatalog)
	mux.HandleFunc("POST /api/v1/public/adv/scan/{slug}/lookup", s.handlePublicAdvScanLookup)

	// Plugin 15: programmatic-dooh
	mux.HandleFunc("GET /api/v1/adv/dooh-vast", s.requireAnyPermission(s.handleListAdvDOOHVast, rbac.PermOpsRead, rbac.PermAnalyticsRead))
	mux.HandleFunc("POST /api/v1/adv/dooh-vast", s.requireAnyPermission(s.handleCreateAdvDOOHVast, rbac.PermOpsManage, rbac.PermPlaylistsWrite))
	mux.HandleFunc("PUT /api/v1/adv/dooh-vast/{id}", s.requireAnyPermission(s.handleUpdateAdvDOOHVast, rbac.PermOpsManage, rbac.PermPlaylistsWrite))
	mux.HandleFunc("DELETE /api/v1/adv/dooh-vast/{id}", s.requireAnyPermission(s.handleDeleteAdvDOOHVast, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/adv/dooh-vast/{id}/fetch", s.requireAnyPermission(s.handleFetchAdvDOOHVast, rbac.PermOpsManage, rbac.PermPlaylistsWrite))
	mux.HandleFunc("GET /api/v1/adv/dooh-vast/{id}/reconciliation", s.requireAnyPermission(s.handleGetAdvDOOHReconciliation, rbac.PermOpsRead, rbac.PermAnalyticsRead))
	mux.HandleFunc("GET /api/v1/public/adv/dooh/{slug}/creative", s.handlePublicAdvDOOHCreative)
	mux.HandleFunc("GET /api/v1/public/adv/dooh/{slug}/media", s.handlePublicAdvDOOHMedia)
	mux.HandleFunc("POST /api/v1/public/adv/dooh/{slug}/impression", s.handlePublicAdvDOOHImpression)

	// Plugin 16: smart-hours-duty
	mux.HandleFunc("GET /api/v1/adv/hours-duty", s.requireAnyPermission(s.handleListAdvHoursDuty, rbac.PermOpsRead, rbac.PermPlaylistsRead))
	mux.HandleFunc("GET /api/v1/adv/hours-duty/holidays", s.requireAnyPermission(s.handleListAdvHoursNationalHolidays, rbac.PermOpsRead, rbac.PermPlaylistsRead))
	mux.HandleFunc("POST /api/v1/adv/hours-duty", s.requireAnyPermission(s.handleCreateAdvHoursDuty, rbac.PermOpsManage, rbac.PermPlaylistsWrite))
	mux.HandleFunc("PUT /api/v1/adv/hours-duty/{id}", s.requireAnyPermission(s.handleUpdateAdvHoursDuty, rbac.PermOpsManage, rbac.PermPlaylistsWrite))
	mux.HandleFunc("DELETE /api/v1/adv/hours-duty/{id}", s.requireAnyPermission(s.handleDeleteAdvHoursDuty, rbac.PermOpsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/adv/hours-duty/{id}/roster/import", s.requireAnyPermission(s.handleImportAdvHoursDutyRoster, rbac.PermOpsManage, rbac.PermPlaylistsWrite))
	mux.HandleFunc("GET /api/v1/public/adv/hours-duty/{slug}/state", s.handlePublicAdvHoursDutyState)
	mux.HandleFunc("GET /api/v1/public/adv/hours-duty/{slug}/qr.svg", s.handlePublicAdvHoursDutyQR)
}

func (s *Server) encryptAdvSecret(workspaceID, scope, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "••••••••" {
		return "", nil
	}
	return workers.EncryptAESVaultSecret(s.jwtSecret, workspaceID, "adv:"+scope, trimmed)
}

func (s *Server) decryptAdvSecret(workspaceID, scope, enc string) string {
	if strings.TrimSpace(enc) == "" {
		return ""
	}
	plain, err := workers.DecryptAESVaultSecret(s.jwtSecret, workspaceID, "adv:"+scope, enc)
	if err != nil {
		return ""
	}
	return plain
}

// handleAdvCapabilitiesCheck evaluates hardware warnings (HDMI-CEC, DDC/CI, USB HID) for a plugin + target devices.
func (s *Server) handleAdvCapabilitiesCheck(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	pluginSlug := strings.TrimSpace(r.URL.Query().Get("plugin"))
	deviceID := strings.TrimSpace(r.URL.Query().Get("device_id"))

	input := protocol.TemplateCompatibilityInput{}
	switch pluginSlug {
	case "eco-power-cec":
		input.HasHDMIAutoPower = true
		input.HasDDCCI = true
	case "scan-and-check":
		input.HasUSBHIDScanner = true
	case "auto-localizer":
		input.RequiresTouch = false
	}

	devices, err := s.repo.ListDevices(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var warnings []protocol.CompatibilityWarning
	checked := 0
	for _, dev := range devices {
		if deviceID != "" && deviceID != "*" && dev.ID != deviceID {
			continue
		}
		checked++
		env := protocol.DefaultCapabilitiesForPlatform(dev.OSType)
		if dev.DeviceCapabilities != nil {
			env = *dev.DeviceCapabilities
		}
		devName := dev.Name
		if devName == "" {
			devName = dev.ID
		}
		warnings = append(warnings, protocol.EvaluateTemplateCompatibility(dev.ID, devName, env, input)...)
	}
	if warnings == nil {
		warnings = []protocol.CompatibilityWarning{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":          pluginSlug,
		"devices_checked": checked,
		"compatible":      len(warnings) == 0,
		"warnings":        warnings,
	})
}

// appendAdvDataSources embeds SHA-256 verified offline Block-2 snapshots inside PQC-signed device manifests.
func (s *Server) appendAdvDataSources(ctx context.Context, workspaceID string, dst *[]protocol.DataSourceSnapshotSpec) {
	if dst == nil {
		return
	}
	if boards, err := s.repo.ListAdvTransitBoards(ctx, workspaceID); err == nil {
		for _, b := range boards {
			if b.CachedBoard == nil && len(b.StaticFallback) == 0 {
				continue
			}
			rows := []map[string]any{{
				"_meta":          true,
				"slug":           b.Slug,
				"theme":          b.Theme,
				"payload_sha256": b.PayloadSHA256,
			}}
			deps := b.StaticFallback
			if b.CachedBoard != nil && len(b.CachedBoard.Departures) > 0 {
				deps = b.CachedBoard.Departures
			}
			for _, d := range deps {
				rows = append(rows, map[string]any{
					"stop_name":     d.StopName,
					"route_short":   d.RouteShort,
					"route_color":   d.RouteColor,
					"headsign":      d.Headsign,
					"departure":     d.Departure,
					"minutes_away":  d.MinutesAway,
					"delay_minutes": d.DelayMinutes,
					"realtime":      d.Realtime,
				})
			}
			*dst = append(*dst, protocol.DataSourceSnapshotSpec{
				ID:         "adv-transit-" + b.ID,
				Name:       b.Name,
				Kind:       "adv_transit",
				CachedRows: rows,
				SyncedAt:   b.LastSyncedAt,
			})
		}
	}
	if hours, err := s.repo.ListAdvHoursDutyConfigs(ctx, workspaceID); err == nil {
		for _, h := range hours {
			rows := []map[string]any{{
				"_meta":              true,
				"slug":               h.Slug,
				"timezone":           h.Timezone,
				"fallback_venue":     h.FallbackVenueName,
				"fallback_address":   h.FallbackAddress,
				"weekly_hours":       h.WeeklyHours,
				"holidays":           h.Holidays,
				"payload_sha256":     h.PayloadSHA256,
			}}
			*dst = append(*dst, protocol.DataSourceSnapshotSpec{
				ID:         "adv-hours-" + h.ID,
				Name:       h.Name,
				Kind:       "adv_hours_duty",
				CachedRows: rows,
				SyncedAt:   h.UpdatedAt,
			})
		}
	}
	if kiosks, err := s.repo.ListAdvScanKiosks(ctx, workspaceID); err == nil {
		for _, k := range kiosks {
			prods, _ := s.repo.ListAdvScanProducts(ctx, k.ID, 2000)
			rows := make([]map[string]any, 0, len(prods)+1)
			rows = append(rows, map[string]any{
				"_meta":          true,
				"slug":           k.Slug,
				"currency":       k.Currency,
				"payload_sha256": k.PayloadSHA256,
			})
			for _, p := range prods {
				rows = append(rows, map[string]any{
					"barcode":           p.Barcode,
					"sku":               p.SKU,
					"name":              p.Name,
					"price_cents":       p.PriceCents,
					"promo_price_cents": p.PromoPriceCents,
					"stock_qty":         p.StockQty,
				})
			}
			*dst = append(*dst, protocol.DataSourceSnapshotSpec{
				ID:         "adv-scan-" + k.ID,
				Name:       k.Name,
				Kind:       "adv_scan_catalog",
				CachedRows: rows,
				SyncedAt:   k.UpdatedAt,
			})
		}
	}
	if bridges, err := s.repo.ListAdvCommsBridges(ctx, workspaceID); err == nil {
		for _, b := range bridges {
			msgs, _ := s.repo.ListAdvCommsMessages(ctx, workspaceID, b.ID, "approved", 20)
			rows := make([]map[string]any, 0, len(msgs)+1)
			rows = append(rows, map[string]any{"_meta": true, "slug": b.Slug, "theme_preset": b.ThemePreset})
			for _, m := range msgs {
				rows = append(rows, map[string]any{
					"id":             m.ID,
					"title":          m.Title,
					"body_text":      m.BodyText,
					"author_name":    m.AuthorName,
					"target_group":   m.TargetGroup,
					"payload_sha256": m.PayloadSHA256,
				})
			}
			*dst = append(*dst, protocol.DataSourceSnapshotSpec{
				ID:         "adv-comms-" + b.ID,
				Name:       b.Name,
				Kind:       "adv_comms",
				CachedRows: rows,
				SyncedAt:   b.UpdatedAt,
			})
		}
	}
	if doohs, err := s.repo.ListAdvDOOHVastConfigs(ctx, workspaceID); err == nil {
		for _, d := range doohs {
			if !d.Enabled || d.CachedCreative == nil || d.CachedCreative.Blocked {
				continue
			}
			cr := d.CachedCreative
			rows := []map[string]any{{
				"_meta":                   true,
				"slug":                    d.Slug,
				"creative_id":             cr.CreativeID,
				"ad_title":                cr.AdTitle,
				"media_url":               cr.MediaURL,
				"cached_media_url":        cr.CachedMediaURL,
				"cached_media_sha256":     cr.CachedMediaSHA256,
				"cached_media_size_bytes": cr.CachedMediaSizeBytes,
				"mime_type":               cr.MimeType,
				"duration_sec":            cr.DurationSec,
				"payload_sha256":          cr.PayloadSHA256,
			}}
			*dst = append(*dst, protocol.DataSourceSnapshotSpec{
				ID:         "adv-dooh-" + d.ID,
				Name:       d.Name,
				Kind:       "adv_dooh",
				CachedRows: rows,
				SyncedAt:   d.LastFetchedAt,
			})
		}
	}
}

func mustNonEmptyStrings(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func dummyAdvCompileCheck(_ db.AdvLocalizerSlide) {}
