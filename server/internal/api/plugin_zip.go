package api

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"

	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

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
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid zip archive")
		return
	}

	files := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		clean := path.Clean(strings.TrimLeft(f.Name, "/"))
		if strings.HasPrefix(clean, "..") || strings.Contains(clean, "../") || f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(rc, 8<<20))
		_ = rc.Close()
		if err == nil {
			files[clean] = raw
		}
	}

	manifestRaw, ok := files["plugin.json"]
	if !ok {
		writeError(w, http.StatusBadRequest, "plugin.json missing at zip root")
		return
	}
	var man plugin.Manifest
	if err := json.Unmarshal(manifestRaw, &man); err != nil {
		writeError(w, http.StatusBadRequest, "invalid plugin.json: "+err.Error())
		return
	}
	if err := man.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	wasmEntry := ""
	wasmSHA := ""
	if man.Layers.BackendWASM != nil {
		ep := path.Clean(strings.TrimLeft(man.Layers.BackendWASM.Entrypoint, "/"))
		wasmEntry = ep
		wasmBytes, hasWASM := files[ep]
		if !hasWASM {
			writeError(w, http.StatusBadRequest, "missing wasm entrypoint in zip: "+ep)
			return
		}
		sum := sha256.Sum256(wasmBytes)
		actualSHA := hex.EncodeToString(sum[:])
		if man.Layers.BackendWASM.SHA256 != "" && actualSHA != strings.ToLower(man.Layers.BackendWASM.SHA256) {
			writeError(w, http.StatusBadRequest, "wasm sha256 mismatch with plugin.json")
			return
		}
		rt := plugin.NewRuntime()
		if _, err := rt.LoadAndInit(r.Context(), man.ID, wasmBytes, man.Layers.BackendWASM.MemoryLimitMB); err != nil {
			writeError(w, http.StatusBadRequest, "wasm sandbox validation failed: "+err.Error())
			return
		}
		meta, err := s.cas.Put(r.Context(), bytes.NewReader(wasmBytes))
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		wasmSHA = meta.SHA256
	}

	_ = s.repo.DeletePluginAssets(r.Context(), claims.WorkspaceID, man.ID)
	for relPath, content := range files {
		if relPath == "plugin.json" || (wasmEntry != "" && relPath == wasmEntry) {
			continue
		}
		meta, err := s.cas.Put(r.Context(), bytes.NewReader(content))
		if err != nil {
			continue
		}
		mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(relPath)))
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		_ = s.repo.UpsertPluginAsset(r.Context(), &db.PluginAsset{
			WorkspaceID: claims.WorkspaceID,
			PluginID:    man.ID,
			AssetPath:   relPath,
			SHA256:      meta.SHA256,
			MimeType:    mimeType,
		})
	}

	installed := &db.InstalledPlugin{
		ID:               man.ID,
		WorkspaceID:      claims.WorkspaceID,
		Name:             man.Name,
		Version:          man.Version,
		Author:           man.Author,
		License:          man.License,
		VerifiedOfficial: false,
		Enabled:          true,
		ManifestJSON:     string(manifestRaw),
		ConfigJSON:       "{}",
		WASMSHA256:       wasmSHA,
	}
	if err := s.repo.UpsertInstalledPlugin(r.Context(), installed); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, installed)
}
