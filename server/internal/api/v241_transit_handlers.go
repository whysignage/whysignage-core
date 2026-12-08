package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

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

func activeGTFSServices(calRows, calDateRows []map[string]string, now time.Time) (hasCalendar bool, active map[string]bool) {
	if len(calRows) == 0 && len(calDateRows) == 0 {
		return false, nil
	}
	active = map[string]bool{}
	ymd := now.Format("20060102")
	weekdayCol := strings.ToLower(now.Weekday().String())

	for _, row := range calRows {
		sid := strings.TrimSpace(row["service_id"])
		if sid == "" {
			continue
		}
		startDate := strings.TrimSpace(row["start_date"])
		endDate := strings.TrimSpace(row["end_date"])
		if startDate != "" && ymd < startDate {
			continue
		}
		if endDate != "" && ymd > endDate {
			continue
		}
		if row[weekdayCol] == "1" {
			active[sid] = true
		}
	}
	for _, row := range calDateRows {
		if strings.TrimSpace(row["date"]) != ymd {
			continue
		}
		sid := strings.TrimSpace(row["service_id"])
		if sid == "" {
			continue
		}
		switch strings.TrimSpace(row["exception_type"]) {
		case "1":
			active[sid] = true
		case "2":
			delete(active, sid)
		}
	}
	return true, active
}

func loadGTFSLocation(tzName string, fallback *time.Location) *time.Location {
	tzName = strings.TrimSpace(tzName)
	if tzName != "" {
		if loc, err := time.LoadLocation(tzName); err == nil {
			return loc
		}
	}
	if fallback != nil {
		return fallback
	}
	return time.UTC
}

func gtfsServiceOrigin(day time.Time, loc *time.Location) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, loc).Add(-12 * time.Hour)
}

// ParseGTFSStaticZIP parses agency.txt, stops.txt, routes.txt, trips.txt, stop_times.txt, calendar.txt, and calendar_dates.txt
// inside a GTFS ZIP archive and filters active departures within board radius & walk time using the agency's local timezone.
func ParseGTFSStaticZIP(rawZip []byte, b *db.AdvTransitBoard, now time.Time) ([]db.AdvTransitDeparture, int, error) {
	zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
	if err != nil {
		return nil, 0, err
	}
	agencyRows, _ := readGTFSCSVFromZip(zr, "agency.txt")
	stopsRows, _ := readGTFSCSVFromZip(zr, "stops.txt")
	routesRows, _ := readGTFSCSVFromZip(zr, "routes.txt")
	tripsRows, _ := readGTFSCSVFromZip(zr, "trips.txt")
	timesRows, _ := readGTFSCSVFromZip(zr, "stop_times.txt")
	calRows, _ := readGTFSCSVFromZip(zr, "calendar.txt")
	calDateRows, _ := readGTFSCSVFromZip(zr, "calendar_dates.txt")

	agencyLocByID := map[string]*time.Location{}
	defaultBoardLoc := now.Location()
	if defaultBoardLoc == nil {
		defaultBoardLoc = time.UTC
	}
	foundDefaultAgencyTZ := false
	for _, row := range agencyRows {
		tz := strings.TrimSpace(row["agency_timezone"])
		if tz == "" {
			continue
		}
		loc := loadGTFSLocation(tz, defaultBoardLoc)
		if !foundDefaultAgencyTZ {
			defaultBoardLoc = loc
			foundDefaultAgencyTZ = true
		}
		if aid := strings.TrimSpace(row["agency_id"]); aid != "" {
			agencyLocByID[aid] = loc
		}
	}

	calCache := map[string]struct {
		hasCalendar bool
		active      map[string]bool
	}{}
	activeForLocalDate := func(dayLocal time.Time) (bool, map[string]bool) {
		key := dayLocal.Format("20060102")
		if cached, ok := calCache[key]; ok {
			return cached.hasCalendar, cached.active
		}
		hasCal, act := activeGTFSServices(calRows, calDateRows, dayLocal)
		calCache[key] = struct {
			hasCalendar bool
			active      map[string]bool
		}{hasCalendar: hasCal, active: act}
		return hasCal, act
	}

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

	out := []db.AdvTransitDeparture{}
	offsetDays := []int{-1, 0, 1}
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

		loc := defaultBoardLoc
		if aid := strings.TrimSpace(rt["agency_id"]); aid != "" {
			if al, ok := agencyLocByID[aid]; ok && al != nil {
				loc = al
			}
		}
		localNow := now.In(loc)
		todayLocal := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)

		dep := strings.TrimSpace(st["departure_time"])
		if dep == "" {
			dep = strings.TrimSpace(st["arrival_time"])
		}
		parts := strings.Split(dep, ":")
		minsAway := 5
		var depEpoch int64
		if len(parts) >= 2 {
			hh, errH := strconv.Atoi(parts[0])
			mm, errM := strconv.Atoi(parts[1])
			ss := 0
			if len(parts) >= 3 {
				ss, _ = strconv.Atoi(parts[2])
			}
			if errH != nil || errM != nil {
				continue
			}
			sid := strings.TrimSpace(tr["service_id"])
			matched := false
			for _, off := range offsetDays {
				candDay := todayLocal.AddDate(0, 0, off)
				hasCal, activeServices := activeForLocalDate(candDay)
				if hasCal && sid != "" && !activeServices[sid] {
					continue
				}
				origin := gtfsServiceOrigin(candDay, loc)
				depAt := origin.Add(time.Duration(hh)*time.Hour + time.Duration(mm)*time.Minute + time.Duration(ss)*time.Second)
				deltaMins := int(math.Round(depAt.Sub(localNow).Minutes()))
				if deltaMins >= -60 && deltaMins < 24*60 {
					minsAway = deltaMins
					depEpoch = depAt.UTC().Unix()
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		} else {
			continue
		}
		if minsAway < b.MinWalkMinutes {
			continue
		}
		out = append(out, db.AdvTransitDeparture{
			StopID:         st["stop_id"],
			StopName:       stopName,
			RouteShort:     short,
			RouteColor:     color,
			Headsign:       tr["trip_headsign"],
			Departure:      dep,
			DepartureEpoch: depEpoch,
			MinutesAway:    minsAway,
			Realtime:       false,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].MinutesAway < out[j].MinutesAway
	})
	if b.MaxLines > 0 && len(out) > b.MaxLines {
		out = out[:b.MaxLines]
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

type gtfsRTStopUpdate struct {
	StopID       string `json:"stop_id"`
	RouteShort   string `json:"route_short"`
	RouteID      string `json:"route_id"`
	DelayMinutes int    `json:"delay_minutes"`
	MinutesAway  int    `json:"minutes_away"`
	TimeEpoch    int64  `json:"time_epoch,omitempty"`
}

type gtfsRTDecoded struct {
	Alerts  []string
	Updates []gtfsRTStopUpdate
}

func pbReadVarint(buf []byte, off int) (uint64, int, bool) {
	v, n := binary.Uvarint(buf[off:])
	if n <= 0 {
		return 0, off, false
	}
	return v, off + n, true
}

func pbSkipField(buf []byte, off int, wireType uint64) (int, bool) {
	switch wireType {
	case 0:
		_, next, ok := pbReadVarint(buf, off)
		return next, ok
	case 1:
		if off+8 > len(buf) {
			return off, false
		}
		return off + 8, true
	case 2:
		l, p, ok := pbReadVarint(buf, off)
		if !ok || l > uint64(len(buf)-p) {
			return off, false
		}
		return p + int(l), true
	case 5:
		if off+4 > len(buf) {
			return off, false
		}
		return off + 4, true
	default:
		return off, false
	}
}

func pbReadBytes(buf []byte, off int) ([]byte, int, bool) {
	l, p, ok := pbReadVarint(buf, off)
	if !ok || l > uint64(len(buf)-p) {
		return nil, off, false
	}
	return buf[p : p+int(l)], p + int(l), true
}

func pbIterFields(msg []byte, fn func(fieldNum uint64, wireType uint64, off int) (next int, ok bool)) error {
	off := 0
	for off < len(msg) {
		tag, next, ok := pbReadVarint(msg, off)
		if !ok {
			return errors.New("invalid protobuf tag")
		}
		fieldNum := tag >> 3
		wireType := tag & 0x07
		if fieldNum == 0 {
			return errors.New("zero protobuf field number")
		}
		afterVal, handled := fn(fieldNum, wireType, next)
		if !handled {
			skipped, okSkip := pbSkipField(msg, next, wireType)
			if !okSkip {
				return errors.New("invalid protobuf field")
			}
			off = skipped
		} else {
			off = afterVal
		}
	}
	return nil
}

func pbExtractTranslatedText(msg []byte) string {
	var firstText string
	_ = pbIterFields(msg, func(fieldNum, wireType uint64, off int) (int, bool) {
		if fieldNum == 1 && wireType == 2 {
			trBytes, next, ok := pbReadBytes(msg, off)
			if !ok {
				return off, false
			}
			_ = pbIterFields(trBytes, func(fn2, wt2 uint64, o2 int) (int, bool) {
				if fn2 == 1 && wt2 == 2 {
					txt, n2, ok2 := pbReadBytes(trBytes, o2)
					if ok2 && firstText == "" {
						firstText = strings.TrimSpace(string(txt))
					}
					return n2, ok2
				}
				return o2, false
			})
			return next, true
		}
		return off, false
	})
	return firstText
}

// ParseGTFSRTFeedMessage decodes a binary GTFS-Realtime Protobuf FeedMessage payload (TripUpdate + Alert).
func ParseGTFSRTFeedMessage(raw []byte) (*gtfsRTDecoded, error) {
	if len(raw) == 0 {
		return nil, errors.New("empty protobuf payload")
	}
	out := &gtfsRTDecoded{Alerts: []string{}, Updates: []gtfsRTStopUpdate{}}
	seenAlerts := map[string]bool{}
	var hasHeader bool
	err := pbIterFields(raw, func(fieldNum, wireType uint64, off int) (int, bool) {
		if fieldNum == 1 && wireType == 2 {
			_, next, ok := pbReadBytes(raw, off)
			if ok {
				hasHeader = true
			}
			return next, ok
		}
		if fieldNum == 2 && wireType == 2 {
			entBytes, next, ok := pbReadBytes(raw, off)
			if !ok {
				return off, false
			}
			_ = pbIterFields(entBytes, func(efn, ewt uint64, eoff int) (int, bool) {
				switch efn {
				case 3: // TripUpdate
					if ewt != 2 {
						return eoff, false
					}
					tuBytes, nTu, okTu := pbReadBytes(entBytes, eoff)
					if !okTu {
						return eoff, false
					}
					var routeID string
					var tripDelaySec int64
					var stopUpdates []gtfsRTStopUpdate
					_ = pbIterFields(tuBytes, func(tfn, twt uint64, toff int) (int, bool) {
						switch tfn {
						case 1: // TripDescriptor
							tdBytes, nTd, okTd := pbReadBytes(tuBytes, toff)
							if !okTd {
								return toff, false
							}
							_ = pbIterFields(tdBytes, func(dfn, dwt uint64, doff int) (int, bool) {
								if dfn == 5 && dwt == 2 { // route_id
									rb, nR, okR := pbReadBytes(tdBytes, doff)
									if okR {
										routeID = string(rb)
									}
									return nR, okR
								}
								return doff, false
							})
							return nTd, true
						case 2: // StopTimeUpdate
							stuBytes, nStu, okStu := pbReadBytes(tuBytes, toff)
							if !okStu {
								return toff, false
							}
							var u gtfsRTStopUpdate
							var delaySec int64
							hasDelay := false
							_ = pbIterFields(stuBytes, func(sfn, swt uint64, soff int) (int, bool) {
								switch sfn {
								case 4: // stop_id
									sb, nS, okS := pbReadBytes(stuBytes, soff)
									if okS {
										u.StopID = string(sb)
									}
									return nS, okS
								case 2, 3: // arrival / departure StopTimeEvent
									evBytes, nE, okE := pbReadBytes(stuBytes, soff)
									if !okE {
										return soff, false
									}
									_ = pbIterFields(evBytes, func(evfn, evwt uint64, evoff int) (int, bool) {
										if evfn == 1 && evwt == 0 {
											d, nD, okD := pbReadVarint(evBytes, evoff)
											if okD {
												delaySec = int64(int32(d))
												hasDelay = true
											}
											return nD, okD
										}
										if evfn == 2 && evwt == 0 {
											ts, nT, okT := pbReadVarint(evBytes, evoff)
											if okT && u.TimeEpoch == 0 {
												u.TimeEpoch = int64(ts)
											}
											return nT, okT
										}
										return evoff, false
									})
									return nE, true
								}
								return soff, false
							})
							if hasDelay {
								u.DelayMinutes = int(math.Round(float64(delaySec) / 60.0))
							}
							stopUpdates = append(stopUpdates, u)
							return nStu, true
						case 4: // delay (int32)
							if twt == 0 {
								d, nD, okD := pbReadVarint(tuBytes, toff)
								if okD {
									tripDelaySec = int64(int32(d))
								}
								return nD, okD
							}
						}
						return toff, false
					})
					if len(stopUpdates) == 0 && routeID != "" {
						out.Updates = append(out.Updates, gtfsRTStopUpdate{
							RouteID:      routeID,
							RouteShort:   routeID,
							DelayMinutes: int(math.Round(float64(tripDelaySec) / 60.0)),
						})
					} else {
						for i := range stopUpdates {
							stopUpdates[i].RouteID = routeID
							stopUpdates[i].RouteShort = routeID
							if stopUpdates[i].DelayMinutes == 0 && tripDelaySec != 0 {
								stopUpdates[i].DelayMinutes = int(math.Round(float64(tripDelaySec) / 60.0))
							}
							out.Updates = append(out.Updates, stopUpdates[i])
						}
					}
					return nTu, true
				case 5: // Alert
					if ewt != 2 {
						return eoff, false
					}
					alBytes, nAl, okAl := pbReadBytes(entBytes, eoff)
					if !okAl {
						return eoff, false
					}
					var hdr, desc string
					_ = pbIterFields(alBytes, func(afn, awt uint64, aoff int) (int, bool) {
						if afn == 10 && awt == 2 {
							hb, nH, okH := pbReadBytes(alBytes, aoff)
							if okH {
								hdr = pbExtractTranslatedText(hb)
							}
							return nH, okH
						}
						if afn == 11 && awt == 2 {
							dbBytes, nD, okD := pbReadBytes(alBytes, aoff)
							if okD {
								desc = pbExtractTranslatedText(dbBytes)
							}
							return nD, okD
						}
						return aoff, false
					})
					msg := strings.TrimSpace(hdr)
					if desc != "" && desc != msg {
						if msg != "" {
							msg += ": " + desc
						} else {
							msg = desc
						}
					}
					if msg != "" && !seenAlerts[msg] {
						seenAlerts[msg] = true
						out.Alerts = append(out.Alerts, msg)
					}
					return nAl, true
				}
				return eoff, false
			})
			return next, true
		}
		return off, false
	})
	if err != nil {
		return nil, err
	}
	if !hasHeader && len(out.Updates) == 0 && len(out.Alerts) == 0 {
		return nil, errors.New("unrecognized GTFS-RT protobuf FeedMessage")
	}
	return out, nil
}

func (s *Server) syncSingleTransitBoard(ctx context.Context, b *db.AdvTransitBoard, now time.Time) error {
	stopsMatched := 0

	// 1. GTFS Static ZIP import if configured
	if strings.TrimSpace(b.GTFSStaticURL) != "" {
		rawZip, code, _, err := s.safeFetchURL(ctx, b.GTFSStaticURL, nil)
		if err != nil || code >= 400 {
			b.LastError = "static feed: " + fmtErrOrStatus(err, code)
		} else if deps, matched, err := ParseGTFSStaticZIP(rawZip, b, now); err == nil {
			b.StaticFallback = deps
			stopsMatched = matched
		} else {
			b.LastError = "gtfs zip parse: " + err.Error()
		}
	}

	// 2. GTFS-RT Protobuf (binary FeedMessage) or JSON updates polling with automatic fallback to static timetable
	snap := db.AdvTransitSnapshot{
		Mode:         "static_fallback",
		StopsMatched: stopsMatched,
		Alerts:       []string{},
		Departures:   append([]db.AdvTransitDeparture(nil), b.StaticFallback...),
		FetchedAt:    now.Format(time.RFC3339),
	}
	if strings.TrimSpace(b.GTFSRTURL) != "" {
		rawRT, code, _, err := s.safeFetchURL(ctx, b.GTFSRTURL, map[string]string{
			"Accept": "application/x-protobuf, application/octet-stream, application/json",
		})
		if err == nil && code < 400 {
			var decoded *gtfsRTDecoded
			trimmed := bytes.TrimSpace(rawRT)
			if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
				var rtPayload struct {
					Alerts  []string           `json:"alerts"`
					Updates []gtfsRTStopUpdate `json:"updates"`
				}
				if json.Unmarshal(rawRT, &rtPayload) == nil {
					decoded = &gtfsRTDecoded{Alerts: rtPayload.Alerts, Updates: rtPayload.Updates}
				}
			} else if pbDec, pbErr := ParseGTFSRTFeedMessage(rawRT); pbErr == nil {
				decoded = pbDec
			}

			if decoded != nil {
				snap.Mode = "realtime"
				if len(decoded.Alerts) > 0 {
					snap.Alerts = decoded.Alerts
				}
				delayByStopRoute := map[string]gtfsRTStopUpdate{}
				delayByRoute := map[string]gtfsRTStopUpdate{}
				delayByStop := map[string]gtfsRTStopUpdate{}
				for _, u := range decoded.Updates {
					if u.StopID != "" && u.RouteShort != "" {
						delayByStopRoute[u.StopID+"|"+strings.ToUpper(u.RouteShort)] = u
					}
					if u.RouteShort != "" {
						delayByRoute[strings.ToUpper(u.RouteShort)] = u
					}
					if u.StopID != "" {
						delayByStop[u.StopID] = u
					}
				}
				for i := range snap.Departures {
					d := &snap.Departures[i]
					d.Realtime = true
					var matched *gtfsRTStopUpdate
					if u, ok := delayByStopRoute[d.StopID+"|"+strings.ToUpper(d.RouteShort)]; ok {
						matched = &u
					} else if u, ok := delayByRoute[strings.ToUpper(d.RouteShort)]; ok {
						matched = &u
					} else if u, ok := delayByStop[d.StopID]; ok {
						matched = &u
					}
					if matched != nil {
						d.DelayMinutes = matched.DelayMinutes
						if matched.TimeEpoch > 0 {
							d.DepartureEpoch = matched.TimeEpoch
							d.MinutesAway = int(math.Round(time.Until(time.Unix(matched.TimeEpoch, 0)).Minutes()))
						} else if d.DepartureEpoch > 0 && matched.DelayMinutes != 0 {
							d.DepartureEpoch += int64(matched.DelayMinutes * 60)
							d.MinutesAway += matched.DelayMinutes
						}
					}
				}
				sort.Slice(snap.Departures, func(i, j int) bool {
					return snap.Departures[i].MinutesAway < snap.Departures[j].MinutesAway
				})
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
	return s.repo.UpdateAdvTransitBoard(ctx, b)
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
	if err := s.syncSingleTransitBoard(r.Context(), b, time.Now().UTC()); err != nil {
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
	now := time.Now().UTC()
	var fetchedAt time.Time
	if snap.FetchedAt != "" {
		fetchedAt, _ = time.Parse(time.RFC3339, snap.FetchedAt)
	}
	liveDeps := make([]db.AdvTransitDeparture, 0, len(snap.Departures))
	for _, dep := range snap.Departures {
		if dep.DepartureEpoch > 0 {
			dep.MinutesAway = int(math.Round(time.Unix(dep.DepartureEpoch, 0).Sub(now).Minutes()))
		} else if !fetchedAt.IsZero() {
			elapsed := int(math.Floor(now.Sub(fetchedAt).Minutes()))
			dep.MinutesAway -= elapsed
		}
		if dep.MinutesAway >= -1 {
			liveDeps = append(liveDeps, dep)
		}
	}
	liveSnap := *snap
	liveSnap.Departures = liveDeps
	writeJSON(w, http.StatusOK, map[string]any{
		"name":           b.Name,
		"slug":           b.Slug,
		"theme":          b.Theme,
		"snapshot":       &liveSnap,
		"payload_sha256": b.PayloadSHA256,
	})
}
