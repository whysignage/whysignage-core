package api_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func signAgentHTTPRequest(req *http.Request, secret string, body []byte, ts, nonce string) {
	sum := sha256.Sum256(body)
	canonical := strings.Join([]string{
		strings.ToUpper(req.Method),
		req.URL.Path,
		ts,
		nonce,
		hex.EncodeToString(sum[:]),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(canonical))
	req.Header.Set("X-Agent-Timestamp", ts)
	req.Header.Set("X-Agent-Nonce", nonce)
	req.Header.Set("X-Agent-Signature", hex.EncodeToString(mac.Sum(nil)))
}

func doAgentRPC(t *testing.T, h http.Handler, path, token, sessionID, signingSecret, nonce string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var body []byte
	if payload != nil {
		body, _ = json.Marshal(payload)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	if signingSecret != "" {
		ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
		signAgentHTTPRequest(req, signingSecret, body, ts, nonce)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func seedApprovedDeviceWithTags(t *testing.T, repo *db.Repository, wsID, name, groupID string, tags []string) *db.Device {
	t.Helper()
	pub, _, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	dev := &db.Device{
		WorkspaceID:   wsID,
		Name:          name,
		Hostname:      strings.ToLower(strings.ReplaceAll(name, " ", "-")),
		OSType:        "linux",
		Resolution:    "1920x1080",
		AppVersion:    "2.27.0",
		PairingStatus: "approved",
		GroupID:       groupID,
		PubEd25519:    wscrypto.EncodeBase64(pub),
		PubX25519:     wscrypto.EncodeBase64(xPub.Bytes()),
		Status:        "online",
		Tags:          tags,
	}
	if err := repo.UpsertPendingDevice(context.Background(), dev); err != nil {
		t.Fatalf("seed device %s: %v", name, err)
	}
	if len(tags) > 0 {
		_, _ = repo.UpdateDeviceTags(context.Background(), dev.ID, tags)
		dev.Tags = tags
	}
	return dev
}

func TestV227AgenticControlPlaneZeroTrustMCPAndA2A(t *testing.T) {
	h, repo, wsModel := newTestServer(t)
	adminToken := setupAdminToken(t, h)
	ctx := context.Background()

	// 1. Public discovery endpoints (.well-known/oauth-protected-resource & agent-card.json)
	oauthRec := doJSON(t, h, http.MethodGet, "/.well-known/oauth-protected-resource", "", nil)
	if oauthRec.Code != http.StatusOK || !strings.Contains(oauthRec.Body.String(), "/api/v1/mcp") {
		t.Fatalf("unexpected oauth-protected-resource: %d %s", oauthRec.Code, oauthRec.Body.String())
	}
	cardRec := doJSON(t, h, http.MethodGet, "/.well-known/agent-card.json", "", nil)
	if cardRec.Code != http.StatusOK || !strings.Contains(cardRec.Body.String(), "WhySignage Palinsesto Agent") {
		t.Fatalf("unexpected agent-card.json: %d %s", cardRec.Code, cardRec.Body.String())
	}

	// Seed groups, devices, templates, playlists, approved + archived media
	grpRetail := &db.DeviceGroup{WorkspaceID: wsModel.ID, Name: "Retail Lobby", ApprovalPolicy: "none"}
	grpVIP := &db.DeviceGroup{WorkspaceID: wsModel.ID, Name: "VIP Executive", ApprovalPolicy: "single", RequiredApprovals: 1}
	if err := repo.CreateGroup(ctx, grpRetail); err != nil {
		t.Fatalf("save grpRetail: %v", err)
	}
	if err := repo.CreateGroup(ctx, grpVIP); err != nil {
		t.Fatalf("save grpVIP: %v", err)
	}

	devRetail := seedApprovedDeviceWithTags(t, repo, wsModel.ID, "Lobby 1", grpRetail.ID, []string{"retail", "floor1"})
	devVIP := seedApprovedDeviceWithTags(t, repo, wsModel.ID, "VIP Lounge", grpVIP.ID, []string{"vip"})

	mediaOK := &db.MediaAsset{
		WorkspaceID: wsModel.ID, Filename: "promo.jpg", MimeType: "image/jpeg",
		SHA256Hash: "abc123", DurationMs: 8000, ApprovalStatus: "approved", Tags: []string{"retail"},
	}
	mediaArchived := &db.MediaAsset{
		WorkspaceID: wsModel.ID, Filename: "old.jpg", MimeType: "image/jpeg",
		SHA256Hash: "def456", DurationMs: 8000, ApprovalStatus: "approved", ArchivedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if err := repo.CreateMediaAsset(ctx, mediaOK); err != nil {
		t.Fatalf("create mediaOK: %v", err)
	}
	if err := repo.CreateMediaAsset(ctx, mediaArchived); err != nil {
		t.Fatalf("create mediaArchived: %v", err)
	}

	basePlaylist := &db.Playlist{
		WorkspaceID: wsModel.ID, Name: "Baseline Loop",
		Items: []protocol.PlaylistItemSpec{{ID: "i1", MediaID: mediaOK.ID, Type: "image", DurationMs: 8000}},
	}
	_ = repo.SavePlaylist(ctx, basePlaylist)

	tpl := &db.Template{
		WorkspaceID: wsModel.ID, Name: "Main Screen", Width: 1920, Height: 1080,
		Zones: []protocol.ZoneSpec{{ID: "z-main", Name: "Main", X: 0, Y: 0, W: 1, H: 1, PlaylistID: basePlaylist.ID}},
	}
	_ = repo.SaveTemplate(ctx, tpl)
	_ = repo.UpdateDeviceAssignment(ctx, devRetail.ID, devRetail.Name, grpRetail.ID, tpl.ID)

	// 2. Non-admin cannot create AI agents (agents.manage RBAC)
	createViewer := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, map[string]any{
		"email": "viewer@whysignage.com", "name": "Viewer", "password": "viewerpassword123", "role_id": "role-viewer",
	})
	if createViewer.Code != http.StatusCreated {
		t.Fatalf("create viewer failed: %d", createViewer.Code)
	}
	viewerToken := loginUserToken(t, h, "viewer@whysignage.com", "viewerpassword123")
	forbiddenCreate := doJSON(t, h, http.MethodPost, "/api/v1/agents", viewerToken, map[string]any{"name": "Sneaky Agent"})
	if forbiddenCreate.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer creating agent, got %d", forbiddenCreate.Code)
	}

	// 3. Create autonomous_guarded agent with HMAC-SHA256 + blast radius caps
	createAgentRec := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":                 "Autopilot Retail",
		"description":          "Scoped MCP orchestrator",
		"require_signature":    true,
		"scopes":               []string{"palinsesto:read", "palinsesto:simulate", "palinsesto:stage", "palinsesto:write", "palinsesto:publish", "palinsesto:rollback"},
		"autonomy_mode":        "autonomous_guarded",
		"allowed_group_ids":    []string{grpRetail.ID},
		"allowed_tag_expr":     "retail AND NOT vip",
		"max_affected_devices": 1,
		"rate_limit_rpm":       40,
		"daily_mutation_quota": 5,
	})
	if createAgentRec.Code != http.StatusCreated {
		t.Fatalf("create agent failed: %d %s", createAgentRec.Code, createAgentRec.Body.String())
	}
	var createdAgentResp struct {
		Agent struct {
			ID          string `json:"id"`
			TokenPrefix string `json:"token_prefix"`
		} `json:"agent"`
		Token         string `json:"token"`
		SigningSecret string `json:"signing_secret"`
	}
	_ = json.Unmarshal(createAgentRec.Body.Bytes(), &createdAgentResp)
	if !strings.HasPrefix(createdAgentResp.Token, "wsag_") || createdAgentResp.SigningSecret == "" {
		t.Fatalf("expected wsag_ token + signing_secret, got %+v", createdAgentResp)
	}
	agentToken := createdAgentResp.Token
	agentSecret := createdAgentResp.SigningSecret

	// 4. Zero-Trust Auth Checks: missing token (WWW-Authenticate), foreign Origin (403), missing HMAC (401), wrong HMAC (401), replay nonce (401)
	unauthRec := doAgentRPC(t, h, "/api/v1/mcp", "", "", "", "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"})
	if unauthRec.Code != http.StatusUnauthorized || !strings.Contains(unauthRec.Header().Get("WWW-Authenticate"), "oauth-protected-resource") {
		t.Fatalf("expected 401 + WWW-Authenticate header, got %d %s", unauthRec.Code, unauthRec.Header().Get("WWW-Authenticate"))
	}

	evilReq := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
	evilReq.Header.Set("Origin", "https://evil.example")
	evilReq.Header.Set("Authorization", "Bearer "+agentToken)
	evilRec := httptest.NewRecorder()
	h.ServeHTTP(evilRec, evilReq)
	if evilRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for foreign Origin DNS-rebinding attempt, got %d", evilRec.Code)
	}

	noSigRec := doAgentRPC(t, h, "/api/v1/mcp", agentToken, "", "", "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"})
	if noSigRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when HMAC signature missing, got %d", noSigRec.Code)
	}

	// Wrong HMAC should fail WITHOUT burning nonce
	badSigBody := []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`)
	badSigReq := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewReader(badSigBody))
	badSigReq.Header.Set("Authorization", "Bearer "+agentToken)
	signAgentHTTPRequest(badSigReq, "wrong-secret", badSigBody, strconv.FormatInt(time.Now().UTC().Unix(), 10), "nonce-reuse-check")
	badSigRec := httptest.NewRecorder()
	h.ServeHTTP(badSigRec, badSigReq)
	if badSigRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong HMAC signature, got %d", badSigRec.Code)
	}

	// Valid HMAC with the same nonce succeeds, then replay of that same nonce is rejected
	initRec := doAgentRPC(t, h, "/api/v1/mcp", agentToken, "", agentSecret, "nonce-reuse-check", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"protocolVersion": "2025-03-26"},
	})
	if initRec.Code != http.StatusOK {
		t.Fatalf("MCP initialize failed: %d %s", initRec.Code, initRec.Body.String())
	}
	mcpSessionID := initRec.Header().Get("Mcp-Session-Id")
	if mcpSessionID == "" || initRec.Header().Get("MCP-Protocol-Version") != "2025-03-26" {
		t.Fatalf("expected Mcp-Session-Id and MCP-Protocol-Version headers, got sid=%q ver=%q", mcpSessionID, initRec.Header().Get("MCP-Protocol-Version"))
	}

	replayRec := doAgentRPC(t, h, "/api/v1/mcp", agentToken, mcpSessionID, agentSecret, "nonce-reuse-check", map[string]any{"jsonrpc": "2.0", "id": 2, "method": "ping"})
	if replayRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on replayed nonce, got %d", replayRec.Code)
	}

	// 5. MCP tools/list (12 tools), resources/list, resources/read (untrusted boundary), prompts/get
	toolsRec := doAgentRPC(t, h, "/api/v1/mcp", agentToken, mcpSessionID, agentSecret, "n-tools", map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/list"})
	var toolsResp struct {
		Result struct {
			Tools []map[string]any `json:"tools"`
		} `json:"result"`
	}
	_ = json.Unmarshal(toolsRec.Body.Bytes(), &toolsResp)
	if len(toolsResp.Result.Tools) != 12 {
		t.Fatalf("expected 12 MCP tools, got %d (%s)", len(toolsResp.Result.Tools), toolsRec.Body.String())
	}

	resReadRec := doAgentRPC(t, h, "/api/v1/mcp", agentToken, mcpSessionID, agentSecret, "n-res", map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "resources/read",
		"params": map[string]any{"uri": "whysignage://devices"},
	})
	if resReadRec.Code != http.StatusOK || !strings.Contains(resReadRec.Body.String(), "untrusted_content_boundary") {
		t.Fatalf("expected untrusted boundary in resources/read, got %d %s", resReadRec.Code, resReadRec.Body.String())
	}

	promptRec := doAgentRPC(t, h, "/api/v1/mcp", agentToken, mcpSessionID, agentSecret, "n-prompt", map[string]any{
		"jsonrpc": "2.0", "id": 5, "method": "prompts/get",
		"params": map[string]any{"name": "plan_dayparting_palinsesto", "arguments": map[string]string{"goal": "Morning retail"}},
	})
	if promptRec.Code != http.StatusOK || !strings.Contains(promptRec.Body.String(), "palinsesto_simulate_plan") {
		t.Fatalf("unexpected prompt response: %d %s", promptRec.Code, promptRec.Body.String())
	}

	// 6. Subscribe to SSE notifications on real httptest.Server & verify live resource update push on commit
	subRec := doAgentRPC(t, h, "/api/v1/mcp", agentToken, mcpSessionID, agentSecret, "n-sub", map[string]any{
		"jsonrpc": "2.0", "id": 6, "method": "resources/subscribe",
		"params": map[string]any{"uri": "whysignage://playlists"},
	})
	if subRec.Code != http.StatusOK {
		t.Fatalf("subscribe failed: %d %s", subRec.Code, subRec.Body.String())
	}
	tsrv := httptest.NewServer(h)
	defer tsrv.Close()
	sseCtx, sseCancel := context.WithCancel(context.Background())
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, tsrv.URL+"/api/v1/mcp", nil)
	sseReq.Header.Set("Authorization", "Bearer "+agentToken)
	sseReq.Header.Set("Mcp-Session-Id", mcpSessionID)
	signAgentHTTPRequest(sseReq, agentSecret, nil, strconv.FormatInt(time.Now().UTC().Unix(), 10), "n-sse")
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil || sseResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/mcp SSE failed: %v status=%v", err, sseResp)
	}
	defer sseResp.Body.Close()

	// 7. Negative simulation tests: archived media + VIP blast radius violation + DOOH SoV > 100%
	badMediaSim := doAgentRPC(t, h, "/api/v1/mcp", agentToken, mcpSessionID, agentSecret, "n-badmedia", map[string]any{
		"jsonrpc": "2.0", "id": 7, "method": "tools/call",
		"params": map[string]any{
			"name": "palinsesto_simulate_plan",
			"arguments": map[string]any{
				"title": "Bad archived media",
				"operations": []map[string]any{
					{
						"type": "playlist.create",
						"params": map[string]any{
							"name":  "Bad PL",
							"items": []map[string]any{{"id": "x", "media_id": mediaArchived.ID, "type": "image", "duration_ms": 5000}},
						},
					},
				},
			},
		},
	})
	if !strings.Contains(badMediaSim.Body.String(), "archived media") {
		t.Fatalf("expected archived media rejection in simulation, got %s", badMediaSim.Body.String())
	}

	vipDeniedSim := doAgentRPC(t, h, "/api/v1/mcp", agentToken, mcpSessionID, agentSecret, "n-vipdeny", map[string]any{
		"jsonrpc": "2.0", "id": 8, "method": "tools/call",
		"params": map[string]any{
			"name": "palinsesto_simulate_plan",
			"arguments": map[string]any{
				"title": "Escape into VIP group",
				"operations": []map[string]any{
					{"type": "device.assign_template", "params": map[string]any{"device_ids": []string{devVIP.ID}, "template_id": tpl.ID}},
				},
			},
		},
	})
	if !strings.Contains(vipDeniedSim.Body.String(), "outside agent allowed_group_ids") {
		t.Fatalf("expected blast radius denial for VIP group, got %s", vipDeniedSim.Body.String())
	}

	sovExceedSim := doAgentRPC(t, h, "/api/v1/mcp", agentToken, mcpSessionID, agentSecret, "n-sov", map[string]any{
		"jsonrpc": "2.0", "id": 9, "method": "tools/call",
		"params": map[string]any{
			"name": "palinsesto_simulate_plan",
			"arguments": map[string]any{
				"title": "Too much SoV",
				"operations": []map[string]any{
					{"type": "dooh_campaign.upsert", "params": map[string]any{"name": "C1", "advertiser_id": "adv1", "share_percent": 60, "media_ids": []string{mediaOK.ID}}},
					{"type": "dooh_campaign.upsert", "params": map[string]any{"name": "C2", "advertiser_id": "adv2", "share_percent": 50, "media_ids": []string{mediaOK.ID}}},
				},
			},
		},
	})
	if !strings.Contains(sovExceedSim.Body.String(), "reaches 110%") {
		t.Fatalf("expected DOOH SoV > 100%% error, got %s", sovExceedSim.Body.String())
	}

	// 8. Multi-step transactional Stage -> Idempotent re-stage -> Commit -> Verify DB -> 1-Click Rollback -> Verify restored
	planArgs := map[string]any{
		"idempotency_key": "idem-retail-v1",
		"title":           "Launch Retail Flash Loop",
		"rationale":       "Promotional afternoon loop",
		"operations": []map[string]any{
			{
				"type": "playlist.create",
				"params": map[string]any{
					"name":  "Flash Afternoon",
					"items": []map[string]any{{"id": "it1", "media_id": mediaOK.ID, "type": "image", "duration_ms": 6000}},
				},
			},
			{
				"type": "template.upsert_zone_playlist",
				"params": map[string]any{
					"template_id": tpl.ID,
					"zone_id":     "z-main",
					"playlist_id": "pl-staged-0",
				},
			},
		},
	}
	stage1 := doAgentRPC(t, h, "/api/v1/mcp", agentToken, mcpSessionID, agentSecret, "n-stage1", map[string]any{
		"jsonrpc": "2.0", "id": 10, "method": "tools/call",
		"params": map[string]any{"name": "palinsesto_stage_changeset", "arguments": planArgs},
	})
	var stageResp struct {
		Result struct {
			IsError           bool `json:"isError"`
			StructuredContent struct {
				Changeset struct {
					ID string `json:"id"`
				} `json:"changeset"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	_ = json.Unmarshal(stage1.Body.Bytes(), &stageResp)
	csID := stageResp.Result.StructuredContent.Changeset.ID
	if csID == "" || stageResp.Result.IsError {
		t.Fatalf("stage failed: %s", stage1.Body.String())
	}

	// Idempotent repeat returns exact same changeset ID
	stage2 := doAgentRPC(t, h, "/api/v1/mcp", agentToken, mcpSessionID, agentSecret, "n-stage2", map[string]any{
		"jsonrpc": "2.0", "id": 11, "method": "tools/call",
		"params": map[string]any{"name": "palinsesto_stage_changeset", "arguments": planArgs},
	})
	var stageResp2 struct {
		Result struct {
			StructuredContent struct {
				Changeset struct {
					ID string `json:"id"`
				} `json:"changeset"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	_ = json.Unmarshal(stage2.Body.Bytes(), &stageResp2)
	if stageResp2.Result.StructuredContent.Changeset.ID != csID {
		t.Fatalf("expected idempotent changeset %s, got %s", csID, stageResp2.Result.StructuredContent.Changeset.ID)
	}

	commitRec := doAgentRPC(t, h, "/api/v1/mcp", agentToken, mcpSessionID, agentSecret, "n-commit", map[string]any{
		"jsonrpc": "2.0", "id": 12, "method": "tools/call",
		"params": map[string]any{"name": "palinsesto_commit_changeset", "arguments": map[string]any{"changeset_id": csID}},
	})
	if commitRec.Code != http.StatusOK || !strings.Contains(commitRec.Body.String(), `"committed"`) {
		t.Fatalf("commit failed: %d %s", commitRec.Code, commitRec.Body.String())
	}

	updatedTpl, _ := repo.GetTemplate(ctx, tpl.ID)
	if updatedTpl.Zones[0].PlaylistID == basePlaylist.ID {
		t.Fatalf("expected template zone playlist to change from %s after commit", basePlaylist.ID)
	}
	newPlaylistID := updatedTpl.Zones[0].PlaylistID

	// Verify SSE notification emitted for subscribed URI
	sseCh := make(chan string, 8)
	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			sseCh <- sc.Text()
		}
	}()
	deadline := time.After(2 * time.Second)
	foundSSEUpdate := false
	for !foundSSEUpdate {
		select {
		case line := <-sseCh:
			if strings.Contains(line, "notifications/resources/updated") {
				foundSSEUpdate = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for MCP SSE notifications/resources/updated")
		}
	}
	sseCancel()

	// 1-Click Rollback via Admin API restores template & deletes newly created playlist
	rbRec := doJSON(t, h, http.MethodPost, "/api/v1/agents/changesets/"+csID+"/rollback", adminToken, map[string]any{})
	if rbRec.Code != http.StatusOK || !strings.Contains(rbRec.Body.String(), `"rolled_back"`) {
		t.Fatalf("rollback failed: %d %s", rbRec.Code, rbRec.Body.String())
	}
	restoredTpl, _ := repo.GetTemplate(ctx, tpl.ID)
	if restoredTpl.Zones[0].PlaylistID != basePlaylist.ID {
		t.Fatalf("expected rollback to restore playlist %s, got %s", basePlaylist.ID, restoredTpl.Zones[0].PlaylistID)
	}
	if _, err := repo.GetPlaylist(ctx, newPlaylistID); err == nil {
		t.Fatalf("expected newly created playlist %s to be deleted upon rollback", newPlaylistID)
	}

	// 9. A2A Protocol + approval_required Governance Escalation
	createGateAgent := doJSON(t, h, http.MethodPost, "/api/v1/agents", adminToken, map[string]any{
		"name":                 "A2A Gated Planner",
		"scopes":               []string{"palinsesto:read", "palinsesto:stage", "palinsesto:write"},
		"autonomy_mode":        "approval_required",
		"max_affected_devices": 10,
	})
	if createGateAgent.Code != http.StatusCreated {
		t.Fatalf("create gated agent failed: %d", createGateAgent.Code)
	}
	var gatedResp struct {
		Agent struct {
			ID string `json:"id"`
		} `json:"agent"`
		Token string `json:"token"`
	}
	_ = json.Unmarshal(createGateAgent.Body.Bytes(), &gatedResp)

	a2aSendRec := doAgentRPC(t, h, "/api/v1/a2a", gatedResp.Token, "", "", "", map[string]any{
		"jsonrpc": "2.0", "id": "a1", "method": "tasks/send",
		"params": map[string]any{
			"id": "task-a2a-1",
			"message": map[string]any{
				"role": "user",
				"parts": []map[string]any{
					{
						"type": "data",
						"data": map[string]any{
							"action": "stage_and_commit",
							"title":  "Human gated playlist update",
							"operations": []map[string]any{
								{
									"type": "playlist.update_items",
									"params": map[string]any{
										"playlist_id": basePlaylist.ID,
										"items":       []map[string]any{{"id": "i2", "media_id": mediaOK.ID, "type": "image", "duration_ms": 12000}},
									},
								},
							},
						},
					},
				},
			},
		},
	})
	if a2aSendRec.Code != http.StatusOK || !strings.Contains(a2aSendRec.Body.String(), `"input-required"`) {
		t.Fatalf("expected A2A input-required approval escalation, got %d %s", a2aSendRec.Code, a2aSendRec.Body.String())
	}

	approvalsRec := doJSON(t, h, http.MethodGet, "/api/v1/approvals", adminToken, nil)
	var approvals []db.ApprovalRequest
	_ = json.Unmarshal(approvalsRec.Body.Bytes(), &approvals)
	var arID string
	for _, a := range approvals {
		if a.ResourceType == "agent_changeset" && a.Status == "pending_approval" {
			arID = a.ID
			break
		}
	}
	if arID == "" {
		t.Fatalf("expected pending agent_changeset approval request")
	}

	approveRec := doJSON(t, h, http.MethodPost, "/api/v1/approvals/"+arID+"/review", adminToken, map[string]any{
		"decision": "approved", "comment": "LGTM",
	})
	if approveRec.Code != http.StatusOK {
		t.Fatalf("approve review failed: %d %s", approveRec.Code, approveRec.Body.String())
	}

	a2aGetRec := doAgentRPC(t, h, "/api/v1/a2a", gatedResp.Token, "", "", "", map[string]any{
		"jsonrpc": "2.0", "id": "a2", "method": "tasks/get", "params": map[string]any{"id": "task-a2a-1"},
	})
	if !strings.Contains(a2aGetRec.Body.String(), `"completed"`) {
		t.Fatalf("expected A2A task completed after approval, got %s", a2aGetRec.Body.String())
	}
	plAfterApproval, _ := repo.GetPlaylist(ctx, basePlaylist.ID)
	if len(plAfterApproval.Items) != 1 || plAfterApproval.Items[0].DurationMs != 12000 {
		t.Fatalf("expected playlist updated to 12000ms after human approval, got %+v", plAfterApproval.Items)
	}

	// 10. Emergency Kill-Switch Freeze (423 Locked) + Unfreeze + Token Rotation
	freezeRec := doJSON(t, h, http.MethodPost, "/api/v1/agents/freeze", adminToken, map[string]any{"frozen": true})
	if freezeRec.Code != http.StatusOK {
		t.Fatalf("freeze failed: %d", freezeRec.Code)
	}
	frozenRPC := doAgentRPC(t, h, "/api/v1/a2a", gatedResp.Token, "", "", "", map[string]any{
		"jsonrpc": "2.0", "id": "a3", "method": "tasks/get", "params": map[string]any{"id": "task-a2a-1"},
	})
	if frozenRPC.Code != http.StatusLocked {
		t.Fatalf("expected 423 Locked when workspace agents frozen, got %d", frozenRPC.Code)
	}
	_ = doJSON(t, h, http.MethodPost, "/api/v1/agents/freeze", adminToken, map[string]any{"frozen": false})

	rotateRec := doJSON(t, h, http.MethodPost, "/api/v1/agents/"+gatedResp.Agent.ID+"/rotate", adminToken, map[string]any{})
	if rotateRec.Code != http.StatusOK {
		t.Fatalf("rotate failed: %d", rotateRec.Code)
	}
	var rotResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rotateRec.Body.Bytes(), &rotResp)
	oldTokenRec := doAgentRPC(t, h, "/api/v1/mcp", gatedResp.Token, "", "", "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"})
	if oldTokenRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected old token 401 after rotation, got %d", oldTokenRec.Code)
	}
	newTokenRec := doAgentRPC(t, h, "/api/v1/mcp", rotResp.Token, "", "", "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"})
	if newTokenRec.Code != http.StatusOK {
		t.Fatalf("expected rotated token 200, got %d", newTokenRec.Code)
	}

	// 11. Forensic action logs & DELETE /api/v1/mcp session cleanup
	logsRec := doJSON(t, h, http.MethodGet, "/api/v1/agents/logs", adminToken, nil)
	if logsRec.Code != http.StatusOK || !strings.Contains(logsRec.Body.String(), "palinsesto_commit_changeset") {
		t.Fatalf("expected forensic action logs, got %d %s", logsRec.Code, logsRec.Body.String())
	}

	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/mcp", nil)
	delReq.Header.Set("Authorization", "Bearer "+agentToken)
	delReq.Header.Set("Mcp-Session-Id", mcpSessionID)
	signAgentHTTPRequest(delReq, agentSecret, nil, strconv.FormatInt(time.Now().UTC().Unix(), 10), "n-del")
	delRec := httptest.NewRecorder()
	h.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 DELETE /api/v1/mcp, got %d", delRec.Code)
	}
}
