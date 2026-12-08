package api

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func haversineMeters(lat1, lon1, lat2, lon2 float64) float64 {
	const R = 6371000.0
	rad := math.Pi / 180.0
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * R * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func readGTFSCSVFromZip(zr *zip.Reader, target string) ([]map[string]string, error) {
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, target) || strings.HasSuffix(strings.ToLower(f.Name), "/"+strings.ToLower(target)) {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			cr := csv.NewReader(io.LimitReader(rc, 4<<20))
			records, err := cr.ReadAll()
			if err != nil || len(records) < 2 {
				return nil, err
			}
			hdr := records[0]
			for i := range hdr {
				hdr[i] = strings.TrimSpace(strings.TrimPrefix(hdr[i], "\ufeff"))
			}
			out := make([]map[string]string, 0, len(records)-1)
			for _, row := range records[1:] {
				m := make(map[string]string, len(hdr))
				for i, k := range hdr {
					if i < len(row) {
						m[k] = strings.TrimSpace(row[i])
					}
				}
				out = append(out, m)
			}
			return out, nil
		}
	}
	return nil, nil
}

// ParseGTFSStaticZIP parses stops.txt, routes.txt, trips.txt, stop_times.txt inside a GTFS ZIP archive
// and filters departures within board radius & walk time.
func ParseGTFSStaticZIP(rawZip []byte, b *db.AdvTransitBoard, now time.Time) ([]db.AdvTransitDeparture, int, error) {
	zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
	if err != nil {
		return nil, 0, err
	}
	stopsRows, _ := readGTFSCSVFromZip(zr, "stops.txt")
	routesRows, _ := readGTFSCSVFromZip(zr, "routes.txt")
	tripsRows, _ := readGTFSCSVFromZip(zr, "trips.txt")
	timesRows, _ := readGTFSCSVFromZip(zr, "stop_times.txt")

	matchedStops := map[string]string{}
	for _, s := range stopsRows {
		lat, err1 := strconv.ParseFloat(s["stop_lat"], 64)
		lon, err2 := strconv.ParseFloat(s["stop_lon"], 64)
		if err1 != nil || err2 != nil {
			continue
		}
		if b.RadiusMeters <= 0 || haversineMeters(b.Latitude, b.Longitude, lat, lon) <= float64(b.RadiusMeters) {
			matchedStops[s["stop_id"]] = s["stop_name"]
		}
	}
	routeByID := map[string]map[string]string{}
	for _, r := range routesRows {
		routeByID[r["route_id"]] = r
	}
	tripByID := map[string]map[string]string{}
	for _, t := range tripsRows {
		tripByID[t["trip_id"]] = t
	}
	lineFilter := map[string]bool{}
	for _, lf := range b.LineFilter {
		if x := strings.TrimSpace(lf); x != "" {
			lineFilter[strings.ToUpper(x)] = true
		}
	}

	nowMin := now.Hour()*60 + now.Minute()
	out := []db.AdvTransitDeparture{}
	for _, st := range timesRows {
		stopName, ok := matchedStops[st["stop_id"]]
		if !ok && len(matchedStops) > 0 {
			continue
		}
		if stopName == "" {
			stopName = st["stop_id"]
		}
		tr := tripByID[st["trip_id"]]
		rt := routeByID[tr["route_id"]]
		short := rt["route_short_name"]
		if short == "" {
			short = tr["route_id"]
		}
		if len(lineFilter) > 0 && !lineFilter[strings.ToUpper(short)] {
			continue
		}
		color := b.RouteColors[short]
		if color == "" && rt["route_color"] != "" {
			color = "#" + strings.TrimPrefix(rt["route_color"], "#")
		}
		if color == "" {
			color = "#2563eb"
		}
		dep := st["departure_time"]
		parts := strings.Split(dep, ":")
		minsAway := 5
		if len(parts) >= 2 {
			hh, _ := strconv.Atoi(parts[0])
			mm, _ := strconv.Atoi(parts[1])
			depMin := (hh%24)*60 + mm
			minsAway = depMin - nowMin
			if minsAway < -60 {
				minsAway += 24 * 60
			}
		}
		if minsAway < b.MinWalkMinutes {
			continue
		}
		out = append(out, db.AdvTransitDeparture{
			StopID:      st["stop_id"],
			StopName:    stopName,
			RouteShort:  short,
			RouteColor:  color,
			Headsign:    tr["trip_headsign"],
			Departure:   dep,
			MinutesAway: minsAway,
			Realtime:    false,
		})
		if b.MaxLines > 0 && len(out) >= b.MaxLines {
			break
		}
	}
	return out, len(matchedStops), nil
}

func (s *Server) handleListAdvTransit(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListAdvTransitBoards(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateAdvTransit(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "transit-departures:gtfs_standard") {
		return
	}
	var req db.AdvTransitBoard
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name required")
		return
	}
	if req.MultiStop || req.MaxLines > 8 || len(req.RouteColors) > 0 {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "transit-departures:multi_stop_and_alerts") {
			return
		}
	}
	req.WorkspaceID = claims.WorkspaceID
	req.PayloadSHA256 = sha256JSON(req.StaticFallback)
	if err := s.repo.CreateAdvTransitBoard(r.Context(), &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handleUpdateAdvTransit(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cur, err := s.repo.GetAdvTransitBoard(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "transit board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req db.AdvTransitBoard
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.MultiStop || req.MaxLines > 8 || len(req.RouteColors) > 0 {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "transit-departures:multi_stop_and_alerts") {
			return
		}
	}
	if req.Name != "" {
		cur.Name = req.Name
	}
	cur.GTFSStaticURL = req.GTFSStaticURL
	cur.GTFSRTURL = req.GTFSRTURL
	if req.Latitude != 0 || req.Longitude != 0 {
		cur.Latitude = req.Latitude
		cur.Longitude = req.Longitude
	}
	if req.RadiusMeters > 0 {
		cur.RadiusMeters = req.RadiusMeters
	}
	cur.MinWalkMinutes = req.MinWalkMinutes
	if req.MaxLines > 0 {
		cur.MaxLines = req.MaxLines
	}
	cur.MultiStop = req.MultiStop
	if req.LineFilter != nil {
		cur.LineFilter = req.LineFilter
	}
	if req.RouteColors != nil {
		cur.RouteColors = req.RouteColors
	}
	if req.Theme != "" {
		cur.Theme = req.Theme
	}
	if req.StaticFallback != nil {
		cur.StaticFallback = req.StaticFallback
	}
	cur.PayloadSHA256 = sha256JSON(cur.StaticFallback)
	if err := s.repo.UpdateAdvTransitBoard(r.Context(), cur); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleDeleteAdvTransit(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteAdvTransitBoard(r.Context(), claims.WorkspaceID, r.PathValue("id")); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "transit board not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleSyncAdvTransit(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "transit-departures:gtfs_standard") {
		return
	}
	b, err := s.repo.GetAdvTransitBoard(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "transit board not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	now := time.Now().UTC()
	stopsMatched := 0

	// 1. GTFS Static ZIP import if configured
	if strings.TrimSpace(b.GTFSStaticURL) != "" {
		rawZip, code, _, err := s.safeFetchURL(r.Context(), b.GTFSStaticURL, nil)
		if err != nil || code >= 400 {
			b.LastError = "static feed: " + fmtErrOrStatus(err, code)
		} else if deps, matched, err := ParseGTFSStaticZIP(rawZip, b, now); err == nil {
			b.StaticFallback = deps
			stopsMatched = matched
		} else {
			b.LastError = "gtfs zip parse: " + err.Error()
		}
	}

	// 2. GTFS-RT lightweight JSON/updates polling with automatic fallback to static timetable when RT fails
	snap := db.AdvTransitSnapshot{
		Mode:         "static_fallback",
		StopsMatched: stopsMatched,
		Alerts:       []string{},
		Departures:   append([]db.AdvTransitDeparture(nil), b.StaticFallback...),
		FetchedAt:    now.Format(time.RFC3339),
	}
	if strings.TrimSpace(b.GTFSRTURL) != "" {
		rawRT, code, _, err := s.safeFetchURL(r.Context(), b.GTFSRTURL, nil)
		if err == nil && code < 400 {
			var rtPayload struct {
				Alerts  []string `json:"alerts"`
				Updates []struct {
					StopID       string `json:"stop_id"`
					RouteShort   string `json:"route_short"`
					DelayMinutes int    `json:"delay_minutes"`
					MinutesAway  int    `json:"minutes_away"`
				} `json:"updates"`
			}
			if json.Unmarshal(rawRT, &rtPayload) == nil {
				snap.Mode = "realtime"
				if len(rtPayload.Alerts) > 0 {
					snap.Alerts = rtPayload.Alerts
				}
				delayMap := map[string]int{}
				for _, u := range rtPayload.Updates {
					delayMap[u.StopID+"|"+u.RouteShort] = u.DelayMinutes
				}
				for i := range snap.Departures {
					d := &snap.Departures[i]
					d.Realtime = true
					if dl, ok := delayMap[d.StopID+"|"+d.RouteShort]; ok {
						d.DelayMinutes = dl
					}
				}
				b.LastError = ""
			}
		} else {
			b.LastError = "realtime offline, serving cached GTFS static timetable"
		}
	}
	snap.PayloadSHA256 = sha256JSON(snap.Departures)
	b.CachedBoard = &snap
	b.PayloadSHA256 = snap.PayloadSHA256
	b.LastSyncedAt = snap.FetchedAt
	if err := s.repo.UpdateAdvTransitBoard(r.Context(), b); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) handlePublicAdvTransitBoard(w http.ResponseWriter, r *http.Request) {
	b, err := s.repo.GetAdvTransitBoardBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || b == nil {
		writeError(w, http.StatusNotFound, "transit board not found")
		return
	}
	snap := b.CachedBoard
	if snap == nil {
		snap = &db.AdvTransitSnapshot{
			Mode:          "static_fallback",
			Alerts:        []string{},
			Departures:    b.StaticFallback,
			FetchedAt:     b.LastSyncedAt,
			PayloadSHA256: b.PayloadSHA256,
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":           b.Name,
		"slug":           b.Slug,
		"theme":          b.Theme,
		"snapshot":       snap,
		"payload_sha256": b.PayloadSHA256,
	})
}
