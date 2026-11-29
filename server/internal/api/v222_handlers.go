package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/tagexpr"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV222Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/tags/preview", s.requirePermission(rbac.PermTemplatesRead, s.handlePreviewTagExpr))
	mux.HandleFunc("GET /api/v1/devices/{id}/outputs", s.requirePermission(rbac.PermDevicesRead, s.handleListDeviceOutputs))
	mux.HandleFunc("POST /api/v1/devices/{id}/outputs", s.requirePermission(rbac.PermDevicesWrite, s.handleUpsertDeviceOutput))
	mux.HandleFunc("PUT /api/v1/devices/{id}/outputs/{outputId}", s.requirePermission(rbac.PermDevicesWrite, s.handleUpsertDeviceOutput))
	mux.HandleFunc("DELETE /api/v1/devices/{id}/outputs/{outputId}", s.requirePermission(rbac.PermDevicesWrite, s.handleDeleteDeviceOutput))
}

func validateLifecycleWindow(validFrom, expiresAt string) (string, string, error) {
	normFrom := ""
	normExp := ""
	var vfTime, expTime time.Time
	var hasVF, hasExp bool

	if strings.TrimSpace(validFrom) != "" {
		t, ok := protocol.ParseAssetTimestampUTC(validFrom)
		if !ok {
			return "", "", errors.New("invalid valid_from timestamp (expected RFC3339 or YYYY-MM-DD)")
		}
		vfTime = t
		hasVF = true
		normFrom = t.Format(time.RFC3339)
	}
	if strings.TrimSpace(expiresAt) != "" {
		t, ok := protocol.ParseAssetTimestampUTC(expiresAt)
		if !ok {
			return "", "", errors.New("invalid expires_at timestamp (expected RFC3339 or YYYY-MM-DD)")
		}
		expTime = t
		hasExp = true
		normExp = t.Format(time.RFC3339)
	}
	if hasVF && hasExp && !expTime.After(vfTime) {
		return "", "", errors.New("expires_at must be strictly after valid_from")
	}
	return normFrom, normExp, nil
}

func resolveSmartPlaylistItems(ctx context.Context, repo *db.Repository, workspaceID string, p *db.Playlist) ([]protocol.PlaylistItemSpec, error) {
	rule := strings.TrimSpace(p.SmartRule)
	if rule == "" {
		return p.Items, nil
	}
	expr, err := tagexpr.Parse(rule)
	if err != nil {
		return nil, fmt.Errorf("invalid smart_rule: %w", err)
	}
	assets, err := repo.ListMediaAssets(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	nowUTC := time.Now().UTC()
	matched := make([]db.MediaAsset, 0, len(assets))
	for _, a := range assets {
		if a.ArchivedAt != "" {
			continue
		}
		if st := strings.ToLower(strings.TrimSpace(a.ApprovalStatus)); st != "" && st != "approved" {
			continue
		}
		if !protocol.IsAssetValidAt(nowUTC, protocol.AssetSpec{ValidFrom: a.ValidFrom, ExpiresAt: a.ExpiresAt}) {
			continue
		}
		if expr.Eval(a.Tags) {
			matched = append(matched, a)
		}
	}

	sortMode := strings.ToLower(strings.TrimSpace(p.SmartSort))
	sort.SliceStable(matched, func(i, j int) bool {
		switch sortMode {
		case "oldest":
			if matched[i].CreatedAt != matched[j].CreatedAt {
				return matched[i].CreatedAt < matched[j].CreatedAt
			}
		case "name":
			ai := strings.ToLower(matched[i].Filename)
			aj := strings.ToLower(matched[j].Filename)
			if ai != aj {
				return ai < aj
			}
		default: // newest
			if matched[i].CreatedAt != matched[j].CreatedAt {
				return matched[i].CreatedAt > matched[j].CreatedAt
			}
		}
		return matched[i].ID < matched[j].ID
	})

	items := make([]protocol.PlaylistItemSpec, 0, len(matched))
	for idx, a := range matched {
		itemType := "image"
		lowMime := strings.ToLower(a.MimeType)
		switch {
		case strings.HasPrefix(lowMime, "video/"):
			itemType = "video"
		case strings.HasPrefix(lowMime, "audio/"):
			itemType = "audio"
		case lowMime == "application/pdf" || isOfficeMime(lowMime):
			itemType = "pdf"
		case lowMime == "application/vnd.whysignage.html5+zip" || lowMime == "text/html":
			itemType = "web"
		}
		durMs := a.DurationMs
		if durMs <= 0 && itemType != "video" && itemType != "audio" {
			durMs = 10000
		}
		items = append(items, protocol.PlaylistItemSpec{
			ID:                  "smart-" + a.ID,
			Type:                itemType,
			MediaID:             a.ID,
			DurationMs:          durMs,
			Order:               idx,
			Transition:          p.DefaultTransition,
			TransitionDirection: p.DefaultTransitionDirection,
		})
	}
	return items, nil
}

func (s *Server) notifySmartPlaylistDevices(ctx context.Context, workspaceID string) {
	playlists, err := s.repo.ListPlaylists(ctx, workspaceID)
	if err != nil {
		return
	}
	smartPLs := make(map[string]struct{})
	for _, p := range playlists {
		if strings.TrimSpace(p.SmartRule) != "" {
			smartPLs[p.ID] = struct{}{}
		}
	}
	if len(smartPLs) == 0 {
		return
	}
	templates, err := s.repo.ListTemplates(ctx, workspaceID)
	if err != nil {
		return
	}
	tplUsingSmart := make(map[string]struct{})
	for _, t := range templates {
		for _, z := range t.Zones {
			if _, ok := smartPLs[z.PlaylistID]; ok {
				tplUsingSmart[t.ID] = struct{}{}
				break
			}
		}
	}
	if len(tplUsingSmart) == 0 {
		return
	}
	devs, err := s.repo.ListDevices(ctx, workspaceID)
	if err != nil {
		return
	}
	for _, d := range devs {
		if d.PairingStatus != "approved" {
			continue
		}
		notify := false
		if _, ok := tplUsingSmart[d.TemplateID]; ok {
			notify = true
		} else if outs, oErr := s.repo.ListDisplayOutputs(ctx, d.ID); oErr == nil {
			for _, o := range outs {
				if o.Enabled {
					if _, ok := tplUsingSmart[o.TemplateID]; ok {
						notify = true
						break
					}
				}
			}
		}
		if notify {
			s.hub.SendToDevice(d.ID, "manifest_update", map[string]string{"reason": "smart_playlist_refresh"})
		}
	}
}

func (s *Server) handlePreviewTagExpr(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Expr      string `json:"expr"`
		Entity    string `json:"entity"`
		SmartSort string `json:"smart_sort"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := tagexpr.Validate(req.Expr); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"valid": false,
			"error": err.Error(),
		})
		return
	}

	entity := strings.ToLower(strings.TrimSpace(req.Entity))
	if entity == "" {
		entity = "devices"
	}

	if entity == "media" {
		if strings.TrimSpace(req.Expr) == "" {
			assets, err := s.repo.ListMediaAssets(r.Context(), claims.WorkspaceID)
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			ids := make([]string, 0, len(assets))
			for _, a := range assets {
				ids = append(ids, a.ID)
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"valid":         true,
				"entity":        "media",
				"matched_count": len(assets),
				"matched_ids":   ids,
				"media":         assets,
			})
			return
		}
		items, err := resolveSmartPlaylistItems(r.Context(), s.repo, claims.WorkspaceID, &db.Playlist{
			SmartRule: req.Expr,
			SmartSort: req.SmartSort,
		})
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "error": err.Error()})
			return
		}
		ids := make([]string, 0, len(items))
		for _, it := range items {
			ids = append(ids, it.MediaID)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"valid":         true,
			"entity":        "media",
			"matched_count": len(items),
			"matched_ids":   ids,
			"items":         items,
		})
		return
	}

	devs, err := s.repo.ListDevices(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	allowedGroups := s.resolveUserAllowedGroups(r.Context(), r, claims)
	matched := make([]db.Device, 0)
	ids := make([]string, 0)
	for _, d := range devs {
		if !canAccessDeviceGroup(allowedGroups, d.GroupID) {
			continue
		}
		ok, err := tagexpr.Matches(req.Expr, d.Tags)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "error": err.Error()})
			return
		}
		if ok {
			matched = append(matched, d)
			ids = append(ids, d.ID)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"valid":         true,
		"entity":        "devices",
		"matched_count": len(matched),
		"matched_ids":   ids,
		"devices":       matched,
	})
}

func (s *Server) handleListDeviceOutputs(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	devID := r.PathValue("id")
	dev, err := s.repo.GetDevice(r.Context(), devID)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if dev.WorkspaceID != claims.WorkspaceID || !canAccessDeviceGroup(s.resolveUserAllowedGroups(r.Context(), r, claims), dev.GroupID) {
		writeError(w, http.StatusForbidden, "forbidden workspace or device group")
		return
	}
	outs, err := s.repo.ListDisplayOutputs(r.Context(), devID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, outs)
}

func (s *Server) handleUpsertDeviceOutput(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	devID := r.PathValue("id")
	outputID := strings.TrimSpace(r.PathValue("outputId"))

	dev, err := s.repo.GetDevice(r.Context(), devID)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if dev.WorkspaceID != claims.WorkspaceID || !canAccessDeviceGroup(s.resolveUserAllowedGroups(r.Context(), r, claims), dev.GroupID) {
		writeError(w, http.StatusForbidden, "forbidden workspace or device group")
		return
	}

	var req struct {
		OutputPort  string                    `json:"output_port"`
		Name        string                    `json:"name"`
		TemplateID  string                    `json:"template_id"`
		PlaylistID  string                    `json:"playlist_id"`
		Resolution  string                    `json:"resolution"`
		Orientation string                    `json:"orientation"`
		XOffset     int                       `json:"x_offset"`
		YOffset     int                       `json:"y_offset"`
		Mode        string                    `json:"mode"`
		BezelConfig *protocol.BezelConfigSpec `json:"bezel_config"`
		Enabled     *bool                     `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	port := strings.TrimSpace(req.OutputPort)
	if port == "" && outputID != "" {
		if existing, gErr := s.repo.GetDisplayOutput(r.Context(), outputID); gErr == nil && existing.DeviceID == devID {
			port = existing.OutputPort
		}
	}
	if port == "" {
		writeError(w, http.StatusBadRequest, "output_port required")
		return
	}

	tplID := strings.TrimSpace(req.TemplateID)
	if tplID != "" {
		tpl, tErr := s.repo.GetTemplate(r.Context(), tplID)
		if tErr != nil || tpl.WorkspaceID != claims.WorkspaceID {
			writeError(w, http.StatusBadRequest, "invalid template_id")
			return
		}
	}
	plID := strings.TrimSpace(req.PlaylistID)
	if plID != "" {
		pl, pErr := s.repo.GetPlaylist(r.Context(), plID)
		if pErr != nil || pl.WorkspaceID != claims.WorkspaceID {
			writeError(w, http.StatusBadRequest, "invalid playlist_id")
			return
		}
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	orientation := strings.ToLower(strings.TrimSpace(req.Orientation))
	if orientation == "" {
		orientation = "landscape"
	}
	if orientation != "landscape" && orientation != "portrait" && orientation != "landscape_inverted" && orientation != "portrait_inverted" {
		writeError(w, http.StatusBadRequest, "invalid orientation")
		return
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "independent"
	}
	if mode != "independent" && mode != "extended_videowall" {
		writeError(w, http.StatusBadRequest, "invalid mode (expected independent or extended_videowall)")
		return
	}

	out := &db.DisplayOutput{
		ID:          outputID,
		WorkspaceID: claims.WorkspaceID,
		DeviceID:    devID,
		OutputPort:  port,
		Name:        strings.TrimSpace(req.Name),
		TemplateID:  tplID,
		PlaylistID:  plID,
		Resolution:  strings.TrimSpace(req.Resolution),
		Orientation: orientation,
		XOffset:     req.XOffset,
		YOffset:     req.YOffset,
		Mode:        mode,
		BezelConfig: req.BezelConfig,
		Enabled:     enabled,
	}
	if err := s.repo.SaveDisplayOutput(r.Context(), out); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "DISPLAY_OUTPUT_SAVED",
		TargetType:  "device",
		TargetID:    devID,
		DetailsJSON: fmt.Sprintf(`{"output_id":%q,"output_port":%q,"template_id":%q}`, out.ID, out.OutputPort, out.TemplateID),
	})
	s.hub.SendToDevice(devID, "manifest_update", map[string]string{
		"reason":      "display_outputs_updated",
		"output_port": out.OutputPort,
	})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "device_outputs_updated", map[string]any{
		"device_id": devID,
		"output":    out,
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDeleteDeviceOutput(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	devID := r.PathValue("id")
	outputID := r.PathValue("outputId")
	dev, err := s.repo.GetDevice(r.Context(), devID)
	if err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if dev.WorkspaceID != claims.WorkspaceID || !canAccessDeviceGroup(s.resolveUserAllowedGroups(r.Context(), r, claims), dev.GroupID) {
		writeError(w, http.StatusForbidden, "forbidden workspace or device group")
		return
	}
	if err := s.repo.DeleteDisplayOutput(r.Context(), devID, outputID); err != nil {
		writeError(w, http.StatusNotFound, "display output not found")
		return
	}
	s.hub.SendToDevice(devID, "manifest_update", map[string]string{"reason": "display_outputs_updated"})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "device_outputs_updated", map[string]any{"device_id": devID})
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func validateSmartPlaylistConfig(p *db.Playlist) error {
	p.SmartRule = strings.TrimSpace(p.SmartRule)
	p.SmartSort = strings.ToLower(strings.TrimSpace(p.SmartSort))
	if err := tagexpr.Validate(p.SmartRule); err != nil {
		return fmt.Errorf("invalid smart_rule: %w", err)
	}
	switch p.SmartSort {
	case "", "newest", "oldest", "name":
		return nil
	default:
		return errors.New("invalid smart_sort (expected newest, oldest, or name)")
	}
}

func (s *Server) notifyOverrideDevicesFiltered(ctx context.Context, workspaceID string, targetDeviceIDs []string, targetTagExpr, overrideID string) {
	devs, err := s.repo.ListDevices(ctx, workspaceID)
	if err != nil {
		return
	}
	targetSet := make(map[string]struct{}, len(targetDeviceIDs))
	for _, id := range targetDeviceIDs {
		targetSet[id] = struct{}{}
	}
	trimmedExpr := strings.TrimSpace(targetTagExpr)
	for _, d := range devs {
		if d.PairingStatus != "approved" {
			continue
		}
		if len(targetSet) > 0 {
			if _, ok := targetSet[d.ID]; !ok {
				continue
			}
		}
		if trimmedExpr != "" {
			ok, mErr := tagexpr.Matches(trimmedExpr, d.Tags)
			if mErr != nil || !ok {
				continue
			}
		}
		s.hub.SendToDevice(d.ID, "manifest_update", map[string]string{"override_id": overrideID})
	}
}
