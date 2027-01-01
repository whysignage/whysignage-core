package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
	"github.com/whysignage/whysignage-core/server/internal/workers"
	"github.com/whysignage/whysignage-core/server/internal/ws"
)

func (s *Server) registerV223Routes(mux *http.ServeMux) {
	// 1.1 Media Transcoding
	mux.HandleFunc("GET /api/v1/transcode-jobs", s.requirePermission(rbac.PermMediaRead, s.handleListTranscodeJobs))
	mux.HandleFunc("POST /api/v1/media/{id}/transcode", s.requirePermission(rbac.PermMediaWrite, s.handleTriggerTranscode))

	// 1.3 Remote Shell, PTY, Live Logs & Support Bundle
	mux.HandleFunc("POST /api/v1/devices/{id}/shell", s.requirePermission(rbac.PermDevicesShell, s.handleDeviceShell))
	mux.HandleFunc("POST /api/v1/devices/{id}/shell/interrupt", s.requirePermission(rbac.PermDevicesShell, s.handleDeviceShellInterrupt))
	mux.HandleFunc("POST /api/v1/devices/{id}/shell/pty/open", s.requirePermission(rbac.PermDevicesShell, s.handleDevicePTYOpen))
	mux.HandleFunc("POST /api/v1/devices/{id}/shell/pty/input", s.requirePermission(rbac.PermDevicesShell, s.handleDevicePTYInput))
	mux.HandleFunc("POST /api/v1/devices/{id}/shell/pty/resize", s.requirePermission(rbac.PermDevicesShell, s.handleDevicePTYResize))
	mux.HandleFunc("GET /api/v1/devices/{id}/shell/pty/poll", s.requirePermission(rbac.PermDevicesShell, s.handleDevicePTYPoll))
	mux.HandleFunc("POST /api/v1/devices/{id}/shell/pty/close", s.requirePermission(rbac.PermDevicesShell, s.handleDevicePTYClose))
	mux.HandleFunc("GET /api/v1/devices/{id}/logs", s.requirePermission(rbac.PermDevicesShell, s.handleDeviceLogs))
	mux.HandleFunc("GET /api/v1/devices/{id}/support-bundle", s.requirePermission(rbac.PermDevicesShell, s.handleDeviceSupportBundle))

	// 1.4 Read-Only Appliance Zero-Touch USB Provisioning
	mux.HandleFunc("POST /api/v1/appliance/init-bundle", s.requirePermission(rbac.PermDevicesApprove, s.handleApplianceInitBundle))
}

func isOfficeMime(mimeType string) bool {
	lower := strings.ToLower(strings.TrimSpace(mimeType))
	return strings.Contains(lower, "officedocument") ||
		strings.Contains(lower, "ms-powerpoint") ||
		strings.Contains(lower, "msword") ||
		strings.Contains(lower, "ms-excel") ||
		strings.Contains(lower, "opendocument")
}

func isUHDOutput(res string) bool {
	res = strings.ToLower(strings.TrimSpace(res))
	if res == "4k" || res == "4k uhd" {
		return true
	}
	res = strings.ReplaceAll(res, "×", "x")
	var w, h int
	if !isValidResolutionString(res) {
		return false
	}
	_, err := fmt.Sscanf(strings.ReplaceAll(res, " ", ""), "%dx%d", &w, &h)
	return err == nil && max(w, h) >= 3840 && min(w, h) >= 2160
}

func selectBestAssetVariant(asset db.MediaAsset, telemetryJSON, devResolution string) (mime string, sha string, size int64) {
	mime = asset.MimeType
	sha = asset.SHA256Hash
	size = asset.SizeBytes
	if len(asset.Variants) == 0 {
		return mime, sha, size
	}

	byProfile := make(map[string]db.MediaVariant, len(asset.Variants))
	for _, v := range asset.Variants {
		byProfile[v.Profile] = v
	}

	if isOfficeMime(asset.MimeType) {
		var tel struct {
			PreferOfficeImages bool  `json:"prefer_office_images"`
			SupportsPDF        *bool `json:"supports_pdf"`
		}
		if telemetryJSON != "" {
			_ = json.Unmarshal([]byte(telemetryJSON), &tel)
		}
		preferImages := tel.PreferOfficeImages || (tel.SupportsPDF != nil && !*tel.SupportsPDF)
		if preferImages {
			if v, ok := byProfile["office_images"]; ok && v.SHA256Hash != "" {
				return v.MimeType, v.SHA256Hash, v.SizeBytes
			}
		}
		if v, ok := byProfile["office_pdf"]; ok && v.SHA256Hash != "" {
			return v.MimeType, v.SHA256Hash, v.SizeBytes
		}
		if v, ok := byProfile["office_images"]; ok && v.SHA256Hash != "" {
			return v.MimeType, v.SHA256Hash, v.SizeBytes
		}
	}

	if strings.HasPrefix(strings.ToLower(asset.MimeType), "video/") {
		var tel struct {
			SupportsHEVC bool   `json:"supports_hevc"`
			Screen       string `json:"screen_resolution"`
		}
		if telemetryJSON != "" {
			_ = json.Unmarshal([]byte(telemetryJSON), &tel)
		}
		if isValidResolutionString(tel.Screen) {
			devResolution = tel.Screen
		}
		if tel.SupportsHEVC && isUHDOutput(devResolution) {
			if v, ok := byProfile["4k_h265"]; ok && v.SHA256Hash != "" {
				return v.MimeType, v.SHA256Hash, v.SizeBytes
			}
		}
		if v, ok := byProfile["1080p_h264"]; ok && v.SHA256Hash != "" {
			return v.MimeType, v.SHA256Hash, v.SizeBytes
		}
	}
	return mime, sha, size
}

func (s *Server) enqueueDefaultTranscode(ctx context.Context, asset *db.MediaAsset) {
	var profiles []string
	switch {
	case isOfficeMime(asset.MimeType):
		profiles = []string{"office_pdf"}
	case strings.HasPrefix(strings.ToLower(asset.MimeType), "video/"):
		profiles = []string{"1080p_h264"}
		if s.cas != nil {
			if rc, _, err := s.cas.Open(ctx, asset.SHA256Hash); err == nil {
				if tmp, tErr := os.CreateTemp("", "ws-tcprobe-*"); tErr == nil {
					tmpPath := tmp.Name()
					_, _ = io.Copy(tmp, rc)
					_ = tmp.Close()
					if info, ok := ProbeVideoStreamFile(ctx, tmpPath); ok && (info.Width >= 3000 || info.Height >= 2000) {
						profiles = append(profiles, "4k_h265")
					}
					_ = os.Remove(tmpPath)
				}
				_ = rc.Close()
			}
		}
	default:
		return
	}
	for _, profile := range profiles {
		job := &db.TranscodeJob{
			WorkspaceID:   asset.WorkspaceID,
			MediaID:       asset.ID,
			TargetProfile: profile,
			Status:        "queued",
		}
		if err := s.repo.CreateTranscodeJob(ctx, job); err == nil {
			go func(jobID string) {
				_ = workers.RunTranscodeJob(context.Background(), s.repo, s.cas, s.hub, nil, jobID)
			}(job.ID)
		}
	}
}

// --- 1.1 Media Transcoding Handlers ---

func (s *Server) handleListTranscodeJobs(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	mediaID := strings.TrimSpace(r.URL.Query().Get("media_id"))
	jobs, err := s.repo.ListTranscodeJobs(r.Context(), claims.WorkspaceID, mediaID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, jobs)
}

func (s *Server) handleTriggerTranscode(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	mediaID := r.PathValue("id")
	asset, err := s.repo.GetMediaAsset(r.Context(), mediaID)
	if err != nil {
		writeError(w, http.StatusNotFound, "media asset not found")
		return
	}
	if asset.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		TargetProfile string `json:"target_profile"`
		RunSync       bool   `json:"sync"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	profile := strings.TrimSpace(req.TargetProfile)
	if profile == "" {
		if isOfficeMime(asset.MimeType) {
			profile = "office_pdf"
		} else {
			profile = "1080p_h264"
		}
	}
	switch profile {
	case "1080p_h264", "4k_h265", "office_pdf", "office_images":
	default:
		writeError(w, http.StatusBadRequest, "unsupported target_profile (expected 1080p_h264, 4k_h265, office_pdf, or office_images)")
		return
	}

	job := &db.TranscodeJob{
		WorkspaceID:   claims.WorkspaceID,
		MediaID:       asset.ID,
		TargetProfile: profile,
		Status:        "queued",
	}
	if err := s.repo.CreateTranscodeJob(r.Context(), job); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.RunSync {
		_ = workers.RunTranscodeJob(r.Context(), s.repo, s.cas, s.hub, nil, job.ID)
		if updated, uErr := s.repo.GetTranscodeJob(r.Context(), job.ID); uErr == nil {
			writeJSON(w, http.StatusOK, updated)
			return
		}
	} else {
		go func(jobID string) {
			_ = workers.RunTranscodeJob(context.Background(), s.repo, s.cas, s.hub, nil, jobID)
		}(job.ID)
	}
	writeJSON(w, http.StatusAccepted, job)
}

// --- 1.3 Remote Shell, Live Logs & Support Bundle ---

func (s *Server) authorizeDeviceScope(r *http.Request, claims *UserClaims, devID string) (*db.Device, bool) {
	dev, err := s.repo.GetDevice(r.Context(), devID)
	if err != nil {
		return nil, false
	}
	if dev.WorkspaceID != claims.WorkspaceID || !canAccessDeviceGroup(s.resolveUserAllowedGroups(r.Context(), r, claims), dev.GroupID) {
		return nil, false
	}
	return dev, true
}

func (s *Server) handleDeviceShell(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	devID := r.PathValue("id")
	dev, ok := s.authorizeDeviceScope(r, claims, devID)
	if !ok {
		writeError(w, http.StatusForbidden, "device not found or forbidden")
		return
	}
	if dev.PairingStatus != "approved" {
		writeError(w, http.StatusConflict, "device not approved")
		return
	}
	var req struct {
		Command    string `json:"command"`
		TimeoutSec int    `json:"timeout_sec"`
		SessionID  string `json:"session_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Command) == "" {
		writeError(w, http.StatusBadRequest, "command required")
		return
	}

	res, sent, err := s.hub.ExecuteDeviceShellWithSession(r.Context(), dev.ID, strings.TrimSpace(req.Command), req.SessionID, req.TimeoutSec)
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "REMOTE_SHELL_EXEC",
		TargetType:  "device",
		TargetID:    dev.ID,
		Severity:    "warning",
		DetailsJSON: fmt.Sprintf(`{"command":%q,"delivered":%t}`, req.Command, sent),
	})
	if !sent {
		writeError(w, http.StatusConflict, "device WebSocket tunnel offline")
		return
	}
	if err != nil {
		writeError(w, http.StatusGatewayTimeout, "remote shell timed out: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeviceShellInterrupt(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	devID := r.PathValue("id")
	dev, ok := s.authorizeDeviceScope(r, claims, devID)
	if !ok {
		writeError(w, http.StatusForbidden, "device not found or forbidden")
		return
	}
	if dev.PairingStatus != "approved" {
		writeError(w, http.StatusConflict, "device not approved")
		return
	}
	var req struct {
		SessionID string `json:"session_id"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	}
	sent := s.hub.SendToDevice(dev.ID, "shell_interrupt", map[string]string{
		"session_id": strings.TrimSpace(req.SessionID),
	})
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "REMOTE_SHELL_INTERRUPT",
		TargetType:  "device",
		TargetID:    dev.ID,
		Severity:    "warning",
		DetailsJSON: fmt.Sprintf(`{"session_id":%q,"delivered":%t}`, req.SessionID, sent),
	})
	if !sent {
		writeError(w, http.StatusConflict, "device WebSocket tunnel offline")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "interrupt_sent", "session_id": req.SessionID})
}

func (s *Server) handleDevicePTYOpen(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	dev, ok := s.authorizeDeviceScope(r, claims, r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusForbidden, "device not found or forbidden")
		return
	}
	if dev.PairingStatus != "approved" {
		writeError(w, http.StatusConflict, "device not approved")
		return
	}
	var req struct {
		Rows int `json:"rows"`
		Cols int `json:"cols"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	}
	sid, sent, err := s.hub.OpenDevicePTY(r.Context(), dev.ID, req.Rows, req.Cols)
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "REMOTE_PTY_OPEN",
		TargetType:  "device",
		TargetID:    dev.ID,
		Severity:    "warning",
		DetailsJSON: fmt.Sprintf(`{"session_id":%q,"delivered":%t}`, sid, sent),
	})
	if !sent {
		writeError(w, http.StatusConflict, "device WebSocket tunnel offline")
		return
	}
	if err != nil {
		writeError(w, http.StatusGatewayTimeout, "remote PTY open failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"session_id": sid})
}

func (s *Server) handleDevicePTYInput(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	dev, ok := s.authorizeDeviceScope(r, claims, r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusForbidden, "device not found or forbidden")
		return
	}
	var req struct {
		SessionID string `json:"session_id"`
		Data      string `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil || strings.TrimSpace(req.SessionID) == "" {
		writeError(w, http.StatusBadRequest, "session_id required")
		return
	}
	if !s.hub.SendDevicePTYInput(dev.ID, strings.TrimSpace(req.SessionID), req.Data) {
		writeError(w, http.StatusConflict, "device WebSocket tunnel offline")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDevicePTYResize(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	dev, ok := s.authorizeDeviceScope(r, claims, r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusForbidden, "device not found or forbidden")
		return
	}
	var req struct {
		SessionID string `json:"session_id"`
		Rows      int    `json:"rows"`
		Cols      int    `json:"cols"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil || strings.TrimSpace(req.SessionID) == "" {
		writeError(w, http.StatusBadRequest, "session_id required")
		return
	}
	if !s.hub.ResizeDevicePTY(dev.ID, strings.TrimSpace(req.SessionID), req.Rows, req.Cols) {
		writeError(w, http.StatusConflict, "device WebSocket tunnel offline")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDevicePTYPoll(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if _, ok := s.authorizeDeviceScope(r, claims, r.PathValue("id")); !ok {
		writeError(w, http.StatusForbidden, "device not found or forbidden")
		return
	}
	sid := strings.TrimSpace(r.URL.Query().Get("session_id"))
	if sid == "" {
		writeError(w, http.StatusBadRequest, "session_id required")
		return
	}
	out, closed, ok := s.hub.DrainDevicePTY(sid)
	if !ok {
		writeError(w, http.StatusNotFound, "pty session not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session_id": sid, "output": out, "closed": closed})
}

func (s *Server) handleDevicePTYClose(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	dev, ok := s.authorizeDeviceScope(r, claims, r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusForbidden, "device not found or forbidden")
		return
	}
	var req struct {
		SessionID string `json:"session_id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil || strings.TrimSpace(req.SessionID) == "" {
		writeError(w, http.StatusBadRequest, "session_id required")
		return
	}
	sent := s.hub.CloseDevicePTY(dev.ID, strings.TrimSpace(req.SessionID))
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "REMOTE_PTY_CLOSE",
		TargetType:  "device",
		TargetID:    dev.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"session_id":%q,"delivered":%t}`, req.SessionID, sent),
	})
	writeJSON(w, http.StatusOK, map[string]bool{"closed": sent})
}

func (s *Server) handleDeviceLogs(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	devID := r.PathValue("id")
	dev, ok := s.authorizeDeviceScope(r, claims, devID)
	if !ok {
		writeError(w, http.StatusForbidden, "device not found or forbidden")
		return
	}
	enableSub := true
	if raw := strings.TrimSpace(r.URL.Query().Get("subscribe")); raw == "false" || raw == "0" {
		enableSub = false
	}
	subscribed := s.hub.SubscribeDeviceLogs(dev.ID, enableSub)
	entries := s.hub.GetDeviceLogs(dev.ID)
	if entries == nil {
		entries = []ws.DeviceLogEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"device_id":  dev.ID,
		"subscribed": subscribed,
		"entries":    entries,
	})
}

func (s *Server) handleDeviceSupportBundle(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	devID := r.PathValue("id")
	dev, ok := s.authorizeDeviceScope(r, claims, devID)
	if !ok {
		writeError(w, http.StatusForbidden, "device not found or forbidden")
		return
	}

	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "SUPPORT_BUNDLE_DOWNLOADED",
		TargetType:  "device",
		TargetID:    dev.ID,
		DetailsJSON: fmt.Sprintf(`{"device_name":%q}`, dev.Name),
	})

	if rawZip, fname, ok := s.hub.RequestSupportBundle(r.Context(), dev.ID, 3*time.Second); ok && len(rawZip) > 0 {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, fname))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(rawZip)
		return
	}

	// Server-assembled diagnostic bundle fallback when device tunnel/helper is offline.
	outs, _ := s.repo.ListDisplayOutputs(r.Context(), dev.ID)
	audits, _ := s.repo.ListAuditLogs(r.Context(), claims.WorkspaceID, 100)
	var devAudits []db.AuditLog
	for _, a := range audits {
		if a.TargetID == dev.ID || a.ActorID == dev.ID {
			devAudits = append(devAudits, a)
		}
	}
	logs := s.hub.GetDeviceLogs(dev.ID)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	addJSON := func(name string, v any) {
		f, err := zw.Create(name)
		if err != nil {
			return
		}
		b, _ := json.MarshalIndent(v, "", "  ")
		_, _ = f.Write(b)
	}
	addJSON("device.json", dev)
	addJSON("outputs.json", outs)
	addJSON("buffered_logs.json", logs)
	addJSON("audit_events.json", devAudits)
	if f, err := zw.Create("telemetry.json"); err == nil {
		if strings.TrimSpace(dev.TelemetryJSON) == "" {
			_, _ = f.Write([]byte("{}"))
		} else {
			_, _ = f.Write([]byte(dev.TelemetryJSON))
		}
	}
	_ = zw.Close()

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="support-bundle-%s.zip"`, dev.ID))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

// --- 1.4 Read-Only Appliance USB Provisioning ---

func (s *Server) handleApplianceInitBundle(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	wsModel, err := s.repo.GetWorkspaceByID(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		TargetGroupID   string `json:"target_group_id"`
		ServerURL       string `json:"server_url"`
		RelayURL        string `json:"relay_url"`
		EnrollmentToken string `json:"enrollment_token"`
		WifiSSID        string `json:"wifi_ssid"`
		WifiPSK         string `json:"wifi_psk"`
		WifiCountry     string `json:"wifi_country"`
		Timezone        string `json:"timezone"`
		NTPServer       string `json:"ntp_server"`
		HostnamePrefix  string `json:"hostname_prefix"`
		DisplayRotation int    `json:"display_rotation"`
		ReadOnlyRootFS  *bool  `json:"read_only_rootfs"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	tokenPlain := strings.TrimSpace(req.EnrollmentToken)
	if tokenPlain == "" {
		rawTok, tErr := wscrypto.GenerateEnrollmentToken()
		if tErr != nil {
			writeError(w, http.StatusInternalServerError, tErr.Error())
			return
		}
		tokenPlain = rawTok
		exp := time.Now().UTC().Add(30 * 24 * time.Hour).Format(time.RFC3339)
		_ = s.repo.CreateEnrollmentToken(r.Context(), &db.EnrollmentToken{
			WorkspaceID:           claims.WorkspaceID,
			TokenHash:             wscrypto.HashToken(rawTok),
			TargetGroupID:         strings.TrimSpace(req.TargetGroupID),
			MaxUses:               25,
			ExpiresAt:             exp,
			RequireManualApproval: false,
		})
	}

	readOnly := true
	if req.ReadOnlyRootFS != nil {
		readOnly = *req.ReadOnlyRootFS
	}
	serverURL := strings.TrimSpace(req.ServerURL)
	if serverURL == "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		if r.Host != "" {
			serverURL = scheme + "://" + r.Host
		}
	}

	payload := protocol.ApplianceInitPayload{
		Version:         1,
		ServerID:        wsModel.ServerID,
		ServerURL:       serverURL,
		RelayURL:        strings.TrimSpace(req.RelayURL),
		EnrollmentToken: tokenPlain,
		WifiSSID:        strings.TrimSpace(req.WifiSSID),
		WifiPSK:         req.WifiPSK,
		WifiCountry:     strings.TrimSpace(req.WifiCountry),
		Timezone:        strings.TrimSpace(req.Timezone),
		NTPServer:       strings.TrimSpace(req.NTPServer),
		HostnamePrefix:  strings.TrimSpace(req.HostnamePrefix),
		DisplayRotation: req.DisplayRotation,
		ReadOnlyRootFS:  readOnly,
		IssuedAtUTC:     time.Now().UTC().Format(time.RFC3339),
	}
	var env protocol.SignedApplianceInitEnvelope
	if kp, keyID, kErr := s.repo.EnsureWorkspaceHybridKeys(r.Context(), wsModel, s.kek); kErr == nil {
		seq, _ := s.repo.NextWorkspaceEnvelopeSeq(r.Context(), wsModel.ID)
		payload.Version = 2
		env, err = protocol.SignApplianceInitHybrid(payload, kp, keyID, seq)
	} else {
		privBytes, decErr := wscrypto.DecodeBase64(wsModel.ServerPrivEd25519)
		if decErr != nil || len(privBytes) != ed25519.PrivateKeySize {
			writeError(w, http.StatusInternalServerError, "invalid server ed25519 key")
			return
		}
		env, err = protocol.SignApplianceInit(payload, ed25519.PrivateKey(privBytes))
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "APPLIANCE_INIT_GENERATED",
		TargetType:  "workspace",
		TargetID:    wsModel.ID,
		DetailsJSON: fmt.Sprintf(`{"read_only_rootfs":%t,"hostname_prefix":%q}`, readOnly, payload.HostnamePrefix),
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"filename":         "whysignage-init.json",
		"enrollment_token": tokenPlain,
		"envelope":         env,
	})
}

func (s *Server) handleUpdateMediaApproval(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	asset, err := s.repo.GetMediaAsset(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "media asset not found")
		return
	}
	if asset.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		ApprovalStatus string `json:"approval_status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	status := strings.ToLower(strings.TrimSpace(req.ApprovalStatus))
	switch status {
	case "approved", "pending", "rejected":
	default:
		writeError(w, http.StatusBadRequest, "approval_status must be approved, pending, or rejected")
		return
	}
	asset.ApprovalStatus = status
	if err := s.repo.UpdateMediaAsset(r.Context(), asset); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "MEDIA_APPROVAL_UPDATED",
		TargetType:  "media",
		TargetID:    asset.ID,
		DetailsJSON: fmt.Sprintf(`{"approval_status":%q}`, status),
	})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "media_updated", asset)
	s.notifyMediaDevices(r.Context(), claims.WorkspaceID, asset.ID)
	s.notifySmartPlaylistDevices(r.Context(), claims.WorkspaceID)
	writeJSON(w, http.StatusOK, asset)
}

func renderMediaFallbackSVG(label, accent, filename string) []byte {
	safeLabel := html.EscapeString(label)
	safeName := html.EscapeString(filename)
	if len(safeName) > 28 {
		safeName = safeName[:25] + "..."
	}
	return []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="320" height="180" viewBox="0 0 320 180">
<rect width="320" height="180" rx="12" fill="#0f172a"/>
<rect x="8" y="8" width="304" height="164" rx="8" fill="#1e293b" stroke="%s" stroke-width="2"/>
<text x="160" y="78" text-anchor="middle" fill="%s" font-family="system-ui,sans-serif" font-size="22" font-weight="700">%s</text>
<text x="160" y="116" text-anchor="middle" fill="#cbd5e1" font-family="system-ui,sans-serif" font-size="13">%s</text>
</svg>`, accent, accent, safeLabel, safeName))
}

func (s *Server) handleMediaThumbnail(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	asset, err := s.repo.GetMediaAsset(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "media asset not found")
		return
	}
	if asset.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	etag := fmt.Sprintf(`"%s-thumb"`, asset.SHA256Hash)
	if strings.TrimSpace(r.Header.Get("If-None-Match")) == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-store")

	lowMime := strings.ToLower(strings.TrimSpace(asset.MimeType))
	if strings.HasPrefix(lowMime, "image/") {
		rc, _, oErr := s.cas.Open(r.Context(), asset.SHA256Hash)
		if oErr != nil {
			writeError(w, http.StatusNotFound, "blob missing from CAS")
			return
		}
		defer rc.Close()
		w.Header().Set("Content-Type", asset.MimeType)
		http.ServeContent(w, r, asset.Filename, time.Time{}, rc)
		return
	}

	if strings.HasPrefix(lowMime, "video/") {
		if ffmpegBin, fErr := exec.LookPath("ffmpeg"); fErr == nil {
			if jpg := s.extractVideoThumbJPEG(r.Context(), ffmpegBin, asset); len(jpg) > 0 {
				w.Header().Set("Content-Type", "image/jpeg")
				_, _ = w.Write(jpg)
				return
			}
		}
		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		_, _ = w.Write(renderMediaFallbackSVG("VIDEO", "#38bdf8", asset.Filename))
		return
	}

	if lowMime == "application/pdf" || isOfficeMime(lowMime) {
		targetSHA := asset.SHA256Hash
		if lowMime != "application/pdf" {
			targetSHA = ""
			for _, v := range asset.Variants {
				if v.Profile == "office_pdf" && v.SHA256Hash != "" {
					targetSHA = v.SHA256Hash
					break
				}
			}
		}
		if targetSHA != "" {
			if pdftoppmBin, pErr := exec.LookPath("pdftoppm"); pErr == nil {
				if pngBytes := s.extractPDFThumbPNG(r.Context(), pdftoppmBin, targetSHA); len(pngBytes) > 0 {
					w.Header().Set("Content-Type", "image/png")
					_, _ = w.Write(pngBytes)
					return
				}
			}
		}
		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		_, _ = w.Write(renderMediaFallbackSVG("DOC", "#a78bfa", asset.Filename))
		return
	}

	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	_, _ = w.Write(renderMediaFallbackSVG("MEDIA", "#34d399", asset.Filename))
}

func (s *Server) extractVideoThumbJPEG(ctx context.Context, ffmpegBin string, asset *db.MediaAsset) []byte {
	rc, _, err := s.cas.Open(ctx, asset.SHA256Hash)
	if err != nil {
		return nil
	}
	tmpDir, err := os.MkdirTemp("", "ws-thumb-*")
	if err != nil {
		_ = rc.Close()
		return nil
	}
	defer os.RemoveAll(tmpDir)
	ext := filepath.Ext(asset.Filename)
	if ext == "" {
		ext = ".mp4"
	}
	inPath := filepath.Join(tmpDir, "in"+ext)
	outPath := filepath.Join(tmpDir, "thumb.jpg")
	f, err := os.Create(inPath)
	if err != nil {
		_ = rc.Close()
		return nil
	}
	_, _ = io.Copy(f, rc)
	_ = f.Close()
	_ = rc.Close()

	runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, ffmpegBin, "-y", "-ss", "00:00:01", "-i", inPath, "-frames:v", "1", "-vf", "scale=320:-1", outPath)
	if cmd.Run() != nil {
		cmd2 := exec.CommandContext(runCtx, ffmpegBin, "-y", "-i", inPath, "-frames:v", "1", "-vf", "scale=320:-1", outPath)
		if cmd2.Run() != nil {
			return nil
		}
	}
	data, _ := os.ReadFile(outPath)
	return data
}

func (s *Server) extractPDFThumbPNG(ctx context.Context, pdftoppmBin, sha string) []byte {
	rc, _, err := s.cas.Open(ctx, sha)
	if err != nil {
		return nil
	}
	tmpDir, err := os.MkdirTemp("", "ws-pdfthumb-*")
	if err != nil {
		_ = rc.Close()
		return nil
	}
	defer os.RemoveAll(tmpDir)
	inPath := filepath.Join(tmpDir, "doc.pdf")
	f, err := os.Create(inPath)
	if err != nil {
		_ = rc.Close()
		return nil
	}
	_, _ = io.Copy(f, rc)
	_ = f.Close()
	_ = rc.Close()

	runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	prefix := filepath.Join(tmpDir, "page")
	if exec.CommandContext(runCtx, pdftoppmBin, "-png", "-f", "1", "-l", "1", "-scale-to-x", "320", "-scale-to-y", "-1", inPath, prefix).Run() != nil {
		return nil
	}
	matches, _ := filepath.Glob(filepath.Join(tmpDir, "page*.png"))
	if len(matches) == 0 {
		return nil
	}
	data, _ := os.ReadFile(matches[0])
	return data
}
