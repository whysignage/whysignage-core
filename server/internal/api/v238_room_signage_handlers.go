package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/qrcode"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/workers"
)

func (s *Server) handleListOpsRooms(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListOpsMeetingRooms(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateOpsRoom(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "room-signage:ics_standard") {
		return
	}
	var req struct {
		Name           string `json:"name"`
		Slug           string `json:"slug"`
		RoomCode       string `json:"room_code"`
		ICSURL         string `json:"ics_url"`
		AuthHeader     string `json:"auth_header"`
		Theme          string `json:"theme"`
		PrivacyMode    bool   `json:"privacy_mode"`
		QRInstantBook  *bool  `json:"qr_instant_book"`
		AutoReleaseMin int    `json:"auto_release_min"`
		WorkHoursStart string `json:"work_hours_start"`
		WorkHoursEnd   string `json:"work_hours_end"`
		LogoURL        string `json:"logo_url"`
		QRMode         string `json:"qr_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if strings.TrimSpace(req.ICSURL) != "" {
		if err := netguard.ValidateURL(req.ICSURL, netguard.AllowPrivateURLs()); err != nil {
			writeError(w, http.StatusBadRequest, "blocked ics_url: "+err.Error())
			return
		}
	}
	qrBook := true
	if req.QRInstantBook != nil {
		qrBook = *req.QRInstantBook
	}
	if (req.PrivacyMode || qrBook) && !s.checkEntitlementBool(r.Context(), claims.WorkspaceID, "room-signage:qr_instant_book") {
		if req.QRInstantBook != nil && *req.QRInstantBook {
			_ = s.requireEntitlement(w, r, claims.WorkspaceID, "room-signage:qr_instant_book")
			return
		}
		if req.PrivacyMode {
			_ = s.requireEntitlement(w, r, claims.WorkspaceID, "room-signage:qr_instant_book")
			return
		}
		qrBook = false
	}

	rm := &db.OpsMeetingRoom{
		WorkspaceID:    claims.WorkspaceID,
		Name:           strings.TrimSpace(req.Name),
		Slug:           req.Slug,
		RoomCode:       strings.TrimSpace(req.RoomCode),
		ICSURL:         strings.TrimSpace(req.ICSURL),
		Theme:          strings.TrimSpace(req.Theme),
		PrivacyMode:    req.PrivacyMode,
		QRInstantBook:  qrBook,
		AutoReleaseMin: req.AutoReleaseMin,
		WorkHoursStart: req.WorkHoursStart,
		WorkHoursEnd:   req.WorkHoursEnd,
		LogoURL:        req.LogoURL,
		QRMode:         req.QRMode,
	}
	if err := s.repo.CreateOpsMeetingRoom(r.Context(), rm); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if strings.TrimSpace(req.AuthHeader) != "" {
		enc, err := workers.EncryptAESVaultSecret(s.jwtSecret, claims.WorkspaceID, "room:"+rm.ID, req.AuthHeader)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		rm.AuthHeaderEnc = enc
		_ = s.repo.UpdateOpsMeetingRoom(r.Context(), rm)
	}
	writeJSON(w, http.StatusCreated, rm)
}

func (s *Server) checkEntitlementBool(ctx context.Context, wsID, key string) bool {
	ok, _ := s.checkFeatureAllowed(ctx, wsID, key)
	return ok
}

func (s *Server) handleUpdateOpsRoom(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	rm, err := s.repo.GetOpsMeetingRoom(r.Context(), id)
	if err != nil || rm == nil || rm.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "room not found")
		return
	}
	var req struct {
		Name           string `json:"name"`
		RoomCode       string `json:"room_code"`
		ICSURL         string `json:"ics_url"`
		AuthHeader     string `json:"auth_header"`
		Theme          string `json:"theme"`
		PrivacyMode    *bool  `json:"privacy_mode"`
		QRInstantBook  *bool  `json:"qr_instant_book"`
		AutoReleaseMin int    `json:"auto_release_min"`
		WorkHoursStart string `json:"work_hours_start"`
		WorkHoursEnd   string `json:"work_hours_end"`
		LogoURL        string `json:"logo_url"`
		QRMode         string `json:"qr_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.ICSURL) != "" {
		if err := netguard.ValidateURL(req.ICSURL, netguard.AllowPrivateURLs()); err != nil {
			writeError(w, http.StatusBadRequest, "blocked ics_url: "+err.Error())
			return
		}
		rm.ICSURL = strings.TrimSpace(req.ICSURL)
	}
	if (req.PrivacyMode != nil && *req.PrivacyMode) || (req.QRInstantBook != nil && *req.QRInstantBook) {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "room-signage:qr_instant_book") {
			return
		}
	}
	if strings.TrimSpace(req.Name) != "" {
		rm.Name = strings.TrimSpace(req.Name)
	}
	if req.RoomCode != "" {
		rm.RoomCode = req.RoomCode
	}
	if req.Theme != "" {
		rm.Theme = req.Theme
	}
	if req.PrivacyMode != nil {
		rm.PrivacyMode = *req.PrivacyMode
	}
	if req.QRInstantBook != nil {
		rm.QRInstantBook = *req.QRInstantBook
	}
	if req.AutoReleaseMin > 0 {
		rm.AutoReleaseMin = req.AutoReleaseMin
	}
	if req.WorkHoursStart != "" {
		rm.WorkHoursStart = req.WorkHoursStart
	}
	if req.WorkHoursEnd != "" {
		rm.WorkHoursEnd = req.WorkHoursEnd
	}
	if req.LogoURL != "" {
		rm.LogoURL = req.LogoURL
	}
	if req.QRMode != "" {
		rm.QRMode = db.NormalizeQRSecurityMode(req.QRMode, rm.QRMode)
	}
	if strings.TrimSpace(req.AuthHeader) != "" {
		enc, err := workers.EncryptAESVaultSecret(s.jwtSecret, claims.WorkspaceID, "room:"+rm.ID, req.AuthHeader)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		rm.AuthHeaderEnc = enc
	}
	if err := s.repo.UpdateOpsMeetingRoom(r.Context(), rm); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rm)
}

func (s *Server) handleDeleteOpsRoom(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteOpsMeetingRoom(r.Context(), r.PathValue("id"), claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleSyncOpsRoom(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	rm, err := s.repo.GetOpsMeetingRoom(r.Context(), id)
	if err != nil || rm == nil || rm.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "room not found")
		return
	}
	if strings.TrimSpace(rm.ICSURL) == "" {
		writeJSON(w, http.StatusOK, map[string]any{"room": rm, "events_count": len(rm.CachedEvents)})
		return
	}
	headers := map[string]string{}
	if strings.TrimSpace(rm.AuthHeaderEnc) != "" {
		if dec, decErr := workers.DecryptAESVaultSecret(s.jwtSecret, rm.WorkspaceID, "room:"+rm.ID, rm.AuthHeaderEnc); decErr == nil && dec != "" {
			headers["Authorization"] = dec
		}
	}
	raw, code, _, err := s.safeFetchURL(r.Context(), rm.ICSURL, headers)
	if err != nil || code >= 400 {
		msg := fmt.Sprintf("ics status %d", code)
		if err != nil {
			msg = err.Error()
		}
		rm.LastError = msg
		_ = s.repo.UpdateOpsMeetingRoom(r.Context(), rm)
		writeError(w, http.StatusBadGateway, msg)
		return
	}

	events := parseICSEvents(string(raw), time.Now().UTC())
	rm.CachedEvents = events
	rm.PayloadSHA256 = sha256JSON(events)
	rm.LastSyncedAt = time.Now().UTC().Format(time.RFC3339)
	rm.LastError = ""
	if err := s.repo.UpdateOpsMeetingRoom(r.Context(), rm); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastWorkspace(rm.WorkspaceID, "ops_room_updated", map[string]any{"room_id": rm.ID, "slug": rm.Slug})
	s.hub.BroadcastWorkspace(rm.WorkspaceID, "manifest_update", map[string]any{"reason": "ops_room_updated"})
	writeJSON(w, http.StatusOK, map[string]any{
		"room":           rm,
		"events_count":   len(events),
		"payload_sha256": rm.PayloadSHA256,
	})
}

// parseICSEvents parses RFC 5545 VEVENT blocks into the 24h timeline relative to refNow.
func parseICSEvents(raw string, refNow time.Time) []db.OpsRoomEvent {
	unfolded := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n ", ""), "\r\n\t", "")
	unfolded = strings.ReplaceAll(unfolded, "\r\n", "\n")
	lines := strings.Split(unfolded, "\n")

	winStart := refNow.Add(-2 * time.Hour)
	winEnd := refNow.Add(24 * time.Hour)

	var out []db.OpsRoomEvent
	var cur *db.OpsRoomEvent
	for _, line := range lines {
		t := strings.TrimSpace(line)
		switch {
		case t == "BEGIN:VEVENT":
			cur = &db.OpsRoomEvent{Source: "ics"}
		case t == "END:VEVENT":
			if cur != nil && cur.StartUTC != "" && cur.EndUTC != "" {
				st, err1 := time.Parse(time.RFC3339, cur.StartUTC)
				en, err2 := time.Parse(time.RFC3339, cur.EndUTC)
				if err1 == nil && err2 == nil && en.After(winStart) && st.Before(winEnd) {
					if cur.Title == "" {
						cur.Title = "Reserved Meeting"
					}
					out = append(out, *cur)
				}
			}
			cur = nil
		case cur != nil:
			key, val, ok := strings.Cut(t, ":")
			if !ok {
				continue
			}
			prop := strings.ToUpper(strings.Split(key, ";")[0])
			switch prop {
			case "UID":
				cur.UID = val
			case "SUMMARY":
				cur.Title = val
			case "ORGANIZER":
				cur.Organizer = strings.TrimPrefix(strings.TrimPrefix(val, "mailto:"), "MAILTO:")
			case "DTSTART":
				if ts, ok := parseICSTime(val); ok {
					cur.StartUTC = ts.UTC().Format(time.RFC3339)
				}
			case "DTEND":
				if ts, ok := parseICSTime(val); ok {
					cur.EndUTC = ts.UTC().Format(time.RFC3339)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartUTC < out[j].StartUTC })
	return out
}

func parseICSTime(val string) (time.Time, bool) {
	v := strings.TrimSpace(val)
	for _, layout := range []string{
		"20060102T150405Z",
		"20060102T150405",
		"20060102",
		time.RFC3339,
	} {
		if ts, err := time.Parse(layout, v); err == nil {
			return ts.UTC(), true
		}
	}
	return time.Time{}, false
}

func mergeRoomTimeline(rm db.OpsMeetingRoom, bookings []db.OpsRoomBooking) []db.OpsRoomEvent {
	combined := make([]db.OpsRoomEvent, 0, len(rm.CachedEvents)+len(bookings))
	for _, ev := range rm.CachedEvents {
		cp := ev
		if rm.PrivacyMode {
			cp.Title = "Sala Occupata"
			cp.Organizer = ""
		}
		combined = append(combined, cp)
	}
	for _, bk := range bookings {
		title := bk.Title
		org := bk.BookedBy
		if rm.PrivacyMode {
			title = "Sala Occupata"
			org = ""
		}
		combined = append(combined, db.OpsRoomEvent{
			UID:       bk.ID,
			Title:     title,
			Organizer: org,
			StartUTC:  bk.StartUTC,
			EndUTC:    bk.EndUTC,
			Source:    "instant_qr",
		})
	}
	sort.Slice(combined, func(i, j int) bool { return combined[i].StartUTC < combined[j].StartUTC })
	return combined
}

func computeRoomStatus(events []db.OpsRoomEvent, now time.Time) (status string, current *db.OpsRoomEvent, next *db.OpsRoomEvent) {
	status = "free"
	for i := range events {
		st, err1 := time.Parse(time.RFC3339, events[i].StartUTC)
		en, err2 := time.Parse(time.RFC3339, events[i].EndUTC)
		if err1 != nil || err2 != nil {
			continue
		}
		if !now.Before(st) && now.Before(en) {
			status = "busy"
			cp := events[i]
			current = &cp
		} else if now.Before(st) && next == nil {
			cp := events[i]
			next = &cp
		}
	}
	return status, current, next
}

func (s *Server) handlePublicOpsRoomState(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	rm, err := s.repo.GetOpsMeetingRoomBySlug(r.Context(), slug)
	if err != nil || rm == nil {
		writeError(w, http.StatusNotFound, "room not found")
		return
	}
	bookings, _ := s.repo.ListOpsRoomBookings(r.Context(), rm.ID)
	timeline := mergeRoomTimeline(*rm, bookings)
	now := time.Now().UTC()
	status, cur, nxt := computeRoomStatus(timeline, now)
	screenID := db.NormalizeQRScreenID(r.URL.Query().Get("screen_id"))
	bookURL := "/ops/room/" + rm.Slug
	qrTokStr := ""
	if rm.QRInstantBook && rm.QRMode == db.QRModeOneTimeDisplay {
		if tok, tErr := s.repo.IssueOrGetScreenQRToken(r.Context(), db.QRScopeRoomBook, rm.WorkspaceID, rm.ID, rm.Slug, screenID, "", "", 180, false); tErr == nil {
			qrTokStr = tok.Token
			bookURL = appendURLQueryParam(bookURL, "qt", tok.Token)
		}
	}
	qrSVG, _ := qrcode.RenderSVG(bookURL, 2)
	publicRoom := *rm
	if publicRoom.PrivacyMode {
		publicRoom.CachedEvents = timeline
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"room":           publicRoom,
		"server_utc":     now.Format(time.RFC3339),
		"status":         status,
		"current_event":  cur,
		"next_event":     nxt,
		"timeline_24h":   timeline,
		"payload_sha256": sha256JSON(timeline),
		"qr_booking_url": bookURL,
		"qr_svg":         qrSVG,
		"qr_mode":        rm.QRMode,
		"qr_token":       qrTokStr,
		"screen_id":      screenID,
	})
}

func (s *Server) handlePublicOpsRoomQR(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	rm, err := s.repo.GetOpsMeetingRoomBySlug(r.Context(), slug)
	if err != nil || rm == nil {
		writeError(w, http.StatusNotFound, "room not found")
		return
	}
	screenID := db.NormalizeQRScreenID(r.URL.Query().Get("screen_id"))
	bookURL := "/ops/room/" + rm.Slug
	if rm.QRInstantBook && rm.QRMode == db.QRModeOneTimeDisplay {
		tok, tErr := s.repo.IssueOrGetScreenQRToken(
			r.Context(), db.QRScopeRoomBook, rm.WorkspaceID, rm.ID, rm.Slug,
			screenID, "", "", 180, r.URL.Query().Get("refresh") == "1",
		)
		if tErr != nil {
			writeError(w, http.StatusInternalServerError, tErr.Error())
			return
		}
		bookURL = appendURLQueryParam(bookURL, "qt", tok.Token)
		w.Header().Set("X-WhySignage-QR-Token", tok.Token)
		w.Header().Set("X-WhySignage-Screen-ID", tok.ScreenID)
	}
	svg, err := qrcode.RenderSVG(bookURL, 2)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, svg)
}

func (s *Server) handlePublicOpsRoomInstantBook(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	rm, err := s.repo.GetOpsMeetingRoomBySlug(r.Context(), slug)
	if err != nil || rm == nil {
		writeError(w, http.StatusNotFound, "room not found")
		return
	}
	if !rm.QRInstantBook {
		writeError(w, http.StatusForbidden, "instant QR booking disabled on this room")
		return
	}
	if !s.requireEntitlement(w, r, rm.WorkspaceID, "room-signage:qr_instant_book") {
		return
	}
	var req struct {
		DurationMin  int    `json:"duration_min"` // 15 | 30 | 60
		Title        string `json:"title"`
		BookedBy     string `json:"booked_by"`
		QRToken      string `json:"qr_token"`
		QRClaimToken string `json:"qr_claim_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	switch req.DurationMin {
	case 15, 30, 60:
	default:
		writeError(w, http.StatusBadRequest, "duration_min must be 15, 30, or 60")
		return
	}
	if rm.QRMode == db.QRModeOneTimeDisplay {
		qt := strings.TrimSpace(req.QRToken)
		if qt == "" {
			qt = strings.TrimSpace(r.URL.Query().Get("qt"))
		}
		_, nextTok, qErr := s.repo.ConsumeQRTokenOrClaim(
			r.Context(), db.QRScopeRoomBook, rm.ID, qt, strings.TrimSpace(req.QRClaimToken), 180,
		)
		if qErr != nil {
			s.writeQRTokenError(w, qErr)
			return
		}
		if nextTok != nil {
			s.broadcastQRRotated(rm.WorkspaceID, db.QRScopeRoomBook, rm.ID, rm.Slug, nextTok.ScreenID, nextTok.Token, "consumed")
		}
	}
	now := time.Now().UTC()
	end := now.Add(time.Duration(req.DurationMin) * time.Minute)
	bookings, _ := s.repo.ListOpsRoomBookings(r.Context(), rm.ID)
	timeline := mergeRoomTimeline(*rm, bookings)
	for _, ev := range timeline {
		st, err1 := time.Parse(time.RFC3339, ev.StartUTC)
		en, err2 := time.Parse(time.RFC3339, ev.EndUTC)
		if err1 == nil && err2 == nil && st.Before(end) && en.After(now) {
			writeError(w, http.StatusConflict, "room already occupied during requested interval")
			return
		}
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = fmt.Sprintf("Quick Booking (%d min)", req.DurationMin)
	}
	bk := &db.OpsRoomBooking{
		WorkspaceID: rm.WorkspaceID,
		RoomID:      rm.ID,
		Title:       title,
		BookedBy:    strings.TrimSpace(req.BookedBy),
		StartUTC:    now.Format(time.RFC3339),
		EndUTC:      end.Format(time.RFC3339),
		DurationMin: req.DurationMin,
		Status:      "confirmed",
	}
	if err := s.repo.CreateOpsRoomBooking(r.Context(), bk); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastWorkspace(rm.WorkspaceID, "ops_room_updated", map[string]any{"room_id": rm.ID, "slug": rm.Slug})
	s.hub.BroadcastWorkspace(rm.WorkspaceID, "manifest_update", map[string]any{"reason": "ops_room_booked"})
	writeJSON(w, http.StatusCreated, bk)
}

func (s *Server) handlePublicOpsRoomPage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	rm, err := s.repo.GetOpsMeetingRoomBySlug(r.Context(), slug)
	if err != nil || rm == nil {
		writeError(w, http.StatusNotFound, "room not found")
		return
	}
	claimTok := ""
	qrErr := ""
	if rm.QRInstantBook && rm.QRMode == db.QRModeOneTimeDisplay {
		qt := strings.TrimSpace(r.URL.Query().Get("qt"))
		if qt == "" {
			qrErr = "Inquadra il QR sul display della sala per prenotare."
		} else {
			claimed, nextTok, err := s.repo.ClaimScreenQRToken(r.Context(), db.QRScopeRoomBook, rm.ID, qt, 300, 180)
			if err != nil {
				if errors.Is(err, db.ErrQRTokenAlreadyUsed) {
					qrErr = "QR già utilizzato: inquadra il nuovo QR sul display."
				} else {
					qrErr = "QR scaduto o non valido: inquadra il nuovo QR sul display."
				}
			} else {
				claimTok = claimed.ClaimToken
				nextStr := ""
				if nextTok != nil {
					nextStr = nextTok.Token
				}
				s.broadcastQRRotated(rm.WorkspaceID, db.QRScopeRoomBook, rm.ID, rm.Slug, claimed.ScreenID, nextStr, "claimed")
			}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>`+html.EscapeString(rm.Name)+`</title><style>body{margin:0;min-height:100vh;background:#0a0c10;color:#f8fafc;font-family:system-ui,sans-serif;padding:24px;display:flex;flex-direction:column;justify-content:space-between}.badge{display:inline-block;padding:10px 18px;border-radius:999px;font-weight:800}.free{background:#059669}.busy{background:#e11d48}.btns{display:flex;gap:10px;margin-top:16px}button{padding:12px 18px;border-radius:10px;border:none;background:#2563eb;color:#fff;font-weight:700;cursor:pointer}button:disabled{opacity:.45;cursor:not-allowed}</style></head><body><div><h1>`+html.EscapeString(rm.Name)+`</h1><div id="st" class="badge free">FREE</div><p id="cur">`+html.EscapeString(qrErr)+`</p><div class="btns"><button onclick="book(15)">15 min</button><button onclick="book(30)">30 min</button><button onclick="book(60)">60 min</button></div></div><script>var slug=`+strconv.Quote(rm.Slug)+`;var qrClaim=`+strconv.Quote(claimTok)+`;var qrBlocked=`+strconv.Quote(qrErr)+`;if(qrBlocked){document.querySelectorAll('.btns button').forEach(function(b){b.disabled=true;});}var key='ws_room_'+slug;function evaluate(tl){var now=Date.now(),cur=null;for(var i=0;i<tl.length;i++){var s=Date.parse(tl[i].start_utc),e=Date.parse(tl[i].end_utc);if(now>=s&&now<e){cur=tl[i];break;}}var b=document.getElementById('st'),c=document.getElementById('cur');if(cur){b.className='badge busy';b.textContent='BUSY';c.textContent=cur.title+' ('+cur.start_utc+' - '+cur.end_utc+')';}else{b.className='badge free';b.textContent='FREE';c.textContent=qrBlocked||'';}}function sync(){fetch('/api/v1/public/ops/rooms/'+encodeURIComponent(slug)+'/state').then(function(r){return r.json()}).then(function(d){localStorage.setItem(key,JSON.stringify(d.timeline_24h||[]));evaluate(d.timeline_24h||[]);}).catch(function(){try{evaluate(JSON.parse(localStorage.getItem(key)||'[]'));}catch(e){}});}function book(m){fetch('/api/v1/public/ops/rooms/'+encodeURIComponent(slug)+'/book',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({duration_min:m,qr_claim_token:qrClaim})}).then(function(){document.querySelectorAll('.btns button').forEach(function(b){b.disabled=true;});sync();});}sync();setInterval(function(){try{evaluate(JSON.parse(localStorage.getItem(key)||'[]'));}catch(e){}},5000);setInterval(sync,30000);</script></body></html>`)
}
