package api_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/pqc"
)

func TestOfflineRegistryInstall(t *testing.T) {
	zip := buildV253PluginZip(t, "com.example.offline", "0.2.0", "1.0.0")
	sum := fmt.Sprintf("%x", sha256.Sum256(zip))
	kp, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	bundle := kp.Bundle("matchday-integration-test")

	t.Setenv("WHYSIGNAGE_OFFICIAL_REGISTRY_KEY_ID", bundle.KeyID)
	t.Setenv("WHYSIGNAGE_OFFICIAL_REGISTRY_PUBKEY_B64", wscrypto.EncodeBase64(kp.EdPub))
	t.Setenv("WHYSIGNAGE_OFFICIAL_REGISTRY_MLDSA65_PUBKEY_B64U", bundle.MLDSA65PubB64u)
	entry := plugin.RegistryEntry{ID: "com.example.offline", Name: "Offline", Version: "0.2.0", MinCoreVersion: "1.0.0", DownloadURL: "https://fixture.invalid/offline.zip", ZipSHA256: sum, VerifiedOfficial: true}
	envelope, err := plugin.SignRegistryHybrid(plugin.RegistryDocument{Version: 1, GeneratedAtUTC: time.Now().UTC().Format(time.RFC3339), Plugins: []plugin.RegistryEntry{entry}}, kp, bundle.KeyID, 1)
	if err != nil {
		t.Fatal(err)
	}
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)
	upload := func(payload []byte, registry string) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		f, err := mw.CreateFormFile("file", "matchday.zip")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(payload); err != nil {
			t.Fatal(err)
		}
		if err = mw.WriteField("signed_registry", registry); err != nil {
			t.Fatal(err)
		}
		if err = mw.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/upload-zip", &body)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	registryBytes, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "{}", "null"} {
		if rec := upload(zip, bad); rec.Code != 400 {
			t.Fatalf("invalid offline envelope: %d", rec.Code)
		}
	}
	if rec := upload(append(bytes.Clone(zip), 0), string(registryBytes)); rec.Code != 400 {
		t.Fatalf("mismatched offline ZIP: %d", rec.Code)
	}
	for _, modify := range []func(*plugin.RegistryEntry){
		func(e *plugin.RegistryEntry) { e.Version = "0.3.0" },
		func(e *plugin.RegistryEntry) { e.ID = "com.example.other" },
		func(e *plugin.RegistryEntry) { e.VerifiedOfficial = false },
	} {
		bad := entry
		modify(&bad)
		wrong, err := plugin.SignRegistryHybrid(plugin.RegistryDocument{Version: 1, GeneratedAtUTC: time.Now().UTC().Format(time.RFC3339), Plugins: []plugin.RegistryEntry{bad}}, kp, bundle.KeyID, 1)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(wrong)
		if err != nil {
			t.Fatal(err)
		}
		if rec := upload(zip, string(b)); rec.Code != 400 {
			t.Fatalf("invalid signed metadata: %d", rec.Code)
		}
	}
	if rec := upload(zip, string(registryBytes)); rec.Code != 201 || !strings.Contains(rec.Body.String(), `"verified_official":true`) {
		t.Fatalf("offline install: %d %s", rec.Code, rec.Body)
	}
}
