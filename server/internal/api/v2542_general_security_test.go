package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func doJSONWithCustomHost(t *testing.T, h http.Handler, method, path, token, host, xfHost, xfProto string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		buf = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, buf)
	req.Host = host
	if xfHost != "" {
		req.Header.Set("X-Forwarded-Host", xfHost)
	}
	if xfProto != "" {
		req.Header.Set("X-Forwarded-Proto", xfProto)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestV2542PasswordResetAndRegistrationRejectHostHeaderPoisoning verifies that unauthenticated
// password-reset and registration-confirmation requests NEVER reflect untrusted Host or
// X-Forwarded-Host headers into outbound emails (preventing account takeover via link poisoning).
func TestV2542PasswordResetAndRegistrationRejectHostHeaderPoisoning(t *testing.T) {
	smtpHost, smtpPort, getEmails := startV250MockSMTP(t)
	t.Setenv("SMTP_HOST", smtpHost)
	t.Setenv("SMTP_PORT", smtpPort)
	t.Setenv("SMTP_FROM", "noreply@whysignage.test")
	t.Setenv("PUBLIC_BASE_URL", "")
	t.Setenv("PUBLIC_ORIGIN", "")
	t.Setenv("CORS_ALLOWED_ORIGINS", "")

	h, _, _ := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	// Enable self-registration so we can verify both password-reset and registration-confirmation links.
	polRec := doJSON(t, h, http.MethodPut, "/api/v1/workspace/auth-policy", adminToken, map[string]any{
		"allow_password_reset":      true,
		"allow_user_registration":   true,
		"registration_default_role": "viewer",
	})
	if polRec.Code != http.StatusOK {
		t.Fatalf("enable auth policy failed: %d %s", polRec.Code, polRec.Body.String())
	}

	// Create two target users (avoiding the per-user password-reset cooldown between subcases).
	for _, u := range []map[string]any{
		{"email": "victim@example.com", "name": "Victim User", "password": "VictimPassword123!", "role": "editor", "locale": "it"},
		{"email": "victim2@example.com", "name": "Victim Two", "password": "VictimPassword123!", "role": "editor", "locale": "en"},
	} {
		uRec := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, u)
		if uRec.Code != http.StatusCreated {
			t.Fatalf("create user failed: %d %s", uRec.Code, uRec.Body.String())
		}
	}

	// 1. PUBLIC_BASE_URL unset + attacker sends Host: attacker.example on password-reset/request.
	rst1 := doJSONWithCustomHost(t, h, http.MethodPost, "/api/v1/auth/password-reset/request", "",
		"attacker.example", "attacker.example", "https", map[string]string{
			"email":  "victim@example.com",
			"locale": "it",
		})
	if rst1.Code != http.StatusOK {
		t.Fatalf("password-reset request 1 failed: %d %s", rst1.Code, rst1.Body.String())
	}
	emails := getEmails()
	if len(emails) != 1 {
		t.Fatalf("expected 1 reset email, got %d", len(emails))
	}
	if strings.Contains(emails[0].Body, "attacker.example") {
		t.Fatalf("SECURITY FAILURE: untrusted Host header poisoned password-reset email:\n%s", emails[0].Body)
	}
	if !strings.Contains(emails[0].Body, "http://localhost:8080/?reset_token=") {
		t.Fatalf("expected safe localhost fallback in reset email when PUBLIC_BASE_URL unset, got:\n%s", emails[0].Body)
	}

	// 2. PUBLIC_BASE_URL unset + attacker sends Host: attacker.example on register/request.
	reg1 := doJSONWithCustomHost(t, h, http.MethodPost, "/api/v1/auth/register/request", "",
		"attacker.example", "attacker.example", "https", map[string]string{
			"email":  "newcomer1@example.com",
			"name":   "Newcomer One",
			"locale": "en",
		})
	if reg1.Code != http.StatusAccepted {
		t.Fatalf("register request 1 failed: %d %s", reg1.Code, reg1.Body.String())
	}
	emails = getEmails()
	if len(emails) != 2 {
		t.Fatalf("expected 2 emails after register request 1, got %d", len(emails))
	}
	if strings.Contains(emails[1].Body, "attacker.example") {
		t.Fatalf("SECURITY FAILURE: untrusted Host header poisoned registration email:\n%s", emails[1].Body)
	}
	if !strings.Contains(emails[1].Body, "http://localhost:8080/?register_token=") {
		t.Fatalf("expected safe localhost fallback in registration email when PUBLIC_BASE_URL unset, got:\n%s", emails[1].Body)
	}

	// 3. PUBLIC_BASE_URL set + attacker still sends Host: attacker.example -> canonical URL MUST win.
	t.Setenv("PUBLIC_BASE_URL", "https://portal.whysignage.example")

	rst2 := doJSONWithCustomHost(t, h, http.MethodPost, "/api/v1/auth/password-reset/request", "",
		"attacker.example", "attacker.example", "http", map[string]string{
			"email":  "victim2@example.com",
			"locale": "en",
		})
	if rst2.Code != http.StatusOK {
		t.Fatalf("password-reset request 2 failed: %d %s", rst2.Code, rst2.Body.String())
	}
	reg2 := doJSONWithCustomHost(t, h, http.MethodPost, "/api/v1/auth/register/request", "",
		"attacker.example", "attacker.example", "http", map[string]string{
			"email":  "newcomer2@example.com",
			"name":   "Newcomer Two",
			"locale": "en",
		})
	if reg2.Code != http.StatusAccepted {
		t.Fatalf("register request 2 failed: %d %s", reg2.Code, reg2.Body.String())
	}
	emails = getEmails()
	if len(emails) != 4 {
		t.Fatalf("expected 4 total emails, got %d", len(emails))
	}
	if strings.Contains(emails[2].Body, "attacker.example") || !strings.Contains(emails[2].Body, "https://portal.whysignage.example/?reset_token=") {
		t.Fatalf("expected canonical PUBLIC_BASE_URL in reset email, got:\n%s", emails[2].Body)
	}
	if strings.Contains(emails[3].Body, "attacker.example") || !strings.Contains(emails[3].Body, "https://portal.whysignage.example/?register_token=") {
		t.Fatalf("expected canonical PUBLIC_BASE_URL in registration email, got:\n%s", emails[3].Body)
	}
}

// TestV2542HumanEditorCannotBypassFourEyesViaHostHeaderOrSelfApproval verifies that:
// 1) Human editor approval notifications NEVER reflect untrusted Host headers into review_url (and emit empty review_url when PUBLIC_BASE_URL is unset);
// 2) When PUBLIC_BASE_URL is configured, review_url strictly uses PUBLIC_BASE_URL;
// 3) Non-admin submitters cannot generate a quick-link or self-approve their own approval request.
func TestV2542HumanEditorCannotBypassFourEyesViaHostHeaderOrSelfApproval(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	t.Setenv("PUBLIC_BASE_URL", "")
	t.Setenv("PUBLIC_ORIGIN", "")
	t.Setenv("CORS_ALLOWED_ORIGINS", "")

	var hookMu sync.Mutex
	var hookPayloads []string
	hookCh := make(chan string, 16)
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		hookMu.Lock()
		hookPayloads = append(hookPayloads, string(raw))
		hookMu.Unlock()
		hookCh <- string(raw)
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	h, repo, ws := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	// Register approval webhook.
	whRec := doJSON(t, h, http.MethodPost, "/api/v1/webhooks", adminToken, map[string]any{
		"name":    "Approvers Hook",
		"url":     hookSrv.URL + "/notify",
		"events":  []string{"approval"},
		"enabled": true,
	})
	if whRec.Code != http.StatusCreated {
		t.Fatalf("create webhook failed: %d %s", whRec.Code, whRec.Body.String())
	}

	// Create a non-admin custom role that has BOTH templates/approvals write AND approvals:review
	// to verify 4-eyes non-self-approval enforcement in addition to Host header protection.
	roleRec := doJSON(t, h, http.MethodPost, "/api/v1/roles", adminToken, map[string]any{
		"name":        "EditorWithReview",
		"permissions": []string{"templates:read", "templates:write", "playlists:read", "playlists:write", "approvals:read", "approvals:create", "approvals:review"},
	})
	if roleRec.Code != http.StatusCreated {
		t.Fatalf("create custom role failed: %d %s", roleRec.Code, roleRec.Body.String())
	}
	var customRole struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(roleRec.Body.Bytes(), &customRole)

	edRec := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, map[string]any{
		"email":          "sneaky-editor@example.com",
		"name":           "Sneaky Editor",
		"password":       "EditorSecret123!",
		"role":           "editor",
		"custom_role_id": customRole.ID,
	})
	if edRec.Code != http.StatusCreated {
		t.Fatalf("create editor failed: %d %s", edRec.Code, edRec.Body.String())
	}
	edLogin := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "sneaky-editor@example.com",
		"password": "EditorSecret123!",
	})
	if edLogin.Code != http.StatusOK {
		t.Fatalf("editor login failed: %d %s", edLogin.Code, edLogin.Body.String())
	}
	var edSession struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(edLogin.Body.Bytes(), &edSession)

	originalPlaylist := &db.Playlist{WorkspaceID: ws.ID, Name: "pl-1"}
	if err := repo.SavePlaylist(t.Context(), originalPlaylist); err != nil {
		t.Fatal(err)
	}
	replacementPlaylist := &db.Playlist{WorkspaceID: ws.ID, Name: "pl-hijack"}
	if err := repo.SavePlaylist(t.Context(), replacementPlaylist); err != nil {
		t.Fatal(err)
	}

	// Create a template with an approval-protected zone.
	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", adminToken, map[string]any{
		"name":   "Protected Main",
		"width":  1920,
		"height": 1080,
		"zones": []protocol.ZoneSpec{
			{ID: "z-main", Name: "Main", X: 0, Y: 0, W: 1, H: 1, ZIndex: 1, PlaylistID: originalPlaylist.ID, ApprovalPolicy: "single"},
		},
	})
	if tplRec.Code != http.StatusCreated {
		t.Fatalf("create template failed: %d %s", tplRec.Code, tplRec.Body.String())
	}
	var tpl db.Template
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	// 1. PUBLIC_BASE_URL unset: editor modifies protected template with Host: evil-editor.example.
	editedZones := append([]protocol.ZoneSpec{}, tpl.Zones...)
	editedZones[0].PlaylistID = replacementPlaylist.ID
	putRec := doJSONWithCustomHost(t, h, http.MethodPut, "/api/v1/templates/"+tpl.ID, edSession.Token,
		"evil-editor.example", "evil-editor.example", "https", map[string]any{
			"name": "Protected Main", "width": 1920, "height": 1080, "zones": editedZones,
		})
	if putRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 pending_approval on protected template edit, got %d %s", putRec.Code, putRec.Body.String())
	}
	var pendResp struct {
		ApprovalRequest db.ApprovalRequest `json:"approval_request"`
	}
	_ = json.Unmarshal(putRec.Body.Bytes(), &pendResp)

	select {
	case p1 := <-hookCh:
		if strings.Contains(p1, "evil-editor.example") || strings.Contains(p1, "token=") {
			t.Fatalf("SECURITY FAILURE: untrusted Host or quick-approval token leaked in template approval notification: %s", p1)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for template approval webhook")
	}

	// 2. Non-admin submitter MUST NOT be able to generate a quick-link or self-approve their own request.
	qlSelf := doJSON(t, h, http.MethodGet, "/api/v1/approvals/"+pendResp.ApprovalRequest.ID+"/quick-link", edSession.Token, nil)
	if qlSelf.Code != http.StatusForbidden {
		t.Fatalf("SECURITY FAILURE: submitter generated self-approval quick-link: %d %s", qlSelf.Code, qlSelf.Body.String())
	}
	revSelf := doJSON(t, h, http.MethodPost, "/api/v1/approvals/"+pendResp.ApprovalRequest.ID+"/review", edSession.Token, map[string]string{
		"decision": "approved",
		"comment":  "self approve attempt",
	})
	if revSelf.Code != http.StatusForbidden {
		t.Fatalf("SECURITY FAILURE: submitter self-approved own request: %d %s", revSelf.Code, revSelf.Body.String())
	}

	// 3. PUBLIC_BASE_URL set: editor calls POST /api/v1/approvals with Host: evil-editor.example ->
	//    notification review_url MUST use PUBLIC_BASE_URL only.
	t.Setenv("PUBLIC_BASE_URL", "https://console.trusted.example")
	apRec := doJSONWithCustomHost(t, h, http.MethodPost, "/api/v1/approvals", edSession.Token,
		"evil-editor.example", "evil-editor.example", "https", map[string]any{
			"resource_type":      "template",
			"resource_id":        tpl.ID,
			"zone_id":            "z-main",
			"policy":             "single",
			"required_approvals": 1,
		})
	if apRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/approvals failed: %d %s", apRec.Code, apRec.Body.String())
	}
	select {
	case p2 := <-hookCh:
		if strings.Contains(p2, "evil-editor.example") {
			t.Fatalf("SECURITY FAILURE: evil-editor.example leaked even with PUBLIC_BASE_URL set: %s", p2)
		}
		if !strings.Contains(p2, "https://console.trusted.example/approvals/quick/") {
			t.Fatalf("expected trusted PUBLIC_BASE_URL review_url in notification, got: %s", p2)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for POST /api/v1/approvals webhook")
	}
}

// TestV2542EmailOTPAtomicParallelAttemptCapAndSubjectRedaction verifies that:
// 1) OTP emails NEVER expose the 6-digit code in the Subject header (lock-screen privacy);
// 2) Parallel verification requests cannot race past max_attempts (5) via atomic DB slot reservation.
func TestV2542EmailOTPAtomicParallelAttemptCapAndSubjectRedaction(t *testing.T) {
	smtpHost, smtpPort, mailCh, stopSMTP := startLocalMockSMTPServer(t)
	defer stopSMTP()

	h, repo, ws := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	putSMTP := doJSON(t, h, http.MethodPut, "/api/v1/notifications/smtp", adminToken, map[string]any{
		"host":      smtpHost,
		"port":      smtpPort,
		"username":  "",
		"password":  "smtp-secret-v2542", //gitleaks:allow
		"from_addr": "WhySignage Security <security@whysignage.local>",
		"to_addrs":  "",
		"enabled":   true,
	})
	if putSMTP.Code != http.StatusOK {
		t.Fatalf("PUT smtp failed: %d %s", putSMTP.Code, putSMTP.Body.String())
	}

	// Create a dedicated user with Email OTP enabled directly so login immediately issues a fresh login_mfa OTP.
	uRec := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, map[string]any{
		"email":    "otp-race@example.com",
		"name":     "OTP Race User",
		"password": "OtpUserPassword123!",
		"role":     "editor",
		"locale":   "it",
	})
	if uRec.Code != http.StatusCreated {
		t.Fatalf("create user failed: %d %s", uRec.Code, uRec.Body.String())
	}
	var createdUser struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(uRec.Body.Bytes(), &createdUser)
	if err := repo.UpsertUserMFASettings(context.Background(), &db.UserMFASettings{
		UserID:          createdUser.ID,
		WorkspaceID:     ws.ID,
		EmailOTPEnabled: true,
	}); err != nil {
		t.Fatalf("enable email OTP setting: %v", err)
	}

	// Trigger password login -> sends login_mfa OTP email.
	loginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "otp-race@example.com",
		"password": "OtpUserPassword123!",
	})
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	var loginResp struct {
		MFARequired bool   `json:"mfa_required"`
		MFAToken    string `json:"mfa_token"`
	}
	_ = json.Unmarshal(loginRec.Body.Bytes(), &loginResp)
	if !loginResp.MFARequired || loginResp.MFAToken == "" {
		t.Fatalf("expected MFA challenge, got: %s", loginRec.Body.String())
	}

	var rawMail string
	select {
	case rawMail = <-mailCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for OTP email")
	}

	// Split headers and body (CRLF CRLF or LF LF).
	sep := "\r\n\r\n"
	parts := strings.SplitN(rawMail, sep, 2)
	if len(parts) != 2 {
		parts = strings.SplitN(rawMail, "\n\n", 2)
	}
	if len(parts) != 2 {
		t.Fatalf("could not parse SMTP headers/body:\n%s", rawMail)
	}
	headers, body := parts[0], parts[1]

	otpRe := regexp.MustCompile(`\b([0-9]{6})\b`)
	m := otpRe.FindStringSubmatch(body)
	if len(m) != 2 {
		t.Fatalf("could not find 6-digit OTP in email body:\n%s", body)
	}
	realCode := m[1]

	// 1. Verify Subject header does NOT contain the 6-digit OTP code.
	var subjectLine string
	for _, line := range strings.Split(headers, "\n") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "subject:") {
			subjectLine = line
			break
		}
	}
	if subjectLine == "" {
		t.Fatalf("missing Subject header in OTP email:\n%s", headers)
	}
	if strings.Contains(subjectLine, realCode) || otpRe.MatchString(subjectLine) {
		t.Fatalf("SECURITY FAILURE: OTP code leaked into email Subject header: %q", subjectLine)
	}

	// 2. Launch 25 concurrent goroutines submitting distinct wrong 6-digit codes simultaneously.
	const parallelAttempts = 25
	startGate := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	var statuses []int
	var wrongCodeMsgs int

	for i := 0; i < parallelAttempts; i++ {
		code := fmt.Sprintf("%06d", i)
		if code == realCode {
			code = fmt.Sprintf("%06d", 999900+i)
		}
		remoteAddr := fmt.Sprintf("198.51.100.%d:12345", i+1)
		wg.Add(1)
		go func(guess, rAddr string) {
			defer wg.Done()
			<-startGate
			b, _ := json.Marshal(map[string]string{
				"mfa_token": loginResp.MFAToken,
				"code":      guess,
			})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/mfa/email-otp/verify", bytes.NewReader(b))
			req.Header.Set("Content-Type", "application/json")
			req.RemoteAddr = rAddr
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			mu.Lock()
			statuses = append(statuses, rec.Code)
			bodyStr := rec.Body.String()
			if strings.Contains(bodyStr, "codice OTP errato") || strings.Contains(bodyStr, "invalidato dopo 5 tentativi") {
				wrongCodeMsgs++
			}
			mu.Unlock()
		}(code, remoteAddr)
	}
	close(startGate)
	wg.Wait()

	for _, st := range statuses {
		if st != http.StatusUnauthorized {
			t.Fatalf("expected 401 for every wrong parallel OTP guess, got %d", st)
		}
	}
	// Strictly at most 5 goroutines may ever pass atomic slot reservation to compare hashes.
	if wrongCodeMsgs > 5 {
		t.Fatalf("SECURITY FAILURE: parallel OTP race allowed %d hash comparisons (max 5)", wrongCodeMsgs)
	}

	// Challenge must now be burned: no active challenge left and even the real OTP code MUST be rejected!
	if _, err := repo.GetLatestActiveOTPChallenge(context.Background(), createdUser.ID, "login_mfa"); err == nil {
		t.Fatalf("SECURITY FAILURE: OTP challenge still active after 25 parallel failed attempts")
	}
	finalRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/mfa/email-otp/verify", "", map[string]string{
		"mfa_token": loginResp.MFAToken,
		"code":      realCode,
	})
	if finalRec.Code != http.StatusUnauthorized {
		t.Fatalf("SECURITY FAILURE: real OTP code succeeded after challenge should be burned: %d %s", finalRec.Code, finalRec.Body.String())
	}
}
