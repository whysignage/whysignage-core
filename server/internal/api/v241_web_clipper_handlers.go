package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/websocket"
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

func findChromiumBinary() string {
	if custom := strings.TrimSpace(os.Getenv("CHROMIUM_BIN")); custom != "" {
		if info, err := os.Stat(custom); err == nil && !info.IsDir() {
			return custom
		}
		if p, err := exec.LookPath(custom); err == nil {
			return p
		}
	}
	for _, cand := range []string{
		"chromium",
		"chromium-browser",
		"google-chrome",
		"google-chrome-stable",
		"/usr/bin/chromium",
		"/usr/bin/chromium-browser",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	} {
		if p, err := exec.LookPath(cand); err == nil {
			return p
		}
	}
	return ""
}

func reserveLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	addr, _ := ln.Addr().(*net.TCPAddr)
	if addr == nil {
		return 0, errors.New("no tcp port allocated")
	}
	return addr.Port, nil
}

func captureWithHeadlessChromium(ctx context.Context, bin string, c *db.AdvWebClipper) ([]byte, error) {
	tmpDir, err := os.MkdirTemp("", "ws-clipper-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	wPx, hPx := 1920, 1080
	ua := "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) WhySignage-Clipper/2.43 Chrome/131.0.0.0 Safari/537.36"
	if c.UserAgentMode == "mobile" {
		wPx, hPx = 430, 932
		ua = "Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 (KHTML, like Gecko) WhySignage-Clipper/2.43 Mobile Safari/537.36"
	}

	port, err := reserveLoopbackPort()
	if err == nil {
		if pngBytes, cdpErr := captureChromiumCDP(ctx, bin, tmpDir, port, c, wPx, hPx, ua); cdpErr == nil && len(pngBytes) > 0 {
			return pngBytes, nil
		}
	}

	// Headless CLI screenshot fallback (works with both stock Chromium and lightweight wrapper scripts)
	outPng := filepath.Join(tmpDir, "clip.png")
	runCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	args := []string{
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		"--disable-dev-shm-usage",
		"--hide-scrollbars",
		fmt.Sprintf("--user-agent=%s", ua),
		fmt.Sprintf("--window-size=%d,%d", wPx, hPx),
		fmt.Sprintf("--user-data-dir=%s", tmpDir),
		fmt.Sprintf("--screenshot=%s", outPng),
		c.TargetURL,
	}
	cmd := exec.CommandContext(runCtx, bin, args...)
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("headless chromium capture: %w", err)
	}
	rawPng, err := os.ReadFile(outPng)
	if err != nil || len(rawPng) < 16 {
		return nil, errors.New("headless chromium did not produce PNG output")
	}
	return rawPng, nil
}

func captureChromiumCDP(ctx context.Context, bin, userDataDir string, port int, c *db.AdvWebClipper, wPx, hPx int, ua string) ([]byte, error) {
	runCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, bin,
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		"--disable-dev-shm-usage",
		"--hide-scrollbars",
		"--remote-debugging-address=127.0.0.1",
		fmt.Sprintf("--remote-debugging-port=%d", port),
		fmt.Sprintf("--user-data-dir=%s", userDataDir),
		fmt.Sprintf("--window-size=%d,%d", wPx, hPx),
		fmt.Sprintf("--user-agent=%s", ua),
		"about:blank",
	)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	var wsURL string
	listURL := fmt.Sprintf("http://127.0.0.1:%d/json/list", port)
	httpCli := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := httpCli.Get(listURL)
		if err == nil {
			var targets []struct {
				Type                 string `json:"type"`
				WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&targets)
			resp.Body.Close()
			for _, t := range targets {
				if t.Type == "page" && t.WebSocketDebuggerURL != "" {
					wsURL = t.WebSocketDebuggerURL
					break
				}
			}
			if wsURL != "" {
				break
			}
		}
		select {
		case <-runCtx.Done():
			return nil, runCtx.Err()
		case <-time.After(120 * time.Millisecond):
		}
	}
	if wsURL == "" {
		return nil, errors.New("cdp websocket endpoint unavailable")
	}

	conn, _, err := websocket.DefaultDialer.DialContext(runCtx, wsURL, nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	seq := 0
	callCDP := func(method string, params map[string]any) (json.RawMessage, error) {
		seq++
		reqID := seq
		if err := conn.WriteJSON(map[string]any{"id": reqID, "method": method, "params": params}); err != nil {
			return nil, err
		}
		for {
			var frame struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := conn.ReadJSON(&frame); err != nil {
				return nil, err
			}
			if frame.ID == reqID {
				if frame.Error != nil {
					return nil, errors.New(frame.Error.Message)
				}
				return frame.Result, nil
			}
		}
	}

	_, _ = callCDP("Page.enable", map[string]any{})
	_, _ = callCDP("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": wPx, "height": hPx, "deviceScaleFactor": 1, "mobile": c.UserAgentMode == "mobile",
	})
	if _, err := callCDP("Page.navigate", map[string]any{"url": c.TargetURL}); err != nil {
		return nil, err
	}
	// Wait briefly for dynamic SPA/dashboard JS hydration
	select {
	case <-runCtx.Done():
		return nil, runCtx.Err()
	case <-time.After(1500 * time.Millisecond):
	}

	var hideList []string
	if c.HideCookieBanners {
		hideList = append(hideList, clipperCookieSelectors...)
	}
	hideList = append(hideList, c.CustomHideSelectors...)
	if len(hideList) > 0 || strings.TrimSpace(c.CustomCSS) != "" {
		hideJSON, _ := json.Marshal(hideList)
		js := fmt.Sprintf(`(()=>{try{const s=document.createElement('style');s.textContent=(%s).map(sel=>sel+'{display:none!important;visibility:hidden!important}').join('\n')+'\n'+%q;document.head.appendChild(s);return true;}catch(e){return false;}})()`, string(hideJSON), c.CustomCSS)
		_, _ = callCDP("Runtime.evaluate", map[string]any{"expression": js, "returnByValue": true})
	}

	shotParams := map[string]any{"format": "png"}
	if sel := strings.TrimSpace(c.ClipSelector); sel != "" {
		rectJS := fmt.Sprintf(`(()=>{const el=document.querySelector(%q);if(!el)return null;const r=el.getBoundingClientRect();return {x:Math.max(0,r.left+window.scrollX),y:Math.max(0,r.top+window.scrollY),width:Math.max(1,r.width),height:Math.max(1,r.height),scale:1};})()`, sel)
		if res, err := callCDP("Runtime.evaluate", map[string]any{"expression": rectJS, "returnByValue": true}); err == nil {
			var evalOut struct {
				Result struct {
					Value map[string]any `json:"value"`
				} `json:"result"`
			}
			if json.Unmarshal(res, &evalOut) == nil && evalOut.Result.Value != nil {
				shotParams["clip"] = evalOut.Result.Value
			}
		}
	}

	res, err := callCDP("Page.captureScreenshot", shotParams)
	if err != nil {
		return nil, err
	}
	var shotOut struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(res, &shotOut); err != nil || shotOut.Data == "" {
		return nil, errors.New("empty CDP screenshot response")
	}
	return base64.StdEncoding.DecodeString(shotOut.Data)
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
	} else if bin := findChromiumBinary(); bin != "" {
		pngBytes, capErr := captureWithHeadlessChromium(ctx, bin, c)
		if capErr == nil && len(pngBytes) >= 16 {
			c.SnapshotMime = "image/png"
			c.SnapshotB64 = base64.StdEncoding.EncodeToString(pngBytes)
			c.SnapshotSHA256 = sha256HexBytes(pngBytes)
		} else {
			svg := buildCleanedSnapshotSVG(c, raw)
			c.SnapshotMime = "image/svg+xml"
			c.SnapshotB64 = base64.StdEncoding.EncodeToString([]byte(svg))
			c.SnapshotSHA256 = sha256HexBytes([]byte(svg))
		}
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
