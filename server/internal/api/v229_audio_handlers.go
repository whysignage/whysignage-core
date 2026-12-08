package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

const (
	defaultRadioGranellikPluginID  = "com.whysignage.radio-granellik"
	defaultRadioGranellikStreamURL = "https://stream.radiogranellik.it/live"
)

type audioChannelDiscovery struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Mode         string `json:"mode"`
	StreamURL    string `json:"stream_url,omitempty"`
	SmartFeedURL string `json:"smart_feed_url,omitempty"`
	Pro          bool   `json:"pro,omitempty"`
}

type discoveredAudioSource struct {
	PluginID    string                  `json:"plugin_id"`
	Name        string                  `json:"name"`
	Version     string                  `json:"version"`
	Enabled     bool                    `json:"enabled"`
	Category    string                  `json:"category"`
	Type        string                  `json:"type"` // "plugin_stream"
	DefaultMode string                  `json:"default_mode"`
	StreamURL   string                  `json:"stream_url,omitempty"`
	SmartFeed   string                  `json:"smart_feed_url,omitempty"`
	HasAPIToken bool                    `json:"has_api_token,omitempty"`
	Channels    []audioChannelDiscovery `json:"channels,omitempty"`
	Disclaimer  string                  `json:"disclaimer,omitempty"`
}

func (s *Server) registerV229AudioRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/audio-profiles", s.requirePermission(rbac.PermDevicesRead, s.handleListAudioProfiles))
	mux.HandleFunc("POST /api/v1/audio-profiles", s.requirePermission(rbac.PermDevicesWrite, s.handleCreateAudioProfile))
	mux.HandleFunc("PUT /api/v1/audio-profiles/{id}", s.requirePermission(rbac.PermDevicesWrite, s.handleUpdateAudioProfile))
	mux.HandleFunc("DELETE /api/v1/audio-profiles/{id}", s.requirePermission(rbac.PermDevicesWrite, s.handleDeleteAudioProfile))
	mux.HandleFunc("GET /api/v1/audio-sources", s.requirePermission(rbac.PermDevicesRead, s.handleListAudioSources))
}

func normalizeAudioLayerSpec(rawJSON string, enabled bool) protocol.AudioLayerSpec {
	var spec protocol.AudioLayerSpec
	var rawMap map[string]any
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed != "" {
		_ = json.Unmarshal([]byte(trimmed), &spec)
		_ = json.Unmarshal([]byte(trimmed), &rawMap)
	}
	spec.Enabled = enabled
	if _, hasVol := rawMap["master_volume"]; !hasVol {
		spec.MasterVolume = 75
	} else if spec.MasterVolume < 0 {
		spec.MasterVolume = 0
	} else if spec.MasterVolume > 100 {
		spec.MasterVolume = 100
	}
	if spec.TargetLUFS == 0 {
		spec.TargetLUFS = -16.0
	}
	if spec.VideoZoneDucking == nil {
		spec.VideoZoneDucking = &protocol.VideoZoneDuckingSpec{
			Enabled:          true,
			DuckLevelPercent: 15,
			FadeMs:           800,
		}
	} else {
		if spec.VideoZoneDucking.DuckLevelPercent <= 0 {
			spec.VideoZoneDucking.DuckLevelPercent = 15
		}
		if spec.VideoZoneDucking.FadeMs <= 0 {
			spec.VideoZoneDucking.FadeMs = 800
		}
	}
	if spec.OfflineFallback == nil {
		spec.OfflineFallback = &protocol.OfflineFallbackSpec{
			TriggerAfterOfflineSec: 8,
			RecoveryStableSec:      10,
			Shuffle:                true,
		}
	} else {
		if spec.OfflineFallback.TriggerAfterOfflineSec <= 0 {
			spec.OfflineFallback.TriggerAfterOfflineSec = 8
		}
		if spec.OfflineFallback.RecoveryStableSec <= 0 {
			spec.OfflineFallback.RecoveryStableSec = 10
		}
	}
	return spec
}

func (s *Server) handleListAudioProfiles(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	profiles, err := s.repo.ListAudioProfiles(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, profiles)
}

func (s *Server) handleCreateAudioProfile(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Name        string                  `json:"name"`
		Description string                  `json:"description"`
		Enabled     *bool                   `json:"enabled"`
		ConfigJSON  string                  `json:"config_json"`
		Config      *protocol.AudioLayerSpec `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name required")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	rawCfg := strings.TrimSpace(req.ConfigJSON)
	if req.Config != nil {
		b, err := json.Marshal(req.Config)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid audio config")
			return
		}
		rawCfg = string(b)
	}
	if rawCfg == "" {
		rawCfg = "{}"
	}
	norm := normalizeAudioLayerSpec(rawCfg, enabled)
	canonBytes, err := json.Marshal(norm)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid audio config")
		return
	}
	p := &db.AudioProfile{
		WorkspaceID: claims.WorkspaceID,
		Name:        name,
		Description: strings.TrimSpace(req.Description),
		Enabled:     enabled,
		ConfigJSON:  string(canonBytes),
	}
	if err := s.repo.CreateAudioProfile(r.Context(), p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "AUDIO_PROFILE_CREATED",
		TargetType:  "audio_profile",
		TargetID:    p.ID,
		DetailsJSON: marshalAuditDetails(map[string]any{"name": p.Name, "enabled": p.Enabled}),
	})
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleUpdateAudioProfile(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetAudioProfile(r.Context(), claims.WorkspaceID, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "audio profile not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		Name        *string                  `json:"name"`
		Description *string                  `json:"description"`
		Enabled     *bool                    `json:"enabled"`
		ConfigJSON  *string                  `json:"config_json"`
		Config      *protocol.AudioLayerSpec `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		existing.Description = strings.TrimSpace(*req.Description)
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	rawCfg := existing.ConfigJSON
	if req.Config != nil {
		b, err := json.Marshal(req.Config)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid audio config")
			return
		}
		rawCfg = string(b)
	} else if req.ConfigJSON != nil && strings.TrimSpace(*req.ConfigJSON) != "" {
		rawCfg = strings.TrimSpace(*req.ConfigJSON)
	}
	norm := normalizeAudioLayerSpec(rawCfg, existing.Enabled)
	canonBytes, err := json.Marshal(norm)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid audio config")
		return
	}
	existing.ConfigJSON = string(canonBytes)
	if err := s.repo.UpdateAudioProfile(r.Context(), existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if devIDs, dErr := s.repo.ListDeviceIDsForAudioProfile(r.Context(), claims.WorkspaceID, existing.ID); dErr == nil {
		for _, devID := range devIDs {
			s.hub.SendToDevice(devID, "manifest_update", map[string]any{
				"reason":           "audio_profile_updated",
				"audio_profile_id": existing.ID,
			})
		}
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "AUDIO_PROFILE_UPDATED",
		TargetType:  "audio_profile",
		TargetID:    existing.ID,
		DetailsJSON: marshalAuditDetails(map[string]any{"name": existing.Name, "enabled": existing.Enabled}),
	})
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteAudioProfile(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	affectedDevices, _ := s.repo.ListDeviceIDsForAudioProfile(r.Context(), claims.WorkspaceID, id)
	if err := s.repo.DeleteAudioProfile(r.Context(), claims.WorkspaceID, id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "audio profile not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, devID := range affectedDevices {
		s.hub.SendToDevice(devID, "manifest_update", map[string]any{
			"reason":           "audio_profile_deleted",
			"audio_profile_id": id,
		})
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "AUDIO_PROFILE_DELETED",
		TargetType:  "audio_profile",
		TargetID:    id,
		DetailsJSON: "{}",
	})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func parsePluginAudioDetails(pluginID, manifestJSON, configJSON string) (streamURL, smartFeedURL, apiToken, defaultMode, defaultChannel string, channels []audioChannelDiscovery, isAudio bool) {
	var man map[string]any
	if strings.TrimSpace(manifestJSON) != "" {
		_ = json.Unmarshal([]byte(manifestJSON), &man)
	}
	if cats, ok := man["categories"].([]any); ok {
		for _, c := range cats {
			if strings.EqualFold(strings.TrimSpace(toStringVal(c)), "audio") {
				isAudio = true
				break
			}
		}
	}
	if audioSrc, ok := man["audio_source"].(map[string]any); ok {
		isAudio = true
		if u := strings.TrimSpace(toStringVal(audioSrc["default_stream_url"])); u != "" {
			streamURL = u
		}
		if u := strings.TrimSpace(toStringVal(audioSrc["stream_url"])); u != "" && streamURL == "" {
			streamURL = u
		}
		if u := strings.TrimSpace(toStringVal(audioSrc["smart_feed_url"])); u != "" {
			smartFeedURL = u
		}
		if m := strings.TrimSpace(toStringVal(audioSrc["mode"])); m != "" {
			defaultMode = m
		}
		if ch := strings.TrimSpace(toStringVal(audioSrc["default_channel_id"])); ch != "" {
			defaultChannel = ch
		}
	}

	var cfg map[string]any
	if strings.TrimSpace(configJSON) != "" {
		_ = json.Unmarshal([]byte(configJSON), &cfg)
	}
	if u := strings.TrimSpace(toStringVal(cfg["stream_url"])); u != "" {
		streamURL = u
	}
	if u := strings.TrimSpace(toStringVal(cfg["stream_url_override"])); u != "" {
		streamURL = u
	}
	if u := strings.TrimSpace(toStringVal(cfg["smart_feed_url"])); u != "" {
		smartFeedURL = u
	}
	if tok := strings.TrimSpace(toStringVal(cfg["api_token"])); tok != "" {
		apiToken = tok
	} else if tok := strings.TrimSpace(toStringVal(cfg["license_key"])); tok != "" {
		apiToken = tok
	}
	if ch := strings.TrimSpace(toStringVal(cfg["channel_id"])); ch != "" {
		defaultChannel = ch
	}
	if m := strings.TrimSpace(toStringVal(cfg["mode"])); m != "" {
		defaultMode = m
	}

	if pluginID == defaultRadioGranellikPluginID || pluginID == "radio-granellik" {
		isAudio = true
		if streamURL == "" {
			streamURL = defaultRadioGranellikStreamURL
		}
		if defaultMode == "" {
			defaultMode = "icy_live"
		}
		if defaultChannel == "" {
			defaultChannel = "main-free"
		}
		channels = append(channels, audioChannelDiscovery{
			ID:        "main-free",
			Name:      "Radio Granellìk — Canale Negozi Free",
			Mode:      "icy_live",
			StreamURL: streamURL,
		})
		if apiToken != "" || smartFeedURL != "" {
			proChannels := []struct {
				id   string
				name string
			}{
				{id: "retail-pop", name: "Radio Granellìk Pro — Retail Pop"},
				{id: "chill-spa", name: "Radio Granellìk Pro — Chill & Spa"},
				{id: "lounge-bar", name: "Radio Granellìk Pro — Lounge Bar"},
				{id: "gym-energy", name: "Radio Granellìk Pro — Gym Energy"},
				{id: "restaurant-acoustic", name: "Radio Granellìk Pro — Restaurant Acoustic"},
			}
			for _, pc := range proChannels {
				channels = append(channels, audioChannelDiscovery{
					ID:           pc.id,
					Name:         pc.name,
					Mode:         "track_by_track",
					SmartFeedURL: smartFeedURL,
					Pro:          true,
				})
			}
		}
	}
	if len(channels) == 0 && isAudio {
		if defaultMode == "" {
			defaultMode = "icy_live"
		}
		if defaultChannel == "" {
			defaultChannel = "default"
		}
		channels = append(channels, audioChannelDiscovery{
			ID:           defaultChannel,
			Name:         pluginID,
			Mode:         defaultMode,
			StreamURL:    streamURL,
			SmartFeedURL: smartFeedURL,
		})
	}
	return streamURL, smartFeedURL, apiToken, defaultMode, defaultChannel, channels, isAudio
}

func toStringVal(v any) string {
	s, _ := v.(string)
	return s
}

func marshalAuditDetails(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func (s *Server) handleListAudioSources(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	installed, err := s.repo.ListInstalledPlugins(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	sources := make([]discoveredAudioSource, 0)
	for _, p := range installed {
		if !p.Enabled {
			continue
		}
		streamURL, smartFeedURL, apiToken, defaultMode, _, channels, isAudio := parsePluginAudioDetails(p.ID, p.ManifestJSON, p.ConfigJSON)
		if !isAudio {
			continue
		}
		src := discoveredAudioSource{
			PluginID:    p.ID,
			Name:        p.Name,
			Version:     p.Version,
			Enabled:     true,
			Category:    "audio",
			Type:        "plugin_stream",
			DefaultMode: defaultMode,
			StreamURL:   streamURL,
			SmartFeed:   smartFeedURL,
			HasAPIToken: apiToken != "",
			Channels:    channels,
		}
		if p.ID == defaultRadioGranellikPluginID {
			src.Disclaimer = "WhySignage è esclusivamente il software di riproduzione. Radio Granellìk rilascia una licenza che certifica che tutti i brani trasmessi sono royalty free (privi di diritti d'autore) e non si occupa di enti nazionali di gestione collettiva: ogni esercente deve verificare nella propria nazione se sia comunque dovuto qualcosa all'ente nazionale per poter trasmettere musica nel proprio negozio, anche se libera da royalties."
		}
		sources = append(sources, src)
	}
	// Surface official free Radio Granellìk catalog hint if not installed yet so callers know plugin ID.
	var catalogAvailable []map[string]any
	for _, c := range pluginstore.OfficialCatalog() {
		for _, cat := range c.Manifest.Categories {
			if strings.EqualFold(cat, "audio") {
				catalogAvailable = append(catalogAvailable, map[string]any{
					"id":      c.ID,
					"name":    c.Name,
					"version": c.Version,
				})
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sources":           sources,
		"catalog_available": catalogAvailable,
	})
}

func (s *Server) resolveAudioPluginConfig(ctx context.Context, workspaceID, pluginID string) (streamURL, smartFeedURL, apiToken, defaultMode string) {
	candidates := []string{strings.TrimSpace(pluginID)}
	if pluginID == "radio-granellik" {
		candidates = append(candidates, defaultRadioGranellikPluginID)
	}
	for _, cid := range candidates {
		if cid == "" {
			continue
		}
		if p, err := s.repo.GetInstalledPlugin(ctx, workspaceID, cid); err == nil && p != nil && p.Enabled {
			su, sf, tok, dm, _, _, _ := parsePluginAudioDetails(p.ID, p.ManifestJSON, p.ConfigJSON)
			return su, sf, tok, dm
		}
	}
	if pluginID == "radio-granellik" || pluginID == defaultRadioGranellikPluginID {
		return defaultRadioGranellikStreamURL, "", "", "icy_live"
	}
	return "", "", "", "icy_live"
}

func (s *Server) buildAudioLayerForDevice(ctx context.Context, workspaceID string, dev *db.Device, assetMap map[string]protocol.AssetSpec) *protocol.AudioLayerSpec {
	if dev == nil {
		return nil
	}
	profileID := strings.TrimSpace(dev.AudioProfileID)
	if profileID == "" && strings.TrimSpace(dev.GroupID) != "" {
		if grp, err := s.repo.GetGroup(ctx, dev.GroupID); err == nil && grp != nil {
			profileID = strings.TrimSpace(grp.AudioProfileID)
		}
	}
	if profileID == "" {
		return nil
	}
	profile, err := s.repo.GetAudioProfile(ctx, workspaceID, profileID)
	if err != nil || profile == nil {
		return nil
	}
	spec := normalizeAudioLayerSpec(profile.ConfigJSON, profile.Enabled)

	hydrateAudioAsset := func(assetID string) (sha256Hex, downloadURL string, durMs int64, lufs *float64) {
		aid := strings.TrimSpace(assetID)
		if aid == "" {
			return "", "", 0, nil
		}
		asset, err := s.repo.GetMediaAsset(ctx, aid)
		if err != nil || asset == nil || asset.WorkspaceID != workspaceID || asset.ArchivedAt != "" {
			return "", "", 0, nil
		}
		dlPath := "/api/v1/device/blobs/" + asset.SHA256Hash
		if assetMap != nil {
			if _, exists := assetMap[asset.ID]; !exists {
				assetMap[asset.ID] = protocol.AssetSpec{
					ID:           asset.ID,
					Filename:     asset.Filename,
					MimeType:     asset.MimeType,
					SizeBytes:    asset.SizeBytes,
					DurationMs:   asset.DurationMs,
					SHA256Hash:   asset.SHA256Hash,
					DownloadPath: dlPath,
					Tags:         asset.Tags,
					HasAudio:     true,
					ValidFrom:    asset.ValidFrom,
					ExpiresAt:    asset.ExpiresAt,
				}
			}
		}
		return asset.SHA256Hash, dlPath, asset.DurationMs, asset.LoudnessLUFS
	}

	for i := range spec.DaypartingSchedules {
		src := &spec.DaypartingSchedules[i].Source
		if src.Type == "plugin_stream" || src.PluginID != "" {
			pStream, pSmart, pTok, pMode := s.resolveAudioPluginConfig(ctx, workspaceID, src.PluginID)
			if src.StreamURL == "" && pStream != "" {
				src.StreamURL = pStream
			}
			if src.SmartFeedURL == "" && pSmart != "" {
				src.SmartFeedURL = pSmart
			}
			if src.APIToken == "" && pTok != "" {
				src.APIToken = pTok
			}
			if src.Mode == "" {
				src.Mode = pMode
			}
		}
	}

	for i := range spec.JingleRules {
		r := &spec.JingleRules[i]
		if sha, dlPath, dur, lufs := hydrateAudioAsset(r.AssetID); sha != "" {
			r.SHA256 = sha
			if strings.TrimSpace(r.URL) == "" {
				r.URL = dlPath
			}
			if r.DurationMs <= 0 && dur > 0 {
				r.DurationMs = dur
			}
			if r.LoudnessLUFS == nil && lufs != nil {
				r.LoudnessLUFS = lufs
			}
		}
	}

	if spec.OfflineFallback != nil {
		for i := range spec.OfflineFallback.Tracks {
			tr := &spec.OfflineFallback.Tracks[i]
			if sha, dlPath, dur, lufs := hydrateAudioAsset(tr.AssetID); sha != "" {
				tr.SHA256 = sha
				if strings.TrimSpace(tr.URL) == "" {
					tr.URL = dlPath
				}
				if tr.DurationMs <= 0 && dur > 0 {
					tr.DurationMs = dur
				}
				if tr.LoudnessLUFS == nil && lufs != nil {
					tr.LoudnessLUFS = lufs
				}
			}
		}
	}

	return &spec
}
