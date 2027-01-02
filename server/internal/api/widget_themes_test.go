package api_test

import (
	"encoding/json"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"net/http"
	"strings"
	"testing"
)

func TestWorkspaceWidgetTheme(t *testing.T) {
	srv, _, ws := newTestServerInstance(t)
	h := srv.Handler()
	token := setupAdminToken(t, h)
	dev, priv := pairTestDevice(t, h, token, ws.ServerID, "Theme QA")
	endpoint := "/api/v1/workspace/widget-themes"
	put := func(path string, data any, status int) {
		t.Helper()
		r := doJSON(t, h, "PUT", path, token, data)
		if r.Code != status {
			t.Fatalf("expected %d, got %d: %s", status, r.Code, r.Body.String())
		}
	}
	if r := doJSON(t, h, "GET", endpoint, "", nil); r.Code == 200 {
		t.Fatal("unprotected")
	}
	style := map[string]string{"bg": "#010101", "surface": "#121212", "primary": "#ab12cd", "accent": "#ff7722", "text": "#fafafa", "muted": "#ededed", "fontFamily": "system-ui, -apple-system, sans-serif"}
	body := map[string]any{"revision": 0, "default": map[string]any{"base": style}}
	put(endpoint, body, 200)
	put(endpoint, body, 409)
	style["fontFamily"] = "bad;"
	body["revision"] = 1
	put(endpoint, body, 400)
	plugin := "com.whysignage.weather-widget"
	call := func(path string, v any) string {
		t.Helper()
		r := doJSON(t, h, "POST", path, token, v)
		if r.Code >= 300 {
			t.Fatalf("%s: %d %s", path, r.Code, r.Body.String())
		}
		var b struct {
			ID string `json:"id"`
		}
		json.Unmarshal(r.Body.Bytes(), &b)
		return b.ID
	}
	call("/api/v1/plugins/install", map[string]string{"plugin_id": plugin})
	path := "/api/v1/device/plugins/" + plugin + "/assets/widget/index.html"
	pl := call("/api/v1/playlists", map[string]any{"name": "Themes", "items": []protocol.PlaylistItemSpec{{ID: "w", Type: "web", URL: path, DurationMs: 5000}}})
	tpl := call("/api/v1/templates", map[string]any{"name": "Theme", "zones": []protocol.ZoneSpec{{ID: "z", W: 1, H: 1, PlaylistID: pl}}})
	call("/api/v1/publish", map[string]any{"template_id": tpl, "device_ids": []string{dev}})
	get := func(path string) string {
		r := doDeviceSigned(t, h, http.MethodGet, path, dev, priv, nil)
		if r.Code != 200 {
			t.Fatalf("device %s: %d", path, r.Code)
		}
		return r.Body.String()
	}
	if !strings.Contains(get(path), "#ab12cd") {
		t.Fatal("missing online theme")
	}
	var env protocol.SignedManifestEnvelope
	if err := json.Unmarshal([]byte(get("/api/v1/device/manifest")), &env); err != nil {
		t.Fatal(err)
	}
	raw, err := wscrypto.DecodeBase64(env.ManifestBytesB64)
	if err != nil || !strings.Contains(string(raw), "#ab12cd") {
		t.Fatal("missing offline theme")
	}
	put(endpoint, map[string]any{"revision": 1}, 200)
	if strings.Contains(get(path), "#ab12cd") {
		t.Fatal("reset failed")
	}
}
