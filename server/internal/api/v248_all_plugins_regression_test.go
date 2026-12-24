package api_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/api"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
)

func TestV248RefreshOfficialPluginAssetsAndImplicitZonePermissions(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "upgrade.db")
	database, err := db.Open(ctx, "sqlite://"+dbPath)
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	repo := db.NewRepository(database)
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("ensure default workspace: %v", err)
	}
	cas, err := storage.NewLocalCAS(t.TempDir())
	if err != nil {
		t.Fatalf("new local cas: %v", err)
	}
	jwtSecret := []byte("test-jwt-secret-key")
	srv1 := api.NewServer(repo, cas, jwtSecret, nil)
	h1 := srv1.Handler()
	adminToken := setupAdminToken(t, h1)
	devID, devPriv := pairTestDevice(t, h1, adminToken, wsModel.ServerID, "v248 Upgrade Display")

	for _, pid := range []string{
		"com.whysignage.social-reviews",
		"com.whysignage.sponsor-sov",
		"com.whysignage.ai-voice-kiosk",
		"com.whysignage.ai-audience-counter",
		"com.whysignage.clock",
	} {
		rec := doJSON(t, h1, http.MethodPost, "/api/v1/plugins/install", adminToken, map[string]string{"plugin_id": pid})
		if rec.Code != http.StatusCreated {
			t.Fatalf("install %s failed: %d %s", pid, rec.Code, rec.Body.String())
		}
	}

	checkEnabled := func(workspace string, want int) {
		t.Helper()
		got, err := repo.ListEnabledPluginManifests(ctx, workspace)
		if err != nil || len(got) != want {
			t.Fatalf("enabled manifests: got %d want %d err %v", len(got), want, err)
		}
		for _, m := range got {
			if m.ManifestJSON == "" || (want == 4 && m.ID == "com.whysignage.clock") {
				t.Fatalf("unexpected manifest %s", m.ID)
			}
		}
	}
	checkEnabled("unrelated", 0)
	checkEnabled(wsModel.ID, 5)
	for _, enabled := range []bool{false, true} {
		if err := repo.TogglePlugin(ctx, wsModel.ID, "com.whysignage.clock", enabled); err != nil {
			t.Fatal(err)
		}
		if enabled {
			checkEnabled(wsModel.ID, 5)
		} else {
			checkEnabled(wsModel.ID, 4)
		}
	}

	// Persist custom config on social-reviews to verify startup asset refresh never clobbers user config
	cfgRec := doJSON(t, h1, http.MethodPut, "/api/v1/plugins/com.whysignage.social-reviews/config", adminToken, map[string]any{
		"config": map[string]string{
			"source_slug": "custom-lobby",
			"locale":      "it",
		},
	})
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("update social-reviews config failed: %d %s", cfgRec.Code, cfgRec.Body.String())
	}

	// Simulate stale pre-fix HTML stored in an existing SQLite DB + CAS
	staleReviews := []byte(`<!doctype html><html><body><div>★ 5.0 (0 recensioni)</div></body></html>`)
	staleMeta1, err := cas.Put(ctx, bytes.NewReader(staleReviews))
	if err != nil {
		t.Fatalf("cas put stale reviews: %v", err)
	}
	if err := repo.UpsertPluginAsset(ctx, &db.PluginAsset{
		WorkspaceID: wsModel.ID,
		PluginID:    "com.whysignage.social-reviews",
		AssetPath:   "widget/index.html",
		SHA256:      staleMeta1.SHA256,
		MimeType:    "text/html; charset=utf-8",
	}); err != nil {
		t.Fatalf("upsert stale reviews asset: %v", err)
	}

	staleSov := []byte(`<!doctype html><html><head><style>html,body{width:100%;padding:24px}</style></head><body>Legacy SOV</body></html>`)
	staleMeta2, err := cas.Put(ctx, bytes.NewReader(staleSov))
	if err != nil {
		t.Fatalf("cas put stale sov: %v", err)
	}
	if err := repo.UpsertPluginAsset(ctx, &db.PluginAsset{
		WorkspaceID: wsModel.ID,
		PluginID:    "com.whysignage.sponsor-sov",
		AssetPath:   "widget/index.html",
		SHA256:      staleMeta2.SHA256,
		MimeType:    "text/html; charset=utf-8",
	}); err != nil {
		t.Fatalf("upsert stale sov asset: %v", err)
	}

	// Boot a fresh Server instance on the same repo + CAS (triggers refreshOfficialPluginAssets)
	srv2 := api.NewServer(repo, cas, jwtSecret, nil)
	h2 := srv2.Handler()

	revWidget := doDeviceSigned(t, h2, http.MethodGet, "/api/v1/device/plugins/com.whysignage.social-reviews/assets/widget/index.html", devID, devPriv, nil)
	if revWidget.Code != http.StatusOK {
		t.Fatalf("fetch refreshed social-reviews widget failed: %d %s", revWidget.Code, revWidget.Body.String())
	}
	revBody := revWidget.Body.String()
	if strings.Contains(revBody, "★ 5.0 (0 recensioni)") {
		t.Fatalf("stale social-reviews HTML was not refreshed on server startup")
	}
	for _, want := range []string{"Nessuna recensione", "box-sizing:border-box", "window.__WHYSIGNAGE_CONTEXT__", "custom-lobby"} {
		if !strings.Contains(revBody, want) {
			t.Fatalf("refreshed social-reviews widget missing %q", want)
		}
	}

	sovWidget := doDeviceSigned(t, h2, http.MethodGet, "/api/v1/device/plugins/com.whysignage.sponsor-sov/assets/widget/index.html", devID, devPriv, nil)
	if sovWidget.Code != http.StatusOK || !strings.Contains(sovWidget.Body.String(), "box-sizing:border-box") || strings.Contains(sovWidget.Body.String(), "Legacy SOV") {
		t.Fatalf("stale sponsor-sov HTML was not refreshed on server startup: code=%d", sovWidget.Code)
	}

	// Create 4 playlists & a 4-zone template to verify implicit zone plugin permission propagation
	createPlaylist := func(name, itemType, itemURL string) string {
		rec := doJSON(t, h2, http.MethodPost, "/api/v1/playlists", adminToken, map[string]any{
			"name": name,
			"items": []map[string]any{
				{"id": "it-" + name, "type": itemType, "url": itemURL, "duration_ms": 15000, "order": 0},
			},
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("create playlist %s failed: %d %s", name, rec.Code, rec.Body.String())
		}
		var pl db.Playlist
		_ = json.Unmarshal(rec.Body.Bytes(), &pl)
		return pl.ID
	}

	plVoice := createPlaylist("voice", "web", "/api/v1/device/plugins/com.whysignage.ai-voice-kiosk/assets/widget/index.html")
	plAudience := createPlaylist("audience", "web", "/api/v1/device/plugins/com.whysignage.ai-audience-counter/assets/widget/index.html")
	plPlain := createPlaylist("plain", "web", "https://example.com/poster.html")

	tplRec := doJSON(t, h2, http.MethodPost, "/api/v1/templates", adminToken, map[string]any{
		"name":   "v248 Permissions Template",
		"width":  1920,
		"height": 1080,
		"zones": []map[string]any{
			{"id": "z-voice", "name": "Voice", "x": 0, "y": 0, "w": 0.5, "h": 0.5, "z_index": 1, "playlist_id": plVoice},
			{"id": "z-audience", "name": "Audience", "x": 0.5, "y": 0, "w": 0.5, "h": 0.5, "z_index": 2, "playlist_id": plAudience},
			{"id": "z-locked", "name": "Locked Voice", "x": 0, "y": 0.5, "w": 0.5, "h": 0.5, "z_index": 3, "playlist_id": plVoice, "allowed_actions": []string{"locale.set"}},
			{"id": "z-plain", "name": "Plain Web", "x": 0.5, "y": 0.5, "w": 0.5, "h": 0.5, "z_index": 4, "playlist_id": plPlain},
		},
	})
	if tplRec.Code != http.StatusCreated {
		t.Fatalf("create template failed: %d %s", tplRec.Code, tplRec.Body.String())
	}
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	assignRec := doJSON(t, h2, http.MethodPatch, "/api/v1/devices/"+devID, adminToken, map[string]any{
		"template_id": tpl.ID,
	})
	if assignRec.Code != http.StatusOK {
		t.Fatalf("assign template to device failed: %d %s", assignRec.Code, assignRec.Body.String())
	}

	manRec := doDeviceSigned(t, h2, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("fetch device manifest failed: %d %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	rawMan, err := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	if err != nil {
		t.Fatalf("decode manifest bytes: %v", err)
	}
	var man protocol.Manifest
	if err := json.Unmarshal(rawMan, &man); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}

	zonesByID := make(map[string]protocol.ZoneSpec, len(man.Template.Zones))
	for _, z := range man.Template.Zones {
		zonesByID[z.ID] = z
	}

	if !slices.Contains(zonesByID["z-voice"].AllowedActions, "ai.voice.local") ||
		!slices.Contains(zonesByID["z-voice"].AllowedActions, "wayfinder.open") ||
		!slices.Contains(zonesByID["z-voice"].AllowedActions, "locale.set") {
		t.Fatalf("z-voice missing implicit plugin permissions: %+v", zonesByID["z-voice"].AllowedActions)
	}
	if !slices.Contains(zonesByID["z-audience"].AllowedActions, "ai.vision.anonymous") {
		t.Fatalf("z-audience missing implicit ai.vision.anonymous permission: %+v", zonesByID["z-audience"].AllowedActions)
	}
	if !slices.Equal(zonesByID["z-locked"].AllowedActions, []string{"locale.set"}) {
		t.Fatalf("z-locked explicit admin restriction was widened: got %+v", zonesByID["z-locked"].AllowedActions)
	}
	if len(zonesByID["z-plain"].AllowedActions) != 0 {
		t.Fatalf("z-plain without installed plugins must remain deny-by-default, got %+v", zonesByID["z-plain"].AllowedActions)
	}
}

func TestV248AllCatalogPluginsEndpointsAndRealChromiumNoOverflow(t *testing.T) {
	srv, _, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, adminToken, wsModel.ServerID, "v248 All-Plugins Display")

	catalog := pluginstore.OfficialCatalog()
	if len(catalog) == 0 {
		t.Fatal("OfficialCatalog returned empty catalog")
	}

	// Create an empty review source (0 reviews) so social-reviews renders empty state in real Chromium
	revSrcRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/reviews/sources", adminToken, map[string]any{
		"name":     "Empty Regression Reviews",
		"slug":     "empty-reg-reviews",
		"provider": "manual",
	})
	if revSrcRec.Code != http.StatusCreated {
		t.Fatalf("create empty review source failed: %d %s", revSrcRec.Code, revSrcRec.Body.String())
	}

	type widgetTarget struct {
		PluginID   string
		Entrypoint string
		DevicePath string
	}
	var widgets []widgetTarget

	for _, entry := range catalog {
		instRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", adminToken, map[string]string{
			"plugin_id": entry.ID,
		})
		if instRec.Code != http.StatusCreated {
			t.Fatalf("install catalog plugin %s failed: %d %s", entry.ID, instRec.Code, instRec.Body.String())
		}
		if entry.ID == "com.whysignage.social-reviews" {
			cfgRec := doJSON(t, h, http.MethodPut, "/api/v1/plugins/com.whysignage.social-reviews/config", adminToken, map[string]any{
				"config": map[string]string{
					"source_slug": "empty-reg-reviews",
					"locale":      "it",
				},
			})
			if cfgRec.Code != http.StatusOK {
				t.Fatalf("configure social-reviews failed: %d %s", cfgRec.Code, cfgRec.Body.String())
			}
		}

		if entry.Manifest.Layers.DashboardUI != nil && entry.Manifest.Layers.DashboardUI.Entrypoint != "" {
			dashPath := fmt.Sprintf("/api/v1/plugins/%s/assets/%s", entry.ID, entry.Manifest.Layers.DashboardUI.Entrypoint)
			dashReq := httptest.NewRequest(http.MethodGet, dashPath, nil)
			dashReq.Header.Set("Authorization", "Bearer "+adminToken)
			dashRec := httptest.NewRecorder()
			h.ServeHTTP(dashRec, dashReq)
			if dashRec.Code != http.StatusOK {
				t.Fatalf("dashboard asset %s returned %d: %s", dashPath, dashRec.Code, dashRec.Body.String())
			}
			if dashRec.Header().Get("X-Frame-Options") != "SAMEORIGIN" ||
				!strings.Contains(dashRec.Header().Get("Content-Security-Policy"), "sandbox allow-scripts") {
				t.Fatalf("dashboard asset %s missing sandbox/SAMEORIGIN headers: %+v", entry.ID, dashRec.Header())
			}
			if strings.Contains(dashRec.Body.String(), "window.__WHYSIGNAGE_CONTEXT__") {
				t.Fatalf("dashboard asset %s leaked device context injection", entry.ID)
			}
		}

		if entry.Manifest.Layers.ClientWidget != nil && entry.Manifest.Layers.ClientWidget.Entrypoint != "" {
			devPath := fmt.Sprintf("/api/v1/device/plugins/%s/assets/%s", entry.ID, entry.Manifest.Layers.ClientWidget.Entrypoint)
			wRec := doDeviceSigned(t, h, http.MethodGet, devPath, devID, devPriv, nil)
			if wRec.Code != http.StatusOK {
				t.Fatalf("device widget %s returned %d: %s", devPath, wRec.Code, wRec.Body.String())
			}
			if wRec.Header().Get("X-Frame-Options") != "" ||
				wRec.Header().Get("Content-Security-Policy") != "frame-ancestors *" ||
				!strings.Contains(wRec.Header().Get("Permissions-Policy"), "camera=*") ||
				!strings.Contains(wRec.Header().Get("Permissions-Policy"), "microphone=*") {
				t.Fatalf("device widget %s has bad cross-origin/permissions headers: %+v", entry.ID, wRec.Header())
			}
			body := wRec.Body.String()
			for _, must := range []string{"window.__WHYSIGNAGE_CONTEXT__", "box-sizing:border-box"} {
				if !strings.Contains(body, must) {
					t.Fatalf("device widget %s missing required token %q", entry.ID, must)
				}
			}
			if strings.Contains(body, "SDK Ready") {
				t.Fatalf("device widget %s fell back to generic SDK Ready panel", entry.ID)
			}
			widgets = append(widgets, widgetTarget{
				PluginID:   entry.ID,
				Entrypoint: entry.Manifest.Layers.ClientWidget.Entrypoint,
				DevicePath: devPath,
			})
		}
	}

	if len(widgets) < 20 {
		t.Fatalf("expected at least 20 catalog client widgets, got %d", len(widgets))
	}

	// Real headless Chromium E2E across every catalog ClientWidget (cross-origin, zero overflow, zero JS exceptions)
	chromeBin := ""
	for _, candidate := range []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"google-chrome",
		"chromium",
		"chromium-browser",
	} {
		if strings.HasPrefix(candidate, "/") {
			if _, err := os.Stat(candidate); err == nil {
				chromeBin = candidate
				break
			}
		} else if found, err := exec.LookPath(candidate); err == nil {
			chromeBin = found
			break
		}
	}
	if chromeBin == "" {
		t.Skip("headless Chromium/Chrome binary not installed on host")
	}

	coreSrv := httptest.NewServer(h)
	defer coreSrv.Close()

	signQueryURL := func(path string) string {
		ts := time.Now().Unix()
		sig := wscrypto.SignDeviceRequest(devPriv, http.MethodGet, path, ts, nil)
		return fmt.Sprintf("%s%s?device_id=%s&ts=%d&sig=%s",
			coreSrv.URL, path, url.QueryEscape(devID), ts, url.QueryEscape(sig))
	}

	var pageMu sync.RWMutex
	currentPageHTML := "<!doctype html><html><body>ready</body></html>"
	playerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pageMu.RLock()
		htmlBody := currentPageHTML
		pageMu.RUnlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(htmlBody))
	}))
	defer playerSrv.Close()
	playerBaseURL := strings.Replace(playerSrv.URL, "127.0.0.1", "localhost", 1)

	userDataDir, err := os.MkdirTemp("", "whysignage-chrome-v248-*")
	if err != nil {
		t.Fatalf("mkdir temp chrome profile: %v", err)
	}
	t.Cleanup(func() {
		for range 20 {
			if os.RemoveAll(userDataDir) == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, chromeBin,
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		"--disable-dev-shm-usage",
		"--disable-crash-reporter",
		"--disable-breakpad",
		"--remote-debugging-port=0",
		"--user-data-dir="+userDataDir,
		"about:blank",
	)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("chrome stderr pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start chrome: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})

	wsURLCh := make(chan string, 1)
	go func() {
		re := regexp.MustCompile(`DevTools listening on (ws://[^\s]+)`)
		sc := bufio.NewScanner(stderr)
		sent := false
		for sc.Scan() {
			if !sent {
				if m := re.FindStringSubmatch(sc.Text()); len(m) == 2 {
					wsURLCh <- m[1]
					sent = true
				}
			}
		}
	}()

	var browserWS string
	select {
	case browserWS = <-wsURLCh:
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for Chrome DevTools listening URL")
	}

	dbgHTTP := "http" + strings.TrimPrefix(strings.Split(browserWS, "/devtools/")[0], "ws")
	listResp, err := http.Get(dbgHTTP + "/json/list")
	if err != nil {
		t.Fatalf("cdp json/list: %v", err)
	}
	defer listResp.Body.Close()
	var targets []struct {
		Type                 string `json:"type"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&targets)
	pageWS := ""
	for _, tg := range targets {
		if tg.Type == "page" && tg.WebSocketDebuggerURL != "" {
			pageWS = tg.WebSocketDebuggerURL
			break
		}
	}
	if pageWS == "" {
		t.Fatalf("no CDP page target found in %+v", targets)
	}

	conn, _, err := websocket.DefaultDialer.Dial(pageWS, nil)
	if err != nil {
		t.Fatalf("dial CDP page websocket: %v", err)
	}
	defer conn.Close()

	type cdpMsg struct {
		ID        int             `json:"id,omitempty"`
		SessionID string          `json:"sessionId,omitempty"`
		Method    string          `json:"method,omitempty"`
		Params    json.RawMessage `json:"params,omitempty"`
		Result    json.RawMessage `json:"result,omitempty"`
		Error     json.RawMessage `json:"error,omitempty"`
	}

	msgID := 1
	iframeSessions := make(map[string]string)  // sessionId -> url
	targetToSession := make(map[string]string) // targetId -> sessionId
	sessionExceptions := make(map[string][]string)
	var framingErrors []string

	readUntil := func(matchID int) (cdpMsg, error) {
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			var m cdpMsg
			if err := conn.ReadJSON(&m); err != nil {
				return m, err
			}
			switch m.Method {
			case "Target.attachedToTarget":
				var p struct {
					SessionID  string `json:"sessionId"`
					TargetInfo struct {
						TargetID string `json:"targetId"`
						Type     string `json:"type"`
						URL      string `json:"url"`
					} `json:"targetInfo"`
				}
				if json.Unmarshal(m.Params, &p) == nil && p.TargetInfo.Type == "iframe" && p.SessionID != "" {
					iframeSessions[p.SessionID] = p.TargetInfo.URL
					if p.TargetInfo.TargetID != "" {
						targetToSession[p.TargetInfo.TargetID] = p.SessionID
					}
				}
			case "Target.detachedFromTarget":
				var p struct {
					SessionID string `json:"sessionId"`
				}
				if json.Unmarshal(m.Params, &p) == nil && p.SessionID != "" {
					delete(iframeSessions, p.SessionID)
				}
			case "Target.targetInfoChanged":
				var p struct {
					TargetInfo struct {
						TargetID string `json:"targetId"`
						Type     string `json:"type"`
						URL      string `json:"url"`
					} `json:"targetInfo"`
				}
				if json.Unmarshal(m.Params, &p) == nil && p.TargetInfo.Type == "iframe" {
					if sessID, ok := targetToSession[p.TargetInfo.TargetID]; ok && p.TargetInfo.URL != "" {
						iframeSessions[sessID] = p.TargetInfo.URL
					}
				}
			case "Runtime.exceptionThrown":
				sessionExceptions[m.SessionID] = append(sessionExceptions[m.SessionID], string(m.Params))
			case "Log.entryAdded", "Runtime.consoleAPICalled", "Audits.issueAdded":
				raw := string(m.Params)
				low := strings.ToLower(raw)
				if strings.Contains(low, "x-frame-options") || strings.Contains(low, "frame-ancestors") || strings.Contains(low, "refused to display") {
					framingErrors = append(framingErrors, raw)
				}
			}
			if matchID > 0 && m.ID == matchID {
				return m, nil
			}
		}
		return cdpMsg{}, fmt.Errorf("cdp timeout waiting for id=%d", matchID)
	}

	callCDPSession := func(sessionID, method string, params map[string]any) (json.RawMessage, error) {
		id := msgID
		msgID++
		req := map[string]any{"id": id, "method": method}
		if params != nil {
			req["params"] = params
		}
		if sessionID != "" {
			req["sessionId"] = sessionID
		}
		if err := conn.WriteJSON(req); err != nil {
			return nil, err
		}
		res, err := readUntil(id)
		if err != nil {
			return nil, err
		}
		if len(res.Error) > 0 && string(res.Error) != "null" {
			return nil, fmt.Errorf("cdp %s error: %s", method, string(res.Error))
		}
		return res.Result, nil
	}
	callCDP := func(method string, params map[string]any) (json.RawMessage, error) {
		return callCDPSession("", method, params)
	}
	evalJSON := func(sessionID, expr string) (string, error) {
		raw, err := callCDPSession(sessionID, "Runtime.evaluate", map[string]any{
			"expression":    expr,
			"returnByValue": true,
		})
		if err != nil {
			return "", err
		}
		var out struct {
			Result struct {
				Value any `json:"value"`
			} `json:"result"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return "", err
		}
		if s, ok := out.Result.Value.(string); ok {
			return s, nil
		}
		b, _ := json.Marshal(out.Result.Value)
		return string(b), nil
	}

	_, _ = callCDP("Page.enable", nil)
	_, _ = callCDP("Runtime.enable", nil)
	_, _ = callCDP("Log.enable", nil)
	_, _ = callCDP("Audits.enable", nil)
	if _, err := callCDP("Target.setAutoAttach", map[string]any{
		"autoAttach":             true,
		"waitForDebuggerOnStart": false,
		"flatten":                true,
	}); err != nil {
		t.Fatalf("Target.setAutoAttach failed: %v", err)
	}

	type widgetMetrics struct {
		Ready       string `json:"ready"`
		Origin      string `json:"origin"`
		SDK         bool   `json:"sdk"`
		ScrollWidth int    `json:"scrollWidth"`
		ClientWidth int    `json:"clientWidth"`
		BodyText    string `json:"bodyText"`
	}

	const batchSize = 6
	for batchStart := 0; batchStart < len(widgets); batchStart += batchSize {
		batchEnd := min(batchStart+batchSize, len(widgets))
		batch := widgets[batchStart:batchEnd]

		var htmlBuf strings.Builder
		htmlBuf.WriteString(`<!doctype html><html><body style="margin:0;padding:0;display:flex;flex-wrap:wrap;gap:4px">`)
		for i, wt := range batch {
			signed := signQueryURL(wt.DevicePath)
			fmt.Fprintf(&htmlBuf, `<iframe id="w%d" src="%s" allow="microphone; camera" style="width:360px;height:360px;border:0"></iframe>`, i, signed)
		}
		htmlBuf.WriteString(`</body></html>`)

		pageMu.Lock()
		currentPageHTML = htmlBuf.String()
		pageMu.Unlock()

		clear(iframeSessions)
		clear(sessionExceptions)
		framingErrors = nil

		navURL := fmt.Sprintf("%s/?batch=%d", playerBaseURL, batchStart)
		if _, err := callCDP("Page.navigate", map[string]any{"url": navURL}); err != nil {
			t.Fatalf("navigate batch %d failed: %v", batchStart, err)
		}

		verified := make(map[string]widgetMetrics, len(batch))
		sessionForPlugin := make(map[string]string, len(batch))
		runtimeEnabled := make(map[string]bool)

		deadline := time.Now().Add(12 * time.Second)
		for time.Now().Before(deadline) {
			_, _ = evalJSON("", "document.readyState")
			sessions := make([]string, 0, len(iframeSessions))
			for s := range iframeSessions {
				sessions = append(sessions, s)
			}
			for _, s := range sessions {
				if !runtimeEnabled[s] {
					_, _ = callCDPSession(s, "Runtime.enable", nil)
					runtimeEnabled[s] = true
				}
				u := iframeSessions[s]
				if u == "" || u == "about:blank" {
					if href, err := evalJSON(s, "location.href"); err == nil && href != "" {
						iframeSessions[s] = href
						u = href
					}
				}
				for _, wt := range batch {
					if strings.Contains(u, "/plugins/"+wt.PluginID+"/assets/") {
						sessionForPlugin[wt.PluginID] = s
					}
				}
			}

			allDone := true
			for _, wt := range batch {
				sess := sessionForPlugin[wt.PluginID]
				if sess == "" {
					allDone = false
					continue
				}
				raw, err := evalJSON(sess, `JSON.stringify({ready: document.readyState, origin: location.origin, sdk: Boolean(window.WhySignage && window.WhySignage.__initialized), scrollWidth: document.documentElement.scrollWidth, clientWidth: document.documentElement.clientWidth, bodyText: (document.body && document.body.innerText ? document.body.innerText.slice(0, 300) : '')})`)
				if err != nil {
					allDone = false
					continue
				}
				var m widgetMetrics
				if json.Unmarshal([]byte(raw), &m) != nil {
					allDone = false
					continue
				}
				verified[wt.PluginID] = m
				if m.Ready != "complete" || !m.SDK || m.Origin != coreSrv.URL {
					allDone = false
					continue
				}
				if wt.PluginID == "com.whysignage.social-reviews" {
					if !strings.Contains(m.BodyText, "Nessuna recensione") && !strings.Contains(m.BodyText, "No reviews yet") {
						allDone = false
					}
				}
			}
			if allDone {
				break
			}
			time.Sleep(150 * time.Millisecond)
		}

		if len(framingErrors) > 0 {
			t.Fatalf("batch %d observed Chrome framing errors: %v", batchStart, framingErrors)
		}
		for _, wt := range batch {
			m, ok := verified[wt.PluginID]
			if !ok || m.Ready != "complete" || !m.SDK || m.Origin != coreSrv.URL {
				t.Fatalf("widget %s failed cross-origin load in Chromium: metrics=%+v sessions=%v", wt.PluginID, m, iframeSessions)
			}
			if sess := sessionForPlugin[wt.PluginID]; len(sessionExceptions[sess]) > 0 {
				t.Fatalf("widget %s threw uncaught JS exceptions in Chromium: %v", wt.PluginID, sessionExceptions[sess])
			}
			if m.ScrollWidth > m.ClientWidth+1 {
				t.Fatalf("widget %s overflows horizontally in 360px iframe: scrollWidth=%d clientWidth=%d", wt.PluginID, m.ScrollWidth, m.ClientWidth)
			}
			if wt.PluginID == "com.whysignage.social-reviews" {
				if (!strings.Contains(m.BodyText, "Nessuna recensione") && !strings.Contains(m.BodyText, "No reviews yet")) ||
					strings.Contains(m.BodyText, "5.0") || strings.Contains(m.BodyText, "(0") {
					t.Fatalf("social-reviews empty state regression in Chromium: bodyText=%q", m.BodyText)
				}
			}
		}
	}

	// Negative framing security control: /healthz (X-Frame-Options: DENY) must NOT render in a cross-origin iframe
	pageMu.Lock()
	currentPageHTML = fmt.Sprintf(`<!doctype html><html><body><iframe id="denied" src="%s/healthz" style="width:300px;height:200px"></iframe></body></html>`, coreSrv.URL)
	pageMu.Unlock()
	clear(iframeSessions)
	framingErrors = nil
	if _, err := callCDP("Page.navigate", map[string]any{"url": playerBaseURL + "/?neg=healthz"}); err != nil {
		t.Fatalf("navigate negative control failed: %v", err)
	}
	negDeadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(negDeadline) {
		_, _ = evalJSON("", "document.readyState")
		if len(framingErrors) > 0 {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	for sess, u := range iframeSessions {
		if strings.Contains(u, "/healthz") {
			if txt, err := evalJSON(sess, "document.body ? document.body.innerText : ''"); err == nil && strings.Contains(txt, `"ok"`) {
				t.Fatalf("security regression: /healthz rendered inside cross-origin iframe despite X-Frame-Options: DENY: %q", txt)
			}
		}
	}
	_, _ = callCDP("Browser.close", nil)
}
