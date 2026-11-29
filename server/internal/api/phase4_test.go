package api_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/enterprise"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/videowall"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
)

func TestPhase4EnterpriseEdgeAIDataBoundAndVideowall(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	h, _, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	// 1. Plugin Store contains the 2 official Phase 4 AI Edge plugins (total >= 14)
	storeRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/store", adminToken, nil)
	var catalog []pluginstore.CatalogEntry
	_ = json.Unmarshal(storeRec.Body.Bytes(), &catalog)
	if len(catalog) < 14 {
		t.Fatalf("expected >= 14 catalog plugins, got %d", len(catalog))
	}
	var hasVision, hasVoice bool
	for _, p := range catalog {
		if p.ID == "com.whysignage.ai-audience-counter" {
			hasVision = true
		}
		if p.ID == "com.whysignage.ai-voice-kiosk" {
			hasVoice = true
		}
	}
	if !hasVision || !hasVoice {
		t.Fatalf("missing Phase 4 official AI plugins: vision=%v voice=%v", hasVision, hasVoice)
	}

	// 2. Multi-Tenancy: create isolated tenant workspace and switch JWT
	tenantRec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants", adminToken, map[string]string{
		"name":   "Retail Italia Srl",
		"locale": "it",
	})
	if tenantRec.Code != http.StatusCreated {
		t.Fatalf("create tenant failed: %d %s", tenantRec.Code, tenantRec.Body.String())
	}
	var tenantWS db.Workspace
	_ = json.Unmarshal(tenantRec.Body.Bytes(), &tenantWS)

	switchRec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants/"+tenantWS.ID+"/switch", adminToken, nil)
	if switchRec.Code != http.StatusOK {
		t.Fatalf("tenant switch failed: %d %s", switchRec.Code, switchRec.Body.String())
	}
	var switched struct {
		Token     string       `json:"token"`
		Workspace db.Workspace `json:"workspace"`
	}
	_ = json.Unmarshal(switchRec.Body.Bytes(), &switched)
	if switched.Token == "" || switched.Workspace.ID != tenantWS.ID {
		t.Fatalf("unexpected tenant switch response: %s", switchRec.Body.String())
	}

	// 3. White-Label Branding + Ed25519 Signed Commercial License on new tenant
	brandRec := doJSON(t, h, http.MethodPut, "/api/v1/enterprise/branding", switched.Token, map[string]any{
		"domain":          "signage.retailitalia.it",
		"brand_name":      "RetailSign Cloud",
		"subtitle":        "Powered by Retail Italia",
		"primary_color":   "#0ea5e9",
		"hide_powered_by": true,
	})
	if brandRec.Code != http.StatusOK {
		t.Fatalf("update branding failed: %d %s", brandRec.Code, brandRec.Body.String())
	}
	pubBrand := doJSON(t, h, http.MethodGet, "/api/v1/branding?domain=signage.retailitalia.it", "", nil)
	if pubBrand.Code != http.StatusOK || !strings.Contains(pubBrand.Body.String(), "RetailSign Cloud") {
		t.Fatalf("public branding lookup failed: %d %s", pubBrand.Code, pubBrand.Body.String())
	}

	licPub, licPriv, _ := wscrypto.GenerateEd25519KeyPair()
	t.Setenv("WHYSIGNAGE_LICENSE_PUBKEY_B64", wscrypto.EncodeBase64(licPub))
	signedLic, _ := enterprise.SignLicense(enterprise.LicenseClaims{
		LicenseID:    "lic-retail-01",
		OrgName:      "Retail Italia Srl",
		Tier:         "enterprise",
		Features:     []string{"multi_tenant", "sso", "white_label"},
		MaxDevices:   1000,
		MaxTenants:   20,
		ExpiresAtUTC: time.Now().UTC().Add(365 * 24 * time.Hour).Format(time.RFC3339),
	}, licPriv)
	licRec := doJSON(t, h, http.MethodPut, "/api/v1/enterprise/license", switched.Token, map[string]string{
		"claims_b64":    signedLic.ClaimsB64,
		"signature_b64": signedLic.SignatureB64,
	})
	if licRec.Code != http.StatusOK || !strings.Contains(licRec.Body.String(), "Retail Italia Srl") {
		t.Fatalf("enterprise license activation failed: %d %s", licRec.Code, licRec.Body.String())
	}

	// 4. Enterprise SSO: OIDC callback (against mock IdP) + SAML 2.0 ACS JIT provisioning
	mockIdP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"tok-abc"}`))
		case "/userinfo":
			_, _ = w.Write([]byte(`{"email":"oidc.operator@retailitalia.it","name":"OIDC Operator"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockIdP.Close()

	oidcProvRec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/sso/providers", switched.Token, map[string]any{
		"kind": "oidc",
		"name": "Keycloak Retail",
		"config": map[string]any{
			"client_id":     "whysignage",
			"authorize_url": mockIdP.URL + "/authorize",
			"token_url":     mockIdP.URL + "/token",
			"userinfo_url":  mockIdP.URL + "/userinfo",
			"redirect_uri":  "https://signage.retailitalia.it/callback",
		},
	})
	if oidcProvRec.Code != http.StatusCreated {
		t.Fatalf("create OIDC provider failed: %d %s", oidcProvRec.Code, oidcProvRec.Body.String())
	}
	var oidcProv db.SSOProviderRecord
	_ = json.Unmarshal(oidcProvRec.Body.Bytes(), &oidcProv)

	missingStateRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/sso/oidc/"+oidcProv.ID+"/callback", "", map[string]string{
		"code":          "auth-code-999",
		"code_verifier": "pkce-verifier",
	})
	if missingStateRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when OIDC state omitted, got %d %s", missingStateRec.Code, missingStateRec.Body.String())
	}

	oidcStartRec := doJSON(t, h, http.MethodGet, "/api/v1/auth/sso/oidc/"+oidcProv.ID+"/start", "", nil)
	if oidcStartRec.Code != http.StatusOK {
		t.Fatalf("OIDC start failed: %d %s", oidcStartRec.Code, oidcStartRec.Body.String())
	}
	var oidcStart struct {
		State        string `json:"state"`
		CodeVerifier string `json:"code_verifier"`
	}
	_ = json.Unmarshal(oidcStartRec.Body.Bytes(), &oidcStart)

	oidcLoginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/sso/oidc/"+oidcProv.ID+"/callback", "", map[string]string{
		"code":          "auth-code-999",
		"code_verifier": oidcStart.CodeVerifier,
		"state":         oidcStart.State,
	})
	if oidcLoginRec.Code != http.StatusOK || !strings.Contains(oidcLoginRec.Body.String(), "oidc.operator@retailitalia.it") {
		t.Fatalf("OIDC SSO callback failed: %d %s", oidcLoginRec.Code, oidcLoginRec.Body.String())
	}

	rsaPriv, _ := rsa.GenerateKey(rand.Reader, 2048)
	certTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "okta.whysignage.local"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	certDER, _ := x509.CreateCertificate(rand.Reader, certTmpl, certTmpl, &rsaPriv.PublicKey, rsaPriv)
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}))

	samlProvRec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/sso/providers", adminToken, map[string]any{
		"kind":   "saml",
		"name":   "Okta SAML",
		"config": map[string]any{"entity_id": "urn:okta:whysignage", "idp_cert_pem": certPEM},
	})
	var samlProv db.SSOProviderRecord
	_ = json.Unmarshal(samlProvRec.Body.Bytes(), &samlProv)

	samlXML := enterprise.SignSAMLAssertionForTest(
		`<Subject><NameID>saml.mgr@whysignage.com</NameID></Subject><Conditions NotOnOrAfter="`+
			time.Now().UTC().Add(20*time.Minute).Format(time.RFC3339)+`"/>`,
		rsaPriv,
	)
	samlACSRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/sso/saml/"+samlProv.ID+"/acs", "", map[string]string{
		"saml_response": base64.StdEncoding.EncodeToString([]byte(samlXML)),
	})
	if samlACSRec.Code != http.StatusOK || !strings.Contains(samlACSRec.Body.String(), "saml.mgr@whysignage.com") {
		t.Fatalf("SAML ACS login failed: %d %s", samlACSRec.Code, samlACSRec.Body.String())
	}

	// 5. Pair device -> test GDPR Edge AI filter (reject PII with 400, accept anonymous telemetry)
	doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", adminToken, map[string]int{"open_minutes": 15})
	devPub, devPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(devPub)
	code := "P4AI-EDGE"
	pairRec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID: wsModel.ServerID, DevicePubEd25519: devPubB64, DevicePubX25519: wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment: wscrypto.ComputeCodeCommitment(code, devPubB64), Hostname: "ai-totem-01", OSType: "linux",
	})
	var pairResp protocol.PairResponse
	_ = json.Unmarshal(pairRec.Body.Bytes(), &pairResp)
	doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairResp.DeviceID+"/approve", adminToken, protocol.ApproveDeviceRequest{
		ConfirmationCode: code, Name: "Totem AI Ingress",
	})

	piiPayload := []byte(`[{"sensor_kind":"vision_anonymous","occupancy_count":2,"face_image":"forbidden_b64"}]`)
	piiResp := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/edge-ai/events", pairResp.DeviceID, devPriv, piiPayload)
	if piiResp.Code != http.StatusBadRequest || !strings.Contains(piiResp.Body.String(), "GDPR_PII_REJECTED") {
		t.Fatalf("expected 400 GDPR_PII_REJECTED, got %d %s", piiResp.Code, piiResp.Body.String())
	}

	anonPayload := []byte(`[{"zone_id":"main","sensor_kind":"vision_anonymous","occupancy_count":6,"dwell_ms_avg":5400,"intent":"wayfinder:bldg-hq"}]`)
	anonResp := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/edge-ai/events", pairResp.DeviceID, devPriv, anonPayload)
	if anonResp.Code != http.StatusCreated {
		t.Fatalf("anonymous edge AI ingest failed: %d %s", anonResp.Code, anonResp.Body.String())
	}
	aiSummary := doJSON(t, h, http.MethodGet, "/api/v1/analytics/edge-ai", adminToken, nil)
	if aiSummary.Code != http.StatusOK || !strings.Contains(aiSummary.Body.String(), `"total_events":1`) {
		t.Fatalf("edge AI analytics unexpected: %d %s", aiSummary.Code, aiSummary.Body.String())
	}

	// 6. Data-Bound Dynamic Widget CSV Sync & Offline Read
	csvFeed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("product,price\nCappuccino,1.80\nBrioche,1.50\n"))
	}))
	defer csvFeed.Close()

	dbRec := doJSON(t, h, http.MethodPost, "/api/v1/databound/sources", adminToken, map[string]string{
		"name": "Bar Menu CSV",
		"kind": "csv",
		"url":  csvFeed.URL,
	})
	if dbRec.Code != http.StatusCreated {
		t.Fatalf("create databound source failed: %d", dbRec.Code)
	}
	var dbSrc db.DataBoundSourceRecord
	_ = json.Unmarshal(dbRec.Body.Bytes(), &dbSrc)

	syncRec := doJSON(t, h, http.MethodPost, "/api/v1/databound/sources/"+dbSrc.ID+"/sync", adminToken, nil)
	if syncRec.Code != http.StatusOK || !strings.Contains(syncRec.Body.String(), "Cappuccino") {
		t.Fatalf("databound sync failed: %d %s", syncRec.Code, syncRec.Body.String())
	}
	cachedRec := doJSON(t, h, http.MethodGet, "/api/v1/databound/sources/"+dbSrc.ID+"/data", adminToken, nil)
	if cachedRec.Code != http.StatusOK || !strings.Contains(cachedRec.Body.String(), "Brioche") {
		t.Fatalf("databound cached read failed: %d %s", cachedRec.Code, cachedRec.Body.String())
	}

	// 7. Videowall & Bezel Compensation CRUD + Tiles
	vwRec := doJSON(t, h, http.MethodPost, "/api/v1/videowalls", adminToken, videowall.WallLayout{
		Name:           "Showroom 2x2 Wall",
		Rows:           2,
		Cols:           2,
		ScreenWidthMM:  1200,
		ScreenHeightMM: 680,
		BezelLeftMM:    5,
		BezelRightMM:   5,
		BezelTopMM:     5,
		BezelBottomMM:  5,
		Assignments:    map[string]string{"0:0": pairResp.DeviceID},
	})
	if vwRec.Code != http.StatusCreated {
		t.Fatalf("create videowall failed: %d %s", vwRec.Code, vwRec.Body.String())
	}
	var createdVW videowall.WallLayout
	_ = json.Unmarshal(vwRec.Body.Bytes(), &createdVW)

	tilesRec := doJSON(t, h, http.MethodGet, "/api/v1/videowalls/"+createdVW.ID+"/tiles", adminToken, nil)
	if tilesRec.Code != http.StatusOK || !strings.Contains(tilesRec.Body.String(), `"total_canvas_width_mm":2410`) {
		t.Fatalf("videowall tiles failed: %d %s", tilesRec.Code, tilesRec.Body.String())
	}
}
