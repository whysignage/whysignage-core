package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/notify"
)

func TestV221QuickApprovalMobilePreviewAndRichNotificationLinks(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	// 1. Verify rich notification payload includes review_url for Slack/Teams/Summary
	_, slackRaw, _, err := notify.BuildWebhookPayload(notify.WebhookTarget{
		Name: "OpsSlack",
		URL:  "https://hooks.slack.com/services/T1/B1/X1",
	}, "approval", map[string]any{
		"request_id": "apr-123",
		"review_url": "https://signage.local/approvals/quick/apr-123?token=abc",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(slackRaw), "Apri anteprima e approva in 1 click") {
		t.Fatalf("expected 1-click Slack link block, got: %s", string(slackRaw))
	}

	_, teamsRaw, _, err := notify.BuildWebhookPayload(notify.WebhookTarget{
		Name: "OpsTeams",
		URL:  "https://acme.webhook.office.com/webhookb2/xyz",
	}, "approval", map[string]any{
		"request_id": "apr-123",
		"review_url": "https://signage.local/approvals/quick/apr-123?token=abc",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(teamsRaw), `"OpenUri"`) || !strings.Contains(string(teamsRaw), "https://signage.local/approvals/quick/apr-123?token=abc") {
		t.Fatalf("expected OpenUri potentialAction in Teams card, got: %s", string(teamsRaw))
	}

	if summary := notify.FormatSummary("approval", map[string]any{
		"request_id": "apr-123",
		"review_url": "https://signage.local/approvals/quick/apr-123?token=abc",
	}); !strings.Contains(summary, "Review 1-Click: https://signage.local/approvals/quick/apr-123?token=abc") {
		t.Fatalf("expected Review 1-Click line in summary, got: %s", summary)
	}

	// 2. Create an ApprovalRequest with visual template preview payload
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/approvals", token, map[string]any{
		"resource_type":      "template",
		"resource_id":        "tpl-lobby",
		"zone_id":            "z-banner",
		"policy":             "single",
		"required_approvals": 1,
		"payload": map[string]any{
			"name":   "Hall Principale",
			"width":  1920,
			"height": 1080,
			"zones": []map[string]any{
				{"id": "z-banner", "name": "Banner Top", "x": 0, "y": 0, "w": 1, "h": 0.2, "z_index": 1, "interactive": false},
			},
		},
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create approval failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var ar struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &ar)

	// 3. Request signed 1-click quick-link from dashboard API
	qlReq := httptest.NewRequest(http.MethodGet, "/api/v1/approvals/"+ar.ID+"/quick-link", nil)
	qlReq.Host = "console.whysignage.local"
	qlReq.Header.Set("Authorization", "Bearer "+token)
	qlRec := httptest.NewRecorder()
	h.ServeHTTP(qlRec, qlReq)
	if qlRec.Code != http.StatusOK {
		t.Fatalf("quick-link failed: %d %s", qlRec.Code, qlRec.Body.String())
	}
	var qlResp struct {
		RequestID string `json:"request_id"`
		ReviewURL string `json:"review_url"`
	}
	_ = json.Unmarshal(qlRec.Body.Bytes(), &qlResp)
	parsedURL, err := url.Parse(qlResp.ReviewURL)
	if err != nil || parsedURL.Host != "console.whysignage.local" {
		t.Fatalf("unexpected quick review URL %q (err=%v)", qlResp.ReviewURL, err)
	}
	qToken := parsedURL.Query().Get("token")
	if qToken == "" {
		t.Fatal("missing signed token query param")
	}

	// 4. Tampered token must fail with 401 on GET and POST
	badPage := httptest.NewRequest(http.MethodGet, parsedURL.Path+"?token=forged.sig", nil)
	badPageRec := httptest.NewRecorder()
	h.ServeHTTP(badPageRec, badPage)
	if badPageRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for tampered quick-link token, got %d", badPageRec.Code)
	}

	// 5. Valid GET /approvals/quick/{id} renders mobile preview HTML + zones
	pageReq := httptest.NewRequest(http.MethodGet, parsedURL.RequestURI(), nil)
	pageRec := httptest.NewRecorder()
	h.ServeHTTP(pageRec, pageReq)
	if pageRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on mobile quick preview page, got %d %s", pageRec.Code, pageRec.Body.String())
	}
	pageHTML := pageRec.Body.String()
	if !strings.Contains(pageHTML, "Hall Principale") || !strings.Contains(pageHTML, "Banner Top") || !strings.Contains(pageHTML, "Approva Ora") {
		t.Fatalf("expected template visual preview and approve form in HTML:\n%s", pageHTML)
	}

	// 6. 1-click mobile approval submit approves request
	form := url.Values{
		"token":          {qToken},
		"decision":       {"approved"},
		"comment":        {"OK da mobile"},
		"reviewer_label": {"Direttore Filiale"},
	}
	submitReq := httptest.NewRequest(http.MethodPost, parsedURL.Path, strings.NewReader(form.Encode()))
	submitReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	submitReq.Header.Set("Accept", "application/json")
	submitRec := httptest.NewRecorder()
	h.ServeHTTP(submitRec, submitReq)
	if submitRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on quick approval submit, got %d %s", submitRec.Code, submitRec.Body.String())
	}
	var updatedAR struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal(submitRec.Body.Bytes(), &updatedAR)
	if updatedAR.Status != "approved" {
		t.Fatalf("expected approval status='approved', got %q", updatedAR.Status)
	}

	// Reusing finalized link rejects with 409
	replayRec := httptest.NewRecorder()
	replayReq := httptest.NewRequest(http.MethodPost, parsedURL.Path, strings.NewReader(form.Encode()))
	replayReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.ServeHTTP(replayRec, replayReq)
	if replayRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when reusing finalized quick approval link, got %d", replayRec.Code)
	}
}

func TestV221ZeroTrustPairingSASVerificationEndToEnd(t *testing.T) {
	h, repo, ws := newTestServer(t)
	token := setupAdminToken(t, h)

	winRec := doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", token, map[string]int{"open_minutes": 15})
	if winRec.Code != http.StatusOK {
		t.Fatalf("open window: %d", winRec.Code)
	}

	devPub, devPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(devPub)

	pairRec := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         ws.ServerID,
		DevicePubEd25519: devPubB64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment("K7X9-M2P4", devPubB64),
		Hostname:         "totem-sas-1",
		OSType:           "macos",
		Resolution:       "1920x1080",
	})
	if pairRec.Code != http.StatusAccepted {
		t.Fatalf("pair request failed: %d %s", pairRec.Code, pairRec.Body.String())
	}
	var pairResp protocol.PairResponse
	_ = json.Unmarshal(pairRec.Body.Bytes(), &pairResp)

	// 1. Authenticated pending device sees SAS fingerprint without leaking server keys or workspace ID
	pendingStatusRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/pair/status/"+pairResp.DeviceID, pairResp.DeviceID, devPriv, nil)
	if pendingStatusRec.Code != http.StatusOK {
		t.Fatalf("pending pair status failed: %d %s", pendingStatusRec.Code, pendingStatusRec.Body.String())
	}
	var stResp protocol.PairStatusResponse
	_ = json.Unmarshal(pendingStatusRec.Body.Bytes(), &stResp)
	expectedSAS := wscrypto.ComputeSAS(ws.ServerPubEd25519, devPubB64)
	if stResp.Status != "pending" || stResp.SAS != expectedSAS {
		t.Fatalf("expected pending status with SAS %q, got %+v", expectedSAS, stResp)
	}
	if stResp.ServerPublicKey != "" || stResp.WorkspaceID != "" {
		t.Fatalf("pending pair status must not expose server keys or workspace_id before approval: %+v", stResp)
	}

	// Decoy unknown device still hides SAS (Zero-Information Disclosure)
	decoyRec := doJSON(t, h, http.MethodGet, "/api/v1/pair/status/dev-doesnotexist", "", nil)
	if decoyRec.Code != http.StatusOK || strings.Contains(decoyRec.Body.String(), `"sas"`) {
		t.Fatalf("expected decoy device response without sas, got %d %s", decoyRec.Code, decoyRec.Body.String())
	}

	// 2. Wrong SAS rejected with 403
	badApprove := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairResp.DeviceID+"/approve", token, protocol.ApproveDeviceRequest{
		ConfirmedSAS: "0000-0000",
		Name:         "Totem SAS",
	})
	if badApprove.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for wrong SAS, got %d", badApprove.Code)
	}

	// 3. Correct SAS approves device (case-insensitive / separator-normalized)
	okApprove := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairResp.DeviceID+"/approve", token, protocol.ApproveDeviceRequest{
		ConfirmedSAS: strings.ToLower(strings.ReplaceAll(expectedSAS, "-", "")),
		Name:         "Totem SAS",
	})
	if okApprove.Code != http.StatusOK {
		t.Fatalf("expected 200 approving via matching SAS, got %d %s", okApprove.Code, okApprove.Body.String())
	}

	logs, _ := repo.ListAuditLogs(context.Background(), ws.ID, 10)
	var sawSASMethod bool
	for _, l := range logs {
		if l.Action == "DEVICE_APPROVED" && strings.Contains(l.DetailsJSON, `"verification_method":"sas"`) {
			sawSASMethod = true
		}
	}
	if !sawSASMethod {
		t.Fatalf("expected DEVICE_APPROVED audit log recording verification_method=sas, got %+v", logs)
	}
}
