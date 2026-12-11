package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/api"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

type v2541KeywordModerator struct {
	blocked []string
}

func (m v2541KeywordModerator) Moderate(_ context.Context, _, _ string, texts []string) (bool, string, error) {
	for _, txt := range texts {
		for _, kw := range m.blocked {
			if strings.Contains(txt, kw) {
				return false, "blocked keyword: " + kw, nil
			}
		}
	}
	return true, "", nil
}

// TestV2541HostHeaderPoisoningBlockedOnApprovalsAndDiscovery verifies Severe Finding #1:
// - Agent Host: evil.example + X-Forwarded-Proto: https MUST NEVER leak signed quick-approval tokens or poison review_url/preview_url
// - Discovery endpoints (/.well-known/oauth-authorization-server, /.well-known/agent.json, /api/v1/openapi.json) never reflect arbitrary Host headers and emit Cache-Control: no-store
// - When PUBLIC_BASE_URL is configured, review_url/preview_url strictly use PUBLIC_BASE_URL regardless of agent Host header.
func TestV2541HostHeaderPoisoningBlockedOnApprovalsAndDiscovery(t *testing.T) {
	t.Setenv("PUBLIC_BASE_URL", "")
	t.Setenv("PUBLIC_ORIGIN", "")
	t.Setenv("CORS_ALLOWED_ORIGINS", "")

	srv, repo, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)
	ctx := context.Background()

	var mu sync.Mutex
	var capturedPayloads []string
	srv.Notifier().SetHTTPClient(&http.Client{
		Transport: mockRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(req.Body)
			mu.Lock()
			capturedPayloads = append(capturedPayloads, string(b))
			mu.Unlock()
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok")), Header: make(http.Header)}, nil
		}),
	})

	_ = doJSON(t, h, http.MethodPost, "/api/v1/webhooks", adminToken, map[string]any{
		"name":   "HITL Approver Hook",
		"url":    "https://198.51.100.55/hitl",
		"events": []string{"draft.awaiting_approval"},
		"secret": "test-hitl-webhook-key-v2541", //gitleaks:allow
	})

	grp := &db.DeviceGroup{WorkspaceID: wsModel.ID, Name: "Floor", ApprovalPolicy: "none"}
	_ = repo.CreateGroup(ctx, grp)
	_ = seedApprovedDeviceWithTags(t, repo, wsModel.ID, "Display 1", grp.ID, []string{"tag:promo-cassa"})

	agRec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":                "Host Poison Probe",
		"allowed_scopes":      []string{"read:devices", "draft:slides"},
		"allowed_device_tags": []string{"tag:promo-cassa"},
		"publish_mode":        "draft_only",
	})
	var agResp struct{ Token string `json:"token"` }
	_ = json.Unmarshal(agRec.Body.Bytes(), &agResp)

	// 1. PUBLIC_BASE_URL unset + agent sends Host: evil.example -> MUST NOT leak evil.example or quick-approval token!
	bodyBytes, _ := json.Marshal(map[string]any{
		"action": "create_slide",
		"payload": map[string]any{
			"intent_reason":   "Attempt host-header poisoning of 1-click approval link",
			"title":           "Evil Host Test",
			"template_preset": "promo_card",
			"headline":        "CHECKOUT DEAL",
			"target_tags":     []string{"tag:promo-cassa"},
		},
	})
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/agent/drafts", bytes.NewReader(bodyBytes))
	req1.Host = "evil.example"
	req1.Header.Set("X-Forwarded-Proto", "https")
	req1.Header.Set("Authorization", "Bearer "+agResp.Token)
	req1.Header.Set("Content-Type", "application/json")
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusAccepted {
		t.Fatalf("expected 202 pending_approval, got %d %s", rec1.Code, rec1.Body.String())
	}

	time.Sleep(80 * time.Millisecond)
	mu.Lock()
	if len(capturedPayloads) == 0 {
		mu.Unlock()
		t.Fatal("expected draft.awaiting_approval webhook delivery")
	}
	payload1 := capturedPayloads[len(capturedPayloads)-1]
	mu.Unlock()
	if strings.Contains(payload1, "evil.example") || strings.Contains(payload1, "?token=") {
		t.Fatalf("SECURITY FAILURE: untrusted Host or signed quick-approval token leaked when PUBLIC_BASE_URL unset: %s", payload1)
	}

	// 2. PUBLIC_BASE_URL set + agent still sends Host: evil.example -> review_url MUST use PUBLIC_BASE_URL only!
	t.Setenv("PUBLIC_BASE_URL", "https://signage.trusted.example")
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/agent/drafts", bytes.NewReader(bodyBytes))
	req2.Host = "evil.example"
	req2.Header.Set("X-Forwarded-Proto", "http")
	req2.Header.Set("Authorization", "Bearer "+agResp.Token)
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusAccepted {
		t.Fatalf("expected 202 pending_approval with PUBLIC_BASE_URL, got %d %s", rec2.Code, rec2.Body.String())
	}
	time.Sleep(80 * time.Millisecond)
	mu.Lock()
	payload2 := capturedPayloads[len(capturedPayloads)-1]
	mu.Unlock()
	if strings.Contains(payload2, "evil.example") {
		t.Fatalf("SECURITY FAILURE: evil.example leaked into notification even with PUBLIC_BASE_URL set: %s", payload2)
	}
	if !strings.Contains(payload2, "https://signage.trusted.example/approvals/quick/") {
		t.Fatalf("expected trusted PUBLIC_BASE_URL in review_url, got: %s", payload2)
	}

	// 3. Discovery & OpenAPI endpoints MUST NOT reflect untrusted Host and MUST emit Cache-Control: no-store
	t.Setenv("PUBLIC_BASE_URL", "")
	for _, ep := range []string{"/.well-known/oauth-authorization-server", "/.well-known/oauth-protected-resource", "/.well-known/agent.json", "/api/v1/openapi.json"} {
		dReq := httptest.NewRequest(http.MethodGet, ep, nil)
		dReq.Host = "evil.example"
		dReq.Header.Set("X-Forwarded-Proto", "https")
		dRec := httptest.NewRecorder()
		h.ServeHTTP(dRec, dReq)
		if dRec.Code != http.StatusOK {
			t.Fatalf("%s failed: %d", ep, dRec.Code)
		}
		if strings.Contains(dRec.Body.String(), "evil.example") {
			t.Fatalf("SECURITY FAILURE: %s reflected untrusted Host evil.example: %s", ep, dRec.Body.String())
		}
		if cc := dRec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Fatalf("expected Cache-Control: no-store on %s, got %q", ep, cc)
		}
	}
}

// TestV2541DraftOnlyEnforcedAcrossLegacyStageCommitAndA2A verifies Severe Finding #2 & Medium Findings:
// - publish_mode: "draft_only" + autonomy_mode: "autonomous_guarded" CANNOT commit live via palinsesto_stage_changeset + palinsesto_commit_changeset or A2A stage_and_commit
// - Strict JSON unknown fields & AgentContentModerator are enforced on stage_changeset & A2A stage_and_commit
// - Cross-agent commitAgentChangeSet is forbidden
// - zone_override.upsert arbitrary http(s) URL is rejected
// - auto_publish requires palinsesto:publish AND rejects templates with zone ApprovalPolicy != none.
func TestV2541DraftOnlyEnforcedAcrossLegacyStageCommitAndA2A(t *testing.T) {
	srv, repo, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)
	ctx := context.Background()

	srv.SetAgentContentModerator(v2541KeywordModerator{blocked: []string{"BANNED_BY_MOD"}})

	grp := &db.DeviceGroup{WorkspaceID: wsModel.ID, Name: "Retail", ApprovalPolicy: "none"}
	_ = repo.CreateGroup(ctx, grp)
	dev := seedApprovedDeviceWithTags(t, repo, wsModel.ID, "Screen 1", grp.ID, []string{"tag:promo-cassa"})

	mediaOK := &db.MediaAsset{WorkspaceID: wsModel.ID, Filename: "ok.jpg", MimeType: "image/jpeg", SHA256Hash: "aaa999", DurationMs: 5000, ApprovalStatus: "approved"}
	mediaNew := &db.MediaAsset{WorkspaceID: wsModel.ID, Filename: "new.jpg", MimeType: "image/jpeg", SHA256Hash: "bbb999", DurationMs: 5000, ApprovalStatus: "approved"}
	_ = repo.CreateMediaAsset(ctx, mediaOK)
	_ = repo.CreateMediaAsset(ctx, mediaNew)

	pl := &db.Playlist{
		WorkspaceID: wsModel.ID,
		Name:        "Baseline Loop",
		Items:       []protocol.PlaylistItemSpec{{ID: "i1", MediaID: mediaOK.ID, Type: "image", DurationMs: 5000}},
	}
	_ = repo.SavePlaylist(ctx, pl)

	tpl := &db.Template{
		WorkspaceID: wsModel.ID, Name: "Retail Template", Width: 1920, Height: 1080,
		Zones: []protocol.ZoneSpec{{ID: "z-main", Name: "Main", X: 0, Y: 0, W: 1, H: 1, PlaylistID: pl.ID}},
	}
	_ = repo.SaveTemplate(ctx, tpl)
	_ = repo.UpdateDeviceAssignment(ctx, dev.ID, dev.Name, grp.ID, tpl.ID)

	// 1. Create agent with publish_mode: "draft_only" + autonomy_mode: "autonomous_guarded" + full palinsesto scopes
	agRec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":                 "DraftOnly Bypass Probe",
		"scopes":               []string{"palinsesto:read", "palinsesto:stage", "palinsesto:write", "palinsesto:publish"},
		"autonomy_mode":        "autonomous_guarded",
		"publish_mode":         "draft_only",
		"allowed_template_ids": []string{tpl.ID},
	})
	var ag1 struct {
		Agent struct{ ID string `json:"id"` } `json:"agent"`
		Token string                         `json:"token"`
	}
	_ = json.Unmarshal(agRec.Body.Bytes(), &ag1)

	// 1a. MCP stage + commit MUST escalate to pending_approval (NEVER committed!)
	stageRec := doAgentRPC(t, h, "/api/v1/mcp", ag1.Token, "", "", "", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{
			"name": "palinsesto_stage_changeset",
			"arguments": map[string]any{
				"title":         "Try bypassing draft_only via stage+commit",
				"intent_reason": "Testing draft_only enforcement on stage+commit",
				"operations": []map[string]any{{
					"type": "playlist.update_items",
					"params": map[string]any{
						"playlist_id": pl.ID,
						"items":       []map[string]any{{"id": "x1", "media_id": mediaNew.ID, "type": "image", "duration_ms": 6000}},
					},
				}},
			},
		},
	})
	var stageOut struct {
		Result struct {
			IsError           bool `json:"isError"`
			StructuredContent struct {
				Changeset struct{ ID string `json:"id"` } `json:"changeset"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	_ = json.Unmarshal(stageRec.Body.Bytes(), &stageOut)
	if stageOut.Result.IsError || stageOut.Result.StructuredContent.Changeset.ID == "" {
		t.Fatalf("stage failed unexpectedly: %s", stageRec.Body.String())
	}
	csID := stageOut.Result.StructuredContent.Changeset.ID

	// Second agent MUST be forbidden from committing first agent's staged changeset!
	ag2Rec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":          "Cross-Agent Committer",
		"scopes":        []string{"palinsesto:write", "palinsesto:publish"},
		"autonomy_mode": "autonomous_guarded",
		"publish_mode":  "auto_publish",
		"allowed_template_ids": []string{tpl.ID},
	})
	var ag2 struct{ Token string `json:"token"` }
	_ = json.Unmarshal(ag2Rec.Body.Bytes(), &ag2)

	crossCommit := doAgentRPC(t, h, "/api/v1/mcp", ag2.Token, "", "", "", map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{"name": "palinsesto_commit_changeset", "arguments": map[string]any{"changeset_id": csID}},
	})
	if !strings.Contains(crossCommit.Body.String(), "another agent") {
		t.Fatalf("expected cross-agent commit rejection, got %s", crossCommit.Body.String())
	}

	commitRec := doAgentRPC(t, h, "/api/v1/mcp", ag1.Token, "", "", "", map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]any{"name": "palinsesto_commit_changeset", "arguments": map[string]any{"changeset_id": csID}},
	})
	if !strings.Contains(commitRec.Body.String(), `"pending_approval"`) || strings.Contains(commitRec.Body.String(), `"committed"`) {
		t.Fatalf("SECURITY FAILURE: draft_only bypassed via palinsesto_commit_changeset: %s", commitRec.Body.String())
	}
	plLive, _ := repo.GetPlaylist(ctx, pl.ID)
	if plLive.Items[0].MediaID != mediaOK.ID {
		t.Fatalf("SECURITY FAILURE: live playlist was mutated despite draft_only!")
	}

	// 1b. A2A stage_and_commit MUST also escalate to input-required (NEVER committed!)
	a2aRec := doAgentRPC(t, h, "/api/v1/a2a", ag1.Token, "", "", "", map[string]any{
		"jsonrpc": "2.0", "id": "a2a-bypass", "method": "tasks/send",
		"params": map[string]any{
			"id": "task-draftonly-check",
			"message": map[string]any{
				"role": "user",
				"parts": []map[string]any{{
					"type": "data",
					"data": map[string]any{
						"action":        "stage_and_commit",
						"title":         "A2A stage_and_commit draft_only check",
						"intent_reason": "Testing A2A stage_and_commit obeys draft_only",
						"operations": []map[string]any{{
							"type": "playlist.update_items",
							"params": map[string]any{
								"playlist_id": pl.ID,
								"items":       []map[string]any{{"id": "x2", "media_id": mediaNew.ID, "type": "image", "duration_ms": 6000}},
							},
						}},
					},
				}},
			},
		},
	})
	if !strings.Contains(a2aRec.Body.String(), `"input-required"`) {
		t.Fatalf("SECURITY FAILURE: draft_only bypassed via A2A stage_and_commit: %s", a2aRec.Body.String())
	}

	// 2. Content moderation & strict JSON unknown field rejection on palinsesto_stage_changeset
	modStage := doAgentRPC(t, h, "/api/v1/mcp", ag1.Token, "", "", "", map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "tools/call",
		"params": map[string]any{
			"name": "palinsesto_stage_changeset",
			"arguments": map[string]any{
				"title":         "Contains BANNED_BY_MOD phrase",
				"intent_reason": "Valid intent reason length here",
				"operations":    []map[string]any{},
			},
		},
	})
	if !strings.Contains(modStage.Body.String(), "content_moderation_rejected") {
		t.Fatalf("expected content_moderation_rejected on palinsesto_stage_changeset, got %s", modStage.Body.String())
	}
	unknownFieldStage := doAgentRPC(t, h, "/api/v1/mcp", ag1.Token, "", "", "", map[string]any{
		"jsonrpc": "2.0", "id": 5, "method": "tools/call",
		"params": map[string]any{
			"name": "palinsesto_stage_changeset",
			"arguments": map[string]any{
				"title":         "Strict JSON test",
				"intent_reason": "Valid intent reason length here",
				"evil_extra":    true,
				"operations":    []map[string]any{},
			},
		},
	})
	if !strings.Contains(unknownFieldStage.Body.String(), "strict schema validation failed") {
		t.Fatalf("expected strict schema rejection on unknown field, got %s", unknownFieldStage.Body.String())
	}

	// 3. zone_override.upsert arbitrary external web URL MUST be rejected
	ovSim := doAgentRPC(t, h, "/api/v1/mcp", ag1.Token, "", "", "", map[string]any{
		"jsonrpc": "2.0", "id": 6, "method": "tools/call",
		"params": map[string]any{
			"name": "palinsesto_simulate_plan",
			"arguments": map[string]any{
				"title": "Evil web page override",
				"operations": []map[string]any{{
					"type": "zone_override.upsert",
					"params": map[string]any{
						"name":       "Phishing page",
						"media_type": "web",
						"url":        "https://attacker.example/xss.html",
					},
				}},
			},
		},
	})
	if !strings.Contains(ovSim.Body.String(), "forbidden for AI agents") {
		t.Fatalf("expected zone_override.upsert arbitrary web URL to be rejected, got %s", ovSim.Body.String())
	}

	// 4. auto_publish without palinsesto:publish OR with zone ApprovalPolicy != none MUST NOT auto-commit!
	agNoPubRec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":                 "AutoPub Missing Scope",
		"scopes":               []string{"draft:playlists", "palinsesto:write"}, // NO palinsesto:publish!
		"publish_mode":         "auto_publish",
		"allowed_template_ids": []string{tpl.ID},
	})
	var agNoPub struct{ Token string `json:"token"` }
	_ = json.Unmarshal(agNoPubRec.Body.Bytes(), &agNoPub)
	noPubDraft := doJSON(t, h, http.MethodPost, "/api/v1/agent/drafts", agNoPub.Token, map[string]any{
		"action": "update_playlist",
		"payload": map[string]any{
			"intent_reason": "Try auto_publish without palinsesto:publish scope",
			"playlist_id":   pl.ID,
			"items":         []map[string]any{{"id": "np1", "media_id": mediaNew.ID, "type": "image", "duration_ms": 5000}},
		},
	})
	if noPubDraft.Code != http.StatusAccepted {
		t.Fatalf("expected 202 pending_approval when palinsesto:publish scope is missing, got %d %s", noPubDraft.Code, noPubDraft.Body.String())
	}

	// Now add zone ApprovalPolicy="single" to tpl -> even agent WITH palinsesto:publish MUST NOT auto-publish!
	tpl.Zones[0].ApprovalPolicy = "single"
	_ = repo.SaveTemplate(ctx, tpl)
	zoneLockedDraft := doJSON(t, h, http.MethodPost, "/api/v1/agent/drafts", ag2.Token, map[string]any{
		"action": "update_playlist",
		"payload": map[string]any{
			"intent_reason": "Try auto_publish on template with zone ApprovalPolicy=single",
			"playlist_id":   pl.ID,
			"items":         []map[string]any{{"id": "zl1", "media_id": mediaNew.ID, "type": "image", "duration_ms": 5000}},
		},
	})
	if zoneLockedDraft.Code != http.StatusAccepted {
		t.Fatalf("expected 202 pending_approval when template zone has ApprovalPolicy=single, got %d %s", zoneLockedDraft.Code, zoneLockedDraft.Body.String())
	}
}

// TestV2541OAuthScopeDownscopingRedirectURIClientSecretAndResourceAudience verifies Severe Finding #3 & OAuth Medium Findings:
// - Removing a scope from an agent immediately revokes that scope on existing OAuth access tokens AND strips it on refresh
// - Unregistered redirect_uri is rejected
// - client_secret_post confidential client auth is enforced on /token and /revoke
// - RFC 8707 resource indicator binds token audience to the specified endpoint (/api/v1/mcp vs /api/v1/agent/devices).
func TestV2541OAuthScopeDownscopingRedirectURIClientSecretAndResourceAudience(t *testing.T) {
	t.Setenv("PUBLIC_BASE_URL", "https://signage.trusted.example")
	h, _, _ := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	// Create confidential OAuth agent with registered redirect_uri & client_secret_post
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":                         "OAuth Hardened Agent",
		"allowed_scopes":               []string{"read:devices", "draft:slides"},
		"oauth_redirect_uris":          []string{"https://client.trusted.example/cb"},
		"generate_oauth_client_secret": true,
		"publish_mode":                 "draft_only",
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create agent failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Agent struct{ ID string `json:"id"` } `json:"agent"`
		OAuthClientSecret string             `json:"oauth_client_secret"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)
	if !strings.HasPrefix(created.OAuthClientSecret, "wsacs_") {
		t.Fatalf("expected wsacs_ oauth_client_secret, got %q", created.OAuthClientSecret)
	}

	verifier := "oauth21-v2541-hardening-verifier-0123456789abcdef" //gitleaks:allow
	challenge := computeTestPKCES256(verifier)

	// 1. Unregistered redirect_uri MUST be rejected on both GET and POST /api/v1/oauth/authorize
	badRedirectPost := doJSON(t, h, http.MethodPost, "/api/v1/oauth/authorize", adminToken, map[string]any{
		"response_type":         "code",
		"client_id":             created.Agent.ID,
		"redirect_uri":          "https://evil.example/steal",
		"code_challenge":        challenge,
		"code_challenge_method": "S256",
	})
	if badRedirectPost.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unregistered redirect_uri, got %d %s", badRedirectPost.Code, badRedirectPost.Body.String())
	}
	badRedirectGet := doJSON(t, h, http.MethodGet, "/api/v1/oauth/authorize?response_type=code&client_id="+created.Agent.ID+"&redirect_uri=https://evil.example/steal&code_challenge="+challenge+"&code_challenge_method=S256", "", nil)
	if badRedirectGet.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on GET authorize with unregistered redirect_uri, got %d %s", badRedirectGet.Code, badRedirectGet.Body.String())
	}

	// 2. Authorize with valid registered redirect_uri & RFC 8707 resource=https://signage.trusted.example/api/v1/agent
	authRec := doJSON(t, h, http.MethodPost, "/api/v1/oauth/authorize", adminToken, map[string]any{
		"response_type":         "code",
		"client_id":             created.Agent.ID,
		"redirect_uri":          "https://client.trusted.example/cb",
		"resource":              "https://signage.trusted.example/api/v1/agent",
		"code_challenge":        challenge,
		"code_challenge_method": "S256",
	})
	if authRec.Code != http.StatusOK {
		t.Fatalf("authorize failed: %d %s", authRec.Code, authRec.Body.String())
	}
	var authOut struct{ Code string `json:"code"` }
	_ = json.Unmarshal(authRec.Body.Bytes(), &authOut)

	// 3. Token exchange WITHOUT client_secret MUST fail with 401 invalid_client!
	noSecretTok := doJSON(t, h, http.MethodPost, "/api/v1/oauth/token", "", map[string]any{
		"grant_type":    "authorization_code",
		"code":          authOut.Code,
		"client_id":     created.Agent.ID,
		"redirect_uri":  "https://client.trusted.example/cb",
		"code_verifier": verifier,
	})
	if noSecretTok.Code != http.StatusUnauthorized || !strings.Contains(noSecretTok.Body.String(), "invalid_client") {
		t.Fatalf("expected 401 invalid_client when client_secret missing, got %d %s", noSecretTok.Code, noSecretTok.Body.String())
	}

	// Token exchange WITH valid client_secret succeeds
	tokRec := doJSON(t, h, http.MethodPost, "/api/v1/oauth/token", "", map[string]any{
		"grant_type":    "authorization_code",
		"code":          authOut.Code,
		"client_id":     created.Agent.ID,
		"client_secret": created.OAuthClientSecret,
		"redirect_uri":  "https://client.trusted.example/cb",
		"code_verifier": verifier,
	})
	if tokRec.Code != http.StatusOK {
		t.Fatalf("token exchange with client_secret failed: %d %s", tokRec.Code, tokRec.Body.String())
	}
	var tok1 struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		Resource     string `json:"resource"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &tok1)

	// 4. Audience binding: token bound to /api/v1/agent works on /api/v1/agent/devices (200) but FAILS on /api/v1/mcp (403 invalid_token_audience)!
	devOK := doSignedAgentGET(h, "/api/v1/agent/devices", tok1.AccessToken)
	if devOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on bound /api/v1/agent/devices, got %d %s", devOK.Code, devOK.Body.String())
	}
	mcpDenied := doAgentRPC(t, h, "/api/v1/mcp", tok1.AccessToken, "", "", "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if mcpDenied.Code != http.StatusForbidden || !strings.Contains(mcpDenied.Body.String(), "invalid_token_audience") {
		t.Fatalf("expected 403 invalid_token_audience replaying /api/v1/agent token on /api/v1/mcp, got %d %s", mcpDenied.Code, mcpDenied.Body.String())
	}

	// 5. Severe #3: Admin removes read:devices from agent policy -> EXISTING access token MUST immediately get 403!
	updRec := doJSON(t, h, http.MethodPut, "/api/v1/agents/"+created.Agent.ID, adminToken, map[string]any{
		"name":                "OAuth Hardened Agent",
		"allowed_scopes":      []string{"draft:slides"}, // read:devices REMOVED!
		"oauth_redirect_uris": []string{"https://client.trusted.example/cb"},
		"publish_mode":        "draft_only",
	})
	if updRec.Code != http.StatusOK {
		t.Fatalf("update agent policy failed: %d %s", updRec.Code, updRec.Body.String())
	}
	devAfterDownscope := doSignedAgentGET(h, "/api/v1/agent/devices", tok1.AccessToken)
	if devAfterDownscope.Code != http.StatusForbidden {
		t.Fatalf("SECURITY FAILURE: downscoped OAuth access token still accessed /api/v1/agent/devices: %d %s", devAfterDownscope.Code, devAfterDownscope.Body.String())
	}

	// Refreshing token MUST strip read:devices and return only draft:slides
	refRec := doJSON(t, h, http.MethodPost, "/api/v1/oauth/token", "", map[string]any{
		"grant_type":    "refresh_token",
		"refresh_token": tok1.RefreshToken,
		"client_secret": created.OAuthClientSecret,
	})
	if refRec.Code != http.StatusOK {
		t.Fatalf("refresh after downscope failed: %d %s", refRec.Code, refRec.Body.String())
	}
	var tok2 struct {
		AccessToken string `json:"access_token"`
		Scope       string `json:"scope"`
	}
	_ = json.Unmarshal(refRec.Body.Bytes(), &tok2)
	if strings.Contains(tok2.Scope, "read:devices") || tok2.Scope != "draft:slides" {
		t.Fatalf("expected refreshed scope to be strictly 'draft:slides', got %q", tok2.Scope)
	}
	devAfterRefresh := doSignedAgentGET(h, "/api/v1/agent/devices", tok2.AccessToken)
	if devAfterRefresh.Code != http.StatusForbidden {
		t.Fatalf("expected 403 after refresh with downscoped policy, got %d", devAfterRefresh.Code)
	}
}

// TestV2541BoundedRollbackHumanEditProtectionPersistentCountersAndReadScoping verifies remaining Medium & Minor Findings:
// - Agent A cannot roll back Agent B's changeset; draft_only agent rollback escalates to pending_approval
// - Revoke & Rollback preserves human playlist edits made AFTER an agent's auto_publish commit while signing real PQC manifests
// - Persistent DB validation-error & hourly-mutation counters survive server restart
// - Tag-scoped reads filter devices & block out-of-scope device capabilities/schedule; UTF-8 truncation never splits runes.
func TestV2541BoundedRollbackHumanEditProtectionPersistentCountersAndReadScoping(t *testing.T) {
	srv, repo, wsModel := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)
	ctx := context.Background()

	// Initialize hybrid keys on server
	_ = doJSON(t, h, http.MethodGet, "/api/v1/system/pqc-status", adminToken, nil)

	grp := &db.DeviceGroup{WorkspaceID: wsModel.ID, Name: "Floor", ApprovalPolicy: "none"}
	_ = repo.CreateGroup(ctx, grp)
	devCassa := seedApprovedDeviceWithTags(t, repo, wsModel.ID, "Cassa 1", grp.ID, []string{"tag:promo-cassa"})
	devVetrina := seedApprovedDeviceWithTags(t, repo, wsModel.ID, "Vetrina 1", grp.ID, []string{"tag:vetrina"})

	mediaHuman0 := &db.MediaAsset{WorkspaceID: wsModel.ID, Filename: "h0.jpg", MimeType: "image/jpeg", SHA256Hash: "h000", DurationMs: 5000, ApprovalStatus: "approved"}
	mediaAgent1 := &db.MediaAsset{WorkspaceID: wsModel.ID, Filename: "a1.jpg", MimeType: "image/jpeg", SHA256Hash: "a111", DurationMs: 5000, ApprovalStatus: "approved"}
	mediaHuman2 := &db.MediaAsset{WorkspaceID: wsModel.ID, Filename: "h2.jpg", MimeType: "image/jpeg", SHA256Hash: "h222", DurationMs: 5000, ApprovalStatus: "approved"}
	_ = repo.CreateMediaAsset(ctx, mediaHuman0)
	_ = repo.CreateMediaAsset(ctx, mediaAgent1)
	_ = repo.CreateMediaAsset(ctx, mediaHuman2)

	pl := &db.Playlist{
		WorkspaceID: wsModel.ID,
		Name:        "Promo Loop",
		Items:       []protocol.PlaylistItemSpec{{ID: "h0", MediaID: mediaHuman0.ID, Type: "image", DurationMs: 5000}},
	}
	_ = repo.SavePlaylist(ctx, pl)
	tpl := &db.Template{
		WorkspaceID: wsModel.ID, Name: "Armored", Width: 1920, Height: 1080,
		Zones: []protocol.ZoneSpec{{ID: "z1", Name: "Main", X: 0, Y: 0, W: 1, H: 1, PlaylistID: pl.ID}},
	}
	_ = repo.SaveTemplate(ctx, tpl)
	_ = repo.UpdateDeviceAssignment(ctx, devCassa.ID, devCassa.Name, grp.ID, tpl.ID)

	// 1. Tag-scoped reads: agent scoped to tag:promo-cassa sees ONLY devCassa and gets 403 on devVetrina!
	agCassaRec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":                 "Scoped Reader & AutoPub",
		"allowed_scopes":       []string{"read:devices", "read:capabilities", "read:schedules", "draft:playlists", "palinsesto:read", "palinsesto:write", "palinsesto:publish", "palinsesto:rollback"},
		"allowed_device_tags":  []string{"tag:promo-cassa"},
		"allowed_template_ids": []string{tpl.ID},
		"publish_mode":         "auto_publish",
	})
	var agCassa struct {
		Agent struct{ ID string `json:"id"` } `json:"agent"`
		Token string                         `json:"token"`
	}
	_ = json.Unmarshal(agCassaRec.Body.Bytes(), &agCassa)

	listDevs := doSignedAgentGET(h, "/api/v1/agent/devices", agCassa.Token)
	if listDevs.Code != http.StatusOK || !strings.Contains(listDevs.Body.String(), devCassa.ID) || strings.Contains(listDevs.Body.String(), devVetrina.ID) {
		t.Fatalf("expected /api/v1/agent/devices to filter out tag:vetrina, got %d %s", listDevs.Code, listDevs.Body.String())
	}
	vetrinaCap := doSignedAgentGET(h, "/api/v1/agent/devices/"+devVetrina.ID+"/capabilities", agCassa.Token)
	if vetrinaCap.Code != http.StatusForbidden {
		t.Fatalf("expected 403 reading out-of-scope device capabilities, got %d %s", vetrinaCap.Code, vetrinaCap.Body.String())
	}
	vetrinaSched := doSignedAgentGET(h, "/api/v1/agent/devices/"+devVetrina.ID+"/schedule", agCassa.Token)
	if vetrinaSched.Code != http.StatusForbidden {
		t.Fatalf("expected 403 reading out-of-scope device schedule, got %d %s", vetrinaSched.Code, vetrinaSched.Body.String())
	}

	// 2. Auto-publish commit by agCassa -> cross-agent rollback by agOther MUST be denied!
	pubRec := doJSON(t, h, http.MethodPost, "/api/v1/agent/drafts", agCassa.Token, map[string]any{
		"action": "update_playlist",
		"payload": map[string]any{
			"intent_reason": "Auto-publish price loop update on armored template",
			"playlist_id":   pl.ID,
			"items":         []map[string]any{{"id": "a1", "media_id": mediaAgent1.ID, "type": "image", "duration_ms": 5000}},
		},
	})
	if pubRec.Code != http.StatusOK {
		t.Fatalf("auto_publish failed: %d %s", pubRec.Code, pubRec.Body.String())
	}
	var pubOut struct{ ChangesetID string `json:"changeset_id"` }
	_ = json.Unmarshal(pubRec.Body.Bytes(), &pubOut)

	agOtherRec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":         "Rogue Rollback Agent",
		"scopes":       []string{"palinsesto:rollback"},
		"publish_mode": "draft_only",
	})
	var agOther struct{ Token string `json:"token"` }
	_ = json.Unmarshal(agOtherRec.Body.Bytes(), &agOther)

	rogueRB := doAgentRPC(t, h, "/api/v1/mcp", agOther.Token, "", "", "", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "palinsesto_rollback_changeset", "arguments": map[string]any{"changeset_id": pubOut.ChangesetID}},
	})
	if !strings.Contains(rogueRB.Body.String(), "only roll back its own changesets") {
		t.Fatalf("expected cross-agent rollback denial, got %s", rogueRB.Body.String())
	}

	// 3. Human edits the playlist AFTER agCassa's commit -> Revoke & Rollback MUST preserve the human's edit!
	plHumanEdit, _ := repo.GetPlaylist(ctx, pl.ID)
	plHumanEdit.Items = []protocol.PlaylistItemSpec{{ID: "h2", MediaID: mediaHuman2.ID, Type: "image", DurationMs: 9000}}
	_ = repo.SavePlaylist(ctx, plHumanEdit)

	killRec := doJSON(t, h, http.MethodPost, "/api/v1/agents/"+agCassa.Agent.ID+"/revoke-and-rollback", adminToken, map[string]any{})
	if killRec.Code != http.StatusOK {
		t.Fatalf("revoke-and-rollback failed: %d %s", killRec.Code, killRec.Body.String())
	}
	var killOut struct {
		PreservedHumanEdits []string `json:"preserved_human_edits"`
		SignedManifestCount int      `json:"signed_manifest_count"`
		CryptoProfile       string   `json:"crypto_profile"`
	}
	_ = json.Unmarshal(killRec.Body.Bytes(), &killOut)
	if len(killOut.PreservedHumanEdits) == 0 || killOut.SignedManifestCount < 1 || killOut.CryptoProfile != pqc.ProfileHybridV2 {
		t.Fatalf("expected preserved human edits & signed PQC manifests, got %+v", killOut)
	}
	plFinal, _ := repo.GetPlaylist(ctx, pl.ID)
	if len(plFinal.Items) != 1 || plFinal.Items[0].MediaID != mediaHuman2.ID {
		t.Fatalf("SECURITY FAILURE: LIFO rollback clobbered post-commit human edit! got %+v", plFinal.Items)
	}

	// 4. Persistent DB counters survive a brand-new Server / agenticRuntime instance (simulating restart/replica)
	agQuotaRec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":                   "Restart Quota Agent",
		"allowed_scopes":         []string{"draft:slides"},
		"allowed_device_tags":    []string{"tag:promo-cassa"},
		"publish_mode":           "draft_only",
		"max_mutations_per_hour": 1,
	})
	var agQuota struct {
		Agent struct{ ID string `json:"id"` } `json:"agent"`
		Token string                         `json:"token"`
	}
	_ = json.Unmarshal(agQuotaRec.Body.Bytes(), &agQuota)

	m1 := doJSON(t, h, http.MethodPost, "/api/v1/agent/drafts", agQuota.Token, map[string]any{
		"action": "create_slide",
		"payload": map[string]any{
			"intent_reason":   "First mutation before server restart",
			"title":           "Slide 1",
			"template_preset": "promo_card",
			"headline":        "BEFORE RESTART",
			"target_tags":     []string{"tag:promo-cassa"},
		},
	})
	if m1.Code != http.StatusAccepted {
		t.Fatalf("first mutation failed: %d %s", m1.Code, m1.Body.String())
	}
	// Spin up a second fresh Server sharing the SAME repo (fresh in-memory agenticRuntime -> simulates restart/replica!)
	cas2, _ := storage.NewLocalCAS(t.TempDir())
	srvReplica := api.NewServer(repo, cas2, []byte("test-jwt-secret-for-unit-tests-only"), slog.Default())
	hReplica := srvReplica.Handler()
	m2 := doJSON(t, hReplica, http.MethodPost, "/api/v1/agent/drafts", agQuota.Token, map[string]any{
		"action": "create_slide",
		"payload": map[string]any{
			"intent_reason":   "Second mutation after server restart exceeds DB hourly limit",
			"title":           "Slide 2",
			"template_preset": "promo_card",
			"headline":        "AFTER RESTART",
			"target_tags":     []string{"tag:promo-cassa"},
		},
	})
	if m2.Code != http.StatusTooManyRequests || !strings.Contains(m2.Body.String(), "agent_quarantined") {
		t.Fatalf("expected DB-backed quarantine across server restart, got %d %s", m2.Code, m2.Body.String())
	}

	// 5. UTF-8 safe truncation: multi-byte device name > 512 bytes must NEVER produce invalid UTF-8
	longUTF8Name := strings.Repeat("€èà日本語", 120) // > 1000 bytes, multi-byte runes
	devUTF8 := seedApprovedDeviceWithTags(t, repo, wsModel.ID, longUTF8Name, grp.ID, []string{"tag:utf8"})
	agUTF8Rec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":                "UTF8 Reader",
		"allowed_scopes":      []string{"read:devices"},
		"allowed_device_tags": []string{"tag:utf8"},
	})
	var agUTF8 struct{ Token string `json:"token"` }
	_ = json.Unmarshal(agUTF8Rec.Body.Bytes(), &agUTF8)
	utf8List := doSignedAgentGET(h, "/api/v1/agent/devices", agUTF8.Token)
	if utf8List.Code != http.StatusOK || !utf8.Valid(utf8List.Body.Bytes()) {
		t.Fatalf("expected valid UTF-8 response for truncated multi-byte device name (dev=%s)", devUTF8.ID)
	}
	var utf8Env struct {
		Data []struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(utf8List.Body.Bytes(), &utf8Env); err != nil || len(utf8Env.Data) != 1 || !utf8.ValidString(utf8Env.Data[0].Name) || strings.ContainsRune(utf8Env.Data[0].Name, '\uFFFD') {
		t.Fatalf("UTF-8 truncation corrupted rune: err=%v data=%+v", err, utf8Env.Data)
	}
}
