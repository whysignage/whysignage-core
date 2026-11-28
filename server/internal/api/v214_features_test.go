package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/api"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV214MultiTenantPluginIsolation(t *testing.T) {
	h, _, _ := newTestServer(t)
	tokenA := setupAdminToken(t, h)

	// Create Tenant B and switch token context
	createB := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants", tokenA, map[string]any{
		"name":   "Tenant Beta",
		"locale": "en",
	})
	if createB.Code != http.StatusCreated {
		t.Fatalf("create tenant B: %d %s", createB.Code, createB.Body.String())
	}
	var wsB db.Workspace
	_ = json.Unmarshal(createB.Body.Bytes(), &wsB)

	swB := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants/"+wsB.ID+"/switch", tokenA, nil)
	if swB.Code != http.StatusOK {
		t.Fatalf("switch tenant B: %d %s", swB.Code, swB.Body.String())
	}
	var swRes struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(swB.Body.Bytes(), &swRes)
	tokenB := swRes.Token

	const pluginID = "com.whysignage.ai-audience-counter"

	// Install same plugin ID in both Tenant A and Tenant B
	instA := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", tokenA, map[string]string{"plugin_id": pluginID})
	if instA.Code != http.StatusCreated {
		t.Fatalf("install plugin in tenant A failed: %d %s", instA.Code, instA.Body.String())
	}
	instB := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", tokenB, map[string]string{"plugin_id": pluginID})
	if instB.Code != http.StatusCreated {
		t.Fatalf("install plugin in tenant B failed: %d %s", instB.Code, instB.Body.String())
	}

	// Update config independently in A and B
	cfgA := doJSON(t, h, http.MethodPut, "/api/v1/plugins/"+pluginID+"/config", tokenA, map[string]any{
		"config": map[string]string{"zone": "Lobby-A"},
	})
	if cfgA.Code != http.StatusOK {
		t.Fatalf("update config A failed: %d %s", cfgA.Code, cfgA.Body.String())
	}
	cfgB := doJSON(t, h, http.MethodPut, "/api/v1/plugins/"+pluginID+"/config", tokenB, map[string]any{
		"config": map[string]string{"zone": "Lobby-B"},
	})
	if cfgB.Code != http.StatusOK {
		t.Fatalf("update config B failed: %d %s", cfgB.Code, cfgB.Body.String())
	}

	// Disable Tenant B's copy and confirm Tenant A remains enabled with its own config
	togB := doJSON(t, h, http.MethodPatch, "/api/v1/plugins/"+pluginID+"/toggle", tokenB, map[string]bool{"enabled": false})
	if togB.Code != http.StatusOK {
		t.Fatalf("toggle B failed: %d %s", togB.Code, togB.Body.String())
	}

	listARec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/installed", tokenA, nil)
	var listA []db.InstalledPlugin
	_ = json.Unmarshal(listARec.Body.Bytes(), &listA)
	if len(listA) != 1 || !listA[0].Enabled || !strings.Contains(listA[0].ConfigJSON, "Lobby-A") {
		t.Fatalf("tenant A plugin state corrupted by tenant B mutations: %+v", listA)
	}

	listBRec := doJSON(t, h, http.MethodGet, "/api/v1/plugins/installed", tokenB, nil)
	var listB []db.InstalledPlugin
	_ = json.Unmarshal(listBRec.Body.Bytes(), &listB)
	if len(listB) != 1 || listB[0].Enabled || !strings.Contains(listB[0].ConfigJSON, "Lobby-B") {
		t.Fatalf("tenant B plugin state unexpected: %+v", listB)
	}

	// Uninstall Tenant B's copy and verify Tenant A's plugin is preserved
	delB := doJSON(t, h, http.MethodDelete, "/api/v1/plugins/"+pluginID, tokenB, nil)
	if delB.Code != http.StatusNoContent {
		t.Fatalf("delete B failed: %d %s", delB.Code, delB.Body.String())
	}

	listBAfter := doJSON(t, h, http.MethodGet, "/api/v1/plugins/installed", tokenB, nil)
	var listBEmpty []db.InstalledPlugin
	_ = json.Unmarshal(listBAfter.Body.Bytes(), &listBEmpty)
	if len(listBEmpty) != 0 {
		t.Fatalf("expected 0 plugins in tenant B after uninstall, got %d", len(listBEmpty))
	}

	listAAfter := doJSON(t, h, http.MethodGet, "/api/v1/plugins/installed", tokenA, nil)
	var listAStill []db.InstalledPlugin
	_ = json.Unmarshal(listAAfter.Body.Bytes(), &listAStill)
	if len(listAStill) != 1 || !strings.Contains(listAStill[0].ConfigJSON, "Lobby-A") {
		t.Fatalf("expected tenant A plugin preserved after tenant B uninstall, got %+v", listAStill)
	}
}

func TestV214DomainAndTenantScopedPublicSSO(t *testing.T) {
	h, _, _ := newTestServer(t)
	tokenA := setupAdminToken(t, h)

	createB := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants", tokenA, map[string]any{
		"name":   "Acme Retail",
		"locale": "en",
	})
	var wsB db.Workspace
	_ = json.Unmarshal(createB.Body.Bytes(), &wsB)

	swB := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants/"+wsB.ID+"/switch", tokenA, nil)
	var swRes struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(swB.Body.Bytes(), &swRes)
	tokenB := swRes.Token

	// Configure custom white-label domain for Tenant B
	brandB := doJSON(t, h, http.MethodPut, "/api/v1/enterprise/branding", tokenB, map[string]any{
		"domain":     "acme.signage.local",
		"brand_name": "Acme Signage",
	})
	if brandB.Code != http.StatusOK {
		t.Fatalf("branding B failed: %d %s", brandB.Code, brandB.Body.String())
	}

	// Create distinct SSO providers in Tenant A and Tenant B
	ssoA := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/sso/providers", tokenA, map[string]any{
		"kind": "oidc",
		"name": "Default Workspace SSO",
	})
	if ssoA.Code != http.StatusCreated {
		t.Fatalf("create sso A failed: %d %s", ssoA.Code, ssoA.Body.String())
	}
	ssoB := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/sso/providers", tokenB, map[string]any{
		"kind": "oidc",
		"name": "Acme Custom SSO",
	})
	if ssoB.Code != http.StatusCreated {
		t.Fatalf("create sso B failed: %d %s", ssoB.Code, ssoB.Body.String())
	}

	// 1. Filtering by Tenant B custom domain returns ONLY Tenant B's SSO provider
	domRec := doJSON(t, h, http.MethodGet, "/api/v1/sso/providers/public?domain=acme.signage.local", "", nil)
	if domRec.Code != http.StatusOK {
		t.Fatalf("public sso by domain failed: %d %s", domRec.Code, domRec.Body.String())
	}
	var domProviders []struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
		Name string `json:"name"`
	}
	_ = json.Unmarshal(domRec.Body.Bytes(), &domProviders)
	if len(domProviders) != 1 || domProviders[0].Name != "Acme Custom SSO" {
		t.Fatalf("expected only Acme Custom SSO for domain=acme.signage.local, got %+v", domProviders)
	}

	// 2. Filtering by explicit workspace_id returns ONLY that workspace's SSO provider
	wsRec := doJSON(t, h, http.MethodGet, "/api/v1/sso/providers/public?workspace_id=ws-default", "", nil)
	var wsProviders []struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(wsRec.Body.Bytes(), &wsProviders)
	if len(wsProviders) != 1 || wsProviders[0].Name != "Default Workspace SSO" {
		t.Fatalf("expected only Default Workspace SSO for workspace_id=ws-default, got %+v", wsProviders)
	}

	// 3. Unmatched domain (e.g. localhost) keeps default fallback listing enabled providers
	locRec := doJSON(t, h, http.MethodGet, "/api/v1/sso/providers/public?domain=localhost", "", nil)
	var locProviders []struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(locRec.Body.Bytes(), &locProviders)
	if len(locProviders) != 2 {
		t.Fatalf("expected fallback to return 2 providers on unmatched domain, got %+v", locProviders)
	}
}

func TestV214SetOnTenantCreatedHook(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, "sqlite://:memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	repo := db.NewRepository(database)
	if _, err := repo.EnsureDefaultWorkspace(ctx); err != nil {
		t.Fatal(err)
	}
	cas, err := storage.NewLocalCAS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := api.NewServer(repo, cas, []byte("test-jwt-secret-key"), nil)

	var mu sync.Mutex
	var captured *db.Workspace
	srv.SetOnTenantCreated(func(w *db.Workspace) {
		mu.Lock()
		defer mu.Unlock()
		captured = w
	})

	h := srv.Handler()
	token := setupAdminToken(t, h)
	res := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/tenants", token, map[string]string{
		"name":   "Hooked Tenant",
		"locale": "de",
	})
	if res.Code != http.StatusCreated {
		t.Fatalf("create tenant failed: %d %s", res.Code, res.Body.String())
	}
	var created db.Workspace
	_ = json.Unmarshal(res.Body.Bytes(), &created)

	mu.Lock()
	defer mu.Unlock()
	if captured == nil || captured.ID != created.ID || captured.ServerID != created.ServerID || captured.ServerPubEd25519 == "" {
		t.Fatalf("expected SetOnTenantCreated callback with full workspace identity, got %+v", captured)
	}

	_ = httptest.NewRecorder()
}
