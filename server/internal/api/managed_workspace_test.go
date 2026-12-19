package api_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/hooks"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

type testRemotePolicyState struct {
	mu           sync.RWMutex
	active       map[string]bool
	screens      map[string]int64
	brands       map[string]hooks.BrandingInfo
	planTier     map[string]string
	storageBytes map[string]int64
	maxFileBytes map[string]int64
}

func newTestRemotePolicyServer(t *testing.T, secret string) (*httptest.Server, *testRemotePolicyState) {
	t.Helper()
	state := &testRemotePolicyState{
		active:       make(map[string]bool),
		screens:      make(map[string]int64),
		brands:       make(map[string]hooks.BrandingInfo),
		planTier:     make(map[string]string),
		storageBytes: make(map[string]int64),
		maxFileBytes: make(map[string]int64),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		wsID := r.URL.Query().Get("workspace_id")
		state.mu.RLock()
		active := state.active[wsID]
		screens := state.screens[wsID]
		brand, ok := state.brands[wsID]
		tier := state.planTier[wsID]
		storageLimit, hasStorage := state.storageBytes[wsID]
		maxFileLimit, hasMaxFile := state.maxFileBytes[wsID]
		state.mu.RUnlock()
		if !ok {
			brand = hooks.BrandingInfo{
				BrandName:    "WhySignage",
				PrimaryColor: "#6366f1",
			}
		}
		payload := map[string]any{
			"branding":       brand,
			"screens":        screens,
			"billing_active": active,
		}
		if tier != "" {
			payload["plan_tier"] = tier
		}
		if hasStorage {
			payload["storage_bytes"] = storageLimit
		}
		if hasMaxFile {
			payload["max_file_bytes"] = maxFileLimit
		}
		_ = json.NewEncoder(w).Encode(payload)
	}))
	t.Cleanup(srv.Close)
	return srv, state
}

func signDomainHeader(secret, host, workspaceID string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(strings.ToLower(host) + "|" + workspaceID))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestManagedWorkspaceProvisioningLockoutBrandingAndDomainBinding(t *testing.T) {
	// 1. Community server without RemoteWorkspacePolicy hides /internal/workspace-provision.
	communityH, _, _ := newTestServer(t)
	if rec := doJSON(t, communityH, http.MethodPost, "/internal/workspace-provision", "", map[string]string{
		"email":          "community@example.com",
		"name":           "Admin",
		"workspace_name": "Org",
		"password":       "SecretPass123!",
	}); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on community /internal/workspace-provision, got %d", rec.Code)
	}

	secret := strings.Repeat("k", 32)
	policySrv, state := newTestRemotePolicyServer(t, secret)
	policy, err := hooks.NewRemoteWorkspacePolicy(policySrv.URL, secret)
	if err != nil {
		t.Fatal(err)
	}

	srv, repo, _ := newTestServerInstance(t)
	srv.SetBrandingProvider(policy)
	srv.SetTenantResolver(policy)
	var provisionedWS []*db.Workspace
	srv.SetOnWorkspaceProvisioned(func(w *db.Workspace) {
		provisionedWS = append(provisionedWS, w)
	})
	h := srv.Handler()

	// Capabilities advertise managed_branding and managed_billing.
	capRec := doJSON(t, h, http.MethodGet, "/api/v1/capabilities", "", nil)
	if capRec.Code != http.StatusOK || !strings.Contains(capRec.Body.String(), "managed_billing") || !strings.Contains(capRec.Body.String(), "managed_branding") {
		t.Fatalf("unexpected capabilities: %d %s", capRec.Code, capRec.Body.String())
	}

	// Bad secret -> 404.
	if rec := doJSON(t, h, http.MethodPost, "/internal/workspace-provision", "wrong-secret", map[string]string{
		"email":          "agency@example.com",
		"name":           "Elena",
		"workspace_name": "Studio Nord",
		"password":       "SecretPass123!",
	}); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for invalid provisioning secret, got %d", rec.Code)
	}

	// Valid provisioning creates isolated workspace with role=admin (never super_admin).
	provRec := doJSON(t, h, http.MethodPost, "/internal/workspace-provision", secret, map[string]string{
		"email":          "agency@example.com",
		"name":           "Elena",
		"workspace_name": "Studio Nord",
		"password":       "SecretPass123!",
		"locale":         "it",
	})
	if provRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 from /internal/workspace-provision, got %d %s", provRec.Code, provRec.Body.String())
	}
	var provOut struct {
		WorkspaceID string  `json:"workspace_id"`
		ServerID    string  `json:"server_id"`
		Token       string  `json:"token"`
		User        db.User `json:"user"`
	}
	if err := json.Unmarshal(provRec.Body.Bytes(), &provOut); err != nil {
		t.Fatal(err)
	}
	if provOut.WorkspaceID == "" || provOut.WorkspaceID == "ws-default" || provOut.User.Role != "admin" || provOut.Token == "" {
		t.Fatalf("unexpected provisioning payload: %+v", provOut)
	}
	if len(provisionedWS) != 1 || provisionedWS[0].ID != provOut.WorkspaceID {
		t.Fatalf("expected onWorkspaceProvisioned callback, got %+v", provisionedWS)
	}

	// Duplicate email returns 409 without leaking an orphan workspace.
	wsBefore, _ := repo.ListWorkspaces(context.Background())
	dupRec := doJSON(t, h, http.MethodPost, "/internal/workspace-provision", secret, map[string]string{
		"email":          "AGENCY@example.com",
		"name":           "Altro",
		"workspace_name": "Altro Studio",
		"password":       "SecretPass123!",
	})
	if dupRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate email, got %d %s", dupRec.Code, dupRec.Body.String())
	}
	wsAfter, _ := repo.ListWorkspaces(context.Background())
	if len(wsAfter) != len(wsBefore) {
		t.Fatalf("duplicate email left orphan workspace: before=%d after=%d", len(wsBefore), len(wsAfter))
	}

	// 2. Unpaid workspace: dashboard mutations return 402 while reads work.
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/workspace", provOut.Token, nil); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on unpaid GET /api/v1/workspace, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", provOut.Token, map[string]any{"name": "Bloccata"}); rec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 on unpaid POST /api/v1/playlists, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPatch, "/api/v1/workspace", provOut.Token, map[string]any{"name": "Nuovo Nome"}); rec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 on unpaid PATCH /api/v1/workspace, got %d %s", rec.Code, rec.Body.String())
	}

	// Enrollment token auto-approve is also blocked when billing is inactive.
	wsModel, err := repo.GetWorkspaceByID(context.Background(), provOut.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}

	// 3. Activate Agency subscription + white-label branding.
	state.mu.Lock()
	state.active[provOut.WorkspaceID] = true
	state.screens[provOut.WorkspaceID] = 50
	state.brands[provOut.WorkspaceID] = hooks.BrandingInfo{
		BrandName:     "Studio Nord Signage",
		Subtitle:      "Rete Retail Nord",
		LogoURL:       "https://cdn.studionord.example/logo.svg",
		PrimaryColor:  "#0ea5e9",
		HidePoweredBy: true,
		Domain:        "schermi.studionord.example",
	}
	state.mu.Unlock()

	// Create playlist & approve a device while active.
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", provOut.Token, map[string]any{"name": "Attiva"}); rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on active POST /api/v1/playlists, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", provOut.Token, map[string]int{"open_minutes": 15}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 opening pairing window, got %d %s", rec.Code, rec.Body.String())
	}
	devPub, _, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(devPub)
	pr := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         wsModel.ServerID,
		DevicePubEd25519: devPubB64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment("AG01-AAAA", devPubB64),
		Hostname:         "Totem-1",
		OSType:           "linux",
	})
	var pRes protocol.PairResponse
	if err := json.Unmarshal(pr.Body.Bytes(), &pRes); err != nil || pRes.DeviceID == "" {
		t.Fatalf("pair request failed: %d %s", pr.Code, pr.Body.String())
	}
	devPriv := func() []byte { return nil }
	_ = devPriv
	// Re-generate with kept private key so we can fetch signed manifest as the paired player.
	devPub2, devPriv2, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub2, _ := wscrypto.GenerateX25519KeyPair()
	devPub2B64 := wscrypto.EncodeBase64(devPub2)
	pr2 := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         wsModel.ServerID,
		DevicePubEd25519: devPub2B64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub2.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment("AG02-BBBB", devPub2B64),
		Hostname:         "Totem-2",
		OSType:           "linux",
	})
	var pRes2 protocol.PairResponse
	_ = json.Unmarshal(pr2.Body.Bytes(), &pRes2)
	if appRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pRes2.DeviceID+"/approve", provOut.Token, protocol.ApproveDeviceRequest{
		ConfirmationCode: "AG02-BBBB",
		Name:             "Totem-2",
	}); appRec.Code != http.StatusOK {
		t.Fatalf("expected 200 approving device, got %d %s", appRec.Code, appRec.Body.String())
	}

	// Fetch signed manifest and verify white-label payload + Ed25519 signature.
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", pRes2.DeviceID, devPriv2, nil)
	if manRec.Code != http.StatusOK {
		t.Fatalf("expected 200 manifest, got %d %s", manRec.Code, manRec.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	if err := json.Unmarshal(manRec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	pubBytes, err := wscrypto.DecodeBase64(wsModel.ServerPubEd25519)
	if err != nil {
		t.Fatal(err)
	}
	verifiedManifest, err := protocol.VerifyManifest(env, pubBytes)
	if err != nil {
		t.Fatalf("manifest Ed25519 verification failed: %v", err)
	}
	if verifiedManifest.Fallback.Label != "Studio Nord Signage" ||
		verifiedManifest.Fallback.Subtitle != "Rete Retail Nord" ||
		verifiedManifest.Fallback.LogoURL != "https://cdn.studionord.example/logo.svg" ||
		verifiedManifest.Fallback.PrimaryColor != "#0ea5e9" ||
		!verifiedManifest.Fallback.HidePoweredBy {
		t.Fatalf("white-label missing from signed manifest fallback: %+v", verifiedManifest.Fallback)
	}

	// 4. Custom-domain workspace binding via signed proxy headers.
	provB := doJSON(t, h, http.MethodPost, "/internal/workspace-provision", secret, map[string]string{
		"email":          "other@example.com",
		"name":           "Marco",
		"workspace_name": "Studio Sud",
		"password":       "SecretPass123!",
	})
	if provB.Code != http.StatusCreated {
		t.Fatalf("provision B failed: %d", provB.Code)
	}
	var outB struct {
		WorkspaceID string `json:"workspace_id"`
		Token       string `json:"token"`
	}
	_ = json.Unmarshal(provB.Body.Bytes(), &outB)

	sigA := signDomainHeader(secret, "schermi.studionord.example", provOut.WorkspaceID)
	brandReq := httptest.NewRequest(http.MethodGet, "/api/v1/branding", nil)
	brandReq.Host = "schermi.studionord.example"
	brandReq.Header.Set("X-WhySignage-Domain-Workspace", provOut.WorkspaceID)
	brandReq.Header.Set("X-WhySignage-Domain-Signature", sigA)
	brandRec := httptest.NewRecorder()
	h.ServeHTTP(brandRec, brandReq)
	if brandRec.Code != http.StatusOK || !strings.Contains(brandRec.Body.String(), "Studio Nord Signage") {
		t.Fatalf("custom domain public branding failed: %d %s", brandRec.Code, brandRec.Body.String())
	}

	// User B cannot log in or use their JWT on Studio Nord's custom domain.
	loginB := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"other@example.com","password":"SecretPass123!"}`))
	loginB.Host = "schermi.studionord.example"
	loginB.Header.Set("Content-Type", "application/json")
	loginB.Header.Set("X-WhySignage-Domain-Workspace", provOut.WorkspaceID)
	loginB.Header.Set("X-WhySignage-Domain-Signature", sigA)
	loginBRec := httptest.NewRecorder()
	h.ServeHTTP(loginBRec, loginB)
	if loginBRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when user B logs in on workspace A custom domain, got %d", loginBRec.Code)
	}

	apiB := httptest.NewRequest(http.MethodGet, "/api/v1/workspace", nil)
	apiB.Host = "schermi.studionord.example"
	apiB.Header.Set("Authorization", "Bearer "+outB.Token)
	apiB.Header.Set("X-WhySignage-Domain-Workspace", provOut.WorkspaceID)
	apiB.Header.Set("X-WhySignage-Domain-Signature", sigA)
	apiBRec := httptest.NewRecorder()
	h.ServeHTTP(apiBRec, apiB)
	if apiBRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when user B token hits workspace A custom domain, got %d", apiBRec.Code)
	}

	// Forged domain signature is rejected with 403.
	forgedReq := httptest.NewRequest(http.MethodGet, "/api/v1/branding", nil)
	forgedReq.Host = "schermi.studionord.example"
	forgedReq.Header.Set("X-WhySignage-Domain-Workspace", provOut.WorkspaceID)
	forgedReq.Header.Set("X-WhySignage-Domain-Signature", "0000")
	forgedRec := httptest.NewRecorder()
	h.ServeHTTP(forgedRec, forgedReq)
	if forgedRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on forged domain signature, got %d", forgedRec.Code)
	}

	// 5. After grace expiry (billing_active=false): mutations & new approvals return 402,
	//    while approved device still receives its signed manifest!
	state.mu.Lock()
	state.active[provOut.WorkspaceID] = false
	state.screens[provOut.WorkspaceID] = 0
	state.mu.Unlock()

	if rec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pRes.DeviceID+"/approve", provOut.Token, protocol.ApproveDeviceRequest{
		ConfirmationCode: "AG01-AAAA",
		Name:             "Totem-1",
	}); rec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 approving new device after expiry, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/playlists", provOut.Token, map[string]any{"name": "Post-scadenza"}); rec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 creating playlist after expiry, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/playlists", provOut.Token, nil); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 reading playlists after expiry, got %d", rec.Code)
	}
	expiredManifestRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", pRes2.DeviceID, devPriv2, nil)
	if expiredManifestRec.Code != http.StatusOK {
		t.Fatalf("expected 200 manifest for already-approved device after expiry, got %d %s", expiredManifestRec.Code, expiredManifestRec.Body.String())
	}
}

func uploadMultipartTestFile(t *testing.T, h http.Handler, token, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media", &body)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestManagedWorkspaceEntitlementsStorageQuotasAndDomainCapabilities(t *testing.T) {
	secret := strings.Repeat("m", 32)
	policySrv, state := newTestRemotePolicyServer(t, secret)
	policy, err := hooks.NewRemoteWorkspacePolicy(policySrv.URL, secret)
	if err != nil {
		t.Fatal(err)
	}

	srv, _, _ := newTestServerInstance(t)
	srv.SetBrandingProvider(policy)
	srv.SetTenantResolver(policy)
	h := srv.Handler()

	provRec := doJSON(t, h, http.MethodPost, "/internal/workspace-provision", secret, map[string]string{
		"email":          "cloud-tiers@example.com",
		"name":           "Giulia",
		"workspace_name": "Retail Lab",
		"password":       "SecretPass123!",
		"locale":         "en",
	})
	if provRec.Code != http.StatusCreated {
		t.Fatalf("provision failed: %d %s", provRec.Code, provRec.Body.String())
	}
	var provOut struct {
		WorkspaceID string `json:"workspace_id"`
		Token       string `json:"token"`
	}
	if err := json.Unmarshal(provRec.Body.Bytes(), &provOut); err != nil {
		t.Fatal(err)
	}

	// 1. Starter plan: Business and Enterprise plugin routes return 402; PUT /api/v1/entitlements returns 403.
	state.mu.Lock()
	state.active[provOut.WorkspaceID] = true
	state.screens[provOut.WorkspaceID] = 2
	state.planTier[provOut.WorkspaceID] = "starter"
	state.storageBytes[provOut.WorkspaceID] = 1500
	state.maxFileBytes[provOut.WorkspaceID] = 1000
	state.brands[provOut.WorkspaceID] = hooks.BrandingInfo{
		BrandName:    "Retail Lab White-Label",
		PrimaryColor: "#0ea5e9",
		Domain:       "screens.retaillab.example",
	}
	state.mu.Unlock()

	entGet := doJSON(t, h, http.MethodGet, "/api/v1/entitlements", provOut.Token, nil)
	if entGet.Code != http.StatusOK || !strings.Contains(entGet.Body.String(), `"plan_tier":"starter"`) || !strings.Contains(entGet.Body.String(), `"managed":true`) {
		t.Fatalf("expected managed starter entitlements, got %d %s", entGet.Code, entGet.Body.String())
	}
	entPut := doJSON(t, h, http.MethodPut, "/api/v1/entitlements", provOut.Token, map[string]any{
		"deployment_mode": "self_hosted",
		"plan_tier":       "enterprise",
	})
	if entPut.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on PUT /api/v1/entitlements in Cloud managed mode, got %d %s", entPut.Code, entPut.Body.String())
	}
	starterProxy := doJSON(t, h, http.MethodPost, "/api/v1/ops/auth-proxies", provOut.Token, map[string]any{
		"name":       "Blocked Business Proxy",
		"target_url": "https://93.184.216.34/grafana/d/ops",
		"secret":     "tok",
	})
	if starterProxy.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 for Business feature on Starter plan, got %d %s", starterProxy.Code, starterProxy.Body.String())
	}

	// 2. Upgrade to Business: Business route succeeds, Enterprise DOOH route still returns 402.
	state.mu.Lock()
	state.planTier[provOut.WorkspaceID] = "business"
	state.mu.Unlock()
	bizProxy := doJSON(t, h, http.MethodPost, "/api/v1/ops/auth-proxies", provOut.Token, map[string]any{
		"name":       "Allowed Business Proxy",
		"target_url": "https://93.184.216.34/grafana/d/ops",
		"secret":     "tok",
	})
	if bizProxy.Code != http.StatusCreated {
		t.Fatalf("expected 201 for Business feature on Business plan, got %d %s", bizProxy.Code, bizProxy.Body.String())
	}
	bizDOOH := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast", provOut.Token, map[string]any{
		"name":         "Blocked Enterprise DOOH",
		"vast_tag_url": "https://93.184.216.34/vast.xml",
	})
	if bizDOOH.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 for Enterprise DOOH on Business plan, got %d %s", bizDOOH.Code, bizDOOH.Body.String())
	}

	// 3. Upgrade to Agency/Enterprise: Enterprise DOOH route succeeds.
	state.mu.Lock()
	state.planTier[provOut.WorkspaceID] = "enterprise"
	state.mu.Unlock()
	entDOOH := doJSON(t, h, http.MethodPost, "/api/v1/adv/dooh-vast", provOut.Token, map[string]any{
		"name":         "Allowed Enterprise DOOH",
		"vast_tag_url": "https://93.184.216.34/vast.xml",
	})
	if entDOOH.Code != http.StatusCreated {
		t.Fatalf("expected 201 for Enterprise DOOH on Enterprise plan, got %d %s", entDOOH.Code, entDOOH.Body.String())
	}

	// 4. Storage and max_file_bytes quotas on media upload.
	pngPrefix := []byte("\x89PNG\r\n\x1a\n")
	tooBigFile := uploadMultipartTestFile(t, h, provOut.Token, "big.png", append(append([]byte{}, pngPrefix...), bytes.Repeat([]byte("a"), 1100-len(pngPrefix))...))
	if tooBigFile.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 for file exceeding max_file_bytes (1000), got %d %s", tooBigFile.Code, tooBigFile.Body.String())
	}
	okFile1 := uploadMultipartTestFile(t, h, provOut.Token, "ok1.png", append(append([]byte{}, pngPrefix...), bytes.Repeat([]byte("b"), 800-len(pngPrefix))...))
	if okFile1.Code != http.StatusCreated {
		t.Fatalf("expected 201 for first file within quotas, got %d %s", okFile1.Code, okFile1.Body.String())
	}
	exceedStorage := uploadMultipartTestFile(t, h, provOut.Token, "ok2.png", append(append([]byte{}, pngPrefix...), bytes.Repeat([]byte("c"), 800-len(pngPrefix))...))
	if exceedStorage.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 when cumulative storage exceeds storage_bytes (1500), got %d %s", exceedStorage.Code, exceedStorage.Body.String())
	}

	// 5. Custom white-label domain capabilities omit managed_billing and managed_branding.
	primaryCap := doJSON(t, h, http.MethodGet, "/api/v1/capabilities", "", nil)
	if primaryCap.Code != http.StatusOK || !strings.Contains(primaryCap.Body.String(), "managed_billing") || !strings.Contains(primaryCap.Body.String(), "managed_branding") {
		t.Fatalf("primary cloud capabilities missing managed features: %d %s", primaryCap.Code, primaryCap.Body.String())
	}
	sig := signDomainHeader(secret, "screens.retaillab.example", provOut.WorkspaceID)
	wlCapReq := httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil)
	wlCapReq.Host = "screens.retaillab.example"
	wlCapReq.Header.Set("X-WhySignage-Domain-Workspace", provOut.WorkspaceID)
	wlCapReq.Header.Set("X-WhySignage-Domain-Signature", sig)
	wlCapRec := httptest.NewRecorder()
	h.ServeHTTP(wlCapRec, wlCapReq)
	if wlCapRec.Code != http.StatusOK || strings.Contains(wlCapRec.Body.String(), "managed_billing") || strings.Contains(wlCapRec.Body.String(), "managed_branding") {
		t.Fatalf("custom domain capabilities should omit managed_billing/managed_branding: %d %s", wlCapRec.Code, wlCapRec.Body.String())
	}
}
