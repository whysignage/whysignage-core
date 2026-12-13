package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/version"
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
	verifiedOfficial := false
	if req.SignedRegistry != nil {
		trustedPubB64 := strings.TrimSpace(os.Getenv("WHYSIGNAGE_OFFICIAL_REGISTRY_PUBKEY_B64"))
		trustedMLPkb64 := strings.TrimSpace(os.Getenv("WHYSIGNAGE_OFFICIAL_REGISTRY_MLDSA65_PUBKEY_B64U"))
		if trustedPubB64 != "" {
			if pubBytes, decErr := wscrypto.DecodeBase64(trustedPubB64); decErr == nil && len(pubBytes) == ed25519.PublicKeySize {
				var regDoc *plugin.RegistryDocument
				var vErr error
				if req.SignedRegistry.EnvelopeV2 != nil && trustedMLPkb64 != "" {
					bundle := pqc.PublicBundle{
						KeyID:          req.SignedRegistry.EnvelopeV2.KeyID,
						Ed25519PubB64u: pqc.EncodeBase64URL(pubBytes),
						MLDSA65PubB64u: trustedMLPkb64,
					}
					regDoc, vErr = plugin.VerifySignedRegistryHybrid(*req.SignedRegistry, bundle, pqc.VerifyOptions{
						MinCryptoProfile: pqc.ProfileHybridV2,
						SkipReplayCheck:  true,
					})
				} else if !db.RequirePQCHybridEnabled() {
					regDoc, vErr = plugin.VerifySignedRegistry(*req.SignedRegistry, ed25519.PublicKey(pubBytes))
				}
				if vErr == nil && regDoc != nil {
					for _, entry := range regDoc.Plugins {
						if strings.EqualFold(entry.ZipSHA256, actualSHA) &&
							(req.PluginID == "" || entry.ID == req.PluginID) &&
							entry.VerifiedOfficial {
							verifiedOfficial = true
							break
						}
					}
				}
			}
		}
	}

	installed, code, errMsg := s.installPluginZipBytes(r.Context(), claims.WorkspaceID, claims.UserID, zipBytes, verifiedOfficial)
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
