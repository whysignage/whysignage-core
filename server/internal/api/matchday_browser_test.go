package api_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
)

// TestMatchdayBrowserFixture keeps disposable Core and real Web Player builds
// alive for interactive local QA. Separate browser origins emulate two players.
func TestMatchdayBrowserFixture(t *testing.T) {
	dir := os.Getenv("MATCHDAY_BROWSER_FIXTURE")
	if dir == "" {
		t.Skip("interactive local fixture")
	}
	zip, err := os.ReadFile(os.Getenv("MATCHDAY_TEST_ZIP"))
	if err != nil {
		t.Fatal(err)
	}
	playerDir := os.Getenv("MATCHDAY_TEST_WEB_PLAYER")
	if _, err := os.Stat(filepath.Join(playerDir, "index.html")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	signer, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	signerBundle := signer.Bundle("matchday-browser-test")
	t.Setenv("WHYSIGNAGE_OFFICIAL_REGISTRY_KEY_ID", signerBundle.KeyID)
	t.Setenv("WHYSIGNAGE_OFFICIAL_REGISTRY_PUBKEY_B64", wscrypto.EncodeBase64(signer.EdPub))
	t.Setenv("WHYSIGNAGE_OFFICIAL_REGISTRY_MLDSA65_PUBKEY_B64U", signerBundle.MLDSA65PubB64u)
	repoServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(zip) }))
	defer repoServer.Close()
	h, _, ws := newTestServer(t)
	token := setupAdminToken(t, h)
	core := httptest.NewServer(h)
	defer core.Close()
	check := func(method, path string, body any, want int) map[string]any {
		t.Helper()
		r := doJSON(t, h, method, path, token, body)
		if r.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, r.Code, r.Body)
		}
		var data map[string]any
		if r.Body.Len() > 0 && json.Unmarshal(r.Body.Bytes(), &data) != nil {
			t.Fatal(r.Body.String())
		}
		return data
	}
	entry := plugin.RegistryEntry{ID: "com.whysignage.matchday", Name: "Matchday", Version: "0.2.0", MinCoreVersion: "2.54.8", DownloadURL: repoServer.URL + "/matchday.zip", ZipSHA256: fmt.Sprintf("%x", sha256.Sum256(zip)), VerifiedOfficial: true}
	sign, err := plugin.SignRegistryHybrid(plugin.RegistryDocument{Version: 1, GeneratedAtUTC: time.Now().UTC().Format(time.RFC3339), Plugins: []plugin.RegistryEntry{entry}}, signer, signerBundle.KeyID, 1)
	if err != nil {
		t.Fatal(err)
	}
	install := check("POST", "/api/v1/plugins/registry/install", map[string]any{"plugin_id": entry.ID, "download_url": entry.DownloadURL, "zip_sha256": entry.ZipSHA256, "signed_registry": sign}, 201)
	if install["verified_official"] != true {
		t.Fatal("unsigned install")
	}
	match := check("POST", "/api/v1/plugins/matchday/games", nil, 201)["id"].(string)
	url := "/api/v1/device/plugins/com.whysignage.matchday/assets/widget/index.html#" + match
	pl := check("POST", "/api/v1/playlists", map[string]any{"name": "Matchday fixture", "items": []map[string]any{{"id": "scoreboard", "type": "web", "url": url, "infinite": true, "duration_ms": 10000}}}, 201)["id"].(string)
	template := check("POST", "/api/v1/templates", map[string]any{"name": "Sports fixture", "width": 1920, "height": 1080, "zones": []map[string]any{{"id": "scoreboard-zone", "name": "Board", "w": 1, "h": 1, "playlist_id": pl}}}, 201)["id"].(string)
	check("POST", "/api/v1/workspace/pairing-window", map[string]int{"open_minutes": 15}, 200)
	ids := []string{}
	urls := []string{}
	for i := 0; i < 2; i++ {
		key, err := pqc.GenerateHybridKeyPair()
		if err != nil {
			t.Fatal(err)
		}
		_, x, _ := wscrypto.GenerateX25519KeyPair()
		pub := wscrypto.EncodeBase64(key.EdPub)
		code := fmt.Sprintf("BRWS-HD0%d", i)
		r := doJSON(t, h, "POST", "/api/v1/pair/request", "", protocol.PairRequest{ServerID: ws.ServerID, DevicePubEd25519: pub, DevicePubX25519: wscrypto.EncodeBase64(x.Bytes()), CodeCommitment: wscrypto.ComputeCodeCommitment(code, pub), Hostname: fmt.Sprintf("fixture-board-%d", i+1), OSType: "web"})
		var paired protocol.PairResponse
		if err := json.Unmarshal(r.Body.Bytes(), &paired); err != nil || paired.DeviceID == "" {
			t.Fatal(err, r.Body.String())
		}
		check("POST", "/api/v1/devices/"+paired.DeviceID+"/approve", protocol.ApproveDeviceRequest{ConfirmationCode: code, Name: fmt.Sprintf("Schermo %d", i+1)}, 200)
		check("PUT", "/api/v1/plugins/matchday/games/"+match+"/devices/"+paired.DeviceID, nil, 204)
		wsPub, err := wscrypto.DecodeBase64(ws.ServerPubEd25519)
		if err != nil {
			t.Fatal(err)
		}
		devBundle := key.Bundle("test-device")
		identity := map[string]any{"deviceId": paired.DeviceID, "serverId": ws.ServerID, "serverUrl": core.URL, "ed25519SeedB64u": base64.RawURLEncoding.EncodeToString(key.EdPriv.Seed()), "ed25519PubB64u": devBundle.Ed25519PubB64u, "mldsa65PubB64u": devBundle.MLDSA65PubB64u, "pairingNonceB64u": base64.RawURLEncoding.EncodeToString(make([]byte, 16)), "pinnedServerEd25519B64u": base64.RawURLEncoding.EncodeToString(wsPub), "pairingState": "approved"}
		payload, _ := json.Marshal(identity)
		fs := http.FileServer(http.Dir(playerDir))
		pwa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/__bootstrap" {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store")
				fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><script>localStorage.setItem("whysignage_web_identity_v2",JSON.stringify(%s));location.replace("/");</script>`, payload)
				return
			}
			fs.ServeHTTP(w, r)
		}))
		defer pwa.Close()
		ids = append(ids, paired.DeviceID)
		urls = append(urls, pwa.URL+"/__bootstrap")
	}
	check("POST", "/api/v1/publish", map[string]any{"template_id": template, "device_ids": ids}, 200)
	data, err := json.Marshal(map[string]any{"core": core.URL, "players": urls, "match": match, "deviceIds": ids})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "fixture.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Log("Matchday fixture serves the authenticated Core and two actual Web Player instances")
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(dir, "done")); err == nil {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatal("interactive browser fixture timed out")
}
