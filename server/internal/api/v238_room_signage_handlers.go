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

var roomPublicI18n = map[string]map[string]string{
	"it": {"free": "LIBERA", "busy": "OCCUPATA", "min": "min", "qr_required": "Inquadra il QR sul display della sala per prenotare.", "qr_used": "QR già utilizzato: inquadra il nuovo QR sul display.", "qr_expired": "QR scaduto o non valido: inquadra il nuovo QR sul display.", "booked": "Prenotazione confermata.", "conflict": "Sala già occupata in questa fascia.", "error": "Prenotazione non riuscita."},
	"en": {"free": "FREE", "busy": "BUSY", "min": "min", "qr_required": "Scan the QR code on the room display to book.", "qr_used": "QR already used: scan the new QR code on the display.", "qr_expired": "QR expired or invalid: scan the new QR code on the display.", "booked": "Booking confirmed.", "conflict": "Room already occupied during this slot.", "error": "Booking failed."},
	"es": {"free": "LIBRE", "busy": "OCUPADA", "min": "min", "qr_required": "Escanea el código QR en la pantalla de la sala para reservar.", "qr_used": "QR ya utilizado: escanea el nuevo código QR en la pantalla.", "qr_expired": "QR caducado o no válido: escanea el nuevo QR en la pantalla.", "booked": "Reserva confirmada.", "conflict": "La sala ya está ocupada en ese horario.", "error": "Error al reservar."},
	"fr": {"free": "LIBRE", "busy": "OCCUPÉE", "min": "min", "qr_required": "Scannez le QR affiché sur l’écran de la salle pour réserver.", "qr_used": "QR déjà utilisé : scannez le nouveau QR sur l’écran.", "qr_expired": "QR expiré ou invalide : scannez le nouveau QR sur l’écran.", "booked": "Réservation confirmée.", "conflict": "Salle déjà occupée sur ce créneau.", "error": "Échec de la réservation."},
	"de": {"free": "FREI", "busy": "BELEGT", "min": "Min.", "qr_required": "Scannen Sie den QR-Code auf dem Raumdisplay zum Buchen.", "qr_used": "QR bereits verwendet: Scannen Sie den neuen QR-Code am Display.", "qr_expired": "QR abgelaufen oder ungültig: Scannen Sie den neuen QR-Code.", "booked": "Buchung bestätigt.", "conflict": "Raum in diesem Zeitraum bereits belegt.", "error": "Buchung fehlgeschlagen."},
	"pt-PT": {"free": "LIVRE", "busy": "OCUPADA", "min": "min", "qr_required": "Leia o código QR no ecrã da sala para reservar.", "qr_used": "QR já utilizado: leia o novo código QR no ecrã.", "qr_expired": "QR expirado ou inválido: leia o novo código QR no ecrã.", "booked": "Reserva confirmada.", "conflict": "Sala já ocupada neste horário.", "error": "Falha na reserva."},
	"pt-BR": {"free": "LIVRE", "busy": "OCUPADA", "min": "min", "qr_required": "Escaneie o QR code na tela da sala para reservar.", "qr_used": "QR já usado: escaneie o novo QR code na tela.", "qr_expired": "QR expirado ou inválido: escaneie o novo QR code na tela.", "booked": "Reserva confirmada.", "conflict": "Sala já ocupada neste horário.", "error": "Falha na reserva."},
	"pl": {"free": "WOLNA", "busy": "ZAJĘTA", "min": "min", "qr_required": "Zeskanuj kod QR na ekranie sali, aby zarezerwować.", "qr_used": "Kod QR został już użyty: zeskanuj nowy kod z ekranu.", "qr_expired": "Kod QR wygasł lub jest nieprawidłowy: zeskanuj nowy kod.", "booked": "Rezerwacja potwierdzona.", "conflict": "Sala jest już zajęta w tym czasie.", "error": "Nie udało się zarezerwować."},
	"ru": {"free": "СВОБОДНА", "busy": "ЗАНЯТА", "min": "мин", "qr_required": "Отсканируйте QR-код на экране переговорной для бронирования.", "qr_used": "QR-код уже использован: отсканируйте новый код с экрана.", "qr_expired": "QR-код истёк или недействителен: отсканируйте новый код.", "booked": "Бронирование подтверждено.", "conflict": "Переговорная уже занята в это время.", "error": "Ошибка бронирования."},
	"zh": {"free": "空闲", "busy": "使用中", "min": "分钟", "qr_required": "请扫描会议室屏幕上的二维码进行预订。", "qr_used": "二维码已使用：请扫描屏幕上的新二维码。", "qr_expired": "二维码已过期或无效：请扫描屏幕上的新二维码。", "booked": "预订已确认。", "conflict": "该时段会议室已被占用。", "error": "预订失败。"},
	"hi": {"free": "खाली", "busy": "व्यस्त", "min": "मिनट", "qr_required": "बुक करने के लिए रूम डिस्प्ले पर QR कोड स्कैन करें।", "qr_used": "QR पहले ही उपयोग हो चुका है: डिस्प्ले पर नया QR स्कैन करें।", "qr_expired": "QR समाप्त या अमान्य है: डिस्प्ले पर नया QR स्कैन करें।", "booked": "बुकिंग की पुष्टि हुई।", "conflict": "कमरा इस समय पहले से बुक है।", "error": "बुकिंग विफल रही।"},
	"ja": {"free": "空室", "busy": "使用中", "min": "分", "qr_required": "予約するには会議室ディスプレイのQRコードを読み取ってください。", "qr_used": "このQRは使用済みです。ディスプレイの新しいQRを読み取ってください。", "qr_expired": "QRの有効期限切れまたは無効です。新しいQRを読み取ってください。", "booked": "予約が確定しました。", "conflict": "この時間帯はすでに予約されています。", "error": "予約に失敗しました。"},
	"ar": {"free": "متاحة", "busy": "مشغولة", "min": "دقيقة", "qr_required": "امسح رمز QR على شاشة القاعة للحجز.", "qr_used": "تم استخدام رمز QR بالفعل: امسح الرمز الجديد على الشاشة.", "qr_expired": "رمز QR منتهي الصلاحية أو غير صالح: امسح الرمز الجديد.", "booked": "تم تأكيد الحجز.", "conflict": "القاعة مشغولة بالفعل في هذه الفترة.", "error": "تعذر إتمام الحجز."},
	"he": {"free": "פנוי", "busy": "תפוס", "min": "דק׳", "qr_required": "סרוק את קוד ה-QR שעל צג החדר כדי להזמין.", "qr_used": "קוד QR כבר נוצל: סרוק את הקוד החדש שעל הצג.", "qr_expired": "קוד QR פג תוקף או אינו תקין: סרוק את הקוד החדש.", "booked": "ההזמנה אושרה.", "conflict": "החדר כבר תפוס במועד זה.", "error": "ההזמנה נכשלה."},
}

func resolveRoomLocale(r *http.Request) string {
	if q := strings.TrimSpace(r.URL.Query().Get("lang")); q != "" {
		if norm, ok := normalizeSupportedLocale(q); ok {
			return norm
		}
	}
	return detectPublicLocale(r, "en")
}

func (s *Server) handlePublicOpsRoomPage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	rm, err := s.repo.GetOpsMeetingRoomBySlug(r.Context(), slug)
	if err != nil || rm == nil {
		writeError(w, http.StatusNotFound, "room not found")
		return
	}
	loc := resolveRoomLocale(r)
	dir := "ltr"
	if loc == "ar" || loc == "he" {
		dir = "rtl"
	}
	dict := roomPublicI18n[loc]
	if dict == nil {
		dict = roomPublicI18n["en"]
	}
	claimTok := ""
	qrErrKey := ""
	if rm.QRInstantBook && rm.QRMode == db.QRModeOneTimeDisplay {
		qt := strings.TrimSpace(r.URL.Query().Get("qt"))
		if qt == "" {
			qrErrKey = "qr_required"
		} else {
			claimed, nextTok, err := s.repo.ClaimScreenQRToken(r.Context(), db.QRScopeRoomBook, rm.ID, qt, 300, 180)
			if err != nil {
				if errors.Is(err, db.ErrQRTokenAlreadyUsed) {
					qrErrKey = "qr_used"
				} else {
					qrErrKey = "qr_expired"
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
	qrErr := ""
	if qrErrKey != "" {
		qrErr = dict[qrErrKey]
	}
	var langOpts strings.Builder
	for _, m := range queueLocaleList {
		sel := ""
		if m.Code == loc {
			sel = " selected"
		}
		langOpts.WriteString(`<option value="` + html.EscapeString(m.Code) + `"` + sel + `>` + html.EscapeString(m.Label) + `</option>`)
	}
	i18nJSON, _ := json.Marshal(roomPublicI18n)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, `<!doctype html><html lang="`+html.EscapeString(loc)+`" dir="`+dir+`"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>`+html.EscapeString(rm.Name)+`</title><style>body{margin:0;min-height:100vh;background:#0a0c10;color:#f8fafc;font-family:'Hiragino Sans','Noto Sans JP',system-ui,sans-serif;padding:24px;display:flex;flex-direction:column;justify-content:space-between;box-sizing:border-box}.top{display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap}.badge{display:inline-block;padding:10px 18px;border-radius:999px;font-weight:800}.free{background:#059669}.busy{background:#e11d48}.btns{display:flex;gap:10px;margin-top:16px;flex-wrap:wrap}select{padding:8px 12px;border-radius:8px;border:1px solid #334155;background:#1e293b;color:#f8fafc;font:inherit}button{padding:12px 18px;border-radius:10px;border:none;background:#2563eb;color:#fff;font-weight:700;cursor:pointer}button:disabled{opacity:.45;cursor:not-allowed}</style></head><body><div><div class="top"><h1 style="margin:0">`+html.EscapeString(rm.Name)+`</h1><select id="langSel" aria-label="Language">`+langOpts.String()+`</select></div><div id="st" class="badge free" style="margin-top:14px">`+html.EscapeString(dict["free"])+`</div><p id="cur">`+html.EscapeString(qrErr)+`</p><div class="btns"><button id="b15" onclick="book(15)">15 `+html.EscapeString(dict["min"])+`</button><button id="b30" onclick="book(30)">30 `+html.EscapeString(dict["min"])+`</button><button id="b60" onclick="book(60)">60 `+html.EscapeString(dict["min"])+`</button></div></div><script>var I18N=`+string(i18nJSON)+`;var curLoc=`+strconv.Quote(loc)+`;var slug=`+strconv.Quote(rm.Slug)+`;var qrClaim=`+strconv.Quote(claimTok)+`;var qrErrKey=`+strconv.Quote(qrErrKey)+`;var lastTL=[];function T(k){var d=I18N[curLoc]||I18N.en;return (d&&d[k])||I18N.en[k]||k;}function applyLang(l){curLoc=I18N[l]?l:'en';document.documentElement.lang=curLoc;document.documentElement.dir=(curLoc==='ar'||curLoc==='he')?'rtl':'ltr';document.getElementById('b15').textContent='15 '+T('min');document.getElementById('b30').textContent='30 '+T('min');document.getElementById('b60').textContent='60 '+T('min');evaluate(lastTL);}if(qrErrKey){document.querySelectorAll('.btns button').forEach(function(b){b.disabled=true;});}document.getElementById('langSel').onchange=function(e){applyLang(e.target.value);};var key='ws_room_'+slug;function evaluate(tl){lastTL=tl||[];var now=Date.now(),cur=null;for(var i=0;i<lastTL.length;i++){var s=Date.parse(lastTL[i].start_utc),e=Date.parse(lastTL[i].end_utc);if(now>=s&&now<e){cur=lastTL[i];break;}}var b=document.getElementById('st'),c=document.getElementById('cur');if(cur){b.className='badge busy';b.textContent=T('busy');c.textContent=cur.title+' ('+cur.start_utc+' - '+cur.end_utc+')';}else{b.className='badge free';b.textContent=T('free');if(qrErrKey)c.textContent=T(qrErrKey);}}function sync(){fetch('/api/v1/public/ops/rooms/'+encodeURIComponent(slug)+'/state').then(function(r){return r.json()}).then(function(d){localStorage.setItem(key,JSON.stringify(d.timeline_24h||[]));evaluate(d.timeline_24h||[]);}).catch(function(){try{evaluate(JSON.parse(localStorage.getItem(key)||'[]'));}catch(e){}});}function book(m){fetch('/api/v1/public/ops/rooms/'+encodeURIComponent(slug)+'/book',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({duration_min:m,qr_claim_token:qrClaim})}).then(function(r){var c=document.getElementById('cur');if(r.status===409){c.textContent=T('conflict');return;}if(!r.ok){c.textContent=T('error');return;}c.textContent=T('booked');document.querySelectorAll('.btns button').forEach(function(b){b.disabled=true;});sync();});}sync();setInterval(function(){evaluate(lastTL);},5000);setInterval(sync,30000);</script></body></html>`)
}
