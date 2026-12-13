package api_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func browserReadCookie(t *testing.T, h http.Handler, token string) *http.Cookie {
	t.Helper()
	res := doJSON(t, h, http.MethodPost, "/api/v1/auth/browser-read", token, nil)
	cookies := res.Result().Cookies()
	if res.Code != http.StatusNoContent || len(cookies) != 1 {
		t.Fatalf("issue browser session: %d %s", res.Code, res.Body.String())
	}
	c := cookies[0]
	if c.Value == token || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode ||
		c.Path != "/api/v1/" || c.MaxAge <= 0 || c.MaxAge > int((5*time.Minute).Seconds()) {
		t.Fatal("expected scoped short-lived HttpOnly browser cookie")
	}
	return c
}

func dialBrowserDashboard(t *testing.T, h http.Handler, origin, token string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	cookie := browserReadCookie(t, h, token)
	path := "ws" + strings.TrimPrefix(origin, "http") + "/api/v1/ws/dashboard"
	return websocket.DefaultDialer.Dial(path, http.Header{
		"Cookie": {cookie.String()}, "Origin": {origin},
	})
}

func TestBrowserSessionPDFMediaAndLogout(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)
	cookie := browserReadCookie(t, h, token)
	var body bytes.Buffer
	part := multipart.NewWriter(&body)
	file, _ := part.CreateFormFile("file", "qa-fixture.pdf")
	payload := []byte("%PDF-1.4\n% WhySignage synthetic QA fixture\n%%EOF\n")
	_, _ = file.Write(payload)
	_ = part.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media", &body)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", part.FormDataContentType())
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	var asset struct {
		ID string `json:"id"`
	}
	if res.Code >= 300 || json.Unmarshal(res.Body.Bytes(), &asset) != nil || asset.ID == "" {
		t.Fatalf("upload fixture: %d %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/"+asset.ID+"/content", nil)
	req.AddCookie(cookie)
	req.Header.Set("Range", "bytes=0-7")
	res = httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusPartialContent || !bytes.Equal(res.Body.Bytes(), payload[:8]) {
		t.Fatalf("browser PDF/byte ranges: %d %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "https://player.example/api/v1/auth/browser-read", nil)
	req.Header.Set("Origin", "https://player.example")
	req.AddCookie(cookie)
	res = httptest.NewRecorder()
	h.ServeHTTP(res, req)
	expired := res.Result().Cookies()
	if res.Code != http.StatusNoContent || len(expired) != 1 || expired[0].MaxAge != -1 || !expired[0].Secure {
		t.Fatalf("clear browser cookie: %d", res.Code)
	}
}
