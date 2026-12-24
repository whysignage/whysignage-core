package api_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/version"
)

func corsHeaderContains(rawHeader, want string) bool {
	for _, token := range strings.Split(rawHeader, ",") {
		if strings.EqualFold(strings.TrimSpace(token), want) {
			return true
		}
	}
	return false
}

func pairApprovedWebPlayerForCORSTest(t *testing.T, h http.Handler, serverID, adminToken string) (string, ed25519.PrivateKey) {
	t.Helper()
	winRec := doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", adminToken, map[string]int{"open_minutes": 15})
	if winRec.Code != http.StatusOK {
		t.Fatalf("open pairing window failed: %d %s", winRec.Code, winRec.Body.String())
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	_, xPub, err := wscrypto.GenerateX25519KeyPair()
	if err != nil {
		t.Fatalf("GenerateX25519KeyPair: %v", err)
	}
	pubB64 := wscrypto.EncodeBase64(pub)
	code := "482910"
	pairRec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", map[string]any{
		"server_id":          serverID,
		"device_pub_ed25519": pubB64,
		"device_pub_x25519":  wscrypto.EncodeBase64(xPub.Bytes()),
		"code_commitment":    wscrypto.ComputeCodeCommitment(code, pubB64),
		"hostname":           "web-player-cors-test",
		"os_type":            "web",
		"app_version":        "2.52.0",
	})
	if pairRec.Code != http.StatusAccepted && pairRec.Code != http.StatusCreated {
		t.Fatalf("pair request failed: %d %s", pairRec.Code, pairRec.Body.String())
	}
	var pr struct {
		DeviceID string `json:"device_id"`
	}
	if err := json.Unmarshal(pairRec.Body.Bytes(), &pr); err != nil || pr.DeviceID == "" {
		t.Fatalf("decode pair response failed: %v body=%s", err, pairRec.Body.String())
	}
	approveRec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pr.DeviceID+"/approve", adminToken, map[string]any{
		"confirmation_code": code,
		"name":              "Web Player CORS",
	})
	if approveRec.Code != http.StatusOK {
		t.Fatalf("approve device failed: %d %s", approveRec.Code, approveRec.Body.String())
	}
	return pr.DeviceID, priv
}

func newSignedWebPlayerRequest(method, path, deviceID string, priv ed25519.PrivateKey) *http.Request {
	req := httptest.NewRequest(method, path, nil)
	ts := time.Now().Unix()
	sig := wscrypto.SignDeviceRequest(priv, method, path, ts, nil)
	req.Header.Set("X-Device-ID", deviceID)
	req.Header.Set("X-Device-Timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("X-Device-Signature", sig)
	return req
}

func TestWebPlayerCORSPreflightAndResponseVersionHeaders(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	h, _, ws := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairApprovedWebPlayerForCORSTest(t, h, ws.ServerID, adminToken)

	// 1. Browser CORS preflight allowing X-Device-Min-Core-Version and exposing X-WhySignage-Core-Version
	preReq := httptest.NewRequest(http.MethodOptions, "/api/v1/device/manifest", nil)
	preReq.Header.Set("Origin", "https://player.example.com")
	preReq.Header.Set("Access-Control-Request-Method", http.MethodGet)
	preReq.Header.Set("Access-Control-Request-Headers", "X-Device-ID, X-Device-Timestamp, X-Device-Signature, X-Device-Min-Core-Version")
	preRec := httptest.NewRecorder()
	h.ServeHTTP(preRec, preReq)

	if preRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for preflight OPTIONS, got %d", preRec.Code)
	}
	if got := preRec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("expected wildcard Access-Control-Allow-Origin when allowlist unset, got %q", got)
	}
	allowHdr := preRec.Header().Get("Access-Control-Allow-Headers")
	for _, want := range []string{
		"Authorization",
		"Content-Type",
		"X-Device-ID",
		"X-Device-Timestamp",
		"X-Device-Signature",
		"X-Device-Min-Core-Version",
	} {
		if !corsHeaderContains(allowHdr, want) {
			t.Fatalf("expected Access-Control-Allow-Headers to contain %q, got %q", want, allowHdr)
		}
	}
	exposeHdr := preRec.Header().Get("Access-Control-Expose-Headers")
	for _, want := range []string{"Mcp-Session-Id", "MCP-Protocol-Version", "X-WhySignage-Core-Version"} {
		if !corsHeaderContains(exposeHdr, want) {
			t.Fatalf("expected Access-Control-Expose-Headers to contain %q, got %q", want, exposeHdr)
		}
	}

	// 2. Unauthenticated device request preserves auth (401) while still exposing X-WhySignage-Core-Version
	unauthReq := httptest.NewRequest(http.MethodGet, "/api/v1/device/manifest", nil)
	unauthReq.Header.Set("Origin", "https://player.example.com")
	unauthReq.Header.Set("X-Device-Min-Core-Version", "2.52.0")
	unauthRec := httptest.NewRecorder()
	h.ServeHTTP(unauthRec, unauthReq)

	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unsigned device request, got %d", unauthRec.Code)
	}
	if got := unauthRec.Header().Get("X-WhySignage-Core-Version"); got != version.Normalized() {
		t.Fatalf("expected X-WhySignage-Core-Version=%q on 401 device response, got %q", version.Normalized(), got)
	}
	if !corsHeaderContains(unauthRec.Header().Get("Access-Control-Expose-Headers"), "X-WhySignage-Core-Version") {
		t.Fatalf("expected X-WhySignage-Core-Version in Access-Control-Expose-Headers on 401 response, got %q", unauthRec.Header().Get("Access-Control-Expose-Headers"))
	}

	// 3. Authenticated device response exposes X-WhySignage-Core-Version to browser
	devReq := newSignedWebPlayerRequest(http.MethodGet, "/api/v1/device/manifest", devID, devPriv)
	devReq.Header.Set("Origin", "https://player.example.com")
	devReq.Header.Set("X-Device-Min-Core-Version", "2.52.0")
	devRec := httptest.NewRecorder()
	h.ServeHTTP(devRec, devReq)

	if devRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for signed device manifest request, got %d: %s", devRec.Code, devRec.Body.String())
	}
	if got := devRec.Header().Get("X-WhySignage-Core-Version"); got != version.Normalized() {
		t.Fatalf("expected X-WhySignage-Core-Version=%q, got %q", version.Normalized(), got)
	}
	if !corsHeaderContains(devRec.Header().Get("Access-Control-Allow-Headers"), "X-Device-Min-Core-Version") {
		t.Fatalf("expected X-Device-Min-Core-Version in Access-Control-Allow-Headers on response, got %q", devRec.Header().Get("Access-Control-Allow-Headers"))
	}
	if !corsHeaderContains(devRec.Header().Get("Access-Control-Expose-Headers"), "X-WhySignage-Core-Version") {
		t.Fatalf("expected X-WhySignage-Core-Version in Access-Control-Expose-Headers on response, got %q", devRec.Header().Get("Access-Control-Expose-Headers"))
	}
}

func TestWebPlayerCORSOriginPolicyAndAuthPreserved(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://player.acme.example, https://console.acme.example")
	h, _, ws := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	devID, devPriv := pairApprovedWebPlayerForCORSTest(t, h, ws.ServerID, adminToken)

	// Allowed origin preflight echoes exact origin and Vary: Origin
	okPreReq := httptest.NewRequest(http.MethodOptions, "/api/v1/device/manifest", nil)
	okPreReq.Header.Set("Origin", "https://player.acme.example")
	okPreReq.Header.Set("Access-Control-Request-Method", http.MethodGet)
	okPreReq.Header.Set("Access-Control-Request-Headers", "X-Device-Min-Core-Version, X-Device-ID, X-Device-Timestamp, X-Device-Signature")
	okPreRec := httptest.NewRecorder()
	h.ServeHTTP(okPreRec, okPreReq)

	if okPreRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for allowed preflight, got %d", okPreRec.Code)
	}
	if got := okPreRec.Header().Get("Access-Control-Allow-Origin"); got != "https://player.acme.example" {
		t.Fatalf("expected echoed allowed origin, got %q", got)
	}
	if got := okPreRec.Header().Get("Vary"); got != "Origin" {
		t.Fatalf("expected Vary=Origin for allowlisted origin, got %q", got)
	}
	if !corsHeaderContains(okPreRec.Header().Get("Access-Control-Allow-Headers"), "X-Device-Min-Core-Version") {
		t.Fatalf("expected X-Device-Min-Core-Version allowed on preflight, got %q", okPreRec.Header().Get("Access-Control-Allow-Headers"))
	}
	if !corsHeaderContains(okPreRec.Header().Get("Access-Control-Expose-Headers"), "X-WhySignage-Core-Version") {
		t.Fatalf("expected X-WhySignage-Core-Version exposed on preflight, got %q", okPreRec.Header().Get("Access-Control-Expose-Headers"))
	}

	// Allowed origin actual response
	okGetReq := newSignedWebPlayerRequest(http.MethodGet, "/api/v1/device/manifest", devID, devPriv)
	okGetReq.Header.Set("Origin", "https://player.acme.example")
	okGetReq.Header.Set("X-Device-Min-Core-Version", "2.52.0")
	okGetRec := httptest.NewRecorder()
	h.ServeHTTP(okGetRec, okGetReq)

	if okGetRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for signed device manifest, got %d: %s", okGetRec.Code, okGetRec.Body.String())
	}
	if got := okGetRec.Header().Get("Access-Control-Allow-Origin"); got != "https://player.acme.example" {
		t.Fatalf("expected echoed allowed origin on response, got %q", got)
	}
	if got := okGetRec.Header().Get("Vary"); got != "Origin" {
		t.Fatalf("expected Vary=Origin on response, got %q", got)
	}
	if got := okGetRec.Header().Get("X-WhySignage-Core-Version"); got != version.Normalized() {
		t.Fatalf("expected X-WhySignage-Core-Version=%q, got %q", version.Normalized(), got)
	}
	if !corsHeaderContains(okGetRec.Header().Get("Access-Control-Expose-Headers"), "X-WhySignage-Core-Version") {
		t.Fatalf("expected X-WhySignage-Core-Version in Access-Control-Expose-Headers, got %q", okGetRec.Header().Get("Access-Control-Expose-Headers"))
	}

	// Disallowed origin omits Access-Control-Allow-Origin on both preflight and response
	badPreReq := httptest.NewRequest(http.MethodOptions, "/api/v1/device/manifest", nil)
	badPreReq.Header.Set("Origin", "https://evil.example")
	badPreReq.Header.Set("Access-Control-Request-Method", http.MethodGet)
	badPreReq.Header.Set("Access-Control-Request-Headers", "X-Device-Min-Core-Version")
	badPreRec := httptest.NewRecorder()
	h.ServeHTTP(badPreRec, badPreReq)
	if got := badPreRec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected disallowed origin omitted on preflight, got %q", got)
	}

	badGetReq := newSignedWebPlayerRequest(http.MethodGet, "/api/v1/device/manifest", devID, devPriv)
	badGetReq.Header.Set("Origin", "https://evil.example")
	badGetReq.Header.Set("X-Device-Min-Core-Version", "2.52.0")
	badGetRec := httptest.NewRecorder()
	h.ServeHTTP(badGetRec, badGetReq)
	if got := badGetRec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected disallowed origin omitted on response, got %q", got)
	}

	// User bearer auth remains enforced on protected API routes
	userReq := httptest.NewRequest(http.MethodGet, "/api/v1/devices", nil)
	userReq.Header.Set("Origin", "https://player.acme.example")
	userRec := httptest.NewRecorder()
	h.ServeHTTP(userRec, userReq)
	if userRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated user endpoint, got %d", userRec.Code)
	}
}
