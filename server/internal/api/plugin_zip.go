package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/version"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func (s *Server) installPluginZipBytes(
	ctx context.Context,
	workspaceID string,
	actorID string,
	zipBytes []byte,
	official *plugin.RegistryEntry,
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
	if official != nil && (man.ID != official.ID || man.Version != official.Version) {
		return nil, http.StatusBadRequest, "signed registry does not match plugin manifest"
	}
	if err := man.Validate(); err != nil {
		return nil, http.StatusBadRequest, err.Error()
	}
	if err := plugin.CheckCoreCompatibility(man.MinCoreVersion, version.Normalized()); err != nil {
		return nil, http.StatusConflict, "core_version_too_old:" + strings.TrimSpace(man.MinCoreVersion)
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
		rt.RestrictCapabilities(nil)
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
		VerifiedOfficial: official != nil,
		Enabled:          enabled,
		ManifestJSON:     string(externalManifest(manifestRaw)),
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
	s.notifyPluginManifestChange(ctx, workspaceID, installed.ID)
	return installed, http.StatusCreated, ""
}

func (s *Server) handleUploadPluginZip(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	r.Body = http.MaxBytesReader(w, r.Body, 42<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart plugin zip upload")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing 'file' zip field")
		return
	}
	defer file.Close()

	zipBytes, err := io.ReadAll(io.LimitReader(file, (32<<20)+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed reading plugin zip")
		return
	}
	if len(zipBytes) > 32<<20 {
		writeError(w, http.StatusRequestEntityTooLarge, "plugin zip too large")
		return
	}
	if err := ValidateZipMagicBytes(header.Filename, zipBytes); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Offline imports may carry the release registry as a text field. A supplied
	// registry must validate against the server pin, never a key from the upload.
	var official *plugin.RegistryEntry
	registry, present, err := offlineRegistryField(r.MultipartForm)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if present {
		var envelope plugin.SignedRegistryEnvelope
		if json.Unmarshal([]byte(registry), &envelope) != nil {
			writeError(w, http.StatusBadRequest, "invalid offline registry")
			return
		}
		publisher, pinned, err := registryPublisherFor(s.resolvedPluginRegistryURL(), &envelope)
		if err != nil || !pinned || publisher.MLDSA65PubB64u == "" {
			writeError(w, http.StatusBadRequest, "invalid offline registry")
			return
		}
		doc, err := verifyPinnedRegistry(envelope, publisher)
		if err != nil || doc == nil {
			writeError(w, http.StatusBadRequest, "unverified offline registry")
			return
		}
		digest := sha256.Sum256(zipBytes)
		official = officialEntry(doc, hex.EncodeToString(digest[:]), "")
		if official == nil {
			writeError(w, http.StatusBadRequest, "archive absent from official registry")
			return
		}
	}
	installed, code, errMsg := s.installPluginZipBytes(r.Context(), claims.WorkspaceID, claims.UserID, zipBytes, official)
	if errMsg != "" {
		if code == http.StatusConflict && strings.HasPrefix(errMsg, "core_version_too_old:") {
			writeCoreVersionIncompatibleError(w, strings.TrimPrefix(errMsg, "core_version_too_old:"))
			return
		}
		writeError(w, code, errMsg)
		return
	}
	installed.ConfigJSON = redactPluginConfigJSON(installed.ConfigJSON)
	writeJSON(w, http.StatusCreated, installed)
}

func (s *Server) handleInstallRegistryPlugin(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		PluginID         string                         `json:"plugin_id"`
		DownloadURL      string                         `json:"download_url"`
		ZipSHA256        string                         `json:"zip_sha256"`
		VerifiedOfficial bool                           `json:"verified_official"`
		SignedRegistry   *plugin.SignedRegistryEnvelope `json:"signed_registry,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	dlURL := strings.TrimSpace(req.DownloadURL)
	if err := netguard.ValidateURL(dlURL, netguard.AllowPrivateURLs()); err != nil {
		writeError(w, http.StatusBadRequest, "invalid or blocked download_url: "+err.Error())
		return
	}

	httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, dlURL, nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	client := netguard.NewHTTPClient(30*time.Second, netguard.AllowPrivateURLs())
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
	sum := sha256.Sum256(zipBytes)
	actualSHA := hex.EncodeToString(sum[:])
	if expected := strings.ToLower(strings.TrimSpace(req.ZipSHA256)); expected != "" && actualSHA != expected {
		writeError(w, http.StatusUnprocessableEntity, "registry plugin zip sha256 mismatch")
		return
	}

	// Never trust client-claimed VerifiedOfficial flag; require an Ed25519 (or Hybrid PQC v2) verified official registry match.
	var official *plugin.RegistryEntry
	if req.SignedRegistry != nil {
		publisher, pinned, pinErr := registryPublisherFor(s.resolvedPluginRegistryURL(), req.SignedRegistry)
		if pinErr == nil && pinned {
			if doc, err := verifyPinnedRegistry(*req.SignedRegistry, publisher); err == nil && doc != nil {
				official = officialEntry(doc, actualSHA, req.PluginID)
			}
		}
	}
	installed, code, errMsg := s.installPluginZipBytes(r.Context(), claims.WorkspaceID, claims.UserID, zipBytes, official)
	if errMsg != "" {
		if code == http.StatusConflict && strings.HasPrefix(errMsg, "core_version_too_old:") {
			writeCoreVersionIncompatibleError(w, strings.TrimPrefix(errMsg, "core_version_too_old:"))
			return
		}
		writeError(w, code, errMsg)
		return
	}
	installed.ConfigJSON = redactPluginConfigJSON(installed.ConfigJSON)
	writeJSON(w, http.StatusCreated, installed)
}

func officialEntry(doc *plugin.RegistryDocument, digest, id string) *plugin.RegistryEntry {
	var match *plugin.RegistryEntry
	for i := range doc.Plugins {
		e := &doc.Plugins[i]
		if strings.EqualFold(e.ZipSHA256, digest) && (id == "" || e.ID == id) && e.VerifiedOfficial {
			if match != nil {
				return nil
			}
			match = e
		}
	}
	return match
}

func offlineRegistryField(form *multipart.Form) (string, bool, error) {
	if form == nil {
		return "", false, nil
	}
	if len(form.File["signed_registry"]) > 0 {
		return "", false, errors.New("signed_registry must not be a file")
	}
	vals, ok := form.Value["signed_registry"]
	if !ok || len(vals) == 0 {
		return "", false, nil
	}
	if len(vals) > 1 {
		return "", false, errors.New("duplicate signed_registry field")
	}
	val := vals[0]
	if val == "" {
		return "", false, errors.New("signed_registry must not be empty")
	}
	if len(val) > 8*1024*1024 {
		return "", false, errors.New("signed_registry exceeds 8 MiB")
	}
	return val, true, nil
}
