package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerBrandAndFaviconHeaders(t *testing.T) {
	h := Handler()

	cases := []struct {
		path         string
		wantType     string
		wantCache    string
		mustContain  []string
		mustNotMatch []string
	}{
		{
			path:        "/",
			wantType:    "text/html",
			wantCache:   "no-cache, must-revalidate",
			mustContain: []string{`rel="shortcut icon"`, `rel="mask-icon"`, `?v=ws4`},
		},
		{
			path:      "/favicon.ico",
			wantType:  "image/x-icon",
			wantCache: "no-cache, must-revalidate",
		},
		{
			path:      "/favicon-dark-32x32.png",
			wantType:  "image/png",
			wantCache: "no-cache, must-revalidate",
		},
		{
			path:        "/brand/safari-pinned-tab.svg",
			wantType:    "image/svg+xml",
			wantCache:   "no-cache, must-revalidate",
			mustContain: []string{`fill="#000000"`},
		},
		{
			path:         "/brand/whysignage-icon-dark.svg",
			wantType:     "image/svg+xml",
			wantCache:    "no-cache, must-revalidate",
			mustContain:  []string{`#FFFFFF`, `#FF0000`},
			mustNotMatch: []string{`#2563EB`, `#041F57`},
		},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200 OK, got %d", tc.path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, tc.wantType) {
			t.Fatalf("%s: expected Content-Type containing %q, got %q", tc.path, tc.wantType, ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != tc.wantCache {
			t.Fatalf("%s: expected Cache-Control %q, got %q", tc.path, tc.wantCache, cc)
		}
		body := rec.Body.String()
		for _, sub := range tc.mustContain {
			if !strings.Contains(body, sub) {
				t.Fatalf("%s: expected body to contain %q", tc.path, sub)
			}
		}
		for _, bad := range tc.mustNotMatch {
			if strings.Contains(body, bad) {
				t.Fatalf("%s: expected body NOT to contain %q", tc.path, bad)
			}
		}
	}
}
