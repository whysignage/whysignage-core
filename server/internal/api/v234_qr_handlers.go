package api

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/qrcode"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

func (s *Server) registerV234QRRoutes(mux *http.ServeMux) {
	// Authenticated Backoffice Endpoints
	mux.HandleFunc("GET /api/v1/qr/campaigns", s.requireAnyPermission(s.handleListQRCampaigns, rbac.PermQRRead, rbac.PermDevicesRead))
	mux.HandleFunc("POST /api/v1/qr/campaigns", s.requireAnyPermission(s.handleCreateQRCampaign, rbac.PermQRManage, rbac.PermTemplatesWrite))
	mux.HandleFunc("GET /api/v1/qr/campaigns/{id}", s.requireAnyPermission(s.handleGetQRCampaign, rbac.PermQRRead, rbac.PermDevicesRead))
	mux.HandleFunc("PUT /api/v1/qr/campaigns/{id}", s.requireAnyPermission(s.handleUpdateQRCampaign, rbac.PermQRManage, rbac.PermQROperate, rbac.PermTemplatesWrite))
	mux.HandleFunc("DELETE /api/v1/qr/campaigns/{id}", s.requireAnyPermission(s.handleDeleteQRCampaign, rbac.PermQRManage, rbac.PermWorkspaceManage))

	mux.HandleFunc("GET /api/v1/qr/campaigns/{id}/analytics", s.requireAnyPermission(s.handleQRAnalytics, rbac.PermQRRead, rbac.PermAnalyticsRead, rbac.PermDevicesRead))
	mux.HandleFunc("GET /api/v1/qr/campaigns/{id}/submissions", s.requireAnyPermission(s.handleListQRSubmissions, rbac.PermQRRead, rbac.PermDevicesRead))
	mux.HandleFunc("GET /api/v1/qr/campaigns/{id}/submissions.csv", s.requireAnyPermission(s.handleExportQRSubmissionsCSV, rbac.PermQRRead, rbac.PermAnalyticsRead))
	mux.HandleFunc("POST /api/v1/qr/campaigns/{id}/quick-playlist", s.requireAnyPermission(s.handleQRQuickPlaylist, rbac.PermPlaylistsWrite, rbac.PermQRManage))

	// Public Dynamic QR Shortlink, Downloadable SVG, Wi-Fi/vCard/Form Portal & Monitor Display
	mux.HandleFunc("GET /q/{code}", s.handlePublicQRResolve)
	mux.HandleFunc("GET /qr/display/{code}", s.handleQRDisplayPage)
	mux.HandleFunc("POST /api/v1/public/qr-submit/{code}", s.handlePublicQRFormSubmit)
	mux.HandleFunc("GET /api/v1/public/qr/{code}/vcard.vcf", s.handlePublicQRVCardDownload)
	mux.HandleFunc("GET /api/v1/public/qr/{code}/qr.svg", s.handlePublicQRSVG)
	mux.HandleFunc("GET /api/v1/public/qr/{code}/state", s.handlePublicQRState)
}

func sanitizeHexColor(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if len(s) != 7 || s[0] != '#' {
		return fallback
	}
	for i := 1; i < 7; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return fallback
		}
	}
	return strings.ToLower(s)
}

func hashQRClientIP(ip string) string {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("whysignage-qr:" + ip))
	return hex.EncodeToString(sum[:16])
}

func detectQROperatingSystem(ua string) string {
	u := strings.ToLower(ua)
	switch {
	case strings.Contains(u, "iphone") || strings.Contains(u, "ipad") || strings.Contains(u, "ios"):
		return "ios"
	case strings.Contains(u, "android"):
		return "android"
	case strings.Contains(u, "windows"):
		return "windows"
	case strings.Contains(u, "mac os") || strings.Contains(u, "macintosh"):
		return "macos"
	case strings.Contains(u, "linux"):
		return "linux"
	default:
		return "other"
	}
}

func escapeQRWifiField(v string) string {
	r := strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, `:`, `\:`, `"`, `\"`)
	return r.Replace(strings.ReplaceAll(strings.ReplaceAll(v, "\r", ""), "\n", ""))
}

func buildQRWifiPayload(c *db.QRCampaign) string {
	enc := strings.ToUpper(strings.TrimSpace(c.WifiEncryption))
	if enc != "WEP" && enc != "NOPASS" {
		enc = "WPA"
	}
	if enc == "NOPASS" {
		enc = "nopass"
	}
	hidden := "false"
	if c.WifiHidden {
		hidden = "true"
	}
	ssid := escapeQRWifiField(c.WifiSSID)
	pass := escapeQRWifiField(c.WifiPassword)
	if enc == "nopass" {
		return fmt.Sprintf("WIFI:T:nopass;S:%s;H:%s;;", ssid, hidden)
	}
	return fmt.Sprintf("WIFI:T:%s;S:%s;P:%s;H:%s;;", enc, ssid, pass, hidden)
}

func (s *Server) resolveQRShortURL(r *http.Request, c *db.QRCampaign) string {
	base := strings.TrimRight(strings.TrimSpace(c.PublicBaseURL), "/")
	if base == "" && r != nil {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		if host := strings.TrimSpace(r.Host); host != "" {
			base = scheme + "://" + host
		}
	}
	return base + "/q/" + url.PathEscape(c.ShortCode)
}

func buildQRContentRedirectURL(c *db.QRCampaign) string {
	ref := strings.TrimSpace(c.ContentRef)
	kind := strings.ToLower(strings.TrimSpace(c.ContentKind))
	if strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "https://") || strings.HasPrefix(ref, "http://") {
		return ref
	}
	if ref == "" {
		return "/"
	}
	switch kind {
	case "menu":
		return "/menu/" + url.PathEscape(ref)
	case "queue":
		return "/queue/" + url.PathEscape(ref)
	case "wayfinder":
		return "/wayfinder/" + url.PathEscape(ref)
	case "weather":
		return "/weather/board/" + url.PathEscape(ref)
	case "airport":
		return "/airport/board/" + url.PathEscape(ref)
	case "playlist":
		return "/api/v1/public/playlist/" + url.PathEscape(ref)
	default:
		return "/" + url.PathEscape(ref)
	}
}

func buildQRTargetRedirectURL(c *db.QRCampaign) string {
	raw := strings.TrimSpace(c.TargetURL)
	if raw == "" {
		return "/"
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "/"
	}
	if u.Scheme != "" && !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return "/"
	}
	q := u.Query()
	if strings.TrimSpace(c.UTMSource) != "" && q.Get("utm_source") == "" {
		q.Set("utm_source", strings.TrimSpace(c.UTMSource))
	}
	if strings.TrimSpace(c.UTMMedium) != "" && q.Get("utm_medium") == "" {
		q.Set("utm_medium", strings.TrimSpace(c.UTMMedium))
	}
	if strings.TrimSpace(c.UTMCampaign) != "" && q.Get("utm_campaign") == "" {
		q.Set("utm_campaign", strings.TrimSpace(c.UTMCampaign))
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func (s *Server) broadcastQRChanged(workspaceID, campaignID, event string, totalScans int) {
	s.hub.BroadcastWorkspace(workspaceID, "qr_updated", map[string]any{
		"campaign_id": campaignID,
		"event":       event,
		"total_scans": totalScans,
	})
}

func (s *Server) handleListQRCampaigns(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	items, err := s.repo.ListQRCampaigns(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateQRCampaign(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		ShortCode       string          `json:"short_code"`
		Name            string          `json:"name"`
		Description     string          `json:"description"`
		TargetType      string          `json:"target_type"`
		TargetURL       string          `json:"target_url"`
		ContentKind     string          `json:"content_kind"`
		ContentRef      string          `json:"content_ref"`
		WifiSSID        string          `json:"wifi_ssid"`
		WifiPassword    string          `json:"wifi_password"`
		WifiEncryption  string          `json:"wifi_encryption"`
		WifiHidden      bool            `json:"wifi_hidden"`
		VCard           db.QRVCard      `json:"vcard"`
		FormSchema      db.QRFormSchema `json:"form_schema"`
		UTMSource       string          `json:"utm_source"`
		UTMMedium       string          `json:"utm_medium"`
		UTMCampaign     string          `json:"utm_campaign"`
		Active          *bool           `json:"active"`
		ExpiresAt       string          `json:"expires_at"`
		ForegroundColor string          `json:"foreground_color"`
		BackgroundColor string          `json:"background_color"`
		DisplayTitle    string          `json:"display_title"`
		DisplaySubtitle string          `json:"display_subtitle"`
		DefaultLocale   string          `json:"default_locale"`
		PublicBaseURL   string          `json:"public_base_url"`
		QRMode          string          `json:"qr_mode"`
		OneTimeTTLSec   int             `json:"one_time_ttl_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "campaign name is required")
		return
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	loc := "en"
	if norm, ok := normalizeSupportedLocale(req.DefaultLocale); ok {
		loc = norm
	}
	c := &db.QRCampaign{
		WorkspaceID:     claims.WorkspaceID,
		ShortCode:       req.ShortCode,
		Name:            strings.TrimSpace(req.Name),
		Description:     strings.TrimSpace(req.Description),
		TargetType:      req.TargetType,
		TargetURL:       strings.TrimSpace(req.TargetURL),
		ContentKind:     strings.TrimSpace(req.ContentKind),
		ContentRef:      strings.TrimSpace(req.ContentRef),
		WifiSSID:        strings.TrimSpace(req.WifiSSID),
		WifiPassword:    req.WifiPassword,
		WifiEncryption:  req.WifiEncryption,
		WifiHidden:      req.WifiHidden,
		VCard:           req.VCard,
		FormSchema:      req.FormSchema,
		UTMSource:       strings.TrimSpace(req.UTMSource),
		UTMMedium:       strings.TrimSpace(req.UTMMedium),
		UTMCampaign:     strings.TrimSpace(req.UTMCampaign),
		Active:          active,
		ExpiresAt:       strings.TrimSpace(req.ExpiresAt),
		ForegroundColor: sanitizeHexColor(req.ForegroundColor, "#111827"),
		BackgroundColor: sanitizeHexColor(req.BackgroundColor, "#ffffff"),
		DisplayTitle:    strings.TrimSpace(req.DisplayTitle),
		DisplaySubtitle: strings.TrimSpace(req.DisplaySubtitle),
		DefaultLocale:   loc,
		PublicBaseURL:   strings.TrimSpace(req.PublicBaseURL),
		QRMode:          req.QRMode,
		OneTimeTTLSec:   req.OneTimeTTLSec,
	}
	if err := s.repo.CreateQRCampaign(r.Context(), c); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastQRChanged(claims.WorkspaceID, c.ID, "campaign_created", c.TotalScans)
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleGetQRCampaign(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	c, err := s.repo.GetQRCampaign(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr campaign not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if c.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleUpdateQRCampaign(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetQRCampaign(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr campaign not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Name            *string          `json:"name"`
		Description     *string          `json:"description"`
		TargetType      *string          `json:"target_type"`
		TargetURL       *string          `json:"target_url"`
		ContentKind     *string          `json:"content_kind"`
		ContentRef      *string          `json:"content_ref"`
		WifiSSID        *string          `json:"wifi_ssid"`
		WifiPassword    *string          `json:"wifi_password"`
		WifiEncryption  *string          `json:"wifi_encryption"`
		WifiHidden      *bool            `json:"wifi_hidden"`
		VCard           *db.QRVCard      `json:"vcard"`
		FormSchema      *db.QRFormSchema `json:"form_schema"`
		UTMSource       *string          `json:"utm_source"`
		UTMMedium       *string          `json:"utm_medium"`
		UTMCampaign     *string          `json:"utm_campaign"`
		Active          *bool            `json:"active"`
		ExpiresAt       *string          `json:"expires_at"`
		ForegroundColor *string          `json:"foreground_color"`
		BackgroundColor *string          `json:"background_color"`
		DisplayTitle    *string          `json:"display_title"`
		DisplaySubtitle *string          `json:"display_subtitle"`
		DefaultLocale   *string          `json:"default_locale"`
		PublicBaseURL   *string          `json:"public_base_url"`
		QRMode          *string          `json:"qr_mode"`
		OneTimeTTLSec   *int             `json:"one_time_ttl_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	// ShortCode stays immutable across edits so printed labels/posters remain valid forever.
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		existing.Description = strings.TrimSpace(*req.Description)
	}
	if req.TargetType != nil {
		existing.TargetType = *req.TargetType
	}
	if req.TargetURL != nil {
		existing.TargetURL = strings.TrimSpace(*req.TargetURL)
	}
	if req.ContentKind != nil {
		existing.ContentKind = strings.TrimSpace(*req.ContentKind)
	}
	if req.ContentRef != nil {
		existing.ContentRef = strings.TrimSpace(*req.ContentRef)
	}
	if req.WifiSSID != nil {
		existing.WifiSSID = strings.TrimSpace(*req.WifiSSID)
	}
	if req.WifiPassword != nil {
		existing.WifiPassword = *req.WifiPassword
	}
	if req.WifiEncryption != nil {
		existing.WifiEncryption = *req.WifiEncryption
	}
	if req.WifiHidden != nil {
		existing.WifiHidden = *req.WifiHidden
	}
	if req.VCard != nil {
		existing.VCard = *req.VCard
	}
	if req.FormSchema != nil {
		existing.FormSchema = *req.FormSchema
	}
	if req.UTMSource != nil {
		existing.UTMSource = strings.TrimSpace(*req.UTMSource)
	}
	if req.UTMMedium != nil {
		existing.UTMMedium = strings.TrimSpace(*req.UTMMedium)
	}
	if req.UTMCampaign != nil {
		existing.UTMCampaign = strings.TrimSpace(*req.UTMCampaign)
	}
	if req.Active != nil {
		existing.Active = *req.Active
	}
	if req.ExpiresAt != nil {
		existing.ExpiresAt = strings.TrimSpace(*req.ExpiresAt)
	}
	if req.ForegroundColor != nil {
		existing.ForegroundColor = sanitizeHexColor(*req.ForegroundColor, existing.ForegroundColor)
	}
	if req.BackgroundColor != nil {
		existing.BackgroundColor = sanitizeHexColor(*req.BackgroundColor, existing.BackgroundColor)
	}
	if req.DisplayTitle != nil {
		existing.DisplayTitle = strings.TrimSpace(*req.DisplayTitle)
	}
	if req.DisplaySubtitle != nil {
		existing.DisplaySubtitle = strings.TrimSpace(*req.DisplaySubtitle)
	}
	if req.DefaultLocale != nil {
		if norm, ok := normalizeSupportedLocale(*req.DefaultLocale); ok {
			existing.DefaultLocale = norm
		}
	}
	if req.PublicBaseURL != nil {
		existing.PublicBaseURL = strings.TrimSpace(*req.PublicBaseURL)
	}
	if req.QRMode != nil {
		existing.QRMode = db.NormalizeQRSecurityMode(*req.QRMode, existing.QRMode)
	}
	if req.OneTimeTTLSec != nil && *req.OneTimeTTLSec > 0 {
		existing.OneTimeTTLSec = *req.OneTimeTTLSec
	}
	if err := s.repo.UpdateQRCampaign(r.Context(), existing); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastQRChanged(claims.WorkspaceID, existing.ID, "campaign_updated", existing.TotalScans)
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteQRCampaign(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	existing, err := s.repo.GetQRCampaign(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr campaign not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteQRCampaign(r.Context(), existing.ID, claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQRChanged(claims.WorkspaceID, existing.ID, "campaign_deleted", 0)
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleQRAnalytics(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	c, err := s.repo.GetQRCampaign(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr campaign not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if c.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	an, err := s.repo.GetQRAnalytics(r.Context(), c.ID, claims.WorkspaceID, r.URL.Query().Get("date_from"), r.URL.Query().Get("date_to"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, an)
}

func (s *Server) handleListQRSubmissions(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	c, err := s.repo.GetQRCampaign(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr campaign not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if c.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, convErr := strconv.Atoi(raw); convErr == nil && n > 0 && n <= 500 {
			limit = n
		}
	}
	subs, err := s.repo.ListQRFormSubmissions(r.Context(), c.ID, claims.WorkspaceID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, subs)
}

func (s *Server) handleExportQRSubmissionsCSV(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	c, err := s.repo.GetQRCampaign(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr campaign not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if c.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	subs, err := s.repo.ListQRFormSubmissions(r.Context(), c.ID, claims.WorkspaceID, 500)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="qr-%s-submissions.csv"`, c.ShortCode))
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"id", "name", "email", "phone", "company", "notes", "consent", "locale", "created_at"})
	for _, sub := range subs {
		consentStr := "false"
		if sub.Consent {
			consentStr = "true"
		}
		_ = cw.Write([]string{
			menuCSVCell(sub.ID),
			menuCSVCell(sub.Name),
			menuCSVCell(sub.Email),
			menuCSVCell(sub.Phone),
			menuCSVCell(sub.Company),
			menuCSVCell(sub.Notes),
			consentStr,
			menuCSVCell(sub.Locale),
			menuCSVCell(sub.CreatedAt),
		})
	}
	cw.Flush()
}

func (s *Server) handleQRQuickPlaylist(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	c, err := s.repo.GetQRCampaign(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr campaign not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if c.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Locale string `json:"locale"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	loc := c.DefaultLocale
	if norm, ok := normalizeSupportedLocale(req.Locale); ok {
		loc = norm
	}
	displayURL := "/qr/display/" + url.PathEscape(c.ShortCode) + "?locale=" + url.QueryEscape(loc)
	p := &db.Playlist{
		WorkspaceID: claims.WorkspaceID,
		Name:        "QR Monitor · " + c.Name,
		Items: []protocol.PlaylistItemSpec{
			{
				ID:         "qr-display-" + c.ShortCode,
				Type:       "url",
				URL:        displayURL,
				DurationMs: 3600000,
				Infinite:   true,
				Order:      1,
			},
		},
	}
	if err := s.repo.SavePlaylist(r.Context(), p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handlePublicQRResolve(w http.ResponseWriter, r *http.Request) {
	c, err := s.repo.GetQRCampaignByCode(r.Context(), r.PathValue("code"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr campaign not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	loc := detectPublicLocale(r, c.DefaultLocale)
	if !db.IsQRCampaignUsable(c, time.Now().UTC()) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusGone)
		_, _ = w.Write([]byte(renderQRPausedPage(c, loc)))
		return
	}

	formClaimToken := ""
	if c.QRMode == db.QRModeOneTimeDisplay {
		qt := strings.TrimSpace(r.URL.Query().Get("qt"))
		if c.TargetType == "form" {
			claimed, nextTok, qErr := s.repo.ClaimScreenQRToken(r.Context(), db.QRScopeQRHub, c.ID, qt, 900, c.OneTimeTTLSec)
			if qErr != nil {
				s.writeQRTokenError(w, qErr)
				return
			}
			formClaimToken = claimed.ClaimToken
			nextStr := ""
			if nextTok != nil {
				nextStr = nextTok.Token
			}
			s.broadcastQRRotated(c.WorkspaceID, db.QRScopeQRHub, c.ID, c.ShortCode, claimed.ScreenID, nextStr, "claimed")
		} else {
			_, nextTok, qErr := s.repo.ConsumeQRTokenOrClaim(r.Context(), db.QRScopeQRHub, c.ID, qt, "", c.OneTimeTTLSec)
			if qErr != nil {
				s.writeQRTokenError(w, qErr)
				return
			}
			if nextTok != nil {
				s.broadcastQRRotated(c.WorkspaceID, db.QRScopeQRHub, c.ID, c.ShortCode, nextTok.ScreenID, nextTok.Token, "consumed")
			}
		}
	}

	ua := r.UserAgent()
	_ = s.repo.RecordQRScan(
		r.Context(),
		c,
		hashQRClientIP(clientIP(r)),
		detectQROperatingSystem(ua),
		r.Referer(),
		loc,
	)
	s.broadcastQRChanged(c.WorkspaceID, c.ID, "qr_scanned", c.TotalScans+1)

	switch c.TargetType {
	case "url":
		dest := buildQRTargetRedirectURL(c)
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, dest, http.StatusFound)
	case "content":
		dest := buildQRContentRedirectURL(c)
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, dest, http.StatusFound)
	case "wifi":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(renderQRWifiPage(c, loc, s.resolveQRShortURL(r, c))))
	case "form":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(renderQRFormPage(c, loc, formClaimToken)))
	case "vcard":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(renderQRVCardPage(c, loc)))
	default:
		dest := buildQRTargetRedirectURL(c)
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, dest, http.StatusFound)
	}
}

func (s *Server) handlePublicQRFormSubmit(w http.ResponseWriter, r *http.Request) {
	if s.qrLimiter != nil && !s.qrLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	c, err := s.repo.GetQRCampaignByCode(r.Context(), r.PathValue("code"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr campaign not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !db.IsQRCampaignUsable(c, time.Now().UTC()) {
		writeError(w, http.StatusGone, db.ErrQRCampaignDisabled.Error())
		return
	}
	var req struct {
		Name         string            `json:"name"`
		Email        string            `json:"email"`
		Phone        string            `json:"phone"`
		Company      string            `json:"company"`
		Notes        string            `json:"notes"`
		Consent      bool              `json:"consent"`
		Locale       string            `json:"locale"`
		Extra        map[string]string `json:"extra"`
		QRToken      string            `json:"qr_token"`
		QRClaimToken string            `json:"qr_claim_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" && strings.TrimSpace(req.Email) == "" && strings.TrimSpace(req.Phone) == "" {
		writeError(w, http.StatusBadRequest, "at least name, email or phone is required")
		return
	}
	if c.QRMode == db.QRModeOneTimeDisplay {
		_, nextTok, qErr := s.repo.ConsumeQRTokenOrClaim(
			r.Context(), db.QRScopeQRHub, c.ID, strings.TrimSpace(req.QRToken), strings.TrimSpace(req.QRClaimToken), c.OneTimeTTLSec,
		)
		if qErr != nil {
			s.writeQRTokenError(w, qErr)
			return
		}
		if nextTok != nil {
			s.broadcastQRRotated(c.WorkspaceID, db.QRScopeQRHub, c.ID, c.ShortCode, nextTok.ScreenID, nextTok.Token, "consumed")
		}
	}
	loc := detectPublicLocale(r, c.DefaultLocale)
	if norm, ok := normalizeSupportedLocale(req.Locale); ok {
		loc = norm
	}
	sub := &db.QRFormSubmission{
		CampaignID:  c.ID,
		WorkspaceID: c.WorkspaceID,
		Name:        strings.TrimSpace(req.Name),
		Email:       strings.TrimSpace(req.Email),
		Phone:       strings.TrimSpace(req.Phone),
		Company:     strings.TrimSpace(req.Company),
		Notes:       strings.TrimSpace(req.Notes),
		Consent:     req.Consent,
		Extra:       req.Extra,
		Locale:      loc,
		IPHash:      hashQRClientIP(clientIP(r)),
	}
	if err := s.repo.CreateQRFormSubmission(r.Context(), sub); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastQRChanged(c.WorkspaceID, c.ID, "form_submitted", c.TotalScans)
	s.dispatchNotifications(c.WorkspaceID, "qr_form_submitted", map[string]any{
		"campaign_id":   c.ID,
		"short_code":    c.ShortCode,
		"campaign_name": c.Name,
		"submission_id": sub.ID,
		"name":          sub.Name,
		"email":         sub.Email,
	})
	writeJSON(w, http.StatusCreated, sub)
}

func cleanVCardLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func (s *Server) handlePublicQRVCardDownload(w http.ResponseWriter, r *http.Request) {
	c, err := s.repo.GetQRCampaignByCode(r.Context(), r.PathValue("code"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr campaign not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	vc := c.VCard
	fn := cleanVCardLine(vc.FullName)
	if fn == "" {
		fn = cleanVCardLine(c.Name)
	}
	var b strings.Builder
	b.WriteString("BEGIN:VCARD\r\n")
	b.WriteString("VERSION:3.0\r\n")
	b.WriteString("FN:" + fn + "\r\n")
	if v := cleanVCardLine(vc.Org); v != "" {
		b.WriteString("ORG:" + v + "\r\n")
	}
	if v := cleanVCardLine(vc.Title); v != "" {
		b.WriteString("TITLE:" + v + "\r\n")
	}
	if v := cleanVCardLine(vc.Phone); v != "" {
		b.WriteString("TEL;TYPE=CELL,VOICE:" + v + "\r\n")
	}
	if v := cleanVCardLine(vc.Email); v != "" {
		b.WriteString("EMAIL;TYPE=INTERNET:" + v + "\r\n")
	}
	if v := cleanVCardLine(vc.Website); v != "" {
		b.WriteString("URL:" + v + "\r\n")
	}
	if v := cleanVCardLine(vc.Address); v != "" {
		b.WriteString("ADR;TYPE=WORK:;;" + v + ";;;;\r\n")
	}
	b.WriteString("END:VCARD\r\n")

	w.Header().Set("Content-Type", "text/vcard; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="contact-%s.vcf"`, c.ShortCode))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(b.String()))
}

func (s *Server) handlePublicQRSVG(w http.ResponseWriter, r *http.Request) {
	c, err := s.repo.GetQRCampaignByCode(r.Context(), r.PathValue("code"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr campaign not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	payload := s.resolveQRShortURL(r, c)
	screenID := db.NormalizeQRScreenID(r.URL.Query().Get("screen_id"))
	download := r.URL.Query().Get("download") == "1"
	isWifiDirect := r.URL.Query().Get("kind") == "wifi" || (c.TargetType == "wifi" && r.URL.Query().Get("direct") == "1")
	if isWifiDirect {
		payload = buildQRWifiPayload(c)
	} else if c.QRMode == db.QRModeOneTimeDisplay && !download {
		tok, tErr := s.repo.IssueOrGetScreenQRToken(
			r.Context(), db.QRScopeQRHub, c.WorkspaceID, c.ID, c.ShortCode,
			screenID, "", "", c.OneTimeTTLSec, r.URL.Query().Get("refresh") == "1",
		)
		if tErr != nil {
			writeError(w, http.StatusInternalServerError, tErr.Error())
			return
		}
		payload = appendURLQueryParam(payload, "qt", tok.Token)
		w.Header().Set("X-WhySignage-QR-Token", tok.Token)
		w.Header().Set("X-WhySignage-Screen-ID", tok.ScreenID)
	}
	svg, err := qrcode.RenderSVG(payload, 3)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "qr encode failed")
		return
	}
	fg := sanitizeHexColor(c.ForegroundColor, "#111827")
	bg := sanitizeHexColor(c.BackgroundColor, "#ffffff")
	svg = strings.NewReplacer(
		`fill="#ffffff"`, `fill="`+bg+`"`,
		`fill="#000000"`, `fill="`+fg+`"`,
	).Replace(svg)

	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="qr-%s.svg"`, c.ShortCode))
	}
	_, _ = w.Write([]byte(svg))
}

func (s *Server) handlePublicQRState(w http.ResponseWriter, r *http.Request) {
	c, err := s.repo.GetQRCampaignByCode(r.Context(), r.PathValue("code"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr campaign not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	loc := detectPublicLocale(r, c.DefaultLocale)
	now := time.Now().UTC()
	active := db.IsQRCampaignUsable(c, now)
	state := map[string]any{
		"id":               c.ID,
		"short_code":       c.ShortCode,
		"name":             c.Name,
		"target_type":      c.TargetType,
		"display_title":    c.DisplayTitle,
		"display_subtitle": c.DisplaySubtitle,
		"foreground_color": c.ForegroundColor,
		"background_color": c.BackgroundColor,
		"active":           active,
		"total_scans":      c.TotalScans,
		"qr_mode":          c.QRMode,
		"one_time_ttl_sec": c.OneTimeTTLSec,
		"revoked_version":  c.RevokedVersion,
		"short_url":        s.resolveQRShortURL(r, c),
		"qr_svg_url":       "/api/v1/public/qr/" + url.PathEscape(c.ShortCode) + "/qr.svg",
		"locale":           loc,
	}
	if label := strings.TrimSpace(c.FormSchema.DailyCountLabel); active && c.TargetType == "form" && label != "" {
		if count, err := s.repo.QRDailySubmissions(r.Context(), c, now); err == nil {
			state["daily_count_label"] = label
			state["submissions_today"] = count
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleQRDisplayPage(w http.ResponseWriter, r *http.Request) {
	c, err := s.repo.GetQRCampaignByCode(r.Context(), r.PathValue("code"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "qr campaign not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	loc := detectPublicLocale(r, c.DefaultLocale)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(renderQRDisplayPage(c, loc, s.resolveQRShortURL(r, c))))
}
