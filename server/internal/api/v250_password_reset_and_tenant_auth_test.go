package api_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/hooks"
)

type v250CapturedEmail struct {
	RcptTo string
	Body   string
}

func startV250MockSMTP(t *testing.T) (host, port string, getEmails func() []v250CapturedEmail) {
	t.Setenv("WS_MAIL_STATE", t.TempDir())
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock smtp: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	var mu sync.Mutex
	var emails []v250CapturedEmail

	go func() {
		for {
			conn, aErr := ln.Accept()
			if aErr != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				_, _ = fmt.Fprint(c, "220 mock-smtp ESMTP\r\n")
				var rcpt string
				var body strings.Builder
				inData := false
				for {
					line, rErr := r.ReadString('\n')
					if rErr != nil {
						return
					}
					if inData {
						if line == ".\r\n" || line == ".\n" {
							inData = false
							mu.Lock()
							emails = append(emails, v250CapturedEmail{RcptTo: rcpt, Body: body.String()})
							mu.Unlock()
							body.Reset()
							_, _ = fmt.Fprint(c, "250 OK\r\n")
							continue
						}
						body.WriteString(line)
						continue
					}
					upper := strings.ToUpper(strings.TrimSpace(line))
					switch {
					case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
						_, _ = fmt.Fprint(c, "250-mock-smtp\r\n250 OK\r\n")
					case strings.HasPrefix(upper, "MAIL FROM:"):
						_, _ = fmt.Fprint(c, "250 OK\r\n")
					case strings.HasPrefix(upper, "RCPT TO:"):
						rcpt = strings.Trim(strings.TrimSpace(line[len("RCPT TO:"):]), "<>")
						_, _ = fmt.Fprint(c, "250 OK\r\n")
					case upper == "DATA":
						inData = true
						_, _ = fmt.Fprint(c, "354 End data with <CR><LF>.<CR><LF>\r\n")
					case upper == "QUIT":
						_, _ = fmt.Fprint(c, "221 Bye\r\n")
						return
					default:
						_, _ = fmt.Fprint(c, "250 OK\r\n")
					}
				}
			}(conn)
		}
	}()

	h, p, _ := net.SplitHostPort(ln.Addr().String())
	return h, p, func() []v250CapturedEmail {
		mu.Lock()
		defer mu.Unlock()
		cp := make([]v250CapturedEmail, len(emails))
		copy(cp, emails)
		return cp
	}
}

func extractQueryTokenFromEmail(body, param string) string {
	re := regexp.MustCompile(param + `=([a-fA-F0-9]{64})`)
	m := re.FindStringSubmatch(body)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

func TestV250PasswordResetSessionRevocationAnd2FAPreservation(t *testing.T) {
	smtpHost, smtpPort, getEmails := startV250MockSMTP(t)
	t.Setenv("SMTP_HOST", smtpHost)
	t.Setenv("SMTP_PORT", smtpPort)
	t.Setenv("SMTP_FROM", "noreply@whysignage.test")

	h, _, _ := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	// 1. /api/v1/auth/status advertises allow_password_reset=true, allow_user_registration=false by default.
	statusRec := doJSON(t, h, http.MethodGet, "/api/v1/auth/status", "", nil)
	if statusRec.Code != http.StatusOK || !strings.Contains(statusRec.Body.String(), `"allow_password_reset":true`) || !strings.Contains(statusRec.Body.String(), `"allow_user_registration":false`) {
		t.Fatalf("unexpected default auth status: %d %s", statusRec.Code, statusRec.Body.String())
	}

	// Create a team member and log them in to obtain a session JWT before reset.
	edRec := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, map[string]any{
		"email":    "mario@example.com",
		"name":     "Mario Rossi",
		"password": "OldPassword123!",
		"role":     "editor",
		"locale":   "it",
	})
	if edRec.Code != http.StatusCreated {
		t.Fatalf("create editor failed: %d %s", edRec.Code, edRec.Body.String())
	}
	var edUser struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(edRec.Body.Bytes(), &edUser)

	oldLogin := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "mario@example.com",
		"password": "OldPassword123!",
	})
	if oldLogin.Code != http.StatusOK {
		t.Fatalf("initial login failed: %d", oldLogin.Code)
	}
	var oldSession struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(oldLogin.Body.Bytes(), &oldSession)

	// Verify old token works prior to reset.
	if mePre := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", oldSession.Token, nil); mePre.Code != http.StatusOK {
		t.Fatalf("expected old token valid before reset, got %d", mePre.Code)
	}

	// Anti-enumeration: unknown email still returns 200 OK and sends 0 emails.
	unknownReq := doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset/request", "", map[string]string{
		"email":  "nobody@example.com",
		"locale": "en",
	})
	if unknownReq.Code != http.StatusOK || len(getEmails()) != 0 {
		t.Fatalf("unexpected unknown email reset behavior: %d emails=%d", unknownReq.Code, len(getEmails()))
	}

	// Valid self-service reset request sends email with single-use 64-hex token.
	reqRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset/request", "", map[string]string{
		"email":  "mario@example.com",
		"locale": "it",
	})
	if reqRec.Code != http.StatusOK {
		t.Fatalf("reset request failed: %d %s", reqRec.Code, reqRec.Body.String())
	}
	emails := getEmails()
	if len(emails) != 1 || emails[0].RcptTo != "mario@example.com" {
		t.Fatalf("expected 1 reset email to mario@example.com, got %+v", emails)
	}
	resetTok := extractQueryTokenFromEmail(emails[0].Body, "reset_token")
	if len(resetTok) != 64 {
		t.Fatalf("missing reset_token in email body:\n%s", emails[0].Body)
	}

	// Confirm reset with new password -> old JWT immediately revoked, replay fails, new password works.
	confRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset/confirm", "", map[string]string{
		"token":        resetTok,
		"new_password": "NewStrongPassword456!",
	})
	if confRec.Code != http.StatusOK || !strings.Contains(confRec.Body.String(), `"token"`) {
		t.Fatalf("reset confirm failed: %d %s", confRec.Code, confRec.Body.String())
	}
	var newSession struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(confRec.Body.Bytes(), &newSession)

	// Old JWT must now be rejected with 401!
	if meOld := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", oldSession.Token, nil); meOld.Code != http.StatusUnauthorized {
		t.Fatalf("expected old JWT revoked (401) after password reset, got %d", meOld.Code)
	}
	// New JWT issued on confirm must be valid.
	if meNew := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", newSession.Token, nil); meNew.Code != http.StatusOK {
		t.Fatalf("expected new JWT valid after password reset, got %d %s", meNew.Code, meNew.Body.String())
	}
	// Replay of reset token must be rejected.
	if replay := doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset/confirm", "", map[string]string{
		"token":        resetTok,
		"new_password": "AnotherPassword789!",
	}); replay.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on replayed reset token, got %d", replay.Code)
	}
	// Old password fails login; new password succeeds.
	if badLogin := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "mario@example.com",
		"password": "OldPassword123!",
	}); badLogin.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with old password, got %d", badLogin.Code)
	}

	// Enable Email OTP 2FA on Mario's account and confirm admin password reset preserves 2FA step-up!
	enBegin := doJSON(t, h, http.MethodPost, "/api/v1/auth/mfa/email-otp/enable/begin", newSession.Token, map[string]string{
		"current_password": "NewStrongPassword456!",
	})
	if enBegin.Code != http.StatusOK {
		t.Fatalf("enable email otp begin failed: %d %s", enBegin.Code, enBegin.Body.String())
	}
	emailsAfterOTP := getEmails()
	otpCode := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(emailsAfterOTP[len(emailsAfterOTP)-1].Body)[1]
	enConf := doJSON(t, h, http.MethodPost, "/api/v1/auth/mfa/email-otp/enable/confirm", newSession.Token, map[string]string{
		"code": otpCode,
	})
	if enConf.Code != http.StatusOK {
		t.Fatalf("enable email otp confirm failed: %d %s", enConf.Code, enConf.Body.String())
	}

	// Admin disables self-service password reset -> public reset sends NO email, while admin-triggered reset still works!
	polDisable := doJSON(t, h, http.MethodPut, "/api/v1/workspace/auth-policy", adminToken, map[string]any{
		"allow_password_reset": false,
	})
	if polDisable.Code != http.StatusOK || !strings.Contains(polDisable.Body.String(), `"allow_password_reset":false`) {
		t.Fatalf("disable password reset policy failed: %d %s", polDisable.Code, polDisable.Body.String())
	}
	statusDisabled := doJSON(t, h, http.MethodGet, "/api/v1/auth/status", "", nil)
	if !strings.Contains(statusDisabled.Body.String(), `"allow_password_reset":false`) {
		t.Fatalf("auth status should reflect allow_password_reset=false: %s", statusDisabled.Body.String())
	}
	beforeCount := len(getEmails())
	_ = doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset/request", "", map[string]string{
		"email": "mario@example.com",
	})
	if len(getEmails()) != beforeCount {
		t.Fatalf("self-service reset sent email even though allow_password_reset=false")
	}

	// Admin-triggered reset still works even when self-service is disabled!
	admSend := doJSON(t, h, http.MethodPost, "/api/v1/users/"+edUser.ID+"/password-reset", adminToken, nil)
	if admSend.Code != http.StatusOK {
		t.Fatalf("admin send password reset failed: %d %s", admSend.Code, admSend.Body.String())
	}
	allEmails := getEmails()
	adminResetTok := extractQueryTokenFromEmail(allEmails[len(allEmails)-1].Body, "reset_token")
	if len(adminResetTok) != 64 {
		t.Fatalf("missing admin reset token")
	}
	// Confirming reset for 2FA-protected user requires MFA step-up (mfa_required=true, no direct session token).
	mfaResetConf := doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset/confirm", "", map[string]string{
		"token":        adminResetTok,
		"new_password": "ThirdStrongPassword789!",
	})
	if mfaResetConf.Code != http.StatusOK || !strings.Contains(mfaResetConf.Body.String(), `"mfa_required":true`) {
		t.Fatalf("expected mfa_required=true preserving 2FA after password reset, got %d %s", mfaResetConf.Code, mfaResetConf.Body.String())
	}
}

func TestV250TenantWhiteLabelRegistrationPolicyAndIsolation(t *testing.T) {
	smtpHost, smtpPort, getEmails := startV250MockSMTP(t)
	t.Setenv("SMTP_HOST", smtpHost)
	t.Setenv("SMTP_PORT", smtpPort)
	t.Setenv("SMTP_FROM", "noreply@whysignage.test")

	secret := strings.Repeat("w", 32)
	policySrv, state := newTestRemotePolicyServer(t, secret)
	policy, err := hooks.NewRemoteWorkspacePolicy(policySrv.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	srv, _, _ := newTestServerInstance(t)
	srv.SetBrandingProvider(policy)
	srv.SetTenantResolver(policy)
	h := srv.Handler()

	// Provision white-label Agency tenant.
	provRec := doJSON(t, h, http.MethodPost, "/internal/workspace-provision", secret, map[string]string{
		"email":          "owner@agency-wl.example",
		"name":           "Agency Owner",
		"workspace_name": "Agency WL",
		"password":       "SecretPass123!",
		"locale":         "it",
	})
	if provRec.Code != http.StatusCreated {
		t.Fatalf("provision failed: %d %s", provRec.Code, provRec.Body.String())
	}
	var provOut struct {
		WorkspaceID string `json:"workspace_id"`
		Token       string `json:"token"`
	}
	_ = json.Unmarshal(provRec.Body.Bytes(), &provOut)

	state.mu.Lock()
	state.active[provOut.WorkspaceID] = true
	state.screens[provOut.WorkspaceID] = 50
	state.planTier[provOut.WorkspaceID] = "enterprise"
	state.brands[provOut.WorkspaceID] = hooks.BrandingInfo{
		BrandName:     "Agenzia Nord Digital",
		PrimaryColor:  "#0ea5e9",
		HidePoweredBy: true,
		Domain:        "schermi.agenzianord.example",
	}
	state.mu.Unlock()

	sig := signDomainHeader(secret, "schermi.agenzianord.example", provOut.WorkspaceID)
	doWL := func(method, path string, body any) *httptest.ResponseRecorder {
		var raw string
		if body != nil {
			b, _ := json.Marshal(body)
			raw = string(b)
		}
		req := httptest.NewRequest(method, path, strings.NewReader(raw))
		req.Host = "schermi.agenzianord.example"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-WhySignage-Domain-Workspace", provOut.WorkspaceID)
		req.Header.Set("X-WhySignage-Domain-Signature", sig)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// Default on white-label domain: registration is OFF (403).
	if regBlocked := doWL(http.MethodPost, "/api/v1/auth/register/request", map[string]string{
		"email": "client1@store.example",
		"name":  "Store Manager",
	}); regBlocked.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when allow_user_registration=false, got %d %s", regBlocked.Code, regBlocked.Body.String())
	}

	// Admin cannot set registration_default_role="admin" (400).
	if badRole := doJSON(t, h, http.MethodPut, "/api/v1/workspace/auth-policy", provOut.Token, map[string]any{
		"allow_user_registration":   true,
		"registration_default_role": "admin",
	}); badRole.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting admin default registration role, got %d", badRole.Code)
	}

	// Admin enables tenant user registration with role="viewer" and disables self-service password reset.
	okPol := doJSON(t, h, http.MethodPut, "/api/v1/workspace/auth-policy", provOut.Token, map[string]any{
		"allow_password_reset":      false,
		"allow_user_registration":   true,
		"registration_default_role": "viewer",
	})
	if okPol.Code != http.StatusOK {
		t.Fatalf("update auth policy failed: %d %s", okPol.Code, okPol.Body.String())
	}

	// Custom domain /api/v1/auth/status reflects allow_password_reset=false, allow_user_registration=true!
	wlStatus := doWL(http.MethodGet, "/api/v1/auth/status", nil)
	if wlStatus.Code != http.StatusOK || !strings.Contains(wlStatus.Body.String(), `"allow_password_reset":false`) || !strings.Contains(wlStatus.Body.String(), `"allow_user_registration":true`) {
		t.Fatalf("unexpected white-label auth status: %d %s", wlStatus.Code, wlStatus.Body.String())
	}

	// Even on shared cloud host (unbound), password reset for owner@agency-wl.example is blocked by tenant policy!
	before := len(getEmails())
	_ = doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset/request", "", map[string]string{
		"email": "owner@agency-wl.example",
	})
	if len(getEmails()) != before {
		t.Fatalf("shared cloud host bypassed tenant allow_password_reset=false policy")
	}

	// Visitor registers on white-label custom domain -> receives white-labeled email pointing to custom domain!
	regReq := doWL(http.MethodPost, "/api/v1/auth/register/request", map[string]string{
		"email":  "client1@store.example",
		"name":   "Store Manager",
		"locale": "it",
	})
	if regReq.Code != http.StatusAccepted {
		t.Fatalf("white-label registration request failed: %d %s", regReq.Code, regReq.Body.String())
	}
	emails := getEmails()
	if len(emails) == 0 {
		t.Fatalf("expected white-label verification email")
	}
	lastEmail := emails[len(emails)-1]
	if !strings.Contains(lastEmail.Body, "Agenzia Nord Digital") || !strings.Contains(lastEmail.Body, "https://schermi.agenzianord.example/?register_token=") {
		t.Fatalf("registration email not white-labeled properly:\n%s", lastEmail.Body)
	}
	regTok := extractQueryTokenFromEmail(lastEmail.Body, "register_token")
	if len(regTok) != 64 {
		t.Fatalf("missing register_token in email:\n%s", lastEmail.Body)
	}

	// Confirm registration -> creates viewer user inside Agency WL workspace!
	regConf := doWL(http.MethodPost, "/api/v1/auth/register/confirm", map[string]string{
		"token":    regTok,
		"password": "StorePassword123!",
	})
	if regConf.Code != http.StatusCreated || !strings.Contains(regConf.Body.String(), `"role":"viewer"`) || !strings.Contains(regConf.Body.String(), provOut.WorkspaceID) {
		t.Fatalf("registration confirm failed: %d %s", regConf.Code, regConf.Body.String())
	}
}
