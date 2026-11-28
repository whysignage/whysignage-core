package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/pkg/wayfinder"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/integrations"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
	"github.com/whysignage/whysignage-core/server/internal/triggers"
)

func (s *Server) registerPhase3Routes(mux *http.ServeMux) {
	// Wayfinder multi-floor buildings & A* routing
	mux.HandleFunc("GET /api/v1/wayfinder/buildings", s.requirePermission(rbac.PermTemplatesRead, s.handleListWayfinderBuildings))
	mux.HandleFunc("POST /api/v1/wayfinder/buildings", s.requirePermission(rbac.PermTemplatesWrite, s.handleSaveWayfinderBuilding))
	mux.HandleFunc("GET /api/v1/wayfinder/buildings/{id}", s.requirePermission(rbac.PermTemplatesRead, s.handleGetWayfinderBuilding))
	mux.HandleFunc("PUT /api/v1/wayfinder/buildings/{id}", s.requirePermission(rbac.PermTemplatesWrite, s.handleUpdateWayfinderBuilding))
	mux.HandleFunc("DELETE /api/v1/wayfinder/buildings/{id}", s.requirePermission(rbac.PermTemplatesWrite, s.handleDeleteWayfinderBuilding))
	mux.HandleFunc("POST /api/v1/wayfinder/buildings/{id}/route", s.requirePermission(rbac.PermTemplatesRead, s.handleComputeWayfinderRoute))

	// Public Mobile Wayfinder PWA handoff (QR scan from kiosk)
	mux.HandleFunc("GET /wayfinder/pwa/{building_id}", s.handleWayfinderPWA)
	mux.HandleFunc("POST /wayfinder/pwa/{building_id}/route", s.handleComputeWayfinderRoute)

	// Triggers (HMAC-SHA256 replay-protected webhooks, HID local events, OASIS CAP 1.2)
	mux.HandleFunc("GET /api/v1/triggers", s.requirePermission(rbac.PermPlaylistsRead, s.handleListTriggerRules))
	mux.HandleFunc("POST /api/v1/triggers", s.requirePermission(rbac.PermPlaylistsWrite, s.handleCreateTriggerRule))
	mux.HandleFunc("PATCH /api/v1/triggers/{id}", s.requirePermission(rbac.PermPlaylistsWrite, s.handleToggleTriggerRule))
	mux.HandleFunc("POST /api/v1/triggers/{id}/test", s.requirePermission(rbac.PermPlaylistsWrite, s.handleTestFireTriggerRule))
	mux.HandleFunc("DELETE /api/v1/triggers/{id}", s.requirePermission(rbac.PermPlaylistsWrite, s.handleDeleteTriggerRule))
	mux.HandleFunc("POST /api/v1/triggers/{id}/fire", s.handleFireWebhookTrigger)
	mux.HandleFunc("POST /api/v1/triggers/hid", s.requireDevice(false, s.handleDeviceHIDTrigger))
	mux.HandleFunc("POST /api/v1/triggers/reset", s.requirePermission(rbac.PermPlaylistsWrite, s.handleResetTriggersAndCAP))

	mux.HandleFunc("GET /api/v1/cap/alerts", s.requirePermission(rbac.PermPlaylistsRead, s.handleListCAPAlerts))
	mux.HandleFunc("POST /api/v1/cap/ingest", s.requirePermission(rbac.PermPlaylistsWrite, s.handleIngestCAPAlert))

	// Open-Source Integrations
	mux.HandleFunc("GET /api/v1/integrations", s.requirePermission(rbac.PermPluginsManage, s.handleListIntegrations))
	mux.HandleFunc("POST /api/v1/integrations", s.requirePermission(rbac.PermPluginsManage, s.handleCreateIntegration))
	mux.HandleFunc("DELETE /api/v1/integrations/{id}", s.requirePermission(rbac.PermPluginsManage, s.handleDeleteIntegration))
	mux.HandleFunc("POST /api/v1/integrations/{id}/test", s.requirePermission(rbac.PermPluginsManage, s.handleTestIntegration))

	// Power Schedule & Bandwidth Policy
	mux.HandleFunc("GET /api/v1/devices/{id}/power-schedule", s.requirePermission(rbac.PermDevicesRead, s.handleGetDevicePowerSchedule))
	mux.HandleFunc("PUT /api/v1/devices/{id}/power-schedule", s.requirePermission(rbac.PermDevicesWrite, s.handleUpdateDevicePowerSchedule))
	mux.HandleFunc("GET /api/v1/device/power-schedule", s.requireDevice(false, s.handleDeviceSelfPowerSchedule))
	mux.HandleFunc("GET /api/v1/bandwidth/policy", s.requirePermission(rbac.PermWorkspaceManage, s.handleGetBandwidthPolicy))
	mux.HandleFunc("PUT /api/v1/bandwidth/policy", s.requirePermission(rbac.PermWorkspaceManage, s.handleUpdateBandwidthPolicy))

	// Prometheus Metrics
	mux.HandleFunc("GET /metrics", s.handlePrometheusMetrics)
}

func (s *Server) handleListWayfinderBuildings(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListWayfinderBuildings(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []db.WayfinderBuildingRecord{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleSaveWayfinderBuilding(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var graph wayfinder.Building
	if err := json.NewDecoder(r.Body).Decode(&graph); err != nil {
		writeError(w, http.StatusBadRequest, "invalid wayfinder building json")
		return
	}
	if strings.TrimSpace(graph.Name) == "" || len(graph.Floors) == 0 || len(graph.Nodes) == 0 {
		writeError(w, http.StatusBadRequest, "name, floors, and nodes required")
		return
	}
	rec := &db.WayfinderBuildingRecord{
		ID:            graph.ID,
		WorkspaceID:   claims.WorkspaceID,
		Name:          graph.Name,
		DefaultLocale: graph.DefaultLocale,
		Graph:         graph,
	}
	if err := s.repo.SaveWayfinderBuilding(r.Context(), rec); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if devs, dErr := s.repo.ListDevices(r.Context(), claims.WorkspaceID); dErr == nil {
		for _, d := range devs {
			if d.PairingStatus == "approved" {
				s.hub.SendToDevice(d.ID, "manifest_update", map[string]string{"wayfinder_building_id": rec.ID})
			}
		}
	}
	s.hub.BroadcastDashboard("wayfinder_updated", rec)
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleGetWayfinderBuilding(w http.ResponseWriter, r *http.Request) {
	rec, err := s.repo.GetWayfinderBuilding(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "building not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleUpdateWayfinderBuilding(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var graph wayfinder.Building
	if err := json.NewDecoder(r.Body).Decode(&graph); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	graph.ID = r.PathValue("id")
	rec := &db.WayfinderBuildingRecord{
		ID:            graph.ID,
		WorkspaceID:   claims.WorkspaceID,
		Name:          graph.Name,
		DefaultLocale: graph.DefaultLocale,
		Graph:         graph,
	}
	if err := s.repo.SaveWayfinderBuilding(r.Context(), rec); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if devs, dErr := s.repo.ListDevices(r.Context(), claims.WorkspaceID); dErr == nil {
		for _, d := range devs {
			if d.PairingStatus == "approved" {
				s.hub.SendToDevice(d.ID, "manifest_update", map[string]string{"wayfinder_building_id": rec.ID})
			}
		}
	}
	s.hub.BroadcastDashboard("wayfinder_updated", rec)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleDeleteWayfinderBuilding(w http.ResponseWriter, r *http.Request) {
	if err := s.repo.DeleteWayfinderBuilding(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleComputeWayfinderRoute(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		id = r.PathValue("building_id")
	}
	rec, err := s.repo.GetWayfinderBuilding(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "building not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req wayfinder.RouteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid route request json")
		return
	}
	res, err := wayfinder.FindRoute(rec.Graph, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	dest := req.ToPOIID
	if dest == "" {
		dest = req.ToNodeID
	}
	if dest != "" {
		devID := r.URL.Query().Get("device_id")
		if devID == "" {
			devID = "wayfinder-pwa"
		}
		_ = s.repo.InsertTouchInteractionsBatch(r.Context(), rec.WorkspaceID, []protocol.TouchInteractionRecord{{
			DeviceID:      devID,
			ZoneID:        "wayfinder",
			ContentID:     rec.ID,
			EventType:     "wayfinder_route",
			DeeplinkURI:   fmt.Sprintf("wayfinder://%s/%s", rec.ID, dest),
			OccurredAtUTC: time.Now().UTC().Format(time.RFC3339),
		}})
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleWayfinderPWA(w http.ResponseWriter, r *http.Request) {
	buildingID := r.PathValue("building_id")
	rec, err := s.repo.GetWayfinderBuilding(r.Context(), buildingID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	loc := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("locale")))
	if loc != "it" && loc != "en" && loc != "ar" {
		loc = strings.ToLower(strings.TrimSpace(rec.DefaultLocale))
	}
	if loc != "it" && loc != "en" && loc != "ar" {
		loc = "it"
	}
	dir := "ltr"
	if loc == "ar" {
		dir = "rtl"
	}
	fromParam := r.URL.Query().Get("from")
	toParam := r.URL.Query().Get("to")
	accParam := r.URL.Query().Get("accessible") == "true" || r.URL.Query().Get("accessible") == "1"
	graphJSON, _ := json.Marshal(rec.Graph)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="%s" dir="%s">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width,initial-scale=1" />
  <title>%s - WhySignage Wayfinder</title>
  <style>
    body{font-family:system-ui,sans-serif;background:#0f172a;color:#f8fafc;margin:0;padding:16px}
    .card{background:#1e293b;border-radius:12px;padding:16px;margin-bottom:12px;border:1px solid #334155}
    select,button{width:100%%;padding:10px;border-radius:8px;border:1px solid #475569;background:#0f172a;color:#f8fafc;margin-top:8px}
    button{background:#2563eb;border:none;font-weight:600;cursor:pointer}
    ol{padding-inline-start:20px;line-height:1.6}
    .badge{display:inline-block;padding:2px 8px;border-radius:999px;background:#0ea5e9;font-size:12px;margin-inline-end:6px}
  </style>
</head>
<body>
  <div class="card">
    <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap">
      <h2 style="margin:0">%s</h2>
      <select id="locSel" style="width:auto;margin-top:0">
        <option value="it">Italiano</option>
        <option value="en">English</option>
        <option value="ar">العربية</option>
      </select>
    </div>
    <span class="badge" style="margin-top:8px">WhySignage Mobile Wayfinder PWA</span>
    <label style="display:block;margin-top:10px"><span id="lblFrom">Partenza:</span> <select id="fromSel"></select></label>
    <label style="display:block;margin-top:8px"><span id="lblTo">Destinazione:</span> <select id="toSel"></select></label>
    <label style="display:flex;align-items:center;gap:8px;margin-top:10px">
      <input type="checkbox" id="accChk" style="width:auto" %s /> <span id="lblAcc">Percorso accessibile PMR / ascensori</span>
    </label>
    <button id="btnCompute" onclick="computeRoute()">Calcola Percorso</button>
  </div>
  <div id="result" class="card">Seleziona partenza e destinazione.</div>
  <script>
    const building = %s;
    const I18N = {
      it: { from: 'Partenza:', to: 'Destinazione:', acc: 'Percorso accessibile PMR / ascensori', btn: 'Calcola Percorso', empty: 'Seleziona partenza e destinazione.', dist: 'Distanza:', err: 'Nessun percorso disponibile' },
      en: { from: 'Start:', to: 'Destination:', acc: 'Accessible route (elevators/ramps)', btn: 'Find Route', empty: 'Select start and destination.', dist: 'Distance:', err: 'No route available' },
      ar: { from: 'نقطة البداية:', to: 'الوجهة:', acc: 'مسار ميسر لذوي الهمم', btn: 'حساب المسار', empty: 'اختر نقطة البداية والوجهة.', dist: 'المسافة:', err: 'لا يوجد مسار متاح' }
    };
    let activeLocale = %q;
    const locSel = document.getElementById('locSel');
    const fromSel = document.getElementById('fromSel');
    const toSel = document.getElementById('toSel');
    locSel.value = activeLocale;

    function populateSelectors() {
      const prevFrom = fromSel.value;
      const prevTo = toSel.value;
      fromSel.innerHTML = '';
      toSel.innerHTML = '';
      for (const n of building.nodes) {
        fromSel.add(new Option(n.label || n.id, n.id));
      }
      for (const p of building.pois) {
        const pname = (p.i18n_names && p.i18n_names[activeLocale]) || p.name;
        toSel.add(new Option(pname, p.node_id));
      }
      if (prevFrom) fromSel.value = prevFrom;
      if (prevTo) toSel.value = prevTo;
    }

    function applyLocale(nextLoc) {
      activeLocale = I18N[nextLoc] ? nextLoc : 'it';
      const dict = I18N[activeLocale];
      document.documentElement.lang = activeLocale;
      document.documentElement.dir = activeLocale === 'ar' ? 'rtl' : 'ltr';
      document.getElementById('lblFrom').textContent = dict.from;
      document.getElementById('lblTo').textContent = dict.to;
      document.getElementById('lblAcc').textContent = dict.acc;
      document.getElementById('btnCompute').textContent = dict.btn;
      document.getElementById('result').textContent = dict.empty;
      populateSelectors();
    }

    locSel.addEventListener('change', () => {
      applyLocale(locSel.value);
      if (fromSel.value && toSel.value) computeRoute();
    });

    applyLocale(activeLocale);
    if (%q) fromSel.value = %q;
    if (%q) toSel.value = %q;
    async function computeRoute() {
      const dict = I18N[activeLocale] || I18N.it;
      const resp = await fetch('/wayfinder/pwa/' + encodeURIComponent(building.id) + '/route', {
        method: 'POST',
        headers: {'Content-Type':'application/json'},
        body: JSON.stringify({from_node_id: fromSel.value, to_node_id: toSel.value, accessible_only: document.getElementById('accChk').checked, locale: activeLocale})
      });
      const data = await resp.json();
      const box = document.getElementById('result');
      if (!resp.ok) { box.textContent = data.error || dict.err; return; }
      box.innerHTML = '<strong>' + dict.dist + ' ' + data.total_distance_m + 'm (~' + data.estimated_walk_sec + 's)</strong><ol>' +
        data.steps.map(s => '<li>' + s.instruction + '</li>').join('') + '</ol>';
    }
    if (%q && %q) computeRoute();
  </script>
</body>
</html>`,
		html.EscapeString(loc),
		html.EscapeString(dir),
		html.EscapeString(rec.Name),
		html.EscapeString(rec.Name),
		map[bool]string{true: "checked", false: ""}[accParam],
		string(graphJSON),
		loc,
		fromParam, fromParam, toParam, toParam, fromParam, toParam,
	)
}

func (s *Server) handleListTriggerRules(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListTriggerRules(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []db.TriggerRule{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateTriggerRule(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req db.TriggerRule
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "trigger rule name required")
		return
	}
	req.WorkspaceID = claims.WorkspaceID
	req.Enabled = true
	if err := s.repo.SaveTriggerRule(r.Context(), &req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handleDeleteTriggerRule(w http.ResponseWriter, r *http.Request) {
	if err := s.repo.DeleteTriggerRule(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleToggleTriggerRule(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	rule, err := s.repo.GetTriggerRule(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "trigger rule not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rule.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := s.repo.UpdateTriggerRuleEnabled(r.Context(), rule.ID, req.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rule.Enabled = req.Enabled
	writeJSON(w, http.StatusOK, rule)
}

func (s *Server) handleTestFireTriggerRule(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	rule, err := s.repo.GetTriggerRule(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "trigger rule not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rule.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if !rule.Enabled {
		writeError(w, http.StatusForbidden, "trigger disabled")
		return
	}
	prio := protocol.PriorityTrigger
	if strings.EqualFold(rule.SourceType, "cap") || strings.EqualFold(rule.MediaType, "emergency") {
		prio = protocol.PriorityEmergency
	}
	now := time.Now().UTC()
	durSec := rule.DurationSec
	if durSec <= 0 {
		durSec = 60
	}
	ov := &db.ZoneOverride{
		WorkspaceID:     rule.WorkspaceID,
		Name:            "TEST TRIGGER: " + rule.Name,
		ZoneID:          rule.ZoneID,
		TargetDeviceIDs: rule.TargetDeviceIDs,
		MediaID:         rule.MediaID,
		MediaType:       rule.MediaType,
		URL:             rule.URL,
		StartTimeUTC:    now.Format(time.RFC3339),
		EndTimeUTC:      now.Add(time.Duration(durSec) * time.Second).Format(time.RFC3339),
		Priority:        prio,
		Enabled:         true,
	}
	if err := s.repo.SaveZoneOverride(r.Context(), ov); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: rule.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "TRIGGER_TEST_FIRED",
		TargetType:  "trigger",
		TargetID:    rule.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"override_id":%q,"source_type":%q}`, ov.ID, rule.SourceType),
	})
	s.notifyOverrideDevices(r.Context(), rule.WorkspaceID, ov.TargetDeviceIDs, ov.ID)
	s.hub.BroadcastDashboard("override_updated", ov)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":      "triggered",
		"override_id": ov.ID,
		"priority":    ov.Priority,
		"expires_at":  ov.EndTimeUTC,
	})
}

func (s *Server) handleFireWebhookTrigger(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rule, err := s.repo.GetTriggerRule(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "trigger rule not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !rule.Enabled {
		writeError(w, http.StatusForbidden, "trigger disabled")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed reading body")
		return
	}
	ts := r.Header.Get("X-WhySignage-Timestamp")
	nonce := r.Header.Get("X-WhySignage-Nonce")
	sig := r.Header.Get("X-WhySignage-Signature")

	if err := triggers.VerifySignedWebhook(rule.HMACSecret, ts, nonce, sig, body, time.Now().UTC(), 5*time.Minute); err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	fresh, err := s.repo.ConsumeReplayNonce(r.Context(), rule.ID+":"+nonce, 10*time.Minute)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !fresh {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "REPLAY_DETECTED"})
		return
	}

	now := time.Now().UTC()
	end := now.Add(time.Duration(rule.DurationSec) * time.Second)
	ov := &db.ZoneOverride{
		WorkspaceID:     rule.WorkspaceID,
		Name:            "TRIGGER: " + rule.Name,
		ZoneID:          rule.ZoneID,
		TargetDeviceIDs: rule.TargetDeviceIDs,
		MediaID:         rule.MediaID,
		MediaType:       rule.MediaType,
		URL:             rule.URL,
		StartTimeUTC:    now.Format(time.RFC3339),
		EndTimeUTC:      end.Format(time.RFC3339),
		Priority:        protocol.PriorityTrigger,
		Enabled:         true,
	}
	if err := s.repo.SaveZoneOverride(r.Context(), ov); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyOverrideDevices(r.Context(), rule.WorkspaceID, ov.TargetDeviceIDs, ov.ID)
	s.hub.BroadcastDashboard("override_updated", ov)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":      "triggered",
		"override_id": ov.ID,
		"priority":    ov.Priority,
		"expires_at":  ov.EndTimeUTC,
	})
}

func (s *Server) handleDeviceHIDTrigger(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	var req struct {
		Code string `json:"code"`
		Kind string `json:"kind"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Code) == "" {
		writeError(w, http.StatusBadRequest, "hid code required")
		return
	}
	rules, err := s.repo.ListTriggerRules(r.Context(), dev.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, rule := range rules {
		if rule.Enabled && rule.SourceType == "hid" && (rule.Name == req.Code || strings.Contains(rule.URL, req.Code)) {
			now := time.Now().UTC()
			ov := &db.ZoneOverride{
				WorkspaceID:     dev.WorkspaceID,
				Name:            "HID: " + rule.Name,
				ZoneID:          rule.ZoneID,
				TargetDeviceIDs: []string{dev.ID},
				MediaID:         rule.MediaID,
				MediaType:       rule.MediaType,
				URL:             rule.URL,
				StartTimeUTC:    now.Format(time.RFC3339),
				EndTimeUTC:      now.Add(time.Duration(rule.DurationSec) * time.Second).Format(time.RFC3339),
				Priority:        protocol.PriorityTrigger,
				Enabled:         true,
			}
			if err := s.repo.SaveZoneOverride(r.Context(), ov); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			s.notifyOverrideDevices(r.Context(), dev.WorkspaceID, ov.TargetDeviceIDs, ov.ID)
			s.hub.BroadcastDashboard("override_updated", ov)
			writeJSON(w, http.StatusAccepted, map[string]any{"matched": true, "override_id": ov.ID})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"matched": false, "code": req.Code})
}

func (s *Server) handleListCAPAlerts(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListCAPAlerts(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []db.CAPAlertRecord{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleIngestCAPAlert(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed reading CAP payload")
		return
	}
	alert, err := triggers.ParseCAP(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rec, err := s.repo.SaveCAPAlert(r.Context(), claims.WorkspaceID, alert, string(raw))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var ovID string
	if strings.EqualFold(alert.MsgType, "Cancel") {
		_ = s.repo.DeactivateCAPAndOverrides(r.Context(), claims.WorkspaceID, alert.Identifier)
		s.notifyOverrideDevices(r.Context(), claims.WorkspaceID, nil, alert.Identifier)
		s.hub.BroadcastDashboard("override_updated", map[string]string{"cancelled_identifier": alert.Identifier})
	} else if alert.IsEmergency() {
		now := time.Now().UTC()
		ov := &db.ZoneOverride{
			WorkspaceID:  claims.WorkspaceID,
			Name:         "CAP EMERGENCY: " + alert.Headline,
			ZoneID:       "*",
			MediaType:    "emergency",
			URL:          fmt.Sprintf("cap://%s?severity=%s", alert.Identifier, alert.Severity),
			StartTimeUTC: now.Format(time.RFC3339),
			EndTimeUTC:   now.Add(24 * time.Hour).Format(time.RFC3339),
			Priority:     protocol.PriorityEmergency,
			Enabled:      true,
		}
		if err := s.repo.SaveZoneOverride(r.Context(), ov); err == nil {
			ovID = ov.ID
			s.notifyOverrideDevices(r.Context(), claims.WorkspaceID, nil, ov.ID)
			s.hub.BroadcastDashboard("override_updated", ov)
			s.dispatchNotifications(claims.WorkspaceID, "emergency", map[string]any{
				"identifier":  alert.Identifier,
				"headline":    alert.Headline,
				"severity":    alert.Severity,
				"override_id": ov.ID,
			})
		}
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"alert":       rec,
		"emergency":   alert.IsEmergency(),
		"override_id": ovID,
	})
}

func (s *Server) handleResetTriggersAndCAP(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeactivateCAPAndOverrides(r.Context(), claims.WorkspaceID, ""); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyOverrideDevices(r.Context(), claims.WorkspaceID, nil, "cap-reset")
	s.hub.BroadcastDashboard("override_updated", map[string]string{"reset": "true"})
	writeJSON(w, http.StatusOK, map[string]string{"status": "reset"})
}

func (s *Server) handleListIntegrations(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListIntegrations(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []db.IntegrationRecord{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateIntegration(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req db.IntegrationRecord
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Kind) == "" || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "integration kind and name required")
		return
	}
	req.WorkspaceID = claims.WorkspaceID
	req.Enabled = true
	if err := s.repo.SaveIntegration(r.Context(), &req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handleDeleteIntegration(w http.ResponseWriter, r *http.Request) {
	if err := s.repo.DeleteIntegration(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTestIntegration(w http.ResponseWriter, r *http.Request) {
	rec, err := s.repo.GetIntegration(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "integration not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	strCfg := func(k string) string {
		if v, ok := rec.Config[k].(string); ok {
			return v
		}
		return ""
	}

	var result any
	var syncErr error
	switch rec.Kind {
	case "wordpress":
		result, syncErr = integrations.FetchWordPressPosts(r.Context(), nil, rec.BaseURL, 10)
	case "nextcloud":
		result, syncErr = integrations.ListNextcloudWebDAV(r.Context(), nil, rec.BaseURL, strCfg("username"), strCfg("password"))
	case "caldav":
		result, syncErr = integrations.FetchCalDAVEvents(r.Context(), nil, rec.BaseURL, strCfg("username"), strCfg("password"))
	case "grafana":
		uid := strCfg("dashboard_uid")
		if uid == "" {
			uid = "main"
		}
		var kioskURL string
		kioskURL, syncErr = integrations.BuildGrafanaKioskURL(rec.BaseURL, uid, strCfg("theme"), strCfg("refresh"))
		result = map[string]string{"kiosk_url": kioskURL}
	case "home_assistant":
		syncErr = integrations.SyncHomeAssistantMQTT(r.Context(), rec.BaseURL, strCfg("username"), strCfg("password"), strCfg("device_id"), rec.Name)
		result = map[string]string{"published": "homeassistant_discovery"}
	default:
		result = map[string]string{"status": "configured", "kind": rec.Kind}
	}

	if syncErr != nil {
		_ = s.repo.UpdateIntegrationSyncStatus(r.Context(), rec.ID, "error", syncErr.Error())
		writeJSON(w, http.StatusBadGateway, map[string]any{"status": "error", "error": syncErr.Error()})
		return
	}
	_ = s.repo.UpdateIntegrationSyncStatus(r.Context(), rec.ID, "ok", "")
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "result": result})
}

func (s *Server) handleGetDevicePowerSchedule(w http.ResponseWriter, r *http.Request) {
	raw, err := s.repo.GetDevicePowerSchedule(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

func (s *Server) handleUpdateDevicePowerSchedule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64*1024))
	if err != nil || !json.Valid(raw) {
		writeError(w, http.StatusBadRequest, "invalid schedule json")
		return
	}
	if err := s.repo.SaveDevicePowerSchedule(r.Context(), id, raw); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.SendToDevice(id, "manifest_update", map[string]string{"reason": "power_schedule_updated"})
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

func (s *Server) handleDeviceSelfPowerSchedule(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	raw, err := s.repo.GetDevicePowerSchedule(r.Context(), dev.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

func (s *Server) handleGetBandwidthPolicy(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	pol, err := s.repo.GetBandwidthPolicy(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pol)
}

func (s *Server) handleUpdateBandwidthPolicy(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var pol storage.DownloadWindowPolicy
	if err := json.NewDecoder(r.Body).Decode(&pol); err != nil {
		writeError(w, http.StatusBadRequest, "invalid bandwidth policy json")
		return
	}
	pol.TimeMode = protocol.NormalizeTimeMode(pol.TimeMode)
	if err := s.repo.SaveBandwidthPolicy(r.Context(), claims.WorkspaceID, pol); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyOverrideDevices(r.Context(), claims.WorkspaceID, nil, "bandwidth_policy_updated")
	writeJSON(w, http.StatusOK, pol)
}

func (s *Server) handlePrometheusMetrics(w http.ResponseWriter, r *http.Request) {
	m, err := s.repo.GetMetricsSnapshot(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = fmt.Fprintf(w,
		"# HELP whysignage_devices_total Total paired and pending devices\n"+
			"# TYPE whysignage_devices_total gauge\nwhysignage_devices_total %d\n"+
			"# HELP whysignage_devices_online Currently online devices\n"+
			"# TYPE whysignage_devices_online gauge\nwhysignage_devices_online %d\n"+
			"# HELP whysignage_media_assets_total Media blobs indexed in workspace\n"+
			"# TYPE whysignage_media_assets_total gauge\nwhysignage_media_assets_total %d\n"+
			"# HELP whysignage_active_overrides_total Enabled priority overrides\n"+
			"# TYPE whysignage_active_overrides_total gauge\nwhysignage_active_overrides_total %d\n"+
			"# HELP whysignage_cap_alerts_active Active OASIS CAP 1.2 alerts\n"+
			"# TYPE whysignage_cap_alerts_active gauge\nwhysignage_cap_alerts_active %d\n"+
			"# HELP whysignage_plugins_installed_total Enabled installed plugins\n"+
			"# TYPE whysignage_plugins_installed_total gauge\nwhysignage_plugins_installed_total %d\n"+
			"# HELP whysignage_proof_of_play_total Proof-of-Play events recorded\n"+
			"# TYPE whysignage_proof_of_play_total counter\nwhysignage_proof_of_play_total %d\n"+
			"# HELP whysignage_wayfinder_buildings_total Wayfinder buildings configured\n"+
			"# TYPE whysignage_wayfinder_buildings_total gauge\nwhysignage_wayfinder_buildings_total %d\n"+
			"# HELP whysignage_integrations_enabled_total Enabled open-source integrations\n"+
			"# TYPE whysignage_integrations_enabled_total gauge\nwhysignage_integrations_enabled_total %d\n",
		m.DevicesTotal, m.DevicesOnline, m.MediaAssetsTotal, m.ActiveOverrides,
		m.ActiveCAPAlerts, m.InstalledPlugins, m.ProofOfPlayTotal,
		m.WayfinderBuildings, m.IntegrationsEnabled,
	)
}
