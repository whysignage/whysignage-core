package api_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/qrcode"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
)

// Older Store clients echo the manifest. The server must still install the
// canonical assets, including the connector module for backend-only entries.
func TestPluginStoreManifestRoundTrip(t *testing.T) {
	srv, _, ws := newTestServerInstance(t)
	h := srv.Handler()
	token := setupAdminToken(t, h)
	dev, priv := pairTestDevice(t, h, token, ws.ServerID, "Store test")
	list := doJSON(t, h, http.MethodGet, "/api/v1/plugins/store", token, nil)
	var catalog []pluginstore.CatalogEntry
	if list.Code != 200 || json.Unmarshal(list.Body.Bytes(), &catalog) != nil || len(catalog) != len(pluginstore.OfficialCatalog()) {
		t.Fatal("incomplete plugin catalog")
	}
	for _, p := range catalog {
		t.Run(p.ID, func(t *testing.T) {
			base := "/api/v1/plugins/" + p.ID
			rec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", token, map[string]any{"plugin_id": p.ID, "manifest": p.Manifest})
			if rec.Code != 201 {
				t.Fatalf("install: %d %s", rec.Code, rec.Body.String())
			}
			if p.Manifest.Layers.BackendWASM != nil {
				inv := doJSON(t, h, http.MethodPost, base+"/invoke", token, map[string]any{})
				var data struct {
					KV map[string]string `json:"kv"`
				}
				if inv.Code != 200 || json.Unmarshal(inv.Body.Bytes(), &data) != nil || data.KV["status"] != "ready" {
					t.Fatalf("connector startup: %d %s", inv.Code, inv.Body.String())
				}
			}
			widget := p.Manifest.Layers.ClientWidget
			if widget == nil {
				return
			}
			url := "/api/v1/device/plugins/" + p.ID + "/assets/" + widget.Entrypoint
			if p.ID == "com.whysignage.qr-feedback" {
				target := "https://example.org/" + strings.Repeat("a", 100)
				cfg := doJSON(t, h, http.MethodPut, base+"/config", token, map[string]any{"config": map[string]string{"target_url": target}})
				svg, err := qrcode.RenderSVG(target, 4)
				if err != nil || cfg.Code != 200 || !bytes.Contains(doDeviceSigned(t, h, http.MethodGet, url, dev, priv, nil).Body.Bytes(), []byte(base64.StdEncoding.EncodeToString([]byte(svg)))) {
					t.Fatal("full feedback URL missing from QR")
				}
			}
			for _, enabled := range []bool{false, true} {
				toggle := doJSON(t, h, http.MethodPatch, base+"/toggle", token, map[string]bool{"enabled": enabled})
				res := doDeviceSigned(t, h, http.MethodGet, url, dev, priv, nil)
				if toggle.Code != 200 || (enabled && res.Code != 200) || (!enabled && res.Code != 404) {
					t.Fatalf("enabled=%t toggle=%d asset=%d", enabled, toggle.Code, res.Code)
				}
			}
		})
	}
}
