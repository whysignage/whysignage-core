package api_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/hooks"
	"github.com/whysignage/whysignage-core/pkg/version"
)

func buildV253PluginZip(t *testing.T, id, ver, minCore string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	man := map[string]any{
		"id":               id,
		"name":             "Plugin " + id,
		"version":          ver,
		"description":      "Version guard test plugin",
		"author":           "WhySignage",
		"license":          "MIT",
		"min_core_version": minCore,
		"permissions":      []string{},
		"layers": map[string]any{
			"client_widget": map[string]any{
				"entrypoint":     "widget/index.html",
				"offline_bundle": true,
				"sdk_version":    "2.32.0",
			},
		},
	}
	manRaw, _ := json.Marshal(man)
	fw, _ := zw.Create("plugin.json")
	_, _ = fw.Write(manRaw)
	w2, _ := zw.Create("widget/index.html")
	_, _ = w2.Write([]byte("<html><body>ok</body></html>"))
	_ = zw.Close()
	return buf.Bytes()
}

func doV253UploadOTA(t *testing.T, h http.Handler, token, ver, osType, arch, minCore string, urgent bool) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("channel", "stable")
	_ = mw.WriteField("version", ver)
	_ = mw.WriteField("os_type", osType)
	_ = mw.WriteField("arch", arch)
	if minCore != "" {
		_ = mw.WriteField("min_core_version", minCore)
	}
	if urgent {
		_ = mw.WriteField("urgent", "true")
	}
	fw, _ := mw.CreateFormFile("file", "player.bin")
	_, _ = fw.Write([]byte("player-binary-" + ver))
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ota/releases", &buf)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestV253RBACMatrixAndCloudMultiTenantServerUpdateIsolation(t *testing.T) {
	srv, h, _, ws, superToken := newV252TestServer(t)

	// Provision roles & users in ws-default: admin, tech_operator, editor, viewer, plus custom devices-only role (devices.write WITHOUT ota.manage)
	createUserAndLogin := func(email, roleSlug, roleID string) string {
		payload := map[string]any{
			"email":    email,
			"name":     email,
			"password": "Password123!",
			"role":     roleSlug,
		}
		if roleID != "" {
			payload["role_id"] = roleID
		}
		cr := doJSON(t, h, http.MethodPost, "/api/v1/users", superToken, payload)
		if cr.Code != http.StatusCreated {
			t.Fatalf("create user %s failed: %d %s", email, cr.Code, cr.Body.String())
		}
		lg := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
			"email":    email,
			"password": "Password123!",
		})
		if lg.Code != http.StatusOK {
			t.Fatalf("login %s failed: %d %s", email, lg.Code, lg.Body.String())
		}
		var out struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(lg.Body.Bytes(), &out)
		return out.Token
	}

	adminTok := createUserAndLogin("admin@corp.test", "admin", "")
	techTok := createUserAndLogin("tech@corp.test", "tech_operator", "")
	viewerTok := createUserAndLogin("viewer@corp.test", "viewer", "")

	// Custom role with devices.write ONLY (no ota.manage)
	customRoleRec := doJSON(t, h, http.MethodPost, "/api/v1/roles", superToken, map[string]any{
		"name":        "Store Manager",
		"permissions": []string{"devices.read", "devices.write"},
	})
	if customRoleRec.Code != http.StatusCreated {
		t.Fatalf("create custom role: %d %s", customRoleRec.Code, customRoleRec.Body.String())
	}
	var customRole struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(customRoleRec.Body.Bytes(), &customRole)
	storeMgrTok := createUserAndLogin("store@corp.test", "store_manager", customRole.ID)

	// Pair a device so we can test check_ota & ota_channel permission enforcement
	devID, _ := pairAndApproveV252Device(t, h, ws, superToken, "Lobby Display", "linux")

	// 1. Self-hosted mode: super_admin and admin CAN access server-status; tech_operator & viewer CANNOT (403)
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/system/updates/server-status", superToken, nil); rec.Code != http.StatusOK {
		t.Fatalf("super_admin self-hosted server-status expected 200, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/system/updates/server-status", adminTok, nil); rec.Code != http.StatusOK {
		t.Fatalf("admin self-hosted server-status expected 200, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/system/updates/server-status", techTok, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("tech_operator server-status expected 403, got %d", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/system/updates/server-status", viewerTok, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer server-status expected 403, got %d", rec.Code)
	}

	// 2. Store manager with devices.write but WITHOUT ota.manage CANNOT trigger check_ota or change ota_channel
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+devID+"/command", storeMgrTok, map[string]any{"action": "check_ota"}); rec.Code != http.StatusForbidden {
		t.Fatalf("storeMgr check_ota expected 403, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/devices/bulk", storeMgrTok, map[string]any{"device_ids": []string{devID}, "action": "check_ota"}); rec.Code != http.StatusForbidden {
		t.Fatalf("storeMgr bulk check_ota expected 403, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPatch, "/api/v1/devices/"+devID+"/location", storeMgrTok, map[string]any{"ota_channel": "beta"}); rec.Code != http.StatusForbidden {
		t.Fatalf("storeMgr ota_channel change expected 403, got %d %s", rec.Code, rec.Body.String())
	}
	// tech_operator WITH ota.manage CAN trigger check_ota
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+devID+"/command", techTok, map[string]any{"action": "check_ota"}); rec.Code != http.StatusAccepted {
		t.Fatalf("tech_operator check_ota expected 202, got %d %s", rec.Code, rec.Body.String())
	}
	// tech_operator WITHOUT plugins.manage CANNOT install plugins
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", techTok, map[string]string{"plugin_id": "com.whysignage.wayfinder"}); rec.Code != http.StatusForbidden {
		t.Fatalf("tech_operator plugin install expected 403, got %d", rec.Code)
	}

	// 3. Cloud Multi-Tenant Isolation: enable WHYSIGNAGE_DEPLOYMENT_MODE=cloud and provision a customer workspace via internal provisioning
	t.Setenv("WHYSIGNAGE_DEPLOYMENT_MODE", "cloud")
	secret := "0123456789abcdef0123456789abcdef01234567"
	policySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"writable": true, "phase": "active", "plan": "agency", "limits": map[string]any{"devices": 50, "users": 50},
		})
	}))
	defer policySrv.Close()
	rwp, err := hooks.NewRemoteWorkspacePolicy(policySrv.URL, secret)
	if err != nil {
		t.Fatalf("NewRemoteWorkspacePolicy: %v", err)
	}
	srv.SetTenantResolver(rwp)

	provReq := httptest.NewRequest(http.MethodPost, "/internal/workspace-provision", strings.NewReader(`{"email":"tenant@agency.test","name":"Agency Owner","workspace_name":"Agency Inc","password":"Password123!","locale":"it"}`))
	provReq.Header.Set("Authorization", "Bearer "+secret)
	provReq.Header.Set("Content-Type", "application/json")
	provRec := httptest.NewRecorder()
	h.ServeHTTP(provRec, provReq)
	if provRec.Code != http.StatusCreated {
		t.Fatalf("provision customer workspace failed: %d %s", provRec.Code, provRec.Body.String())
	}
	var provOut struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(provRec.Body.Bytes(), &provOut)

	// Customer tenant admin MUST receive 403 on server-status and apply-server in Cloud mode!
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/system/updates/server-status", provOut.Token, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("cloud customer admin server-status expected 403, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/system/updates/apply-server", provOut.Token, map[string]any{}); rec.Code != http.StatusForbidden {
		t.Fatalf("cloud customer admin apply-server expected 403, got %d %s", rec.Code, rec.Body.String())
	}
	// Even ws-default ordinary admin (not super_admin) gets 403 in Cloud mode; ONLY ws-default super_admin gets 200!
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/system/updates/server-status", adminTok, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("cloud non-super_admin server-status expected 403, got %d", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/system/updates/server-status", superToken, nil); rec.Code != http.StatusOK {
		t.Fatalf("cloud platform super_admin server-status expected 200, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestV253SelfHostedBinarySelfUpdateChecksumAndBackup(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	srv, h, _, _, superToken := newV252TestServer(t)

	tmpDir := t.TempDir()
	fakeBin := filepath.Join(tmpDir, "whysignage-server")
	if err := os.WriteFile(fakeBin, []byte("old-binary-v2.52.0"), 0o755); err != nil {
		t.Fatalf("write fakeBin: %v", err)
	}
	var restarted atomic.Int32
	srv.SetServerUpdateHooks(fakeBin, func() { restarted.Add(1) })

	newPayload := []byte("new-binary-v2.99.0")
	sum := sha256.Sum256(newPayload)
	goodSHA := hex.EncodeToString(sum[:])

	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	binName := fmt.Sprintf("whysignage-server-%s-%s%s", runtime.GOOS, runtime.GOARCH, ext)
	serveTampered := false
	var ghSrv *httptest.Server
	ghSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/whysignage/whysignage-core/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v2.99.0",
				"assets": []map[string]any{
					{"name": binName, "browser_download_url": ghSrv.URL + "/dl/" + binName},
					{"name": "SHA256SUMS.txt", "browser_download_url": ghSrv.URL + "/dl/SHA256SUMS.txt"},
				},
			})
		case "/dl/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  %s\n", goodSHA, binName)
		case "/dl/" + binName:
			if serveTampered {
				_, _ = w.Write([]byte("tampered-bytes"))
			} else {
				_, _ = w.Write(newPayload)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghSrv.Close()
	srv.SetUpstreamUpdateURLs(ghSrv.URL, "")

	// 1. Tampered binary MUST be rejected with 422 without touching original binary or restarting
	serveTampered = true
	badRec := doJSON(t, h, http.MethodPost, "/api/v1/system/updates/apply-server", superToken, map[string]any{})
	if badRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("tampered apply-server expected 422, got %d %s", badRec.Code, badRec.Body.String())
	}
	if restarted.Load() != 0 {
		t.Fatalf("restart hook must not fire on checksum mismatch")
	}
	if cur, _ := os.ReadFile(fakeBin); string(cur) != "old-binary-v2.52.0" {
		t.Fatalf("binary modified on checksum mismatch: %q", string(cur))
	}

	// 2. Verified binary MUST swap atomically, keep .prev backup, and trigger restart callback
	serveTampered = false
	okRec := doJSON(t, h, http.MethodPost, "/api/v1/system/updates/apply-server", superToken, map[string]any{})
	if okRec.Code != http.StatusAccepted {
		t.Fatalf("verified apply-server expected 202, got %d %s", okRec.Code, okRec.Body.String())
	}
	if restarted.Load() != 1 {
		t.Fatalf("expected restart callback called once, got %d", restarted.Load())
	}
	if cur, _ := os.ReadFile(fakeBin); string(cur) != string(newPayload) {
		t.Fatalf("expected updated binary on disk, got %q", string(cur))
	}
	if prev, _ := os.ReadFile(fakeBin + ".prev"); string(prev) != "old-binary-v2.52.0" {
		t.Fatalf("expected .prev backup preserved, got %q", string(prev))
	}
}

func TestV253UserRegistrationApprovalAndConfigurableAlerts(t *testing.T) {
	smtpHost, smtpPort, getEmails := startV250MockSMTP(t)
	t.Setenv("SMTP_HOST", smtpHost)
	t.Setenv("SMTP_PORT", smtpPort)
	t.Setenv("SMTP_FROM", "noreply@whysignage.test")
	_, h, _, _, adminToken := newV252TestServer(t)

	// Enable self-registration + require_user_approval + notify admins AND custom security officer
	polRec := doJSON(t, h, http.MethodPut, "/api/v1/workspace/auth-policy", adminToken, map[string]any{
		"allow_password_reset":       true,
		"allow_user_registration":    true,
		"registration_default_role":  "viewer",
		"require_user_approval":      true,
		"registration_notify_mode":   "admins_and_custom",
		"registration_notify_emails": "security-officer@corp.test",
	})
	if polRec.Code != http.StatusOK {
		t.Fatalf("update auth-policy failed: %d %s", polRec.Code, polRec.Body.String())
	}

	// 1. New user requests registration
	reqRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/register/request", "", map[string]string{
		"email":  "newcomer@corp.test",
		"name":   "Mario Rossi",
		"locale": "it",
	})
	if reqRec.Code != http.StatusAccepted {
		t.Fatalf("register/request expected 202, got %d %s", reqRec.Code, reqRec.Body.String())
	}
	emails := getEmails()
	if len(emails) == 0 {
		t.Fatalf("expected verification email sent")
	}
	tokMatch := regexp.MustCompile(`register_token=([a-f0-9]+)`).FindStringSubmatch(emails[len(emails)-1].Body)
	if len(tokMatch) < 2 {
		t.Fatalf("could not extract register_token from email body: %s", emails[len(emails)-1].Body)
	}

	// 2. User confirms email -> must return 202 pending_approval (NO JWT!) and email admin + security-officer
	confRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/register/confirm", "", map[string]string{
		"token":    tokMatch[1],
		"password": "StrongPassword123!",
	})
	if confRec.Code != http.StatusAccepted {
		t.Fatalf("register/confirm with approval required expected 202, got %d %s", confRec.Code, confRec.Body.String())
	}
	var confOut struct {
		PendingApproval bool   `json:"pending_approval"`
		Token           string `json:"token"`
	}
	_ = json.Unmarshal(confRec.Body.Bytes(), &confOut)
	if !confOut.PendingApproval || confOut.Token != "" {
		t.Fatalf("expected pending_approval=true and empty token, got %+v", confOut)
	}

	allEmails := getEmails()
	var notifiedCustom, notifiedAdmin bool
	for _, em := range allEmails {
		if strings.EqualFold(em.RcptTo, "security-officer@corp.test") {
			notifiedCustom = true
		}
		if strings.EqualFold(em.RcptTo, "admin@whysignage.com") {
			notifiedAdmin = true
		}
	}
	if !notifiedCustom || !notifiedAdmin {
		t.Fatalf("expected both admin and custom recipient notified, got admin=%v custom=%v (emails=%+v)", notifiedAdmin, notifiedCustom, allEmails)
	}

	// 3. Login MUST fail with 403 user_pending_approval while pending
	loginPending := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "newcomer@corp.test",
		"password": "StrongPassword123!",
	})
	if loginPending.Code != http.StatusForbidden || !strings.Contains(loginPending.Body.String(), "user_pending_approval") {
		t.Fatalf("expected 403 user_pending_approval, got %d %s", loginPending.Code, loginPending.Body.String())
	}

	// Find pending user ID via GET /api/v1/users
	usersRec := doJSON(t, h, http.MethodGet, "/api/v1/users", adminToken, nil)
	var users []struct {
		ID             string `json:"id"`
		Email          string `json:"email"`
		ApprovalStatus string `json:"approval_status"`
	}
	_ = json.Unmarshal(usersRec.Body.Bytes(), &users)
	var newcomerID string
	for _, u := range users {
		if u.Email == "newcomer@corp.test" {
			if u.ApprovalStatus != "pending" {
				t.Fatalf("expected approval_status=pending, got %q", u.ApprovalStatus)
			}
			newcomerID = u.ID
		}
	}
	if newcomerID == "" {
		t.Fatalf("newcomer user not listed")
	}

	// 4. Admin approves user -> activation email sent and login succeeds!
	appRec := doJSON(t, h, http.MethodPost, "/api/v1/users/"+newcomerID+"/approve", adminToken, nil)
	if appRec.Code != http.StatusOK {
		t.Fatalf("approve user failed: %d %s", appRec.Code, appRec.Body.String())
	}
	loginOK := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "newcomer@corp.test",
		"password": "StrongPassword123!",
	})
	if loginOK.Code != http.StatusOK {
		t.Fatalf("login after approval expected 200, got %d %s", loginOK.Code, loginOK.Body.String())
	}

	// 5. Reject revokes access cleanly
	rejRec := doJSON(t, h, http.MethodPost, "/api/v1/users/"+newcomerID+"/reject", adminToken, nil)
	if rejRec.Code != http.StatusOK {
		t.Fatalf("reject user failed: %d %s", rejRec.Code, rejRec.Body.String())
	}
	loginRej := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "newcomer@corp.test",
		"password": "StrongPassword123!",
	})
	if loginRej.Code != http.StatusForbidden || !strings.Contains(loginRej.Body.String(), "user_registration_rejected") {
		t.Fatalf("expected 403 user_registration_rejected, got %d %s", loginRej.Code, loginRej.Body.String())
	}
}

func TestV253UrgentUpdateAlertsAndDeduplication(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	smtpHost, smtpPort, getEmails := startV250MockSMTP(t)
	t.Setenv("SMTP_HOST", smtpHost)
	t.Setenv("SMTP_PORT", smtpPort)
	t.Setenv("SMTP_FROM", "noreply@whysignage.test")
	srv, h, _, _, superToken := newV252TestServer(t)

	// Configure Update Manager alert settings
	cfgRec := doJSON(t, h, http.MethodPut, "/api/v1/updates/alert-config", superToken, map[string]any{
		"enabled":       true,
		"only_urgent":   true,
		"notify_mode":   "update_managers_and_custom",
		"notify_emails": "ops-manager@corp.test",
	})
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("save alert-config failed: %d %s", cfgRec.Code, cfgRec.Body.String())
	}

	var ghSrv *httptest.Server
	ghSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/whysignage/whysignage-core/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v2.99.1",
				"name":     "[SECURITY] Critical Hotfix CVE-2026-9999",
				"html_url": "https://github.com/whysignage/whysignage-core/releases/tag/v2.99.1",
				"body":     "Urgent security patch for CVE-2026-9999.",
				"assets":   []any{},
			})
		case "/repos/whysignage/whysignage-player/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v2.40.0",
				"name":     "Player v2.40.0",
				"body":     "Routine update",
				"assets": []map[string]any{
					{"name": "release-metadata.json", "browser_download_url": ghSrv.URL + "/meta-player.json"},
				},
			})
		case "/meta-player.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"component":        "whysignage-player",
				"version":          "2.40.0",
				"min_core_version": "2.99.0",
				"urgent":           false,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghSrv.Close()
	srv.SetUpstreamUpdateURLs(ghSrv.URL, "")

	// First check dispatches urgent alert email to ops-manager@corp.test and admin@whysignage.local
	c1 := doJSON(t, h, http.MethodPost, "/api/v1/system/updates/check", superToken, nil)
	if c1.Code != http.StatusOK {
		t.Fatalf("check updates failed: %d %s", c1.Code, c1.Body.String())
	}
	emailsAfterFirst := getEmails()
	var opsAlertFound bool
	for _, em := range emailsAfterFirst {
		if strings.EqualFold(em.RcptTo, "ops-manager@corp.test") && strings.Contains(em.Body, "2.99.1") {
			opsAlertFound = true
		}
	}
	if !opsAlertFound {
		t.Fatalf("expected urgent update email sent to ops-manager@corp.test, got %+v", emailsAfterFirst)
	}

	// Second check MUST be deduplicated (zero duplicate emails sent!)
	countBefore := len(emailsAfterFirst)
	_ = doJSON(t, h, http.MethodPost, "/api/v1/system/updates/check", superToken, nil)
	if len(getEmails()) != countBefore {
		t.Fatalf("expected deduplicated alerts (no duplicate emails), before=%d after=%d", countBefore, len(getEmails()))
	}
}

func TestV253MinCoreVersionGuardsForPluginsAndPlayers(t *testing.T) {
	_, h, _, ws, adminToken := newV252TestServer(t)

	// 1. Plugin zip requiring min_core_version 9.9.9 MUST be rejected with 409 core_version_too_old
	incompatZip := buildV253PluginZip(t, "com.acme.future-plugin", "1.0.0", "9.9.9")
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "future.zip")
	_, _ = fw.Write(incompatZip)
	_ = mw.Close()
	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/upload-zip", &mp)
	upReq.Header.Set("Authorization", "Bearer "+adminToken)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusConflict || !strings.Contains(upRec.Body.String(), "core_version_too_old") {
		t.Fatalf("incompatible plugin zip expected 409 core_version_too_old, got %d %s", upRec.Code, upRec.Body.String())
	}

	// 2. Plugin install via manifest with min_core_version 9.9.9 MUST also be rejected
	instRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/install", adminToken, map[string]any{
		"manifest": map[string]any{
			"id":               "com.acme.future2",
			"name":             "Future 2",
			"version":          "1.0.0",
			"description":      "Requires future core",
			"author":           "Acme",
			"license":          "MIT",
			"min_core_version": "9.9.9",
			"permissions":      []string{},
			"layers": map[string]any{
				"client_widget": map[string]any{"entrypoint": "widget/index.html", "offline_bundle": true, "sdk_version": "2.32.0"},
			},
		},
	})
	if instRec.Code != http.StatusConflict || !strings.Contains(instRec.Body.String(), "core_version_too_old") {
		t.Fatalf("incompatible plugin install expected 409 core_version_too_old, got %d %s", instRec.Code, instRec.Body.String())
	}

	// 3. Staged plugin update requiring min_core_version 9.9.9 MUST be rejected
	stageRec := doJSON(t, h, http.MethodPost, "/api/v1/plugins/updates/stage", adminToken, map[string]any{
		"manifest": map[string]any{
			"id":               "com.acme.future3",
			"name":             "Future 3",
			"version":          "1.0.0",
			"description":      "Requires future core",
			"author":           "Acme",
			"license":          "MIT",
			"min_core_version": "9.9.9",
			"permissions":      []string{},
			"layers": map[string]any{
				"client_widget": map[string]any{"entrypoint": "widget/index.html", "offline_bundle": true, "sdk_version": "2.32.0"},
			},
		},
	})
	if stageRec.Code != http.StatusConflict || !strings.Contains(stageRec.Body.String(), "core_version_too_old") {
		t.Fatalf("incompatible staged plugin expected 409 core_version_too_old, got %d %s", stageRec.Code, stageRec.Body.String())
	}

	// 4. Compatible plugin zip (min_core_version 2.52.0 <= 2.53.0) succeeds!
	compatZip := buildV253PluginZip(t, "com.acme.compat-plugin", "1.0.0", "2.52.0")
	var mp2 bytes.Buffer
	mw2 := multipart.NewWriter(&mp2)
	fw2, _ := mw2.CreateFormFile("file", "compat.zip")
	_, _ = fw2.Write(compatZip)
	_ = mw2.Close()
	upReq2 := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/upload-zip", &mp2)
	upReq2.Header.Set("Authorization", "Bearer "+adminToken)
	upReq2.Header.Set("Content-Type", mw2.FormDataContentType())
	upRec2 := httptest.NewRecorder()
	h.ServeHTTP(upRec2, upReq2)
	if upRec2.Code != http.StatusCreated {
		t.Fatalf("compatible plugin zip expected 201, got %d %s", upRec2.Code, upRec2.Body.String())
	}

	// 5. Player OTA release requiring min_core_version 9.9.9 MUST be blocked on upload (409 core_version_too_old)
	badOTA := doV253UploadOTA(t, h, adminToken, "9.0.0", "linux", "amd64", "9.9.9", false)
	if badOTA.Code != http.StatusConflict || !strings.Contains(badOTA.Body.String(), "core_version_too_old") {
		t.Fatalf("incompatible player OTA upload expected 409 core_version_too_old, got %d %s", badOTA.Code, badOTA.Body.String())
	}

	// 6. Compatible Player OTA release succeeds and serves ServerCoreVersion + X-WhySignage-Core-Version header
	goodOTA := doV253UploadOTA(t, h, adminToken, "2.32.0", "linux", "amd64", "2.52.0", true)
	if goodOTA.Code != http.StatusCreated {
		t.Fatalf("compatible player OTA upload expected 201, got %d %s", goodOTA.Code, goodOTA.Body.String())
	}
	devID, devPriv := pairAndApproveV252Device(t, h, ws, adminToken, "Linux Kiosk", "linux")
	latestRec := doDeviceSignedQuery(t, h, http.MethodGet, "/api/v1/device/ota/latest?supports_staging=1&os=linux&arch=amd64", devID, devPriv, nil)
	if latestRec.Code != http.StatusOK {
		t.Fatalf("device ota/latest expected 200, got %d %s", latestRec.Code, latestRec.Body.String())
	}
	if hdr := latestRec.Header().Get("X-WhySignage-Core-Version"); hdr != version.Normalized() {
		t.Fatalf("expected X-WhySignage-Core-Version=%s, got %q", version.Normalized(), hdr)
	}
	var env struct {
		ServerCoreVersion string `json:"server_core_version"`
	}
	_ = json.Unmarshal(latestRec.Body.Bytes(), &env)
	if env.ServerCoreVersion != version.Normalized() {
		t.Fatalf("expected envelope server_core_version=%s, got %q", version.Normalized(), env.ServerCoreVersion)
	}
}
