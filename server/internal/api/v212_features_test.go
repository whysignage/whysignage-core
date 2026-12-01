package api_test

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV212TamperWebhookDispatchAndPluginWidgetManifest(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	h, _, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)

	// 1. Tamper webhook dispatch
	hookCh := make(chan string, 2)
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if ev, ok := payload["event"].(string); ok {
			hookCh <- ev
		} else {
			hookCh <- "received"
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	whRec := doJSON(t, h, http.MethodPost, "/api/v1/webhooks", token, map[string]any{
		"name":    "SecuritySOC",
		"url":     hookSrv.URL,
		"events":  []string{"tamper"},
		"enabled": true,
	})
	if whRec.Code != http.StatusCreated {
		t.Fatalf("create webhook failed: %d %s", whRec.Code, whRec.Body.String())
	}

	doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", token, map[string]int{"open_minutes": 15})
	devPub, devPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(devPub)
	code := "TAMP-2120"
	pairRec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         wsModel.ServerID,
		DevicePubEd25519: devPubB64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment(code, devPubB64),
		Hostname:         "sec-display",
		OSType:           "linux",
	})
	var pairResp protocol.PairResponse
	_ = json.Unmarshal(pairRec.Body.Bytes(), &pairResp)
	_ = doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairResp.DeviceID+"/approve", token, protocol.ApproveDeviceRequest{
		ConfirmationCode: code,
		Name:             "Sec Display",
	})

	tamperBody, _ := json.Marshal(protocol.TamperAlertPayload{
		AssetID:        "asset-1",
		ExpectedSHA256: "aaaa",
		ActualSHA256:   "bbbb",
		QuarantinedAt:  "/tmp/quarantine/asset-1",
	})
	tamperRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/tamper-alert", pairResp.DeviceID, devPriv, tamperBody)
	if tamperRec.Code != http.StatusAccepted {
		t.Fatalf("tamper alert failed: %d %s", tamperRec.Code, tamperRec.Body.String())
	}
	select {
	case got := <-hookCh:
		if got != "tamper" {
			t.Fatalf("expected tamper webhook event, got %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for tamper webhook notification")
	}

	// 2. Client plugin widget asset bundling in signed manifest
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f1, _ := zw.Create("plugin.json")
	_, _ = f1.Write([]byte(`{
		"id":"com.acme.ticker",
		"name":"Acme Ticker",
		"version":"1.0.0",
		"description":"Offline Widget",
		"author":"Acme",
		"license":"MIT",
		"min_core_version":"1.0.0",
		"categories":["widgets"],
		"permissions":["events.emit"],
		"layers":{
			"client_widget":{"entrypoint":"widget/index.html","offline_bundle":true,"sdk_version":"2.6.0"}
		}
	}`))
	f2, _ := zw.Create("widget/index.html")
	_, _ = f2.Write([]byte(`<html><head></head><body><h1>Ticker Widget</h1><script src="app.js"></script></body></html>`))
	f3, _ := zw.Create("widget/app.js")
	_, _ = f3.Write([]byte(`console.log('ticker');`))
	_ = zw.Close()

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "acme-ticker.zip")
	_, _ = fw.Write(zipBuf.Bytes())
	_ = mw.Close()
	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/upload-zip", &mp)
	upReq.Header.Set("Authorization", "Bearer "+token)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("upload plugin zip failed: %d %s", upRec.Code, upRec.Body.String())
	}

	plRec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", token, map[string]any{
		"name": "Plugin Playlist",
		"items": []map[string]any{
			{
				"id":          "it-plugin-1",
				"type":        "web",
				"url":         "/api/v1/device/plugins/com.acme.ticker/assets/widget/index.html",
				"duration_ms": 15000,
				"order":       0,
			},
		},
	})
	if plRec.Code != http.StatusCreated {
		t.Fatalf("create playlist failed: %d %s", plRec.Code, plRec.Body.String())
	}
	var pl db.Playlist
	_ = json.Unmarshal(plRec.Body.Bytes(), &pl)

	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", token, map[string]any{
		"name":   "Plugin Template",
		"width":  1920,
		"height": 1080,
		"zones": []map[string]any{
			{"id": "z1", "name": "Main", "x": 0, "y": 0, "w": 1, "h": 1, "z_index": 1, "playlist_id": pl.ID},
		},
	})
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	_ = doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+pairResp.DeviceID, token, map[string]any{
		"template_id": tpl.ID,
	})

	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", pairResp.DeviceID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("manifest fetch failed: %d %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	wsPubBytes, _ := wscrypto.DecodeBase64(wsModel.ServerPubEd25519)
	man, err := protocol.VerifyManifest(env, ed25519.PublicKey(wsPubBytes))
	if err != nil {
		t.Fatalf("verify manifest failed: %v", err)
	}

	foundIndex, foundJS := false, false
	for _, a := range man.Assets {
		if a.Filename == "widget/index.html" && strings.HasPrefix(a.DownloadPath, "/api/v1/device/blobs/") && a.SHA256Hash != "" {
			foundIndex = true
		}
		if a.Filename == "widget/app.js" && strings.HasPrefix(a.DownloadPath, "/api/v1/device/blobs/") && a.SHA256Hash != "" {
			foundJS = true
		}
	}
	if !foundIndex || !foundJS {
		t.Fatalf("expected verified plugin widget assets in manifest, got %+v", man.Assets)
	}
}
