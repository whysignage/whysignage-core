package api

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/integrations"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
	"github.com/whysignage/whysignage-core/server/internal/triggers"
)

func (s *Server) registerV216Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/api-keys", s.requirePermission(rbac.PermWorkspaceManage, s.handleListScopedAPIKeys))
	mux.HandleFunc("POST /api/v1/api-keys", s.requirePermission(rbac.PermWorkspaceManage, s.handleCreateScopedAPIKey))
	mux.HandleFunc("DELETE /api/v1/api-keys/{id}", s.requirePermission(rbac.PermWorkspaceManage, s.handleDeleteScopedAPIKey))
	mux.HandleFunc("POST /api/v1/triggers/webhook", s.handleScopedAPIWebhookTrigger)
}

func randomHexToken(byteLen int) (string, error) {
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func sha256HexString(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (s *Server) handleListScopedAPIKeys(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListScopedAPIKeys(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []db.ScopedAPIKey{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateScopedAPIKey(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Name             string   `json:"name"`
		AllowedDeviceIDs []string `json:"allowed_device_ids"`
		AllowedZoneIDs   []string `json:"allowed_zone_ids"`
		ExpiresAt        string   `json:"expires_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	req.ExpiresAt = strings.TrimSpace(req.ExpiresAt)
	if req.ExpiresAt != "" {
		if _, err := time.Parse(time.RFC3339, req.ExpiresAt); err != nil {
			writeError(w, http.StatusBadRequest, "expires_at must be RFC3339 timestamp")
			return
		}
	}

	rawSecretPart, err := randomHexToken(24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate key entropy")
		return
	}
	hmacSecret, err := randomHexToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate hmac secret")
		return
	}
	plaintextKey := "ws_trig_" + rawSecretPart
	keyPrefix := plaintextKey[:16]

	rec := &db.ScopedAPIKey{
		WorkspaceID:      claims.WorkspaceID,
		Name:             req.Name,
		KeyPrefix:        keyPrefix,
		KeyHash:          sha256HexString(plaintextKey),
		HMACSecret:       hmacSecret,
		AllowedDeviceIDs: compactTrimmedList(req.AllowedDeviceIDs),
		AllowedZoneIDs:   compactTrimmedList(req.AllowedZoneIDs),
		ExpiresAt:        req.ExpiresAt,
	}
	if err := s.repo.CreateScopedAPIKey(r.Context(), rec); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "SCOPED_API_KEY_CREATED",
		TargetType:  "api_key",
		TargetID:    rec.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"name":%q,"key_prefix":%q}`, rec.Name, rec.KeyPrefix),
	})
	writeJSON(w, http.StatusCreated, map[string]any{
		"api_key":       rec,
		"plaintext_key": plaintextKey,
		"hmac_secret":   hmacSecret,
	})
}

func compactTrimmedList(in []string) []string {
	out := make([]string, 0, len(in))
	for _, item := range in {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" && !slices.Contains(out, trimmed) {
			out = append(out, trimmed)
		}
	}
	return out
}

func (s *Server) handleDeleteScopedAPIKey(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	rec, err := s.repo.GetScopedAPIKey(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "api key not found")
		return
	}
	if rec.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteScopedAPIKey(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "SCOPED_API_KEY_DELETED",
		TargetType:  "api_key",
		TargetID:    id,
		Severity:    "warning",
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleScopedAPIWebhookTrigger(w http.ResponseWriter, r *http.Request) {
	rawKey := strings.TrimSpace(r.Header.Get("X-WhySignage-API-Key"))
	if rawKey == "" {
		writeError(w, http.StatusUnauthorized, "missing X-WhySignage-API-Key header")
		return
	}
	keyRec, err := s.repo.GetScopedAPIKeyByHash(r.Context(), sha256HexString(rawKey))
	if err != nil || keyRec.Revoked {
		writeError(w, http.StatusUnauthorized, "invalid or revoked api key")
		return
	}
	if strings.TrimSpace(keyRec.ExpiresAt) != "" {
		exp, parseErr := time.Parse(time.RFC3339, strings.TrimSpace(keyRec.ExpiresAt))
		if parseErr != nil || time.Now().UTC().After(exp) {
			writeError(w, http.StatusUnauthorized, "api key expired")
			return
		}
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read webhook body")
		return
	}

	ts := r.Header.Get("X-WhySignage-Timestamp")
	nonce := r.Header.Get("X-WhySignage-Nonce")
	sig := r.Header.Get("X-WhySignage-Signature")
	if err := triggers.VerifySignedWebhook(keyRec.HMACSecret, ts, nonce, sig, body, time.Now().UTC(), 5*time.Minute); err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	ok, err := s.repo.ConsumeReplayNonce(r.Context(), "apikey:"+keyRec.ID+":"+strings.TrimSpace(nonce), 10*time.Minute)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusConflict, "replay nonce already consumed")
		return
	}

	var req struct {
		ZoneID          string   `json:"zone_id"`
		TargetDeviceIDs []string `json:"target_device_ids"`
		MediaID         string   `json:"media_id"`
		MediaType       string   `json:"media_type"`
		URL             string   `json:"url"`
		TemplateID      string   `json:"template_id"`
		Name            string   `json:"name"`
		DurationSeconds int      `json:"duration_seconds"`
		Priority        int      `json:"priority"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	req.ZoneID = strings.TrimSpace(req.ZoneID)
	req.TargetDeviceIDs = compactTrimmedList(req.TargetDeviceIDs)

	if len(keyRec.AllowedZoneIDs) > 0 {
		if req.ZoneID == "" || !slices.Contains(keyRec.AllowedZoneIDs, req.ZoneID) {
			writeError(w, http.StatusForbidden, "zone_id outside API key scope")
			return
		}
	}

	targetDeviceIDs := req.TargetDeviceIDs
	if len(keyRec.AllowedDeviceIDs) > 0 {
		if len(targetDeviceIDs) == 0 {
			targetDeviceIDs = append([]string{}, keyRec.AllowedDeviceIDs...)
		} else {
			for _, devID := range targetDeviceIDs {
				if !slices.Contains(keyRec.AllowedDeviceIDs, devID) {
					writeError(w, http.StatusForbidden, "target_device_ids outside API key scope")
					return
				}
			}
		}
	}

	if strings.TrimSpace(req.MediaID) == "" && strings.TrimSpace(req.URL) == "" && strings.TrimSpace(req.TemplateID) == "" {
		writeError(w, http.StatusBadRequest, "one of media_id, url, or template_id is required")
		return
	}

	durSec := req.DurationSeconds
	if durSec <= 0 {
		durSec = 300
	}
	priority := req.Priority
	if priority < protocol.PriorityTrigger {
		priority = protocol.PriorityTrigger
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "API Trigger: " + keyRec.Name
	}

	now := time.Now().UTC()
	ov := &db.ZoneOverride{
		WorkspaceID:     keyRec.WorkspaceID,
		Name:            name,
		ZoneID:          req.ZoneID,
		TemplateID:      strings.TrimSpace(req.TemplateID),
		TargetDeviceIDs: targetDeviceIDs,
		MediaID:         strings.TrimSpace(req.MediaID),
		MediaType:       strings.TrimSpace(req.MediaType),
		URL:             strings.TrimSpace(req.URL),
		StartTimeUTC:    now.Format(time.RFC3339),
		EndTimeUTC:      now.Add(time.Duration(durSec) * time.Second).Format(time.RFC3339),
		Priority:        priority,
		Enabled:         true,
	}
	if err := s.repo.SaveZoneOverride(r.Context(), ov); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	_ = s.repo.TouchScopedAPIKeyLastUsed(r.Context(), keyRec.ID)
	s.notifyOverrideDevices(r.Context(), keyRec.WorkspaceID, ov.TargetDeviceIDs, ov.ID)
	s.hub.BroadcastWorkspace(keyRec.WorkspaceID, "override_updated", ov)
	s.hub.BroadcastWorkspace(keyRec.WorkspaceID, "trigger_fired", map[string]any{
		"api_key_id":  keyRec.ID,
		"name":        ov.Name,
		"source":      "scoped_api_key",
		"override_id": ov.ID,
	})
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: keyRec.WorkspaceID,
		ActorID:     keyRec.ID,
		Action:      "SCOPED_API_TRIGGER_FIRED",
		TargetType:  "zone_override",
		TargetID:    ov.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"api_key_id":%q,"zone_id":%q}`, keyRec.ID, ov.ZoneID),
	})

	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":            "triggered",
		"override_id":       ov.ID,
		"priority":          ov.Priority,
		"expires_at":        ov.EndTimeUTC,
		"zone_id":           ov.ZoneID,
		"target_device_ids": ov.TargetDeviceIDs,
	})
}

func (s *Server) handleWayfinderPWAManifest(w http.ResponseWriter, r *http.Request) {
	buildingID := r.PathValue("building_id")
	b, err := s.repo.GetWayfinderBuilding(r.Context(), buildingID)
	if err != nil {
		writeError(w, http.StatusNotFound, "building not found")
		return
	}

	w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	startURL := "/wayfinder/pwa/" + b.ID
	manifest := map[string]any{
		"name":             b.Name + " — Wayfinder",
		"short_name":       "Wayfinder",
		"start_url":        startURL,
		"scope":            "/wayfinder/pwa/",
		"display":          "standalone",
		"background_color": "#0f172a",
		"theme_color":      "#0ea5e9",
		"icons": []map[string]any{
			{
				"src":     "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 64 64'%3E%3Crect width='64' height='64' rx='14' fill='%230ea5e9'/%3E%3Cpath d='M32 14L46 48L32 40L18 48Z' fill='white'/%3E%3C/svg%3E",
				"sizes":   "64x64",
				"type":    "image/svg+xml",
				"purpose": "any",
			},
		},
	}
	_ = json.NewEncoder(w).Encode(manifest)
}

func (s *Server) handleWayfinderPWASW(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Service-Worker-Allowed", "/wayfinder/pwa/")
	w.Header().Set("Cache-Control", "no-cache")
	const swJS = `const CACHE_NAME = 'whysignage-wayfinder-v1';

self.addEventListener('install', (event) => {
  event.waitUntil(self.skipWaiting());
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys().then((keys) =>
      Promise.all(
        keys.filter((k) => k !== CACHE_NAME).map((k) => caches.delete(k))
      )
    ).then(() => self.clients.claim())
  );
});

self.addEventListener('fetch', (event) => {
  if (event.request.method !== 'GET') return;
  const url = new URL(event.request.url);
  if (!url.pathname.startsWith('/wayfinder/pwa/')) return;
  event.respondWith(
    fetch(event.request)
      .then((res) => {
        if (res && res.ok) {
          const copy = res.clone();
          caches.open(CACHE_NAME).then((cache) => cache.put(event.request, copy));
        }
        return res;
      })
      .catch(() => caches.match(event.request))
  );
});
`
	_, _ = w.Write([]byte(swJS))
}

func (s *Server) handleSyncNextcloudMedia(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	rec, err := s.repo.GetIntegration(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "integration not found")
		return
	}
	if rec.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if !strings.EqualFold(strings.TrimSpace(rec.Kind), "nextcloud") {
		writeError(w, http.StatusBadRequest, "integration kind must be nextcloud")
		return
	}

	if err := s.checkWorkspaceQuota(r.Context(), claims.WorkspaceID, "", 0); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}

	username, _ := rec.Config["username"].(string)
	password, _ := rec.Config["password"].(string)

	remoteFiles, err := integrations.ListNextcloudWebDAV(r.Context(), nil, rec.BaseURL, username, password)
	if err != nil {
		_ = s.repo.UpdateIntegrationSyncStatus(r.Context(), rec.ID, "error", err.Error())
		writeError(w, http.StatusBadGateway, "webdav list failed: "+err.Error())
		return
	}

	existingAssets, err := s.repo.ListMediaAssets(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	existingByHash := make(map[string]struct{}, len(existingAssets))
	for _, a := range existingAssets {
		if a.SHA256Hash != "" {
			existingByHash[a.SHA256Hash] = struct{}{}
		}
	}

	usedBytes, _ := s.repo.GetWorkspaceStorageBytes(r.Context(), claims.WorkspaceID)
	importedIDs := make([]string, 0)
	skippedCount := 0
	var downloadErrors []string

	for _, rf := range remoteFiles {
		trimmedHref := strings.TrimSpace(rf.Href)
		if trimmedHref == "" || strings.HasSuffix(trimmedHref, "/") {
			continue
		}
		candidateName := path.Base(trimmedHref)
		if !integrations.IsSupportedSignageMedia(candidateName, rf.ContentType) {
			continue
		}

		dlName, dlMime, data, dlErr := integrations.DownloadWebDAVFile(r.Context(), nil, rec.BaseURL, trimmedHref, username, password, 256*1024*1024)
		if dlErr != nil {
			downloadErrors = append(downloadErrors, candidateName+": "+dlErr.Error())
			continue
		}
		if len(data) == 0 {
			continue
		}

		canonicalMime, magicErr := ValidateMediaBytes(dlName, data)
		if magicErr != nil {
			downloadErrors = append(downloadErrors, candidateName+": "+magicErr.Error())
			continue
		}
		dlMime = canonicalMime

		sum := sha256.Sum256(data)
		sumHex := hex.EncodeToString(sum[:])
		if _, exists := existingByHash[sumHex]; exists {
			skippedCount++
			continue
		}

		if err := s.checkWorkspaceQuota(r.Context(), claims.WorkspaceID, "max_file_bytes", int64(len(data))); err != nil {
			writeError(w, http.StatusPaymentRequired, err.Error())
			return
		}
		if err := s.checkWorkspaceQuota(r.Context(), claims.WorkspaceID, "storage_bytes", usedBytes+int64(len(data))); err != nil {
			writeError(w, http.StatusPaymentRequired, err.Error())
			return
		}

		blobMeta, putErr := s.cas.Put(r.Context(), bytes.NewReader(data))
		if putErr != nil {
			writeError(w, http.StatusInternalServerError, putErr.Error())
			return
		}
		var durationMs int64
		var hasAudio bool
		if strings.HasPrefix(dlMime, "image/") || dlMime == "application/pdf" {
			durationMs = 10000
		} else if strings.HasPrefix(dlMime, "video/") || strings.HasPrefix(dlMime, "audio/") {
			if probedDur, probedAudio, ok := probeMediaCAS(r.Context(), s.cas, blobMeta.SHA256, dlMime); ok {
				if probedDur > 0 {
					durationMs = probedDur
				}
				hasAudio = probedAudio
			}
		}

		asset := &db.MediaAsset{
			WorkspaceID: claims.WorkspaceID,
			Filename:    dlName,
			MimeType:    dlMime,
			SizeBytes:   blobMeta.SizeBytes,
			DurationMs:  durationMs,
			SHA256Hash:  blobMeta.SHA256,
			Tags:        []string{"nextcloud", rec.Name},
			HasAudio:    hasAudio,
		}
		if err := s.repo.CreateMediaAsset(r.Context(), asset); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_ = s.repo.ClearPurgedMediaHash(r.Context(), claims.WorkspaceID, blobMeta.SHA256)
		existingByHash[blobMeta.SHA256] = struct{}{}
		usedBytes += blobMeta.SizeBytes
		importedIDs = append(importedIDs, asset.ID)
	}

	syncStatus := "ok"
	lastErr := ""
	if len(downloadErrors) > 0 && len(importedIDs) == 0 && skippedCount == 0 {
		syncStatus = "partial_error"
		lastErr = strings.Join(downloadErrors, "; ")
	}
	_ = s.repo.UpdateIntegrationSyncStatus(r.Context(), rec.ID, syncStatus, lastErr)
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "INTEGRATION_MEDIA_SYNCED",
		TargetType:  "integration",
		TargetID:    rec.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"imported_count":%d,"skipped_count":%d}`, len(importedIDs), skippedCount),
	})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "media_updated", map[string]any{
		"source":         "nextcloud",
		"integration_id": rec.ID,
		"imported_count": len(importedIDs),
		"skipped_count":  skippedCount,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"integration_id":     rec.ID,
		"imported_count":     len(importedIDs),
		"skipped_count":      skippedCount,
		"imported_asset_ids": importedIDs,
		"errors":             downloadErrors,
	})
}
