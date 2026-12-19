package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV14Routes(mux *http.ServeMux) {
	// Template-switching Dayparting schedules
	mux.HandleFunc("GET /api/v1/template-schedules", s.requirePermission(rbac.PermTemplatesRead, s.handleListTemplateSchedules))
	mux.HandleFunc("POST /api/v1/template-schedules", s.requirePermission(rbac.PermTemplatesWrite, s.handleCreateTemplateSchedule))
	mux.HandleFunc("PUT /api/v1/template-schedules/{id}", s.requirePermission(rbac.PermTemplatesWrite, s.handleUpdateTemplateSchedule))
	mux.HandleFunc("DELETE /api/v1/template-schedules/{id}", s.requirePermission(rbac.PermTemplatesWrite, s.handleDeleteTemplateSchedule))

	// Offline HTML5 .ZIP package upload & sandboxed asset serving
	mux.HandleFunc("POST /api/v1/media/html5-zip", s.requirePermission(rbac.PermMediaWrite, s.handleUploadHTML5Zip))
	mux.HandleFunc("GET /api/v1/media/html5/{id}/{path...}", s.handleGetHTML5Asset)
	mux.HandleFunc("GET /api/v1/device/html5/{id}/{path...}", s.handleDeviceHTML5Asset)
}

func (s *Server) handleListTemplateSchedules(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	items, err := s.repo.ListTemplateSchedules(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []db.TemplateSchedule{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateTemplateSchedule(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req db.TemplateSchedule
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.TemplateID) == "" {
		writeError(w, http.StatusBadRequest, "name and template_id are required")
		return
	}
	req.ID = ""
	req.WorkspaceID = claims.WorkspaceID
	req.Enabled = true
	req.TimeMode = protocol.NormalizeTimeMode(req.TimeMode)
	if !s.workspaceTemplateAllowed(r.Context(), claims.WorkspaceID, req.TemplateID) {
		writeError(w, http.StatusBadRequest, "invalid workspace content reference")
		return
	}
	if err := s.repo.SaveTemplateSchedule(r.Context(), &req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyOverrideDevices(r.Context(), claims.WorkspaceID, req.TargetDeviceIDs, req.ID)
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "template_schedule_updated", req)
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handleUpdateTemplateSchedule(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetTemplateSchedule(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "template schedule not found")
		return
	}
	if prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req db.TemplateSchedule
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.TemplateID) == "" {
		writeError(w, http.StatusBadRequest, "name and template_id are required")
		return
	}
	req.ID = id
	req.WorkspaceID = claims.WorkspaceID
	req.CreatedAt = prev.CreatedAt
	req.TimeMode = protocol.NormalizeTimeMode(req.TimeMode)
	if !s.workspaceTemplateAllowed(r.Context(), claims.WorkspaceID, req.TemplateID) {
		writeError(w, http.StatusBadRequest, "invalid workspace content reference")
		return
	}
	if err := s.repo.SaveTemplateSchedule(r.Context(), &req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Notify union of previous & new targets in case target_device_ids changed
	notifyTargets := append([]string(nil), prev.TargetDeviceIDs...)
	if len(prev.TargetDeviceIDs) == 0 || len(req.TargetDeviceIDs) == 0 {
		notifyTargets = nil
	} else {
		notifyTargets = append(notifyTargets, req.TargetDeviceIDs...)
	}
	s.notifyOverrideDevices(r.Context(), claims.WorkspaceID, notifyTargets, req.ID)
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "template_schedule_updated", req)
	writeJSON(w, http.StatusOK, req)
}

func (s *Server) handleDeleteTemplateSchedule(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetTemplateSchedule(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "template schedule not found")
		return
	}
	if prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteTemplateSchedule(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyOverrideDevices(r.Context(), claims.WorkspaceID, prev.TargetDeviceIDs, id)
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "template_schedule_updated", map[string]string{"deleted_id": id})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleUploadHTML5Zip(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart html5 zip upload")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing 'file' zip field")
		return
	}
	defer file.Close()

	zipBytes, err := io.ReadAll(io.LimitReader(file, 64<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed reading html5 zip")
		return
	}
	usedBytes, _ := s.repo.GetWorkspaceStorageBytes(r.Context(), claims.WorkspaceID)
	zipSize := int64(len(zipBytes))
	if header.Size > zipSize {
		zipSize = header.Size
	}
	if err := s.checkWorkspaceQuota(r.Context(), claims.WorkspaceID, "max_file_bytes", zipSize); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	if err := s.checkWorkspaceQuota(r.Context(), claims.WorkspaceID, "storage_bytes", usedBytes+int64(len(zipBytes))); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	if err := ValidateZipMagicBytes(header.Filename, zipBytes); err != nil {
		writeError(w, http.StatusUnsupportedMediaType, err.Error())
		return
	}

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid zip archive")
		return
	}

	const maxZipEntries = 500
	const maxTotalUnpackedBytes = 64 << 20
	if len(zr.File) > maxZipEntries {
		writeError(w, http.StatusBadRequest, "html5 zip exceeds maximum entry count")
		return
	}
	var totalUnpacked int64
	unpacked := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		if strings.Contains(f.Name, "..") {
			writeError(w, http.StatusBadRequest, "path traversal forbidden in html5 zip")
			return
		}
		clean := strings.TrimPrefix(path.Clean("/"+strings.TrimLeft(f.Name, "/")), "/")
		if clean == "" || f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(rc, (16<<20)+1))
		_ = rc.Close()
		if err != nil || int64(len(raw)) > (16<<20) {
			writeError(w, http.StatusBadRequest, "html5 zip entry exceeds 16 MiB limit: "+clean)
			return
		}
		totalUnpacked += int64(len(raw))
		if totalUnpacked > maxTotalUnpackedBytes {
			writeError(w, http.StatusBadRequest, "html5 zip uncompressed payload exceeds 64 MiB limit")
			return
		}
		unpacked[clean] = raw
	}
	if _, hasIndex := unpacked["index.html"]; !hasIndex {
		writeError(w, http.StatusBadRequest, "index.html missing at html5 zip root")
		return
	}

	zipMeta, err := s.cas.Put(r.Context(), bytes.NewReader(zipBytes))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	asset := &db.MediaAsset{
		WorkspaceID: claims.WorkspaceID,
		Filename:    header.Filename,
		MimeType:    "application/vnd.whysignage.html5+zip",
		SizeBytes:   zipMeta.SizeBytes,
		DurationMs:  30000,
		SHA256Hash:  zipMeta.SHA256,
	}
	if err := s.repo.CreateMediaAsset(r.Context(), asset); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	for relPath, content := range unpacked {
		meta, err := s.cas.Put(r.Context(), bytes.NewReader(content))
		if err != nil {
			continue
		}
		mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(relPath)))
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		_ = s.repo.UpsertHTML5BundleAsset(r.Context(), &db.HTML5BundleAsset{
			WorkspaceID: claims.WorkspaceID,
			MediaID:     asset.ID,
			AssetPath:   relPath,
			SHA256:      meta.SHA256,
			MimeType:    mimeType,
		})
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"asset":                 asset,
		"entrypoint_url":        "/api/v1/media/html5/" + asset.ID + "/index.html",
		"device_entrypoint_url": "/api/v1/device/html5/" + asset.ID + "/index.html",
		"files_count":           len(unpacked),
	})
}

func (s *Server) serveHTML5BundleAsset(w http.ResponseWriter, r *http.Request, workspaceID, mediaID, relPath string, sandboxFrame bool) {
	cleanPath := strings.TrimPrefix(path.Clean("/"+relPath), "/")
	if cleanPath == "" || strings.HasPrefix(cleanPath, "..") {
		writeError(w, http.StatusBadRequest, "invalid html5 asset path")
		return
	}
	entry, err := s.repo.GetHTML5BundleAsset(r.Context(), workspaceID, mediaID, cleanPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "html5 asset not found")
		return
	}
	rc, _, err := s.cas.Open(r.Context(), entry.SHA256)
	if err != nil {
		writeError(w, http.StatusNotFound, "html5 blob missing")
		return
	}
	defer rc.Close()

	if sandboxFrame {
		w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'self' 'unsafe-inline' data:; frame-ancestors 'self'")
	}
	if entry.MimeType != "" {
		w.Header().Set("Content-Type", entry.MimeType)
	}
	if sandboxFrame {
		w.Header().Set("Cache-Control", "private, no-store")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=300")
	}
	http.ServeContent(w, r, path.Base(cleanPath), time.Time{}, rc)
}

func (s *Server) handleGetHTML5Asset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	wsID, ok := s.authenticateUserSubresource(w, r, "html5", id, "/api/v1/media/html5/"+id+"/")
	if !ok {
		return
	}
	s.serveHTML5BundleAsset(w, r, wsID, id, r.PathValue("path"), true)
}

func (s *Server) handleDeviceHTML5Asset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	wsID, ok := s.authenticateDeviceSubresource(w, r, "devhtml5", id, "/api/v1/device/html5/"+id+"/")
	if !ok {
		return
	}
	s.serveHTML5BundleAsset(w, r, wsID, id, r.PathValue("path"), false)
}
