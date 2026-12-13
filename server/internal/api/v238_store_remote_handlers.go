package api

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/qrcode"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func isValidNumericPIN(pin string) bool {
	if len(pin) < 4 || len(pin) > 6 {
		return false
	}
	for _, r := range pin {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func hashRemotePIN(pin string) (string, error) {
	return wscrypto.HashPassword("whysignage-pin:" + pin)
}

func verifyRemotePIN(pin, encoded string) bool {
	return wscrypto.VerifyPassword("whysignage-pin:"+pin, encoded)
}

func defaultQuickPresets() []db.OpsRemotePresetCard {
	return []db.OpsRemotePresetCard{
		{ID: "brb", Label: "Torno subito", Message: "Torno tra 15 minuti", BgColor: "#1d4ed8", TextColor: "#ffffff", DurationMin: 15},
		{ID: "closed", Label: "Chiuso oggi", Message: "Chiuso per pausa / rientro domani", BgColor: "#b91c1c", TextColor: "#ffffff", DurationMin: 120},
		{ID: "promo", Label: "Promo lampo", Message: "Offerta speciale valida adesso!", BgColor: "#047857", TextColor: "#ffffff", DurationMin: 30},
	}
}

func (s *Server) handleListStoreRemotes(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListOpsStoreRemotes(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	type remoteWithPins struct {
		db.OpsStoreRemote
		Pins []db.OpsRemotePin `json:"pins"`
	}
	out := make([]remoteWithPins, 0, len(list))
	for _, item := range list {
		pins, _ := s.repo.ListOpsRemotePins(r.Context(), item.ID)
		out = append(out, remoteWithPins{OpsStoreRemote: item, Pins: pins})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateStoreRemote(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "quick-store-remote:basic_presets") {
		return
	}
	var req struct {
		Name             string                   `json:"name"`
		TargetType       string                   `json:"target_type"`
		TargetID         string                   `json:"target_id"`
		Presets          []db.OpsRemotePresetCard `json:"presets"`
		AllowCustomText  *bool                    `json:"allow_custom_text"`
		ActiveHoursStart string                   `json:"active_hours_start"`
		ActiveHoursEnd   string                   `json:"active_hours_end"`
		InitialPin       string                   `json:"initial_pin"`
		InitialPinLabel  string                   `json:"initial_pin_label"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	presets := req.Presets
	if len(presets) == 0 {
		presets = defaultQuickPresets()
	}
	allowCustom := false
	if req.AllowCustomText != nil {
		allowCustom = *req.AllowCustomText
	}
	hasPro, _ := s.checkFeatureAllowed(r.Context(), claims.WorkspaceID, "quick-store-remote:custom_cards_and_multi_pin")
	if !hasPro {
		if len(presets) > 3 {
			_ = s.requireEntitlement(w, r, claims.WorkspaceID, "quick-store-remote:custom_cards_and_multi_pin")
			return
		}
		if allowCustom {
			_ = s.requireEntitlement(w, r, claims.WorkspaceID, "quick-store-remote:custom_cards_and_multi_pin")
			return
		}
	}
	if strings.TrimSpace(req.InitialPin) != "" && !isValidNumericPIN(req.InitialPin) {
		writeError(w, http.StatusBadRequest, "PIN must be 4 to 6 numeric digits")
		return
	}

	sr := &db.OpsStoreRemote{
		WorkspaceID:      claims.WorkspaceID,
		Name:             strings.TrimSpace(req.Name),
		TargetType:       strings.TrimSpace(req.TargetType),
		TargetID:         strings.TrimSpace(req.TargetID),
		Presets:          presets,
		AllowCustomText:  allowCustom,
		ActiveHoursStart: strings.TrimSpace(req.ActiveHoursStart),
		ActiveHoursEnd:   strings.TrimSpace(req.ActiveHoursEnd),
	}
	if err := s.repo.CreateOpsStoreRemote(r.Context(), sr); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var pins []db.OpsRemotePin
	if strings.TrimSpace(req.InitialPin) != "" {
		h, err := hashRemotePIN(req.InitialPin)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		lbl := strings.TrimSpace(req.InitialPinLabel)
		if lbl == "" {
			lbl = "Owner"
		}
		pinRec := &db.OpsRemotePin{
			WorkspaceID: claims.WorkspaceID,
			RemoteID:    sr.ID,
			Label:       lbl,
			PinHash:     h,
			RoleTag:     "owner",
			Enabled:     true,
		}
		if err := s.repo.CreateOpsRemotePin(r.Context(), pinRec); err == nil {
			pins = append(pins, *pinRec)
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"remote":     sr,
		"pins":       pins,
		"mobile_url": "/r/" + sr.ShortToken,
	})
}

func (s *Server) handleUpdateStoreRemote(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	sr, err := s.repo.GetOpsStoreRemote(r.Context(), id)
	if err != nil || sr == nil || sr.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "store remote not found")
		return
	}
	var req struct {
		Name             string                   `json:"name"`
		TargetType       string                   `json:"target_type"`
		TargetID         string                   `json:"target_id"`
		Presets          []db.OpsRemotePresetCard `json:"presets"`
		AllowCustomText  *bool                    `json:"allow_custom_text"`
		ActiveHoursStart string                   `json:"active_hours_start"`
		ActiveHoursEnd   string                   `json:"active_hours_end"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	hasPro, _ := s.checkFeatureAllowed(r.Context(), claims.WorkspaceID, "quick-store-remote:custom_cards_and_multi_pin")
	if !hasPro {
		if len(req.Presets) > 3 || (req.AllowCustomText != nil && *req.AllowCustomText) {
			_ = s.requireEntitlement(w, r, claims.WorkspaceID, "quick-store-remote:custom_cards_and_multi_pin")
			return
		}
	}
	if strings.TrimSpace(req.Name) != "" {
		sr.Name = strings.TrimSpace(req.Name)
	}
	if req.TargetType != "" {
		sr.TargetType = req.TargetType
	}
	if req.TargetID != "" {
		sr.TargetID = req.TargetID
	}
	if req.Presets != nil {
		sr.Presets = req.Presets
	}
	if req.AllowCustomText != nil {
		sr.AllowCustomText = *req.AllowCustomText
	}
	if req.ActiveHoursStart != "" {
		sr.ActiveHoursStart = req.ActiveHoursStart
	}
	if req.ActiveHoursEnd != "" {
		sr.ActiveHoursEnd = req.ActiveHoursEnd
	}
	if err := s.repo.UpdateOpsStoreRemote(r.Context(), sr); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sr)
}

func (s *Server) handleDeleteStoreRemote(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteOpsStoreRemote(r.Context(), r.PathValue("id"), claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleCreateRemotePin(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	sr, err := s.repo.GetOpsStoreRemote(r.Context(), id)
	if err != nil || sr == nil || sr.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "store remote not found")
		return
	}
	existingPins, _ := s.repo.ListOpsRemotePins(r.Context(), sr.ID)
	if len(existingPins) >= 1 && !s.requireEntitlement(w, r, claims.WorkspaceID, "quick-store-remote:custom_cards_and_multi_pin") {
		return
	}
	var req struct {
		Label   string `json:"label"`
		Pin     string `json:"pin"`
		RoleTag string `json:"role_tag"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !isValidNumericPIN(req.Pin) || strings.TrimSpace(req.Label) == "" {
		writeError(w, http.StatusBadRequest, "label and 4-6 digit numeric pin required")
		return
	}
	h, err := hashRemotePIN(req.Pin)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	pinRec := &db.OpsRemotePin{
		WorkspaceID: claims.WorkspaceID,
		RemoteID:    sr.ID,
		Label:       strings.TrimSpace(req.Label),
		PinHash:     h,
		RoleTag:     strings.TrimSpace(req.RoleTag),
		Enabled:     true,
	}
	if err := s.repo.CreateOpsRemotePin(r.Context(), pinRec); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, pinRec)
}

func (s *Server) handleDeleteRemotePin(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteOpsRemotePin(r.Context(), r.PathValue("pin_id"), r.PathValue("id"), claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleListRemoteAudit(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	sr, err := s.repo.GetOpsStoreRemote(r.Context(), id)
	if err != nil || sr == nil || sr.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "store remote not found")
		return
	}
	logs, err := s.repo.ListOpsRemoteAuditLogs(r.Context(), sr.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func (s *Server) handleGetRemoteQR(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	sr, err := s.repo.GetOpsStoreRemote(r.Context(), r.PathValue("id"))
	if err != nil || sr == nil || sr.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "store remote not found")
		return
	}
	svg, err := qrcode.RenderSVG("/r/"+sr.ShortToken, 2)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	_, _ = io.WriteString(w, svg)
}

type pinFailureBucket struct {
	failures    int
	windowStart time.Time
}

func (s *Server) verifyRemoteAccess(w http.ResponseWriter, r *http.Request, sr *db.OpsStoreRemote, pin string) (*db.OpsRemotePin, int, string) {
	rateKey := clientIP(r) + ":" + sr.ShortToken
	now := time.Now().UTC()
	const maxFailures = 5
	const window = 15 * time.Minute

	s.remotePinMu.Lock()
	b := s.remotePinFailures[rateKey]
	if b.failures >= maxFailures && now.Sub(b.windowStart) < window {
		s.remotePinMu.Unlock()
		w.Header().Set("Retry-After", "900")
		return nil, http.StatusTooManyRequests, "too many failed PIN attempts (max 5 per 15 min)"
	}
	if !b.windowStart.IsZero() && now.Sub(b.windowStart) >= window {
		delete(s.remotePinFailures, rateKey)
		b = pinFailureBucket{}
	}
	s.remotePinMu.Unlock()

	pins, _ := s.repo.ListOpsRemotePins(r.Context(), sr.ID)
	for i := range pins {
		if pins[i].Enabled && verifyRemotePIN(pin, pins[i].PinHash) {
			s.remotePinMu.Lock()
			delete(s.remotePinFailures, rateKey)
			s.remotePinMu.Unlock()
			return &pins[i], http.StatusOK, ""
		}
	}

	s.remotePinMu.Lock()
	b = s.remotePinFailures[rateKey]
	if b.windowStart.IsZero() || now.Sub(b.windowStart) >= window {
		b = pinFailureBucket{failures: 1, windowStart: now}
	} else {
		b.failures++
	}
	s.remotePinFailures[rateKey] = b
	s.remotePinMu.Unlock()

	_ = s.repo.CreateOpsRemoteAuditLog(r.Context(), &db.OpsRemoteAuditLog{
		WorkspaceID: sr.WorkspaceID,
		RemoteID:    sr.ID,
		Action:      "denied",
		ClientIP:    clientIP(r),
	})
	return nil, http.StatusUnauthorized, "invalid PIN"
}

func isWithinRemoteHours(sr *db.OpsStoreRemote, now time.Time) bool {
	if sr.ActiveHoursStart == "" || sr.ActiveHoursEnd == "" {
		return true
	}
	hhmm := fmt.Sprintf("%02d:%02d", now.Hour(), now.Minute())
	if sr.ActiveHoursStart <= sr.ActiveHoursEnd {
		return hhmm >= sr.ActiveHoursStart && hhmm < sr.ActiveHoursEnd
	}
	return hhmm >= sr.ActiveHoursStart || hhmm < sr.ActiveHoursEnd
}

func (s *Server) resolveRemoteTargetDeviceIDs(r *http.Request, sr *db.OpsStoreRemote) ([]string, bool) {
	kind, id := strings.TrimSpace(sr.TargetType), strings.TrimSpace(sr.TargetID)
	if kind == "all" && (id == "*" || id == "") {
		return nil, true
	}
	if kind == "device" && id != "" && id != "*" {
		dev, err := s.repo.GetDevice(r.Context(), id)
		if err == nil && dev.WorkspaceID == sr.WorkspaceID && dev.PairingStatus == "approved" {
			return []string{id}, true
		}
	}
	if kind == "group" && id != "" && id != "*" {
		group, err := s.repo.GetGroup(r.Context(), id)
		if err != nil || group.WorkspaceID != sr.WorkspaceID {
			return nil, false
		}
		devs, err := s.repo.ListDevices(r.Context(), sr.WorkspaceID)
		if err != nil {
			return nil, false
		}
		var ids []string
		for _, dev := range devs {
			if dev.GroupID == id && dev.PairingStatus == "approved" {
				ids = append(ids, dev.ID)
			}
		}
		return ids, len(ids) != 0
	}
	return nil, false
}

func (s *Server) handlePublicRemoteActivate(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("short_token")
	sr, err := s.repo.GetOpsStoreRemoteByToken(r.Context(), token)
	if err != nil || sr == nil {
		writeError(w, http.StatusNotFound, "store remote not found")
		return
	}
	if !isWithinRemoteHours(sr, time.Now().UTC()) {
		writeError(w, http.StatusForbidden, "remote restricted outside configured operating hours")
		return
	}
	var req struct {
		PIN         string `json:"pin"`
		PresetID    string `json:"preset_id"`
		CustomText  string `json:"custom_text"`
		DurationMin int    `json:"duration_min"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	pinRec, code, errMsg := s.verifyRemoteAccess(w, r, sr, strings.TrimSpace(req.PIN))
	if pinRec == nil {
		writeError(w, code, errMsg)
		return
	}

	msg := strings.TrimSpace(req.CustomText)
	dur := req.DurationMin
	action := "activate"
	if msg != "" {
		if !sr.AllowCustomText || !s.requireEntitlement(w, r, sr.WorkspaceID, "quick-store-remote:custom_cards_and_multi_pin") {
			if !sr.AllowCustomText {
				writeError(w, http.StatusForbidden, "custom text disabled on this remote")
			}
			return
		}
		action = "custom"
	} else {
		for _, card := range sr.Presets {
			if card.ID == req.PresetID {
				msg = card.Message
				if dur <= 0 {
					dur = card.DurationMin
				}
				break
			}
		}
	}
	if msg == "" {
		writeError(w, http.StatusBadRequest, "valid preset_id or custom_text required")
		return
	}
	if dur <= 0 {
		dur = 15
	}

	now := time.Now().UTC()
	targetIDs, targetOK := s.resolveRemoteTargetDeviceIDs(r, sr)
	if !targetOK {
		writeError(w, http.StatusConflict, "remote target unavailable")
		return
	}
	ov := &db.ZoneOverride{
		WorkspaceID:     sr.WorkspaceID,
		Name:            "STORE REMOTE: " + sr.Name,
		ZoneID:          "*",
		MediaType:       "quick_message",
		URL:             fmt.Sprintf("quickmsg://%s?msg=%s", sr.ShortToken, msg),
		StartTimeUTC:    now.Format(time.RFC3339),
		EndTimeUTC:      now.Add(time.Duration(dur) * time.Minute).Format(time.RFC3339),
		Priority:        protocol.PriorityTrigger,
		TargetDeviceIDs: targetIDs,
		Enabled:         true,
	}
	if err := s.repo.SaveZoneOverride(r.Context(), ov); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyOverrideDevices(r.Context(), sr.WorkspaceID, targetIDs, ov.ID)
	s.hub.BroadcastWorkspace(sr.WorkspaceID, "override_updated", ov)
	s.hub.BroadcastWorkspace(sr.WorkspaceID, "manifest_update", map[string]any{"reason": "quick_store_remote"})
	_ = s.repo.CreateOpsRemoteAuditLog(r.Context(), &db.OpsRemoteAuditLog{
		WorkspaceID: sr.WorkspaceID,
		RemoteID:    sr.ID,
		PinID:       pinRec.ID,
		PinLabel:    pinRec.Label,
		Action:      action,
		Message:     msg,
		OverrideID:  ov.ID,
		DurationMin: dur,
		ClientIP:    clientIP(r),
	})
	writeJSON(w, http.StatusCreated, map[string]any{
		"override":     ov,
		"message":      msg,
		"duration_min": dur,
		"expires_at":   ov.EndTimeUTC,
		"pin_label":    pinRec.Label,
	})
}

func (s *Server) handlePublicRemoteRestore(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("short_token")
	sr, err := s.repo.GetOpsStoreRemoteByToken(r.Context(), token)
	if err != nil || sr == nil {
		writeError(w, http.StatusNotFound, "store remote not found")
		return
	}
	var req struct {
		PIN string `json:"pin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	pinRec, code, errMsg := s.verifyRemoteAccess(w, r, sr, strings.TrimSpace(req.PIN))
	if pinRec == nil {
		writeError(w, code, errMsg)
		return
	}
	if ovs, err := s.repo.ListZoneOverrides(r.Context(), sr.WorkspaceID); err == nil {
		for i := range ovs {
			if strings.HasPrefix(ovs[i].URL, "quickmsg://"+sr.ShortToken) && ovs[i].Enabled {
				ovs[i].Enabled = false
				_ = s.repo.SaveZoneOverride(r.Context(), &ovs[i])
			}
		}
	}
	s.notifyOverrideDevices(r.Context(), sr.WorkspaceID, nil, "remote-restore")
	s.hub.BroadcastWorkspace(sr.WorkspaceID, "override_updated", map[string]string{"restored": sr.ShortToken})
	s.hub.BroadcastWorkspace(sr.WorkspaceID, "manifest_update", map[string]any{"reason": "quick_store_remote_restore"})
	_ = s.repo.CreateOpsRemoteAuditLog(r.Context(), &db.OpsRemoteAuditLog{
		WorkspaceID: sr.WorkspaceID,
		RemoteID:    sr.ID,
		PinID:       pinRec.ID,
		PinLabel:    pinRec.Label,
		Action:      "restore",
		ClientIP:    clientIP(r),
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "restored", "pin_label": pinRec.Label})
}

func (s *Server) handlePublicStoreRemotePWA(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("short_token")
	sr, err := s.repo.GetOpsStoreRemoteByToken(r.Context(), token)
	if err != nil || sr == nil {
		writeError(w, http.StatusNotFound, "store remote not found")
		return
	}
	presetsJSON, _ := json.Marshal(sr.Presets)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,maximum-scale=1"><title>`+html.EscapeString(sr.Name)+` · Remote</title><style>body{margin:0;background:#0a0c10;color:#f8fafc;font-family:system-ui,sans-serif;padding:20px;max-width:460px;margin-inline:auto}input,button{width:100%;box-sizing:border-box;border-radius:12px;border:1px solid #334155;padding:14px;font-size:16px;margin-bottom:10px}input{background:#111827;color:#fff}button{border:none;font-weight:700;color:#fff;cursor:pointer}.grid{display:grid;gap:10px}.msg{font-size:13px;color:#93c5fd;min-height:20px}</style></head><body><h1>`+html.EscapeString(sr.Name)+`</h1><label for="pin">Staff PIN (4-6 digits)</label><input id="pin" type="password" inputmode="numeric" maxlength="6" placeholder="••••"/><div class="grid" id="cards"></div>`+func() string {
		if sr.AllowCustomText {
			return `<input id="custom" placeholder="Custom message..."/><button style="background:#2563eb" onclick="sendCustom()">Send Custom Message</button>`
		}
		return ""
	}()+`<button style="background:#334155" onclick="restore()">Restore Normal Playlist</button><p class="msg" id="st"></p><script>var tok=`+strconv.Quote(sr.ShortToken)+`;var cards=`+string(presetsJSON)+`;var box=document.getElementById('cards');cards.forEach(function(c){var b=document.createElement('button');b.style.background=c.bg_color||'#2563eb';b.textContent=c.label+' ('+(c.duration_min||15)+'m)';b.onclick=function(){act({preset_id:c.id});};box.appendChild(b);});function act(p){p.pin=document.getElementById('pin').value;fetch('/api/v1/public/ops/remote/'+tok+'/activate',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(p)}).then(function(r){return r.json().then(function(j){return{ok:r.ok,j:j}})}).then(function(res){document.getElementById('st').textContent=res.ok?('Active: '+res.j.message+' until '+res.j.expires_at):(res.j.error||'Error');});}function sendCustom(){act({custom_text:document.getElementById('custom').value,duration_min:15});}function restore(){fetch('/api/v1/public/ops/remote/'+tok+'/restore',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({pin:document.getElementById('pin').value})}).then(function(r){return r.json()}).then(function(j){document.getElementById('st').textContent=j.status||j.error;});}</script></body></html>`)
}
