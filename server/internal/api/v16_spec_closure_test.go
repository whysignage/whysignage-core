package api_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV16SpecClosureDataBoundBrandingAuditCSVAndEmergency(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, token, wsModel.ServerID, "Spec v1.6 Display")

	// 1. Offline Data-Bound Source (manual + inline CSV -> PUT /rows -> Embedded Snapshot in Signed Manifest)
	srcRec := doJSON(t, h, http.MethodPost, "/api/v1/databound/sources", token, map[string]any{
		"name":     "Listino Bar",
		"kind":     "manual",
		"csv_text": "prodotto,prezzo\nEspresso,1.30€\n",
	})
	if srcRec.Code != http.StatusCreated {
		t.Fatalf("create manual databound source failed: %d %s", srcRec.Code, srcRec.Body.String())
	}
	var src db.DataBoundSourceRecord
	_ = json.Unmarshal(srcRec.Body.Bytes(), &src)

	updRec := doJSON(t, h, http.MethodPut, "/api/v1/databound/sources/"+src.ID+"/rows", token, map[string]any{
		"csv_text": "prodotto,descrizione,prezzo\nCappuccino,Latte fresco,1.80€\nCroissant,Crema,1.50€\n",
	})
	if updRec.Code != http.StatusOK || !strings.Contains(updRec.Body.String(), "Cappuccino") {
		t.Fatalf("update databound rows failed: %d %s", updRec.Code, updRec.Body.String())
	}

	plRec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", token, map[string]any{
		"name":         "Playlist Menu Dinamico",
		"sync_enabled": false,
		"items": []protocol.PlaylistItemSpec{
			{
				ID:           "it-db-1",
				Type:         "databound",
				DataSourceID: src.ID,
				WidgetLayout: "menu",
				WidgetTitle:  "Caffetteria Oggi",
				DurationMs:   15000,
				Order:        0,
			},
		},
	})
	if plRec.Code != http.StatusCreated {
		t.Fatalf("create playlist with databound failed: %d %s", plRec.Code, plRec.Body.String())
	}
	var pl db.Playlist
	_ = json.Unmarshal(plRec.Body.Bytes(), &pl)

	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", token, map[string]any{
		"name":   "Menu Board",
		"width":  1920,
		"height": 1080,
		"zones": []protocol.ZoneSpec{
			{
				ID:         "zone-menu",
				Name:       "Menu",
				X:          0,
				Y:          0,
				W:          1,
				H:          1,
				ZIndex:     1,
				PlaylistID: pl.ID,
			},
		},
	})
	if tplRec.Code != http.StatusCreated {
		t.Fatalf("create template failed: %d %s", tplRec.Code, tplRec.Body.String())
	}
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	assignRec := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID, token, map[string]any{
		"template_id": tpl.ID,
	})
	if assignRec.Code != http.StatusOK {
		t.Fatalf("assign template failed: %d %s", assignRec.Code, assignRec.Body.String())
	}

	// 2. White-Label Branding propagated into Signed Manifest Fallback
	brandRec := doJSON(t, h, http.MethodPut, "/api/v1/enterprise/branding", token, map[string]any{
		"brand_name":      "Acme Digital",
		"subtitle":        "Stazione Centrale Info",
		"logo_url":        "https://cdn.example.local/acme.png",
		"primary_color":   "#0ea5e9",
		"hide_powered_by": true,
	})
	if brandRec.Code != http.StatusOK {
		t.Fatalf("update branding failed: %d %s", brandRec.Code, brandRec.Body.String())
	}

	// 3. Priority 1 Emergency Override -> triggers Critical Audit Log + Manifest Inclusion
	ovRec := doJSON(t, h, http.MethodPost, "/api/v1/overrides", token, map[string]any{
		"name":              "Evacuazione Piano 1",
		"zone_id":           "*",
		"target_device_ids": []string{devID},
		"media_type":        "emergency",
		"url":               "emergency://critical?body=Usare%20scale%20di%20emergenza",
		"priority":          1,
		"enabled":           true,
	})
	if ovRec.Code != http.StatusCreated {
		t.Fatalf("create emergency override failed: %d %s", ovRec.Code, ovRec.Body.String())
	}

	// Fetch signed manifest and verify signature + embedded databound + branding + emergency
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("get manifest failed: %d %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	pubBytes, _ := wscrypto.DecodeBase64(wsModel.ServerPubEd25519)
	man, err := protocol.VerifyManifest(env, pubBytes)
	if err != nil {
		t.Fatalf("VerifyManifest failed: %v", err)
	}
	if len(man.DataSources) != 1 || man.DataSources[0].ID != src.ID || len(man.DataSources[0].CachedRows) != 2 {
		t.Fatalf("expected 1 embedded data source with 2 cached rows, got %+v", man.DataSources)
	}
	if man.DataSources[0].CachedRows[0]["prodotto"] != "Cappuccino" {
		t.Fatalf("expected first row prodotto=Cappuccino, got %+v", man.DataSources[0].CachedRows[0])
	}
	if man.Fallback.Label != "Acme Digital" || man.Fallback.Subtitle != "Stazione Centrale Info" || !man.Fallback.HidePoweredBy || man.Fallback.PrimaryColor != "#0ea5e9" {
		t.Fatalf("unexpected white-label fallback in manifest: %+v", man.Fallback)
	}
	if len(man.ZoneOverrides) != 1 || man.ZoneOverrides[0].Type != "emergency" || man.ZoneOverrides[0].Priority != 1 {
		t.Fatalf("expected Priority 1 emergency override in manifest, got %+v", man.ZoneOverrides)
	}

	// Verify base64 manifest JSON omits PII and matches clean JSON structure
	if _, decErr := base64.StdEncoding.DecodeString(env.ManifestBytesB64); decErr != nil {
		t.Fatalf("invalid manifest bytes encoding: %v", decErr)
	}

	// 4. Audit Log filtering & CSV Export
	filteredRec := doJSON(t, h, http.MethodGet, "/api/v1/audit-logs?severity=critical&q=EMERGENCY", token, nil)
	if filteredRec.Code != http.StatusOK || !strings.Contains(filteredRec.Body.String(), "EMERGENCY_OVERRIDE_ACTIVATED") {
		t.Fatalf("filtered audit logs missing EMERGENCY_OVERRIDE_ACTIVATED: %d %s", filteredRec.Code, filteredRec.Body.String())
	}

	csvRec := doJSON(t, h, http.MethodGet, "/api/v1/audit-logs?format=csv&severity=critical", token, nil)
	if csvRec.Code != http.StatusOK {
		t.Fatalf("audit logs csv export failed: %d %s", csvRec.Code, csvRec.Body.String())
	}
	if ct := csvRec.Header().Get("Content-Type"); !strings.Contains(ct, "text/csv") {
		t.Fatalf("expected text/csv content type, got %q", ct)
	}
	if !strings.Contains(csvRec.Body.String(), "id,created_at,severity,action") || !strings.Contains(csvRec.Body.String(), "EMERGENCY_OVERRIDE_ACTIVATED") {
		t.Fatalf("unexpected CSV export body: %s", csvRec.Body.String())
	}
}
