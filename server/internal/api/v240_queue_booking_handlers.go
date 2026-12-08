package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/qrcode"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
	"github.com/whysignage/whysignage-core/server/internal/workers"
)

func (s *Server) registerV240QueueBookingRoutes(mux *http.ServeMux) {
	// Admin Calendar, Security & Appointment Operations
	mux.HandleFunc("GET /api/v1/queue/locations/{id}/booking-config", s.requireAnyPermission(s.handleGetQueueBookingConfig, rbac.PermQueueRead, rbac.PermQueueOperate, rbac.PermQueueManage))
	mux.HandleFunc("PUT /api/v1/queue/locations/{id}/booking-config", s.requirePermission(rbac.PermQueueManage, s.handleUpdateQueueBookingConfig))
	mux.HandleFunc("POST /api/v1/queue/locations/{id}/booking-embed-token", s.requireAnyPermission(s.handleCreateQueueEmbedToken, rbac.PermQueueManage, rbac.PermQueueOperate))
	mux.HandleFunc("GET /api/v1/queue/locations/{id}/booking-exceptions", s.requireAnyPermission(s.handleListQueueCalendarExceptions, rbac.PermQueueRead, rbac.PermQueueOperate))
	mux.HandleFunc("POST /api/v1/queue/locations/{id}/booking-exceptions", s.requirePermission(rbac.PermQueueManage, s.handleUpsertQueueCalendarException))
	mux.HandleFunc("DELETE /api/v1/queue/booking-exceptions/{id}", s.requirePermission(rbac.PermQueueManage, s.handleDeleteQueueCalendarException))

	mux.HandleFunc("GET /api/v1/queue/locations/{id}/appointments", s.requireAnyPermission(s.handleListQueueAppointments, rbac.PermQueueRead, rbac.PermQueueOperate))
	mux.HandleFunc("GET /api/v1/queue/locations/{id}/appointments.csv", s.requireAnyPermission(s.handleExportQueueAppointmentsCSV, rbac.PermQueueRead, rbac.PermQueueManage))
	mux.HandleFunc("POST /api/v1/queue/appointments/{id}/checkin", s.requireAnyPermission(s.handleCheckInQueueAppointmentAdmin, rbac.PermQueueOperate, rbac.PermQueueManage))
	mux.HandleFunc("PATCH /api/v1/queue/appointments/{id}/status", s.requireAnyPermission(s.handleUpdateQueueAppointmentStatus, rbac.PermQueueOperate, rbac.PermQueueManage))

	// Public Ultra-Secure Booking API, QR Passes & Standalone / Embeddable Pages
	mux.HandleFunc("GET /api/v1/public/queue/{slug}/booking/calendar", s.handlePublicQueueBookingCalendar)
	mux.HandleFunc("POST /api/v1/public/queue/{slug}/appointments", s.handlePublicCreateQueueAppointment)
	mux.HandleFunc("GET /api/v1/public/queue/{slug}/booking/qr.svg", s.handlePublicQueueBookingQRSVG)
	mux.HandleFunc("GET /api/v1/public/queue-appointment/{token}", s.handlePublicGetQueueAppointment)
	mux.HandleFunc("GET /api/v1/public/queue-appointment/{token}/qr.svg", s.handlePublicQueueAppointmentQRSVG)
	mux.HandleFunc("POST /api/v1/public/queue-appointment/{token}/cancel", s.handlePublicCancelQueueAppointment)
	mux.HandleFunc("POST /api/v1/public/queue-appointment/{token}/reschedule", s.handlePublicRescheduleQueueAppointment)
	mux.HandleFunc("POST /api/v1/public/queue-appointment/{token}/checkin", s.handlePublicCheckInQueueAppointment)

	mux.HandleFunc("GET /queue/book/{slug}", s.handleQueueBookingPage)
	mux.HandleFunc("GET /queue/appointment/{token}", s.handleQueueAppointmentPassPage)
}

// SetBookingRateLimiterForTest resets the booking IP rate limiter bucket size (unit tests only).
func (s *Server) SetBookingRateLimiterForTest(maxHits int, window time.Duration) {
	if maxHits > 0 && window > 0 {
		s.bookingLimiter = newIPRateLimiter(maxHits, window)
	}
}

func (s *Server) resolvePublicBaseURL(r *http.Request, customBase string) string {
	base := strings.TrimRight(strings.TrimSpace(customBase), "/")
	if base != "" {
		return base
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	if host := strings.TrimSpace(r.Host); host != "" {
		return scheme + "://" + host
	}
	return ""
}

func parseAllowedEmbedOrigins(raw string) ([]string, error) {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ' ' || r == '\t'
	})
	seen := make(map[string]struct{})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		trimmed := strings.TrimSpace(f)
		if trimmed == "" {
			continue
		}
		if strings.Contains(trimmed, "*") {
			return nil, errors.New("wildcards (*) are not allowed in embed origins")
		}
		u, err := url.Parse(trimmed)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return nil, fmt.Errorf("invalid origin %q", trimmed)
		}
		if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("origin %q must not include path, query, or fragment", trimmed)
		}
		scheme := strings.ToLower(u.Scheme)
		host := strings.ToLower(u.Hostname())
		if scheme != "https" {
			if !(scheme == "http" && (host == "localhost" || host == "127.0.0.1")) {
				return nil, fmt.Errorf("origin %q must use https://", trimmed)
			}
		}
		norm := scheme + "://" + strings.ToLower(u.Host)
		if _, dup := seen[norm]; !dup {
			seen[norm] = struct{}{}
			out = append(out, norm)
		}
	}
	return out, nil
}

func isOriginMatchAllowlist(reqOrigin string, allowlist []string) (string, bool) {
	if strings.TrimSpace(reqOrigin) == "" {
		return "", false
	}
	u, err := url.Parse(strings.TrimSpace(reqOrigin))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", false
	}
	norm := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
	for _, allowed := range allowlist {
		if strings.EqualFold(norm, allowed) {
			return norm, true
		}
	}
	return "", false
}

func isSameOriginRequest(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func (s *Server) ensureEmbedHMACSecret(workspaceID, locationID string, cfg *db.QueueBookingConfig, rotate bool) (string, error) {
	if !rotate && strings.TrimSpace(cfg.EmbedHMACSecretEnc) != "" {
		plain, err := workers.DecryptAESVaultSecret(s.jwtSecret, workspaceID, "qbook:"+locationID, cfg.EmbedHMACSecretEnc)
		if err == nil && len(plain) >= 32 {
			return plain, nil
		}
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	plain := hex.EncodeToString(raw)
	enc, err := workers.EncryptAESVaultSecret(s.jwtSecret, workspaceID, "qbook:"+locationID, plain)
	if err != nil {
		return "", err
	}
	cfg.EmbedHMACSecretEnc = enc
	cfg.HasEmbedSecret = true
	return plain, nil
}

func (s *Server) getEmbedHMACSecret(workspaceID, locationID string, cfg *db.QueueBookingConfig) string {
	if strings.TrimSpace(cfg.EmbedHMACSecretEnc) == "" {
		return ""
	}
	plain, err := workers.DecryptAESVaultSecret(s.jwtSecret, workspaceID, "qbook:"+locationID, cfg.EmbedHMACSecretEnc)
	if err != nil {
		return ""
	}
	return plain
}

func mintQueueEmbedToken(secretHex, locationID, externalRef string, ttl time.Duration, now time.Time) (string, int64) {
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	exp := now.UTC().Add(ttl).Unix()
	nonceBuf := make([]byte, 8)
	_, _ = rand.Read(nonceBuf)
	nonce := hex.EncodeToString(nonceBuf)
	payload := fmt.Sprintf("v1|%s|%d|%s|%s", locationID, exp, nonce, strings.TrimSpace(externalRef))
	mac := hmac.New(sha256.New, []byte(secretHex))
	_, _ = mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))
	return fmt.Sprintf("v1.%d.%s.%s", exp, nonce, sig), exp
}

func verifyQueueEmbedToken(secretHex, locationID, externalRef, token string, now time.Time) bool {
	if strings.TrimSpace(secretHex) == "" || strings.TrimSpace(token) == "" {
		return false
	}
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 4 || parts[0] != "v1" {
		return false
	}
	expUnix, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || now.UTC().Unix() > expUnix {
		return false
	}
	expectedSig := func(ref string) []byte {
		payload := fmt.Sprintf("v1|%s|%d|%s|%s", locationID, expUnix, parts[2], strings.TrimSpace(ref))
		mac := hmac.New(sha256.New, []byte(secretHex))
		_, _ = mac.Write([]byte(payload))
		return mac.Sum(nil)
	}
	providedSig, err := hex.DecodeString(parts[3])
	if err != nil {
		return false
	}
	if hmac.Equal(expectedSig(externalRef), providedSig) {
		return true
	}
	// Also allow wildcard portal tokens signed without external_ref when externalRef wasn't bound
	if externalRef != "" && hmac.Equal(expectedSig(""), providedSig) {
		return true
	}
	return false
}

func (s *Server) issueBookingChallengeToken(slug string, now time.Time) string {
	exp := now.UTC().Add(20 * time.Minute).Unix()
	nonceBuf := make([]byte, 8)
	_, _ = rand.Read(nonceBuf)
	nonce := hex.EncodeToString(nonceBuf)
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = fmt.Fprintf(mac, "c1|%s|%d|%s", db.NormalizeQueueSlug(slug), exp, nonce)
	return fmt.Sprintf("c1.%d.%s.%s", exp, nonce, hex.EncodeToString(mac.Sum(nil)))
}

func (s *Server) verifyBookingChallengeToken(slug, token string, now time.Time) bool {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 4 || parts[0] != "c1" {
		return false
	}
	expUnix, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || now.UTC().Unix() > expUnix {
		return false
	}
	providedSig, err := hex.DecodeString(parts[3])
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = fmt.Fprintf(mac, "c1|%s|%d|%s", db.NormalizeQueueSlug(slug), expUnix, parts[2])
	return hmac.Equal(mac.Sum(nil), providedSig)
}

func (s *Server) handleGetQueueBookingConfig(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cfg, err := s.repo.GetQueueBookingConfig(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateQueueBookingConfig(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	loc, err := s.repo.GetQueueLocation(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "queue:web_booking_basic") {
		return
	}

	existing, err := s.repo.GetQueueBookingConfig(r.Context(), claims.WorkspaceID, loc.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var req struct {
		Enabled                *bool                  `json:"enabled"`
		BookingMode            *string                `json:"booking_mode"`
		SlotDurationMin        *int                   `json:"slot_duration_min"`
		BufferMin              *int                   `json:"buffer_min"`
		MaxBookingsPerSlot     *int                   `json:"max_bookings_per_slot"`
		MinNoticeMin           *int                   `json:"min_notice_min"`
		MaxAdvanceDays         *int                   `json:"max_advance_days"`
		CheckinWindowBeforeMin *int                   `json:"checkin_window_before_min"`
		CheckinWindowAfterMin  *int                   `json:"checkin_window_after_min"`
		WeeklySchedule         []db.WeeklyDaySchedule `json:"weekly_schedule"`
		AllowedEmbedOrigins    *string                `json:"allowed_embed_origins"`
		RequireAppSignature    *bool                  `json:"require_app_signature"`
		RotateEmbedSecret      bool                   `json:"rotate_embed_secret"`
		AutoConfirm            *bool                  `json:"auto_confirm"`
		RequireEmail           *bool                  `json:"require_email"`
		RequirePhone           *bool                  `json:"require_phone"`
		PrivacyNoticeURL       *string                `json:"privacy_notice_url"`
		WelcomeNote            *string                `json:"welcome_note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	if req.AllowedEmbedOrigins != nil && strings.TrimSpace(*req.AllowedEmbedOrigins) != "" {
		origins, err := parseAllowedEmbedOrigins(*req.AllowedEmbedOrigins)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "queue:secure_app_embed_and_calendar") {
			return
		}
		existing.AllowedEmbedOrigins = strings.Join(origins, "\n")
	} else if req.AllowedEmbedOrigins != nil {
		existing.AllowedEmbedOrigins = ""
	}
	if req.RequireAppSignature != nil && *req.RequireAppSignature {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "queue:secure_app_embed_and_calendar") {
			return
		}
	}

	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if req.BookingMode != nil {
		existing.BookingMode = *req.BookingMode
	}
	if req.SlotDurationMin != nil {
		existing.SlotDurationMin = *req.SlotDurationMin
	}
	if req.BufferMin != nil {
		existing.BufferMin = *req.BufferMin
	}
	if req.MaxBookingsPerSlot != nil {
		existing.MaxBookingsPerSlot = *req.MaxBookingsPerSlot
	}
	if req.MinNoticeMin != nil {
		existing.MinNoticeMin = *req.MinNoticeMin
	}
	if req.MaxAdvanceDays != nil {
		existing.MaxAdvanceDays = *req.MaxAdvanceDays
	}
	if req.CheckinWindowBeforeMin != nil {
		existing.CheckinWindowBeforeMin = *req.CheckinWindowBeforeMin
	}
	if req.CheckinWindowAfterMin != nil {
		existing.CheckinWindowAfterMin = *req.CheckinWindowAfterMin
	}
	if len(req.WeeklySchedule) > 0 {
		existing.WeeklySchedule = req.WeeklySchedule
	}
	if req.RequireAppSignature != nil {
		existing.RequireAppSignature = *req.RequireAppSignature
	}
	if req.AutoConfirm != nil {
		existing.AutoConfirm = *req.AutoConfirm
	}
	if req.RequireEmail != nil {
		existing.RequireEmail = *req.RequireEmail
	}
	if req.RequirePhone != nil {
		existing.RequirePhone = *req.RequirePhone
	}
	if req.PrivacyNoticeURL != nil {
		existing.PrivacyNoticeURL = strings.TrimSpace(*req.PrivacyNoticeURL)
	}
	if req.WelcomeNote != nil {
		existing.WelcomeNote = strings.TrimSpace(*req.WelcomeNote)
	}
	if req.RotateEmbedSecret || existing.EmbedHMACSecretEnc == "" {
		if _, err := s.ensureEmbedHMACSecret(claims.WorkspaceID, loc.ID, existing, req.RotateEmbedSecret); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	if err := s.repo.UpsertQueueBookingConfig(r.Context(), existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "QUEUE_BOOKING_CONFIG_UPDATED",
		TargetType:  "queue_location",
		TargetID:    loc.ID,
		Severity:    "info",
		DetailsJSON: `{"enabled":` + strconv.FormatBool(existing.Enabled) + `}`,
	})
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleCreateQueueEmbedToken(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "queue:secure_app_embed_and_calendar") {
		return
	}
	loc, err := s.repo.GetQueueLocation(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cfg, err := s.repo.GetQueueBookingConfig(r.Context(), claims.WorkspaceID, loc.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		TTLMinutes  int    `json:"ttl_minutes"`
		ExternalRef string `json:"external_ref"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	if req.TTLMinutes <= 0 || req.TTLMinutes > 1440 {
		req.TTLMinutes = 60
	}
	hadSecret := cfg.EmbedHMACSecretEnc != ""
	secretHex, err := s.ensureEmbedHMACSecret(claims.WorkspaceID, loc.ID, cfg, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !hadSecret {
		_ = s.repo.UpsertQueueBookingConfig(r.Context(), cfg)
	}
	tok, expUnix := mintQueueEmbedToken(secretHex, loc.ID, req.ExternalRef, time.Duration(req.TTLMinutes)*time.Minute, time.Now().UTC())
	baseURL := s.resolvePublicBaseURL(r, loc.PublicBaseURL)
	directURL := strings.TrimRight(baseURL, "/") + "/queue/book/" + url.PathEscape(loc.Slug)
	embedURL := directURL + "?embed=1&et=" + url.QueryEscape(tok)
	iframeSnippet := fmt.Sprintf(`<iframe src="%s" title="%s" style="width:100%%;min-height:640px;border:0;border-radius:12px" loading="lazy" referrerpolicy="strict-origin-when-cross-origin"></iframe>`,
		embedURL, "Booking "+loc.Name)

	writeJSON(w, http.StatusOK, map[string]any{
		"embed_token":    tok,
		"expires_at":     time.Unix(expUnix, 0).UTC().Format(time.RFC3339),
		"direct_url":     directURL,
		"embed_url":      embedURL,
		"iframe_snippet": iframeSnippet,
		"app_headers": map[string]string{
			"X-WhySignage-Embed-Token": tok,
		},
	})
}

func (s *Server) handleListQueueCalendarExceptions(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	loc, err := s.repo.GetQueueLocation(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	list, err := s.repo.ListQueueCalendarExceptions(r.Context(), loc.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleUpsertQueueCalendarException(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "queue:secure_app_embed_and_calendar") {
		return
	}
	loc, err := s.repo.GetQueueLocation(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		ExceptionDate string                `json:"exception_date"`
		IsClosed      bool                  `json:"is_closed"`
		CustomRanges  []db.BookingTimeRange `json:"custom_ranges"`
		Note          string                `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	ex := &db.QueueCalendarException{
		LocationID:    loc.ID,
		WorkspaceID:   claims.WorkspaceID,
		ExceptionDate: req.ExceptionDate,
		IsClosed:      req.IsClosed,
		CustomRanges:  req.CustomRanges,
		Note:          req.Note,
	}
	if err := s.repo.UpsertQueueCalendarException(r.Context(), ex); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, ex)
}

func (s *Server) handleDeleteQueueCalendarException(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteQueueCalendarException(r.Context(), claims.WorkspaceID, r.PathValue("id")); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "calendar exception not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleListQueueAppointments(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	loc, err := s.repo.GetQueueLocation(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	list, err := s.repo.ListQueueAppointments(
		r.Context(),
		claims.WorkspaceID,
		loc.ID,
		r.URL.Query().Get("from"),
		r.URL.Query().Get("to"),
		r.URL.Query().Get("status"),
		r.URL.Query().Get("service_id"),
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleExportQueueAppointmentsCSV(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "queue:secure_app_embed_and_calendar") {
		return
	}
	loc, err := s.repo.GetQueueLocation(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	list, err := s.repo.ListQueueAppointments(
		r.Context(),
		claims.WorkspaceID,
		loc.ID,
		r.URL.Query().Get("from"),
		r.URL.Query().Get("to"),
		r.URL.Query().Get("status"),
		r.URL.Query().Get("service_id"),
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="appointments-%s.csv"`, loc.Slug))
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"reference_code", "appointment_date", "slot_start", "slot_end", "status", "service_name", "customer_name", "customer_email", "customer_phone", "source", "ticket_code", "created_at"})
	for _, a := range list {
		_ = cw.Write([]string{
			a.ReferenceCode, a.AppointmentDate, a.SlotStart, a.SlotEnd, a.Status,
			a.ServiceName, a.CustomerName, a.CustomerEmail, a.CustomerPhone, a.Source, a.TicketCode, a.CreatedAt,
		})
	}
	cw.Flush()
}

func (s *Server) handleCheckInQueueAppointmentAdmin(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	appt, issued, err := s.repo.CheckInQueueAppointment(r.Context(), claims.WorkspaceID, r.PathValue("id"), false, true, time.Now().UTC())
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "appointment not found")
		return
	}
	if errors.Is(err, db.ErrAppointmentInvalidState) || errors.Is(err, db.ErrQueueClosed) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQueueChanged(claims.WorkspaceID, appt.LocationID, "ticket_issued", &issued.Ticket)
	writeJSON(w, http.StatusOK, map[string]any{
		"appointment": appt,
		"ticket":      issued,
	})
}

func (s *Server) handleUpdateQueueAppointmentStatus(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	appt, err := s.repo.UpdateQueueAppointmentStatus(r.Context(), claims.WorkspaceID, r.PathValue("id"), req.Status)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "appointment not found")
		return
	}
	if errors.Is(err, db.ErrAppointmentInvalidState) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, appt)
}

// ---------- Public Booking APIs & Strict Origin Security ----------

func applyStrictBookingAPICORS(w http.ResponseWriter, r *http.Request, allowlist []string) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" || isSameOriginRequest(r) {
		return true
	}
	if matched, ok := isOriginMatchAllowlist(origin, allowlist); ok {
		w.Header().Set("Access-Control-Allow-Origin", matched)
		w.Header().Set("Vary", "Origin")
		return true
	}
	w.Header().Del("Access-Control-Allow-Origin")
	return false
}

func (s *Server) handlePublicQueueBookingCalendar(w http.ResponseWriter, r *http.Request) {
	days := 14
	if rawDays := strings.TrimSpace(r.URL.Query().Get("days")); rawDays != "" {
		if parsed, err := strconv.Atoi(rawDays); err == nil && parsed >= 1 && parsed <= 31 {
			days = parsed
		}
	}
	loc, cfg, services, calendar, err := s.repo.GetPublicBookingCalendar(
		r.Context(),
		r.PathValue("slug"),
		r.URL.Query().Get("from"),
		days,
		time.Now().UTC(),
	)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	allowlist, _ := parseAllowedEmbedOrigins(cfg.AllowedEmbedOrigins)
	applyStrictBookingAPICORS(w, r, allowlist)

	activeServices := make([]db.QueueService, 0, len(services))
	for _, sv := range services {
		if sv.Active {
			activeServices = append(activeServices, sv)
		}
	}
	safeCfg := *cfg
	safeCfg.EmbedHMACSecretEnc = ""
	writeJSON(w, http.StatusOK, map[string]any{
		"location":        loc,
		"booking_config":  safeCfg,
		"services":        activeServices,
		"calendar":        calendar,
		"challenge_token": s.issueBookingChallengeToken(loc.Slug, time.Now().UTC()),
		"locale":          detectPublicLocale(r, loc.DefaultLocale),
	})
}

func (s *Server) handlePublicCreateQueueAppointment(w http.ResponseWriter, r *http.Request) {
	if !s.bookingLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "booking rate limit exceeded")
		return
	}
	loc, err := s.repo.GetQueueLocationBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cfg, err := s.repo.GetQueueBookingConfig(r.Context(), loc.WorkspaceID, loc.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !cfg.Enabled {
		writeError(w, http.StatusForbidden, "advance booking is disabled")
		return
	}

	var req struct {
		ServiceID       string `json:"service_id"`
		AppointmentDate string `json:"appointment_date"`
		SlotStart       string `json:"slot_start"`
		CustomerName    string `json:"customer_name"`
		CustomerEmail   string `json:"customer_email"`
		CustomerPhone   string `json:"customer_phone"`
		CustomerNote    string `json:"customer_note"`
		Locale          string `json:"locale"`
		Source          string `json:"source"`
		ExternalRef     string `json:"external_ref"`
		ChallengeToken  string `json:"challenge_token"`
		EmbedToken      string `json:"embed_token"`
		WebsiteHP       string `json:"website_hp"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	// 1. Honeypot anti-bot trap
	if strings.TrimSpace(req.WebsiteHP) != "" {
		writeError(w, http.StatusBadRequest, "invalid booking submission")
		return
	}

	embedTok := strings.TrimSpace(r.Header.Get("X-WhySignage-Embed-Token"))
	if embedTok == "" {
		embedTok = strings.TrimSpace(req.EmbedToken)
	}
	secretHex := s.getEmbedHMACSecret(loc.WorkspaceID, loc.ID, cfg)
	validEmbedSig := verifyQueueEmbedToken(secretHex, loc.ID, req.ExternalRef, embedTok, time.Now().UTC())

	// 2. Origin allowlist enforcement for browser embed requests
	allowlist, _ := parseAllowedEmbedOrigins(cfg.AllowedEmbedOrigins)
	originAllowed := applyStrictBookingAPICORS(w, r, allowlist)
	if !originAllowed && !validEmbedSig {
		writeError(w, http.StatusForbidden, "origin not allowed for booking embed")
		return
	}

	// 3. Cryptographic Embed/App Signature OR Stateless Challenge Verification
	if cfg.RequireAppSignature && !validEmbedSig {
		writeError(w, http.StatusForbidden, "valid X-WhySignage-Embed-Token signature required")
		return
	}
	if !validEmbedSig && !s.verifyBookingChallengeToken(loc.Slug, req.ChallengeToken, time.Now().UTC()) {
		writeError(w, http.StatusForbidden, "invalid or expired booking challenge token")
		return
	}

	// 4. Field validation
	if strings.TrimSpace(req.CustomerName) == "" {
		writeError(w, http.StatusBadRequest, "customer_name is required")
		return
	}
	if cfg.RequireEmail {
		if strings.TrimSpace(req.CustomerEmail) == "" {
			writeError(w, http.StatusBadRequest, "customer_email is required")
			return
		}
	}
	if strings.TrimSpace(req.CustomerEmail) != "" {
		if _, mErr := mail.ParseAddress(strings.TrimSpace(req.CustomerEmail)); mErr != nil {
			writeError(w, http.StatusBadRequest, "invalid customer_email format")
			return
		}
	}
	if cfg.RequirePhone && strings.TrimSpace(req.CustomerPhone) == "" {
		writeError(w, http.StatusBadRequest, "customer_phone is required")
		return
	}
	if strings.TrimSpace(req.ServiceID) == "" {
		writeError(w, http.StatusBadRequest, "service_id is required")
		return
	}
	if norm, ok := normalizeSupportedLocale(req.Locale); ok {
		req.Locale = norm
	} else {
		req.Locale = detectPublicLocale(r, loc.DefaultLocale)
	}
	src := strings.TrimSpace(req.Source)
	if src == "" {
		if validEmbedSig {
			src = "app"
		} else if !isSameOriginRequest(r) {
			src = "embed"
		} else {
			src = "web"
		}
	}

	appt, err := s.repo.CreateQueueAppointment(r.Context(), db.CreateQueueAppointmentInput{
		LocationID:      loc.ID,
		ServiceID:       req.ServiceID,
		AppointmentDate: strings.TrimSpace(req.AppointmentDate),
		SlotStart:       strings.TrimSpace(req.SlotStart),
		CustomerName:    req.CustomerName,
		CustomerEmail:   req.CustomerEmail,
		CustomerPhone:   req.CustomerPhone,
		CustomerNote:    req.CustomerNote,
		Locale:          req.Locale,
		Source:          src,
		ExternalRef:     req.ExternalRef,
		Now:             time.Now().UTC(),
	})
	if err != nil {
		switch {
		case errors.Is(err, db.ErrNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, db.ErrBookingDisabled):
			writeError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, db.ErrSlotUnavailable), errors.Is(err, db.ErrQueueServiceInactive):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, db.ErrSlotFull), errors.Is(err, db.ErrDuplicateBooking):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	s.dispatchNotifications(loc.WorkspaceID, "queue", map[string]any{
		"event":          "appointment_booked",
		"location_id":    loc.ID,
		"reference_code": appt.ReferenceCode,
		"date":           appt.AppointmentDate,
		"slot_start":     appt.SlotStart,
	})
	baseURL := s.resolvePublicBaseURL(r, loc.PublicBaseURL)
	passURL := strings.TrimRight(baseURL, "/") + "/queue/appointment/" + url.PathEscape(appt.ManageToken)
	qrURL := strings.TrimRight(baseURL, "/") + "/api/v1/public/queue-appointment/" + url.PathEscape(appt.ManageToken) + "/qr.svg"
	writeJSON(w, http.StatusCreated, map[string]any{
		"appointment": appt,
		"pass_url":    passURL,
		"qr_svg_url":  qrURL,
	})
}

func (s *Server) handlePublicQueueBookingQRSVG(w http.ResponseWriter, r *http.Request) {
	loc, err := s.repo.GetQueueLocationBySlug(r.Context(), r.PathValue("slug"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	baseURL := s.resolvePublicBaseURL(r, loc.PublicBaseURL)
	bookURL := strings.TrimRight(baseURL, "/") + "/queue/book/" + url.PathEscape(loc.Slug)
	svg, err := qrcode.RenderSVG(bookURL, 4)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(svg))
}

func (s *Server) handlePublicGetQueueAppointment(w http.ResponseWriter, r *http.Request) {
	appt, err := s.repo.GetQueueAppointmentByManageToken(r.Context(), r.PathValue("token"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "appointment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	loc, _ := s.repo.GetQueueLocation(r.Context(), appt.WorkspaceID, appt.LocationID)
	writeJSON(w, http.StatusOK, map[string]any{
		"appointment": appt,
		"location":    loc,
	})
}

func (s *Server) handlePublicQueueAppointmentQRSVG(w http.ResponseWriter, r *http.Request) {
	appt, err := s.repo.GetQueueAppointmentByManageToken(r.Context(), r.PathValue("token"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "appointment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	loc, _ := s.repo.GetQueueLocation(r.Context(), appt.WorkspaceID, appt.LocationID)
	pubBase := ""
	if loc != nil {
		pubBase = loc.PublicBaseURL
	}
	baseURL := s.resolvePublicBaseURL(r, pubBase)
	passURL := strings.TrimRight(baseURL, "/") + "/queue/appointment/" + url.PathEscape(appt.ManageToken)
	svg, err := qrcode.RenderSVG(passURL, 4)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(svg))
}

func (s *Server) handlePublicCancelQueueAppointment(w http.ResponseWriter, r *http.Request) {
	if !s.bookingLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	appt, err := s.repo.CancelQueueAppointmentByToken(r.Context(), r.PathValue("token"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "appointment not found")
		return
	}
	if errors.Is(err, db.ErrAppointmentInvalidState) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, appt)
}

func (s *Server) handlePublicRescheduleQueueAppointment(w http.ResponseWriter, r *http.Request) {
	if !s.bookingLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	var req struct {
		AppointmentDate string `json:"appointment_date"`
		SlotStart       string `json:"slot_start"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	appt, err := s.repo.RescheduleQueueAppointmentByToken(r.Context(), r.PathValue("token"), req.AppointmentDate, req.SlotStart, time.Now().UTC())
	if err != nil {
		switch {
		case errors.Is(err, db.ErrNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, db.ErrSlotFull), errors.Is(err, db.ErrAppointmentInvalidState):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, db.ErrSlotUnavailable), errors.Is(err, db.ErrBookingDisabled):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, appt)
}

func (s *Server) handlePublicCheckInQueueAppointment(w http.ResponseWriter, r *http.Request) {
	if !s.bookingLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	appt, issued, err := s.repo.CheckInQueueAppointment(r.Context(), "", r.PathValue("token"), true, false, time.Now().UTC())
	if err != nil {
		switch {
		case errors.Is(err, db.ErrNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, db.ErrAppointmentInvalidState), errors.Is(err, db.ErrCheckInOutsideWindow), errors.Is(err, db.ErrQueueClosed):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.broadcastQueueChanged(appt.WorkspaceID, appt.LocationID, "ticket_issued", &issued.Ticket)
	writeJSON(w, http.StatusOK, map[string]any{
		"appointment": appt,
		"ticket":      issued,
	})
}

func (s *Server) handleQueueBookingPage(w http.ResponseWriter, r *http.Request) {
	loc, cfg, services, calendar, err := s.repo.GetPublicBookingCalendar(r.Context(), r.PathValue("slug"), "", 14, time.Now().UTC())
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "queue location not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	allowlist, _ := parseAllowedEmbedOrigins(cfg.AllowedEmbedOrigins)
	if len(allowlist) > 0 {
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self' "+strings.Join(allowlist, " "))
	} else {
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	locale := detectPublicLocale(r, loc.DefaultLocale)
	embedTok := strings.TrimSpace(r.URL.Query().Get("et"))
	parentOrigin := ""
	if len(allowlist) == 1 {
		parentOrigin = allowlist[0]
	} else if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
		if u, uErr := url.Parse(ref); uErr == nil {
			cand := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
			if matched, ok := isOriginMatchAllowlist(cand, allowlist); ok {
				parentOrigin = matched
			}
		}
	}
	challenge := s.issueBookingChallengeToken(loc.Slug, time.Now().UTC())
	_, _ = w.Write([]byte(renderQueueBookingPage(loc, cfg, services, calendar, locale, challenge, embedTok, parentOrigin)))
}

func (s *Server) handleQueueAppointmentPassPage(w http.ResponseWriter, r *http.Request) {
	appt, err := s.repo.GetQueueAppointmentByManageToken(r.Context(), r.PathValue("token"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "appointment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	loc, _ := s.repo.GetQueueLocation(r.Context(), appt.WorkspaceID, appt.LocationID)
	locale := detectPublicLocale(r, appt.Locale)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(renderQueueAppointmentPassPage(loc, appt, locale)))
}
