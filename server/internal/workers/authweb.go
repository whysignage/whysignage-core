package workers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/ws"
)

// AuthWebSecretPayload stores encrypted dashboard credentials in auth_web_sources.secret_enc.
type AuthWebSecretPayload struct {
	Token       string              `json:"token,omitempty"`
	Username    string              `json:"username,omitempty"`
	Password    string              `json:"password,omitempty"`
	Cookie      string              `json:"cookie,omitempty"`
	HeaderName  string              `json:"header_name,omitempty"`
	HeaderValue string              `json:"header_value,omitempty"`
	Headers     map[string]string   `json:"headers,omitempty"`
	Script      string              `json:"script,omitempty"`
	LoginURL    string              `json:"login_url,omitempty"`
	Steps       []db.AuthScriptStep `json:"steps,omitempty"`
}

func deriveVaultKey(secret []byte) []byte {
	h := sha256.Sum256(secret)
	return h[:]
}

// EncryptVaultSecret seals credentials using ChaCha20-Poly1305 bound to workspaceID and sourceID.
func EncryptVaultSecret(secret []byte, workspaceID, sourceID, plaintext string) (string, error) {
	if strings.TrimSpace(plaintext) == "" {
		return "", nil
	}
	if len(secret) == 0 {
		return "", errors.New("vault encryption key unavailable")
	}
	aad := []byte(workspaceID + ":" + sourceID)
	sealed, err := wscrypto.EncryptEnvelope(deriveVaultKey(secret), []byte(plaintext), aad)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptVaultSecret unseals credentials stored by EncryptVaultSecret.
func DecryptVaultSecret(secret []byte, workspaceID, sourceID, encoded string) (string, error) {
	if strings.TrimSpace(encoded) == "" {
		return "", nil
	}
	if len(secret) == 0 {
		return "", errors.New("vault decryption key unavailable")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	aad := []byte(workspaceID + ":" + sourceID)
	plain, err := wscrypto.DecryptEnvelope(deriveVaultKey(secret), raw, aad)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// BuildAuthHeaders returns normalized HTTP headers derived from AuthType + credentials.
func BuildAuthHeaders(authType string, creds AuthWebSecretPayload) map[string]string {
	out := make(map[string]string)
	for k, v := range creds.Headers {
		if strings.TrimSpace(k) != "" && v != "" {
			out[k] = v
		}
	}
	if strings.TrimSpace(creds.HeaderName) != "" && creds.HeaderValue != "" {
		out[strings.TrimSpace(creds.HeaderName)] = creds.HeaderValue
	}
	switch strings.ToLower(strings.TrimSpace(authType)) {
	case "bearer":
		if creds.Token != "" {
			out["Authorization"] = "Bearer " + creds.Token
		}
	case "basic":
		if creds.Username != "" || creds.Password != "" {
			enc := base64.StdEncoding.EncodeToString([]byte(creds.Username + ":" + creds.Password))
			out["Authorization"] = "Basic " + enc
		}
	case "cookie":
		if creds.Cookie != "" {
			out["Cookie"] = creds.Cookie
		}
	default:
		if creds.Token != "" {
			out["Authorization"] = "Bearer " + creds.Token
		} else if creds.Cookie != "" {
			out["Cookie"] = creds.Cookie
		}
	}
	return out
}

// ApplyAuthWebCredentials injects decrypted credentials into an outbound HTTP request.
func ApplyAuthWebCredentials(req *http.Request, authType string, creds AuthWebSecretPayload) {
	for k, v := range BuildAuthHeaders(authType, creds) {
		req.Header.Set(k, v)
	}
}

// SetSecret sets the server master secret used to decrypt AuthWebSource credentials.
func (s *Scheduler) SetSecret(secret []byte) {
	s.mu.Lock()
	s.secret = append([]byte(nil), secret...)
	s.mu.Unlock()
}

// SetHTTPClient sets an optional HTTP client used by AuthWeb sync workers.
func (s *Scheduler) SetHTTPClient(c *http.Client) {
	s.mu.Lock()
	s.httpClient = c
	s.mu.Unlock()
}

// SyncAuthWebSourcesAll refreshes due snapshot-mode AuthWebSources across all tenant workspaces.
func (s *Scheduler) SyncAuthWebSourcesAll(ctx context.Context) int {
	if s.cas == nil {
		return 0
	}
	tenants, err := s.repo.ListTenantWorkspaces(ctx)
	if err != nil {
		return 0
	}
	s.mu.Lock()
	secret := append([]byte(nil), s.secret...)
	client := s.httpClient
	s.mu.Unlock()

	now := time.Now().UTC()
	synced := 0
	for _, t := range tenants {
		sources, err := s.repo.ListAuthWebSources(ctx, t.ID)
		if err != nil {
			continue
		}
		for i := range sources {
			src := sources[i]
			if !src.Enabled || !strings.EqualFold(src.Mode, "snapshot") {
				continue
			}
			if src.LastSyncAt != "" {
				if lastT, pErr := time.Parse(time.RFC3339, src.LastSyncAt); pErr == nil {
					if now.Sub(lastT) < time.Duration(src.RefreshIntervalS)*time.Second {
						continue
					}
				}
			}
			if _, sErr := SyncAuthWebSourceWithClient(ctx, s.repo, s.cas, s.hub, secret, client, &src); sErr == nil {
				synced++
			}
		}
	}
	return synced
}

// SyncAuthWebSource forces an immediate snapshot sync for a single AuthWebSource.
func (s *Scheduler) SyncAuthWebSource(ctx context.Context, src *db.AuthWebSource) (*db.MediaAsset, error) {
	s.mu.Lock()
	secret := append([]byte(nil), s.secret...)
	client := s.httpClient
	s.mu.Unlock()
	return SyncAuthWebSourceWithClient(ctx, s.repo, s.cas, s.hub, secret, client, src)
}

var htmlTitleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
var htmlTagStripRe = regexp.MustCompile(`(?s)<[^>]*>`)

func shouldUseChromiumCDP(chromeBin string, customClient bool) bool {
	return strings.TrimSpace(chromeBin) != "" && !customClient
}

// RefreshAuthWebFormCookies logs into a form-authenticated target and stores encrypted session cookies.
func RefreshAuthWebFormCookies(
	ctx context.Context,
	repo *db.Repository,
	secret []byte,
	client *http.Client,
	src *db.AuthWebSource,
	creds AuthWebSecretPayload,
) ([]*http.Cookie, error) {
	loginURL := strings.TrimSpace(creds.LoginURL)
	if loginURL == "" {
		loginURL = src.TargetURL
	}
	if err := netguard.ValidateURL(loginURL, netguard.AllowPrivateURLs()); err != nil {
		return nil, err
	}
	if client == nil {
		client = netguard.NewHTTPClient(20*time.Second, netguard.AllowPrivateURLs())
	}
	jar, _ := cookiejar.New(nil)
	formClient := &http.Client{Timeout: 20 * time.Second, Transport: client.Transport, Jar: jar}
	formVals := url.Values{
		"username": {creds.Username},
		"email":    {creds.Username},
		"password": {creds.Password},
	}
	lReq, err := http.NewRequestWithContext(ctx, http.MethodPost, loginURL, strings.NewReader(formVals.Encode()))
	if err != nil {
		return nil, err
	}
	lReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if lResp, lErr := formClient.Do(lReq); lErr == nil {
		_ = lResp.Body.Close()
	} else {
		return nil, lErr
	}
	parsedURL, pErr := url.Parse(src.TargetURL)
	if pErr != nil {
		return nil, pErr
	}
	cookies := jar.Cookies(parsedURL)
	if len(cookies) > 0 && len(secret) > 0 && repo != nil {
		var cList []storedCookie
		for _, ck := range cookies {
			cList = append(cList, storedCookie{Name: ck.Name, Value: ck.Value, Domain: ck.Domain, Path: ck.Path})
		}
		if rawC, mErr := json.Marshal(cList); mErr == nil {
			if enc, eErr := EncryptVaultSecret(secret, src.WorkspaceID, src.ID+":cookies", string(rawC)); eErr == nil {
				_ = repo.UpdateAuthWebSessionCookies(ctx, src.ID, enc)
			}
		}
	}
	return cookies, nil
}

// SyncAuthWebSourceWithClient fetches an authenticated web dashboard snapshot, stores it in CAS, and notifies workspace devices.
func SyncAuthWebSourceWithClient(
	ctx context.Context,
	repo *db.Repository,
	cas storage.CASStore,
	hub *ws.Hub,
	secret []byte,
	client *http.Client,
	src *db.AuthWebSource,
) (*db.MediaAsset, error) {
	if cas == nil {
		return nil, errors.New("CAS store not configured")
	}
	if err := netguard.ValidateURL(src.TargetURL, netguard.AllowPrivateURLs()); err != nil {
		_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, src.LastSnapshotMediaID, time.Now().UTC().Format(time.RFC3339), "blocked target_url: "+err.Error())
		return nil, err
	}
	customClient := client != nil
	if client == nil {
		client = netguard.NewHTTPClient(20*time.Second, netguard.AllowPrivateURLs())
	}

	var creds AuthWebSecretPayload
	if strings.TrimSpace(src.SecretEnc) != "" {
		plain, err := DecryptVaultSecret(secret, src.WorkspaceID, src.ID, src.SecretEnc)
		if err != nil {
			_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, src.LastSnapshotMediaID, time.Now().UTC().Format(time.RFC3339), "decrypt credentials: "+err.Error())
			return nil, err
		}
		if strings.TrimSpace(plain) != "" {
			if jErr := json.Unmarshal([]byte(plain), &creds); jErr != nil {
				creds.Token = strings.TrimSpace(plain)
			}
		}
	}
	if strings.TrimSpace(creds.LoginURL) != "" {
		if err := netguard.ValidateURL(creds.LoginURL, netguard.AllowPrivateURLs()); err != nil {
			_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, src.LastSnapshotMediaID, time.Now().UTC().Format(time.RFC3339), "blocked login_url: "+err.Error())
			return nil, err
		}
	}
	steps := src.ScriptSteps
	if len(steps) == 0 && len(creds.Steps) > 0 {
		steps = creds.Steps
	}
	if len(steps) == 0 && strings.TrimSpace(creds.Script) != "" {
		_ = json.Unmarshal([]byte(creds.Script), &steps)
	}

	// Headless Chromium CDP capture works WITH full auth headers, cookies, and web scripting steps when Chrome/Chromium is present.
	var snapBytes []byte
	var snapMime, snapExt, syncWarning string
	chromeBin := findChromiumBin()
	if shouldUseChromiumCDP(chromeBin, customClient) {
		data, mime, ext, cErr := captureChromiumCDP(ctx, chromeBin, secret, repo, src, creds, steps)
		if cErr == nil && len(data) > 0 {
			snapBytes, snapMime, snapExt = data, mime, ext
		} else if cErr != nil {
			syncWarning = "headless chromium failed; fell back to HTML/SVG: " + cErr.Error()
		}
	} else if chromeBin == "" && strings.EqualFold(strings.TrimSpace(os.Getenv("WHYSIGNAGE_AUTHWEB_REQUIRE_CHROME")), "true") {
		err := errors.New("headless chromium required but not installed")
		_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, src.LastSnapshotMediaID, time.Now().UTC().Format(time.RFC3339), err.Error())
		return nil, err
	}

	if len(snapBytes) == 0 {
		// Handle form-based login cookie jar if auth_type=form
		doClient := client
		if strings.EqualFold(src.AuthType, "form") && creds.Username != "" {
			cookies, fErr := RefreshAuthWebFormCookies(ctx, repo, secret, client, src, creds)
			if fErr == nil && len(cookies) > 0 {
				jar, _ := cookiejar.New(nil)
				if parsedURL, pErr := url.Parse(src.TargetURL); pErr == nil {
					jar.SetCookies(parsedURL, cookies)
				}
				doClient = &http.Client{Timeout: 20 * time.Second, Transport: client.Transport, Jar: jar}
			}
		}

		reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, src.TargetURL, nil)
		if err != nil {
			_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, src.LastSnapshotMediaID, time.Now().UTC().Format(time.RFC3339), err.Error())
			return nil, err
		}
		ApplyAuthWebCredentials(req, src.AuthType, creds)
		if cookieHdr := BuildCookieVaultHeader(secret, src); cookieHdr != "" && req.Header.Get("Cookie") == "" {
			req.Header.Set("Cookie", cookieHdr)
		}
		resp, err := doClient.Do(req)
		if err != nil {
			_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, src.LastSnapshotMediaID, time.Now().UTC().Format(time.RFC3339), err.Error())
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			err := fmt.Errorf("upstream HTTP %d", resp.StatusCode)
			_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, src.LastSnapshotMediaID, time.Now().UTC().Format(time.RFC3339), err.Error())
			return nil, err
		}
		bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if err != nil {
			_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, src.LastSnapshotMediaID, time.Now().UTC().Format(time.RFC3339), err.Error())
			return nil, err
		}
		ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
		switch {
		case strings.HasPrefix(ct, "image/png"):
			snapBytes, snapMime, snapExt = bodyBytes, "image/png", ".png"
		case strings.HasPrefix(ct, "image/jpeg"):
			snapBytes, snapMime, snapExt = bodyBytes, "image/jpeg", ".jpg"
		case strings.HasPrefix(ct, "application/pdf"):
			snapBytes, snapMime, snapExt = bodyBytes, "application/pdf", ".pdf"
		case strings.HasPrefix(ct, "image/svg+xml"):
			snapBytes, snapMime, snapExt = bodyBytes, "image/svg+xml", ".svg"
		default:
			if syncWarning == "" && strings.Contains(ct, "html") {
				syncWarning = "rendered SVG HTML summary (enable Chromium for full WebGL/SPA screenshot)"
			}
			snapBytes = renderCapturedHTMLSnapshotSVG(src.Name, src.TargetURL, string(bodyBytes), src.ViewportWidth, src.ViewportHeight)
			snapMime, snapExt = "image/svg+xml", ".svg"
		}
	}

	meta, err := cas.Put(ctx, bytes.NewReader(snapBytes))
	if err != nil {
		return nil, err
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	filename := "dashboard-" + src.ID + snapExt
	var asset *db.MediaAsset
	if strings.TrimSpace(src.LastSnapshotMediaID) != "" {
		if existing, gErr := repo.GetMediaAsset(ctx, src.LastSnapshotMediaID); gErr == nil && existing != nil {
			if rErr := repo.ReplaceMediaAssetBlob(ctx, existing.ID, filename, snapMime, meta.SHA256, meta.SizeBytes); rErr == nil {
				existing.Filename = filename
				existing.MimeType = snapMime
				existing.SHA256Hash = meta.SHA256
				existing.SizeBytes = meta.SizeBytes
				asset = existing
			}
		}
	}
	if asset == nil {
		asset = &db.MediaAsset{
			WorkspaceID:   src.WorkspaceID,
			Filename:      filename,
			MimeType:      snapMime,
			SizeBytes:     meta.SizeBytes,
			DurationMs:    15000,
			SHA256Hash:    meta.SHA256,
			Tags:          []string{"authweb", "authweb:" + src.ID, src.Name},
			SourceAssetID: src.ID,
		}
		if err := repo.CreateMediaAsset(ctx, asset); err != nil {
			return nil, err
		}
	}
	_ = repo.ClearPurgedMediaHash(ctx, src.WorkspaceID, meta.SHA256)
	_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, asset.ID, nowStr, syncWarning)

	if hub != nil {
		hub.BroadcastWorkspace(src.WorkspaceID, "authweb_synced", map[string]any{
			"source_id": src.ID,
			"media_id":  asset.ID,
			"synced_at": nowStr,
		})
	}
	notifyTranscodeComplete(repo, ctx, src.WorkspaceID, asset.ID)
	return asset, nil
}

func findChromiumBin() string {
	if custom := strings.TrimSpace(os.Getenv("CHROME_BIN")); custom != "" {
		return custom
	}
	for _, candidate := range []string{"chromium", "chromium-browser", "google-chrome"} {
		if p, err := exec.LookPath(candidate); err == nil {
			return p
		}
	}
	return ""
}

func freeLocalPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

type cdpSession struct {
	conn *websocket.Conn
	seq  int
}

func (c *cdpSession) call(method string, params map[string]any) (json.RawMessage, error) {
	c.seq++
	id := c.seq
	msg := map[string]any{"id": id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	if err := c.conn.WriteJSON(msg); err != nil {
		return nil, err
	}
	_ = c.conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	for {
		var resp struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := c.conn.ReadJSON(&resp); err != nil {
			return nil, err
		}
		if resp.ID != id {
			continue
		}
		if resp.Error != nil {
			return nil, errors.New(resp.Error.Message)
		}
		return resp.Result, nil
	}
}

type storedCookie struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Domain string `json:"domain,omitempty"`
	Path   string `json:"path,omitempty"`
}

// BuildCookieVaultHeader decrypts saved AuthWeb session cookies into an HTTP Cookie header string.
func BuildCookieVaultHeader(secret []byte, src *db.AuthWebSource) string {
	if src == nil || strings.TrimSpace(src.SessionCookiesEnc) == "" || len(secret) == 0 {
		return ""
	}
	plain, err := DecryptVaultSecret(secret, src.WorkspaceID, src.ID+":cookies", src.SessionCookiesEnc)
	if err != nil || strings.TrimSpace(plain) == "" {
		return ""
	}
	var cookies []storedCookie
	if json.Unmarshal([]byte(plain), &cookies) != nil || len(cookies) == 0 {
		return ""
	}
	parts := make([]string, 0, len(cookies))
	for _, c := range cookies {
		if strings.TrimSpace(c.Name) != "" {
			parts = append(parts, c.Name+"="+c.Value)
		}
	}
	return strings.Join(parts, "; ")
}

func (c *cdpSession) evalJS(expression string, returnByValue bool) (json.RawMessage, error) {
	raw, err := c.call("Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": returnByValue,
	})
	if err != nil {
		slog.Warn("authweb CDP Runtime.evaluate call failed", "err", err)
		return nil, err
	}
	var res struct {
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if json.Unmarshal(raw, &res) == nil && res.ExceptionDetails != nil {
		msg := res.ExceptionDetails.Text
		if res.ExceptionDetails.Exception != nil && res.ExceptionDetails.Exception.Description != "" {
			msg = res.ExceptionDetails.Exception.Description
		}
		slog.Warn("authweb CDP JS evaluation exception", "detail", msg)
	}
	return raw, nil
}

func captureChromiumCDP(
	ctx context.Context,
	binPath string,
	secret []byte,
	repo *db.Repository,
	src *db.AuthWebSource,
	creds AuthWebSecretPayload,
	steps []db.AuthScriptStep,
) ([]byte, string, string, error) {
	w, h := src.ViewportWidth, src.ViewportHeight
	if w <= 0 {
		w = 1920
	}
	if h <= 0 {
		h = 1080
	}
	port, err := freeLocalPort()
	if err != nil {
		return nil, "", "", err
	}
	userDataDir, err := os.MkdirTemp("", "ws-cdp-*")
	if err != nil {
		return nil, "", "", err
	}
	defer os.RemoveAll(userDataDir)

	runCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	cmd := exec.CommandContext(
		runCtx,
		binPath,
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		fmt.Sprintf("--remote-debugging-port=%d", port),
		"--user-data-dir="+userDataDir,
		fmt.Sprintf("--window-size=%d,%d", w, h),
		"about:blank",
	)
	if err := cmd.Start(); err != nil {
		return nil, "", "", err
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	}()

	var wsURL string
	listEndpoint := fmt.Sprintf("http://127.0.0.1:%d/json/list", port)
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) && wsURL == "" {
		if resp, gErr := http.Get(listEndpoint); gErr == nil {
			var tabs []struct {
				Type                 string `json:"type"`
				WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&tabs)
			_ = resp.Body.Close()
			for _, t := range tabs {
				if t.Type == "page" && t.WebSocketDebuggerURL != "" {
					wsURL = t.WebSocketDebuggerURL
					break
				}
			}
		}
		if wsURL == "" {
			time.Sleep(150 * time.Millisecond)
		}
	}
	if wsURL == "" {
		return nil, "", "", errors.New("chromium CDP debugger endpoint unavailable")
	}

	conn, _, err := websocket.DefaultDialer.DialContext(runCtx, wsURL, nil)
	if err != nil {
		return nil, "", "", err
	}
	defer conn.Close()
	cdp := &cdpSession{conn: conn}

	_, _ = cdp.call("Page.enable", nil)
	_, _ = cdp.call("Network.enable", nil)
	_, _ = cdp.call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": w, "height": h, "deviceScaleFactor": 1, "mobile": false,
	})

	headers := BuildAuthHeaders(src.AuthType, creds)
	if len(headers) > 0 {
		hdrMap := make(map[string]any, len(headers))
		for k, v := range headers {
			if strings.EqualFold(k, "Cookie") {
				continue
			}
			hdrMap[k] = v
		}
		if len(hdrMap) > 0 {
			_, _ = cdp.call("Network.setExtraHTTPHeaders", map[string]any{"headers": hdrMap})
		}
	}
	if cookieStr := headers["Cookie"]; cookieStr != "" {
		for _, kv := range strings.Split(cookieStr, ";") {
			parts := strings.SplitN(strings.TrimSpace(kv), "=", 2)
			if len(parts) == 2 {
				_, _ = cdp.call("Network.setCookie", map[string]any{
					"name":  strings.TrimSpace(parts[0]),
					"value": strings.TrimSpace(parts[1]),
					"url":   src.TargetURL,
				})
			}
		}
	}

	if strings.TrimSpace(src.SessionCookiesEnc) != "" && len(secret) > 0 {
		if plain, decErr := DecryptVaultSecret(secret, src.WorkspaceID, src.ID+":cookies", src.SessionCookiesEnc); decErr == nil && plain != "" {
			var saved []storedCookie
			if json.Unmarshal([]byte(plain), &saved) == nil && len(saved) > 0 {
				cdpCookies := make([]map[string]any, 0, len(saved))
				for _, ck := range saved {
					entry := map[string]any{"name": ck.Name, "value": ck.Value, "url": src.TargetURL}
					if ck.Domain != "" {
						entry["domain"] = ck.Domain
					}
					if ck.Path != "" {
						entry["path"] = ck.Path
					}
					cdpCookies = append(cdpCookies, entry)
				}
				_, _ = cdp.call("Network.setCookies", map[string]any{"cookies": cdpCookies})
			}
		}
	}

	waitCDPReady := func(maxWait time.Duration) {
		deadline := time.Now().Add(maxWait)
		for time.Now().Before(deadline) {
			if runCtx.Err() != nil {
				return
			}
			res, evalErr := cdp.evalJS("document.readyState", true)
			if evalErr == nil && strings.Contains(string(res), "complete") {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		time.Sleep(250 * time.Millisecond)
	}

	if _, err := cdp.call("Page.navigate", map[string]any{"url": src.TargetURL}); err != nil {
		return nil, "", "", err
	}
	waitCDPReady(5 * time.Second)

	outputPDF := false
	for _, st := range steps {
		switch strings.ToLower(strings.TrimSpace(st.Action)) {
		case "navigate":
			if st.URL != "" {
				if err := netguard.ValidateURL(st.URL, netguard.AllowPrivateURLs()); err == nil {
					_, _ = cdp.call("Page.navigate", map[string]any{"url": st.URL})
					waitCDPReady(4 * time.Second)
				}
			}
		case "wait_ms":
			ms := st.WaitMs
			if ms <= 0 {
				ms = 1000
			}
			time.Sleep(time.Duration(min(ms, 15000)) * time.Millisecond)
		case "fill", "type":
			val := st.Value
			val = strings.ReplaceAll(val, "{{username}}", creds.Username)
			val = strings.ReplaceAll(val, "{{password}}", creds.Password)
			js := fmt.Sprintf(`(function(){var el=document.querySelector(%q);if(!el)return false;el.focus();el.value=%q;el.dispatchEvent(new Event('input',{bubbles:true}));el.dispatchEvent(new Event('change',{bubbles:true}));return true;})()`, st.Selector, val)
			_, _ = cdp.evalJS(js, false)
		case "click":
			js := fmt.Sprintf(`(function(){var el=document.querySelector(%q);if(!el)return false;el.click();return true;})()`, st.Selector)
			_, _ = cdp.evalJS(js, false)
			time.Sleep(500 * time.Millisecond)
		case "dismiss_cookies":
			js := `(function(){var els=document.querySelectorAll('button,a,[role=button]');for(var i=0;i<els.length;i++){var t=(els[i].innerText||'').toLowerCase();if(/accept|accetta|agree|ok|chiudi|dismiss/.test(t)){els[i].click();return true;}}return false;})()`
			_, _ = cdp.evalJS(js, false)
		case "wait_selector":
			js := fmt.Sprintf(`(function(){return !!document.querySelector(%q);})()`, st.Selector)
			for i := 0; i < 15; i++ {
				res, _ := cdp.evalJS(js, true)
				if strings.Contains(string(res), "true") {
					break
				}
				time.Sleep(300 * time.Millisecond)
			}
		case "pdf":
			outputPDF = true
		}
	}

	if repo != nil && len(secret) > 0 {
		if cRaw, cErr := cdp.call("Network.getAllCookies", nil); cErr == nil {
			var parsed struct {
				Cookies []storedCookie `json:"cookies"`
			}
			if json.Unmarshal(cRaw, &parsed) == nil && len(parsed.Cookies) > 0 {
				if rawC, mErr := json.Marshal(parsed.Cookies); mErr == nil {
					if enc, eErr := EncryptVaultSecret(secret, src.WorkspaceID, src.ID+":cookies", string(rawC)); eErr == nil {
						_ = repo.UpdateAuthWebSessionCookies(ctx, src.ID, enc)
					}
				}
			}
		}
	}

	if outputPDF {
		resRaw, err := cdp.call("Page.printToPDF", map[string]any{"printBackground": true})
		if err != nil {
			return nil, "", "", err
		}
		var out struct {
			Data string `json:"data"`
		}
		if json.Unmarshal(resRaw, &out) == nil && out.Data != "" {
			b, dErr := base64.StdEncoding.DecodeString(out.Data)
			if dErr == nil {
				return b, "application/pdf", ".pdf", nil
			}
		}
	}

	resRaw, err := cdp.call("Page.captureScreenshot", map[string]any{"format": "png"})
	if err != nil {
		return nil, "", "", err
	}
	var out struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(resRaw, &out); err != nil || out.Data == "" {
		return nil, "", "", errors.New("empty CDP screenshot response")
	}
	pngBytes, err := base64.StdEncoding.DecodeString(out.Data)
	if err != nil {
		return nil, "", "", err
	}
	return pngBytes, "image/png", ".png", nil
}

func renderCapturedHTMLSnapshotSVG(name, targetURL, rawBody string, w, h int) []byte {
	if w <= 0 {
		w = 1920
	}
	if h <= 0 {
		h = 1080
	}
	title := name
	if m := htmlTitleRe.FindStringSubmatch(rawBody); len(m) == 2 && strings.TrimSpace(m[1]) != "" {
		title = strings.TrimSpace(htmlTagStripRe.ReplaceAllString(m[1], ""))
	}
	textExtract := strings.TrimSpace(htmlTagStripRe.ReplaceAllString(rawBody, " "))
	textExtract = strings.Join(strings.Fields(textExtract), " ")
	if len(textExtract) > 220 {
		textExtract = textExtract[:220] + "..."
	}
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 1200 675">
  <rect width="1200" height="675" fill="#0f172a"/>
  <rect x="48" y="48" width="1104" height="579" rx="20" fill="#111827" stroke="#334155" stroke-width="2"/>
  <text x="84" y="112" fill="#38bdf8" font-family="sans-serif" font-size="20" font-weight="bold">AUTHENTICATED DASHBOARD SNAPSHOT</text>
  <text x="84" y="164" fill="#f8fafc" font-family="sans-serif" font-size="38" font-weight="bold">%s</text>
  <text x="84" y="210" fill="#94a3b8" font-family="monospace" font-size="18">%s</text>
  <line x1="84" y1="246" x2="1116" y2="246" stroke="#1e293b" stroke-width="2"/>
  <text x="84" y="305" fill="#e2e8f0" font-family="sans-serif" font-size="22">%s</text>
  <text x="84" y="590" fill="#64748b" font-family="monospace" font-size="16">Synced UTC: %s</text>
</svg>`,
		w, h,
		html.EscapeString(title),
		html.EscapeString(targetURL),
		html.EscapeString(textExtract),
		time.Now().UTC().Format(time.RFC3339),
	)
	return []byte(svg)
}
