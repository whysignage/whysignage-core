package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func (s *Server) handleListWeatherTriggers(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListOpsWeatherTriggers(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateWeatherTrigger(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "weather-triggers:single_rule") {
		return
	}
	var req struct {
		Name                 string                   `json:"name"`
		WeatherConfigID      string                   `json:"weather_config_id"`
		DeviceID             string                   `json:"device_id"`
		PlaylistID           string                   `json:"playlist_id"`
		MediaID              string                   `json:"media_id"`
		LogicOp              string                   `json:"logic_op"`
		ActivateConditions   []db.OpsWeatherCondition `json:"activate_conditions"`
		DeactivateConditions []db.OpsWeatherCondition `json:"deactivate_conditions"`
		HysteresisHoldMin    int                      `json:"hysteresis_hold_min"`
		ValidHoursStart      string                   `json:"valid_hours_start"`
		ValidHoursEnd        string                   `json:"valid_hours_end"`
		Priority             int                      `json:"priority"`
		Enabled              *bool                    `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" || len(req.ActivateConditions) == 0 {
		writeError(w, http.StatusBadRequest, "name and activate_conditions are required")
		return
	}
	devID := strings.TrimSpace(req.DeviceID)
	if devID == "" {
		devID = "*"
	}

	hasPro, _ := s.checkFeatureAllowed(r.Context(), claims.WorkspaceID, "weather-triggers:advanced_matrix")
	if !hasPro {
		existing, _ := s.repo.ListOpsWeatherTriggers(r.Context(), claims.WorkspaceID)
		devCount := 0
		for _, item := range existing {
			if item.Enabled && item.DeviceID == devID {
				devCount++
			}
		}
		if devCount >= 2 || len(req.ActivateConditions) > 1 || req.ValidHoursStart != "" {
			_ = s.requireEntitlement(w, r, claims.WorkspaceID, "weather-triggers:advanced_matrix")
			return
		}
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	wt := &db.OpsWeatherTrigger{
		WorkspaceID:          claims.WorkspaceID,
		Name:                 strings.TrimSpace(req.Name),
		WeatherConfigID:      strings.TrimSpace(req.WeatherConfigID),
		DeviceID:             devID,
		PlaylistID:           strings.TrimSpace(req.PlaylistID),
		MediaID:              strings.TrimSpace(req.MediaID),
		LogicOp:              strings.ToUpper(strings.TrimSpace(req.LogicOp)),
		ActivateConditions:   req.ActivateConditions,
		DeactivateConditions: req.DeactivateConditions,
		HysteresisHoldMin:    req.HysteresisHoldMin,
		ValidHoursStart:      strings.TrimSpace(req.ValidHoursStart),
		ValidHoursEnd:        strings.TrimSpace(req.ValidHoursEnd),
		Priority:             req.Priority,
		Enabled:              enabled,
	}
	if err := s.repo.CreateOpsWeatherTrigger(r.Context(), wt); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, wt)
}

func (s *Server) handleUpdateWeatherTrigger(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	wt, err := s.repo.GetOpsWeatherTrigger(r.Context(), r.PathValue("id"))
	if err != nil || wt == nil || wt.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "weather trigger not found")
		return
	}
	var req struct {
		Name                 string                   `json:"name"`
		WeatherConfigID      string                   `json:"weather_config_id"`
		DeviceID             string                   `json:"device_id"`
		PlaylistID           string                   `json:"playlist_id"`
		MediaID              string                   `json:"media_id"`
		LogicOp              string                   `json:"logic_op"`
		ActivateConditions   []db.OpsWeatherCondition `json:"activate_conditions"`
		DeactivateConditions []db.OpsWeatherCondition `json:"deactivate_conditions"`
		HysteresisHoldMin    *int                     `json:"hysteresis_hold_min"`
		ValidHoursStart      string                   `json:"valid_hours_start"`
		ValidHoursEnd        string                   `json:"valid_hours_end"`
		Priority             int                      `json:"priority"`
		Enabled              *bool                    `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if len(req.ActivateConditions) > 1 || req.ValidHoursStart != "" {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "weather-triggers:advanced_matrix") {
			return
		}
	}
	if strings.TrimSpace(req.Name) != "" {
		wt.Name = strings.TrimSpace(req.Name)
	}
	if req.WeatherConfigID != "" {
		wt.WeatherConfigID = req.WeatherConfigID
	}
	if req.DeviceID != "" {
		wt.DeviceID = req.DeviceID
	}
	if req.PlaylistID != "" {
		wt.PlaylistID = req.PlaylistID
	}
	if req.MediaID != "" {
		wt.MediaID = req.MediaID
	}
	if req.LogicOp != "" {
		wt.LogicOp = strings.ToUpper(strings.TrimSpace(req.LogicOp))
	}
	if req.ActivateConditions != nil {
		wt.ActivateConditions = req.ActivateConditions
	}
	if req.DeactivateConditions != nil {
		wt.DeactivateConditions = req.DeactivateConditions
	}
	if req.HysteresisHoldMin != nil {
		wt.HysteresisHoldMin = *req.HysteresisHoldMin
	}
	if req.ValidHoursStart != "" {
		wt.ValidHoursStart = req.ValidHoursStart
	}
	if req.ValidHoursEnd != "" {
		wt.ValidHoursEnd = req.ValidHoursEnd
	}
	if req.Priority > 0 {
		wt.Priority = req.Priority
	}
	if req.Enabled != nil {
		wt.Enabled = *req.Enabled
	}
	if err := s.repo.UpdateOpsWeatherTrigger(r.Context(), wt); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, wt)
}

func (s *Server) handleDeleteWeatherTrigger(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteOpsWeatherTrigger(r.Context(), r.PathValue("id"), claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleListWeatherTriggerLogs(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	wt, err := s.repo.GetOpsWeatherTrigger(r.Context(), r.PathValue("id"))
	if err != nil || wt == nil || wt.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "weather trigger not found")
		return
	}
	logs, err := s.repo.ListOpsWeatherTriggerLogs(r.Context(), wt.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func matchWeatherCondition(cond db.OpsWeatherCondition, snap db.WeatherSnapshot) bool {
	if strings.EqualFold(cond.Metric, "condition") {
		want := strings.ToLower(strings.TrimSpace(cond.Text))
		return want != "" && strings.Contains(strings.ToLower(snap.Condition), want)
	}
	var actual float64
	switch strings.ToLower(cond.Metric) {
	case "temp_c":
		actual = snap.TempC
	case "wind_kmh":
		actual = snap.WindKmh
	case "uv_index":
		actual = snap.UVIndex
	case "precip_mm":
		if len(snap.Daily) > 0 {
			actual = snap.Daily[0].PrecipMM
		}
		if actual == 0 && (strings.Contains(strings.ToLower(snap.Condition), "rain") || strings.Contains(strings.ToLower(snap.Condition), "storm")) {
			actual = 1.0
		}
	default:
		return false
	}
	switch strings.ToLower(cond.Operator) {
	case "gte", ">=":
		return actual >= cond.Value
	case "gt", ">":
		return actual > cond.Value
	case "lte", "<=":
		return actual <= cond.Value
	case "lt", "<":
		return actual < cond.Value
	case "eq", "==":
		return actual == cond.Value
	default:
		return false
	}
}

func matchWeatherConditions(conds []db.OpsWeatherCondition, logicOp string, snap db.WeatherSnapshot) bool {
	if len(conds) == 0 {
		return false
	}
	isOr := strings.EqualFold(logicOp, "OR")
	for _, c := range conds {
		hit := matchWeatherCondition(c, snap)
		if isOr && hit {
			return true
		}
		if !isOr && !hit {
			return false
		}
	}
	return !isOr
}

func (s *Server) handleEvaluateWeatherTriggers(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		SnapshotOverride *db.WeatherSnapshot `json:"snapshot_override"`
		NowUTC           string              `json:"now_utc"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	now := time.Now().UTC()
	if strings.TrimSpace(req.NowUTC) != "" {
		if parsed, err := time.Parse(time.RFC3339, req.NowUTC); err == nil {
			now = parsed.UTC()
		}
	}

	triggersList, err := s.repo.ListOpsWeatherTriggers(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var defaultSnap *db.WeatherSnapshot
	if req.SnapshotOverride != nil {
		defaultSnap = req.SnapshotOverride
	} else if cfgs, cErr := s.repo.ListWeatherConfigs(r.Context(), claims.WorkspaceID); cErr == nil && len(cfgs) > 0 && cfgs[0].CachedSnapshot != nil {
		defaultSnap = cfgs[0].CachedSnapshot
	}

	results := make([]map[string]any, 0, len(triggersList))
	for i := range triggersList {
		wt := &triggersList[i]
		if !wt.Enabled {
			continue
		}
		snap := defaultSnap
		if req.SnapshotOverride == nil && wt.WeatherConfigID != "" {
			if cfg, cErr := s.repo.GetWeatherConfig(r.Context(), wt.WeatherConfigID); cErr == nil && cfg != nil && cfg.CachedSnapshot != nil {
				snap = cfg.CachedSnapshot
			}
		}
		if snap == nil {
			continue
		}

		precip := 0.0
		if len(snap.Daily) > 0 {
			precip = snap.Daily[0].PrecipMM
		}
		event := ""
		details := ""

		inWindow := true
		if wt.ValidHoursStart != "" && wt.ValidHoursEnd != "" {
			hhmm := fmt.Sprintf("%02d:%02d", now.Hour(), now.Minute())
			if wt.ValidHoursStart <= wt.ValidHoursEnd {
				inWindow = hhmm >= wt.ValidHoursStart && hhmm < wt.ValidHoursEnd
			} else {
				inWindow = hhmm >= wt.ValidHoursStart || hhmm < wt.ValidHoursEnd
			}
		}

		activateHit := inWindow && matchWeatherConditions(wt.ActivateConditions, wt.LogicOp, *snap)
		if !wt.IsActive {
			if activateHit {
				var targets []string
				if wt.DeviceID != "" && wt.DeviceID != "*" {
					targets = []string{wt.DeviceID}
				}
				ov := &db.ZoneOverride{
					WorkspaceID:     wt.WorkspaceID,
					Name:            "WEATHER TRIGGER: " + wt.Name,
					ZoneID:          "*",
					MediaID:         wt.MediaID,
					MediaType:       "weather_trigger",
					URL:             fmt.Sprintf("weather-trigger://%s?playlist_id=%s", wt.ID, wt.PlaylistID),
					StartTimeUTC:    now.Add(-time.Minute).Format(time.RFC3339),
					EndTimeUTC:      now.Add(24 * time.Hour).Format(time.RFC3339),
					Priority:        protocol.PriorityTrigger,
					TargetDeviceIDs: targets,
					Enabled:         true,
				}
				if err := s.repo.SaveZoneOverride(r.Context(), ov); err == nil {
					wt.IsActive = true
					wt.LastActivatedAt = now.Format(time.RFC3339)
					wt.ActiveOverrideID = ov.ID
					event = "activated"
					details = fmt.Sprintf("matched temp=%.1fC cond=%s", snap.TempC, snap.Condition)
					s.notifyOverrideDevices(r.Context(), wt.WorkspaceID, targets, ov.ID)
					s.hub.BroadcastWorkspace(wt.WorkspaceID, "manifest_update", map[string]any{"reason": "weather_trigger_activated", "trigger_id": wt.ID})
					s.dispatchNotifications(wt.WorkspaceID, "weather_trigger.fired", map[string]any{
						"trigger_id":  wt.ID,
						"name":        wt.Name,
						"device_id":   wt.DeviceID,
						"playlist_id": wt.PlaylistID,
						"media_id":    wt.MediaID,
						"temp_c":      snap.TempC,
						"condition":   snap.Condition,
						"precip_mm":   precip,
					})
				}
			}
		} else {
			heldByDuration := false
			if wt.HysteresisHoldMin > 0 && wt.LastActivatedAt != "" {
				if actAt, pErr := time.Parse(time.RFC3339, wt.LastActivatedAt); pErr == nil {
					if now.Sub(actAt) < time.Duration(wt.HysteresisHoldMin)*time.Minute {
						heldByDuration = true
					}
				}
			}
			deactReady := false
			if len(wt.DeactivateConditions) > 0 {
				deactReady = matchWeatherConditions(wt.DeactivateConditions, wt.LogicOp, *snap)
			} else {
				deactReady = !activateHit
			}

			if !inWindow || (!heldByDuration && deactReady) {
				if wt.ActiveOverrideID != "" {
					if ov, gErr := s.repo.GetZoneOverride(r.Context(), wt.ActiveOverrideID); gErr == nil && ov != nil {
						ov.Enabled = false
						_ = s.repo.SaveZoneOverride(r.Context(), ov)
					}
				}
				wt.IsActive = false
				wt.ActiveOverrideID = ""
				event = "deactivated"
				details = fmt.Sprintf("deactivated temp=%.1fC cond=%s", snap.TempC, snap.Condition)
				s.hub.BroadcastWorkspace(wt.WorkspaceID, "manifest_update", map[string]any{"reason": "weather_trigger_deactivated", "trigger_id": wt.ID})
			} else if !activateHit || heldByDuration {
				event = "held_hysteresis"
				details = fmt.Sprintf("kept active by hysteresis (temp=%.1fC hold=%dm)", snap.TempC, wt.HysteresisHoldMin)
			}
		}

		wt.LastEvaluatedAt = now.Format(time.RFC3339)
		_ = s.repo.UpdateOpsWeatherTrigger(r.Context(), wt)
		if event != "" {
			_ = s.repo.CreateOpsWeatherTriggerLog(context.Background(), &db.OpsWeatherTriggerLog{
				WorkspaceID: wt.WorkspaceID,
				TriggerID:   wt.ID,
				Event:       event,
				TempC:       snap.TempC,
				Condition:   snap.Condition,
				PrecipMM:    precip,
				WindKmh:     snap.WindKmh,
				UVIndex:     snap.UVIndex,
				Details:     details,
			})
		}
		results = append(results, map[string]any{
			"trigger_id": wt.ID,
			"name":       wt.Name,
			"is_active":  wt.IsActive,
			"event":      event,
			"details":    details,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"evaluated": len(results), "results": results})
}
