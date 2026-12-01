package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/wayfinder"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV227MultiLocaleProfileWorkspaceAndWayfinderPWA(t *testing.T) {
	h, repo, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	ctx := context.Background()

	locales := []struct {
		input string
		canon string
	}{
		{"es", "es"},
		{"fr", "fr"},
		{"de", "de"},
		{"pt-pt", "pt-PT"},
		{"pt-br", "pt-BR"},
		{"pl", "pl"},
		{"ru", "ru"},
		{"zh", "zh"},
		{"hi", "hi"},
		{"ja", "ja"},
		{"ar", "ar"},
		{"he", "he"},
		{"en", "en"},
		{"it", "it"},
	}

	for _, tc := range locales {
		meRec := doJSON(t, h, http.MethodPatch, "/api/v1/auth/me", adminToken, map[string]any{
			"name":   "Admin",
			"locale": tc.input,
		})
		if meRec.Code != http.StatusOK || !strings.Contains(meRec.Body.String(), `"locale":"`+tc.canon+`"`) {
			t.Fatalf("PATCH /api/v1/auth/me locale=%s failed: %d %s", tc.input, meRec.Code, meRec.Body.String())
		}

		wsRec := doJSON(t, h, http.MethodPatch, "/api/v1/workspace", adminToken, map[string]any{
			"default_locale": tc.input,
		})
		if wsRec.Code != http.StatusOK || !strings.Contains(wsRec.Body.String(), `"default_locale":"`+tc.canon+`"`) {
			t.Fatalf("PATCH /api/v1/workspace default_locale=%s failed: %d %s", tc.input, wsRec.Code, wsRec.Body.String())
		}
	}

	badMe := doJSON(t, h, http.MethodPatch, "/api/v1/auth/me", adminToken, map[string]any{"name": "Admin", "locale": "xx"})
	if badMe.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid /auth/me locale, got %d", badMe.Code)
	}
	badWs := doJSON(t, h, http.MethodPatch, "/api/v1/workspace", adminToken, map[string]any{"default_locale": "xx"})
	if badWs.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid /workspace default_locale, got %d", badWs.Code)
	}

	b := &db.WayfinderBuildingRecord{
		ID:            "b-multi",
		WorkspaceID:   wsModel.ID,
		Name:          "Global Hub",
		DefaultLocale: "ja",
		Graph: wayfinder.Building{
			ID: "b-multi", Name: "Global Hub", DefaultLocale: "ja",
			Floors: []wayfinder.Floor{{ID: "f0", Level: 0, Label: "1F", WidthM: 40, HeightM: 30}},
			Nodes: []wayfinder.NavNode{
				{ID: "n0", FloorID: "f0", X: 1, Y: 1, Kind: "kiosk", Accessible: true, Label: "Start"},
				{ID: "n1", FloorID: "f0", X: 10, Y: 1, Kind: "poi", Accessible: true, Label: "Desk"},
			},
			Edges: []wayfinder.NavEdge{{ID: "e1", FromNodeID: "n0", ToNodeID: "n1", DistanceM: 9, Accessible: true, Bidirectional: true}},
			POIs:  []wayfinder.POI{{ID: "poi-1", NodeID: "n1", FloorID: "f0", Name: "Desk", Category: "info", I18nNames: map[string]string{"ja": "受付", "pt-BR": "Recepção"}}},
		},
	}
	if err := repo.SaveWayfinderBuilding(ctx, b); err != nil {
		t.Fatalf("SaveWayfinderBuilding: %v", err)
	}

	pwaJA := doJSON(t, h, http.MethodGet, "/wayfinder/pwa/b-multi?locale=ja", "", nil)
	if pwaJA.Code != http.StatusOK || !strings.Contains(pwaJA.Body.String(), `<html lang="ja" dir="ltr">`) || !strings.Contains(pwaJA.Body.String(), `<option value="pt-BR">`) {
		t.Fatalf("unexpected PWA ja response: %d %s", pwaJA.Code, pwaJA.Body.String())
	}
}
