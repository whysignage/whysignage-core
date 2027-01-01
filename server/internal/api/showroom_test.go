package api_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestShowroomEditorBrowser(t *testing.T) {
	if os.Getenv("WHY_SHOWROOM_BROWSER") != "1" {
		t.Skip("opt in after building web and installing Playwright")
	}
	s, repo, ws := newTestServerInstance(t)
	s.SetWeatherHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.met.no" || r.URL.Query().Get("lat") != "41.9028" {
			return nil, http.ErrNotSupported
		}
		body := `{"properties":{"timeseries":[{"time":"2027-01-01T10:00:00Z","data":{"instant":{"details":{"air_temperature":32.5}},"next_1_hours":{"summary":{"symbol_code":"clearsky_day"}}}}]}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
	h := s.Handler()
	token := setupAdminToken(t, h)
	ts := httptest.NewServer(h)
	defer ts.Close()
	cmd := exec.Command("node", "../../../web/showroom/editor-check.mjs")
	cmd.Env = append(os.Environ(), "WHY_URL="+ts.URL, "WHY_TEST_TOKEN="+token)
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, raw)
	} else {
		t.Log(string(raw))
	}

	templates, err := repo.ListTemplates(context.Background(), ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	dev, priv := pairTestDevice(t, h, token, ws.ServerID, "Showroom disposable display")
	key, err := wscrypto.DecodeBase64(ws.ServerPubEd25519)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, tpl := range templates {
		if len(tpl.Zones) != 1 || tpl.Zones[0].ID != "zone-main" {
			continue
		}
		p := doJSON(t, h, "POST", "/api/v1/publish", token, map[string]any{"template_id": tpl.ID, "device_ids": []string{dev}})
		if p.Code != 200 {
			t.Fatalf("%s publish %d %s", tpl.Name, p.Code, p.Body.String())
		}
		rec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", dev, priv, nil)
		var env protocol.SignedManifestEnvelope
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		m, err := protocol.VerifyManifest(env, ed25519.PublicKey(key))
		if err != nil {
			t.Fatal(err)
		}
		if m.Template.ID != tpl.ID || len(m.Playlists) != 1 || len(m.Playlists[0].Items) != 1 || !strings.Contains(m.Playlists[0].Items[0].URL, "/showroom.html#") {
			t.Fatalf("incomplete manifest for %s", tpl.Name)
		}
		count++
	}
	if count != 21 {
		t.Fatalf("published %d scenes", count)
	}
	t.Logf("%d signed manifests verified", count)
}
