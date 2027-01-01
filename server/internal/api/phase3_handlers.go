package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/qrcode"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/pkg/tagexpr"
	"github.com/whysignage/whysignage-core/pkg/wayfinder"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/integrations"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
	"github.com/whysignage/whysignage-core/server/internal/triggers"
)

func (s *Server) registerPhase3Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/screen-groups", s.requirePermission(rbac.PermTemplatesWrite, s.createScreenGroup))
	mux.HandleFunc("GET /api/v1/public/screen-groups/{group}", s.screenSelection)
	mux.HandleFunc("POST /api/v1/public/screen-groups/{group}", s.screenSelection)
	// Wayfinder multi-floor buildings & A* routing
	mux.HandleFunc("GET /api/v1/wayfinder/buildings", s.requirePermission(rbac.PermTemplatesRead, s.handleListWayfinderBuildings))
	mux.HandleFunc("POST /api/v1/wayfinder/buildings", s.requirePermission(rbac.PermTemplatesWrite, s.handleSaveWayfinderBuilding))
	mux.HandleFunc("GET /api/v1/wayfinder/buildings/{id}", s.requirePermission(rbac.PermTemplatesRead, s.handleGetWayfinderBuilding))
	mux.HandleFunc("PUT /api/v1/wayfinder/buildings/{id}", s.requirePermission(rbac.PermTemplatesWrite, s.handleUpdateWayfinderBuilding))
	mux.HandleFunc("DELETE /api/v1/wayfinder/buildings/{id}", s.requirePermission(rbac.PermTemplatesWrite, s.handleDeleteWayfinderBuilding))
	mux.HandleFunc("POST /api/v1/wayfinder/buildings/{id}/route", s.requirePermission(rbac.PermTemplatesRead, s.handleComputeWayfinderRoute))

	// Public Mobile Wayfinder PWA handoff (QR scan from kiosk) + offline manifest & SW
	mux.HandleFunc("GET /wayfinder/pwa/{building_id}", s.handleWayfinderPWA)
	mux.HandleFunc("GET /wayfinder/pwa/{building_id}/manifest.webmanifest", s.handleWayfinderPWAManifest)
	mux.HandleFunc("GET /wayfinder/pwa/sw.js", s.handleWayfinderPWASW)
	mux.HandleFunc("POST /wayfinder/pwa/{building_id}/route", s.handleComputeWayfinderRoute)
	mux.HandleFunc("GET /api/v1/public/wayfinder/{building_id}", s.handlePublicWayfinderBuilding)
	mux.HandleFunc("GET /api/v1/public/wayfinder/{building_id}/qr.svg", s.handlePublicWayfinderQR)
	mux.HandleFunc("GET /api/v1/device/wayfinder/{building_id}", s.requireDevice(false, s.handleDeviceWayfinderBuilding))

	// Scoped Trigger API Keys (v2.16) + public scoped HMAC webhook endpoint
	s.registerV216Routes(mux)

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
	mux.HandleFunc("POST /api/v1/integrations/{id}/sync-databound", s.requirePermission(rbac.PermPluginsManage, s.handleSyncIntegrationToDataBound))
	mux.HandleFunc("POST /api/v1/integrations/{id}/sync-media", s.requirePermission(rbac.PermMediaWrite, s.handleSyncNextcloudMedia))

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

var (
	svgDangerousTagsRe = regexp.MustCompile(`(?is)<\s*(script|iframe|object|embed)\b[^>]*>.*?<\s*/\s*(script|iframe|object|embed)\s*>|<\s*(script|iframe|object|embed)\b[^>]*/>`)
	svgEventAttrRe     = regexp.MustCompile(`(?is)\s+on[a-z]+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	svgJavascriptURIRe = regexp.MustCompile(`(?is)javascript\s*:`)
)

func sanitizeFloorSVG(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 524288 {
		return ""
	}
	const b64Prefix = "data:image/svg+xml;base64,"
	isDataURI := strings.HasPrefix(strings.ToLower(trimmed), b64Prefix)
	xmlStr := trimmed
	if isDataURI {
		decoded, err := base64.StdEncoding.DecodeString(trimmed[len(b64Prefix):])
		if err != nil {
			return ""
		}
		xmlStr = string(decoded)
	}
	if !strings.Contains(strings.ToLower(xmlStr), "<svg") {
		return ""
	}
	cleaned := svgDangerousTagsRe.ReplaceAllString(xmlStr, "")
	cleaned = svgEventAttrRe.ReplaceAllString(cleaned, "")
	cleaned = svgJavascriptURIRe.ReplaceAllString(cleaned, "blocked:")
	if isDataURI {
		return b64Prefix + base64.StdEncoding.EncodeToString([]byte(cleaned))
	}
	return cleaned
}

func sanitizeBuildingFloors(graph *wayfinder.Building) {
	for i := range graph.Floors {
		graph.Floors[i].SVGData = sanitizeFloorSVG(graph.Floors[i].SVGData)
	}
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
	sanitizeBuildingFloors(&graph)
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
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "wayfinder_updated", rec)
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleGetWayfinderBuilding(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	rec, err := s.repo.GetWayfinderBuilding(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "building not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleUpdateWayfinderBuilding(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetWayfinderBuilding(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "building not found")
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
	var graph wayfinder.Building
	if err := json.NewDecoder(r.Body).Decode(&graph); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	graph.ID = id
	sanitizeBuildingFloors(&graph)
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
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "wayfinder_updated", rec)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleDeleteWayfinderBuilding(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	rec, err := s.repo.GetWayfinderBuilding(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "building not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteWayfinderBuilding(r.Context(), id); err != nil {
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
	if claims, ok := r.Context().Value(ctxUserClaims).(*UserClaims); ok && claims != nil {
		if rec.WorkspaceID != claims.WorkspaceID {
			writeError(w, http.StatusForbidden, "forbidden workspace")
			return
		}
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

func (s *Server) handlePublicWayfinderBuilding(w http.ResponseWriter, r *http.Request) {
	buildingID := r.PathValue("building_id")
	rec, err := s.repo.GetWayfinderBuilding(r.Context(), buildingID)
	if errors.Is(err, db.ErrNotFound) || rec == nil {
		writeError(w, http.StatusNotFound, "building not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	writeJSON(w, http.StatusOK, rec.Graph)
}

func (s *Server) handleDeviceWayfinderBuilding(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	buildingID := r.PathValue("building_id")
	rec, err := s.repo.GetWayfinderBuilding(r.Context(), buildingID)
	if errors.Is(err, db.ErrNotFound) || rec == nil {
		writeError(w, http.StatusNotFound, "building not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec.WorkspaceID != dev.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	writeJSON(w, http.StatusOK, rec.Graph)
}

func (s *Server) handlePublicWayfinderQR(w http.ResponseWriter, r *http.Request) {
	buildingID := r.PathValue("building_id")
	rec, err := s.repo.GetWayfinderBuilding(r.Context(), buildingID)
	if errors.Is(err, db.ErrNotFound) || rec == nil {
		writeError(w, http.StatusNotFound, "building not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	q := url.Values{}
	if from := strings.TrimSpace(r.URL.Query().Get("from")); from != "" {
		q.Set("from", from)
	}
	if to := strings.TrimSpace(r.URL.Query().Get("to")); to != "" {
		q.Set("to", to)
	}
	if acc := strings.TrimSpace(r.URL.Query().Get("accessible")); acc == "true" || acc == "1" {
		q.Set("accessible", "true")
	}
	if loc, ok := normalizeSupportedLocale(r.URL.Query().Get("locale")); ok {
		q.Set("locale", loc)
	}
	targetURL := "/wayfinder/pwa/" + url.PathEscape(rec.ID)
	if encoded := q.Encode(); encoded != "" {
		targetURL += "?" + encoded
	}
	svg, err := qrcode.RenderSVG(targetURL, 2)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60")
	_, _ = io.WriteString(w, svg)
}

func (s *Server) handleWayfinderPWA(w http.ResponseWriter, r *http.Request) {
	buildingID := r.PathValue("building_id")
	rec, err := s.repo.GetWayfinderBuilding(r.Context(), buildingID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	loc, ok := normalizeSupportedLocale(r.URL.Query().Get("locale"))
	if !ok {
		loc, ok = normalizeSupportedLocale(rec.DefaultLocale)
	}
	if !ok {
		loc = "it"
	}
	dir := "ltr"
	if loc == "ar" || loc == "he" {
		dir = "rtl"
	}
	fromParam := r.URL.Query().Get("from")
	toParam := r.URL.Query().Get("to")
	accParam := r.URL.Query().Get("accessible") == "true" || r.URL.Query().Get("accessible") == "1"
	rawGraphJSON, _ := json.Marshal(rec.Graph)
	graphJSON := []byte(strings.ReplaceAll(strings.ReplaceAll(string(rawGraphJSON), "</", `<\/`), "\u2028", `\u2028`))

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="%s" dir="%s">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width,initial-scale=1" />
  <meta name="theme-color" content="#0284c7" />
  <link rel="manifest" href="/wayfinder/pwa/%s/manifest.webmanifest" />
  <title>%s - WhySignage Wayfinder</title>
  <style>
    body{font-family:system-ui,sans-serif;background:#0f172a;color:#f8fafc;margin:0;padding:16px}
    .card{background:#1e293b;border-radius:12px;padding:16px;margin-bottom:12px;border:1px solid #334155}
    select,button{width:100%%;padding:10px;border-radius:8px;border:1px solid #475569;background:#0f172a;color:#f8fafc;margin-top:8px}
    button{background:#2563eb;border:none;font-weight:600;cursor:pointer}
    ol{padding-inline-start:20px;line-height:1.6}
    .badge{display:inline-block;padding:2px 8px;border-radius:999px;background:#0ea5e9;font-size:12px;margin-inline-end:6px}
    .map-wrap{position:relative;width:100%%;aspect-ratio:16/10;background:#020617;border:1px solid #334155;border-radius:10px;overflow:hidden;margin-top:10px}
    .map-wrap img,.map-wrap svg{position:absolute;inset:0;width:100%%;height:100%%;object-fit:contain}
    .floor-tabs{display:flex;gap:6px;flex-wrap:wrap;margin-top:10px}
    .floor-tab{width:auto;padding:6px 10px;margin-top:0;font-size:12px;background:#0f172a;border:1px solid #475569}
    .floor-tab.active{background:#0284c7;border-color:#38bdf8}
  </style>
</head>
<body>
  <div class="card">
    <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap">
      <h2 style="margin:0">%s</h2>
      <select id="locSel" style="width:auto;margin-top:0">
        <option value="it">Italiano</option>
        <option value="en">English</option>
        <option value="es">Español</option>
        <option value="fr">Français</option>
        <option value="de">Deutsch</option>
        <option value="pt-PT">Português (PT)</option>
        <option value="pt-BR">Português (BR)</option>
        <option value="pl">Polski</option>
        <option value="ru">Русский</option>
        <option value="zh">中文</option>
        <option value="hi">हिन्दी</option>
        <option value="ja">日本語</option>
        <option value="ar">العربية</option>
        <option value="he">עברית</option>
      </select>
    </div>
    <span class="badge" style="margin-top:8px">WhySignage Mobile Wayfinder PWA</span>
    <label style="display:block;margin-top:10px"><span id="lblFrom">Partenza:</span> <select id="fromSel"></select></label>
    <label style="display:block;margin-top:8px"><span id="lblTo">Destinazione:</span> <select id="toSel"></select></label>
    <label style="display:flex;align-items:center;gap:8px;margin-top:10px">
      <input type="checkbox" id="accChk" style="width:auto" %s /> <span id="lblAcc">Percorso accessibile PMR / ascensori</span>
    </label>
    <button id="btnCompute" onclick="computeRoute()">Calcola Percorso</button>
    <div id="guide" hidden style="margin-top:14px;text-align:center;padding:12px;background:#020617;border-radius:14px">
      <div aria-live="polite">
        <strong id="guideTitle"></strong>
        <div id="guideArrow" style="font-size:38px;font-weight:bold;color:#38bdf8"></div>
        <div id="guideLine"></div>
        <small id="guideAccess"></small>
      </div>
      <progress id="guideProgress" style="width:100%%"></progress>
      <div style="display:flex;gap:8px"><button id="guideBack"></button><button id="guideNext"></button></div>
    </div>
    <div id="floorTabs" class="floor-tabs"></div>
    <div id="mapWrap" class="map-wrap">
      <img id="floorImg" alt="" style="display:none;opacity:0.72" />
      <svg id="routeOverlay" viewBox="0 0 60 40" preserveAspectRatio="xMidYMid meet"></svg>
    </div>
  </div>
  <div id="result" class="card">Seleziona partenza e destinazione.</div>
  <script>
    const building = %s;
    const I18N = {
      it: { from: 'Partenza:', to: 'Destinazione:', acc: 'Percorso accessibile PMR / ascensori', btn: 'Calcola Percorso', empty: 'Seleziona partenza e destinazione.', dist: 'Distanza:', err: 'Nessun percorso disponibile' },
      en: { from: 'Start:', to: 'Destination:', acc: 'Accessible route (elevators/ramps)', btn: 'Find Route', empty: 'Select start and destination.', dist: 'Distance:', err: 'No route available' },
      es: { from: 'Origen:', to: 'Destino:', acc: 'Ruta accesible (ascensores/rampas)', btn: 'Calcular Ruta', empty: 'Selecciona origen y destino.', dist: 'Distancia:', err: 'No hay ruta disponible' },
      fr: { from: 'Départ :', to: 'Destination :', acc: 'Itinéraire accessible (PMR / ascenseurs)', btn: 'Calculer l’itinéraire', empty: 'Sélectionnez un départ et une destination.', dist: 'Distance :', err: 'Aucun itinéraire disponible' },
      de: { from: 'Start:', to: 'Ziel:', acc: 'Barrierefreie Route (Aufzüge/Rampen)', btn: 'Route berechnen', empty: 'Start und Ziel auswählen.', dist: 'Entfernung:', err: 'Keine Route verfügbar' },
      'pt-PT': { from: 'Partida:', to: 'Destino:', acc: 'Percurso acessível (elevadores/rampas)', btn: 'Calcular Percurso', empty: 'Selecione partida e destino.', dist: 'Distância:', err: 'Nenhum percurso disponível' },
      'pt-BR': { from: 'Origem:', to: 'Destino:', acc: 'Rota acessível (elevadores/rampas)', btn: 'Calcular Rota', empty: 'Selecione origem e destino.', dist: 'Distância:', err: 'Nenhuma rota disponível' },
      pl: { from: 'Start:', to: 'Cel:', acc: 'Trasa dostępna (windy/podjazdy)', btn: 'Wyznacz trasę', empty: 'Wybierz punkt początkowy i docelowy.', dist: 'Dystans:', err: 'Brak dostępnej trasy' },
      ru: { from: 'Откуда:', to: 'Куда:', acc: 'Доступный маршрут (лифты/пандусы)', btn: 'Построить маршрут', empty: 'Выберите начальную и конечную точки.', dist: 'Расстояние:', err: 'Маршрут не найден' },
      zh: { from: '起点：', to: '终点：', acc: '无障碍路线（电梯/坡道）', btn: '规划路线', empty: '请选择起点和终点。', dist: '距离：', err: '暂无可用路线' },
      hi: { from: 'प्रारंभ:', to: 'गंतव्य:', acc: 'सुगम मार्ग (लिफ्ट/रैंप)', btn: 'मार्ग खोजें', empty: 'प्रारंभ और गंतव्य चुनें।', dist: 'दूरी:', err: 'कोई मार्ग उपलब्ध नहीं है' },
      ja: { from: '出発地:', to: '目的地:', acc: 'バリアフリー経路（エレベーター/スロープ）', btn: 'ルート検索', empty: '出発地と目的地を選択してください。', dist: '距離:', err: '利用可能なルートがありません' },
      ar: { from: 'نقطة البداية:', to: 'الوجهة:', acc: 'مسار ميسر لذوي الهمم', btn: 'حساب المسار', empty: 'اختر نقطة البداية والوجهة.', dist: 'المسافة:', err: 'لا يوجد مسار متاح' },
      he: { from: 'מוצא:', to: 'יעד:', acc: 'מסלול נגיש (מעליות ורמפות)', btn: 'חשב מסלול', empty: 'בחר מוצא ויעד.', dist: 'מרחק:', err: 'לא נמצא מסלול זמין' }
    };
    let activeLocale = %q;
    let activeFloorId = (building.floors && building.floors[0] && building.floors[0].id) || '';
    let lastRouteNodes = [];
    const locSel = document.getElementById('locSel');
    const fromSel = document.getElementById('fromSel');
    const toSel = document.getElementById('toSel');
    locSel.value = activeLocale;

    function renderFloorMap() {
      const floor = (building.floors || []).find(f => f.id === activeFloorId) || (building.floors || [])[0];
      if (!floor) return;
      const tabsEl = document.getElementById('floorTabs');
      tabsEl.innerHTML = '';
      for (const f of (building.floors || [])) {
        const b = document.createElement('button');
        b.type = 'button';
        b.className = 'floor-tab' + (f.id === floor.id ? ' active' : '');
        b.textContent = f.label || f.id;
        b.onclick = () => { activeFloorId = f.id; renderFloorMap(); };
        tabsEl.appendChild(b);
      }
      const imgEl = document.getElementById('floorImg');
      if (floor.svg_data) {
        const src = floor.svg_data.trim().startsWith('data:')
          ? floor.svg_data
          : 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(floor.svg_data);
        imgEl.src = src;
        imgEl.style.display = 'block';
      } else {
        imgEl.style.display = 'none';
      }
      const svgEl = document.getElementById('routeOverlay');
      svgEl.setAttribute('viewBox', '0 0 ' + (floor.width_m || 60) + ' ' + (floor.height_m || 40));
      const nodesMap = new Map((building.nodes || []).map(n => [n.id, n]));
      const routeSet = new Set(lastRouteNodes);
      const ns = 'http://www.w3.org/2000/svg';
      svgEl.innerHTML = '';
      for (const e of (building.edges || [])) {
        const u = nodesMap.get(e.from_node_id);
        const v = nodesMap.get(e.to_node_id);
        if (!u || !v || u.floor_id !== floor.id || v.floor_id !== floor.id) continue;
        const onRoute = routeSet.has(u.id) && routeSet.has(v.id) && Math.abs(lastRouteNodes.indexOf(u.id)-lastRouteNodes.indexOf(v.id))===1;
        const ln = document.createElementNS(ns, 'line');
        ln.setAttribute('x1', u.x); ln.setAttribute('y1', u.y);
        ln.setAttribute('x2', v.x); ln.setAttribute('y2', v.y);
        ln.setAttribute('stroke', onRoute ? '#38bdf8' : '#475569');
        ln.setAttribute('stroke-width', onRoute ? '0.9' : '0.4');
        svgEl.appendChild(ln);
      }
      for (const n of (building.nodes || [])) {
        if (n.floor_id !== floor.id) continue;
        const c = document.createElementNS(ns, 'circle');
        c.setAttribute('cx', n.x); c.setAttribute('cy', n.y);
        c.setAttribute('r', routeSet.has(n.id) ? '1.3' : '0.95');
        c.setAttribute('fill', n.kind === 'kiosk' ? '#22c55e' : n.kind === 'elevator' ? '#a855f7' : '#38bdf8');
        svgEl.appendChild(c);
      }
    }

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
      document.documentElement.dir = (activeLocale === 'ar' || activeLocale === 'he') ? 'rtl' : 'ltr';
      document.getElementById('lblFrom').textContent = dict.from;
      document.getElementById('lblTo').textContent = dict.to;
      document.getElementById('lblAcc').textContent = dict.acc;
      document.getElementById('btnCompute').textContent = dict.btn;
      document.getElementById('result').textContent = dict.empty;
      populateSelectors();
      renderFloorMap();
    }

    locSel.addEventListener('change', () => {
      applyLocale(locSel.value);
      if (fromSel.value && toSel.value) computeRoute();
    });

    applyLocale(activeLocale);
    if (%q) fromSel.value = %q;
    if (%q) toSel.value = %q;
    // Progress is explicitly confirmed by the visitor. No location tracking.
    function showGuide(data, accessible) {
      const guide = document.getElementById('guide')
      const nodes = new Map((building.nodes || []).map(n=>[n.id,n]))
      const steps = data.steps || []
      guide.hidden = !steps.length
      if (!steps.length) return
      let i=0
      const title=toSel.selectedOptions[0]?.textContent || ''
      const back = document.getElementById('guideBack')
      const next = document.getElementById('guideNext')
      const it = activeLocale==='it'
      back.textContent=it?'Indietro':'Back'
      function draw(){
        const step=steps[i]
        const remaining=steps.slice(i).reduce((sum,s)=>sum+Number(s.distance_m||0),0)
        const floor=step?.floor_id||steps[steps.length-1].to_floor_id
        if(floor){activeFloorId=floor;renderFloorMap()}
        let arrow='✓'
        if(step){
          const a=nodes.get(step.from_node_id),b=nodes.get(step.to_node_id)
          arrow='↑'
          if(a&&b&&a.floor_id!==b.floor_id)arrow='↕'
          else if(a&&b&&i>0){
            const prev=nodes.get(steps[i-1].from_node_id)
            if(prev&&prev.floor_id===a.floor_id){
              const angle=Math.atan2(b.y-a.y,b.x-a.x)-Math.atan2(a.y-prev.y,a.x-prev.x)
              if(Math.cos(angle)<-0.8)arrow='↶'
              else if(Math.abs(Math.sin(angle))>0.5)arrow=Math.sin(angle)>0?'→':'←'
            }
          }
        }
        document.getElementById('guideTitle').textContent=title
        document.getElementById('guideArrow').textContent=arrow+' '+Math.round(remaining)+' m'
        document.getElementById('guideLine').textContent=step?step.instruction:(it?'Sei arrivato':'Arrived')
        document.getElementById('guideAccess').textContent=accessible?I18N[activeLocale].acc:''
        const progress=document.getElementById('guideProgress')
        progress.max=steps.length;progress.value=i
        back.disabled=i===0
        next.textContent=step?(it?'Avanti':'Next'):(it?'Ricomincia':'Restart')
      }
      back.onclick=()=>{i=Math.max(0,i-1);draw()}
      next.onclick=()=>{i=i<steps.length?i+1:0;draw()}
      draw()
    }
    let requestNumber=0
    function resetGuide(){
      requestNumber++
      document.getElementById('guide').hidden=true
      document.getElementById('result').textContent=I18N[activeLocale].empty
      lastRouteNodes=[]
      renderFloorMap()
    }
    for(const input of [fromSel,toSel,document.getElementById('accChk')])input.addEventListener('change',resetGuide)
    async function computeRoute() {
      resetGuide()
      const current=requestNumber
      const dict = I18N[activeLocale] || I18N.it;
      const accessibleOnly = document.getElementById('accChk').checked;
      let data = null;
      let offlineMode = false;
      try {
        const resp = await fetch('/wayfinder/pwa/' + encodeURIComponent(building.id) + '/route', {
          method: 'POST',
          headers: {'Content-Type':'application/json'},
          body: JSON.stringify({from_node_id: fromSel.value, to_node_id: toSel.value, accessible_only: accessibleOnly, locale: activeLocale})
        });
        if (resp.ok) {
          data = await resp.json();
        } else {
          const errData = await resp.json().catch(() => ({}));
          if(current!==requestNumber)return
          document.getElementById('result').textContent = errData.error || dict.err;
          return;
        }
      } catch (_) {
        data = computeRouteOffline(fromSel.value, toSel.value, accessibleOnly);
        offlineMode = true;
      }
      if(current!==requestNumber)return
      const box = document.getElementById('result');
      if (!data) { box.textContent = dict.err; return; }
      lastRouteNodes = data.node_ids || [];
      if (data.floors_traversed && data.floors_traversed.length > 0) {
        activeFloorId = data.floors_traversed[0];
      }
      renderFloorMap();
      box.textContent = '';
      const hdr = document.createElement('strong');
      hdr.textContent = dict.dist + ' ' + data.total_distance_m + 'm (~' + data.estimated_walk_sec + 's)';
      box.appendChild(hdr);
      if (offlineMode) {
        const sp = document.createElement('span');
        sp.className = 'badge';
        sp.textContent = ' Offline';
        box.appendChild(sp);
      }
      const ol = document.createElement('ol');
      for (const s of (data.steps || [])) {
        const li = document.createElement('li');
        li.textContent = s.instruction || '';
        ol.appendChild(li);
      }
      box.appendChild(ol);
      showGuide(data,accessibleOnly)
    }
    function computeRouteOffline(fromId, toId, accessibleOnly) {
      const nodes = building.nodes || [];
      const edges = building.edges || [];
      const nodeMap = new Map(nodes.map(n => [n.id, n]));
      if (!nodeMap.has(fromId) || !nodeMap.has(toId)) return null;
      const adj = new Map();
      for (const e of edges) {
        if (accessibleOnly && !e.accessible) continue;
        if (!adj.has(e.from_node_id)) adj.set(e.from_node_id, []);
        adj.get(e.from_node_id).push({ to: e.to_node_id, w: e.distance_m || 1 });
        if (e.bidirectional) {
          if (!adj.has(e.to_node_id)) adj.set(e.to_node_id, []);
          adj.get(e.to_node_id).push({ to: e.from_node_id, w: e.distance_m || 1 });
        }
      }
      const heur = (aId, bId) => {
        const a = nodeMap.get(aId);
        const b = nodeMap.get(bId);
        if (!a || !b) return 0;
        return Math.hypot((a.x || 0) - (b.x || 0), (a.y || 0) - (b.y || 0));
      };
      const open = new Set([fromId]);
      const cameFrom = new Map();
      const gScore = new Map([[fromId, 0]]);
      const fScore = new Map([[fromId, heur(fromId, toId)]]);
      while (open.size > 0) {
        let cur = null;
        let bestF = Infinity;
        for (const id of open) {
          const f = fScore.get(id) ?? Infinity;
          if (f < bestF) { bestF = f; cur = id; }
        }
        if (cur === toId) {
          const path = [cur];
          while (cameFrom.has(cur)) {
            cur = cameFrom.get(cur);
            path.unshift(cur);
          }
          const floors = [];
          const steps = [];
          for (let i = 0; i < path.length; i++) {
            const nd = nodeMap.get(path[i]);
            if (nd && nd.floor_id && !floors.includes(nd.floor_id)) floors.push(nd.floor_id);
            if (i > 0) {
              const prev = nodeMap.get(path[i - 1]);
              const label = (nd && (nd.label || nd.id)) || path[i];
              const verb = prev && nd && prev.floor_id !== nd.floor_id ? '-> Piano ' + nd.floor_id + ': ' : '-> ';
              steps.push({ instruction: verb + label, from_node_id:prev.id,to_node_id:nd.id,floor_id:prev.floor_id,to_floor_id:nd.floor_id,distance_m:gScore.get(nd.id)-gScore.get(prev.id) });
            }
          }
          const dist = Math.round((gScore.get(toId) || 0) * 10) / 10;
          return {
            node_ids: path,
            floors_traversed: floors,
            total_distance_m: dist,
            estimated_walk_sec: Math.ceil(dist / 1.2),
            steps: steps
          };
        }
        open.delete(cur);
        for (const edge of (adj.get(cur) || [])) {
          if (accessibleOnly && nodeMap.get(edge.to) && !nodeMap.get(edge.to).accessible) continue;
          const tentative = (gScore.get(cur) ?? Infinity) + edge.w;
          if (tentative < (gScore.get(edge.to) ?? Infinity)) {
            cameFrom.set(edge.to, cur);
            gScore.set(edge.to, tentative);
            fScore.set(edge.to, tentative + heur(edge.to, toId));
            open.add(edge.to);
          }
        }
      }
      return null;
    }
    if (window.top===window && 'serviceWorker' in navigator) {
      navigator.serviceWorker.register('/wayfinder/pwa/sw.js').catch(() => {});
    }
    if (%q && %q) computeRoute();
  </script>
</body>
</html>`,
		html.EscapeString(loc),
		html.EscapeString(dir),
		html.EscapeString(rec.ID),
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
	if strings.TrimSpace(req.TargetTagExpr) != "" {
		if _, err := tagexpr.Parse(req.TargetTagExpr); err != nil {
			writeError(w, http.StatusBadRequest, "invalid target_tag_expr: "+err.Error())
			return
		}
	}
	if err := s.repo.SaveTriggerRule(r.Context(), &req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handleDeleteTriggerRule(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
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
	if rule.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteTriggerRule(r.Context(), id); err != nil {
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
		TargetTagExpr:   rule.TargetTagExpr,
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
	s.hub.BroadcastWorkspace(rule.WorkspaceID, "override_updated", ov)
	s.hub.BroadcastWorkspace(rule.WorkspaceID, "trigger_fired", map[string]any{
		"rule_id":     rule.ID,
		"name":        rule.Name,
		"source":      "manual_test",
		"override_id": ov.ID,
	})
	s.dispatchWASMPluginEvent(r.Context(), rule.WorkspaceID, "trigger_fired", map[string]any{
		"rule_id":     rule.ID,
		"name":        rule.Name,
		"source":      "manual_test",
		"override_id": ov.ID,
	})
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
		TargetTagExpr:   rule.TargetTagExpr,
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
	s.hub.BroadcastWorkspace(rule.WorkspaceID, "override_updated", ov)
	s.hub.BroadcastWorkspace(rule.WorkspaceID, "trigger_fired", map[string]any{
		"rule_id":     rule.ID,
		"name":        rule.Name,
		"source":      "webhook",
		"override_id": ov.ID,
	})
	s.dispatchWASMPluginEvent(r.Context(), rule.WorkspaceID, "trigger_fired", map[string]any{
		"rule_id":     rule.ID,
		"name":        rule.Name,
		"source":      "webhook",
		"override_id": ov.ID,
	})
	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":      "triggered",
		"override_id": ov.ID,
		"priority":    ov.Priority,
		"expires_at":  ov.EndTimeUTC,
	})
}

func (s *Server) triggerMatchesDevice(rule db.TriggerRule, dev *db.Device) bool {
	if dev == nil {
		return false
	}
	if len(rule.TargetDeviceIDs) > 0 && !containsStr(rule.TargetDeviceIDs, dev.ID) {
		return false
	}
	if strings.TrimSpace(rule.TargetTagExpr) != "" {
		matched, err := tagexpr.Matches(rule.TargetTagExpr, dev.Tags)
		if err != nil || !matched {
			return false
		}
	}
	return true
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
		if rule.Enabled && rule.SourceType == "hid" && (rule.Name == req.Code || strings.Contains(rule.URL, req.Code)) && s.triggerMatchesDevice(rule, dev) {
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
			s.hub.BroadcastWorkspace(dev.WorkspaceID, "override_updated", ov)
			s.hub.BroadcastWorkspace(dev.WorkspaceID, "trigger_fired", map[string]any{
				"rule_id":     rule.ID,
				"name":        rule.Name,
				"source":      "hid",
				"device_id":   dev.ID,
				"override_id": ov.ID,
			})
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
		s.hub.BroadcastWorkspace(claims.WorkspaceID, "override_updated", map[string]string{"cancelled_identifier": alert.Identifier})
		s.hub.BroadcastWorkspace(claims.WorkspaceID, "emergency_cleared", map[string]any{"identifier": alert.Identifier})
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
			s.hub.BroadcastWorkspace(claims.WorkspaceID, "override_updated", ov)
			s.hub.BroadcastWorkspace(claims.WorkspaceID, "emergency_alert", map[string]any{
				"identifier":  alert.Identifier,
				"headline":    alert.Headline,
				"severity":    alert.Severity,
				"override_id": ov.ID,
			})
			s.dispatchNotifications(claims.WorkspaceID, "emergency", map[string]any{
				"identifier":  alert.Identifier,
				"headline":    alert.Headline,
				"severity":    alert.Severity,
				"override_id": ov.ID,
			})
			s.dispatchWASMPluginEvent(r.Context(), claims.WorkspaceID, "emergency_alert", map[string]any{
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
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "override_updated", map[string]string{"reset": "true"})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "emergency_cleared", map[string]any{"reset": true})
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
	for i := range list {
		list[i].Config = redactSecretConfigMap(list[i].Config)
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
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	rec, err := s.repo.GetIntegration(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "integration not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteIntegration(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTestIntegration(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	rec, err := s.repo.GetIntegration(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "integration not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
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
		if syncErr == nil {
			healthURL := strings.TrimRight(rec.BaseURL, "/") + "/api/health"
			syncErr = checkHTTPHealthEndpoint(r.Context(), healthURL, strCfg("api_key"))
		}
		result = map[string]string{"kiosk_url": kioskURL}
	case "n8n":
		healthURL := strings.TrimRight(rec.BaseURL, "/") + "/healthz"
		syncErr = checkHTTPHealthEndpoint(r.Context(), healthURL, strCfg("api_key"))
		result = map[string]string{"health_url": healthURL, "status": "reachable"}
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

func checkHTTPHealthEndpoint(ctx context.Context, rawURL, apiKey string) error {
	cleanURL := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(cleanURL, "http://") && !strings.HasPrefix(cleanURL, "https://") {
		return errors.New("valid http(s) base_url is required")
	}
	allowPriv := netguard.AllowPrivateURLs()
	if err := netguard.ValidateURL(cleanURL, allowPriv); err != nil {
		return fmt.Errorf("blocked base_url: %w", err)
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, cleanURL, nil)
	if err != nil {
		return err
	}
	if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
		req.Header.Set("X-N8N-API-KEY", strings.TrimSpace(apiKey))
	}
	resp, err := netguard.NewHTTPClient(5*time.Second, allowPriv).Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("health check HTTP %d", resp.StatusCode)
	}
	return nil
}

func (s *Server) handleSyncIntegrationToDataBound(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	rec, err := s.repo.GetIntegration(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "integration not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}

	strCfg := func(k string) string {
		if v, ok := rec.Config[k].(string); ok {
			return v
		}
		return ""
	}

	var rows []map[string]any
	var syncErr error
	switch rec.Kind {
	case "wordpress":
		posts, err := integrations.FetchWordPressPosts(r.Context(), nil, rec.BaseURL, 20)
		syncErr = err
		for _, p := range posts {
			rows = append(rows, map[string]any{
				"title":   p.Title,
				"excerpt": p.Excerpt,
				"date":    p.Date,
				"link":    p.Link,
			})
		}
	case "caldav":
		events, err := integrations.FetchCalDAVEvents(r.Context(), nil, rec.BaseURL, strCfg("username"), strCfg("password"))
		syncErr = err
		for _, ev := range events {
			rows = append(rows, map[string]any{
				"summary":  ev.Summary,
				"start":    ev.Start,
				"end":      ev.End,
				"location": ev.Location,
			})
		}
	case "nextcloud":
		files, err := integrations.ListNextcloudWebDAV(r.Context(), nil, rec.BaseURL, strCfg("username"), strCfg("password"))
		syncErr = err
		for _, f := range files {
			rows = append(rows, map[string]any{
				"href":           f.Href,
				"content_type":   f.ContentType,
				"content_length": f.ContentLength,
				"etag":           f.ETag,
			})
		}
	case "grafana":
		uid := strCfg("dashboard_uid")
		if uid == "" {
			uid = "main"
		}
		var kioskURL string
		kioskURL, syncErr = integrations.BuildGrafanaKioskURL(rec.BaseURL, uid, strCfg("theme"), strCfg("refresh"))
		if syncErr == nil {
			rows = append(rows, map[string]any{
				"name":      rec.Name,
				"kiosk_url": kioskURL,
			})
		}
	default:
		writeError(w, http.StatusBadRequest, "integration kind does not support databound sync")
		return
	}

	if syncErr != nil {
		_ = s.repo.UpdateIntegrationSyncStatus(r.Context(), rec.ID, "error", syncErr.Error())
		writeJSON(w, http.StatusBadGateway, map[string]any{"status": "error", "error": syncErr.Error()})
		return
	}
	if rows == nil {
		rows = []map[string]any{}
	}
	rowsRaw, _ := json.Marshal(rows)

	targetName := "Sync: " + rec.Name
	existingSources, _ := s.repo.ListDataBoundSources(r.Context(), claims.WorkspaceID)
	var src *db.DataBoundSourceRecord
	for i := range existingSources {
		if existingSources[i].Name == targetName {
			sCopy := existingSources[i]
			src = &sCopy
			break
		}
	}
	if src == nil {
		src = &db.DataBoundSourceRecord{
			WorkspaceID:    claims.WorkspaceID,
			Name:           targetName,
			Kind:           "manual",
			URL:            rec.BaseURL,
			CachedRowsJSON: string(rowsRaw),
			LastSyncAt:     time.Now().UTC().Format(time.RFC3339),
		}
		if err := s.repo.SaveDataBoundSource(r.Context(), src); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		if err := s.repo.UpdateDataBoundCache(r.Context(), src.ID, string(rowsRaw), ""); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		src.CachedRowsJSON = string(rowsRaw)
	}

	_ = s.repo.UpdateIntegrationSyncStatus(r.Context(), rec.ID, "ok", "")
	s.notifyOverrideDevices(r.Context(), claims.WorkspaceID, nil, src.ID)
	s.hub.BroadcastDashboardPermission(claims.WorkspaceID, rbac.PermPlaylistsRead, "databound_updated", map[string]string{"source_id": src.ID})
	writeJSON(w, http.StatusOK, map[string]any{
		"source": src,
		"count":  len(rows),
		"rows":   rows,
	})
}

func (s *Server) handleGetDevicePowerSchedule(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	devID := r.PathValue("id")
	dev, err := s.repo.GetDevice(r.Context(), devID)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if dev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if !canAccessDeviceGroup(s.resolveUserAllowedGroups(r.Context(), r, claims), dev.GroupID) {
		writeError(w, http.StatusForbidden, "forbidden device group")
		return
	}
	raw, err := s.repo.GetDevicePowerSchedule(r.Context(), devID)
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
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	dev, err := s.repo.GetDevice(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if dev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if !canAccessDeviceGroup(s.resolveUserAllowedGroups(r.Context(), r, claims), dev.GroupID) {
		writeError(w, http.StatusForbidden, "forbidden device group")
		return
	}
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

func (s *Server) authorizeMetricsRequest(r *http.Request) bool {
	if expectedTok := strings.TrimSpace(os.Getenv("METRICS_TOKEN")); expectedTok != "" {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if auth == "Bearer "+expectedTok {
			return true
		}
		if claims, _, _ := s.authenticateUserRequest(r); claims != nil &&
			(claims.Role == "admin" || claims.Role == "super_admin") {
			return true
		}
		return false
	}
	if claims, _, _ := s.authenticateUserRequest(r); claims != nil {
		return true
	}
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func (s *Server) handlePrometheusMetrics(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeMetricsRequest(r) {
		writeError(w, http.StatusUnauthorized, "metrics endpoint requires bearer token, admin JWT, or loopback source")
		return
	}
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
			"# TYPE whysignage_integrations_enabled_total gauge\nwhysignage_integrations_enabled_total %d\n"+
			"# HELP whysignage_go_goroutines Current runtime goroutine count\n"+
			"# TYPE whysignage_go_goroutines gauge\nwhysignage_go_goroutines %d\n"+
			"# HELP whysignage_ws_connections_active Active WebSocket connections\n"+
			"# TYPE whysignage_ws_connections_active gauge\nwhysignage_ws_connections_active %d\n",
		m.DevicesTotal, m.DevicesOnline, m.MediaAssetsTotal, m.ActiveOverrides,
		m.ActiveCAPAlerts, m.InstalledPlugins, m.ProofOfPlayTotal,
		m.WayfinderBuildings, m.IntegrationsEnabled, runtime.NumGoroutine(), s.hub.ActiveConnectionCount(),
	)
}
