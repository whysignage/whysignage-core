package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

// estimatePanelWatts approximates panel wattage from diagonal inches when exact panel wattage is not provided.
func estimatePanelWatts(inches int, custom float64) float64 {
	if custom > 0 {
		return custom
	}
	switch {
	case inches <= 32:
		return 35
	case inches <= 43:
		return 50
	case inches <= 55:
		return 65
	case inches <= 65:
		return 95
	case inches <= 75:
		return 135
	default:
		return 180
	}
}

func loadEcoTimezone(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	return time.UTC
}

// ComputeNOAAAstronomicalSunTimes calculates UTC sunrise/sunset instants around at's solar local date.
func ComputeNOAAAstronomicalSunTimes(lat, lon float64, at time.Time) (sunrise, sunset time.Time, polarDay, polarNight bool) {
	approxOffset := time.Duration(math.Round((lon/15.0)*3600.0)) * time.Second
	solarLocal := at.UTC().Add(approxOffset)
	baseMidnightUTC := time.Date(solarLocal.Year(), solarLocal.Month(), solarLocal.Day(), 0, 0, 0, 0, time.UTC)
	n := float64(solarLocal.YearDay())
	lngHour := lon / 15.0
	rad := math.Pi / 180.0

	calcEvent := func(isRise bool) (time.Time, bool, bool) {
		var t float64
		if isRise {
			t = n + ((6.0 - lngHour) / 24.0)
		} else {
			t = n + ((18.0 - lngHour) / 24.0)
		}
		M := (0.9856 * t) - 3.289
		L := M + (1.916 * math.Sin(M*rad)) + (0.020 * math.Sin(2*M*rad)) + 282.634
		L = math.Mod(L+360.0, 360.0)
		RA := (180.0 / math.Pi) * math.Atan(0.91764*math.Tan(L*rad))
		RA = math.Mod(RA+360.0, 360.0)
		Lquadrant := math.Floor(L/90.0) * 90.0
		RAquadrant := math.Floor(RA/90.0) * 90.0
		RA = (RA + (Lquadrant - RAquadrant)) / 15.0

		sinDec := 0.39782 * math.Sin(L*rad)
		cosDec := math.Cos(math.Asin(sinDec))
		zenith := 90.833
		cosH := (math.Cos(zenith*rad) - (sinDec * math.Sin(lat*rad))) / (cosDec * math.Cos(lat*rad))
		if cosH > 1 {
			return baseMidnightUTC, false, true
		}
		if cosH < -1 {
			return baseMidnightUTC, true, false
		}
		var H float64
		if isRise {
			H = 360.0 - (180.0/math.Pi)*math.Acos(cosH)
		} else {
			H = (180.0 / math.Pi) * math.Acos(cosH)
		}
		H /= 15.0
		T := H + RA - (0.06571 * t) - 6.622
		T = math.Mod(T+48.0, 24.0)
		utHours := T - lngHour
		ev := baseMidnightUTC.Add(time.Duration(math.Round(utHours*3600.0)) * time.Second)
		return ev, false, false
	}
	sr, pd1, pn1 := calcEvent(true)
	ss, pd2, pn2 := calcEvent(false)
	return sr, ss, pd1 || pd2, pn1 || pn2
}

func ecoSunDisplay(cfg db.AdvEcoPowerConfig, at time.Time) (srUTC, ssUTC, srLocal, ssLocal, tzName string) {
	loc := loadEcoTimezone(cfg.Timezone)
	tzName = loc.String()
	sr, ss, polarDay, polarNight := ComputeNOAAAstronomicalSunTimes(cfg.Latitude, cfg.Longitude, at)
	if polarNight {
		return "07:00", "07:00", "07:00", "07:00", tzName
	}
	if polarDay {
		return "00:00", "23:59", "00:00", "23:59", tzName
	}
	return sr.UTC().Format("15:04"), ss.UTC().Format("15:04"), sr.In(loc).Format("15:04"), ss.In(loc).Format("15:04"), tzName
}

// ComputeNOAAAstronomicalSun calculates approximate UTC sunrise & sunset ("HH:MM") for lat/lon on date.
func ComputeNOAAAstronomicalSun(lat, lon float64, day time.Time) (sunriseUTC string, sunsetUTC string) {
	sr, ss, polarDay, polarNight := ComputeNOAAAstronomicalSunTimes(lat, lon, day)
	if polarNight {
		return "07:00", "07:00"
	}
	if polarDay {
		return "00:00", "23:59"
	}
	return sr.UTC().Format("15:04"), ss.UTC().Format("15:04")
}

func (s *Server) handleListAdvEcoPower(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListAdvEcoPowerConfigs(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	now := time.Now().UTC()
	out := make([]map[string]any, 0, len(list))
	for _, cfg := range list {
		sr, ss, srLoc, ssLoc, tz := ecoSunDisplay(cfg, now)
		out = append(out, map[string]any{
			"config":        cfg,
			"timezone":      tz,
			"sunrise_utc":   sr,
			"sunset_utc":    ss,
			"sunrise_local": srLoc,
			"sunset_local":  ssLoc,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateAdvEcoPower(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "eco-power-cec:schedule_and_dimming") {
		return
	}
	var req db.AdvEcoPowerConfig
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name required")
		return
	}
	if tz := strings.TrimSpace(req.Timezone); tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			writeError(w, http.StatusBadRequest, "invalid IANA timezone")
			return
		}
		req.Timezone = tz
	} else {
		req.Timezone = "UTC"
	}
	req.WorkspaceID = claims.WorkspaceID
	req.PanelWattage = estimatePanelWatts(req.ScreenInches, req.PanelWattage)
	if !req.Enabled {
		req.Enabled = true
	}
	if err := s.repo.CreateAdvEcoPowerConfig(r.Context(), &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sr, ss, srLoc, ssLoc, tz := ecoSunDisplay(req, time.Now().UTC())
	writeJSON(w, http.StatusCreated, map[string]any{
		"config":        req,
		"timezone":      tz,
		"sunrise_utc":   sr,
		"sunset_utc":    ss,
		"sunrise_local": srLoc,
		"sunset_local":  ssLoc,
	})
}

func (s *Server) handleUpdateAdvEcoPower(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "eco-power-cec:schedule_and_dimming") {
		return
	}
	cur, err := s.repo.GetAdvEcoPowerConfig(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "eco power config not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req db.AdvEcoPowerConfig
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != "" {
		cur.Name = req.Name
	}
	if req.DeviceID != "" {
		cur.DeviceID = req.DeviceID
	}
	if req.OpenTime != "" {
		cur.OpenTime = req.OpenTime
	}
	if req.CloseTime != "" {
		cur.CloseTime = req.CloseTime
	}
	if tz := strings.TrimSpace(req.Timezone); tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			writeError(w, http.StatusBadRequest, "invalid IANA timezone")
			return
		}
		cur.Timezone = tz
	}
	if req.NightDimPct > 0 {
		cur.NightDimPct = req.NightDimPct
	}
	if req.ScreenInches > 0 {
		cur.ScreenInches = req.ScreenInches
	}
	if req.PanelWattage > 0 {
		cur.PanelWattage = req.PanelWattage
	} else {
		cur.PanelWattage = estimatePanelWatts(cur.ScreenInches, 0)
	}
	if req.Protocol != "" {
		cur.Protocol = req.Protocol
	}
	if req.KwhTariffEUR > 0 {
		cur.KwhTariffEUR = req.KwhTariffEUR
	}
	if req.CO2KgPerKwh > 0 {
		cur.CO2KgPerKwh = req.CO2KgPerKwh
	}
	cur.AutoSunsetDim = req.AutoSunsetDim
	cur.BlackoutFallback = req.BlackoutFallback
	cur.Enabled = req.Enabled
	if err := s.repo.UpdateAdvEcoPowerConfig(r.Context(), cur); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleDeleteAdvEcoPower(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteAdvEcoPowerConfig(r.Context(), claims.WorkspaceID, r.PathValue("id")); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "eco power config not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleApplyAdvEcoPower(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "eco-power-cec:schedule_and_dimming") {
		return
	}
	cfg, err := s.repo.GetAdvEcoPowerConfig(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "eco power config not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		Action        string `json:"action"` // power_off | power_on | dim
		BrightnessPct int    `json:"brightness_pct"`
		DeviceID      string `json:"device_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Action == "" {
		req.Action = "dim"
	}
	if req.BrightnessPct <= 0 && req.Action == "dim" {
		req.BrightnessPct = cfg.NightDimPct
	}
	if req.Action == "power_on" {
		req.BrightnessPct = 100
	}
	targetDevice := req.DeviceID
	if targetDevice == "" {
		targetDevice = cfg.DeviceID
	}

	// Inspect capability-aware fallback
	protoUsed := cfg.Protocol
	if protoUsed == "" || protoUsed == "auto" {
		protoUsed = "hdmi_cec"
	}
	fallback := false
	if targetDevice != "" && targetDevice != "*" {
		if dev, err := s.repo.GetDevice(r.Context(), targetDevice); err == nil && dev != nil && dev.WorkspaceID == claims.WorkspaceID {
			env := protocol.DefaultCapabilitiesForPlatform(dev.OSType)
			if dev.DeviceCapabilities != nil {
				env = *dev.DeviceCapabilities
			}
			if (req.Action == "power_off" || req.Action == "power_on") && !env.Capabilities.HDMICEC {
				protoUsed = "blackout_fallback"
				fallback = true
			} else if req.Action == "dim" && !env.Capabilities.DDCCI {
				protoUsed = "blackout_fallback"
				fallback = true
			}
		}
	}

	s.hub.BroadcastWorkspace(claims.WorkspaceID, "power_control", map[string]any{
		"config_id":      cfg.ID,
		"device_id":      targetDevice,
		"action":         req.Action,
		"protocol":       protoUsed,
		"brightness_pct": req.BrightnessPct,
		"fallback":       fallback,
	})
	_ = s.repo.InsertAdvEcoPowerLog(r.Context(), &db.AdvEcoPowerLog{
		WorkspaceID:     claims.WorkspaceID,
		ConfigID:        cfg.ID,
		DeviceID:        targetDevice,
		Action:          req.Action,
		ProtocolUsed:    protoUsed,
		BrightnessPct:   req.BrightnessPct,
		FallbackApplied: fallback,
		Notes:           "dispatched via dashboard",
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"dispatched":    true,
		"protocol_used": protoUsed,
		"fallback":      fallback,
		"brightness":    req.BrightnessPct,
	})
}

func (s *Server) handleRecordAdvEcoPower(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cfg, err := s.repo.GetAdvEcoPowerConfig(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "eco power config not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		DeviceID      string  `json:"device_id"`
		Action        string  `json:"action"`
		ProtocolUsed  string  `json:"protocol_used"`
		BrightnessPct int     `json:"brightness_pct"`
		DurationHours float64 `json:"duration_hours"`
		Fallback      bool    `json:"fallback_applied"`
		Notes         string  `json:"notes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.DurationHours <= 0 {
		writeError(w, http.StatusBadRequest, "duration_hours must be > 0")
		return
	}
	reductionFactor := 1.0
	if req.Action == "dim" {
		if req.BrightnessPct < 0 {
			req.BrightnessPct = 0
		}
		if req.BrightnessPct > 100 {
			req.BrightnessPct = 100
		}
		reductionFactor = float64(100-req.BrightnessPct) / 100.0
	}
	kwhSaved := (cfg.PanelWattage / 1000.0) * req.DurationHours * reductionFactor
	eurSaved := kwhSaved * cfg.KwhTariffEUR
	co2Saved := kwhSaved * cfg.CO2KgPerKwh

	logRec := &db.AdvEcoPowerLog{
		WorkspaceID:     claims.WorkspaceID,
		ConfigID:        cfg.ID,
		DeviceID:        req.DeviceID,
		Action:          req.Action,
		ProtocolUsed:    req.ProtocolUsed,
		BrightnessPct:   req.BrightnessPct,
		DurationHours:   req.DurationHours,
		KwhSaved:        math.Round(kwhSaved*10000) / 10000,
		EurSaved:        math.Round(eurSaved*10000) / 10000,
		CO2KgSaved:      math.Round(co2Saved*10000) / 10000,
		FallbackApplied: req.Fallback,
		Notes:           req.Notes,
	}
	if err := s.repo.InsertAdvEcoPowerLog(r.Context(), logRec); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, logRec)
}

func (s *Server) handleGetAdvEcoESGReport(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "eco-power-cec:esg_carbon_report") {
		return
	}
	sum, err := s.repo.GetAdvEcoESGSummary(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	logs, _ := s.repo.ListAdvEcoPowerLogs(r.Context(), claims.WorkspaceID, "", 100)
	writeJSON(w, http.StatusOK, map[string]any{
		"summary": sum,
		"logs":    logs,
	})
}

func (s *Server) handleGetAdvEcoESGCSV(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "eco-power-cec:esg_carbon_report") {
		return
	}
	logs, err := s.repo.ListAdvEcoPowerLogs(r.Context(), claims.WorkspaceID, "", 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="whysignage-esg-report.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"created_at", "config_id", "device_id", "action", "protocol_used", "brightness_pct", "duration_hours", "kwh_saved", "eur_saved", "co2_kg_saved"})
	for _, l := range logs {
		_ = cw.Write([]string{
			l.CreatedAt, l.ConfigID, l.DeviceID, l.Action, l.ProtocolUsed,
			fmt.Sprintf("%d", l.BrightnessPct),
			fmt.Sprintf("%.2f", l.DurationHours),
			fmt.Sprintf("%.4f", l.KwhSaved),
			fmt.Sprintf("%.4f", l.EurSaved),
			fmt.Sprintf("%.4f", l.CO2KgSaved),
		})
	}
	cw.Flush()
}

func evaluateEcoPowerDesiredState(cfg *db.AdvEcoPowerConfig, now time.Time) (action string, brightnessPct int, reason string) {
	if cfg == nil {
		return "power_on", 100, "default_active"
	}
	loc := loadEcoTimezone(cfg.Timezone)
	hhmm := now.In(loc).Format("15:04")
	openT := strings.TrimSpace(cfg.OpenTime)
	closeT := strings.TrimSpace(cfg.CloseTime)
	inOpenWindow := true
	if openT != "" && closeT != "" {
		if openT <= closeT {
			inOpenWindow = hhmm >= openT && hhmm < closeT
		} else {
			inOpenWindow = hhmm >= openT || hhmm < closeT
		}
	}
	if !inOpenWindow {
		return "power_off", 0, "outside_operating_schedule"
	}
	if cfg.AutoSunsetDim {
		sunrise, sunset, polarDay, polarNight := ComputeNOAAAstronomicalSunTimes(cfg.Latitude, cfg.Longitude, now)
		if polarNight || (!polarDay && (now.Before(sunrise) || !now.Before(sunset))) {
			dim := cfg.NightDimPct
			if dim <= 0 || dim >= 100 {
				dim = 30
			}
			return "dim", dim, "after_astronomical_sunset"
		}
	}
	return "power_on", 100, "daylight_open"
}

func (s *Server) handlePublicAdvEcoPowerStatus(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	cfg, err := s.repo.GetAdvEcoPowerConfigBySlug(r.Context(), slug)
	if err != nil || cfg == nil {
		writeError(w, http.StatusNotFound, "eco power config not found")
		return
	}
	now := time.Now().UTC()
	action, bright, reason := evaluateEcoPowerDesiredState(cfg, now)
	sunrise, sunset, srLocal, ssLocal, tzName := ecoSunDisplay(*cfg, now)
	mode := "active"
	if action == "power_off" {
		mode = "standby"
	} else if action == "dim" {
		mode = "dimmed"
	}
	local := now.In(loadEcoTimezone(cfg.Timezone))
	var month map[string]float64
	if m, err := s.repo.EcoMonth(r.Context(), cfg, local); err == nil {
		month = map[string]float64{"total_kwh_saved": m.TotalKwhSaved, "total_eur_saved": m.TotalEurSaved, "total_co2_kg_saved": m.TotalCO2Kg}
	}
	sum, _ := s.repo.GetAdvEcoESGSummary(r.Context(), cfg.WorkspaceID)
	var kwh, eur, co2 float64
	if sum != nil {
		kwh = sum.TotalKwhSaved
		eur = sum.TotalEurSaved
		co2 = sum.TotalCO2Kg
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":                  cfg.Name,
		"slug":                  cfg.Slug,
		"device_id":             cfg.DeviceID,
		"timezone":              tzName,
		"mode":                  mode,
		"action":                action,
		"reason":                reason,
		"target_brightness_pct": bright,
		"open_time":             cfg.OpenTime,
		"close_time":            cfg.CloseTime,
		"auto_sunset_dim":       cfg.AutoSunsetDim,
		"night_dim_pct":         cfg.NightDimPct,
		"panel_wattage":         cfg.PanelWattage,
		"protocol":              cfg.Protocol,
		"sunrise_utc":           sunrise,
		"sunset_utc":            sunset,
		"sunrise_local":         srLocal,
		"sunset_local":          ssLocal,
		"month":                 local.Format("2006-01"),
		"monthly":               month,
		"total_kwh_saved":       kwh,
		"total_eur_saved":       eur,
		"total_co2_kg_saved":    co2,
		"trees_equivalent":      math.Round((co2/21.77)*100) / 100,
	})
}

func pdfEscapeString(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 32 || r > 126 {
			b.WriteByte(' ')
			continue
		}
		if r == '\\' || r == '(' || r == ')' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func buildEcoESGPDF(sum *db.AdvEcoESGSummary, configs []db.AdvEcoPowerConfig, logs []db.AdvEcoPowerLog, generatedAt time.Time) []byte {
	lines := []string{
		"WhySignage Green Signage & ESG Carbon Savings Report",
		"Generated UTC: " + generatedAt.UTC().Format(time.RFC3339),
		"------------------------------------------------------------------------",
		fmt.Sprintf("Active Eco Profiles: %d | Logged Power Events: %d", sum.ConfigCount, sum.LogCount),
		fmt.Sprintf("Total Hours Reduced: %.2f h", sum.TotalHours),
		fmt.Sprintf("Total Energy Saved:  %.4f kWh", sum.TotalKwhSaved),
		fmt.Sprintf("Total Cost Avoided:  EUR %.2f", sum.TotalEurSaved),
		fmt.Sprintf("Total CO2 Avoided:   %.4f kg CO2 (~%.2f trees/yr)", sum.TotalCO2Kg, sum.TotalCO2Kg/21.77),
		"",
		"Configured Screen Profiles:",
	}
	for i, c := range configs {
		if i >= 12 {
			break
		}
		lines = append(lines, fmt.Sprintf("- %s (dev=%s, %.0fW, proto=%s, %s-%s, dim=%d%%)",
			c.Name, c.DeviceID, c.PanelWattage, c.Protocol, c.OpenTime, c.CloseTime, c.NightDimPct))
	}
	lines = append(lines, "", "Recent ESG Power Control Events:")
	for i, l := range logs {
		if i >= 22 {
			break
		}
		lines = append(lines, fmt.Sprintf("- %s | %s | dev=%s | %s | %.2fh | %.3fkWh | EUR %.2f",
			l.CreatedAt, l.Action, l.DeviceID, l.ProtocolUsed, l.DurationHours, l.KwhSaved, l.EurSaved))
	}

	var stream bytes.Buffer
	stream.WriteString("BT\n/F1 14 Tf\n50 760 Td\n")
	for idx, line := range lines {
		if idx == 1 {
			stream.WriteString("/F1 10 Tf\n")
		}
		if idx > 0 {
			stream.WriteString("0 -16 Td\n")
		}
		stream.WriteString("(" + pdfEscapeString(line) + ") Tj\n")
	}
	stream.WriteString("ET\n")

	contentBytes := stream.Bytes()
	objs := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>\nendobj\n",
		"4 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
		fmt.Sprintf("5 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n", len(contentBytes), contentBytes),
	}

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs)+1)
	for i, o := range objs {
		offsets[i+1] = pdf.Len()
		pdf.WriteString(o)
	}
	xrefOffset := pdf.Len()
	pdf.WriteString(fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", len(objs)+1))
	for i := 1; i <= len(objs); i++ {
		pdf.WriteString(fmt.Sprintf("%010d 00000 n \n", offsets[i]))
	}
	pdf.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xrefOffset))
	return pdf.Bytes()
}

func (s *Server) handleGetAdvEcoESGPDF(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "eco-power-cec:esg_carbon_report") {
		return
	}
	sum, err := s.repo.GetAdvEcoESGSummary(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	configs, _ := s.repo.ListAdvEcoPowerConfigs(r.Context(), claims.WorkspaceID)
	logs, _ := s.repo.ListAdvEcoPowerLogs(r.Context(), claims.WorkspaceID, "", 100)
	pdfBytes := buildEcoESGPDF(sum, configs, logs, time.Now().UTC())
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="whysignage-esg-report.pdf"`)
	_, _ = w.Write(pdfBytes)
}
