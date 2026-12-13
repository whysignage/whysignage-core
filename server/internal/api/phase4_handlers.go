package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/databound"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/videowall"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

var forbiddenPIIKeys = []string{
	"face_image",
	"raw_audio",
	"person_name",
	"biometric_template",
	"email",
	"phone",
}

func (s *Server) registerPhase4Routes(mux *http.ServeMux) {
	// GDPR-Safe Edge AI & Hardware Sensors
	mux.HandleFunc("POST /api/v1/device/edge-ai/events", s.requireDevice(false, s.handleIngestEdgeAIEvents))
	mux.HandleFunc("GET /api/v1/analytics/edge-ai", s.requirePermission(rbac.PermAnalyticsRead, s.handleEdgeAISummary))

	// Data-Bound Dynamic Widgets (JSON REST, CSV, RSS, Manual Offline)
	mux.HandleFunc("GET /api/v1/databound/sources", s.requirePermission(rbac.PermPlaylistsRead, s.handleListDataBoundSources))
	mux.HandleFunc("POST /api/v1/databound/sources", s.requirePermission(rbac.PermPlaylistsWrite, s.handleCreateDataBoundSource))
	mux.HandleFunc("PUT /api/v1/databound/sources/{id}/rows", s.requirePermission(rbac.PermPlaylistsWrite, s.handleUpdateDataBoundRows))
	mux.HandleFunc("POST /api/v1/databound/sources/{id}/sync", s.requirePermission(rbac.PermPlaylistsWrite, s.handleSyncDataBoundSource))
	mux.HandleFunc("GET /api/v1/databound/sources/{id}/data", s.requirePermission(rbac.PermPlaylistsRead, s.handleGetDataBoundData))
	mux.HandleFunc("DELETE /api/v1/databound/sources/{id}", s.requirePermission(rbac.PermPlaylistsWrite, s.handleDeleteDataBoundSource))

	// Videowall & Bezel Compensation
	mux.HandleFunc("GET /api/v1/videowalls", s.requirePermission(rbac.PermTemplatesRead, s.handleListVideowalls))
	mux.HandleFunc("POST /api/v1/videowalls", s.requirePermission(rbac.PermTemplatesWrite, s.handleCreateVideowall))
	mux.HandleFunc("PUT /api/v1/videowalls/{id}", s.requirePermission(rbac.PermTemplatesWrite, s.handleUpdateVideowall))
	mux.HandleFunc("GET /api/v1/videowalls/{id}/tiles", s.requirePermission(rbac.PermTemplatesRead, s.handleGetVideowallTiles))
	mux.HandleFunc("DELETE /api/v1/videowalls/{id}", s.requirePermission(rbac.PermTemplatesWrite, s.handleDeleteVideowall))
}

func redactSecretConfigMap(cfg map[string]any) map[string]any {
	if cfg == nil {
		return nil
	}
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		low := strings.ToLower(strings.TrimSpace(k))
		if low == "password" || low == "api_key" || low == "client_secret" || low == "secret" || low == "bind_password" || low == "token" || strings.HasSuffix(low, "_secret") || strings.HasSuffix(low, "_password") {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				out[k] = "***REDACTED***"
				continue
			}
		}
		out[k] = v
	}
	return out
}

func findForbiddenPIIField(val any) string {
	switch x := val.(type) {
	case map[string]any:
		for k, v := range x {
			low := strings.ToLower(strings.TrimSpace(k))
			for _, forbidden := range forbiddenPIIKeys {
				if low == forbidden {
					return k
				}
			}
			if nested := findForbiddenPIIField(v); nested != "" {
				return nested
			}
		}
	case []any:
		for _, item := range x {
			if nested := findForbiddenPIIField(item); nested != "" {
				return nested
			}
		}
	}
	return ""
}

func (s *Server) handleIngestEdgeAIEvents(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed reading payload")
		return
	}
	var anyPayload any
	if err := json.Unmarshal(raw, &anyPayload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid edge ai json")
		return
	}
	if badKey := findForbiddenPIIField(anyPayload); badKey != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "GDPR_PII_REJECTED",
			"field": badKey,
		})
		return
	}

	var events []db.EdgeAIEvent
	_ = json.Unmarshal(raw, &events)
	if len(events) == 0 {
		if _, isMap := anyPayload.(map[string]any); isMap {
			var singleEv db.EdgeAIEvent
			if json.Unmarshal(raw, &singleEv) == nil {
				events = []db.EdgeAIEvent{singleEv}
			}
		}
	}
	for i := range events {
		events[i].DeviceID = dev.ID
		if events[i].ZoneID == "" {
			events[i].ZoneID = "main"
		}
		if events[i].SensorKind == "" {
			events[i].SensorKind = "vision_anonymous"
		}
	}
	if err := s.repo.InsertEdgeAIEvents(r.Context(), dev.WorkspaceID, events); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.evaluateEdgeAITriggers(r.Context(), dev, events)
	for _, ev := range events {
		s.dispatchWASMPluginEvent(r.Context(), dev.WorkspaceID, "ai_telemetry", map[string]any{
			"device_id":   dev.ID,
			"zone_id":     ev.ZoneID,
			"sensor_kind": ev.SensorKind,
			"occupancy":   ev.OccupancyCount,
			"dwell_ms":    ev.DwellMsAvg,
			"intent":      ev.Intent,
			"ambient_lux": ev.AmbientLux,
		})
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ingested": len(events)})
}

func (s *Server) evaluateEdgeAITriggers(ctx context.Context, dev *db.Device, events []db.EdgeAIEvent) {
	rules, err := s.repo.ListTriggerRules(ctx, dev.WorkspaceID)
	if err != nil || len(rules) == 0 {
		return
	}
	now := time.Now().UTC()
	for _, ev := range events {
		for _, rule := range rules {
			if !rule.Enabled {
				continue
			}
			srcLow := strings.ToLower(strings.TrimSpace(rule.SourceType))
			if srcLow != "edge_ai" && srcLow != "ai" && srcLow != "sensor" {
				continue
			}
			if !s.triggerMatchesDevice(rule, dev) {
				continue
			}
			if cond := strings.TrimSpace(rule.ConditionExpr); cond != "" {
				intentLower := strings.ToLower(ev.Intent)
				kindLower := strings.ToLower(ev.SensorKind)
				condLower := strings.ToLower(cond)
				if !strings.Contains(condLower, intentLower) && !strings.Contains(condLower, kindLower) &&
					!(strings.Contains(condLower, "occupancy") && ev.OccupancyCount > 0) {
					continue
				}
			}
			durSec := rule.DurationSec
			if durSec <= 0 {
				durSec = 30
			}
			ov := &db.ZoneOverride{
				WorkspaceID:     dev.WorkspaceID,
				Name:            fmt.Sprintf("EDGE_AI: %s (%s)", rule.Name, ev.SensorKind),
				ZoneID:          rule.ZoneID,
				TargetDeviceIDs: rule.TargetDeviceIDs,
				TargetTagExpr:   rule.TargetTagExpr,
				MediaID:         rule.MediaID,
				MediaType:       rule.MediaType,
				URL:             rule.URL,
				StartTimeUTC:    now.Format(time.RFC3339),
				EndTimeUTC:      now.Add(time.Duration(durSec) * time.Second).Format(time.RFC3339),
				Priority:        protocol.PriorityTrigger,
				Enabled:         true,
			}
			if s.repo.SaveZoneOverride(ctx, ov) == nil {
				s.notifyOverrideDevices(ctx, dev.WorkspaceID, ov.TargetDeviceIDs, ov.ID)
				s.hub.BroadcastWorkspace(dev.WorkspaceID, "override_updated", ov)
				s.hub.BroadcastWorkspace(dev.WorkspaceID, "trigger_fired", map[string]any{
					"rule_id":     rule.ID,
					"name":        rule.Name,
					"source":      "edge_ai",
					"device_id":   dev.ID,
					"override_id": ov.ID,
				})
				s.dispatchWASMPluginEvent(ctx, dev.WorkspaceID, "trigger_fired", map[string]any{
					"rule_id":     rule.ID,
					"source":      "edge_ai",
					"device_id":   dev.ID,
					"override_id": ov.ID,
				})
			}
		}
	}
}

func (s *Server) handleEdgeAISummary(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	sum, err := s.repo.SummarizeEdgeAI(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) handleListDataBoundSources(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListDataBoundSources(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []db.DataBoundSourceRecord{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateDataBoundSource(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		db.DataBoundSourceRecord
		Headers map[string]string `json:"headers"`
		Rows    []map[string]any  `json:"rows"`
		CSVText string            `json:"csv_text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name required")
		return
	}
	src := req.DataBoundSourceRecord
	src.Headers = req.Headers
	src.ID = ""
	src.WorkspaceID = claims.WorkspaceID
	if strings.TrimSpace(src.Kind) == "" {
		if strings.TrimSpace(src.URL) == "" {
			src.Kind = "manual"
		} else {
			src.Kind = "json_rest"
		}
	}
	if src.Kind != "manual" && strings.TrimSpace(src.URL) == "" && len(req.Rows) == 0 && strings.TrimSpace(req.CSVText) == "" {
		writeError(w, http.StatusBadRequest, "url or inline rows required")
		return
	}
	if len(req.Rows) > 0 {
		raw, _ := json.Marshal(req.Rows)
		src.CachedRowsJSON = string(raw)
		src.LastSyncAt = time.Now().UTC().Format(time.RFC3339)
	} else if strings.TrimSpace(req.CSVText) != "" {
		rows, parseErr := databound.ParseBytes("csv", "", []byte(req.CSVText))
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid csv_text: "+parseErr.Error())
			return
		}
		raw, _ := json.Marshal(rows)
		src.CachedRowsJSON = string(raw)
		src.LastSyncAt = time.Now().UTC().Format(time.RFC3339)
	}
	if err := s.repo.SaveDataBoundSource(r.Context(), &src); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastDashboardPermission(claims.WorkspaceID, rbac.PermPlaylistsRead, "databound_updated", map[string]string{"source_id": src.ID})
	writeJSON(w, http.StatusCreated, src)
}

func (s *Server) handleUpdateDataBoundRows(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	src, err := s.repo.GetDataBoundSource(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "databound source not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if src.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Rows    []map[string]any `json:"rows"`
		CSVText string           `json:"csv_text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	rows := req.Rows
	if strings.TrimSpace(req.CSVText) != "" {
		parsed, parseErr := databound.ParseBytes("csv", "", []byte(req.CSVText))
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid csv_text: "+parseErr.Error())
			return
		}
		rows = parsed
	}
	if rows == nil {
		rows = []map[string]any{}
	}
	raw, _ := json.Marshal(rows)
	if err := s.repo.UpdateDataBoundCache(r.Context(), src.ID, string(raw), ""); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, _ := s.repo.GetDataBoundSource(r.Context(), src.ID)
	s.notifyDataBoundDevices(r.Context(), claims.WorkspaceID, src.ID)
	s.hub.BroadcastDashboardPermission(claims.WorkspaceID, rbac.PermPlaylistsRead, "databound_updated", map[string]any{"source_id": src.ID, "count": len(rows)})
	writeJSON(w, http.StatusOK, map[string]any{"source": updated, "rows": rows, "count": len(rows)})
}

func (s *Server) notifyDataBoundDevices(ctx context.Context, workspaceID, sourceID string) {
	playlists, err := s.repo.ListPlaylists(ctx, workspaceID)
	if err != nil {
		return
	}
	plSet := make(map[string]struct{})
	for _, pl := range playlists {
		for _, it := range pl.Items {
			if it.DataSourceID == sourceID {
				plSet[pl.ID] = struct{}{}
				break
			}
		}
	}
	if len(plSet) == 0 {
		// Also check templates whose zones use fixed_item referencing sourceID directly.
		templates, err := s.repo.ListTemplates(ctx, workspaceID)
		if err != nil {
			return
		}
		affected := make(map[string]struct{})
		for _, tpl := range templates {
			for _, z := range tpl.Zones {
				if z.FixedItem != nil && z.FixedItem.DataSourceID == sourceID {
					affected[tpl.ID] = struct{}{}
					break
				}
			}
		}
		s.notifyTemplateDevices(ctx, workspaceID, affected, map[string]string{"databound_source_id": sourceID})
		return
	}
	templates, err := s.repo.ListTemplates(ctx, workspaceID)
	if err != nil {
		return
	}
	affected := make(map[string]struct{})
	for _, tpl := range templates {
		for _, z := range tpl.Zones {
			if _, ok := plSet[z.PlaylistID]; ok {
				affected[tpl.ID] = struct{}{}
				break
			}
			if z.FixedItem != nil && z.FixedItem.DataSourceID == sourceID {
				affected[tpl.ID] = struct{}{}
				break
			}
		}
	}
	s.notifyTemplateDevices(ctx, workspaceID, affected, map[string]string{"databound_source_id": sourceID})
}

func (s *Server) handleSyncDataBoundSource(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	src, err := s.repo.GetDataBoundSource(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "databound source not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if src.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := netguard.ValidateURL(src.URL, netguard.AllowPrivateURLs()); err != nil {
		writeError(w, http.StatusBadRequest, "invalid or blocked databound url: "+err.Error())
		return
	}
	httpClient := netguard.NewHTTPClient(10*time.Second, netguard.AllowPrivateURLs())
	if len(src.Headers) != 0 {
		httpClient = retainIntegrationOrigin(httpClient)
	}
	rows, syncErr := databound.FetchAndParse(r.Context(), httpClient, databound.SourceSpec{
		Kind:     src.Kind,
		URL:      src.URL,
		RootPath: src.RootPath,
		Headers:  src.Headers,
	})
	if syncErr != nil {
		_ = s.repo.UpdateDataBoundCache(r.Context(), src.ID, src.CachedRowsJSON, syncErr.Error())
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": syncErr.Error()})
		return
	}
	raw, _ := json.Marshal(rows)
	if err := s.repo.UpdateDataBoundCache(r.Context(), src.ID, string(raw), ""); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyDataBoundDevices(r.Context(), src.WorkspaceID, src.ID)
	s.hub.BroadcastDashboardPermission(src.WorkspaceID, rbac.PermPlaylistsRead, "databound_updated", map[string]any{"source_id": src.ID, "count": len(rows)})
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "count": len(rows)})
}

func (s *Server) handleGetDataBoundData(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	src, err := s.repo.GetDataBoundSource(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "databound source not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if src.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(src.CachedRowsJSON))
}

func (s *Server) handleDeleteDataBoundSource(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	src, err := s.repo.GetDataBoundSource(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "databound source not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if src.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteDataBoundSource(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListVideowalls(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListVideowalls(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []videowall.WallLayout{}
	}
	writeJSON(w, http.StatusOK, list)
}

func videowallDeviceSet(wall videowall.WallLayout) map[string]struct{} {
	set := make(map[string]struct{})
	for _, devID := range wall.Assignments {
		if devID != "" {
			set[devID] = struct{}{}
		}
	}
	for _, t := range wall.Tiles {
		if t.DeviceID != "" {
			set[t.DeviceID] = struct{}{}
		}
	}
	return set
}

func (s *Server) checkVideowallLockConflicts(ctx context.Context, prevSet, nextSet map[string]struct{}) []string {
	var locked []string
	check := make(map[string]struct{})
	for devID := range nextSet {
		if prevSet == nil {
			check[devID] = struct{}{}
		} else if _, existed := prevSet[devID]; !existed {
			check[devID] = struct{}{}
		}
	}
	for devID := range prevSet {
		if _, stillPresent := nextSet[devID]; !stillPresent {
			check[devID] = struct{}{}
		}
	}
	for devID := range check {
		if dev, err := s.repo.GetDevice(ctx, devID); err == nil && dev.AssignmentLocked {
			locked = append(locked, devID)
		}
	}
	return locked
}

func (s *Server) handleCreateVideowall(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var wall videowall.WallLayout
	if err := json.NewDecoder(r.Body).Decode(&wall); err != nil || strings.TrimSpace(wall.Name) == "" {
		writeError(w, http.StatusBadRequest, "videowall name and dimensions required")
		return
	}
	if _, err := videowall.ComputeAllTiles(wall); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	nextSet := videowallDeviceSet(wall)
	if locked := s.checkVideowallLockConflicts(r.Context(), nil, nextSet); len(locked) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":             "selected display(s) assignment is locked",
			"locked_device_ids": locked,
		})
		return
	}
	wall.WorkspaceID = claims.WorkspaceID
	if err := s.repo.SaveVideowall(r.Context(), &wall); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for devID := range nextSet {
		if dev, err := s.repo.GetDevice(r.Context(), devID); err == nil && dev.WorkspaceID == claims.WorkspaceID {
			s.hub.SendToDevice(devID, "manifest_update", map[string]string{"videowall_id": wall.ID})
		}
	}
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "videowall_updated", wall)
	writeJSON(w, http.StatusCreated, wall)
}

func (s *Server) handleGetVideowallTiles(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	wall, err := s.repo.GetVideowall(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "videowall not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if wall.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	tiles, err := videowall.ComputeAllTiles(*wall)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"wall": wall, "tiles": tiles})
}

func (s *Server) handleUpdateVideowall(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetVideowall(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "videowall not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var wall videowall.WallLayout
	if err := json.NewDecoder(r.Body).Decode(&wall); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	wall.ID = id
	wall.WorkspaceID = claims.WorkspaceID
	if strings.TrimSpace(wall.Name) == "" {
		wall.Name = prev.Name
	}
	if len(wall.Tiles) == 0 {
		if wall.Rows <= 0 {
			wall.Rows = prev.Rows
		}
		if wall.Cols <= 0 {
			wall.Cols = prev.Cols
		}
	}
	if wall.ScreenWidthMM <= 0 {
		wall.ScreenWidthMM = prev.ScreenWidthMM
	}
	if wall.ScreenHeightMM <= 0 {
		wall.ScreenHeightMM = prev.ScreenHeightMM
	}
	tiles, err := videowall.ComputeAllTiles(wall)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	prevSet := videowallDeviceSet(*prev)
	nextSet := videowallDeviceSet(wall)
	if locked := s.checkVideowallLockConflicts(r.Context(), prevSet, nextSet); len(locked) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":             "selected display(s) assignment is locked",
			"locked_device_ids": locked,
		})
		return
	}
	if err := s.repo.UpdateVideowall(r.Context(), &wall); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	affected := make(map[string]struct{})
	for devID := range prevSet {
		affected[devID] = struct{}{}
	}
	for devID := range nextSet {
		affected[devID] = struct{}{}
	}
	for devID := range affected {
		if dev, err := s.repo.GetDevice(r.Context(), devID); err == nil && dev.WorkspaceID == claims.WorkspaceID {
			s.hub.SendToDevice(devID, "manifest_update", map[string]string{"videowall_id": wall.ID})
		}
	}
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "videowall_updated", wall)
	writeJSON(w, http.StatusOK, map[string]any{"wall": wall, "tiles": tiles})
}

func (s *Server) handleDeleteVideowall(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetVideowall(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "videowall not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteVideowall(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if prev != nil {
		for devID := range videowallDeviceSet(*prev) {
			s.hub.SendToDevice(devID, "manifest_update", map[string]string{"videowall_deleted": id})
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
