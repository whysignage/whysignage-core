package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

var clipperErrorMarkers = []string{
	"404 not found",
	"502 bad gateway",
	"503 service unavailable",
	"504 gateway timeout",
	"cloudflare error",
	"attention required! | cloudflare",
	"access denied",
	"enable javascript and cookies to continue",
}

var clipperCookieSelectors = []string{
	"#onetrust-banner-sdk",
	".qc-cmp2-container",
	"#CybotCookiebotDialog",
	".cookie-banner",
	"[aria-label*='cookie']",
}

var tagStripRE = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>|<style\b[^>]*>.*?</style>|<[^>]+>`)

func checkWebClipperHealth(httpStatus int, rawBody []byte) (healthy bool, reason string) {
	if httpStatus >= 400 || httpStatus == 0 {
		return false, fmt.Sprintf("unhealthy HTTP status %d", httpStatus)
	}
	if len(rawBody) < 16 {
		return false, "response body empty or blank"
	}
	// Entropy check: reject monochromatic / uniform byte payloads
	freq := map[byte]int{}
	sample := rawBody
	if len(sample) > 4096 {
		sample = sample[:4096]
	}
	for _, b := range sample {
		freq[b]++
	}
	if len(freq) < 6 {
		return false, "visual entropy check failed (uniform/monochromatic capture)"
	}
	lower := strings.ToLower(string(rawBody))
	for _, marker := range clipperErrorMarkers {
		if strings.Contains(lower, marker) {
			return false, "error marker detected: " + marker
		}
	}
	return true, ""
}

// buildCleanedSnapshotSVG renders a compact offline-ready SVG snapshot from extracted HTML content
// after running Cookie-Banner Killer & selector extraction.
func buildCleanedSnapshotSVG(c *db.AdvWebClipper, rawHTML []byte) string {
	txt := string(rawHTML)
	if sel := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(c.ClipSelector), "#"), "."); sel != "" {
		if idx := strings.Index(txt, sel); idx >= 0 {
			end := idx + 600
			if end > len(txt) {
				end = len(txt)
			}
			txt = txt[idx:end]
		}
	}
	cleanText := strings.Join(strings.Fields(tagStripRE.ReplaceAllString(txt, " ")), " ")
	if len(cleanText) > 220 {
		cleanText = cleanText[:220] + "..."
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="1280" height="720" viewBox="0 0 1280 720"><rect width="1280" height="720" fill="#0f172a"/><rect x="36" y="36" width="1208" height="648" rx="18" fill="#1e293b" stroke="#38bdf8" stroke-width="2"/><text x="72" y="102" fill="#38bdf8" font-family="sans-serif" font-size="28" font-weight="700">%s</text><text x="72" y="150" fill="#94a3b8" font-family="sans-serif" font-size="18">URL: %s · Cookie-Killer: %v</text><text x="72" y="240" fill="#f8fafc" font-family="sans-serif" font-size="24">%s</text></svg>`,
		html.EscapeString(c.Name), html.EscapeString(c.TargetURL), c.HideCookieBanners, html.EscapeString(cleanText))
}

func (s *Server) handleListAdvClippers(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListAdvWebClippers(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateAdvClipper(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "smart-web-clipper:basic_snapshot") {
		return
	}
	var req db.AdvWebClipper
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.TargetURL) == "" {
		writeError(w, http.StatusBadRequest, "name and target_url required")
		return
	}
	if strings.TrimSpace(req.ClipSelector) != "" || strings.TrimSpace(req.CustomCSS) != "" || (req.RefreshIntervalMin > 0 && req.RefreshIntervalMin < 15) {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "smart-web-clipper:css_crop_and_scripts") {
			return
		}
	}
	req.WorkspaceID = claims.WorkspaceID
	if err := s.repo.CreateAdvWebClipper(r.Context(), &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handleUpdateAdvClipper(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cur, err := s.repo.GetAdvWebClipper(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "clipper not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req db.AdvWebClipper
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.ClipSelector) != "" || strings.TrimSpace(req.CustomCSS) != "" || (req.RefreshIntervalMin > 0 && req.RefreshIntervalMin < 15) {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "smart-web-clipper:css_crop_and_scripts") {
			return
		}
	}
	if req.Name != "" {
		cur.Name = req.Name
	}
	if req.TargetURL != "" {
		cur.TargetURL = req.TargetURL
	}
	cur.HideCookieBanners = req.HideCookieBanners
	if req.CustomHideSelectors != nil {
		cur.CustomHideSelectors = req.CustomHideSelectors
	}
	cur.ClipSelector = req.ClipSelector
	cur.CustomCSS = req.CustomCSS
	if req.RefreshIntervalMin > 0 {
		cur.RefreshIntervalMin = req.RefreshIntervalMin
	}
	if req.UserAgentMode != "" {
		cur.UserAgentMode = req.UserAgentMode
	}
	if req.FailureThreshold > 0 {
		cur.FailureThreshold = req.FailureThreshold
	}
	if err := s.repo.UpdateAdvWebClipper(r.Context(), cur); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleDeleteAdvClipper(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteAdvWebClipper(r.Context(), claims.WorkspaceID, r.PathValue("id")); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "clipper not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) captureSingleWebClipper(ctx context.Context, c *db.AdvWebClipper) (updated bool, warning string, err error) {
	ua := "WhySignage-Clipper/2.41 (Desktop)"
	if c.UserAgentMode == "mobile" {
		ua = "WhySignage-Clipper/2.41 (Mobile)"
	}
	raw, code, hdr, fetchErr := s.safeFetchURL(ctx, c.TargetURL, map[string]string{"User-Agent": ua})
	c.LastHTTPStatus = code

	healthy, reason := false, ""
	if fetchErr != nil {
		reason = fetchErr.Error()
	} else {
		healthy, reason = checkWebClipperHealth(code, raw)
	}
	thr := c.FailureThreshold
	if thr <= 0 {
		thr = 3
	}
	if !healthy {
		// Anti-404 Watchdog: DO NOT overwrite last valid snapshot!
		c.ConsecutiveFailures++
		c.LastError = reason
		_ = s.repo.UpdateAdvWebClipper(ctx, c)
		if c.ConsecutiveFailures == thr {
			_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
				WorkspaceID: c.WorkspaceID,
				ActorID:     "system:web-clipper",
				Action:      "WEB_CLIPPER_FAILURE",
				TargetType:  "adv_web_clipper",
				TargetID:    c.ID,
				Severity:    "warning",
				DetailsJSON: fmt.Sprintf(`{"name":%q,"slug":%q,"target_url":%q,"http_status":%d,"failures":%d,"threshold":%d,"error":%q}`,
					c.Name, c.Slug, c.TargetURL, code, c.ConsecutiveFailures, thr, reason),
			})
			alertPayload := map[string]any{
				"clipper_id":           c.ID,
				"name":                 c.Name,
				"slug":                 c.Slug,
				"target_url":           c.TargetURL,
				"http_status":          code,
				"consecutive_failures": c.ConsecutiveFailures,
				"failure_threshold":    thr,
				"error":                reason,
			}
			if s.hub != nil {
				s.hub.BroadcastWorkspace(c.WorkspaceID, "clipper_alert", alertPayload)
			}
			s.dispatchNotifications(c.WorkspaceID, "web_clipper_failure", alertPayload)
		}
		return false, reason, nil
	}
	prevFailures := c.ConsecutiveFailures

	ct := strings.ToLower(hdr.Get("Content-Type"))
	if strings.HasPrefix(ct, "image/") && !strings.Contains(ct, "svg") {
		c.SnapshotMime = strings.Split(ct, ";")[0]
		c.SnapshotB64 = base64.StdEncoding.EncodeToString(raw)
		c.SnapshotSHA256 = sha256HexBytes(raw)
	} else {
		svg := buildCleanedSnapshotSVG(c, raw)
		c.SnapshotMime = "image/svg+xml"
		c.SnapshotB64 = base64.StdEncoding.EncodeToString([]byte(svg))
		c.SnapshotSHA256 = sha256HexBytes([]byte(svg))
	}
	c.ConsecutiveFailures = 0
	c.LastError = ""
	c.SnapshotAt = time.Now().UTC().Format(time.RFC3339)
	if uErr := s.repo.UpdateAdvWebClipper(ctx, c); uErr != nil {
		return false, "", uErr
	}
	if prevFailures >= thr {
		_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
			WorkspaceID: c.WorkspaceID,
			ActorID:     "system:web-clipper",
			Action:      "WEB_CLIPPER_RECOVERED",
			TargetType:  "adv_web_clipper",
			TargetID:    c.ID,
			Severity:    "info",
			DetailsJSON: fmt.Sprintf(`{"name":%q,"slug":%q,"target_url":%q,"http_status":%d,"previous_failures":%d}`,
				c.Name, c.Slug, c.TargetURL, code, prevFailures),
		})
		recPayload := map[string]any{
			"clipper_id":        c.ID,
			"name":              c.Name,
			"slug":              c.Slug,
			"target_url":        c.TargetURL,
			"http_status":       code,
			"previous_failures": prevFailures,
		}
		if s.hub != nil {
			s.hub.BroadcastWorkspace(c.WorkspaceID, "clipper_recovered", recPayload)
		}
		s.dispatchNotifications(c.WorkspaceID, "web_clipper_recovered", recPayload)
	}
	return true, "", nil
}

func (s *Server) handleCaptureAdvClipper(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "smart-web-clipper:basic_snapshot") {
		return
	}
	c, err := s.repo.GetAdvWebClipper(r.Context(), claims.WorkspaceID, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "clipper not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, warning, capErr := s.captureSingleWebClipper(r.Context(), c)
	if capErr != nil {
		writeError(w, http.StatusInternalServerError, capErr.Error())
		return
	}
	if !updated {
		writeJSON(w, http.StatusOK, map[string]any{
			"updated":                 false,
			"watchdog_kept_last_good": c.SnapshotB64 != "",
			"warning":                 warning,
			"consecutive_failures":    c.ConsecutiveFailures,
			"skip_slide":              c.ConsecutiveFailures >= c.FailureThreshold,
			"clipper":                 c,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"updated":          true,
		"cookie_selectors": clipperCookieSelectors,
		"clipper":          c,
	})
}

func (s *Server) handlePublicAdvClipperSnapshot(w http.ResponseWriter, r *http.Request) {
	c, err := s.repo.GetAdvWebClipperBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || c == nil {
		writeError(w, http.StatusNotFound, "clipper not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":                 c.Name,
		"slug":                 c.Slug,
		"refresh_interval_min": c.RefreshIntervalMin,
		"snapshot_mime":        c.SnapshotMime,
		"snapshot_b64":         c.SnapshotB64,
		"snapshot_sha256":      c.SnapshotSHA256,
		"snapshot_at":          c.SnapshotAt,
		"consecutive_failures": c.ConsecutiveFailures,
		"skip_slide":           c.ConsecutiveFailures >= c.FailureThreshold,
		"last_error":           c.LastError,
	})
}
