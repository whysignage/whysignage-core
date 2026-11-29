package api_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/dooh"
	"github.com/whysignage/whysignage-core/pkg/enterprise"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/api"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/ws"
)

func TestV226SecuritySSRFSSOCASIsolation(t *testing.T) {
	// 1. SSRF validation strictly blocks loopback and link-local metadata when private opt-in is unset.
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "")
	if err := netguard.ValidateURL("http://127.0.0.1:8080/admin", false); err == nil {
		t.Fatal("expected loopback URL to be rejected by netguard")
	}
	if err := netguard.ValidateURL("http://169.254.169.254/latest/meta-data/", false); err == nil {
		t.Fatal("expected cloud metadata URL to be rejected by netguard")
	}
	if err := netguard.ValidateURL("file:///etc/passwd", false); err == nil {
		t.Fatal("expected non-http scheme to be rejected by netguard")
	}

	// 2. SAML XML Signature Wrapping (XSW) multi-Assertion rejection
	xswXML := `<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion">` +
		`<saml:Assertion ID="_evil"><saml:Subject><saml:NameID>evil@attacker.example</saml:NameID></saml:Subject></saml:Assertion>` +
		`<saml:Assertion ID="_real"><saml:Subject><saml:NameID>alice@example.com</saml:NameID></saml:Subject></saml:Assertion>` +
		`</samlp:Response>`
	if _, err := enterprise.ParseSAMLResponse([]byte(xswXML), time.Now().UTC()); err == nil {
		t.Fatal("expected multi-Assertion SAML XSW payload to be rejected")
	}

	// 3. OIDC Exchange rejects unverified unsigned fallback / missing id_token cleanly
	oidcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"tok","token_type":"Bearer","id_token":"not.a.valid.jwt"}`))
	}))
	defer oidcSrv.Close()
	if _, err := enterprise.ExchangeOIDCCode(context.Background(), oidcSrv.Client(), enterprise.OIDCConfig{
		ClientID: "c1",
		TokenURL: oidcSrv.URL,
	}, "code-1", "verifier-1"); err == nil {
		t.Fatal("expected unverified id_token without valid JWKS/signature to be rejected")
	}

	// 4. Server isolation: disabled OIDC login blocked, cross-tenant CAS blob denied, AuthWeb proxy SSRF blocked
	h, repo, ws1 := newTestServer(t)
	admin1 := setupAdminToken(t, h)

	// Pair approved device in ws1
	_ = doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", admin1, map[string]int{"open_minutes": 15})
	pub, priv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(pub)
	pr := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID: ws1.ServerID, DevicePubEd25519: devPubB64, DevicePubX25519: wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment: wscrypto.ComputeCodeCommitment("1111-2222", devPubB64),
		Hostname: "kiosk-sec", OSType: "linux", Resolution: "1920x1080", AppVersion: "2.26.0",
	})
	var pairRes protocol.PairResponse
	_ = json.Unmarshal(pr.Body.Bytes(), &pairRes)
	_ = doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairRes.DeviceID+"/approve", admin1, protocol.ApproveDeviceRequest{
		Name: "Sec Display", ConfirmationCode: "1111-2222",
	})

	// Seed foreign workspace media asset (not referenced by ws1) -> device in ws1 must get 403/404 on /blobs/{sha}
	foreignSHA := wscrypto.SHA256Bytes([]byte("secret-tenant-b-media-bytes"))
	foreignWS, err := repo.CreateTenantWorkspace(context.Background(), "Foreign Tenant", "en")
	if err != nil {
		t.Fatalf("CreateTenantWorkspace: %v", err)
	}
	_ = repo.CreateMediaAsset(context.Background(), &db.MediaAsset{
		ID: "m-foreign", WorkspaceID: foreignWS.ID, Filename: "confidential.png", MimeType: "image/png", SHA256Hash: foreignSHA, SizeBytes: 27,
	})
	blobRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/blobs/"+foreignSHA, pairRes.DeviceID, ed25519.PrivateKey(priv), nil)
	if blobRec.Code == http.StatusOK {
		t.Fatalf("expected cross-tenant blob access denied, got 200 OK")
	}

	// Disabled OIDC provider must reject /login
	_ = repo.SaveSSOProvider(context.Background(), &db.SSOProviderRecord{
		ID: "sso-disabled", WorkspaceID: ws1.ID, Name: "Disabled OIDC", Kind: "oidc", Enabled: false,
		Config: map[string]any{"client_id": "abc", "auth_url": "https://idp.example.com/auth"},
	})
	ssoRec := doJSON(t, h, http.MethodGet, "/api/v1/auth/sso/oidc/sso-disabled/login", "", nil)
	if ssoRec.Code == http.StatusOK || ssoRec.Code == http.StatusFound {
		t.Fatalf("expected disabled OIDC login to be rejected, got %d", ssoRec.Code)
	}

	// AuthWeb proxy SSRF check without WHYSIGNAGE_ALLOW_PRIVATE_URLS
	awRec := doJSON(t, h, http.MethodPost, "/api/v1/auth-web-sources", admin1, map[string]any{
		"name": "SSRF Target", "target_url": "http://127.0.0.1:8080/internal", "auth_type": "none", "mode": "proxy", "enabled": true,
	})
	if awRec.Code == http.StatusCreated {
		var awSrc db.AuthWebSource
		_ = json.Unmarshal(awRec.Body.Bytes(), &awSrc)
		pxRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/auth-proxy/"+awSrc.ID+"/", pairRes.DeviceID, ed25519.PrivateKey(priv), nil)
		if pxRec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 SSRF block on loopback auth-proxy target, got %d %s", pxRec.Code, pxRec.Body.String())
		}
	}

	// WASM runtime sanity
	rt := plugin.NewRuntime()
	if rt == nil {
		t.Fatal("expected non-nil plugin.Runtime")
	}
	_ = ws.PTYOutputChunk{}
}

func TestV226DOOHCappingCPMAuthProxyHTMLAndPTYRoutes(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	h, repo, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	// 1. DOOH capping & BudgetCap + OpenRTB 2.5 video+banner payload
	rtbRaw := dooh.BuildOpenRTBRequest("req-226", "pub-1", "dev-1", 1920, 1080, 4.5)
	if !strings.Contains(string(rtbRaw), `"video"`) || !strings.Contains(string(rtbRaw), `"banner"`) || !strings.Contains(string(rtbRaw), `"USD"`) {
		t.Fatalf("unexpected OpenRTB 2.5 DOOH payload: %s", string(rtbRaw))
	}
	items, report, err := dooh.CompileSoVLoop([]dooh.CampaignSpec{
		{ID: "c-capped", Name: "Capped", AdvertiserID: "adv1", SharePercent: 50, MediaIDs: []string{"m1"}, MaxImpressionsTotal: 100, UsedImpressionsTotal: 100},
		{ID: "c-budget", Name: "OverBudget", AdvertiserID: "adv2", SharePercent: 30, MediaIDs: []string{"m2"}, UsedImpressionsTotal: 2000, CPMRate: 10, BudgetCap: 20},
		{ID: "c-active", Name: "ActiveVideo", AdvertiserID: "adv3", SharePercent: 40, MediaIDs: []string{"m3"}, MediaTypes: map[string]string{"m3": "video"}},
	}, nil, 10, 10000)
	if err != nil {
		t.Fatalf("CompileSoVLoop failed: %v", err)
	}
	if len(report.Campaigns) != 1 || report.Campaigns[0].CampaignID != "c-active" {
		t.Fatalf("expected only uncapped active campaign, got %+v", report.Campaigns)
	}
	foundVideo := false
	for _, it := range items {
		if it.MediaID == "m3" && it.Type == "video" {
			foundVideo = true
		}
	}
	if !foundVideo {
		t.Fatalf("expected m3 item type to preserve 'video', got %+v", items)
	}

	// 2. DOOH reports shared media split + custom CPMRate + BudgetCap
	_ = doJSON(t, h, http.MethodPost, "/api/v1/dooh/campaigns", adminToken, map[string]any{
		"name": "Camp A", "advertiser_id": "a1", "share_percent": 75, "media_ids": []string{"shared-m"}, "cpm_rate": 8.0, "max_impressions_total": 1000, "enabled": true,
	})
	_ = doJSON(t, h, http.MethodPost, "/api/v1/dooh/campaigns", adminToken, map[string]any{
		"name": "Camp B", "advertiser_id": "a2", "share_percent": 25, "media_ids": []string{"shared-m"}, "cpm_rate": 4.0, "enabled": true,
	})
	var popBatch []protocol.ProofOfPlayRecord
	for i := 0; i < 4; i++ {
		popBatch = append(popBatch, protocol.ProofOfPlayRecord{
			DeviceID: "d-rep", ZoneID: "z1", MediaID: "shared-m", StartedAtUTC: time.Now().UTC().Format(time.RFC3339), PlayedMs: 10000,
		})
	}
	_ = repo.InsertProofOfPlayBatch(context.Background(), wsModel.ID, popBatch)
	repRec := doJSON(t, h, http.MethodGet, "/api/v1/dooh/reports", adminToken, nil)
	if repRec.Code != http.StatusOK {
		t.Fatalf("dooh/reports failed: %d %s", repRec.Code, repRec.Body.String())
	}
	var repOut struct {
		TotalImpressions int `json:"total_impressions"`
		Campaigns        []struct {
			CampaignName string  `json:"campaign_name"`
			Impressions  int     `json:"impressions"`
			CPMRate      float64 `json:"cpm_rate"`
		} `json:"campaigns"`
	}
	_ = json.Unmarshal(repRec.Body.Bytes(), &repOut)
	if repOut.TotalImpressions != 4 || len(repOut.Campaigns) != 2 || repOut.Campaigns[0].Impressions != 3 || repOut.Campaigns[1].Impressions != 1 {
		t.Fatalf("expected 3/1 proportional split on shared media, got %+v", repOut)
	}

	// 3. AuthWeb proxy: root-relative HTML rewrite + sliding cookie renewal on cookie follow-up
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><script src="/assets/app.js"></script></head><body><a href="/dash">Go</a><a href="//cdn.example/x.js">Ext</a></body></html>`))
	}))
	defer upstream.Close()
	awRec := doJSON(t, h, http.MethodPost, "/api/v1/auth-web-sources", adminToken, map[string]any{
		"name": "Grafana HTML", "target_url": upstream.URL, "auth_type": "none", "mode": "proxy", "enabled": true,
	})
	var awSrc db.AuthWebSource
	_ = json.Unmarshal(awRec.Body.Bytes(), &awSrc)

	_ = doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", adminToken, map[string]int{"open_minutes": 15})
	pub, priv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(pub)
	pr := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID: wsModel.ServerID, DevicePubEd25519: devPubB64, DevicePubX25519: wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment: wscrypto.ComputeCodeCommitment("3333-4444", devPubB64),
		Hostname: "kiosk-px", OSType: "linux", Resolution: "1920x1080", AppVersion: "2.26.0",
	})
	var pairRes protocol.PairResponse
	_ = json.Unmarshal(pr.Body.Bytes(), &pairRes)
	_ = doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairRes.DeviceID+"/approve", adminToken, protocol.ApproveDeviceRequest{
		Name: "Proxy Display", ConfirmationCode: "3333-4444",
	})

	px1 := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/auth-proxy/"+awSrc.ID+"/", pairRes.DeviceID, ed25519.PrivateKey(priv), nil)
	if px1.Code != http.StatusOK {
		t.Fatalf("proxy initial failed: %d", px1.Code)
	}
	body1 := px1.Body.String()
	wantPrefix := "/api/v1/device/auth-proxy/" + awSrc.ID
	if !strings.Contains(body1, `src="`+wantPrefix+`/assets/app.js"`) || !strings.Contains(body1, `href="`+wantPrefix+`/dash"`) || !strings.Contains(body1, `href="//cdn.example/x.js"`) {
		t.Fatalf("expected root-relative HTML attributes rewritten and protocol-relative preserved, got: %s", body1)
	}
	cookies := px1.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected sliding session cookie issued on initial request")
	}
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/device/auth-proxy/"+awSrc.ID+"/assets/app.js", nil)
	for _, ck := range cookies {
		req2.AddCookie(ck)
	}
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK || len(rec2.Result().Cookies()) == 0 {
		t.Fatalf("expected sliding cookie re-issued on cookie-only follow-up, got %d cookies=%d", rec2.Code, len(rec2.Result().Cookies()))
	}

	// 4. PTY HTTP routes: role-admin forbidden; super_admin reaches tunnel (409 offline when WS not attached)
	_ = doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, map[string]any{
		"email": "admin.pty@whysignage.com", "name": "Admin", "password": "password1234", "role_id": "role-admin",
	})
	wsAdminTok := loginUserToken(t, h, "admin.pty@whysignage.com", "password1234")
	if den := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairRes.DeviceID+"/shell/pty/open", wsAdminTok, map[string]int{"rows": 24, "cols": 80}); den.Code != http.StatusForbidden {
		t.Fatalf("expected role-admin 403 on pty/open, got %d", den.Code)
	}
	if off := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairRes.DeviceID+"/shell/pty/open", adminToken, map[string]int{"rows": 24, "cols": 80}); off.Code != http.StatusConflict {
		t.Fatalf("expected super_admin 409 offline tunnel on pty/open, got %d", off.Code)
	}
	_ = api.Server{}
	_ = bytes.Buffer{}
}
