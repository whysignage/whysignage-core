package api

import (
	"encoding/json"
	"net/http"
	"path"
	"strings"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV12Routes(mux *http.ServeMux) {
	// Remote device configuration & live hardware telemetry
	mux.HandleFunc("GET /api/v1/devices/{id}/config", s.requirePermission(rbac.PermDevicesRead, s.handleGetDeviceConfig))
	mux.HandleFunc("PATCH /api/v1/devices/{id}/config", s.requirePermission(rbac.PermDevicesWrite, s.handleUpdateDeviceConfig))
	mux.HandleFunc("POST /api/v1/device/telemetry", s.requireDevice(false, s.handleDeviceTelemetry))

	// Plugin asset serving (sandboxed iframe dashboard + client HTML5 widget) & signed registry verification
	mux.HandleFunc("GET /api/v1/plugins/{id}/assets/{path...}", s.requireUser(s.handleGetPluginAsset))
	mux.HandleFunc("GET /api/v1/device/plugins/{id}/assets/{path...}", s.requireDevice(false, s.handleDevicePluginAsset))
	mux.HandleFunc("POST /api/v1/plugins/registry/verify", s.requirePermission(rbac.PermPluginsManage, s.handleVerifyPluginRegistry))

	// Commercial reseller quotas & billing portal
	mux.HandleFunc("GET /api/v1/enterprise/tenants/{id}/quota", s.requirePermission(rbac.PermWorkspaceManage, s.handleGetTenantQuota))
	mux.HandleFunc("PUT /api/v1/enterprise/tenants/{id}/quota", s.requirePermission(rbac.PermWorkspaceManage, s.handleUpdateTenantQuota))
	mux.HandleFunc("GET /api/v1/enterprise/billing/summary", s.requirePermission(rbac.PermWorkspaceManage, s.handleBillingSummary))
}

func (s *Server) handleGetDeviceConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.repo.GetDeviceConfig(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateDeviceConfig(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		RotationDegrees       int     `json:"rotation_degrees"`
		MasterVolume          int     `json:"master_volume"`
		BandwidthKbps         int     `json:"bandwidth_kbps"`
		ScreenshotIntervalSec *int    `json:"screenshot_interval_sec"`
		Resolution            *string `json:"resolution"`
		NTPServer             *string `json:"ntp_server"`
		Fullscreen            *bool   `json:"fullscreen"`
		AlwaysOnTop           *bool   `json:"always_on_top"`
		KioskMode             *bool   `json:"kiosk_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	switch req.RotationDegrees {
	case 0, 90, 180, 270:
	default:
		writeError(w, http.StatusBadRequest, "rotation_degrees must be 0, 90, 180, or 270")
		return
	}
	if req.MasterVolume < 0 || req.MasterVolume > 100 {
		writeError(w, http.StatusBadRequest, "master_volume must be between 0 and 100")
		return
	}
	if req.BandwidthKbps < 0 {
		writeError(w, http.StatusBadRequest, "bandwidth_kbps must be >= 0")
		return
	}
	intervalSec := 300
	resolution := ""
	ntpServer := "pool.ntp.org"
	fullscreen := false
	alwaysOnTop := false
	kioskMode := false
	if existing, err := s.repo.GetDeviceConfig(r.Context(), id); err == nil {
		intervalSec = existing.ScreenshotIntervalSec
		resolution = existing.Resolution
		if existing.NTPServer != "" {
			ntpServer = existing.NTPServer
		}
		fullscreen = existing.Fullscreen
		alwaysOnTop = existing.AlwaysOnTop
		kioskMode = existing.KioskMode
	}
	if req.ScreenshotIntervalSec != nil {
		iv := *req.ScreenshotIntervalSec
		if iv != 0 && (iv < 30 || iv > 86400) {
			writeError(w, http.StatusBadRequest, "screenshot_interval_sec must be 0 or between 30 and 86400")
			return
		}
		intervalSec = iv
	}
	if req.Resolution != nil {
		resolution = strings.TrimSpace(*req.Resolution)
	}
	if req.NTPServer != nil && strings.TrimSpace(*req.NTPServer) != "" {
		ntpServer = strings.TrimSpace(*req.NTPServer)
	}
	if req.Fullscreen != nil {
		fullscreen = *req.Fullscreen
	}
	if req.AlwaysOnTop != nil {
		alwaysOnTop = *req.AlwaysOnTop
	}
	if req.KioskMode != nil {
		kioskMode = *req.KioskMode
	}
	if kioskMode {
		fullscreen = true
		alwaysOnTop = true
	}
	cfg := &db.DeviceConfig{
		DeviceID:              id,
		RotationDegrees:       req.RotationDegrees,
		MasterVolume:          req.MasterVolume,
		BandwidthKbps:         req.BandwidthKbps,
		ScreenshotIntervalSec: intervalSec,
		Resolution:            resolution,
		NTPServer:             ntpServer,
		Fullscreen:            fullscreen,
		AlwaysOnTop:           alwaysOnTop,
		KioskMode:             kioskMode,
	}
	if err := s.repo.UpsertDeviceConfig(r.Context(), cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.SendToDevice(id, "manifest_update", map[string]any{"reason": "device_config_updated"})
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleDeviceTelemetry(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	rawBody, _ := r.Context().Value(ctxRawBody).([]byte)
	var tel protocol.TelemetryPayload
	if err := json.Unmarshal(rawBody, &tel); err != nil {
		writeError(w, http.StatusBadRequest, "invalid telemetry json")
		return
	}
	status := "online"
	if dev.Status == "tamper_alert" {
		status = "tamper_alert"
	}
	if err := s.repo.UpdateDeviceStatus(r.Context(), dev.ID, status, string(rawBody)); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastDashboard("device_telemetry", map[string]any{
		"device_id": dev.ID,
		"telemetry": tel,
	})
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "recorded"})
}

func (s *Server) servePluginAsset(w http.ResponseWriter, r *http.Request, workspaceID, pluginID, relPath string, sandboxFrame bool) {
	cleanPath := strings.TrimPrefix(path.Clean("/"+relPath), "/")
	if cleanPath == "" || strings.HasPrefix(cleanPath, "..") {
		writeError(w, http.StatusBadRequest, "invalid plugin asset path")
		return
	}
	asset, err := s.repo.GetPluginAsset(r.Context(), workspaceID, pluginID, cleanPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "plugin asset not found")
		return
	}
	rc, _, err := s.cas.Open(r.Context(), asset.SHA256)
	if err != nil {
		writeError(w, http.StatusNotFound, "plugin asset blob missing")
		return
	}
	defer rc.Close()

	if sandboxFrame {
		w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'self' 'unsafe-inline'")
	}
	if asset.MimeType != "" {
		w.Header().Set("Content-Type", asset.MimeType)
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.ServeContent(w, r, path.Base(cleanPath), time.Time{}, rc)
}

func (s *Server) handleGetPluginAsset(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	s.servePluginAsset(w, r, claims.WorkspaceID, r.PathValue("id"), r.PathValue("path"), true)
}

func (s *Server) handleDevicePluginAsset(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	s.servePluginAsset(w, r, dev.WorkspaceID, r.PathValue("id"), r.PathValue("path"), false)
}

func (s *Server) handleVerifyPluginRegistry(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Envelope            plugin.SignedRegistryEnvelope `json:"envelope"`
		TrustedPublicKeyB64 string                        `json:"trusted_public_key_b64"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	pubB64 := strings.TrimSpace(req.TrustedPublicKeyB64)
	if pubB64 == "" {
		pubB64 = strings.TrimSpace(req.Envelope.PublisherPublicKey)
	}
	pub, err := wscrypto.DecodeBase64(pubB64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid publisher public key")
		return
	}
	doc, err := plugin.VerifySignedRegistry(req.Envelope, pub)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) handleGetTenantQuota(w http.ResponseWriter, r *http.Request) {
	q, err := s.repo.GetTenantQuota(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, q)
}

func (s *Server) handleUpdateTenantQuota(w http.ResponseWriter, r *http.Request) {
	tenantID := r.PathValue("id")
	var req struct {
		PlanTier          string `json:"plan_tier"`
		MaxDevices        int    `json:"max_devices"`
		MaxStorageMB      int    `json:"max_storage_mb"`
		MaxUsers          int    `json:"max_users"`
		MonthlyPriceCents int    `json:"monthly_price_cents"`
		BillingEmail      string `json:"billing_email"`
		BillingStatus     string `json:"billing_status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	q := &db.TenantQuota{
		WorkspaceID:       tenantID,
		PlanTier:          req.PlanTier,
		MaxDevices:        req.MaxDevices,
		MaxStorageMB:      req.MaxStorageMB,
		MaxUsers:          req.MaxUsers,
		MonthlyPriceCents: req.MonthlyPriceCents,
		BillingEmail:      req.BillingEmail,
		BillingStatus:     req.BillingStatus,
	}
	if err := s.repo.UpsertTenantQuota(r.Context(), q); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, q)
}

func (s *Server) handleBillingSummary(w http.ResponseWriter, r *http.Request) {
	tenants, err := s.repo.ListTenantWorkspaces(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	quotas, err := s.repo.ListTenantQuotas(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	type billingTenantRow struct {
		WorkspaceID       string `json:"workspace_id"`
		Name              string `json:"name"`
		ServerID          string `json:"server_id"`
		PlanTier          string `json:"plan_tier"`
		DeviceCount       int    `json:"device_count"`
		MaxDevices        int    `json:"max_devices"`
		StorageUsedMB     int64  `json:"storage_used_mb"`
		MaxStorageMB      int    `json:"max_storage_mb"`
		UserCount         int    `json:"user_count"`
		MaxUsers          int    `json:"max_users"`
		MonthlyPriceCents int    `json:"monthly_price_cents"`
		BillingEmail      string `json:"billing_email"`
		BillingStatus     string `json:"billing_status"`
	}

	rows := make([]billingTenantRow, 0, len(tenants))
	totalMRR := 0
	for _, t := range tenants {
		q := quotas[t.ID]
		if q.PlanTier == "" {
			q.PlanTier = "community"
		}
		if q.BillingStatus == "" {
			q.BillingStatus = "active"
		}
		usedBytes, _ := s.repo.GetWorkspaceStorageBytes(r.Context(), t.ID)
		usedMB := usedBytes / (1024 * 1024)
		totalMRR += q.MonthlyPriceCents
		rows = append(rows, billingTenantRow{
			WorkspaceID:       t.ID,
			Name:              t.Name,
			ServerID:          t.ServerID,
			PlanTier:          q.PlanTier,
			DeviceCount:       t.DeviceCount,
			MaxDevices:        q.MaxDevices,
			StorageUsedMB:     usedMB,
			MaxStorageMB:      q.MaxStorageMB,
			UserCount:         t.UserCount,
			MaxUsers:          q.MaxUsers,
			MonthlyPriceCents: q.MonthlyPriceCents,
			BillingEmail:      q.BillingEmail,
			BillingStatus:     q.BillingStatus,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"total_tenants":   len(rows),
		"total_mrr_cents": totalMRR,
		"tenants":         rows,
	})
}
