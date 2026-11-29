package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func (s *Server) installPluginZipBytes(
	ctx context.Context,
	workspaceID string,
	actorID string,
	zipBytes []byte,
	verifiedOfficial bool,
) (*db.InstalledPlugin, int, string) {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return nil, http.StatusBadRequest, "invalid zip archive"
	}

	const maxZipEntries = 500
	const maxTotalUnpackedBytes = 64 << 20
	if len(zr.File) > maxZipEntries {
		return nil, http.StatusBadRequest, "plugin zip exceeds maximum entry count"
	}
	var totalRead int64
	files := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		if strings.Contains(f.Name, "..") {
			return nil, http.StatusBadRequest, "path traversal forbidden in plugin zip"
		}
		clean := path.Clean(strings.TrimLeft(f.Name, "/"))
		if strings.HasPrefix(clean, "..") || strings.Contains(clean, "../") || f.FileInfo().IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(clean))
		switch ext {
		case ".exe", ".dll", ".bat", ".cmd", ".ps1", ".sh", ".php", ".py", ".rb", ".pl", ".so", ".dylib":
			return nil, http.StatusBadRequest, "disallowed executable file in plugin zip: " + clean
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(rc, (8<<20)+1))
		_ = rc.Close()
		if err != nil || int64(len(raw)) > (8<<20) {
			return nil, http.StatusBadRequest, "plugin zip entry exceeds 8 MiB limit: " + clean
		}
		totalRead += int64(len(raw))
		if totalRead > maxTotalUnpackedBytes {
			return nil, http.StatusBadRequest, "plugin zip uncompressed payload exceeds 64 MiB limit"
		}
		files[clean] = raw
	}

	manifestRaw, ok := files["plugin.json"]
	if !ok {
		return nil, http.StatusBadRequest, "plugin.json missing at zip root"
	}
	var man plugin.Manifest
	if err := json.Unmarshal(manifestRaw, &man); err != nil {
		return nil, http.StatusBadRequest, "invalid plugin.json: " + err.Error()
	}
	if err := man.Validate(); err != nil {
		return nil, http.StatusBadRequest, err.Error()
	}

	wasmEntry := ""
	wasmSHA := ""
	if man.Layers.BackendWASM != nil {
		ep := path.Clean(strings.TrimLeft(man.Layers.BackendWASM.Entrypoint, "/"))
		wasmEntry = ep
		wasmBytes, hasWASM := files[ep]
		if !hasWASM {
			return nil, http.StatusBadRequest, "missing wasm entrypoint in zip: " + ep
		}
		sum := sha256.Sum256(wasmBytes)
		actualSHA := hex.EncodeToString(sum[:])
		if man.Layers.BackendWASM.SHA256 != "" && actualSHA != strings.ToLower(man.Layers.BackendWASM.SHA256) {
			return nil, http.StatusBadRequest, "wasm sha256 mismatch with plugin.json"
		}
		rt := plugin.NewRuntime()
		if _, err := rt.LoadAndInit(ctx, man.ID, wasmBytes, man.Layers.BackendWASM.MemoryLimitMB); err != nil {
			return nil, http.StatusBadRequest, "wasm sandbox validation failed: " + err.Error()
		}
		meta, err := s.cas.Put(ctx, bytes.NewReader(wasmBytes))
		if err != nil {
			return nil, http.StatusInternalServerError, err.Error()
		}
		wasmSHA = meta.SHA256
	}

	_ = s.repo.DeletePluginAssets(ctx, workspaceID, man.ID)
	for relPath, content := range files {
		if relPath == "plugin.json" || (wasmEntry != "" && relPath == wasmEntry) {
			continue
		}
		meta, err := s.cas.Put(ctx, bytes.NewReader(content))
		if err != nil {
			continue
		}
		mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(relPath)))
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		_ = s.repo.UpsertPluginAsset(ctx, &db.PluginAsset{
			WorkspaceID: workspaceID,
			PluginID:    man.ID,
			AssetPath:   relPath,
			SHA256:      meta.SHA256,
			MimeType:    mimeType,
		})
	}

	configJSON := "{}"
	enabled := true
	action := "PLUGIN_INSTALLED"
	detailsJSON := ""
	if prev, err := s.repo.GetInstalledPlugin(ctx, workspaceID, man.ID); err == nil && prev != nil {
		if strings.TrimSpace(prev.ConfigJSON) != "" {
			configJSON = prev.ConfigJSON
		}
		enabled = prev.Enabled
		action = "PLUGIN_UPDATED"
		det, _ := json.Marshal(map[string]string{
			"previous_version": prev.Version,
			"version":          man.Version,
		})
		detailsJSON = string(det)
	}

	installed := &db.InstalledPlugin{
		ID:               man.ID,
		WorkspaceID:      workspaceID,
		Name:             man.Name,
		Version:          man.Version,
		Author:           man.Author,
		License:          man.License,
		VerifiedOfficial: verifiedOfficial,
		Enabled:          enabled,
		ManifestJSON:     string(manifestRaw),
		ConfigJSON:       configJSON,
		WASMSHA256:       wasmSHA,
	}
	if err := s.repo.UpsertInstalledPlugin(ctx, installed); err != nil {
		return nil, http.StatusInternalServerError, err.Error()
	}
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: workspaceID,
		ActorID:     actorID,
		Action:      action,
		TargetType:  "plugin",
		TargetID:    installed.ID,
		DetailsJSON: detailsJSON,
	})
	return installed, http.StatusCreated, ""
}

func (s *Server) handleUploadPluginZip(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart plugin zip upload")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing 'file' zip field")
		return
	}
	defer file.Close()

	zipBytes, err := io.ReadAll(io.LimitReader(file, 32<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed reading plugin zip")
		return
	}
	installed, code, errMsg := s.installPluginZipBytes(r.Context(), claims.WorkspaceID, claims.UserID, zipBytes, false)
	if errMsg != "" {
		writeError(w, code, errMsg)
		return
	}
	writeJSON(w, http.StatusCreated, installed)
}

func (s *Server) handleInstallRegistryPlugin(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		DownloadURL      string `json:"download_url"`
		ZipSHA256        string `json:"zip_sha256"`
		VerifiedOfficial bool   `json:"verified_official"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	dlURL := strings.TrimSpace(req.DownloadURL)
	if !strings.HasPrefix(dlURL, "http://") && !strings.HasPrefix(dlURL, "https://") {
		writeError(w, http.StatusBadRequest, "valid http(s) download_url is required")
		return
	}

	httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, dlURL, nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed downloading registry plugin zip: "+err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeError(w, http.StatusBadGateway, "registry download returned non-200 status")
		return
	}
	zipBytes, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed reading registry plugin zip")
		return
	}
	if expected := strings.ToLower(strings.TrimSpace(req.ZipSHA256)); expected != "" {
		sum := sha256.Sum256(zipBytes)
		actual := hex.EncodeToString(sum[:])
		if actual != expected {
			writeError(w, http.StatusUnprocessableEntity, "registry plugin zip sha256 mismatch")
			return
		}
	}

	installed, code, errMsg := s.installPluginZipBytes(r.Context(), claims.WorkspaceID, claims.UserID, zipBytes, req.VerifiedOfficial)
	if errMsg != "" {
		writeError(w, code, errMsg)
		return
	}
	writeJSON(w, http.StatusCreated, installed)
}
