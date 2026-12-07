package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV231CapabilitiesRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/devices/compatibility-check", s.requirePermission(rbac.PermDevicesRead, s.handleCompatibilityCheck))
}

func (s *Server) handleCompatibilityCheck(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		TemplateID     string   `json:"template_id"`
		DeviceIDs      []string `json:"device_ids"`
		GroupID        string   `json:"group_id"`
		AudioProfileID string   `json:"audio_profile_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	targetDevices, err := s.resolveCompatibilityTargets(r.Context(), claims.WorkspaceID, req.DeviceIDs, req.GroupID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	baseInput, err := s.inspectTemplateCompatibilityInput(r.Context(), claims.WorkspaceID, strings.TrimSpace(req.TemplateID), strings.TrimSpace(req.AudioProfileID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	warnings := make([]protocol.CompatibilityWarning, 0)
	for _, dev := range targetDevices {
		devInput := baseInput
		if !devInput.HasHDMIAutoPower {
			if rawSched, err := s.repo.GetDevicePowerSchedule(r.Context(), dev.ID); err == nil && len(rawSched) > 0 {
				var ps protocol.PowerScheduleSpec
				if json.Unmarshal(rawSched, &ps) == nil && ps.Enabled {
					devInput.HasHDMIAutoPower = true
				}
			}
		}
		if !devInput.HasAudioLayer && strings.TrimSpace(dev.AudioProfileID) != "" {
			if hasAudio, hasICY := s.inspectAudioProfile(r.Context(), claims.WorkspaceID, dev.AudioProfileID); hasAudio {
				devInput.HasAudioLayer = true
				if hasICY {
					devInput.HasICYTimeshift = true
				}
			}
		}

		env := protocol.DefaultCapabilitiesForPlatform(dev.OSType)
		if dev.DeviceCapabilities != nil {
			env = *dev.DeviceCapabilities
		}
		devName := dev.Name
		if devName == "" {
			devName = dev.Hostname
		}
		if devName == "" {
			devName = dev.ID
		}
		wList := protocol.EvaluateTemplateCompatibility(dev.ID, devName, env, devInput)
		warnings = append(warnings, wList...)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"compatible":      len(warnings) == 0,
		"checked_devices": len(targetDevices),
		"warnings":        warnings,
	})
}

func (s *Server) resolveCompatibilityTargets(ctx context.Context, workspaceID string, deviceIDs []string, groupID string) ([]db.Device, error) {
	all, err := s.repo.ListDevices(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	wantIDs := make(map[string]struct{}, len(deviceIDs))
	for _, id := range deviceIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" {
			wantIDs[trimmed] = struct{}{}
		}
	}
	trimmedGroup := strings.TrimSpace(groupID)
	out := make([]db.Device, 0)
	for _, d := range all {
		if len(wantIDs) > 0 {
			if _, ok := wantIDs[d.ID]; !ok {
				continue
			}
		} else if trimmedGroup != "" && d.GroupID != trimmedGroup {
			continue
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *Server) inspectTemplateCompatibilityInput(ctx context.Context, workspaceID, templateID, audioProfileID string) (protocol.TemplateCompatibilityInput, error) {
	var out protocol.TemplateCompatibilityInput
	if audioProfileID != "" {
		hasAudio, hasICY := s.inspectAudioProfile(ctx, workspaceID, audioProfileID)
		out.HasAudioLayer = hasAudio
		out.HasICYTimeshift = hasICY
	}
	if templateID == "" {
		return out, nil
	}
	tpl, err := s.repo.GetTemplate(ctx, templateID)
	if err != nil {
		return out, err
	}
	if tpl.WorkspaceID != workspaceID {
		return out, db.ErrNotFound
	}

	assets, _ := s.repo.ListMediaAssets(ctx, workspaceID)
	assetByID := make(map[string]db.MediaAsset, len(assets))
	for _, a := range assets {
		assetByID[a.ID] = a
	}
	countedAssets := make(map[string]struct{})
	seenPlaylists := make(map[string]struct{})

	for _, zone := range tpl.Zones {
		if zone.Interactive || len(zone.AllowedActions) > 0 {
			out.RequiresTouch = true
		}
		if zone.AudioEnabled {
			out.HasAudioLayer = true
		}

		zoneHasVideo := false
		checkItem := func(it protocol.PlaylistItemSpec) {
			t := strings.ToLower(strings.TrimSpace(it.Type))
			u := strings.ToLower(strings.TrimSpace(it.URL))
			if t == "rtsp" || strings.HasPrefix(u, "rtsp://") || strings.HasPrefix(u, "rtsps://") {
				out.HasRTSP = true
			}
			if t == "video" || t == "hls" || strings.HasSuffix(u, ".mp4") || strings.HasSuffix(u, ".webm") || strings.HasSuffix(u, ".m3u8") {
				zoneHasVideo = true
			}
			if a, ok := assetByID[it.MediaID]; ok {
				if _, seen := countedAssets[a.ID]; !seen {
					countedAssets[a.ID] = struct{}{}
					out.TotalMediaBytes += a.SizeBytes
				}
				if strings.HasPrefix(strings.ToLower(a.MimeType), "video/") {
					zoneHasVideo = true
				}
			}
		}

		if zone.FixedItem != nil {
			checkItem(*zone.FixedItem)
		}
		if zone.PlaylistID != "" {
			if _, ok := seenPlaylists[zone.PlaylistID]; !ok {
				seenPlaylists[zone.PlaylistID] = struct{}{}
			}
			if pl, pErr := s.repo.GetPlaylist(ctx, zone.PlaylistID); pErr == nil && pl.WorkspaceID == workspaceID {
				for _, it := range pl.Items {
					checkItem(it)
				}
			}
		}
		if zoneHasVideo {
			out.VideoZoneCount++
		}
	}
	return out, nil
}

func (s *Server) inspectAudioProfile(ctx context.Context, workspaceID, audioProfileID string) (hasAudio bool, hasICY bool) {
	prof, err := s.repo.GetAudioProfile(ctx, workspaceID, audioProfileID)
	if err != nil || prof == nil || !prof.Enabled {
		return false, false
	}
	hasAudio = true
	raw := strings.ToLower(prof.ConfigJSON)
	if strings.Contains(raw, "icy_boundary_timeshift") || strings.Contains(raw, "icy_live") {
		hasICY = true
	}
	return hasAudio, hasICY
}
