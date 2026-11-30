package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/dooh"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/tagexpr"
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

	// 2.1 Authenticated Dashboards
	mux.HandleFunc("GET /api/v1/auth-web-sources", s.requirePermission(rbac.PermTemplatesRead, s.handleListAuthWebSources))
	mux.HandleFunc("POST /api/v1/auth-web-sources", s.requirePermission(rbac.PermTemplatesWrite, s.handleCreateAuthWebSource))
	mux.HandleFunc("PUT /api/v1/auth-web-sources/{id}", s.requirePermission(rbac.PermTemplatesWrite, s.handleUpdateAuthWebSource))
	mux.HandleFunc("DELETE /api/v1/auth-web-sources/{id}", s.requirePermission(rbac.PermTemplatesWrite, s.handleDeleteAuthWebSource))
	mux.HandleFunc("POST /api/v1/auth-web-sources/{id}/sync", s.requirePermission(rbac.PermTemplatesWrite, s.handleSyncAuthWebSource))
	for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		mux.HandleFunc(m+" /api/v1/device/auth-proxy/{id}", s.handleDeviceAuthProxy)
		mux.HandleFunc(m+" /api/v1/device/auth-proxy/{id}/{rest...}", s.handleDeviceAuthProxy)
	}

	// 3.1 & 3.2 DOOH Share-of-Voice & Programmatic Backfill (VAST / OpenRTB)
	mux.HandleFunc("GET /api/v1/dooh/campaigns", s.requirePermission(rbac.PermPlaylistsRead, s.handleListDOOHCampaigns))
	mux.HandleFunc("POST /api/v1/dooh/campaigns", s.requirePermission(rbac.PermPlaylistsWrite, s.handleCreateDOOHCampaign))
	mux.HandleFunc("PUT /api/v1/dooh/campaigns/{id}", s.requirePermission(rbac.PermPlaylistsWrite, s.handleUpdateDOOHCampaign))
	mux.HandleFunc("DELETE /api/v1/dooh/campaigns/{id}", s.requirePermission(rbac.PermPlaylistsWrite, s.handleDeleteDOOHCampaign))
	mux.HandleFunc("POST /api/v1/dooh/compile", s.requirePermission(rbac.PermPlaylistsWrite, s.handleCompileDOOHLoop))
	mux.HandleFunc("GET /api/v1/dooh/reports", s.requirePermission(rbac.PermAnalyticsRead, s.handleDOOHReports))

	mux.HandleFunc("GET /api/v1/dooh/backfill", s.requirePermission(rbac.PermPlaylistsRead, s.handleListDOOHBackfill))
	mux.HandleFunc("POST /api/v1/dooh/backfill", s.requirePermission(rbac.PermPlaylistsWrite, s.handleCreateDOOHBackfill))
	mux.HandleFunc("PUT /api/v1/dooh/backfill/{id}", s.requirePermission(rbac.PermPlaylistsWrite, s.handleUpdateDOOHBackfill))
	mux.HandleFunc("DELETE /api/v1/dooh/backfill/{id}", s.requirePermission(rbac.PermPlaylistsWrite, s.handleDeleteDOOHBackfill))
	mux.HandleFunc("POST /api/v1/dooh/backfill/{id}/fetch", s.requirePermission(rbac.PermPlaylistsWrite, s.handleFetchDOOHBackfill))
}

func isOfficeMime(mimeType string) bool {
	lower := strings.ToLower(strings.TrimSpace(mimeType))
	return strings.Contains(lower, "officedocument") ||
		strings.Contains(lower, "ms-powerpoint") ||
		strings.Contains(lower, "msword") ||
		strings.Contains(lower, "ms-excel") ||
		strings.Contains(lower, "opendocument")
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
			SupportsHEVC bool `json:"supports_hevc"`
		}
		if telemetryJSON != "" {
			_ = json.Unmarshal([]byte(telemetryJSON), &tel)
		}
		is4K := strings.Contains(devResolution, "3840") || strings.Contains(devResolution, "2160") || strings.Contains(strings.ToLower(devResolution), "4k")
		if tel.SupportsHEVC && (is4K || byProfile["1080p_h264"].SHA256Hash == "") {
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

	privBytes, err := wscrypto.DecodeBase64(wsModel.ServerPrivEd25519)
	if err != nil || len(privBytes) != ed25519.PrivateKeySize {
		writeError(w, http.StatusInternalServerError, "invalid server ed25519 key")
		return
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
	env, err := protocol.SignApplianceInit(payload, ed25519.PrivateKey(privBytes))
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

// --- 2.1 Authenticated Dashboards ---

type authWebRequest struct {
	Name             string                        `json:"name"`
	TargetURL        string                        `json:"target_url"`
	AuthType         string                        `json:"auth_type"`
	Secret           string                        `json:"secret,omitempty"`
	Credentials      *workers.AuthWebSecretPayload `json:"credentials,omitempty"`
	ScriptSteps      []db.AuthScriptStep           `json:"script_steps,omitempty"`
	RefreshIntervalS int                           `json:"refresh_interval_s"`
	Mode             string                        `json:"mode"`
	ViewportWidth    int                           `json:"viewport_width"`
	ViewportHeight   int                           `json:"viewport_height"`
	Enabled          *bool                         `json:"enabled"`
}

func serializeAuthSecret(req authWebRequest) string {
	if req.Credentials != nil {
		creds := *req.Credentials
		if creds.HeaderName != "" && creds.HeaderValue != "" {
			if creds.Headers == nil {
				creds.Headers = make(map[string]string)
			}
			if _, exists := creds.Headers[creds.HeaderName]; !exists {
				creds.Headers[creds.HeaderName] = creds.HeaderValue
			}
		}
		b, _ := json.Marshal(creds)
		return string(b)
	}
	if strings.TrimSpace(req.Secret) != "" {
		return strings.TrimSpace(req.Secret)
	}
	return ""
}

func (s *Server) handleListAuthWebSources(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	items, err := s.repo.ListAuthWebSources(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateAuthWebSource(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req authWebRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.TargetURL) == "" {
		writeError(w, http.StatusBadRequest, "target_url required")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	src := &db.AuthWebSource{
		WorkspaceID:      claims.WorkspaceID,
		Name:             strings.TrimSpace(req.Name),
		TargetURL:        strings.TrimSpace(req.TargetURL),
		AuthType:         strings.TrimSpace(req.AuthType),
		ScriptSteps:      req.ScriptSteps,
		RefreshIntervalS: req.RefreshIntervalS,
		Mode:             strings.TrimSpace(req.Mode),
		ViewportWidth:    req.ViewportWidth,
		ViewportHeight:   req.ViewportHeight,
		Enabled:          enabled,
	}
	if src.Name == "" {
		src.Name = src.TargetURL
	}
	if err := s.repo.SaveAuthWebSource(r.Context(), src); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if plain := serializeAuthSecret(req); plain != "" {
		enc, eErr := workers.EncryptVaultSecret(s.jwtSecret, claims.WorkspaceID, src.ID, plain)
		if eErr != nil {
			writeError(w, http.StatusInternalServerError, eErr.Error())
			return
		}
		src.SecretEnc = enc
		_ = s.repo.SaveAuthWebSource(r.Context(), src)
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "AUTH_WEB_SOURCE_CREATED",
		TargetType:  "auth_web_source",
		TargetID:    src.ID,
		DetailsJSON: fmt.Sprintf(`{"name":%q,"auth_type":%q,"mode":%q}`, src.Name, src.AuthType, src.Mode),
	})
	writeJSON(w, http.StatusCreated, src)
}

func (s *Server) handleUpdateAuthWebSource(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetAuthWebSource(r.Context(), id)
	if err != nil || prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "auth web source not found")
		return
	}
	var req authWebRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		prev.Name = strings.TrimSpace(req.Name)
	}
	if strings.TrimSpace(req.TargetURL) != "" {
		prev.TargetURL = strings.TrimSpace(req.TargetURL)
	}
	if strings.TrimSpace(req.AuthType) != "" {
		prev.AuthType = strings.TrimSpace(req.AuthType)
	}
	if strings.TrimSpace(req.Mode) != "" {
		prev.Mode = strings.TrimSpace(req.Mode)
	}
	if req.RefreshIntervalS > 0 {
		prev.RefreshIntervalS = req.RefreshIntervalS
	}
	if req.ViewportWidth > 0 {
		prev.ViewportWidth = req.ViewportWidth
	}
	if req.ViewportHeight > 0 {
		prev.ViewportHeight = req.ViewportHeight
	}
	if req.ScriptSteps != nil {
		prev.ScriptSteps = req.ScriptSteps
	}
	if req.Enabled != nil {
		prev.Enabled = *req.Enabled
	}
	if plain := serializeAuthSecret(req); plain != "" {
		enc, eErr := workers.EncryptVaultSecret(s.jwtSecret, claims.WorkspaceID, prev.ID, plain)
		if eErr != nil {
			writeError(w, http.StatusInternalServerError, eErr.Error())
			return
		}
		prev.SecretEnc = enc
	}
	if err := s.repo.SaveAuthWebSource(r.Context(), prev); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "AUTH_WEB_SOURCE_UPDATED",
		TargetType:  "auth_web_source",
		TargetID:    prev.ID,
		DetailsJSON: fmt.Sprintf(`{"name":%q,"auth_type":%q,"mode":%q}`, prev.Name, prev.AuthType, prev.Mode),
	})
	writeJSON(w, http.StatusOK, prev)
}

func (s *Server) handleDeleteAuthWebSource(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetAuthWebSource(r.Context(), id)
	if err != nil || prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "auth web source not found")
		return
	}
	_ = s.repo.DeleteAuthWebSource(r.Context(), id)
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "AUTH_WEB_SOURCE_DELETED",
		TargetType:  "auth_web_source",
		TargetID:    id,
		DetailsJSON: fmt.Sprintf(`{"name":%q}`, prev.Name),
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleSyncAuthWebSource(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	src, err := s.repo.GetAuthWebSource(r.Context(), id)
	if err != nil || src.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "auth web source not found")
		return
	}
	asset, syncErr := workers.SyncAuthWebSourceWithClient(r.Context(), s.repo, s.cas, s.hub, s.jwtSecret, nil, src)
	if syncErr != nil {
		writeError(w, http.StatusBadGateway, syncErr.Error())
		return
	}
	writeJSON(w, http.StatusOK, asset)
}

func (s *Server) signScopedCookieToken(scope, subjectID string, ttl time.Duration) string {
	exp := time.Now().UTC().Add(ttl).Unix()
	payload := scope + "|" + subjectID + "|" + strconv.FormatInt(exp, 10)
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = mac.Write([]byte("ws-subresource-cookie-v1:" + payload))
	return payload + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) verifyScopedCookieToken(tok, expectedScope, expectedSubject string) (string, bool) {
	parts := strings.Split(strings.TrimSpace(tok), ".")
	if len(parts) != 2 {
		return "", false
	}
	fields := strings.Split(parts[0], "|")
	if len(fields) != 3 || fields[0] != expectedScope || (expectedSubject != "" && fields[1] != expectedSubject) {
		return "", false
	}
	expUnix, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || time.Now().UTC().Unix() > expUnix {
		return "", false
	}
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = mac.Write([]byte("ws-subresource-cookie-v1:" + parts[0]))
	expectedSig := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(strings.ToLower(parts[1])), []byte(strings.ToLower(expectedSig))) {
		return "", false
	}
	return fields[1], true
}

func (s *Server) handleDeviceAuthProxy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cookieName := "ws_authproxy_" + id
	var dev *db.Device
	issuedByDeviceAuth := false
	if d, _, _, _ := s.authenticateDevice(r, false); d != nil {
		dev = d
		issuedByDeviceAuth = true
	} else if c, cErr := r.Cookie(cookieName); cErr == nil {
		if devID, ok := s.verifyScopedCookieToken(c.Value, "authproxy:"+id, ""); ok {
			if loaded, dErr := s.repo.GetDevice(r.Context(), devID); dErr == nil && loaded.PairingStatus == "approved" {
				dev = loaded
			}
		}
	}
	if dev == nil {
		writeError(w, http.StatusUnauthorized, "device authentication required")
		return
	}
	src, err := s.repo.GetAuthWebSource(r.Context(), id)
	if err != nil || src.WorkspaceID != dev.WorkspaceID {
		writeError(w, http.StatusNotFound, "auth web source not found")
		return
	}
	if !src.Enabled || !strings.EqualFold(src.Mode, "proxy") {
		writeError(w, http.StatusForbidden, "proxy mode not enabled for source")
		return
	}
	targetURL, err := url.Parse(strings.TrimSpace(src.TargetURL))
	if err != nil || targetURL.Scheme == "" || targetURL.Host == "" {
		writeError(w, http.StatusBadRequest, "invalid target_url")
		return
	}
	if err := netguard.ValidateURL(src.TargetURL, netguard.AllowPrivateURLs()); err != nil {
		writeError(w, http.StatusForbidden, "blocked target_url: "+err.Error())
		return
	}
	var creds workers.AuthWebSecretPayload
	if strings.TrimSpace(src.SecretEnc) != "" {
		plain, decErr := workers.DecryptVaultSecret(s.jwtSecret, src.WorkspaceID, src.ID, src.SecretEnc)
		if decErr != nil {
			writeError(w, http.StatusInternalServerError, "credential decryption failed")
			return
		}
		if jErr := json.Unmarshal([]byte(plain), &creds); jErr != nil {
			creds.Token = strings.TrimSpace(plain)
		}
	}
	vaultCookie := workers.BuildCookieVaultHeader(s.jwtSecret, src)
	proxyPrefix := "/api/v1/device/auth-proxy/" + id
	rest := strings.TrimPrefix(r.PathValue("rest"), "/")
	proxy := httputil.NewSingleHostReverseProxy(targetURL)
	proxy.Transport = netguard.NewHTTPClient(30*time.Second, netguard.AllowPrivateURLs()).Transport
	origDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		origDirector(req)
		req.Host = targetURL.Host
		req.Header.Del("Authorization")
		req.Header.Del("X-Device-Token")
		req.Header.Del("Accept-Encoding")
		for k := range req.Header {
			if strings.HasPrefix(strings.ToLower(k), "x-whysignage-") {
				req.Header.Del(k)
			}
		}
		// Strip our own signed auth-proxy cookie before passing any client cookies upstream.
		var filteredCookies []string
		for _, ck := range req.Cookies() {
			if ck.Name != cookieName && !strings.HasPrefix(ck.Name, "ws_subres_") {
				filteredCookies = append(filteredCookies, ck.Name+"="+ck.Value)
			}
		}
		req.Header.Del("Cookie")
		if len(filteredCookies) > 0 {
			req.Header.Set("Cookie", strings.Join(filteredCookies, "; "))
		}
		if rest != "" {
			basePath := strings.TrimRight(targetURL.Path, "/")
			req.URL.Path = basePath + "/" + rest
		} else {
			req.URL.Path = targetURL.Path
			if req.URL.Path == "" {
				req.URL.Path = "/"
			}
		}
		if r.URL.RawQuery != "" && targetURL.RawQuery != "" {
			req.URL.RawQuery = targetURL.RawQuery + "&" + r.URL.RawQuery
		} else if r.URL.RawQuery != "" {
			req.URL.RawQuery = r.URL.RawQuery
		} else {
			req.URL.RawQuery = targetURL.RawQuery
		}
		workers.ApplyAuthWebCredentials(req, src.AuthType, creds)
		if vaultCookie != "" {
			existingC := req.Header.Get("Cookie")
			if existingC != "" {
				req.Header.Set("Cookie", existingC+"; "+vaultCookie)
			} else {
				req.Header.Set("Cookie", vaultCookie)
			}
		}
	}
	rootRelAttrRe := regexp.MustCompile(`(?i)\b(href|src|action)=["'](/[^/"'][^"']*)["']`)
	proxy.ModifyResponse = func(resp *http.Response) error {
		resp.Header.Del("X-Frame-Options")
		if csp := resp.Header.Get("Content-Security-Policy"); csp != "" {
			parts := strings.Split(csp, ";")
			kept := parts[:0]
			for _, part := range parts {
				if !strings.Contains(strings.ToLower(strings.TrimSpace(part)), "frame-ancestors") {
					kept = append(kept, part)
				}
			}
			if len(kept) > 0 {
				resp.Header.Set("Content-Security-Policy", strings.Join(kept, ";"))
			} else {
				resp.Header.Del("Content-Security-Policy")
			}
		}
		if strings.EqualFold(src.AuthType, "form") && creds.Username != "" {
			locLow := strings.ToLower(resp.Header.Get("Location"))
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden ||
				(resp.StatusCode >= 300 && resp.StatusCode < 400 && strings.Contains(locLow, "login")) {
				_, _ = workers.RefreshAuthWebFormCookies(r.Context(), s.repo, s.jwtSecret, nil, src, creds)
			}
		}
		if loc := strings.TrimSpace(resp.Header.Get("Location")); loc != "" {
			if parsedLoc, lErr := url.Parse(loc); lErr == nil {
				if !parsedLoc.IsAbs() {
					cleanLoc := "/" + strings.TrimLeft(parsedLoc.Path, "/")
					if parsedLoc.RawQuery != "" {
						cleanLoc += "?" + parsedLoc.RawQuery
					}
					resp.Header.Set("Location", proxyPrefix+cleanLoc)
				} else if strings.EqualFold(parsedLoc.Host, targetURL.Host) {
					rel := "/" + strings.TrimLeft(parsedLoc.Path, "/")
					if parsedLoc.RawQuery != "" {
						rel += "?" + parsedLoc.RawQuery
					}
					resp.Header.Set("Location", proxyPrefix+rel)
				}
			}
		}
		if setCookies := resp.Header.Values("Set-Cookie"); len(setCookies) > 0 {
			resp.Header.Del("Set-Cookie")
			for _, sc := range setCookies {
				resp.Header.Add("Set-Cookie", rewriteUpstreamSetCookie(sc, proxyPrefix+"/"))
			}
		}
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		if strings.Contains(ct, "text/html") && resp.Header.Get("Content-Encoding") == "" && resp.Body != nil {
			if rawHTML, rErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20)); rErr == nil {
				_ = resp.Body.Close()
				rewritten := rootRelAttrRe.ReplaceAllStringFunc(string(rawHTML), func(m string) string {
					sub := rootRelAttrRe.FindStringSubmatch(m)
					if len(sub) != 3 || strings.HasPrefix(sub[2], proxyPrefix+"/") || sub[2] == proxyPrefix {
						return m
					}
					return sub[1] + `="` + proxyPrefix + sub[2] + `"`
				})
				b := []byte(rewritten)
				resp.Body = io.NopCloser(bytes.NewReader(b))
				resp.ContentLength = int64(len(b))
				resp.Header.Set("Content-Length", strconv.Itoa(len(b)))
			}
		}
		return nil
	}
	proxy.ErrorHandler = func(rw http.ResponseWriter, _ *http.Request, pErr error) {
		writeError(rw, http.StatusBadGateway, pErr.Error())
	}
	if issuedByDeviceAuth || dev != nil {
		http.SetCookie(w, &http.Cookie{
			Name:     cookieName,
			Value:    s.signScopedCookieToken("authproxy:"+id, dev.ID, 15*time.Minute),
			Path:     proxyPrefix,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   900,
		})
	}
	w.Header().Del("X-Frame-Options")
	proxy.ServeHTTP(w, r)
}

func rewriteUpstreamSetCookie(raw, newPath string) string {
	parts := strings.Split(raw, ";")
	out := make([]string, 0, len(parts)+1)
	if len(parts) > 0 {
		out = append(out, strings.TrimSpace(parts[0]))
	}
	for _, attr := range parts[1:] {
		trimmed := strings.TrimSpace(attr)
		low := strings.ToLower(trimmed)
		if strings.HasPrefix(low, "domain=") || strings.HasPrefix(low, "path=") {
			continue
		}
		out = append(out, trimmed)
	}
	out = append(out, "Path="+newPath)
	return strings.Join(out, "; ")
}

// --- 3.1 & 3.2 DOOH Share-of-Voice & Programmatic Backfill ---

func (s *Server) handleListDOOHCampaigns(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	items, err := s.repo.ListCampaignsSoV(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func validateDOOHCampaignInput(c *db.CampaignSoV) error {
	c.Name = strings.TrimSpace(c.Name)
	c.AdvertiserID = strings.TrimSpace(c.AdvertiserID)
	c.TargetTagExpr = strings.TrimSpace(c.TargetTagExpr)
	if c.Name == "" || c.AdvertiserID == "" {
		return errors.New("name and advertiser_id required")
	}
	if c.SharePercent <= 0 || c.SharePercent > 100 {
		return errors.New("share_percent must be between 1 and 100")
	}
	if err := tagexpr.Validate(c.TargetTagExpr); err != nil {
		return fmt.Errorf("invalid target_tag_expr: %w", err)
	}
	if c.MaxImpressionsTotal < 0 || c.MaxImpressionsDaily < 0 {
		return errors.New("impression caps must be non-negative")
	}
	if c.CPMRate < 0 || c.BudgetCap < 0 {
		return errors.New("cpm_rate and budget_cap must be non-negative")
	}
	return nil
}

func (s *Server) handleCreateDOOHCampaign(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.enforceEnterpriseFeature(r.Context(), claims.WorkspaceID, "dooh"); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	var c db.CampaignSoV
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	c.ID = ""
	c.WorkspaceID = claims.WorkspaceID
	if err := validateDOOHCampaignInput(&c); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.repo.SaveCampaignSoV(r.Context(), &c); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "DOOH_CAMPAIGN_CREATED",
		TargetType:  "dooh_campaign",
		TargetID:    c.ID,
		DetailsJSON: fmt.Sprintf(`{"name":%q,"advertiser_id":%q,"share_percent":%d}`, c.Name, c.AdvertiserID, c.SharePercent),
	})
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleUpdateDOOHCampaign(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetCampaignSoV(r.Context(), id)
	if err != nil || prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "campaign not found")
		return
	}
	var c db.CampaignSoV
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	c.ID = id
	c.WorkspaceID = claims.WorkspaceID
	if err := validateDOOHCampaignInput(&c); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.repo.SaveCampaignSoV(r.Context(), &c); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "DOOH_CAMPAIGN_UPDATED",
		TargetType:  "dooh_campaign",
		TargetID:    c.ID,
		DetailsJSON: fmt.Sprintf(`{"name":%q,"share_percent":%d}`, c.Name, c.SharePercent),
	})
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleDeleteDOOHCampaign(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetCampaignSoV(r.Context(), id)
	if err != nil || prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "campaign not found")
		return
	}
	_ = s.repo.DeleteCampaignSoV(r.Context(), id)
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "DOOH_CAMPAIGN_DELETED",
		TargetType:  "dooh_campaign",
		TargetID:    id,
		DetailsJSON: fmt.Sprintf(`{"name":%q}`, prev.Name),
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleCompileDOOHLoop(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		CampaignIDs         []string `json:"campaign_ids"`
		DeviceTags          []string `json:"device_tags"`
		EditorialPlaylistID string   `json:"editorial_playlist_id"`
		SaveToPlaylistID    string   `json:"save_to_playlist_id"`
		TotalSlots          int      `json:"total_slots"`
		DefaultDurationMs   int64    `json:"default_duration_ms"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	allCamps, err := s.repo.ListCampaignsSoV(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	filterSet := make(map[string]struct{}, len(req.CampaignIDs))
	for _, cid := range req.CampaignIDs {
		filterSet[cid] = struct{}{}
	}

	allMedia, _ := s.repo.ListMediaAssets(r.Context(), claims.WorkspaceID)
	assetMap := make(map[string]db.MediaAsset, len(allMedia))
	mediaTypes := make(map[string]string, len(allMedia))
	var programmaticAssets []db.MediaAsset
	for _, m := range allMedia {
		assetMap[m.ID] = m
		switch {
		case strings.HasPrefix(m.MimeType, "video/"):
			mediaTypes[m.ID] = "video"
		case m.MimeType == "application/pdf" || isOfficeMime(m.MimeType):
			mediaTypes[m.ID] = "pdf"
		case m.MimeType == "application/zip":
			mediaTypes[m.ID] = "web"
		case strings.HasPrefix(m.MimeType, "audio/"):
			mediaTypes[m.ID] = "audio"
		default:
			mediaTypes[m.ID] = "image"
		}
		if m.ArchivedAt != "" || strings.EqualFold(m.ApprovalStatus, "rejected") {
			continue
		}
		for _, t := range m.Tags {
			if strings.EqualFold(strings.TrimSpace(t), "programmatic") {
				programmaticAssets = append(programmaticAssets, m)
				break
			}
		}
	}

	todayUTC := time.Now().UTC().Format("2006-01-02")
	mediaImpsTotal := make(map[string]int64)
	mediaImpsDaily := make(map[string]int64)
	if pops, pErr := s.repo.ListProofOfPlayFiltered(r.Context(), claims.WorkspaceID, "", "", "", "", 50000); pErr == nil {
		for _, p := range pops {
			mediaImpsTotal[p.MediaID]++
			if len(p.StartedAtUTC) >= 10 && p.StartedAtUTC[:10] == todayUTC {
				mediaImpsDaily[p.MediaID]++
			}
		}
	}

	specs := make([]dooh.CampaignSpec, 0, len(allCamps))
	for _, c := range allCamps {
		if !c.Enabled {
			continue
		}
		if len(c.StartDate) >= 10 && todayUTC < c.StartDate[:10] {
			continue
		}
		if len(c.EndDate) >= 10 && todayUTC > c.EndDate[:10] {
			continue
		}
		if len(filterSet) > 0 {
			if _, ok := filterSet[c.ID]; !ok {
				continue
			}
		}
		if len(req.DeviceTags) > 0 && strings.TrimSpace(c.TargetTagExpr) != "" {
			if ok, mErr := tagexpr.Matches(c.TargetTagExpr, req.DeviceTags); mErr != nil || !ok {
				continue
			}
		}
		var usedTotal, usedDaily int64
		for _, mid := range c.MediaIDs {
			usedTotal += mediaImpsTotal[mid]
			usedDaily += mediaImpsDaily[mid]
		}
		specs = append(specs, dooh.CampaignSpec{
			ID:                   c.ID,
			Name:                 c.Name,
			AdvertiserID:         c.AdvertiserID,
			AdvertiserName:       c.AdvertiserName,
			Category:             c.Category,
			SharePercent:         c.SharePercent,
			MediaIDs:             c.MediaIDs,
			SlotDurationMs:       c.SlotDurationMs,
			MaxImpressionsTotal:  int64(c.MaxImpressionsTotal),
			MaxImpressionsDaily:  int64(c.MaxImpressionsDaily),
			UsedImpressionsTotal: usedTotal,
			UsedImpressionsDaily: usedDaily,
			CPMRate:              c.CPMRate,
			BudgetCap:            c.BudgetCap,
			MediaTypes:           mediaTypes,
		})
	}

	var editorial []protocol.PlaylistItemSpec
	if strings.TrimSpace(req.EditorialPlaylistID) != "" {
		if pl, pErr := s.repo.GetPlaylist(r.Context(), req.EditorialPlaylistID); pErr == nil && pl.WorkspaceID == claims.WorkspaceID {
			editorial = pl.Items
		}
	}

	compiledItems, report, err := dooh.CompileSoVLoop(specs, editorial, req.TotalSlots, req.DefaultDurationMs)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if report.UnfilledBackfillSlots > 0 && len(programmaticAssets) > 0 {
		backfillPool := make([]protocol.PlaylistItemSpec, 0, len(programmaticAssets))
		for _, pa := range programmaticAssets {
			dur := pa.DurationMs
			if dur <= 0 {
				dur = req.DefaultDurationMs
			}
			if dur <= 0 {
				dur = 10000
			}
			typ := mediaTypes[pa.ID]
			if typ == "" {
				typ = "image"
			}
			backfillPool = append(backfillPool, protocol.PlaylistItemSpec{
				MediaID:    pa.ID,
				Type:       typ,
				DurationMs: dur,
			})
		}
		compiledItems = dooh.InterleaveBackfillSlots(compiledItems, report.UnfilledBackfillSlots, backfillPool)
		report.UnfilledBackfillSlots = 0
	}
	for i := range compiledItems {
		if typ := mediaTypes[compiledItems[i].MediaID]; typ != "" {
			compiledItems[i].Type = typ
		}
	}

	savedPlaylistID := ""
	if strings.TrimSpace(req.SaveToPlaylistID) != "" {
		pl, pErr := s.repo.GetPlaylist(r.Context(), req.SaveToPlaylistID)
		if pErr != nil || pl.WorkspaceID != claims.WorkspaceID {
			writeError(w, http.StatusBadRequest, "invalid save_to_playlist_id")
			return
		}
		pl.Items = compiledItems
		if err := s.repo.SavePlaylist(r.Context(), pl); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		savedPlaylistID = pl.ID
		affected := make(map[string]struct{})
		if tpls, err := s.repo.ListTemplates(r.Context(), claims.WorkspaceID); err == nil {
			for _, tpl := range tpls {
				for _, z := range tpl.Zones {
					if z.PlaylistID == pl.ID {
						affected[tpl.ID] = struct{}{}
						break
					}
				}
			}
		}
		s.notifyContentDevices(r.Context(), claims.WorkspaceID, affected, map[string]struct{}{pl.ID: {}}, map[string]string{"playlist_id": pl.ID})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items":             compiledItems,
		"report":            report,
		"saved_playlist_id": savedPlaylistID,
	})
}

func (s *Server) handleDOOHReports(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	q := r.URL.Query()
	fromUTC := strings.TrimSpace(q.Get("from_utc"))
	if fromUTC == "" {
		fromUTC = strings.TrimSpace(q.Get("from"))
	}
	toUTC := strings.TrimSpace(q.Get("to_utc"))
	if toUTC == "" {
		toUTC = strings.TrimSpace(q.Get("to"))
	}
	campaignFilter := strings.TrimSpace(q.Get("campaign_id"))
	deviceTagFilter := strings.TrimSpace(q.Get("device_tag"))
	format := strings.TrimSpace(q.Get("format"))

	camps, err := s.repo.ListCampaignsSoV(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if campaignFilter != "" {
		filtered := make([]db.CampaignSoV, 0, 1)
		for _, c := range camps {
			if c.ID == campaignFilter {
				filtered = append(filtered, c)
			}
		}
		camps = filtered
	}
	pops, err := s.repo.ListProofOfPlayFiltered(r.Context(), claims.WorkspaceID, "", "", fromUTC, toUTC, 50000)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var allowedDevs map[string]struct{}
	if deviceTagFilter != "" {
		allowedDevs = make(map[string]struct{})
		if devs, dErr := s.repo.ListDevices(r.Context(), claims.WorkspaceID); dErr == nil {
			for _, d := range devs {
				for _, dt := range d.Tags {
					if strings.EqualFold(strings.TrimSpace(dt), deviceTagFilter) {
						allowedDevs[d.ID] = struct{}{}
						break
					}
				}
			}
		}
	}

	effectiveCPM := 5.0
	if sources, bErr := s.repo.ListDOOHBackfillSources(r.Context(), claims.WorkspaceID); bErr == nil {
		var sumCPM float64
		var cntCPM int
		for _, src := range sources {
			if src.MinCPM > 0 {
				sumCPM += src.MinCPM
				cntCPM++
			}
		}
		if cntCPM > 0 {
			effectiveCPM = sumCPM / float64(cntCPM)
		}
	}

	type campRow struct {
		CampaignID          string  `json:"campaign_id"`
		CampaignName        string  `json:"campaign_name"`
		AdvertiserID        string  `json:"advertiser_id"`
		AdvertiserName      string  `json:"advertiser_name,omitempty"`
		Category            string  `json:"category,omitempty"`
		SharePercent        int     `json:"share_percent"`
		Impressions         int     `json:"impressions"`
		TotalPlayedMs       int64   `json:"total_played_ms"`
		DevicesReached      int     `json:"devices_reached"`
		AvgDurationSec      float64 `json:"avg_duration_sec"`
		PacingPct           float64 `json:"pacing_pct"`
		CPMRate             float64 `json:"cpm_rate,omitempty"`
		BudgetCap           float64 `json:"budget_cap,omitempty"`
		MaxImpressionsTotal int     `json:"max_impressions_total,omitempty"`
		MaxImpressionsDaily int     `json:"max_impressions_daily,omitempty"`
		EstimatedRevenue    float64 `json:"estimated_revenue"`
	}

	campIdxByID := make(map[string]int, len(camps))
	mediaToCamps := make(map[string][]int)
	rows := make([]campRow, len(camps))
	devSets := make([]map[string]struct{}, len(camps))
	shareSumByMedia := make(map[string]int)
	for i, c := range camps {
		campIdxByID[c.ID] = i
		cpm := c.CPMRate
		if cpm <= 0 {
			cpm = effectiveCPM
		}
		rows[i] = campRow{
			CampaignID:          c.ID,
			CampaignName:        c.Name,
			AdvertiserID:        c.AdvertiserID,
			AdvertiserName:      c.AdvertiserName,
			Category:            c.Category,
			SharePercent:        c.SharePercent,
			CPMRate:             cpm,
			BudgetCap:           c.BudgetCap,
			MaxImpressionsTotal: c.MaxImpressionsTotal,
			MaxImpressionsDaily: c.MaxImpressionsDaily,
		}
		devSets[i] = make(map[string]struct{})
		for _, mid := range c.MediaIDs {
			mediaToCamps[mid] = append(mediaToCamps[mid], i)
			shareSumByMedia[mid] += max(1, c.SharePercent)
		}
	}

	totalImps := 0
	var totalMs int64
	var totalRevenue float64
	matchedPops := make([]protocol.ProofOfPlayRecord, 0)
	fracImps := make([]float64, len(camps))
	fracMs := make([]float64, len(camps))
	for _, p := range pops {
		if allowedDevs != nil {
			if _, ok := allowedDevs[p.DeviceID]; !ok {
				continue
			}
		}
		idxs := mediaToCamps[p.MediaID]
		if len(idxs) == 0 {
			continue
		}
		matchedPops = append(matchedPops, p)
		totalImps++
		totalMs += p.PlayedMs
		if len(idxs) == 1 {
			idx := idxs[0]
			fracImps[idx] += 1.0
			fracMs[idx] += float64(p.PlayedMs)
			devSets[idx][p.DeviceID] = struct{}{}
			continue
		}
		denom := float64(shareSumByMedia[p.MediaID])
		for _, idx := range idxs {
			w := float64(max(1, rows[idx].SharePercent)) / denom
			fracImps[idx] += w
			fracMs[idx] += float64(p.PlayedMs) * w
			devSets[idx][p.DeviceID] = struct{}{}
		}
	}
	for i := range rows {
		rows[i].Impressions = int(fracImps[i] + 0.5)
		rows[i].TotalPlayedMs = int64(fracMs[i] + 0.5)
		rows[i].DevicesReached = len(devSets[i])
		if rows[i].Impressions > 0 {
			rows[i].AvgDurationSec = float64(rows[i].TotalPlayedMs) / float64(rows[i].Impressions) / 1000.0
		}
		if totalImps > 0 && rows[i].SharePercent > 0 {
			expectedShareImps := float64(totalImps) * float64(rows[i].SharePercent) / 100.0
			if expectedShareImps > 0 {
				rows[i].PacingPct = float64(int((float64(rows[i].Impressions)*100.0/expectedShareImps)*10)) / 10.0
			}
		}
		rev := float64(rows[i].Impressions) / 1000.0 * rows[i].CPMRate
		if rows[i].BudgetCap > 0 && rev > rows[i].BudgetCap {
			rev = rows[i].BudgetCap
		}
		rows[i].EstimatedRevenue = float64(int(rev*100)) / 100.0
		totalRevenue += rows[i].EstimatedRevenue
	}

	if strings.EqualFold(format, "csv") {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="dooh-sov-report.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"campaign_id", "campaign_name", "advertiser_id", "advertiser_name", "category", "share_percent", "impressions", "total_played_ms", "devices_reached", "avg_duration_sec", "pacing_pct", "cpm_rate", "budget_cap", "max_impressions_total", "max_impressions_daily", "estimated_revenue"})
		for _, row := range rows {
			_ = cw.Write([]string{
				row.CampaignID,
				row.CampaignName,
				row.AdvertiserID,
				row.AdvertiserName,
				row.Category,
				fmt.Sprintf("%d", row.SharePercent),
				fmt.Sprintf("%d", row.Impressions),
				fmt.Sprintf("%d", row.TotalPlayedMs),
				fmt.Sprintf("%d", row.DevicesReached),
				fmt.Sprintf("%.2f", row.AvgDurationSec),
				fmt.Sprintf("%.1f", row.PacingPct),
				fmt.Sprintf("%.2f", row.CPMRate),
				fmt.Sprintf("%.2f", row.BudgetCap),
				fmt.Sprintf("%d", row.MaxImpressionsTotal),
				fmt.Sprintf("%d", row.MaxImpressionsDaily),
				fmt.Sprintf("%.2f", row.EstimatedRevenue),
			})
		}
		cw.Flush()
		return
	}
	if strings.EqualFold(format, "pdf") {
		wsLabel := claims.WorkspaceID
		if ws, wErr := s.repo.GetWorkspaceByID(r.Context(), claims.WorkspaceID); wErr == nil && strings.TrimSpace(ws.Name) != "" {
			wsLabel = ws.Name + " DOOH SoV"
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="dooh-sov-report.pdf"`)
		pdfLines := make([]string, 0, len(rows)+2)
		pdfLines = append(pdfLines, fmt.Sprintf("Total Impressions: %d | Total Revenue: $%.2f | CPM: $%.2f", totalImps, totalRevenue, effectiveCPM))
		for _, row := range rows {
			pdfLines = append(pdfLines, fmt.Sprintf("%s (%s) | SoV=%d%% | Imps=%d | Pacing=%.1f%% | Rev=$%.2f",
				row.CampaignName, row.AdvertiserID, row.SharePercent, row.Impressions, row.PacingPct, row.EstimatedRevenue))
		}
		_, _ = w.Write(renderDOOHSoVReportPDF(wsLabel, pdfLines, matchedPops))
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"total_impressions": totalImps,
		"total_played_ms":   totalMs,
		"estimated_revenue": float64(int(totalRevenue*100)) / 100.0,
		"effective_cpm":     effectiveCPM,
		"campaigns":         rows,
	})
}

func renderDOOHSoVReportPDF(title string, summaryLines []string, pops []protocol.ProofOfPlayRecord) []byte {
	esc := func(s string) string {
		s = strings.ReplaceAll(s, "\\", "\\\\")
		s = strings.ReplaceAll(s, "(", "\\(")
		s = strings.ReplaceAll(s, ")", "\\)")
		return s
	}
	var stream bytes.Buffer
	stream.WriteString("BT /F1 12 Tf 40 760 Td (" + esc(title) + ") Tj\n")
	stream.WriteString("/F1 9 Tf\n")
	for _, line := range summaryLines {
		stream.WriteString("0 -16 Td (" + esc(line) + ") Tj\n")
	}
	stream.WriteString("0 -12 Td (Recent Proof-of-Play Events: " + fmt.Sprintf("%d", len(pops)) + ") Tj ET\n")
	content := stream.String()

	var pdf bytes.Buffer
	offsets := make([]int, 0, 6)
	pdf.WriteString("%PDF-1.4\n")
	addObj := func(body string) {
		offsets = append(offsets, pdf.Len())
		pdf.WriteString(fmt.Sprintf("%d 0 obj\n%s\nendobj\n", len(offsets), body))
	}
	addObj("<< /Type /Catalog /Pages 2 0 R >>")
	addObj("<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	addObj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>")
	addObj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content))
	addObj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	xrefStart := pdf.Len()
	pdf.WriteString(fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1))
	for _, off := range offsets {
		pdf.WriteString(fmt.Sprintf("%010d 00000 n \n", off))
	}
	pdf.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xrefStart))
	return pdf.Bytes()
}

func (s *Server) handleListDOOHBackfill(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	items, err := s.repo.ListDOOHBackfillSources(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateDOOHBackfill(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.enforceEnterpriseFeature(r.Context(), claims.WorkspaceID, "dooh"); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	var b db.DOOHBackfillSource
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil || strings.TrimSpace(b.EndpointURL) == "" {
		writeError(w, http.StatusBadRequest, "endpoint_url required")
		return
	}
	b.ID = ""
	b.WorkspaceID = claims.WorkspaceID
	if strings.TrimSpace(b.Name) == "" {
		b.Name = b.EndpointURL
	}
	if err := s.repo.SaveDOOHBackfillSource(r.Context(), &b); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "DOOH_BACKFILL_CREATED",
		TargetType:  "dooh_backfill",
		TargetID:    b.ID,
		DetailsJSON: fmt.Sprintf(`{"name":%q,"protocol":%q,"min_cpm":%.2f}`, b.Name, b.Protocol, b.MinCPM),
	})
	writeJSON(w, http.StatusCreated, b)
}

func (s *Server) handleUpdateDOOHBackfill(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetDOOHBackfillSource(r.Context(), id)
	if err != nil || prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "backfill source not found")
		return
	}
	var b db.DOOHBackfillSource
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	b.ID = id
	b.WorkspaceID = claims.WorkspaceID
	if err := s.repo.SaveDOOHBackfillSource(r.Context(), &b); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "DOOH_BACKFILL_UPDATED",
		TargetType:  "dooh_backfill",
		TargetID:    b.ID,
		DetailsJSON: fmt.Sprintf(`{"name":%q,"protocol":%q,"min_cpm":%.2f}`, b.Name, b.Protocol, b.MinCPM),
	})
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) handleDeleteDOOHBackfill(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetDOOHBackfillSource(r.Context(), id)
	if err != nil || prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "backfill source not found")
		return
	}
	_ = s.repo.DeleteDOOHBackfillSource(r.Context(), id)
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "DOOH_BACKFILL_DELETED",
		TargetType:  "dooh_backfill",
		TargetID:    id,
		DetailsJSON: fmt.Sprintf(`{"name":%q}`, prev.Name),
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleFetchDOOHBackfill(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	src, err := s.repo.GetDOOHBackfillSource(r.Context(), id)
	if err != nil || src.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "backfill source not found")
		return
	}

	res, fErr := workers.FetchAndStoreDOOHBackfill(r.Context(), s.repo, s.cas, nil, *src, true)
	if fErr != nil {
		writeError(w, http.StatusBadGateway, fErr.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"creative": res.Creative,
		"bid":      res.Bid,
		"asset":    res.Asset,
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
	w.Header().Set("Cache-Control", "private, max-age=300")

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
