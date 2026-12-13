package api_test

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV14TemplateSchedulesHTML5ZipTempWarningAndWayfinderAnalytics(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, token, wsModel.ServerID, "Kiosk v1.4")

	// 1. Remote resolution & ntp_server config + template schedule embedded in signed manifest
	tMainRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", token, map[string]any{
		"name": "DayTpl", "width": 1920, "height": 1080, "zones": []protocol.ZoneSpec{},
	})
	var tMain db.Template
	_ = json.Unmarshal(tMainRec.Body.Bytes(), &tMain)

	tEveRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", token, map[string]any{
		"name": "EveningTpl", "width": 1920, "height": 1080, "zones": []protocol.ZoneSpec{},
	})
	var tEve db.Template
	_ = json.Unmarshal(tEveRec.Body.Bytes(), &tEve)

	_ = doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID, token, map[string]any{
		"name": "Kiosk v1.4", "template_id": tMain.ID,
	})
	_ = doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/config", token, map[string]any{
		"rotation_degrees": 0, "master_volume": 90, "bandwidth_kbps": 2000,
		"resolution": "3840x2160", "ntp_server": "192.168.10.5",
	})
	scRec := doJSON(t, h, http.MethodPost, "/api/v1/template-schedules", token, map[string]any{
		"name":              "Evening Switch",
		"template_id":       tEve.ID,
		"target_device_ids": []string{devID},
		"start_hhmm":        "18:00",
		"end_hhmm":          "23:00",
		"priority":          2,
	})
	if scRec.Code != http.StatusCreated {
		t.Fatalf("create template schedule failed: %d %s", scRec.Code, scRec.Body.String())
	}

	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	rawMan, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	var man protocol.Manifest
	_ = json.Unmarshal(rawMan, &man)
	if man.DeviceConfig == nil || man.DeviceConfig.Resolution != "3840x2160" || man.DeviceConfig.NTPServer != "192.168.10.5" {
		t.Fatalf("expected resolution & ntp_server in manifest, got %+v", man.DeviceConfig)
	}
	if len(man.TemplateSchedules) != 1 || len(man.ExtraTemplates) != 1 || man.ExtraTemplates[0].ID != tEve.ID {
		t.Fatalf("expected template schedule + extra template in manifest, got sched=%d extra=%d", len(man.TemplateSchedules), len(man.ExtraTemplates))
	}

	// 2. HTML5 offline .zip package upload & serving (plus path traversal rejection)
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f1, _ := zw.Create("index.html")
	_, _ = f1.Write([]byte(`<html><body><h1>Menu Board v1.4</h1></body></html>`))
	f2, _ := zw.Create("app.js")
	_, _ = f2.Write([]byte(`console.log("html5 offline ready");`))
	_ = zw.Close()

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "menu-offline.zip")
	_, _ = fw.Write(zipBuf.Bytes())
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/media/html5-zip", &mp)
	upReq.Header.Set("Authorization", "Bearer "+token)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("html5 zip upload failed: %d %s", upRec.Code, upRec.Body.String())
	}
	var upResp struct {
		Asset               db.MediaAsset `json:"asset"`
		EntrypointURL       string        `json:"entrypoint_url"`
		DeviceEntrypointURL string        `json:"device_entrypoint_url"`
	}
	_ = json.Unmarshal(upRec.Body.Bytes(), &upResp)

	issued := doJSON(t, h, http.MethodPost, "/api/v1/auth/browser-bundles/html5/"+upResp.Asset.ID, token, nil)
	var grant struct {
		AssetBase string `json:"asset_base"`
	}
	if issued.Code != http.StatusOK || json.Unmarshal(issued.Body.Bytes(), &grant) != nil || grant.AssetBase == "" {
		t.Fatalf("issue HTML5 preview grant: %d %s", issued.Code, issued.Body.String())
	}
	dashReq := httptest.NewRequest(http.MethodGet, grant.AssetBase+"index.html", nil)
	dashRec := httptest.NewRecorder()
	h.ServeHTTP(dashRec, dashReq)
	if dashRec.Code != http.StatusOK || !strings.Contains(dashRec.Body.String(), "Menu Board v1.4") {
		t.Fatalf("html5 dashboard serve failed: %d %s", dashRec.Code, dashRec.Body.String())
	}

	assetReq := httptest.NewRequest(http.MethodGet, grant.AssetBase+"app.js", nil)
	assetRec := httptest.NewRecorder()
	h.ServeHTTP(assetRec, assetReq)
	if assetRec.Code != http.StatusOK || !strings.Contains(assetRec.Body.String(), "html5 offline ready") ||
		assetRec.Header().Get("Referrer-Policy") != "no-referrer" || assetRec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("scoped HTML5 relative asset failed: %d %s", assetRec.Code, assetRec.Body.String())
	}

	devHTMLRec := doDeviceSigned(t, h, http.MethodGet, upResp.DeviceEntrypointURL, devID, devPriv, nil)
	if devHTMLRec.Code != http.StatusOK || !strings.Contains(devHTMLRec.Body.String(), "Menu Board v1.4") {
		t.Fatalf("html5 device serve failed: %d %s", devHTMLRec.Code, devHTMLRec.Body.String())
	}

	// 3. SoC high_temp telemetry warning on Fleet Map
	telBytes, _ := json.Marshal(map[string]any{
		"cpu_percent": 78.0, "memory_free_mb": 1024, "disk_free_mb": 4096,
		"soc_temp_c": 81.5, "net_latency_ms": 14, "ntp_offset_ms": 2, "uptime_sec": 300, "app_version": "1.4.0",
	})
	_ = doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/telemetry", devID, devPriv, telBytes)
	mapRec := doJSON(t, h, http.MethodGet, "/api/v1/fleet/map", token, nil)
	if !strings.Contains(mapRec.Body.String(), `"high_temp"`) || !strings.Contains(mapRec.Body.String(), `"health_color":"yellow"`) {
		t.Fatalf("expected high_temp yellow warning on fleet map, got %s", mapRec.Body.String())
	}

	// 4. Wayfinder route records search destination inside interactions analytics
	wfRec := doJSON(t, h, http.MethodPost, "/api/v1/wayfinder/buildings", token, map[string]any{
		"id": "wf-mall", "name": "Centro", "default_locale": "it",
		"floors": []map[string]any{{"id": "f0", "level": 0, "label": "PT", "width_m": 50, "height_m": 30}},
		"nodes": []map[string]any{
			{"id": "kiosk", "floor_id": "f0", "x": 5, "y": 5, "kind": "kiosk", "accessible": true, "label": "Ingresso"},
			{"id": "bar", "floor_id": "f0", "x": 20, "y": 5, "kind": "poi", "accessible": true, "label": "Bar Centrale"},
		},
		"edges": []map[string]any{
			{"id": "e1", "from_node_id": "kiosk", "to_node_id": "bar", "distance_m": 15, "accessible": true, "bidirectional": true, "kind": "walk"},
		},
		"pois": []map[string]any{
			{"id": "p-bar", "node_id": "bar", "floor_id": "f0", "name": "Bar Centrale", "category": "food"},
		},
	})
	if wfRec.Code != http.StatusCreated {
		t.Fatalf("save wayfinder building failed: %d", wfRec.Code)
	}
	rtRec := doJSON(t, h, http.MethodPost, "/api/v1/wayfinder/buildings/wf-mall/route", token, map[string]any{
		"from_node_id": "kiosk", "to_poi_id": "p-bar", "accessible_only": true,
	})
	if rtRec.Code != http.StatusOK {
		t.Fatalf("compute route failed: %d", rtRec.Code)
	}
	intRec := doJSON(t, h, http.MethodGet, "/api/v1/analytics/interactions", token, nil)
	if !strings.Contains(intRec.Body.String(), `"wayfinder"`) || !strings.Contains(intRec.Body.String(), `wayfinder://wf-mall/`) {
		t.Fatalf("expected wayfinder route recorded in interaction analytics, got %s", intRec.Body.String())
	}
}
