package api

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/qrcode"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func evaluateVenueOpenState(cfg *db.AdvHoursDutyConfig, at time.Time) (isOpen bool, dayKey string, slot db.AdvHoursDaySlot, reason string) {
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		loc = time.UTC
	}
	local := at.In(loc)
	dateStr := local.Format("2006-01-02")
	hhmm := local.Format("15:04")

	for _, c := range cfg.Closures {
		if strings.TrimSpace(c) == dateStr {
			return false, strings.ToLower(local.Weekday().String()[:3]), db.AdvHoursDaySlot{Closed: true}, "extraordinary_closure"
		}
	}
	for _, h := range cfg.Holidays {
		if strings.TrimSpace(h) == dateStr {
			return false, strings.ToLower(local.Weekday().String()[:3]), db.AdvHoursDaySlot{Closed: true}, "public_holiday"
		}
	}
	dayKey = strings.ToLower(local.Weekday().String()[:3])
	slot, ok := cfg.WeeklyHours[dayKey]
	if !ok || slot.Closed || slot.Open == "" || slot.Close == "" {
		return false, dayKey, slot, "weekly_closed"
	}
	if hhmm >= slot.Open && hhmm < slot.Close {
		return true, dayKey, slot, "open_regular_hours"
	}
	return false, dayKey, slot, "outside_opening_hours"
}

func (s *Server) handleListAdvHoursDuty(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListAdvHoursDutyConfigs(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateAdvHoursDuty(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "smart-hours-duty:weekly_and_holidays") {
		return
	}
	var req db.AdvHoursDutyConfig
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name required")
		return
	}
	if strings.TrimSpace(req.DutyRosterURL) != "" {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "smart-hours-duty:duty_roster_sync") {
			return
		}
	}
	req.WorkspaceID = claims.WorkspaceID
	req.PayloadSHA256 = sha256JSON(req)
	if err := s.repo.CreateAdvHoursDutyConfig(r.Context(), &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handleUpdateAdvHoursDuty(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cur, err := s.repo.GetAdvHoursDutyConfig(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "hours duty config not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req db.AdvHoursDutyConfig
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.DutyRosterURL) != "" {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "smart-hours-duty:duty_roster_sync") {
			return
		}
	}
	if req.Name != "" {
		cur.Name = req.Name
	}
	if req.CountryCode != "" {
		cur.CountryCode = req.CountryCode
	}
	if req.Timezone != "" {
		cur.Timezone = req.Timezone
	}
	if len(req.WeeklyHours) > 0 {
		cur.WeeklyHours = req.WeeklyHours
	}
	if req.Holidays != nil {
		cur.Holidays = req.Holidays
	}
	if req.Closures != nil {
		cur.Closures = req.Closures
	}
	cur.OpenPlaylistID = req.OpenPlaylistID
	cur.ClosedPlaylistID = req.ClosedPlaylistID
	cur.FallbackVenueName = req.FallbackVenueName
	cur.FallbackAddress = req.FallbackAddress
	if req.FallbackLat != 0 || req.FallbackLon != 0 {
		cur.FallbackLat = req.FallbackLat
		cur.FallbackLon = req.FallbackLon
	}
	cur.DutyRosterURL = req.DutyRosterURL
	cur.ClosedHeadline = req.ClosedHeadline
	cur.PayloadSHA256 = sha256JSON(cur)
	if err := s.repo.UpdateAdvHoursDutyConfig(r.Context(), cur); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleDeleteAdvHoursDuty(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteAdvHoursDutyConfig(r.Context(), claims.WorkspaceID, r.PathValue("id")); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "hours duty config not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleImportAdvHoursDutyRoster(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "smart-hours-duty:duty_roster_sync") {
		return
	}
	cfg, err := s.repo.GetAdvHoursDutyConfig(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "hours duty config not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		CSVText string                       `json:"csv_text"`
		Entries []db.AdvHoursDutyRosterEntry `json:"entries"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	entries := req.Entries
	if strings.TrimSpace(req.CSVText) != "" {
		cr := csv.NewReader(strings.NewReader(req.CSVText))
		rows, err := cr.ReadAll()
		if err != nil || len(rows) < 2 {
			writeError(w, http.StatusBadRequest, "invalid csv roster")
			return
		}
		hdr := rows[0]
		idx := map[string]int{}
		for i, c := range hdr {
			idx[strings.ToLower(strings.TrimSpace(c))] = i
		}
		for _, row := range rows[1:] {
			get := func(k string) string {
				if p, ok := idx[k]; ok && p < len(row) {
					return strings.TrimSpace(row[p])
				}
				return ""
			}
			lat, _ := strconv.ParseFloat(get("latitude"), 64)
			lon, _ := strconv.ParseFloat(get("longitude"), 64)
			entries = append(entries, db.AdvHoursDutyRosterEntry{
				DutyDate:  get("duty_date"),
				VenueName: get("venue_name"),
				Address:   get("address"),
				Phone:     get("phone"),
				Latitude:  lat,
				Longitude: lon,
				OpenHours: get("open_hours"),
			})
		}
	}
	if len(entries) == 0 {
		writeError(w, http.StatusBadRequest, "entries or csv_text required")
		return
	}
	if err := s.repo.UpsertAdvHoursDutyRosters(r.Context(), claims.WorkspaceID, cfg.ID, entries); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	all, _ := s.repo.ListAdvHoursDutyRosters(r.Context(), cfg.ID)
	writeJSON(w, http.StatusOK, map[string]any{"imported": len(entries), "rosters": all})
}

func resolveDutyNavLinks(lat, lon float64, addr string) map[string]string {
	if lat != 0 || lon != 0 {
		return map[string]string{
			"google_maps":   fmt.Sprintf("https://www.google.com/maps/dir/?api=1&destination=%.6f,%.6f&travelmode=walking", lat, lon),
			"apple_maps":    fmt.Sprintf("https://maps.apple.com/?daddr=%.6f,%.6f&dirflg=w", lat, lon),
			"openstreetmap": fmt.Sprintf("https://www.openstreetmap.org/directions?to=%.6f%%2C%.6f", lat, lon),
		}
	}
	return map[string]string{
		"google_maps": "https://www.google.com/maps/search/?api=1&query=" + strings.ReplaceAll(addr, " ", "+"),
	}
}

func (s *Server) handlePublicAdvHoursDutyState(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.repo.GetAdvHoursDutyConfigBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || cfg == nil {
		writeError(w, http.StatusNotFound, "hours duty config not found")
		return
	}
	now := time.Now().UTC()
	if atParam := strings.TrimSpace(r.URL.Query().Get("at")); atParam != "" {
		if parsed, err := time.Parse(time.RFC3339, atParam); err == nil {
			now = parsed
		}
	}
	isOpen, dayKey, slot, reason := evaluateVenueOpenState(cfg, now)
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		loc = time.UTC
	}
	dateStr := now.In(loc).Format("2006-01-02")

	var activeDuty *db.AdvHoursDutyRosterEntry
	if d, _ := s.repo.GetAdvHoursDutyForDate(r.Context(), cfg.ID, dateStr); d != nil {
		activeDuty = d
	} else if cfg.FallbackVenueName != "" {
		activeDuty = &db.AdvHoursDutyRosterEntry{
			DutyDate:  dateStr,
			VenueName: cfg.FallbackVenueName,
			Address:   cfg.FallbackAddress,
			Latitude:  cfg.FallbackLat,
			Longitude: cfg.FallbackLon,
		}
	}
	navLat, navLon, navAddr := cfg.FallbackLat, cfg.FallbackLon, cfg.FallbackAddress
	if activeDuty != nil {
		if activeDuty.Latitude != 0 || activeDuty.Longitude != 0 {
			navLat = activeDuty.Latitude
			navLon = activeDuty.Longitude
		}
		if activeDuty.Address != "" {
			navAddr = activeDuty.Address
		}
	}
	navLinks := resolveDutyNavLinks(navLat, navLon, navAddr)
	qrSVG, _ := qrcode.RenderSVG(navLinks["google_maps"], 3)
	activePlaylistID := cfg.OpenPlaylistID
	if !isOpen {
		activePlaylistID = cfg.ClosedPlaylistID
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"name":               cfg.Name,
		"slug":               cfg.Slug,
		"is_open":            isOpen,
		"mode":               map[bool]string{true: "open", false: "closed"}[isOpen],
		"reason":             reason,
		"day_key":            dayKey,
		"today_slot":         slot,
		"active_playlist_id": activePlaylistID,
		"closed_headline":    cfg.ClosedHeadline,
		"duty_venue":         activeDuty,
		"navigation_urls":    navLinks,
		"qr_svg":             qrSVG,
		"payload_sha256":     cfg.PayloadSHA256,
	})
}

func (s *Server) handlePublicAdvHoursDutyQR(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.repo.GetAdvHoursDutyConfigBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || cfg == nil {
		writeError(w, http.StatusNotFound, "hours duty config not found")
		return
	}
	dateStr := time.Now().UTC().Format("2006-01-02")
	lat, lon, addr := cfg.FallbackLat, cfg.FallbackLon, cfg.FallbackAddress
	if d, _ := s.repo.GetAdvHoursDutyForDate(r.Context(), cfg.ID, dateStr); d != nil {
		if d.Latitude != 0 || d.Longitude != 0 {
			lat, lon = d.Latitude, d.Longitude
		}
		if d.Address != "" {
			addr = d.Address
		}
	}
	links := resolveDutyNavLinks(lat, lon, addr)
	svg, err := qrcode.RenderSVG(links["google_maps"], 3)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	_, _ = io.WriteString(w, svg)
}
