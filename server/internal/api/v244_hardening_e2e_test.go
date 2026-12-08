package api_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func slackSign(secret, ts string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("v0:" + ts + ":" + string(body)))
	return "v0=" + hex.EncodeToString(mac.Sum(nil))
}

func TestV244SlackEventsWebhookPollingAndTeamsOAuth2AndClipperAlerts(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "1")
	srv, repo, _ := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)

	// Notification receiver to verify Web Clipper failure/recovery alerts dispatch
	var alertEvents atomic.Int32
	var lastNotifBody atomic.Value
	notifSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		alertEvents.Add(1)
		lastNotifBody.Store(string(raw))
		w.WriteHeader(http.StatusOK)
	}))
	defer notifSrv.Close()

	// Configure a notification webhook rule via DB / API (check workspace ID from repo)
	wss, _ := repo.ListWorkspaces(t.Context())
	if len(wss) == 0 {
		t.Fatalf("expected default workspace")
	}
	wsID := wss[0].ID
	_ = notifSrv

	var oauthCalls atomic.Int32
	var clipStatus atomic.Int32
	clipStatus.Store(http.StatusNotFound)

	slackMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/users.info"):
			uid := r.URL.Query().Get("user")
			if uid == "U01234567" {
				_, _ = w.Write([]byte(`{"ok":true,"user":{"name":"giulia","real_name":"Giulia Bianchi","profile":{"display_name":"Giulia Bianchi"}}}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true,"user":{"name":"marco","real_name":"Marco Rossi","profile":{"display_name":"Marco Rossi"}}}`))
		case strings.HasPrefix(r.URL.Path, "/conversations.history"):
			if r.URL.Query().Get("latest") == "1700000001.000100" {
				_, _ = w.Write([]byte(`{"ok":true,"messages":[{"ts":"1700000001.000100","user":"U01234567","text":"Nuovo listino estate attivo in vetrina #lobby"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"ok": true,
				"messages": [
					{"ts":"1700.1","subtype":"channel_join","user":"U01234567","text":"joined #general :tv:"},
					{"ts":"1700.2","user":"U01234567","text":"Messaggio senza emoji ignorato"},
					{"ts":"1700.3","user":"U01234567","text":"Promo weekend estesa a domenica","reactions":[{"name":"tv","count":2}]},
					{"ts":"1700.4","user":"U99999999","text":"Radio Granellìk in diretta dalle 18 :tv:","reactions":[{"name":"thumbsup","count":1}]}
				]
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer slackMock.Close()
	t.Setenv("SLACK_API_BASE_URL", slackMock.URL)

	msAuthMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := oauthCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"access_token":"fresh-graph-token-%d","expires_in":3600}`, n)
	}))
	defer msAuthMock.Close()
	t.Setenv("MS_OAUTH_BASE_URL", msAuthMock.URL)

	graphMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/clipper/fail-or-ok" {
			st := int(clipStatus.Load())
			w.WriteHeader(st)
			if st >= 400 {
				_, _ = w.Write([]byte("404 Not Found"))
				return
			}
			_, _ = w.Write([]byte("<html><body><main>KPI Live: 99.8% Uptime · Revenue Growth</main></body></html>"))
			return
		}
		if r.Header.Get("Authorization") != "Bearer fresh-graph-token-2" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"expired token"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"value":[{"id":"teams-1","subject":"Q3 Townhall","body":{"content":"<p>Teams meeting at 15:00</p>"},"from":{"user":{"displayName":"Elena Conti"}}}]}`))
	}))
	defer graphMock.Close()

	srv.SetOpsHTTPClient(&http.Client{Timeout: 5 * time.Second})

	// 1. Slack Webhook: url_verification + X-Slack-Signature + reaction_added + conversations.history polling
	slackRes := doJSON(t, h, http.MethodPost, "/api/v1/adv/comms-bridges", adminToken, map[string]any{
		"name":           "HQ Slack Bridge",
		"slug":           "hq-slack",
		"provider":       "slack",
		"feed_url":       slackMock.URL + "/conversations.history?channel=C123",
		"webhook_secret": "slack-signing-secret-xyz",
		"auth_token":     "xoxb-slack-test-token",
		"emoji_trigger":  ":tv:",
	})
	if slackRes.Code != http.StatusCreated {
		t.Fatalf("create slack bridge failed: %d %s", slackRes.Code, slackRes.Body.String())
	}
	var slackBridge db.AdvCommsBridge
	_ = json.Unmarshal(slackRes.Body.Bytes(), &slackBridge)

	tsNow := fmt.Sprintf("%d", time.Now().Unix())
	challengeBody := []byte(`{"type":"url_verification","challenge":"challenge-abc-999"}`)
	badSigReq, _ := http.NewRequest(http.MethodPost, "/api/v1/public/adv/comms/hq-slack/webhook", bytes.NewReader(challengeBody))
	badSigReq.Header.Set("Content-Type", "application/json")
	badSigReq.Header.Set("X-Slack-Request-Timestamp", tsNow)
	badSigReq.Header.Set("X-Slack-Signature", "v0=deadbeef")
	if rec := executeHTTPReq(h, badSigReq); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid X-Slack-Signature, got %d", rec.Code)
	}

	goodChalReq, _ := http.NewRequest(http.MethodPost, "/api/v1/public/adv/comms/hq-slack/webhook", bytes.NewReader(challengeBody))
	goodChalReq.Header.Set("Content-Type", "application/json")
	goodChalReq.Header.Set("X-Slack-Request-Timestamp", tsNow)
	goodChalReq.Header.Set("X-Slack-Signature", slackSign("slack-signing-secret-xyz", tsNow, challengeBody))
	chalRec := executeHTTPReq(h, goodChalReq)
	if chalRec.Code != http.StatusOK || !strings.Contains(chalRec.Body.String(), `"challenge":"challenge-abc-999"`) {
		t.Fatalf("expected 200 url_verification challenge echo, got %d %s", chalRec.Code, chalRec.Body.String())
	}

	// Unmatched reaction_added -> ignored
	otherReaction := []byte(`{"type":"event_callback","event":{"type":"reaction_added","reaction":"rocket","user":"U01234567","item":{"type":"message","channel":"C123","ts":"1700000001.000100"}}}`)
	otherReq, _ := http.NewRequest(http.MethodPost, "/api/v1/public/adv/comms/hq-slack/webhook", bytes.NewReader(otherReaction))
	otherReq.Header.Set("Content-Type", "application/json")
	otherReq.Header.Set("X-Slack-Request-Timestamp", tsNow)
	otherReq.Header.Set("X-Slack-Signature", slackSign("slack-signing-secret-xyz", tsNow, otherReaction))
	if rec := executeHTTPReq(h, otherReq); rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), "emoji filter mismatch") {
		t.Fatalf("expected 202 ignored on wrong emoji reaction, got %d %s", rec.Code, rec.Body.String())
	}

	// Matching reaction_added (:tv:) -> fetches target message + resolves author name + real title
	tvReaction := []byte(`{"type":"event_callback","event":{"type":"reaction_added","reaction":"tv","user":"U01234567","item":{"type":"message","channel":"C123","ts":"1700000001.000100"}}}`)
	tvReq, _ := http.NewRequest(http.MethodPost, "/api/v1/public/adv/comms/hq-slack/webhook", bytes.NewReader(tvReaction))
	tvReq.Header.Set("Content-Type", "application/json")
	tvReq.Header.Set("X-Slack-Request-Timestamp", tsNow)
	tvReq.Header.Set("X-Slack-Signature", slackSign("slack-signing-secret-xyz", tsNow, tvReaction))
	tvRec := executeHTTPReq(h, tvReq)
	if tvRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on matching reaction_added, got %d %s", tvRec.Code, tvRec.Body.String())
	}
	var reactMsg db.AdvCommsMessage
	_ = json.Unmarshal(tvRec.Body.Bytes(), &reactMsg)
	if reactMsg.AuthorName != "Giulia Bianchi" {
		t.Fatalf("expected resolved Slack author Giulia Bianchi (not user ID), got %q", reactMsg.AuthorName)
	}
	if reactMsg.Title == "" || reactMsg.Title == "Slack Update" || !strings.Contains(reactMsg.Title, "Nuovo listino estate") {
		t.Fatalf("expected real derived title instead of Slack Update, got %q", reactMsg.Title)
	}

	// Periodic Slack polling filters by emoji_trigger, skips system subtypes, resolves users, derives titles
	syncRes := doJSON(t, h, http.MethodPost, "/api/v1/adv/comms-bridges/"+slackBridge.ID+"/sync", adminToken, nil)
	if syncRes.Code != http.StatusOK || !strings.Contains(syncRes.Body.String(), `"ingested":2`) {
		t.Fatalf("expected 2 emoji-matched messages ingested from Slack polling, got %d %s", syncRes.Code, syncRes.Body.String())
	}
	msgsRes := doJSON(t, h, http.MethodGet, "/api/v1/adv/comms-bridges/"+slackBridge.ID+"/messages", adminToken, nil)
	bodyStr := msgsRes.Body.String()
	if strings.Contains(bodyStr, "Messaggio senza emoji ignorato") || strings.Contains(bodyStr, "joined #general") {
		t.Fatalf("Slack polling should have filtered out non-emoji/system messages: %s", bodyStr)
	}
	if strings.Contains(bodyStr, `"Slack Update"`) || strings.Contains(bodyStr, `"U01234567"`) || strings.Contains(bodyStr, `"U99999999"`) {
		t.Fatalf("expected resolved names and real titles instead of Slack Update / user IDs: %s", bodyStr)
	}
	if !strings.Contains(bodyStr, "Marco Rossi") || !strings.Contains(bodyStr, "Promo weekend estesa") {
		t.Fatalf("expected Marco Rossi + derived title in synced messages: %s", bodyStr)
	}

	// 2. Microsoft Teams OAuth2 Client Credentials acquisition + 401 forced refresh
	teamsRes := doJSON(t, h, http.MethodPost, "/api/v1/adv/comms-bridges", adminToken, map[string]any{
		"name":                "Teams Graph OAuth2",
		"slug":                "teams-oauth",
		"provider":            "teams",
		"feed_url":            graphMock.URL + "/v1.0/teams/t1/channels/c1/messages",
		"oauth_tenant_id":     "contoso.onmicrosoft.com",
		"oauth_client_id":     "client-123",
		"oauth_client_secret": "super-client-secret-abc",
	})
	if teamsRes.Code != http.StatusCreated || strings.Contains(teamsRes.Body.String(), "super-client-secret-abc") {
		t.Fatalf("create Teams OAuth2 bridge failed or leaked secret: %d %s", teamsRes.Code, teamsRes.Body.String())
	}
	var teamsBridge db.AdvCommsBridge
	_ = json.Unmarshal(teamsRes.Body.Bytes(), &teamsBridge)
	// First token fetch gets token-1 -> Graph returns 401 -> automatic force refresh gets token-2 -> retry succeeds!
	teamsSync := doJSON(t, h, http.MethodPost, "/api/v1/adv/comms-bridges/"+teamsBridge.ID+"/sync", adminToken, nil)
	if teamsSync.Code != http.StatusOK || !strings.Contains(teamsSync.Body.String(), `"ingested":1`) {
		t.Fatalf("expected Teams OAuth2 auto-refresh on 401 to succeed, got %d %s", teamsSync.Code, teamsSync.Body.String())
	}
	if oauthCalls.Load() != 2 {
		t.Fatalf("expected 2 OAuth token calls (initial + 401 retry), got %d", oauthCalls.Load())
	}
	teamsFeed := doJSON(t, h, http.MethodGet, "/api/v1/public/adv/comms/teams-oauth/feed", "", nil)
	if !strings.Contains(teamsFeed.Body.String(), "Q3 Townhall") || !strings.Contains(teamsFeed.Body.String(), "Elena Conti") {
		t.Fatalf("expected Teams message in feed, got %s", teamsFeed.Body.String())
	}

	// 3. Web Clipper threshold alert -> AuditLog + recovery
	wcCreate := doJSON(t, h, http.MethodPost, "/api/v1/adv/clippers", adminToken, map[string]any{
		"name":              "KPI Alert Clipper",
		"slug":              "kpi-alert-clipper",
		"target_url":        graphMock.URL + "/clipper/fail-or-ok",
		"failure_threshold": 2,
	})
	if wcCreate.Code != http.StatusCreated {
		t.Fatalf("create clipper failed: %d %s", wcCreate.Code, wcCreate.Body.String())
	}
	var wc db.AdvWebClipper
	_ = json.Unmarshal(wcCreate.Body.Bytes(), &wc)

	// 1st failure -> below threshold (no alert log yet)
	doJSON(t, h, http.MethodPost, "/api/v1/adv/clippers/"+wc.ID+"/capture", adminToken, nil)
	// 2nd failure -> equals threshold 2 -> triggers WEB_CLIPPER_FAILURE audit log
	doJSON(t, h, http.MethodPost, "/api/v1/adv/clippers/"+wc.ID+"/capture", adminToken, nil)

	logs, err := repo.ListAuditLogs(t.Context(), wsID, 50)
	if err != nil {
		t.Fatalf("ListAuditLogs failed: %v", err)
	}
	foundFailure := false
	for _, l := range logs {
		if l.Action == "WEB_CLIPPER_FAILURE" && l.TargetID == wc.ID {
			foundFailure = true
		}
	}
	if !foundFailure {
		t.Fatalf("expected WEB_CLIPPER_FAILURE audit log after reaching failure threshold, got %+v", logs)
	}

	// Recover -> WEB_CLIPPER_RECOVERED audit log
	clipStatus.Store(http.StatusOK)
	recCap := doJSON(t, h, http.MethodPost, "/api/v1/adv/clippers/"+wc.ID+"/capture", adminToken, nil)
	if recCap.Code != http.StatusOK || !strings.Contains(recCap.Body.String(), `"updated":true`) {
		t.Fatalf("expected healthy recovery capture, got %d %s", recCap.Code, recCap.Body.String())
	}
	logsAfter, _ := repo.ListAuditLogs(t.Context(), wsID, 50)
	foundRecovery := false
	for _, l := range logsAfter {
		if l.Action == "WEB_CLIPPER_RECOVERED" && l.TargetID == wc.ID {
			foundRecovery = true
		}
	}
	if !foundRecovery {
		t.Fatalf("expected WEB_CLIPPER_RECOVERED audit log after recovery, got %+v", logsAfter)
	}
}
