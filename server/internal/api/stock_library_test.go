package api_test

import (
	"strings"
	"testing"
)

func TestStockLibraryPermissions(t *testing.T) {
	t.Setenv("PEXELS_API_KEY", "")
	t.Setenv("PIXABAY_API_KEY", "")
	h, _, _ := newTestServer(t)
	admin := setupAdminToken(t, h)
	user := map[string]string{"email": "stock-viewer@example.test", "name": "Viewer", "password": "password123", "role": "viewer"}
	if res := doJSON(t, h, "POST", "/api/v1/users", admin, user); res.Code != 201 {
		t.Fatal(res.Code)
	}
	viewer := loginUserToken(t, h, user["email"], user["password"])
	const root = "/api/v1/media/stock/"
	for path, method := range map[string]string{"providers": "GET", "search": "POST", "file": "POST"} {
		for token, status := range map[string]int{"": 401, viewer: 403} {
			if rec := doJSON(t, h, method, root+path, token, nil); rec.Code != status {
				t.Errorf("%s expected %d got %d", path, status, rec.Code)
			}
		}
	}
	if r := doJSON(t, h, "GET", root+"providers", admin, nil); r.Code != 200 || strings.TrimSpace(r.Body.String()) != "[]" {
		t.Fatalf("disabled: %d %s", r.Code, r.Body.String())
	}
}
