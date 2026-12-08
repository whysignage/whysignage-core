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

func gregorianEaster(year int) time.Time {
	a := year % 19
	b := year / 100
	c := year % 100
	d := b / 4
	e := b % 4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i := c / 4
	k := c % 4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := ((h + l - 7*m + 114) % 31) + 1
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

func nthWeekdayOfMonth(year int, month time.Month, wd time.Weekday, nth int) time.Time {
	d := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	offset := (int(wd) - int(d.Weekday()) + 7) % 7
	day := 1 + offset + (nth-1)*7
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func lastWeekdayOfMonth(year int, month time.Month, wd time.Weekday) time.Time {
	d := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC)
	offset := (int(d.Weekday()) - int(wd) + 7) % 7
	return d.AddDate(0, 0, -offset)
}

// ComputeNationalHolidays computes fixed and movable national public holidays (YYYY-MM-DD -> name) for supported countries.
func ComputeNationalHolidays(countryCode string, year int) map[string]string {
	cc := strings.ToUpper(strings.TrimSpace(countryCode))
	if cc == "" {
		cc = "IT"
	}
	holidays := map[string]string{
		fmt.Sprintf("%04d-01-01", year): "New Year's Day",
		fmt.Sprintf("%04d-12-25", year): "Christmas Day",
	}
	easter := gregorianEaster(year)
	easterMon := easter.AddDate(0, 0, 1).Format("2006-01-02")
	goodFri := easter.AddDate(0, 0, -2).Format("2006-01-02")
	ascension := easter.AddDate(0, 0, 39).Format("2006-01-02")
	whitMon := easter.AddDate(0, 0, 50).Format("2006-01-02")

	switch cc {
	case "IT":
		holidays[fmt.Sprintf("%04d-01-01", year)] = "Capodanno"
		holidays[fmt.Sprintf("%04d-01-06", year)] = "Epifania"
		holidays[easter.Format("2006-01-02")] = "Pasqua"
		holidays[easterMon] = "Lunedì dell'Angelo"
		holidays[fmt.Sprintf("%04d-04-25", year)] = "Festa della Liberazione"
		holidays[fmt.Sprintf("%04d-05-01", year)] = "Festa del Lavoro"
		holidays[fmt.Sprintf("%04d-06-02", year)] = "Festa della Repubblica"
		holidays[fmt.Sprintf("%04d-08-15", year)] = "Ferragosto"
		holidays[fmt.Sprintf("%04d-11-01", year)] = "Ognissanti"
		holidays[fmt.Sprintf("%04d-12-08", year)] = "Immacolata Concezione"
		holidays[fmt.Sprintf("%04d-12-25", year)] = "Natale"
		holidays[fmt.Sprintf("%04d-12-26", year)] = "Santo Stefano"
	case "US":
		holidays[nthWeekdayOfMonth(year, time.January, time.Monday, 3).Format("2006-01-02")] = "Martin Luther King Jr. Day"
		holidays[nthWeekdayOfMonth(year, time.February, time.Monday, 3).Format("2006-01-02")] = "Presidents' Day"
		holidays[lastWeekdayOfMonth(year, time.May, time.Monday).Format("2006-01-02")] = "Memorial Day"
		holidays[fmt.Sprintf("%04d-06-19", year)] = "Juneteenth"
		holidays[fmt.Sprintf("%04d-07-04", year)] = "Independence Day"
		holidays[nthWeekdayOfMonth(year, time.September, time.Monday, 1).Format("2006-01-02")] = "Labor Day"
		holidays[fmt.Sprintf("%04d-11-11", year)] = "Veterans Day"
		holidays[nthWeekdayOfMonth(year, time.November, time.Thursday, 4).Format("2006-01-02")] = "Thanksgiving"
	case "GB", "UK":
		holidays[goodFri] = "Good Friday"
		holidays[easterMon] = "Easter Monday"
		holidays[nthWeekdayOfMonth(year, time.May, time.Monday, 1).Format("2006-01-02")] = "Early May Bank Holiday"
		holidays[lastWeekdayOfMonth(year, time.May, time.Monday).Format("2006-01-02")] = "Spring Bank Holiday"
		holidays[lastWeekdayOfMonth(year, time.August, time.Monday).Format("2006-01-02")] = "Summer Bank Holiday"
		holidays[fmt.Sprintf("%04d-12-26", year)] = "Boxing Day"
	case "DE", "AT":
		holidays[goodFri] = "Karfreitag"
		holidays[easterMon] = "Ostermontag"
		holidays[fmt.Sprintf("%04d-05-01", year)] = "Tag der Arbeit"
		holidays[ascension] = "Christi Himmelfahrt"
		holidays[whitMon] = "Pfingstmontag"
		if cc == "DE" {
			holidays[fmt.Sprintf("%04d-10-03", year)] = "Tag der Deutschen Einheit"
		} else {
			holidays[fmt.Sprintf("%04d-10-26", year)] = "Nationalfeiertag"
		}
		holidays[fmt.Sprintf("%04d-12-26", year)] = "Zweiter Weihnachtsfeiertag"
	case "FR":
		holidays[easterMon] = "Lundi de Pâques"
		holidays[fmt.Sprintf("%04d-05-01", year)] = "Fête du Travail"
		holidays[fmt.Sprintf("%04d-05-08", year)] = "Victoire 1945"
		holidays[ascension] = "Ascension"
		holidays[whitMon] = "Lundi de Pentecôte"
		holidays[fmt.Sprintf("%04d-07-14", year)] = "Fête Nationale"
		holidays[fmt.Sprintf("%04d-08-15", year)] = "Assomption"
		holidays[fmt.Sprintf("%04d-11-01", year)] = "Toussaint"
		holidays[fmt.Sprintf("%04d-11-11", year)] = "Armistice"
	case "ES":
		holidays[fmt.Sprintf("%04d-01-06", year)] = "Epifanía del Señor"
		holidays[goodFri] = "Viernes Santo"
		holidays[fmt.Sprintf("%04d-05-01", year)] = "Día del Trabajo"
		holidays[fmt.Sprintf("%04d-08-15", year)] = "Asunción de la Virgen"
		holidays[fmt.Sprintf("%04d-10-12", year)] = "Fiesta Nacional"
		holidays[fmt.Sprintf("%04d-11-01", year)] = "Todos los Santos"
		holidays[fmt.Sprintf("%04d-12-06", year)] = "Día de la Constitución"
		holidays[fmt.Sprintf("%04d-12-08", year)] = "Inmaculada Concepción"
	case "PT", "BR":
		holidays[goodFri] = "Sexta-feira Santa"
		holidays[fmt.Sprintf("%04d-05-01", year)] = "Dia do Trabalhador"
		if cc == "PT" {
			holidays[fmt.Sprintf("%04d-04-25", year)] = "Dia da Liberdade"
			holidays[fmt.Sprintf("%04d-06-10", year)] = "Dia de Portugal"
			holidays[fmt.Sprintf("%04d-08-15", year)] = "Assunção de Nossa Senhora"
			holidays[fmt.Sprintf("%04d-12-08", year)] = "Imaculada Conceição"
		} else {
			holidays[fmt.Sprintf("%04d-09-07", year)] = "Independência do Brasil"
			holidays[fmt.Sprintf("%04d-10-12", year)] = "Nossa Senhora Aparecida"
			holidays[fmt.Sprintf("%04d-11-02", year)] = "Finados"
			holidays[fmt.Sprintf("%04d-11-15", year)] = "Proclamação da República"
		}
	case "CH", "NL", "BE", "PL":
		holidays[easterMon] = "Easter Monday"
		holidays[ascension] = "Ascension Day"
		holidays[whitMon] = "Whit Monday"
		holidays[fmt.Sprintf("%04d-05-01", year)] = "Labour Day"
		if cc == "PL" {
			holidays[fmt.Sprintf("%04d-01-06", year)] = "Święto Trzech Króli"
			holidays[fmt.Sprintf("%04d-05-03", year)] = "Święto Konstytucji 3 Maja"
			holidays[fmt.Sprintf("%04d-08-15", year)] = "Wniebowzięcie NMP"
			holidays[fmt.Sprintf("%04d-11-01", year)] = "Wszystkich Świętych"
			holidays[fmt.Sprintf("%04d-11-11", year)] = "Narodowe Święto Niepodległości"
			holidays[fmt.Sprintf("%04d-12-26", year)] = "Drugi dzień Bożego Narodzenia"
		}
	case "JP":
		// Christmas Day is not a national public holiday in Japan.
		delete(holidays, fmt.Sprintf("%04d-12-25", year))
		vernalDay := 20
		autumnalDay := 23
		if year >= 1980 && year <= 2099 {
			vernalDay = int(20.8431+0.242194*float64(year-1980)) - (year-1980)/4
			autumnalDay = int(23.2488+0.242194*float64(year-1980)) - (year-1980)/4
		}
		holidays[fmt.Sprintf("%04d-01-01", year)] = "元日"
		holidays[nthWeekdayOfMonth(year, time.January, time.Monday, 2).Format("2006-01-02")] = "成人の日"
		holidays[fmt.Sprintf("%04d-02-11", year)] = "建国記念の日"
		holidays[fmt.Sprintf("%04d-02-23", year)] = "天皇誕生日"
		holidays[fmt.Sprintf("%04d-03-%02d", year, vernalDay)] = "春分の日"
		holidays[fmt.Sprintf("%04d-04-29", year)] = "昭和の日"
		holidays[fmt.Sprintf("%04d-05-03", year)] = "憲法記念日"
		holidays[fmt.Sprintf("%04d-05-04", year)] = "みどりの日"
		holidays[fmt.Sprintf("%04d-05-05", year)] = "こどもの日"
		holidays[nthWeekdayOfMonth(year, time.July, time.Monday, 3).Format("2006-01-02")] = "海の日"
		holidays[fmt.Sprintf("%04d-08-11", year)] = "山の日"
		holidays[nthWeekdayOfMonth(year, time.September, time.Monday, 3).Format("2006-01-02")] = "敬老の日"
		holidays[fmt.Sprintf("%04d-09-%02d", year, autumnalDay)] = "秋分の日"
		holidays[nthWeekdayOfMonth(year, time.October, time.Monday, 2).Format("2006-01-02")] = "スポーツの日"
		holidays[fmt.Sprintf("%04d-11-03", year)] = "文化の日"
		holidays[fmt.Sprintf("%04d-11-23", year)] = "勤労感謝の日"
	}
	return holidays
}

func evaluateVenueOpenState(cfg *db.AdvHoursDutyConfig, at time.Time) (isOpen bool, dayKey string, slot db.AdvHoursDaySlot, reason string, holidayName string) {
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		loc = time.UTC
	}
	local := at.In(loc)
	dateStr := local.Format("2006-01-02")
	hhmm := local.Format("15:04")
	dayKey = strings.ToLower(local.Weekday().String()[:3])

	for _, c := range cfg.Closures {
		if strings.TrimSpace(c) == dateStr {
			return false, dayKey, db.AdvHoursDaySlot{Closed: true}, "extraordinary_closure", "Special Closure"
		}
	}
	autoHolidays := ComputeNationalHolidays(cfg.CountryCode, local.Year())
	for _, h := range cfg.Holidays {
		if strings.TrimSpace(h) == dateStr {
			name := autoHolidays[dateStr]
			if name == "" {
				name = "Public Holiday"
			}
			return false, dayKey, db.AdvHoursDaySlot{Closed: true}, "public_holiday", name
		}
	}
	if autoName, ok := autoHolidays[dateStr]; ok {
		return false, dayKey, db.AdvHoursDaySlot{Closed: true}, "public_holiday", autoName
	}
	slot, ok := cfg.WeeklyHours[dayKey]
	if !ok || slot.Closed || slot.Open == "" || slot.Close == "" {
		return false, dayKey, slot, "weekly_closed", ""
	}
	if hhmm >= slot.Open && hhmm < slot.Close {
		return true, dayKey, slot, "open_regular_hours", ""
	}
	return false, dayKey, slot, "outside_opening_hours", ""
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

func buildOfflineDutyQRPayload(venueName, address, phone, openHours string, lat, lon float64) (string, string) {
	cleanName := strings.TrimSpace(venueName)
	if cleanName == "" {
		cleanName = "On-Duty Location"
	}
	geoURI := ""
	if lat != 0 || lon != 0 {
		geoURI = fmt.Sprintf("geo:%.6f,%.6f?q=%.6f,%.6f(%s)", lat, lon, lat, lon, strings.ReplaceAll(cleanName, ")", ""))
	}
	var b strings.Builder
	b.WriteString("BEGIN:VCARD\nVERSION:3.0\n")
	b.WriteString("FN:" + cleanName + "\n")
	if strings.TrimSpace(phone) != "" {
		b.WriteString("TEL:" + strings.TrimSpace(phone) + "\n")
	}
	if strings.TrimSpace(address) != "" {
		b.WriteString("ADR:;;" + strings.TrimSpace(address) + ";;;;\n")
	}
	if lat != 0 || lon != 0 {
		b.WriteString(fmt.Sprintf("GEO:%.6f;%.6f\n", lat, lon))
	}
	if strings.TrimSpace(openHours) != "" {
		b.WriteString("NOTE:Hours " + strings.TrimSpace(openHours) + "\n")
	}
	b.WriteString("END:VCARD")
	return b.String(), geoURI
}

func (s *Server) handleListAdvHoursNationalHolidays(w http.ResponseWriter, r *http.Request) {
	country := strings.TrimSpace(r.URL.Query().Get("country"))
	if country == "" {
		country = "IT"
	}
	year := time.Now().UTC().Year()
	if yRaw := strings.TrimSpace(r.URL.Query().Get("year")); yRaw != "" {
		if y, err := strconv.Atoi(yRaw); err == nil && y >= 1970 && y <= 2100 {
			year = y
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"country_code": strings.ToUpper(country),
		"year":         year,
		"holidays":     ComputeNationalHolidays(country, year),
	})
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
	isOpen, dayKey, slot, reason, holidayName := evaluateVenueOpenState(cfg, now)
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		loc = time.UTC
	}
	localNow := now.In(loc)
	dateStr := localNow.Format("2006-01-02")

	allRosters, _ := s.repo.ListAdvHoursDutyRosters(r.Context(), cfg.ID)
	var activeDuty *db.AdvHoursDutyRosterEntry
	upcomingShifts := []db.AdvHoursDutyRosterEntry{}
	for _, entry := range allRosters {
		if entry.DutyDate == dateStr && activeDuty == nil {
			cp := entry
			activeDuty = &cp
		}
		if entry.DutyDate >= dateStr && len(upcomingShifts) < 14 {
			upcomingShifts = append(upcomingShifts, entry)
		}
	}
	if activeDuty == nil && cfg.FallbackVenueName != "" {
		activeDuty = &db.AdvHoursDutyRosterEntry{
			DutyDate:  dateStr,
			VenueName: cfg.FallbackVenueName,
			Address:   cfg.FallbackAddress,
			Latitude:  cfg.FallbackLat,
			Longitude: cfg.FallbackLon,
			OpenHours: "24h",
		}
	}
	navLat, navLon, navAddr, navName, navPhone, navHours := cfg.FallbackLat, cfg.FallbackLon, cfg.FallbackAddress, cfg.FallbackVenueName, "", ""
	if activeDuty != nil {
		if activeDuty.Latitude != 0 || activeDuty.Longitude != 0 {
			navLat = activeDuty.Latitude
			navLon = activeDuty.Longitude
		}
		if activeDuty.Address != "" {
			navAddr = activeDuty.Address
		}
		if activeDuty.VenueName != "" {
			navName = activeDuty.VenueName
		}
		navPhone = activeDuty.Phone
		navHours = activeDuty.OpenHours
	}
	navLinks := resolveDutyNavLinks(navLat, navLon, navAddr)
	qrSVG, _ := qrcode.RenderSVG(navLinks["google_maps"], 3)
	offlinePayload, geoURI := buildOfflineDutyQRPayload(navName, navAddr, navPhone, navHours, navLat, navLon)
	offlineQRSVG, _ := qrcode.RenderSVG(offlinePayload, 3)

	activePlaylistID := cfg.OpenPlaylistID
	if !isOpen {
		activePlaylistID = cfg.ClosedPlaylistID
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"name":               cfg.Name,
		"slug":               cfg.Slug,
		"country_code":       cfg.CountryCode,
		"local_time":         localNow.Format("15:04"),
		"local_date":         dateStr,
		"is_open":            isOpen,
		"mode":               map[bool]string{true: "open", false: "closed"}[isOpen],
		"reason":             reason,
		"holiday_name":       holidayName,
		"auto_holidays":      ComputeNationalHolidays(cfg.CountryCode, localNow.Year()),
		"day_key":            dayKey,
		"today_slot":         slot,
		"active_playlist_id": activePlaylistID,
		"closed_headline":    cfg.ClosedHeadline,
		"duty_venue":         activeDuty,
		"upcoming_shifts":    upcomingShifts,
		"navigation_urls":    navLinks,
		"geo_uri":            geoURI,
		"qr_svg":             qrSVG,
		"offline_qr_payload": offlinePayload,
		"offline_qr_svg":     offlineQRSVG,
		"payload_sha256":     cfg.PayloadSHA256,
	})
}

func (s *Server) handlePublicAdvHoursDutyQR(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.repo.GetAdvHoursDutyConfigBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || cfg == nil {
		writeError(w, http.StatusNotFound, "hours duty config not found")
		return
	}
	loc, lErr := time.LoadLocation(cfg.Timezone)
	if lErr != nil {
		loc = time.UTC
	}
	dateStr := time.Now().In(loc).Format("2006-01-02")
	lat, lon, addr, name, phone, hours := cfg.FallbackLat, cfg.FallbackLon, cfg.FallbackAddress, cfg.FallbackVenueName, "", ""
	if d, _ := s.repo.GetAdvHoursDutyForDate(r.Context(), cfg.ID, dateStr); d != nil {
		if d.Latitude != 0 || d.Longitude != 0 {
			lat, lon = d.Latitude, d.Longitude
		}
		if d.Address != "" {
			addr = d.Address
		}
		if d.VenueName != "" {
			name = d.VenueName
		}
		phone = d.Phone
		hours = d.OpenHours
	}
	payload := resolveDutyNavLinks(lat, lon, addr)["google_maps"]
	if r.URL.Query().Get("offline") == "1" {
		payload, _ = buildOfflineDutyQRPayload(name, addr, phone, hours, lat, lon)
	}
	svg, err := qrcode.RenderSVG(payload, 3)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	_, _ = io.WriteString(w, svg)
}
