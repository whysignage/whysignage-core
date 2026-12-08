package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/triggers"
	"github.com/whysignage/whysignage-core/server/internal/workers"
)

func (s *Server) handleListEmergencyPresets(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListOpsEmergencyPresets(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateEmergencyPreset(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "emergency-override:manual_and_webhook") {
		return
	}
	var req struct {
		Name           string   `json:"name"`
		Headline       string   `json:"headline"`
		Message        string   `json:"message"`
		Severity       string   `json:"severity"`
		BgColor        string   `json:"bg_color"`
		AudioAssetID   string   `json:"audio_asset_id"`
		MuteRadio      *bool    `json:"mute_radio"`
		AutoExpireMin  int      `json:"auto_expire_min"`
		TargetGroupIDs []string `json:"target_group_ids"`
		WebhookSecret  string   `json:"webhook_secret"`
		CAPFeedURL     string   `json:"cap_feed_url"`
		CAPMinSeverity string   `json:"cap_min_severity"`
		MQTTTopic      string   `json:"mqtt_topic"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Headline) == "" {
		writeError(w, http.StatusBadRequest, "name and headline are required")
		return
	}
	if req.CAPFeedURL != "" || req.MQTTTopic != "" || len(req.TargetGroupIDs) > 0 {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "emergency-override:cap_mqtt_multizone") {
			return
		}
	}
	mute := true
	if req.MuteRadio != nil {
		mute = *req.MuteRadio
	}
	p := &db.OpsEmergencyPreset{
		WorkspaceID:    claims.WorkspaceID,
		Name:           strings.TrimSpace(req.Name),
		Headline:       strings.TrimSpace(req.Headline),
		Message:        strings.TrimSpace(req.Message),
		Severity:       strings.TrimSpace(req.Severity),
		BgColor:        strings.TrimSpace(req.BgColor),
		AudioAssetID:   strings.TrimSpace(req.AudioAssetID),
		MuteRadio:      mute,
		AutoExpireMin:  req.AutoExpireMin,
		TargetGroupIDs: req.TargetGroupIDs,
		CAPFeedURL:     strings.TrimSpace(req.CAPFeedURL),
		CAPMinSeverity: strings.TrimSpace(req.CAPMinSeverity),
		MQTTTopic:      strings.TrimSpace(req.MQTTTopic),
	}
	if err := s.repo.CreateOpsEmergencyPreset(r.Context(), p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if strings.TrimSpace(req.WebhookSecret) != "" {
		enc, err := workers.EncryptAESVaultSecret(s.jwtSecret, claims.WorkspaceID, "emergency:"+p.ID, req.WebhookSecret)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		p.WebhookSecretEnc = enc
		_ = s.repo.UpdateOpsEmergencyPreset(r.Context(), p)
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleUpdateEmergencyPreset(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	p, err := s.repo.GetOpsEmergencyPreset(r.Context(), id)
	if err != nil || p == nil || p.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "emergency preset not found")
		return
	}
	var req struct {
		Name           string   `json:"name"`
		Headline       string   `json:"headline"`
		Message        string   `json:"message"`
		Severity       string   `json:"severity"`
		BgColor        string   `json:"bg_color"`
		AudioAssetID   string   `json:"audio_asset_id"`
		MuteRadio      *bool    `json:"mute_radio"`
		AutoExpireMin  int      `json:"auto_expire_min"`
		TargetGroupIDs []string `json:"target_group_ids"`
		WebhookSecret  string   `json:"webhook_secret"`
		CAPFeedURL     string   `json:"cap_feed_url"`
		CAPMinSeverity string   `json:"cap_min_severity"`
		MQTTTopic      string   `json:"mqtt_topic"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.CAPFeedURL != "" || req.MQTTTopic != "" || len(req.TargetGroupIDs) > 0 {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "emergency-override:cap_mqtt_multizone") {
			return
		}
	}
	if strings.TrimSpace(req.Name) != "" {
		p.Name = strings.TrimSpace(req.Name)
	}
	if strings.TrimSpace(req.Headline) != "" {
		p.Headline = strings.TrimSpace(req.Headline)
	}
	if req.Message != "" {
		p.Message = req.Message
	}
	if req.Severity != "" {
		p.Severity = req.Severity
	}
	if req.BgColor != "" {
		p.BgColor = req.BgColor
	}
	if req.AudioAssetID != "" {
		p.AudioAssetID = req.AudioAssetID
	}
	if req.MuteRadio != nil {
		p.MuteRadio = *req.MuteRadio
	}
	if req.AutoExpireMin > 0 {
		p.AutoExpireMin = req.AutoExpireMin
	}
	if req.TargetGroupIDs != nil {
		p.TargetGroupIDs = req.TargetGroupIDs
	}
	if req.CAPFeedURL != "" {
		p.CAPFeedURL = req.CAPFeedURL
	}
	if req.CAPMinSeverity != "" {
		p.CAPMinSeverity = req.CAPMinSeverity
	}
	if req.MQTTTopic != "" {
		p.MQTTTopic = req.MQTTTopic
	}
	if strings.TrimSpace(req.WebhookSecret) != "" {
		enc, err := workers.EncryptAESVaultSecret(s.jwtSecret, claims.WorkspaceID, "emergency:"+p.ID, req.WebhookSecret)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		p.WebhookSecretEnc = enc
	}
	if err := s.repo.UpdateOpsEmergencyPreset(r.Context(), p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleDeleteEmergencyPreset(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteOpsEmergencyPreset(r.Context(), r.PathValue("id"), claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleListEmergencyLogs(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	logs, err := s.repo.ListOpsEmergencyLogs(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func (s *Server) activateEmergency(ctx context.Context, workspaceID, presetID, source, triggeredBy, headline, message, severity string, expireMin int, muteRadio bool, targetGroupIDs []string) (*db.ZoneOverride, *db.OpsEmergencyLog, error) {
	if expireMin <= 0 {
		expireMin = 60
	}
	if strings.TrimSpace(severity) == "" {
		severity = "Extreme"
	}
	now := time.Now().UTC()
	var targetDeviceIDs []string
	scope := "*"
	if len(targetGroupIDs) > 0 {
		scope = strings.Join(targetGroupIDs, ",")
		if devs, err := s.repo.ListDevices(ctx, workspaceID); err == nil {
			groupSet := make(map[string]struct{}, len(targetGroupIDs))
			for _, g := range targetGroupIDs {
				groupSet[g] = struct{}{}
			}
			for _, d := range devs {
				if _, ok := groupSet[d.GroupID]; ok {
					targetDeviceIDs = append(targetDeviceIDs, d.ID)
				}
			}
		}
	}

	ov := &db.ZoneOverride{
		WorkspaceID:     workspaceID,
		Name:            "EMERGENCY: " + headline,
		ZoneID:          "*",
		MediaType:       "emergency",
		URL:             fmt.Sprintf("emergency://%s?message=%s", severity, message),
		StartTimeUTC:    now.Format(time.RFC3339),
		EndTimeUTC:      now.Add(time.Duration(expireMin) * time.Minute).Format(time.RFC3339),
		Priority:        protocol.PriorityEmergency,
		TargetDeviceIDs: targetDeviceIDs,
		Enabled:         true,
	}
	if err := s.repo.SaveZoneOverride(ctx, ov); err != nil {
		return nil, nil, err
	}

	s.notifyOverrideDevices(ctx, workspaceID, targetDeviceIDs, ov.ID)
	s.hub.BroadcastWorkspace(workspaceID, "override_updated", ov)
	s.hub.BroadcastWorkspace(workspaceID, "emergency_alert", map[string]any{
		"preset_id":          presetID,
		"override_id":        ov.ID,
		"trigger_source":     source,
		"headline":           headline,
		"message":            message,
		"severity":           severity,
		"effective_priority": 999,
		"mute_radio":         muteRadio,
		"target_group_ids":   targetGroupIDs,
	})
	if muteRadio {
		if devs, err := s.repo.ListDevices(ctx, workspaceID); err == nil {
			devSet := make(map[string]struct{}, len(targetDeviceIDs))
			for _, id := range targetDeviceIDs {
				devSet[id] = struct{}{}
			}
			for _, d := range devs {
				if len(devSet) > 0 {
					if _, ok := devSet[d.ID]; !ok {
						continue
					}
				}
				s.hub.SendToDevice(d.ID, "command", map[string]any{
					"action": "audio_mute",
					"muted":  true,
					"reason": "emergency_override",
				})
			}
		}
	}
	s.dispatchNotifications(workspaceID, "emergency", map[string]any{
		"override_id":        ov.ID,
		"headline":           headline,
		"severity":           severity,
		"effective_priority": 999,
		"mute_radio":         muteRadio,
	})
	logRec := &db.OpsEmergencyLog{
		WorkspaceID:   workspaceID,
		PresetID:      presetID,
		OverrideID:    ov.ID,
		TriggerSource: source,
		TriggeredBy:   triggeredBy,
		Severity:      severity,
		Headline:      headline,
		Message:       message,
		TargetScope:   scope,
		MuteRadio:     muteRadio,
		Status:        "active",
	}
	_ = s.repo.CreateOpsEmergencyLog(ctx, logRec)
	return ov, logRec, nil
}

func (s *Server) handleTriggerEmergencyOverride(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "emergency-override:manual_and_webhook") {
		return
	}
	var req struct {
		PresetID       string   `json:"preset_id"`
		Headline       string   `json:"headline"`
		Message        string   `json:"message"`
		Severity       string   `json:"severity"`
		MuteRadio      *bool    `json:"mute_radio"`
		AutoExpireMin  int      `json:"auto_expire_min"`
		TargetGroupIDs []string `json:"target_group_ids"`
		Confirm        bool     `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "double-step confirm=true is required before activating emergency override")
		return
	}
	headline := strings.TrimSpace(req.Headline)
	msg := strings.TrimSpace(req.Message)
	sev := strings.TrimSpace(req.Severity)
	expire := req.AutoExpireMin
	mute := true
	groups := req.TargetGroupIDs
	if req.PresetID != "" {
		if p, err := s.repo.GetOpsEmergencyPreset(r.Context(), req.PresetID); err == nil && p != nil && p.WorkspaceID == claims.WorkspaceID {
			if headline == "" {
				headline = p.Headline
			}
			if msg == "" {
				msg = p.Message
			}
			if sev == "" {
				sev = p.Severity
			}
			if expire <= 0 {
				expire = p.AutoExpireMin
			}
			if len(groups) == 0 {
				groups = p.TargetGroupIDs
			}
			mute = p.MuteRadio
		}
	}
	if req.MuteRadio != nil {
		mute = *req.MuteRadio
	}
	if headline == "" {
		writeError(w, http.StatusBadRequest, "headline or preset_id required")
		return
	}
	if len(groups) > 0 && !s.requireEntitlement(w, r, claims.WorkspaceID, "emergency-override:cap_mqtt_multizone") {
		return
	}
	ov, logRec, err := s.activateEmergency(r.Context(), claims.WorkspaceID, req.PresetID, "manual", claims.Email, headline, msg, sev, expire, mute, groups)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"override":           ov,
		"log":                logRec,
		"effective_priority": 999,
	})
}

func (s *Server) handleClearEmergencyOverride(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeactivateCAPAndOverrides(r.Context(), claims.WorkspaceID, ""); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.ClearOpsEmergencyLogs(r.Context(), claims.WorkspaceID, claims.Email)
	s.notifyOverrideDevices(r.Context(), claims.WorkspaceID, nil, "emergency-clear")
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "override_updated", map[string]string{"reset": "true"})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "emergency_cleared", map[string]any{"cleared_by": claims.Email})
	if devs, err := s.repo.ListDevices(r.Context(), claims.WorkspaceID); err == nil {
		for _, d := range devs {
			s.hub.SendToDevice(d.ID, "command", map[string]any{
				"action": "audio_unmute",
				"muted":  false,
				"reason": "emergency_cleared",
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
}

func (s *Server) handlePublicEmergencyWebhook(w http.ResponseWriter, r *http.Request) {
	presetID := r.PathValue("preset_id")
	p, err := s.repo.GetOpsEmergencyPreset(r.Context(), presetID)
	if err != nil || p == nil {
		writeError(w, http.StatusNotFound, "emergency preset not found")
		return
	}
	if !s.requireEntitlement(w, r, p.WorkspaceID, "emergency-override:manual_and_webhook") {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed reading body")
		return
	}
	secretPlain, err := workers.DecryptAESVaultSecret(s.jwtSecret, p.WorkspaceID, "emergency:"+p.ID, p.WebhookSecretEnc)
	if err != nil || strings.TrimSpace(secretPlain) == "" {
		writeError(w, http.StatusUnauthorized, "webhook secret not configured")
		return
	}
	sigHeader := strings.TrimPrefix(strings.TrimSpace(r.Header.Get("X-WhySignage-Signature")), "sha256=")
	mac := hmac.New(sha256.New, []byte(secretPlain))
	_, _ = mac.Write(raw)
	expectedHex := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(strings.ToLower(sigHeader)), []byte(expectedHex)) {
		writeError(w, http.StatusUnauthorized, "invalid webhook HMAC-SHA256 signature")
		return
	}

	var payload struct {
		Headline string `json:"headline"`
		Message  string `json:"message"`
		Severity string `json:"severity"`
	}
	_ = json.Unmarshal(raw, &payload)
	hl := strings.TrimSpace(payload.Headline)
	if hl == "" {
		hl = p.Headline
	}
	msg := strings.TrimSpace(payload.Message)
	if msg == "" {
		msg = p.Message
	}
	sev := strings.TrimSpace(payload.Severity)
	if sev == "" {
		sev = p.Severity
	}
	ov, logRec, err := s.activateEmergency(r.Context(), p.WorkspaceID, p.ID, "webhook", "webhook-hmac", hl, msg, sev, p.AutoExpireMin, p.MuteRadio, p.TargetGroupIDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"override": ov, "log": logRec, "effective_priority": 999})
}

func (s *Server) handleEmergencyCAPIngest(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "emergency-override:cap_mqtt_multizone") {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed reading CAP XML")
		return
	}
	alert, err := triggers.ParseCAP(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.repo.SaveCAPAlert(r.Context(), claims.WorkspaceID, alert, string(raw)); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ov, logRec, err := s.activateEmergency(r.Context(), claims.WorkspaceID, "", "cap", claims.Email, alert.Headline, alert.Description, alert.Severity, 120, true, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"override": ov, "log": logRec, "cap": alert, "effective_priority": 999})
}

func (s *Server) handleEmergencyMQTTIngest(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "emergency-override:cap_mqtt_multizone") {
		return
	}
	var req struct {
		Topic          string   `json:"topic"`
		Headline       string   `json:"headline"`
		Message        string   `json:"message"`
		Severity       string   `json:"severity"`
		TargetGroupIDs []string `json:"target_group_ids"`
		MuteRadio      *bool    `json:"mute_radio"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Headline) == "" {
		writeError(w, http.StatusBadRequest, "topic and headline required")
		return
	}
	mute := true
	if req.MuteRadio != nil {
		mute = *req.MuteRadio
	}
	ov, logRec, err := s.activateEmergency(r.Context(), claims.WorkspaceID, "", "mqtt:"+req.Topic, claims.Email, req.Headline, req.Message, req.Severity, 60, mute, req.TargetGroupIDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"override": ov, "log": logRec, "effective_priority": 999})
}
