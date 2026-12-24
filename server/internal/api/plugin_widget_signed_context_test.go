package api_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
)

// Exercises real HTTP handlers and signed manifests, without network sockets or a physical player.
func TestCatalogWidgetSignedConfigAndPublication(t *testing.T) {
	srv, repo, ws := newTestServerInstance(t)
	h := srv.Handler()
	token := setupAdminToken(t, h)
	dev, priv := pairTestDevice(t, h, token, ws.ServerID, "Disposable Mac QA")
	device, err := repo.GetDevice(context.Background(), dev)
	if err != nil {
		t.Fatal(err)
	}
	var notificationCount int
	unregister := srv.Hub().RegisterVirtualDevice(context.Background(), device, func(msg any) error {
		if m, ok := msg.(protocol.WSMessage); ok && m.Type == "manifest_update" && bytes.Contains(m.Payload, []byte("plugin_changed")) {
			notificationCount++
		}
		return nil
	}, func() {})
	defer unregister()
	call := func(method, path string, body any, status int) map[string]any {
		t.Helper()
		r := doJSON(t, h, method, path, token, body)
		if r.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, r.Code, r.Body.String())
		}
		var m map[string]any
		if r.Body.Len() > 0 {
			_ = json.Unmarshal(r.Body.Bytes(), &m)
		}
		return m
	}
	catalog := pluginstore.OfficialCatalog()
	items := []protocol.PlaylistItemSpec{}
	paths := map[string]string{}
	for _, p := range catalog {
		call("POST", "/api/v1/plugins/install", map[string]any{"plugin_id": p.ID}, 201)
		if w := p.Manifest.Layers.ClientWidget; w != nil {
			path := "/api/v1/device/plugins/" + p.ID + "/assets/" + w.Entrypoint
			paths[p.ID] = path
			items = append(items, protocol.PlaylistItemSpec{ID: p.ID, Type: "web", URL: path, Order: len(items), DurationMs: 5000})
		}
	}
	pl := call("POST", "/api/v1/playlists", map[string]any{"name": "All QA widgets", "items": items}, 201)["id"].(string)
	tpl := call("POST", "/api/v1/templates", map[string]any{"name": "Mac QA", "width": 1920, "height": 1080, "zones": []protocol.ZoneSpec{{ID: "main", Name: "Main", W: 1, H: 1, PlaylistID: pl}}}, 201)["id"].(string)
	call("POST", "/api/v1/publish", map[string]any{"template_id": tpl, "device_ids": []string{dev}}, 200)
	getManifest := func() *protocol.Manifest {
		t.Helper()
		r := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", dev, priv, nil)
		if r.Code != 200 {
			t.Fatalf("manifest %d: %s", r.Code, r.Body.String())
		}
		var env protocol.SignedManifestEnvelope
		if e := json.Unmarshal(r.Body.Bytes(), &env); e != nil {
			t.Fatal(e)
		}
		key, _ := wscrypto.DecodeBase64(ws.ServerPubEd25519)
		m, e := protocol.VerifyManifest(env, ed25519.PublicKey(key))
		if e != nil {
			t.Fatal(e)
		}
		return m
	}
	before := getManifest()
	if before.Template.ID != tpl {
		t.Fatal("wrong published template")
	}
	if len(before.Playlists) != 1 || len(before.Playlists[0].Items) != len(items) {
		t.Fatalf("playlist count: %+v", before.Playlists)
	}
	assetByID := func(m *protocol.Manifest, id string) *protocol.AssetSpec {
		for i := range m.Assets {
			if m.Assets[i].ID == id {
				return &m.Assets[i]
			}
		}
		return nil
	}
	for _, p := range catalog {
		t.Run(p.ID, func(t *testing.T) {
			path, ok := paths[p.ID]
			if !ok {
				t.Log("NO_WIDGET backend only")
				return
			}
			id := "plugin-asset:" + p.ID + ":" + p.Manifest.Layers.ClientWidget.Entrypoint
			a := assetByID(before, id)
			if a == nil {
				t.Fatal("entrypoint missing in signed manifest")
			}
			blob := doDeviceSigned(t, h, http.MethodGet, a.DownloadPath, dev, priv, nil)
			if blob.Code != 200 || wscrypto.SHA256Bytes(blob.Body.Bytes()) != a.SHA256Hash {
				t.Fatalf("blob integrity/status %d", blob.Code)
			}
			marker := "mac-qa-update-" + strings.TrimPrefix(p.ID, "com.whysignage.")
			previousNotifications := notificationCount
			call("PUT", "/api/v1/plugins/"+p.ID+"/config", map[string]any{"config": map[string]any{"qa_marker": marker, "api_token": "qa-secret-not-for-display", "initial_pin": "qa-secret-not-for-display", "nested": map[string]any{"password": "qa-secret-not-for-display", "label": "safe"}}}, 200)
			if notificationCount != previousNotifications+1 {
				t.Fatal("configuration refresh did not reach connected player")
			}
			installed := doJSON(t, h, http.MethodGet, "/api/v1/plugins/installed", token, nil)
			if installed.Code != 200 || bytes.Contains(installed.Body.Bytes(), []byte("qa-secret-not-for-display")) {
				t.Fatalf("installed plugins failed or exposed secret: %d", installed.Code)
			}
			online := doDeviceSigned(t, h, http.MethodGet, path, dev, priv, nil)
			if online.Code != 200 || !bytes.Contains(online.Body.Bytes(), []byte(marker)) || bytes.Contains(online.Body.Bytes(), []byte("qa-secret-not-for-display")) {
				t.Fatalf("live context not updated or exposed secret: %d", online.Code)
			}
			after := getManifest()
			a2 := assetByID(after, id)
			if a2 == nil {
				t.Fatal("updated asset absent")
			}
			raw2 := doDeviceSigned(t, h, http.MethodGet, a2.DownloadPath, dev, priv, nil)
			if raw2.Code != 200 {
				t.Fatal("updated blob not downloadable")
			}
			if a2.PluginWidgetContext == nil || a2.PluginWidgetContext.PluginID != p.ID || a2.PluginWidgetContext.Config["qa_marker"] != marker {
				t.Fatal("updated public configuration absent from signed manifest")
			}
			configJSON, _ := json.Marshal(a2.PluginWidgetContext)
			if bytes.Contains(configJSON, []byte("qa-secret-not-for-display")) {
				t.Fatal("signed manifest exposed secret")
			}
			if a.SHA256Hash != a2.SHA256Hash || bytes.Contains(raw2.Body.Bytes(), []byte(marker)) || wscrypto.SHA256Bytes(raw2.Body.Bytes()) != a2.SHA256Hash {
				t.Fatal("immutable verified bytes changed")
			}
			call("PATCH", "/api/v1/plugins/"+p.ID+"/toggle", map[string]bool{"enabled": false}, 200)
			if assetByID(getManifest(), id) != nil {
				t.Fatal("disabled plugin still in manifest")
			}
			call("PATCH", "/api/v1/plugins/"+p.ID+"/toggle", map[string]bool{"enabled": true}, 200)
			if assetByID(getManifest(), id) == nil {
				t.Fatal("reenabled plugin missing in manifest")
			}
			if notificationCount != previousNotifications+3 {
				t.Fatal("toggle refresh did not reach connected player")
			}
			t.Log("PUBLISHED SIGNED_BLOB_OK LIVE_CONFIG_OK SIGNED_CONFIG_OK DISABLE_ENABLE_OK DEVICE_NOTIFICATION_OK")
		})
	}
	t.Logf("catalog=%d published_widgets=%d", len(catalog), len(items))
}
