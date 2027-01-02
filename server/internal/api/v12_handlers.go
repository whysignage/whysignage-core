package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/whysignage/whysignage-core/pkg/qrcode"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV12Routes(mux *http.ServeMux) {
	// Remote device configuration & live hardware telemetry
	mux.HandleFunc("GET /api/v1/devices/{id}/config", s.requirePermission(rbac.PermDevicesRead, s.handleGetDeviceConfig))
	mux.HandleFunc("PATCH /api/v1/devices/{id}/config", s.requirePermission(rbac.PermDevicesWrite, s.handleUpdateDeviceConfig))
	mux.HandleFunc("POST /api/v1/device/telemetry", s.requireDevice(false, s.handleDeviceTelemetry))

	// Plugin asset serving (sandboxed iframe dashboard + client HTML5 widget), signed registry & WASM sandbox execution
	mux.HandleFunc("GET /api/v1/plugins/{id}/assets/{path...}", s.handleGetPluginAsset)
	mux.HandleFunc("GET /api/v1/device/plugins/{id}/assets/{path...}", s.handleDevicePluginAsset)
	mux.HandleFunc("POST /api/v1/plugins/registry/verify", s.requirePermission(rbac.PermPluginsManage, s.handleVerifyPluginRegistry))
	mux.HandleFunc("POST /api/v1/plugins/registry/install", s.requirePermission(rbac.PermPluginsManage, s.handleInstallRegistryPlugin))
	mux.HandleFunc("POST /api/v1/plugins/{id}/invoke", s.requirePermission(rbac.PermPluginsManage, s.handleInvokePluginWASM))
	mux.HandleFunc("GET /api/v1/plugins/{id}/kv", s.requirePermission(rbac.PermPluginsManage, s.handleGetPluginKV))
	mux.HandleFunc("PUT /api/v1/plugins/{id}/kv", s.requirePermission(rbac.PermPluginsManage, s.handleUpdatePluginKV))
	mux.HandleFunc("DELETE /api/v1/plugins/{id}/kv/{key}", s.requirePermission(rbac.PermPluginsManage, s.handleDeletePluginKV))
}

func (s *Server) handleGetDeviceConfig(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	dev, err := s.repo.GetDevice(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if dev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if !canAccessDeviceGroup(s.resolveUserAllowedGroups(r.Context(), r, claims), dev.GroupID) {
		writeError(w, http.StatusForbidden, "forbidden device group")
		return
	}
	cfg, err := s.repo.GetDeviceConfig(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func isValidResolutionString(res string) bool {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(res)), "x")
	if len(parts) != 2 {
		return false
	}
	w, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errW != nil || errH != nil {
		return false
	}
	return w >= 100 && w <= 15360 && h >= 100 && h <= 15360
}

func isValidLetterboxColor(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if strings.EqualFold(trimmed, "transparent") {
		return "transparent", true
	}
	if !strings.HasPrefix(trimmed, "#") {
		return "", false
	}
	hex := trimmed[1:]
	if len(hex) != 3 && len(hex) != 6 && len(hex) != 8 {
		return "", false
	}
	for i := 0; i < len(hex); i++ {
		c := hex[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return "", false
		}
	}
	return "#" + strings.ToLower(hex), true
}

func (s *Server) handleUpdateDeviceConfig(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	dev, err := s.repo.GetDevice(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if dev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if !canAccessDeviceGroup(s.resolveUserAllowedGroups(r.Context(), r, claims), dev.GroupID) {
		writeError(w, http.StatusForbidden, "forbidden device group")
		return
	}
	var req struct {
		RotationDegrees         *int    `json:"rotation_degrees"`
		MasterVolume            *int    `json:"master_volume"`
		BandwidthKbps           *int    `json:"bandwidth_kbps"`
		ScreenshotIntervalSec   *int    `json:"screenshot_interval_sec"`
		Resolution              *string `json:"resolution"`
		NTPServer               *string `json:"ntp_server"`
		Fullscreen              *bool   `json:"fullscreen"`
		AlwaysOnTop             *bool   `json:"always_on_top"`
		KioskMode               *bool   `json:"kiosk_mode"`
		ForceTemplateResolution *bool   `json:"force_template_resolution"`
		DisplayFit              *string `json:"display_fit"`
		LetterboxColor          *string `json:"letterbox_color"`
		KioskUnlockPassword     *string `json:"kiosk_unlock_password"`
		EmergencyArrowDirection *string `json:"emergency_arrow_direction"`
		EdgeCacheURL            *string `json:"edge_cache_url"`
		EdgeCacheToken          *string `json:"edge_cache_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	rotationDegrees := 0
	masterVolume := 100
	bandwidthKbps := 0
	intervalSec := 300
	resolution := ""
	ntpServer := "pool.ntp.org"
	fullscreen := false
	alwaysOnTop := false
	kioskMode := false
	forceTplRes := false
	displayFit := "contain"
	letterboxColor := "#000000"
	kioskPasswordHash := ""
	emergencyArrowDir := ""
	edgeCacheURL := ""
	edgeCacheToken := ""
	if existing, err := s.repo.GetDeviceConfig(r.Context(), id); err == nil {
		rotationDegrees = existing.RotationDegrees
		masterVolume = existing.MasterVolume
		bandwidthKbps = existing.BandwidthKbps
		intervalSec = existing.ScreenshotIntervalSec
		resolution = existing.Resolution
		if existing.NTPServer != "" {
			ntpServer = existing.NTPServer
		}
		fullscreen = existing.Fullscreen
		alwaysOnTop = existing.AlwaysOnTop
		kioskMode = existing.KioskMode
		forceTplRes = existing.ForceTemplateResolution
		if existing.DisplayFit != "" {
			displayFit = existing.DisplayFit
		}
		if existing.LetterboxColor != "" {
			letterboxColor = existing.LetterboxColor
		}
		kioskPasswordHash = existing.KioskUnlockPasswordHash
		emergencyArrowDir = existing.EmergencyArrowDirection
		edgeCacheURL = existing.EdgeCacheURL
		edgeCacheToken = existing.EdgeCacheToken
	}
	if req.RotationDegrees != nil {
		switch *req.RotationDegrees {
		case 0, 90, 180, 270:
			rotationDegrees = *req.RotationDegrees
		default:
			writeError(w, http.StatusBadRequest, "rotation_degrees must be 0, 90, 180, or 270")
			return
		}
	}
	if req.MasterVolume != nil {
		if *req.MasterVolume < 0 || *req.MasterVolume > 100 {
			writeError(w, http.StatusBadRequest, "master_volume must be between 0 and 100")
			return
		}
		masterVolume = *req.MasterVolume
	}
	if req.BandwidthKbps != nil {
		if *req.BandwidthKbps < 0 {
			writeError(w, http.StatusBadRequest, "bandwidth_kbps must be >= 0")
			return
		}
		bandwidthKbps = *req.BandwidthKbps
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
	if req.ForceTemplateResolution != nil {
		forceTplRes = *req.ForceTemplateResolution
	}
	if req.DisplayFit != nil {
		fit := strings.ToLower(strings.TrimSpace(*req.DisplayFit))
		switch fit {
		case "contain", "cover", "fill":
			displayFit = fit
		default:
			writeError(w, http.StatusBadRequest, "display_fit must be contain, cover, or fill")
			return
		}
	}
	if req.LetterboxColor != nil {
		normColor, ok := isValidLetterboxColor(*req.LetterboxColor)
		if !ok {
			writeError(w, http.StatusBadRequest, "letterbox_color must be 'transparent' or a hex color (#RRGGBB)")
			return
		}
		letterboxColor = normColor
	}
	if req.KioskUnlockPassword != nil {
		rawPw := *req.KioskUnlockPassword
		if strings.TrimSpace(rawPw) == "" {
			kioskPasswordHash = ""
		} else if len(rawPw) < 4 {
			writeError(w, http.StatusBadRequest, "kiosk_unlock_password must be at least 4 characters")
			return
		} else {
			hashed, hashErr := wscrypto.HashKioskPassword(rawPw)
			if hashErr != nil {
				writeError(w, http.StatusInternalServerError, hashErr.Error())
				return
			}
			kioskPasswordHash = hashed
		}
	}
	if req.EmergencyArrowDirection != nil {
		dir := strings.ToLower(strings.TrimSpace(*req.EmergencyArrowDirection))
		switch dir {
		case "", "up", "up_right", "right", "down_right", "down", "down_left", "left", "up_left":
			emergencyArrowDir = dir
		default:
			writeError(w, http.StatusBadRequest, "emergency_arrow_direction must be empty or one of up, up_right, right, down_right, down, down_left, left, up_left")
			return
		}
	}
	if req.EdgeCacheURL != nil {
		trimmedCache := strings.TrimRight(strings.TrimSpace(*req.EdgeCacheURL), "/")
		if trimmedCache != "" && !strings.HasPrefix(trimmedCache, "http://") && !strings.HasPrefix(trimmedCache, "https://") {
			writeError(w, http.StatusBadRequest, "edge_cache_url must start with http:// or https://")
			return
		}
		edgeCacheURL = trimmedCache
	}
	if req.EdgeCacheToken != nil {
		edgeCacheToken = strings.TrimSpace(*req.EdgeCacheToken)
	}
	cfg := &db.DeviceConfig{
		DeviceID:                id,
		RotationDegrees:         rotationDegrees,
		MasterVolume:            masterVolume,
		BandwidthKbps:           bandwidthKbps,
		ScreenshotIntervalSec:   intervalSec,
		Resolution:              resolution,
		NTPServer:               ntpServer,
		Fullscreen:              fullscreen,
		AlwaysOnTop:             alwaysOnTop,
		KioskMode:               kioskMode,
		ForceTemplateResolution: forceTplRes,
		DisplayFit:              displayFit,
		LetterboxColor:          letterboxColor,
		KioskUnlockPasswordHash: kioskPasswordHash,
		EmergencyArrowDirection: emergencyArrowDir,
		EdgeCacheURL:            edgeCacheURL,
		EdgeCacheToken:          edgeCacheToken,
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
	cleanRes := strings.TrimSpace(tel.ScreenResolution)
	if cleanRes != "" && cleanRes != dev.Resolution && isValidResolutionString(cleanRes) {
		_ = s.repo.UpdateDeviceResolution(r.Context(), dev.ID, cleanRes)
	}
	if cleanVer := strings.TrimSpace(tel.AppVersion); cleanVer != "" && cleanVer != dev.AppVersion {
		_ = s.repo.UpdateDeviceAppVersion(r.Context(), dev.ID, cleanVer)
	}
	if len(tel.Outputs) > 0 {
		_ = s.repo.UpdateDisplayOutputTelemetry(r.Context(), dev.ID, tel.Outputs)
	}
	if tel.DeviceCapabilities != nil {
		_ = s.repo.UpdateDeviceCapabilities(r.Context(), dev.ID, *tel.DeviceCapabilities)
	}
	s.hub.BroadcastWorkspace(dev.WorkspaceID, "device_telemetry", map[string]any{
		"device_id": dev.ID,
		"telemetry": tel,
	})
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "recorded"})
}

func pluginSecretKey(k string) bool {
	key := strings.ToLower(strings.TrimSpace(k))
	key = strings.NewReplacer("-", "", "_", "", ".", "").Replace(key)
	return key == "key" || key == "authorization" || strings.Contains(key, "token") ||
		strings.Contains(key, "secret") || strings.Contains(key, "password") || strings.Contains(key, "apikey") ||
		key == "credentials" || key == "privatekey" || key == "cookie" ||
		key == "n8nkey" || key == "webhookkey" || key == "accesskey" || key == "appkey" ||
		key == "pin" || key == "initialpin"
}

func publicPluginConfig(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, sub := range typed {
			if !pluginSecretKey(key) {
				out[key] = publicPluginConfig(sub)
			}
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, sub := range typed {
			out[i] = publicPluginConfig(sub)
		}
		return out
	}
	return value
}

// pluginWidgetManifestConfig mirrors the public widget configuration without
// persisting ephemeral proxy credentials in offline manifests.
func pluginWidgetManifestConfig(installed *db.InstalledPlugin, requestOrigin []string) map[string]any {
	cfg := map[string]any{}
	var parsed map[string]any
	if json.Unmarshal([]byte(installed.ConfigJSON), &parsed) == nil && parsed != nil {
		cfg = publicPluginConfig(parsed).(map[string]any)
	}
	if installed.ID == "com.whysignage.qr-feedback" {
		target, _ := cfg["target_url"].(string)
		if target == "" {
			origin := strings.TrimRight(os.Getenv("PUBLIC_ORIGIN"), "/")
			if origin == "" && len(requestOrigin) > 0 {
				origin = requestOrigin[0]
			}
			target = origin
		}
		delete(cfg, "feedback_qr")
		if target != "" {
			cfg["target_url"] = target
			if svg, err := qrcode.RenderSVG(target, 4); err == nil {
				cfg["feedback_qr"] = base64.StdEncoding.EncodeToString([]byte(svg))
			}
		}
	}
	return cfg
}

func trustedPluginParentOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func injectPluginContextIntoHTML(htmlBytes []byte, pluginID string, cfg map[string]any, origins ...string) []byte {
	ctxObj := map[string]any{
		"pluginId": pluginID,
		"config":   cfg,
	}
	rawJSON, err := json.Marshal(ctxObj)
	if err != nil {
		return htmlBytes
	}
	safeJSON := strings.ReplaceAll(string(rawJSON), "</", `<\/`)
	safeJSON = strings.ReplaceAll(safeJSON, "\u2028", `\u2028`)
	safeJSON = strings.ReplaceAll(safeJSON, "\u2029", `\u2029`)
	parentOrigin := ""
	if len(origins) > 0 {
		parentOrigin = trustedPluginParentOrigin(origins[0])
	}
	safeOrigin, _ := json.Marshal(parentOrigin)
	scriptTag := "<script>window.__WHYSIGNAGE_TRUSTED_PARENT_ORIGIN__=" + string(safeOrigin) + ";"
	if pluginID != "" {
		scriptTag += "window.__WHYSIGNAGE_CONTEXT__=Object.assign(window.__WHYSIGNAGE_CONTEXT__||{}," + safeJSON + ");"
	}
	scriptTag += "</script>"
	src := string(htmlBytes)
	low := strings.ToLower(src)
	if idx := strings.Index(low, "<head>"); idx >= 0 {
		pos := idx + len("<head>")
		return []byte(src[:pos] + scriptTag + src[pos:])
	}
	if idx := strings.Index(low, "<head "); idx >= 0 {
		if end := strings.IndexByte(low[idx:], '>'); end >= 0 {
			pos := idx + end + 1
			return []byte(src[:pos] + scriptTag + src[pos:])
		}
	}
	return []byte(scriptTag + src)
}

func (s *Server) servePluginAsset(w http.ResponseWriter, r *http.Request, workspaceID, deviceID, pluginID, relPath string, sandboxFrame bool) {
	cleanPath := strings.TrimPrefix(path.Clean("/"+relPath), "/")
	if cleanPath == "" || strings.HasPrefix(cleanPath, "..") {
		writeError(w, http.StatusBadRequest, "invalid plugin asset path")
		return
	}
	installedPlugin, lookupErr := s.repo.GetInstalledPlugin(r.Context(), workspaceID, pluginID)
	if lookupErr != nil || installedPlugin == nil || !installedPlugin.Enabled {
		writeError(w, http.StatusNotFound, "plugin unavailable")
		return
	}
	var sha256Hex, mimeType string
	if !sandboxFrame && deviceID != "" {
		if staged, ok := s.resolveDeviceStagedPluginAsset(r.Context(), workspaceID, deviceID, pluginID, cleanPath); ok && staged != nil {
			sha256Hex = staged.SHA256
			mimeType = staged.MimeType
			w.Header().Set("X-WhySignage-Plugin-Staged", staged.UpdateID)
		}
	}
	if sha256Hex == "" {
		asset, err := s.repo.GetPluginAsset(r.Context(), workspaceID, pluginID, cleanPath)
		if err != nil {
			writeError(w, http.StatusNotFound, "plugin asset not found")
			return
		}
		sha256Hex = asset.SHA256
		mimeType = asset.MimeType
	}
	rc, _, err := s.cas.Open(r.Context(), sha256Hex)
	if err != nil {
		writeError(w, http.StatusNotFound, "plugin asset blob missing")
		return
	}
	defer rc.Close()

	if sandboxFrame {
		w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'self' 'unsafe-inline'; frame-ancestors 'self'")
	}
	if mimeType != "" {
		w.Header().Set("Content-Type", mimeType)
	}
	if strings.Contains(strings.ToLower(mimeType), "text/html") {
		rawHTML, readErr := io.ReadAll(io.LimitReader(rc, 2<<20))
		if readErr == nil {
			cfgMap := map[string]any{}
			if strings.TrimSpace(installedPlugin.ConfigJSON) != "" {
				var parsed map[string]any
				if json.Unmarshal([]byte(installedPlugin.ConfigJSON), &parsed) == nil {
					cfgMap = publicPluginConfig(parsed).(map[string]any)
				}
			}
			if !sandboxFrame && pluginID == "com.whysignage.qr-feedback" {
				target, _ := cfgMap["target_url"].(string)
				if target == "" {
					scheme := "https"
					if r.TLS == nil {
						scheme = "http"
					}
					target = scheme + "://" + r.Host
					cfgMap["target_url"] = target
				}
				delete(cfgMap, "feedback_qr")
				if svg, err := qrcode.RenderSVG(target, 4); err == nil {
					cfgMap["feedback_qr"] = base64.StdEncoding.EncodeToString([]byte(svg))
				}
			}
			// A signed device can use the configured proxy through the exact built-in widget.
			// Never disclose stored credentials or issue tokens to custom HTML.
			if !sandboxFrame && deviceID != "" && installedPlugin.VerifiedOfficial &&
				(pluginID == "com.whysignage.auth-dashboard-proxy" || pluginID == "com.whysignage.grafana") {
				slug, _ := cfgMap["proxy_slug"].(string)
				if slug == "" && pluginID == "com.whysignage.auth-dashboard-proxy" {
					slug = "grafana-kpi"
				}
				if entry, ok := pluginstore.FindByID(pluginID); ok && slug != "" {
					for _, file := range pluginstore.CatalogPluginAssets(entry) {
						if file.Path != cleanPath || file.Path != entry.Manifest.Layers.ClientWidget.Entrypoint || wscrypto.SHA256Bytes(file.Content) != sha256Hex {
							continue
						}
						if proxy, e := s.repo.GetOpsAuthProxyBySlug(r.Context(), slug); e == nil && proxy != nil && proxy.WorkspaceID == workspaceID {
							cfgMap["proxy_token"] = s.signProxyToken(proxy, time.Now().Add(time.Hour).Unix())
							delete(cfgMap, "server_url")
						}
					}
				}
			}
			// Renewal follows the same device authentication and workspace checks as loading the widget.
			if r.Header.Get("X-WhySignage-Refresh-Proxy") == "1" {
				w.Header().Set("Cache-Control", "private, no-store")
				token, _ := cfgMap["proxy_token"].(string)
				if token == "" {
					writeError(w, http.StatusForbidden, "proxy unavailable")
					return
				}
				writeJSON(w, http.StatusOK, map[string]string{"token": token})
				return
			}
			origin := os.Getenv("WHYSIGNAGE_TRUSTED_PLAYER_ORIGIN")
			if sandboxFrame {
				origin = os.Getenv("PUBLIC_ORIGIN")
				if origin == "" {
					origin = os.Getenv("PUBLIC_BASE_URL")
				}
			}
			contextPluginID := pluginID
			if sandboxFrame {
				contextPluginID = ""
				cfgMap = nil
			}
			if sandboxFrame && installedPlugin.VerifiedOfficial && (cleanPath == "dashboard/config.html" || cleanPath == "dashboard/index.html") {
				rawHTML = pluginstore.LocalizeDashboard(rawHTML, pluginID, r.URL.Query().Get("ui_locale"))
			}
			delete(cfgMap, "ws_theme")
			if strings.HasPrefix(cleanPath, "widget/") {
				rawHTML = pluginstore.WithoutOfflineBrandScript(rawHTML)
				rawHTML = s.themedWidget(r, workspaceID, deviceID, pluginID, rawHTML, installedPlugin.VerifiedOfficial)
			}
			out := injectPluginContextIntoHTML(rawHTML, contextPluginID, cfgMap, origin)
			w.Header().Set("Cache-Control", "private, no-store")
			_, _ = w.Write(out)
			return
		}
	}
	if sandboxFrame {
		w.Header().Set("Cache-Control", "private, no-store")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=300")
	}
	http.ServeContent(w, r, path.Base(cleanPath), time.Time{}, rc)
}

func (s *Server) handleGetPluginAsset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	wsID, ok := s.authenticateUserSubresource(w, r, "plugin", id, "/api/v1/plugins/"+id+"/assets/")
	if !ok {
		return
	}
	s.servePluginAsset(w, r, wsID, "", id, r.PathValue("path"), true)
}

func (s *Server) handleDevicePluginAsset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	wsID, devID, ok := s.authenticateDeviceSubresourceWithDevice(w, r, "devplugin", id, "/api/v1/device/plugins/"+id+"/assets/")
	if !ok {
		return
	}
	s.servePluginAsset(w, r, wsID, devID, id, r.PathValue("path"), false)
}

func (s *Server) handleVerifyPluginRegistry(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Envelope                 plugin.SignedRegistryEnvelope `json:"envelope"`
		TrustedPublicKeyB64      string                        `json:"trusted_public_key_b64"`
		TrustedMLDSA65PubKeyB64u string                        `json:"trusted_mldsa65_pub_b64u"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	pubB64 := strings.TrimSpace(req.TrustedPublicKeyB64)
	if pubB64 == "" {
		pubB64 = strings.TrimSpace(os.Getenv("WHYSIGNAGE_OFFICIAL_PLUGIN_PUBKEY_B64"))
	}
	mlPubB64u := strings.TrimSpace(req.TrustedMLDSA65PubKeyB64u)
	if mlPubB64u == "" {
		mlPubB64u = strings.TrimSpace(os.Getenv("WHYSIGNAGE_OFFICIAL_PLUGIN_MLDSA65_PUBKEY_B64U"))
	}
	if pubB64 == "" {
		writeError(w, http.StatusBadRequest, "trusted_public_key_b64 or WHYSIGNAGE_OFFICIAL_PLUGIN_PUBKEY_B64 is required")
		return
	}
	pub, err := wscrypto.DecodeBase64(pubB64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid publisher public key")
		return
	}
	if req.Envelope.EnvelopeV2 != nil && mlPubB64u != "" {
		bundle := pqc.PublicBundle{
			KeyID:          req.Envelope.EnvelopeV2.KeyID,
			Ed25519PubB64u: pqc.EncodeBase64URL(pub),
			MLDSA65PubB64u: mlPubB64u,
		}
		doc, hErr := plugin.VerifySignedRegistryHybrid(req.Envelope, bundle, pqc.VerifyOptions{
			MinCryptoProfile: pqc.ProfileHybridV2,
			SkipReplayCheck:  true,
		})
		if hErr != nil {
			writeError(w, http.StatusUnauthorized, hErr.Error())
			return
		}
		writeJSON(w, http.StatusOK, doc)
		return
	}
	if db.RequirePQCHybridEnabled() {
		writeError(w, http.StatusUnauthorized, "REQUIRE_PQC_HYBRID=true requires signed hybrid v2 plugin registry envelope")
		return
	}
	doc, err := plugin.VerifySignedRegistry(req.Envelope, pub)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) handleInvokePluginWASM(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	pluginID := r.PathValue("id")
	installed, err := s.repo.ListInstalledPlugins(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var target *db.InstalledPlugin
	for i := range installed {
		if installed[i].ID == pluginID {
			target = &installed[i]
			break
		}
	}
	if target == nil {
		writeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	if !target.Enabled {
		writeError(w, http.StatusConflict, "plugin is disabled")
		return
	}
	if strings.TrimSpace(target.WASMSHA256) == "" {
		writeError(w, http.StatusBadRequest, "plugin does not declare an uploaded backend_wasm binary")
		return
	}

	rc, _, err := s.cas.Open(r.Context(), target.WASMSHA256)
	if err != nil {
		writeError(w, http.StatusNotFound, "plugin wasm blob not found in CAS")
		return
	}
	defer rc.Close()

	wasmBytes, err := io.ReadAll(io.LimitReader(rc, 16<<20))
	if err != nil || !strings.EqualFold(wscrypto.SHA256Bytes(wasmBytes), target.WASMSHA256) {
		writeError(w, http.StatusUnprocessableEntity, "wasm digest mismatch")
		return
	}

	memLimitMB := 16
	if target.ManifestJSON != "" {
		var man plugin.Manifest
		if json.Unmarshal([]byte(target.ManifestJSON), &man) == nil && man.Layers.BackendWASM != nil && man.Layers.BackendWASM.MemoryLimitMB > 0 {
			memLimitMB = man.Layers.BackendWASM.MemoryLimitMB
		}
	}
	if memLimitMB > 128 {
		memLimitMB = 128
	}

	var req struct {
		KV           map[string]string `json:"kv"`
		EventName    string            `json:"event_name"`
		EventPayload map[string]any    `json:"event_payload"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req)
	}

	exitCode, logs, events, finalKV, err := s.runPluginWASM(
		r.Context(),
		claims.WorkspaceID,
		claims.UserID,
		target,
		wasmBytes,
		memLimitMB,
		req.KV,
		req.EventName,
		req.EventPayload,
	)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "wasm execution failed: "+err.Error())
		return
	}

	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "PLUGIN_WASM_INVOKED",
		TargetType:  "plugin",
		TargetID:    target.ID,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin_id": target.ID,
		"exit_code": exitCode,
		"logs":      logs,
		"events":    events,
		"kv":        finalKV,
	})
}

var pluginRunSlots = make(chan struct{}, 4)

func (s *Server) runPluginWASM(
	ctx context.Context,
	workspaceID string,
	actorID string,
	target *db.InstalledPlugin,
	wasmBytes []byte,
	memLimitMB int,
	extraKV map[string]string,
	eventName string,
	eventPayload map[string]any,
) (int32, []plugin.HostLog, []plugin.HostEvent, map[string]string, error) {
	// Bound simultaneous WASM compile/execution, including asynchronous event fanout.
	select {
	case pluginRunSlots <- struct{}{}:
		defer func() { <-pluginRunSlots }()
	default:
		return -1, nil, nil, nil, fmt.Errorf("plugin runtime busy")
	}
	persistedKV, _ := s.repo.ListPluginKV(ctx, workspaceID, target.ID)
	cfgSeed := make(map[string]string)
	if strings.TrimSpace(target.ConfigJSON) != "" {
		var cfgMap map[string]any
		if json.Unmarshal([]byte(target.ConfigJSON), &cfgMap) == nil {
			for k, v := range cfgMap {
				switch val := v.(type) {
				case string:
					cfgSeed[k] = val
				case float64, bool:
					cfgSeed[k] = stringifyScalar(val)
				}
			}
		}
	}
	kvSeed := make(map[string]string)
	for k, v := range persistedKV {
		kvSeed[k] = v
	}
	// Overlay live config_json values on top of persisted KV so config updates are never shadowed.
	for k, v := range cfgSeed {
		kvSeed[k] = v
	}
	for k, v := range extraKV {
		if !pluginSecretKey(k) {
			kvSeed[k] = v
		}
	}

	rt := plugin.NewRuntime()
	var manifest plugin.Manifest
	_ = json.Unmarshal([]byte(target.ManifestJSON), &manifest)
	rt.RestrictCapabilities(manifest.Permissions)
	rt.SeedKV(target.ID, kvSeed)
	rt.SetMediaIngestHandler(func(inCtx context.Context, _ string, rawURL, title string) error {
		if s.cas == nil {
			return fmt.Errorf("cas store unavailable")
		}
		allowPriv := netguard.AllowPrivateURLs()
		if err := netguard.ValidateURL(rawURL, allowPriv); err != nil {
			return err
		}
		httpCli := netguard.NewHTTPClient(15*time.Second, allowPriv)
		req, err := http.NewRequestWithContext(inCtx, http.MethodGet, rawURL, nil)
		if err != nil {
			return err
		}
		resp, err := httpCli.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("media ingest HTTP %d", resp.StatusCode)
		}
		const maxBytes = 64 << 20
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		if err != nil {
			return err
		}
		if int64(len(raw)) > maxBytes {
			return fmt.Errorf("media ingest exceeds %d bytes limit", maxBytes)
		}
		name := strings.TrimSpace(title)
		if name == "" || filepath.Ext(name) == "" {
			if base := path.Base(req.URL.Path); base != "" && base != "/" && base != "." {
				name = base
			}
		}
		canonicalMime, magicErr := ValidateMediaBytes(name, raw)
		if magicErr != nil {
			return magicErr
		}
		meta, err := s.cas.Put(inCtx, bytes.NewReader(raw))
		if err != nil {
			return err
		}
		asset := &db.MediaAsset{
			WorkspaceID: workspaceID,
			Filename:    name,
			MimeType:    canonicalMime,
			SHA256Hash:  meta.SHA256,
			SizeBytes:   meta.SizeBytes,
			DurationMs:  10000,
			Tags:        []string{"plugin-ingest", target.ID},
		}
		return s.repo.CreateMediaAsset(inCtx, asset)
	})
	execCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var exitCode int32
	var err error
	if cleanEv := strings.TrimSpace(eventName); cleanEv != "" {
		payloadMap := make(map[string]any, len(eventPayload)+1)
		for k, v := range eventPayload {
			payloadMap[k] = v
		}
		payloadMap["name"] = cleanEv
		evJSON, _ := json.Marshal(payloadMap)
		exitCode, err = rt.InvokeEvent(execCtx, target.ID, wasmBytes, memLimitMB, string(evJSON))
	} else {
		exitCode, err = rt.LoadAndInit(execCtx, target.ID, wasmBytes, memLimitMB)
	}
	if err != nil {
		return -1, nil, nil, nil, err
	}

	redact := func(raw string) string {
		for k, v := range cfgSeed {
			if pluginSecretKey(k) && v != "" {
				raw = strings.ReplaceAll(raw, v, "[redacted]")
			}
		}
		for k, v := range persistedKV {
			if pluginSecretKey(k) && v != "" {
				raw = strings.ReplaceAll(raw, v, "[redacted]")
			}
		}
		return raw
	}
	finalKV := rt.KVNamespace(target.ID)
	for k, v := range finalKV {
		if strings.TrimSpace(k) == "" || pluginSecretKey(k) {
			delete(finalKV, k)
			continue
		}
		// Avoid copying unchanged config_json scalars into plugin_kv where they could confuse later config audits.
		if cfgVal, inCfg := cfgSeed[k]; inCfg && cfgVal == v {
			if _, wasPersisted := persistedKV[k]; !wasPersisted {
				continue
			}
		}
		if redact(v) != v {
			delete(finalKV, k)
			continue
		}
		_ = s.repo.UpsertPluginKV(ctx, workspaceID, target.ID, k, v)
	}
	for k := range persistedKV {
		if _, kept := finalKV[k]; !kept {
			_ = s.repo.DeletePluginKV(ctx, workspaceID, target.ID, k)
		}
	}

	for k, v := range finalKV {
		finalKV[k] = redact(v)
	}
	events := rt.Events()
	for i := range events {
		events[i].Payload = redact(events[i].Payload)
		events[i].Name = redact(events[i].Name)
	}
	for _, ev := range events {
		detBytes, _ := json.Marshal(map[string]string{
			"plugin_id":  target.ID,
			"event_name": ev.Name,
			"payload":    ev.Payload,
		})
		_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
			WorkspaceID: workspaceID,
			ActorID:     actorID,
			Action:      "PLUGIN_EVENT_EMITTED",
			TargetType:  "plugin",
			TargetID:    target.ID,
			DetailsJSON: string(detBytes),
		})
		s.hub.BroadcastDashboardPermission(workspaceID, rbac.PermPluginsManage, "plugin_event", map[string]any{
			"plugin_id": target.ID,
			"name":      ev.Name,
			"payload":   ev.Payload,
		})
	}
	logs := rt.Logs()
	for i := range logs {
		logs[i].Message = redact(logs[i].Message)
	}
	return exitCode, logs, events, finalKV, nil
}

// dispatchWASMPluginEvent runs all enabled workspace plugins with backend_wasm asynchronously for server events.
func (s *Server) dispatchWASMPluginEvent(ctx context.Context, workspaceID, eventName string, payload map[string]any) {
	if s == nil || s.repo == nil || s.cas == nil || strings.TrimSpace(workspaceID) == "" {
		return
	}
	installed, err := s.repo.ListInstalledPlugins(ctx, workspaceID)
	if err != nil || len(installed) == 0 {
		return
	}
	for i := range installed {
		pl := installed[i]
		if !pl.Enabled || strings.TrimSpace(pl.WASMSHA256) == "" {
			continue
		}
		go func(p db.InstalledPlugin) {
			runCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			rc, _, oErr := s.cas.Open(runCtx, p.WASMSHA256)
			if oErr != nil {
				return
			}
			defer rc.Close()
			wasmBytes, rErr := io.ReadAll(io.LimitReader(rc, 16<<20))
			if rErr != nil || !strings.EqualFold(wscrypto.SHA256Bytes(wasmBytes), p.WASMSHA256) {
				return
			}
			memLimitMB := 32
			if p.ManifestJSON != "" {
				var man plugin.Manifest
				if json.Unmarshal([]byte(p.ManifestJSON), &man) == nil && man.Layers.BackendWASM != nil && man.Layers.BackendWASM.MemoryLimitMB > 0 {
					memLimitMB = man.Layers.BackendWASM.MemoryLimitMB
				}
			}
			if memLimitMB > 256 {
				memLimitMB = 256
			}
			_, _, _, _, _ = s.runPluginWASM(runCtx, workspaceID, "system", &p, wasmBytes, memLimitMB, nil, eventName, payload)
		}(pl)
	}
}

func (s *Server) handleGetPluginKV(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	if _, err := s.repo.GetInstalledPlugin(r.Context(), claims.WorkspaceID, id); err != nil {
		writeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	kv, err := s.repo.ListPluginKV(r.Context(), claims.WorkspaceID, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for k := range kv {
		if pluginSecretKey(k) {
			delete(kv, k)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin_id": id,
		"kv":        kv,
	})
}

func (s *Server) handleUpdatePluginKV(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	if _, err := s.repo.GetInstalledPlugin(r.Context(), claims.WorkspaceID, id); err != nil {
		writeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	var req struct {
		KV         map[string]string `json:"kv"`
		DeleteKeys []string          `json:"delete_keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	for k := range req.KV {
		if pluginSecretKey(k) {
			writeError(w, http.StatusBadRequest, "configure credentials through plugin configuration")
			return
		}
	}
	for _, dk := range req.DeleteKeys {
		cleanKey := strings.TrimSpace(dk)
		if cleanKey != "" {
			if err := s.repo.DeletePluginKV(r.Context(), claims.WorkspaceID, id, cleanKey); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
	}
	for k, v := range req.KV {
		cleanKey := strings.TrimSpace(k)
		if cleanKey == "" {
			continue
		}
		if err := s.repo.UpsertPluginKV(r.Context(), claims.WorkspaceID, id, cleanKey, v); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	updated, err := s.repo.ListPluginKV(r.Context(), claims.WorkspaceID, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for k := range updated {
		if pluginSecretKey(k) {
			delete(updated, k)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin_id": id,
		"kv":        updated,
	})
}

func (s *Server) handleDeletePluginKV(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	key := strings.TrimSpace(r.PathValue("key"))
	if _, err := s.repo.GetInstalledPlugin(r.Context(), claims.WorkspaceID, id); err != nil {
		writeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	if key == "" {
		writeError(w, http.StatusBadRequest, "kv key required")
		return
	}
	if err := s.repo.DeletePluginKV(r.Context(), claims.WorkspaceID, id, key); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func stringifyScalar(v any) string {
	switch x := v.(type) {
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		return ""
	}
}
