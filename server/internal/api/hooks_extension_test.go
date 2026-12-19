// SPDX-License-Identifier: AGPL-3.0-or-later

package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/hooks"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/api"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

type stubAuthProvider struct{}

func (stubAuthProvider) ListPublicProviders(_ context.Context, workspaceID string) ([]hooks.PublicAuthProvider, error) {
	return []hooks.PublicAuthProvider{
		{ID: "sso-1", Kind: "oidc", Name: "Corporate SSO (" + workspaceID + ")"},
	}, nil
}

func (stubAuthProvider) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/enterprise/sso/custom-ping", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"sso":"ok"}`))
	})
}

type stubTenantResolver struct {
	blockResource string
}

func (stubTenantResolver) CheckBillingActive(context.Context, string) error { return nil }

func (s stubTenantResolver) CheckQuota(_ context.Context, _ string, resource string, currentUsage int64) error {
	if s.blockResource != "" && resource == s.blockResource {
		return errors.New("QUOTA_EXCEEDED: " + resource)
	}
	if resource == "devices" && currentUsage >= 1 {
		return errors.New("QUOTA_EXCEEDED: max_devices limit reached")
	}
	return nil
}

func (stubTenantResolver) ListActiveWorkspaceIDs(context.Context) ([]string, error) { return nil, nil }

func (stubTenantResolver) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/enterprise/tenants/custom-status", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"tenants":"active"}`))
	})
}

type stubBrandingProvider struct{}

func (stubBrandingProvider) ResolveBranding(_ context.Context, wsID, _ string) (hooks.BrandingInfo, error) {
	return hooks.BrandingInfo{
		WorkspaceID:   wsID,
		BrandName:     "Acme Signage",
		Subtitle:      "White-Label Cloud",
		PrimaryColor:  "#0ea5e9",
		HidePoweredBy: true,
	}, nil
}

func (stubBrandingProvider) RegisterRoutes(*http.ServeMux) {}

type stubPluginLoader struct{}

func (stubPluginLoader) AuthorizePlugin(_ context.Context, _ string, pluginID string) error {
	if pluginID == "com.whysignage.blocked-pro" {
		return errors.New("commercial license required")
	}
	return nil
}

type stubCommercialModule struct{}

func (stubCommercialModule) Name() string { return "dooh" }

func (stubCommercialModule) Features() []string { return []string{"dooh_sov", "vast_backfill"} }

func (stubCommercialModule) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/dooh/custom-ping", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"dooh":"ok"}`))
	})
}

func newTestServerInstance(t *testing.T) (*api.Server, *db.Repository, *db.Workspace) {
	t.Helper()
	ctx := context.Background()
	database, err := db.Open(ctx, "sqlite://:memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })

	repo := db.NewRepository(database)
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cas, err := storage.NewLocalCAS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return api.NewServer(repo, cas, []byte("test-jwt-secret-key"), nil), repo, wsModel
}

func TestCommunityDefaultsAndRemovedProprietaryRoutesReturn404(t *testing.T) {
	h, _, _ := newTestServer(t)

	capRec := doJSON(t, h, http.MethodGet, "/api/v1/capabilities", "", nil)
	if capRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/capabilities expected 200, got %d %s", capRec.Code, capRec.Body.String())
	}
	var caps hooks.Capabilities
	if err := json.Unmarshal(capRec.Body.Bytes(), &caps); err != nil {
		t.Fatal(err)
	}
	if caps.Edition != "community" || len(caps.Features) != 0 {
		t.Fatalf("expected community edition with no commercial features, got %+v", caps)
	}

	brandRec := doJSON(t, h, http.MethodGet, "/api/v1/branding", "", nil)
	if brandRec.Code != http.StatusOK || !strings.Contains(brandRec.Body.String(), `"brand_name":"WhySignage"`) {
		t.Fatalf("expected community branding WhySignage, got %d %s", brandRec.Code, brandRec.Body.String())
	}

	ssoRec := doJSON(t, h, http.MethodGet, "/api/v1/sso/providers/public", "", nil)
	if ssoRec.Code != http.StatusOK || strings.TrimSpace(ssoRec.Body.String()) != "[]" {
		t.Fatalf("expected empty public SSO list in community, got %d %s", ssoRec.Code, ssoRec.Body.String())
	}

	removedPaths := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/enterprise/tenants"},
		{http.MethodGet, "/api/v1/enterprise/license"},
		{http.MethodGet, "/api/v1/enterprise/billing/summary"},
		{http.MethodGet, "/api/v1/dooh/campaigns"},
		{http.MethodGet, "/api/v1/auth-web-sources"},
	}
	for _, tc := range removedPaths {
		rec := doJSON(t, h, tc.method, tc.path, "", nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 on removed proprietary route %s %s, got %d", tc.method, tc.path, rec.Code)
		}
	}
}

func TestOpenCoreHooksExtensionMountingAndQuotaEnforcement(t *testing.T) {
	srv, _, wsModel := newTestServerInstance(t)
	srv.SetAuthProvider(stubAuthProvider{})
	srv.SetTenantResolver(stubTenantResolver{blockResource: "storage_bytes"})
	srv.SetBrandingProvider(stubBrandingProvider{})
	srv.SetPluginLoader(stubPluginLoader{})
	srv.RegisterCommercialModule(stubCommercialModule{})

	h := srv.Handler()
	token := setupAdminToken(t, h)

	// 1. /api/v1/capabilities reports enterprise edition and all mounted module features
	capRec := doJSON(t, h, http.MethodGet, "/api/v1/capabilities", "", nil)
	var caps hooks.Capabilities
	_ = json.Unmarshal(capRec.Body.Bytes(), &caps)
	if caps.Edition != "enterprise" {
		t.Fatalf("expected edition=enterprise when hooks mounted, got %+v", caps)
	}
	capStr := capRec.Body.String()
	for _, feat := range []string{"multi_tenant", "sso", "white_label", "commercial_plugins", "dooh_sov", "vast_backfill"} {
		if !strings.Contains(capStr, feat) {
			t.Fatalf("expected capability %q in %s", feat, capStr)
		}
	}

	// 2. Branding & public SSO providers delegate to mounted hooks
	brandRec := doJSON(t, h, http.MethodGet, "/api/v1/branding", "", nil)
	if brandRec.Code != http.StatusOK || !strings.Contains(brandRec.Body.String(), `"brand_name":"Acme Signage"`) {
		t.Fatalf("expected custom branding from hook, got %d %s", brandRec.Code, brandRec.Body.String())
	}
	ssoRec := doJSON(t, h, http.MethodGet, "/api/v1/sso/providers/public", "", nil)
	if ssoRec.Code != http.StatusOK || !strings.Contains(ssoRec.Body.String(), "Corporate SSO") {
		t.Fatalf("expected custom public SSO list from hook, got %d %s", ssoRec.Code, ssoRec.Body.String())
	}

	// 3. Extension HTTP routes mounted from AuthProvider, TenantResolver, CommercialModule work cleanly
	for _, tc := range []struct {
		path string
		want string
	}{
		{"/api/v1/enterprise/sso/custom-ping", `"sso":"ok"`},
		{"/api/v1/enterprise/tenants/custom-status", `"tenants":"active"`},
		{"/api/v1/dooh/custom-ping", `"dooh":"ok"`},
	} {
		rec := doJSON(t, h, http.MethodGet, tc.path, "", nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("extension route %s failed: %d %s", tc.path, rec.Code, rec.Body.String())
		}
	}

	// 4. TenantResolver CheckQuota blocks media upload with 402
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "blocked.png")
	_, _ = fw.Write([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	_ = mw.Close()
	mReq := httptest.NewRequest(http.MethodPost, "/api/v1/media", &mp)
	mReq.Header.Set("Authorization", "Bearer "+token)
	mReq.Header.Set("Content-Type", mw.FormDataContentType())
	mRec := httptest.NewRecorder()
	h.ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusPaymentRequired || !strings.Contains(mRec.Body.String(), "QUOTA_EXCEEDED") {
		t.Fatalf("expected 402 QUOTA_EXCEEDED on storage_bytes hook, got %d %s", mRec.Code, mRec.Body.String())
	}

	// 5. TenantResolver CheckQuota blocks 2nd device approval with 402
	doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", token, map[string]int{"open_minutes": 15})
	pairAndApprove := func(code, hostname string) int {
		devPub, _, _ := wscrypto.GenerateEd25519KeyPair()
		_, xPub, _ := wscrypto.GenerateX25519KeyPair()
		devPubB64 := wscrypto.EncodeBase64(devPub)
		pr := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
			ServerID:         wsModel.ServerID,
			DevicePubEd25519: devPubB64,
			DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
			CodeCommitment:   wscrypto.ComputeCodeCommitment(code, devPubB64),
			Hostname:         hostname,
			OSType:           "linux",
		})
		var pRes protocol.PairResponse
		_ = json.Unmarshal(pr.Body.Bytes(), &pRes)
		app := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pRes.DeviceID+"/approve", token, protocol.ApproveDeviceRequest{
			ConfirmationCode: code,
			Name:             hostname,
		})
		return app.Code
	}
	if c1 := pairAndApprove("HK01-AAAA", "HookDev1"); c1 != http.StatusOK {
		t.Fatalf("expected 1st device approval 200, got %d", c1)
	}
	if c2 := pairAndApprove("HK02-BBBB", "HookDev2"); c2 != http.StatusPaymentRequired {
		t.Fatalf("expected 2nd device approval 402 from hook, got %d", c2)
	}

	// 6. PluginLoader AuthorizePlugin blocks commercial plugin ID with 402
	plugRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", token, map[string]any{
		"manifest": map[string]any{
			"id":               "com.whysignage.blocked-pro",
			"name":             "Blocked Pro Plugin",
			"version":          "1.0.0",
			"description":      "Commercial plugin",
			"author":           "WhySignage",
			"license":          "Commercial",
			"min_core_version": "1.0.0",
			"categories":       []string{"utilities"},
			"permissions":      []string{"events.emit"},
			"layers": map[string]any{
				"client_widget": map[string]any{
					"entrypoint": "widget/index.html",
				},
			},
		},
	})
	if plugRec.Code != http.StatusPaymentRequired || !strings.Contains(plugRec.Body.String(), "commercial license required") {
		t.Fatalf("expected 402 from PluginLoader hook, got %d %s", plugRec.Code, plugRec.Body.String())
	}
}
