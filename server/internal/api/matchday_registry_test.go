package api_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
)

// Run against the real, locally packaged SDK artifact: MATCHDAY_TEST_ZIP=/path/to/matchday.zip
// go test -ldflags '-X github.com/whysignage/whysignage-core/pkg/version.CoreVersion=2.54.8' ...
func TestMatchdayRegistryInstallationAndPlayback(t *testing.T) {
	artifact := os.Getenv("MATCHDAY_TEST_ZIP")
	if artifact == "" {
		t.Skip("requires a locally packaged Matchday SDK ZIP")
	}
	zip, err := os.ReadFile(artifact)
	if err != nil {
		t.Fatal(err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(zip))
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/matchday.zip" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Write(zip)
	}))
	defer fixture.Close()
	kp, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	bundle := kp.Bundle("matchday-integration-test")
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	t.Setenv("WHYSIGNAGE_OFFICIAL_REGISTRY_KEY_ID", bundle.KeyID)
	t.Setenv("WHYSIGNAGE_OFFICIAL_REGISTRY_PUBKEY_B64", wscrypto.EncodeBase64(kp.EdPub))
	t.Setenv("WHYSIGNAGE_OFFICIAL_REGISTRY_MLDSA65_PUBKEY_B64U", bundle.MLDSA65PubB64u)
	entry := plugin.RegistryEntry{ID: "com.whysignage.matchday", Name: "Matchday", Version: "0.2.0", MinCoreVersion: "2.54.8", DownloadURL: fixture.URL + "/matchday.zip", ZipSHA256: sum, VerifiedOfficial: true}
	envelope, err := plugin.SignRegistryHybrid(plugin.RegistryDocument{Version: 1, GeneratedAtUTC: time.Now().UTC().Format(time.RFC3339), Plugins: []plugin.RegistryEntry{entry}}, kp, bundle.KeyID, 1)
	if err != nil {
		t.Fatal(err)
	}
	h, repo, ws := newTestServer(t)
	token := setupAdminToken(t, h)
	r := doJSON(t, h, "POST", "/api/v1/plugins/registry/install", token, map[string]any{"plugin_id": entry.ID, "download_url": entry.DownloadURL, "zip_sha256": sum, "signed_registry": envelope})
	if r.Code != 201 || !strings.Contains(r.Body.String(), `"verified_official":true`) {
		t.Fatalf("signed install: %d %s", r.Code, r.Body)
	}
	const op = "/api/v1/plugins/matchday/games"
	r = doJSON(t, h, "POST", op, token, nil)
	if r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	var game struct{ ID string }
	if err := json.Unmarshal(r.Body.Bytes(), &game); err != nil || game.ID == "" {
		t.Fatal(err, r.Body.String())
	}
	operator := op + "/" + game.ID
	r = doJSON(t, h, "GET", operator, token, nil)
	var frame struct {
		State struct {
			Theme map[string]any `json:"theme"`
		} `json:"state"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &frame); r.Code != 200 || err != nil || frame.State.Theme == nil {
		t.Fatal(r.Code, err, r.Body.String())
	}
	graphic := frame.State.Theme
	graphic["event"] = "Court A"
	graphic["homeName"] = "Blue"
	src := image.NewRGBA(image.Rect(0, 0, 8, 8))
	src.Set(0, 0, color.RGBA{R: 120, B: 250, A: 255})
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		t.Fatal(err)
	}
	r = doJSON(t, h, "PUT", operator+"/graphics", token, map[string]any{"revision": 0, "theme": graphic, "uploads": map[string]string{"homeLogo": base64.StdEncoding.EncodeToString(raw.Bytes())}})
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"revision":1`) || !strings.Contains(r.Body.String(), `"rev":1`) {
		t.Fatal(r.Code, r.Body.String())
	}
	if err := json.Unmarshal(r.Body.Bytes(), &frame); err != nil {
		t.Fatal(err)
	}
	logo, ok := frame.State.Theme["homeLogo"].(string)
	if !ok {
		t.Fatal(r.Body.String())
	}
	r = doJSON(t, h, "POST", operator+"/commands", token, map[string]any{"revision": 1, "command": map[string]any{"type": "score", "side": "home", "value": 2}})
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	_, otherToken := seedSecondaryWorkspaceAndToken(t, h, repo, "Venue B", "en", "fixture-b@example.test")
	if other := doJSON(t, h, "GET", operator, otherToken, nil); other.Code != 404 {
		t.Fatalf("workspace isolation: %d", other.Code)
	}
	if r := doJSON(t, h, "POST", "/api/v1/workspace/pairing-window", token, map[string]int{"open_minutes": 15}); r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	for i := 0; i < 2; i++ {
		pub, priv, _ := wscrypto.GenerateEd25519KeyPair()
		_, x, _ := wscrypto.GenerateX25519KeyPair()
		p := wscrypto.EncodeBase64(pub)
		code := fmt.Sprintf("MATC-HD0%d", i)
		r = doJSON(t, h, "POST", "/api/v1/pair/request", "", protocol.PairRequest{ServerID: ws.ServerID, DevicePubEd25519: p, DevicePubX25519: wscrypto.EncodeBase64(x.Bytes()), CodeCommitment: wscrypto.ComputeCodeCommitment(code, p), Hostname: fmt.Sprintf("matchday-player-%d", i), OSType: "linux"})
		var paired protocol.PairResponse
		if err := json.Unmarshal(r.Body.Bytes(), &paired); err != nil || paired.DeviceID == "" {
			t.Fatal(err, r.Body.String())
		}
		r := doJSON(t, h, "POST", "/api/v1/devices/"+paired.DeviceID+"/approve", token, protocol.ApproveDeviceRequest{ConfirmationCode: code, Name: "Matchday screen"})
		if r.Code != 200 {
			t.Fatal(r.Code, r.Body.String())
		}
		path := "/api/v1/device/plugins/matchday/games/" + game.ID
		if r := doDeviceSigned(t, h, "GET", path+"/widget", paired.DeviceID, priv, nil); r.Code != 404 {
			t.Fatalf("widget without assignment: %d", r.Code)
		}
		assign := operator + "/devices/" + paired.DeviceID
		if r := doJSON(t, h, "PUT", assign, token, nil); r.Code != 204 {
			t.Fatal(r.Code, r.Body.String())
		}
		if r := doDeviceSigned(t, h, "GET", path+"/widget", paired.DeviceID, priv, nil); r.Code != 200 || !strings.Contains(r.Body.String(), "whysignage:matchday:connect") {
			t.Fatalf("widget: %d", r.Code)
		}
		if r := doDeviceSigned(t, h, "GET", path, paired.DeviceID, priv, nil); r.Code != 200 || !strings.Contains(r.Body.String(), `"score":2`) {
			t.Fatalf("scoreboard: %d %s", r.Code, r.Body)
		}
		if r := doDeviceSigned(t, h, "GET", path+"/logos/"+logo, paired.DeviceID, priv, nil); r.Code != 200 || r.Header().Get("Content-Type") != "image/png" {
			t.Fatalf("logo: %d %s", r.Code, r.Body)
		}
		if r := doJSON(t, h, http.MethodDelete, assign, token, nil); r.Code != 204 {
			t.Fatal(r.Code, r.Body.String())
		}
		if r := doDeviceSigned(t, h, "GET", path+"/logos/"+logo, paired.DeviceID, priv, nil); r.Code != 404 {
			t.Fatalf("revoked logo: %d", r.Code)
		}
	}
}
