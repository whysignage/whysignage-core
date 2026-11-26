package api_test

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func TestV12DeviceConfigTelemetryPluginAssetsRegistryAndQuotas(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)

	// 1. Pair device #1 & enforce tenant max_devices quota = 1
	qRec := doJSON(t, h, http.MethodPut, "/api/v1/enterprise/tenants/"+wsModel.ID+"/quota", token, map[string]any{
		"plan_tier":           "pro",
		"max_devices":         1,
		"max_storage_mb":      500,
		"monthly_price_cents": 4900,
		"billing_email":       "reseller@acme.com",
	})
	if qRec.Code != http.StatusOK {
		t.Fatalf("update quota failed: %d %s", qRec.Code, qRec.Body.String())
	}

	doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", adminTokenIf(token), map[string]int{"open_minutes": 15})
	devPub1, devPriv1, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub1, _ := wscrypto.GenerateX25519KeyPair()
	devPub1B64 := wscrypto.EncodeBase64(devPub1)
	code1 := "V12A-B3C4"
	pair1Rec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         wsModel.ServerID,
		DevicePubEd25519: devPub1B64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub1.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment(code1, devPub1B64),
		Hostname:         "dev-v12-1",
		OSType:           "linux",
	})
	var pair1 protocol.PairResponse
	_ = json.Unmarshal(pair1Rec.Body.Bytes(), &pair1)
	app1 := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pair1.DeviceID+"/approve", token, protocol.ApproveDeviceRequest{
		ConfirmationCode: code1,
		Name:             "Approved First Screen",
	})
	if app1.Code != http.StatusOK {
		t.Fatalf("expected 200 on 1st device approve, got %d %s", app1.Code, app1.Body.String())
	}

	// Second device approval must hit 402 QUOTA_EXCEEDED
	devPub2, _, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub2, _ := wscrypto.GenerateX25519KeyPair()
	devPub2B64 := wscrypto.EncodeBase64(devPub2)
	code2 := "V12D-E5F6"
	pair2Rec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         wsModel.ServerID,
		DevicePubEd25519: devPub2B64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub2.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment(code2, devPub2B64),
		Hostname:         "dev-v12-2",
		OSType:           "linux",
	})
	var pair2 protocol.PairResponse
	_ = json.Unmarshal(pair2Rec.Body.Bytes(), &pair2)
	app2 := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pair2.DeviceID+"/approve", token, protocol.ApproveDeviceRequest{
		ConfirmationCode: code2,
		Name:             "Blocked Second Screen",
	})
	if app2.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 Payment Required on quota exceeded, got %d %s", app2.Code, app2.Body.String())
	}

	// 2. Remote device config -> reflected in Ed25519-signed manifest
	cfgRec := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+pair1.DeviceID+"/config", token, map[string]any{
		"rotation_degrees": 90,
		"master_volume":    65,
		"bandwidth_kbps":   4096,
	})
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("patch device config failed: %d %s", cfgRec.Code, cfgRec.Body.String())
	}
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", pair1.DeviceID, devPriv1, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("device manifest failed: %d", manRec.Code)
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	manifestRaw, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	var man protocol.Manifest
	_ = json.Unmarshal(manifestRaw, &man)
	if man.DeviceConfig == nil || man.DeviceConfig.RotationDegrees != 90 || man.DeviceConfig.MasterVolume != 65 || man.DeviceConfig.BandwidthKbps != 4096 {
		t.Fatalf("expected device_config in manifest, got %+v", man.DeviceConfig)
	}

	// 3. Hardware telemetry ingestion
	telBytes, _ := json.Marshal(map[string]any{
		"cpu_percent":    22.5,
		"memory_free_mb": 2048,
		"disk_free_mb":   14000,
		"ntp_offset_ms":  4,
		"uptime_sec":     900,
		"app_version":    "1.2.0",
		"template_id":    "tpl-main",
	})
	telRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/telemetry", pair1.DeviceID, devPriv1, telBytes)
	if telRec.Code != http.StatusAccepted {
		t.Fatalf("telemetry ingest failed: %d %s", telRec.Code, telRec.Body.String())
	}
	mapRec := doJSON(t, h, http.MethodGet, "/api/v1/fleet/map", token, nil)
	if mapRec.Code != http.StatusOK || !strings.Contains(mapRec.Body.String(), `"app_version":"1.2.0"`) {
		t.Fatalf("expected telemetry in fleet map, got %d %s", mapRec.Code, mapRec.Body.String())
	}

	// 4. Plugin ZIP upload persists dashboard & client widget assets and serves them
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f1, _ := zw.Create("plugin.json")
	_, _ = f1.Write([]byte(`{
		"id":"com.acme.panel",
		"name":"Acme Panel",
		"version":"1.2.0",
		"description":"Widget + Config",
		"author":"Acme",
		"license":"MIT",
		"min_core_version":"1.0.0",
		"categories":["widgets"],
		"permissions":["events.emit"],
		"layers":{
			"dashboard_ui":{"entrypoint":"dashboard/index.html","height_px":320},
			"client_widget":{"entrypoint":"widget/index.html","offline_bundle":true,"sdk_version":"1.2.0"}
		}
	}`))
	f2, _ := zw.Create("dashboard/index.html")
	_, _ = f2.Write([]byte(`<html><body><h1>Dashboard Config</h1></body></html>`))
	f3, _ := zw.Create("widget/index.html")
	_, _ = f3.Write([]byte(`<html><body><div>Client Widget</div></body></html>`))
	_ = zw.Close()

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "acme-panel.zip")
	_, _ = fw.Write(zipBuf.Bytes())
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/upload-zip", &mp)
	upReq.Header.Set("Authorization", "Bearer "+token)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("plugin upload failed: %d %s", upRec.Code, upRec.Body.String())
	}

	dashReq := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/com.acme.panel/assets/dashboard/index.html?token="+token, nil)
	dashRec := httptest.NewRecorder()
	h.ServeHTTP(dashRec, dashReq)
	if dashRec.Code != http.StatusOK || !strings.Contains(dashRec.Body.String(), "Dashboard Config") || !strings.Contains(dashRec.Header().Get("Content-Security-Policy"), "sandbox allow-scripts") {
		t.Fatalf("dashboard plugin asset check failed: code=%d csp=%q body=%q", dashRec.Code, dashRec.Header().Get("Content-Security-Policy"), dashRec.Body.String())
	}

	widgetRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/plugins/com.acme.panel/assets/widget/index.html", pair1.DeviceID, devPriv1, nil)
	if widgetRec.Code != http.StatusOK || !strings.Contains(widgetRec.Body.String(), "Client Widget") {
		t.Fatalf("device widget plugin asset check failed: code=%d body=%q", widgetRec.Code, widgetRec.Body.String())
	}

	// 5. Signed Plugin Registry verification + Billing summary
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	regEnv, _ := plugin.SignRegistry(plugin.RegistryDocument{
		Version:        1,
		GeneratedAtUTC: "2026-11-26T15:00:00Z",
		Plugins:        []plugin.RegistryEntry{{ID: "com.acme.panel", Name: "Acme Panel", Version: "1.2.0"}},
	}, priv)
	regOK := doJSON(t, h, http.MethodPost, "/api/v1/plugins/registry/verify", token, map[string]any{
		"envelope":               regEnv,
		"trusted_public_key_b64": base64.StdEncoding.EncodeToString(pub),
	})
	if regOK.Code != http.StatusOK || !strings.Contains(regOK.Body.String(), "com.acme.panel") {
		t.Fatalf("registry verify ok failed: %d %s", regOK.Code, regOK.Body.String())
	}
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	regBad := doJSON(t, h, http.MethodPost, "/api/v1/plugins/registry/verify", token, map[string]any{
		"envelope":               regEnv,
		"trusted_public_key_b64": base64.StdEncoding.EncodeToString(otherPub),
	})
	if regBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong trusted public key, got %d", regBad.Code)
	}

	billRec := doJSON(t, h, http.MethodGet, "/api/v1/enterprise/billing/summary", token, nil)
	if billRec.Code != http.StatusOK || !strings.Contains(billRec.Body.String(), "4900") || !strings.Contains(billRec.Body.String(), "reseller@acme.com") {
		t.Fatalf("billing summary failed: %d %s", billRec.Code, billRec.Body.String())
	}
}

func adminTokenIf(t string) string { return t }
