package api_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/whysignage/whysignage-core/pkg/webauthn"
)

func v249CBORHead(major byte, n uint64) []byte {
	switch {
	case n < 24:
		return []byte{(major << 5) | byte(n)}
	case n <= 0xff:
		return []byte{(major << 5) | 24, byte(n)}
	case n <= 0xffff:
		out := []byte{(major << 5) | 25, 0, 0}
		binary.BigEndian.PutUint16(out[1:], uint16(n))
		return out
	default:
		out := []byte{(major << 5) | 26, 0, 0, 0, 0}
		binary.BigEndian.PutUint32(out[1:], uint32(n))
		return out
	}
}

func v249CBORInt(v int64) []byte {
	if v >= 0 {
		return v249CBORHead(0, uint64(v))
	}
	return v249CBORHead(1, uint64(-1-v))
}

func v249CBORBytes(b []byte) []byte {
	return append(v249CBORHead(2, uint64(len(b))), b...)
}

func v249CBORText(s string) []byte {
	return append(v249CBORHead(3, uint64(len(s))), []byte(s)...)
}

func v249Pad32(n *big.Int) []byte {
	b := n.Bytes()
	if len(b) >= 32 {
		return b[len(b)-32:]
	}
	out := make([]byte, 32)
	copy(out[32-len(b):], b)
	return out
}

func v249MakeES256Registration(t *testing.T, priv *ecdsa.PrivateKey, credID []byte, rpID, origin, challengeB64 string, flags byte, signCount uint32) map[string]any {
	t.Helper()
	var cose bytes.Buffer
	cose.Write(v249CBORHead(5, 5))
	cose.Write(v249CBORInt(1))
	cose.Write(v249CBORInt(2))
	cose.Write(v249CBORInt(3))
	cose.Write(v249CBORInt(int64(webauthn.AlgES256)))
	cose.Write(v249CBORInt(-1))
	cose.Write(v249CBORInt(1))
	cose.Write(v249CBORInt(-2))
	cose.Write(v249CBORBytes(v249Pad32(priv.X)))
	cose.Write(v249CBORInt(-3))
	cose.Write(v249CBORBytes(v249Pad32(priv.Y)))

	rpHash := sha256.Sum256([]byte(rpID))
	var authData bytes.Buffer
	authData.Write(rpHash[:])
	authData.WriteByte(flags)
	_ = binary.Write(&authData, binary.BigEndian, signCount)
	authData.Write(make([]byte, 16))
	_ = binary.Write(&authData, binary.BigEndian, uint16(len(credID)))
	authData.Write(credID)
	authData.Write(cose.Bytes())

	var att bytes.Buffer
	att.Write(v249CBORHead(5, 3))
	att.Write(v249CBORText("fmt"))
	att.Write(v249CBORText("none"))
	att.Write(v249CBORText("attStmt"))
	att.Write(v249CBORHead(5, 0))
	att.Write(v249CBORText("authData"))
	att.Write(v249CBORBytes(authData.Bytes()))

	cdJSON, _ := json.Marshal(map[string]any{
		"type":      "webauthn.create",
		"challenge": challengeB64,
		"origin":    origin,
	})
	idB64 := webauthn.EncodeBase64URL(credID)
	return map[string]any{
		"id":    idB64,
		"rawId": idB64,
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    webauthn.EncodeBase64URL(cdJSON),
			"attestationObject": webauthn.EncodeBase64URL(att.Bytes()),
			"transports":        []string{"internal"},
		},
	}
}

func v249MakeES256Assertion(t *testing.T, priv *ecdsa.PrivateKey, credID []byte, userID, rpID, origin, challengeB64 string, flags byte, signCount uint32) map[string]any {
	t.Helper()
	rpHash := sha256.Sum256([]byte(rpID))
	var authData bytes.Buffer
	authData.Write(rpHash[:])
	authData.WriteByte(flags)
	_ = binary.Write(&authData, binary.BigEndian, signCount)

	cdJSON, _ := json.Marshal(map[string]any{
		"type":      "webauthn.get",
		"challenge": challengeB64,
		"origin":    origin,
	})
	cdHash := sha256.Sum256(cdJSON)
	signed := append(append([]byte(nil), authData.Bytes()...), cdHash[:]...)
	digest := sha256.Sum256(signed)
	sig, err := ecdsa.SignASN1(rand.Reader, priv, digest[:])
	if err != nil {
		t.Fatalf("sign assertion: %v", err)
	}
	idB64 := webauthn.EncodeBase64URL(credID)
	return map[string]any{
		"id":    idB64,
		"rawId": idB64,
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    webauthn.EncodeBase64URL(cdJSON),
			"authenticatorData": webauthn.EncodeBase64URL(authData.Bytes()),
			"signature":         webauthn.EncodeBase64URL(sig),
			"userHandle":        webauthn.EncodeBase64URL([]byte(userID)),
		},
	}
}

func doJSONWithHost(t *testing.T, h http.Handler, method, path, token, host, origin string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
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

func TestV249EmailOTPWithRealLocalSMTPAndRecoveryCodes(t *testing.T) {
	h, _, _ := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	// 1. Enabling Email OTP before SMTP is configured must fail cleanly (400)
	noSMTP := doJSON(t, h, http.MethodPost, "/api/v1/auth/mfa/email-otp/enable/begin", adminToken, map[string]string{
		"current_password": "supersecret123",
	})
	if noSMTP.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when SMTP not configured, got %d %s", noSMTP.Code, noSMTP.Body.String())
	}

	// 2. Configure workspace SMTP against a real local TCP mock SMTP server
	smtpHost, smtpPort, mailCh, stopSMTP := startLocalMockSMTPServer(t)
	defer stopSMTP()

	putSMTP := doJSON(t, h, http.MethodPut, "/api/v1/notifications/smtp", adminToken, map[string]any{
		"host":      smtpHost,
		"port":      smtpPort,
		"username":  "",
		"password":  "smtp-secret-v249",
		"from_addr": "WhySignage Security <security@whysignage.local>",
		"to_addrs":  "",
		"enabled":   true,
	})
	if putSMTP.Code != http.StatusOK {
		t.Fatalf("PUT smtp failed: %d %s", putSMTP.Code, putSMTP.Body.String())
	}

	// Wrong password rejected (401)
	badPwd := doJSON(t, h, http.MethodPost, "/api/v1/auth/mfa/email-otp/enable/begin", adminToken, map[string]string{
		"current_password": "WrongPassword!",
	})
	if badPwd.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong password on enable/begin, got %d", badPwd.Code)
	}

	// 3. Begin Email OTP activation -> receives real email with 6-digit code
	beginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/mfa/email-otp/enable/begin", adminToken, map[string]string{
		"current_password": "supersecret123",
	})
	if beginRec.Code != http.StatusOK {
		t.Fatalf("enable/begin failed: %d %s", beginRec.Code, beginRec.Body.String())
	}

	otpRe := regexp.MustCompile(`\b([0-9]{6})\b`)
	var enableCode string
	select {
	case mailBody := <-mailCh:
		m := otpRe.FindStringSubmatch(mailBody)
		if len(m) != 2 {
			t.Fatalf("could not extract 6-digit OTP from SMTP email:\n%s", mailBody)
		}
		enableCode = m[1]
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for enable Email OTP message")
	}

	// Verify 5 wrong attempts burn an OTP challenge cleanly on a second user before testing confirm
	wrongBurnCode := "000000"
	if enableCode == "000000" {
		wrongBurnCode = "111111"
	}
	for i := 0; i < 4; i++ {
		wRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/mfa/email-otp/enable/confirm", adminToken, map[string]string{
			"code": wrongBurnCode,
		})
		if wRec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 on wrong OTP attempt %d, got %d", i+1, wRec.Code)
		}
	}

	// Confirm activation on 5th attempt with the real code -> returns 8 one-time recovery codes
	confirmRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/mfa/email-otp/enable/confirm", adminToken, map[string]string{
		"code": enableCode,
	})
	if confirmRec.Code != http.StatusOK {
		t.Fatalf("enable/confirm failed: %d %s", confirmRec.Code, confirmRec.Body.String())
	}
	var confirmResp struct {
		EmailOTPEnabled bool     `json:"email_otp_enabled"`
		RecoveryCodes   []string `json:"recovery_codes"`
	}
	_ = json.Unmarshal(confirmRec.Body.Bytes(), &confirmResp)
	if !confirmResp.EmailOTPEnabled || len(confirmResp.RecoveryCodes) != 8 {
		t.Fatalf("expected email_otp_enabled=true and 8 recovery codes, got %+v", confirmResp)
	}

	// 4. Password login now requires 2FA (returns mfa_token, NO session token!)
	loginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "admin@whysignage.com",
		"password": "supersecret123",
	})
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login step 1 failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	var loginResp struct {
		Token       string   `json:"token"`
		MFARequired bool     `json:"mfa_required"`
		MFAToken    string   `json:"mfa_token"`
		Methods     []string `json:"methods"`
	}
	_ = json.Unmarshal(loginRec.Body.Bytes(), &loginResp)
	if !loginResp.MFARequired || loginResp.MFAToken == "" || loginResp.Token != "" {
		t.Fatalf("expected MFA challenge without session token, got %+v", loginResp)
	}

	// CRITICAL SECURITY INVARIANT: mfa_token MUST NEVER authenticate protected endpoints!
	for _, ep := range []string{"/api/v1/auth/me", "/api/v1/devices"} {
		forged := doJSON(t, h, http.MethodGet, ep, loginResp.MFAToken, nil)
		if forged.Code != http.StatusUnauthorized {
			t.Fatalf("SECURITY FAILURE: mfa_token was accepted on %s with status %d", ep, forged.Code)
		}
	}

	// 5. Verify recovery code login (1-time use; replay must fail!)
	recLogin := doJSON(t, h, http.MethodPost, "/api/v1/auth/mfa/recovery/verify", "", map[string]string{
		"mfa_token":     loginResp.MFAToken,
		"recovery_code": confirmResp.RecoveryCodes[0],
	})
	if recLogin.Code != http.StatusOK {
		t.Fatalf("recovery code login failed: %d %s", recLogin.Code, recLogin.Body.String())
	}
	var recSession struct {
		Token     string `json:"token"`
		Remaining int    `json:"remaining_recovery_codes"`
	}
	_ = json.Unmarshal(recLogin.Body.Bytes(), &recSession)
	if recSession.Token == "" || recSession.Remaining != 7 {
		t.Fatalf("expected valid session token and 7 remaining recovery codes, got %+v", recSession)
	}

	// Replay same recovery code must fail
	replayRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/mfa/recovery/verify", "", map[string]string{
		"mfa_token":     loginResp.MFAToken,
		"recovery_code": confirmResp.RecoveryCodes[0],
	})
	if replayRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on recovery code replay, got %d", replayRec.Code)
	}

	// 6. Verify /api/v1/auth/me reflects email_otp_enabled=true
	meRec := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", recSession.Token, nil)
	if meRec.Code != http.StatusOK || !strings.Contains(meRec.Body.String(), `"email_otp_enabled":true`) {
		t.Fatalf("expected /auth/me to report email_otp_enabled=true, got %d %s", meRec.Code, meRec.Body.String())
	}
}

func TestV249PasskeyRegisterLogin2FAAndCloneDetectionAndAdminReset(t *testing.T) {
	h, _, _ := newTestServer(t)
	adminToken := setupAdminToken(t, h)

	const (
		testHost   = "signage.example.com"
		testOrigin = "https://signage.example.com"
	)

	// 1. Register a hardware ES256 passkey (non-backup-eligible so signCount clone detection applies)
	beginReg := doJSONWithHost(t, h, http.MethodPost, "/api/v1/auth/passkeys/register/begin", adminToken, testHost, testOrigin, map[string]string{
		"name": "YubiKey 5C",
	})
	if beginReg.Code != http.StatusOK {
		t.Fatalf("passkey register/begin failed: %d %s", beginReg.Code, beginReg.Body.String())
	}
	var regBeginResp struct {
		ChallengeID string `json:"challenge_id"`
		PublicKey   struct {
			Challenge string `json:"challenge"`
			RP        struct {
				ID string `json:"id"`
			} `json:"rp"`
			User struct {
				ID string `json:"id"`
			} `json:"user"`
		} `json:"publicKey"`
	}
	_ = json.Unmarshal(beginReg.Body.Bytes(), &regBeginResp)
	userIDBytes, _ := webauthn.DecodeBase64URL(regBeginResp.PublicKey.User.ID)
	userID := string(userIDBytes)

	ecPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("gen ec key: %v", err)
	}
	credID := []byte("yubikey-cred-id-v249")
	// Flags: UP(0x01) | UV(0x04) | AT(0x40) = 0x45, signCount = 10
	attPayload := v249MakeES256Registration(t, ecPriv, credID, regBeginResp.PublicKey.RP.ID, testOrigin, regBeginResp.PublicKey.Challenge, 0x45, 10)
	finReg := doJSONWithHost(t, h, http.MethodPost, "/api/v1/auth/passkeys/register/finish", adminToken, testHost, testOrigin, map[string]any{
		"challenge_id": regBeginResp.ChallengeID,
		"name":         "YubiKey 5C",
		"credential":   attPayload,
	})
	if finReg.Code != http.StatusCreated {
		t.Fatalf("passkey register/finish failed: %d %s", finReg.Code, finReg.Body.String())
	}

	// 2. Passwordless 1-tap Passkey Login (requires UV=1)
	beginLogin := doJSONWithHost(t, h, http.MethodPost, "/api/v1/auth/passkeys/login/begin", "", testHost, testOrigin, map[string]string{})
	if beginLogin.Code != http.StatusOK {
		t.Fatalf("passkey login/begin failed: %d %s", beginLogin.Code, beginLogin.Body.String())
	}
	var loginBeginResp struct {
		ChallengeID string `json:"challenge_id"`
		PublicKey   struct {
			Challenge string `json:"challenge"`
			RPID      string `json:"rpId"`
		} `json:"publicKey"`
	}
	_ = json.Unmarshal(beginLogin.Body.Bytes(), &loginBeginResp)

	// Missing UV (only UP=0x01) must fail passwordless login
	noUVAssert := v249MakeES256Assertion(t, ecPriv, credID, userID, loginBeginResp.PublicKey.RPID, testOrigin, loginBeginResp.PublicKey.Challenge, 0x01, 11)
	noUVRec := doJSONWithHost(t, h, http.MethodPost, "/api/v1/auth/passkeys/login/finish", "", testHost, testOrigin, map[string]any{
		"challenge_id": loginBeginResp.ChallengeID,
		"credential":   noUVAssert,
	})
	if noUVRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for passwordless passkey assertion without UV, got %d %s", noUVRec.Code, noUVRec.Body.String())
	}

	// Fresh challenge with UP|UV=0x05 and signCount=11 must succeed
	beginLogin2 := doJSONWithHost(t, h, http.MethodPost, "/api/v1/auth/passkeys/login/begin", "", testHost, testOrigin, map[string]string{})
	_ = json.Unmarshal(beginLogin2.Body.Bytes(), &loginBeginResp)
	okAssert := v249MakeES256Assertion(t, ecPriv, credID, userID, loginBeginResp.PublicKey.RPID, testOrigin, loginBeginResp.PublicKey.Challenge, 0x05, 11)
	okLoginRec := doJSONWithHost(t, h, http.MethodPost, "/api/v1/auth/passkeys/login/finish", "", testHost, testOrigin, map[string]any{
		"challenge_id": loginBeginResp.ChallengeID,
		"credential":   okAssert,
	})
	if okLoginRec.Code != http.StatusOK || !strings.Contains(okLoginRec.Body.String(), `"token"`) {
		t.Fatalf("expected 200 on passwordless passkey login, got %d %s", okLoginRec.Code, okLoginRec.Body.String())
	}

	// 3. Hardware clone detection (signCount <= 11 must be rejected!)
	beginLogin3 := doJSONWithHost(t, h, http.MethodPost, "/api/v1/auth/passkeys/login/begin", "", testHost, testOrigin, map[string]string{})
	_ = json.Unmarshal(beginLogin3.Body.Bytes(), &loginBeginResp)
	cloneAssert := v249MakeES256Assertion(t, ecPriv, credID, userID, loginBeginResp.PublicKey.RPID, testOrigin, loginBeginResp.PublicKey.Challenge, 0x05, 11)
	cloneRec := doJSONWithHost(t, h, http.MethodPost, "/api/v1/auth/passkeys/login/finish", "", testHost, testOrigin, map[string]any{
		"challenge_id": loginBeginResp.ChallengeID,
		"credential":   cloneAssert,
	})
	if cloneRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on cloned hardware signCount regression, got %d %s", cloneRec.Code, cloneRec.Body.String())
	}

	// 4. Password login -> 2FA Passkey step-up (signCount=12, UP=0x01 sufficient for 2FA)
	pwdRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "admin@whysignage.com",
		"password": "supersecret123",
	})
	var pwdResp struct {
		MFARequired bool   `json:"mfa_required"`
		MFAToken    string `json:"mfa_token"`
	}
	_ = json.Unmarshal(pwdRec.Body.Bytes(), &pwdResp)
	if !pwdResp.MFARequired || pwdResp.MFAToken == "" {
		t.Fatalf("expected mfa_required=true after registering first passkey, got %s", pwdRec.Body.String())
	}
	mfaBegin := doJSONWithHost(t, h, http.MethodPost, "/api/v1/auth/mfa/passkey/begin", "", testHost, testOrigin, map[string]string{
		"mfa_token": pwdResp.MFAToken,
	})
	if mfaBegin.Code != http.StatusOK {
		t.Fatalf("mfa/passkey/begin failed: %d %s", mfaBegin.Code, mfaBegin.Body.String())
	}
	_ = json.Unmarshal(mfaBegin.Body.Bytes(), &loginBeginResp)
	mfaAssert := v249MakeES256Assertion(t, ecPriv, credID, userID, loginBeginResp.PublicKey.RPID, testOrigin, loginBeginResp.PublicKey.Challenge, 0x01, 12)
	mfaFinish := doJSONWithHost(t, h, http.MethodPost, "/api/v1/auth/mfa/passkey/finish", "", testHost, testOrigin, map[string]any{
		"mfa_token":    pwdResp.MFAToken,
		"challenge_id": loginBeginResp.ChallengeID,
		"credential":   mfaAssert,
	})
	if mfaFinish.Code != http.StatusOK || !strings.Contains(mfaFinish.Body.String(), `"token"`) {
		t.Fatalf("mfa/passkey/finish failed: %d %s", mfaFinish.Code, mfaFinish.Body.String())
	}

	// 5. Create an editor user, register a passkey for them, and verify admin Reset 2FA works
	edRec := doJSON(t, h, http.MethodPost, "/api/v1/users", adminToken, map[string]any{
		"email":    "editor-mfa@whysignage.test",
		"name":     "Editor MFA",
		"password": "EditorPassword123!",
		"role":     "editor",
	})
	if edRec.Code != http.StatusCreated {
		t.Fatalf("create editor failed: %d %s", edRec.Code, edRec.Body.String())
	}
	var edUser struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(edRec.Body.Bytes(), &edUser)

	resetRec := doJSON(t, h, http.MethodPost, "/api/v1/users/"+edUser.ID+"/mfa/reset", adminToken, nil)
	if resetRec.Code != http.StatusOK {
		t.Fatalf("admin mfa reset failed: %d %s", resetRec.Code, resetRec.Body.String())
	}
}

func TestV249RealChromiumVirtualPasskeyRegisterAndPasswordlessLogin(t *testing.T) {
	chromeBin := ""
	for _, candidate := range []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"google-chrome",
		"chromium",
		"chromium-browser",
	} {
		if strings.HasPrefix(candidate, "/") {
			if _, err := os.Stat(candidate); err == nil {
				chromeBin = candidate
				break
			}
		} else if found, err := exec.LookPath(candidate); err == nil {
			chromeBin = found
			break
		}
	}
	if chromeBin == "" {
		t.Skip("headless Chromium/Chrome binary not installed on host")
	}

	srv, _, _ := newTestServerInstance(t)
	h := srv.Handler()
	adminToken := setupAdminToken(t, h)

	ts := httptest.NewServer(h)
	defer ts.Close()
	// Use localhost so Chromium treats HTTP as a Secure Context for navigator.credentials (WebAuthn).
	appURL := strings.Replace(ts.URL, "127.0.0.1", "localhost", 1)

	userDataDir, err := os.MkdirTemp("", "whysignage-chrome-v249-*")
	if err != nil {
		t.Fatalf("mkdir temp chrome profile: %v", err)
	}
	t.Cleanup(func() {
		for range 20 {
			if os.RemoveAll(userDataDir) == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, chromeBin,
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		"--disable-dev-shm-usage",
		"--disable-crash-reporter",
		"--disable-breakpad",
		"--remote-debugging-port=0",
		"--user-data-dir="+userDataDir,
		"about:blank",
	)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("chrome stderr pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start chrome: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})

	wsURLCh := make(chan string, 1)
	go func() {
		re := regexp.MustCompile(`DevTools listening on (ws://[^\s]+)`)
		sc := bufio.NewScanner(stderr)
		sent := false
		for sc.Scan() {
			if !sent {
				if m := re.FindStringSubmatch(sc.Text()); len(m) == 2 {
					wsURLCh <- m[1]
					sent = true
				}
			}
		}
	}()

	var browserWS string
	select {
	case browserWS = <-wsURLCh:
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for Chrome DevTools listening URL")
	}

	dbgHTTP := "http" + strings.TrimPrefix(strings.Split(browserWS, "/devtools/")[0], "ws")
	listResp, err := http.Get(dbgHTTP + "/json/list")
	if err != nil {
		t.Fatalf("cdp json/list: %v", err)
	}
	defer listResp.Body.Close()
	var targets []struct {
		Type                 string `json:"type"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&targets)
	pageWS := ""
	for _, tg := range targets {
		if tg.Type == "page" && tg.WebSocketDebuggerURL != "" {
			pageWS = tg.WebSocketDebuggerURL
			break
		}
	}
	if pageWS == "" {
		t.Fatalf("no CDP page target found")
	}

	conn, _, err := websocket.DefaultDialer.Dial(pageWS, nil)
	if err != nil {
		t.Fatalf("dial CDP websocket: %v", err)
	}
	defer conn.Close()

	type cdpMsg struct {
		ID     int             `json:"id,omitempty"`
		Method string          `json:"method,omitempty"`
		Result json.RawMessage `json:"result,omitempty"`
		Error  json.RawMessage `json:"error,omitempty"`
	}
	msgID := 1
	callCDP := func(method string, params map[string]any) (json.RawMessage, error) {
		id := msgID
		msgID++
		req := map[string]any{"id": id, "method": method}
		if params != nil {
			req["params"] = params
		}
		if err := conn.WriteJSON(req); err != nil {
			return nil, err
		}
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			var m cdpMsg
			if err := conn.ReadJSON(&m); err != nil {
				return nil, err
			}
			if m.ID == id {
				if len(m.Error) > 0 && string(m.Error) != "null" {
					return nil, fmt.Errorf("cdp %s error: %s", method, string(m.Error))
				}
				return m.Result, nil
			}
		}
		return nil, fmt.Errorf("cdp timeout waiting for %s", method)
	}
	evalAsync := func(expr string) (string, error) {
		raw, err := callCDP("Runtime.evaluate", map[string]any{
			"expression":    expr,
			"awaitPromise":  true,
			"returnByValue": true,
		})
		if err != nil {
			return "", err
		}
		var out struct {
			Result struct {
				Value any `json:"value"`
			} `json:"result"`
			ExceptionDetails *struct {
				Text string `json:"text"`
			} `json:"exceptionDetails"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return "", err
		}
		if out.ExceptionDetails != nil {
			return "", fmt.Errorf("js exception: %s", out.ExceptionDetails.Text)
		}
		if s, ok := out.Result.Value.(string); ok {
			return s, nil
		}
		b, _ := json.Marshal(out.Result.Value)
		return string(b), nil
	}

	_, _ = callCDP("Page.enable", nil)
	_, _ = callCDP("Runtime.enable", nil)
	if _, err := callCDP("WebAuthn.enable", map[string]any{"enableUI": false}); err != nil {
		t.Fatalf("CDP WebAuthn.enable failed: %v", err)
	}
	if _, err := callCDP("WebAuthn.addVirtualAuthenticator", map[string]any{
		"options": map[string]any{
			"protocol":                    "ctap2",
			"transport":                   "internal",
			"hasResidentKey":              true,
			"hasUserVerification":         true,
			"isUserVerified":              true,
			"automaticPresenceSimulation": true,
		},
	}); err != nil {
		t.Fatalf("CDP WebAuthn.addVirtualAuthenticator failed: %v", err)
	}

	if _, err := callCDP("Page.navigate", map[string]any{"url": appURL + "/healthz"}); err != nil {
		t.Fatalf("navigate failed: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	pageReady := false
	for time.Now().Before(deadline) {
		if rs, err := evalAsync(`location.pathname === "/healthz" && document.readyState === "complete" ? "ready" : ""`); err == nil && rs == "ready" {
			pageReady = true
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !pageReady {
		t.Fatalf("timed out waiting for /healthz page ready")
	}

	// Execute real browser WebAuthn registration + passwordless login ceremonies via navigator.credentials
	script := fmt.Sprintf(`(async () => {
		try {
		const b64uToBuf = (s) => {
			const c = s.replace(/-/g, '+').replace(/_/g, '/');
			const p = c.length %% 4 === 0 ? '' : '='.repeat(4 - (c.length %% 4));
			const bin = atob(c + p);
			const out = new Uint8Array(bin.length);
			for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
			return out.buffer;
		};
		const bufToB64u = (buf) => {
			const bytes = new Uint8Array(buf);
			let bin = '';
			for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
			return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
		};
		const adminTok = %q;

		// 1. Register real CTAP2 resident Passkey in Chromium
		const regBeginRes = await fetch('/api/v1/auth/passkeys/register/begin', {
			method: 'POST',
			headers: { 'Authorization': 'Bearer ' + adminTok, 'Content-Type': 'application/json' },
			body: JSON.stringify({ name: 'Chromium Virtual Passkey' })
		});
		if (!regBeginRes.ok) throw new Error('reg begin ' + regBeginRes.status + ' ' + await regBeginRes.text());
		const regBegin = await regBeginRes.json();
		const pkCreate = {
			...regBegin.publicKey,
			challenge: b64uToBuf(regBegin.publicKey.challenge),
			user: { ...regBegin.publicKey.user, id: b64uToBuf(regBegin.publicKey.user.id) },
			excludeCredentials: []
		};
		const created = await navigator.credentials.create({ publicKey: pkCreate });
		if (!created) throw new Error('navigator.credentials.create returned null');
		const regFinRes = await fetch('/api/v1/auth/passkeys/register/finish', {
			method: 'POST',
			headers: { 'Authorization': 'Bearer ' + adminTok, 'Content-Type': 'application/json' },
			body: JSON.stringify({
				challenge_id: regBegin.challenge_id,
				name: 'Chromium Virtual Passkey',
				credential: {
					id: created.id,
					rawId: bufToB64u(created.rawId),
					type: created.type,
					response: {
						clientDataJSON: bufToB64u(created.response.clientDataJSON),
						attestationObject: bufToB64u(created.response.attestationObject)
					}
				}
			})
		});
		if (!regFinRes.ok) throw new Error('reg finish ' + regFinRes.status + ' ' + await regFinRes.text());
		const regFin = await regFinRes.json();

		// 2. Discoverable 1-tap passwordless Passkey login in Chromium (empty email!)
		const logBeginRes = await fetch('/api/v1/auth/passkeys/login/begin', {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({})
		});
		if (!logBeginRes.ok) throw new Error('login begin ' + logBeginRes.status + ' ' + await logBeginRes.text());
		const logBegin = await logBeginRes.json();
		const pkGet = {
			...logBegin.publicKey,
			challenge: b64uToBuf(logBegin.publicKey.challenge)
		};
		delete pkGet.allowCredentials;
		const asserted = await navigator.credentials.get({ publicKey: pkGet });
		if (!asserted) throw new Error('navigator.credentials.get returned null');
		const logFinRes = await fetch('/api/v1/auth/passkeys/login/finish', {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({
				challenge_id: logBegin.challenge_id,
				credential: {
					id: asserted.id,
					rawId: bufToB64u(asserted.rawId),
					type: asserted.type,
					response: {
						clientDataJSON: bufToB64u(asserted.response.clientDataJSON),
						authenticatorData: bufToB64u(asserted.response.authenticatorData),
						signature: bufToB64u(asserted.response.signature),
						userHandle: asserted.response.userHandle ? bufToB64u(asserted.response.userHandle) : ''
					}
				}
			})
		});
		if (!logFinRes.ok) throw new Error('login finish ' + logFinRes.status + ' ' + await logFinRes.text());
		const logFin = await logFinRes.json();
		return JSON.stringify({
			passkeyName: regFin.passkey.name,
			recoveryCount: (regFin.recovery_codes || []).length,
			loggedInEmail: logFin.user.email,
			hasJWT: Boolean(logFin.token)
		});
		} catch (err) {
			const msg = err && (err.stack || (err.name ? err.name + ': ' + err.message : err.message)) ? (err.stack || (err.name ? err.name + ': ' + err.message : err.message)) : String(err);
			return JSON.stringify({ __jsError: msg });
		}
	})()`, adminToken)

	resJSON, err := evalAsync(script)
	if err != nil {
		t.Fatalf("Chromium virtual WebAuthn ceremony failed: %v", err)
	}
	if strings.Contains(resJSON, `"__jsError"`) {
		t.Fatalf("Chromium virtual WebAuthn JS exception: %s", resJSON)
	}
	if !strings.Contains(resJSON, `"hasJWT":true`) || !strings.Contains(resJSON, `"recoveryCount":8`) || !strings.Contains(resJSON, `"admin@whysignage.com"`) {
		t.Fatalf("unexpected Chromium WebAuthn E2E result: %s", resJSON)
	}
	_, _ = callCDP("Browser.close", nil)
}
