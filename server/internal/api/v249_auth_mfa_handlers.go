package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/webauthn"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/notify"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

const (
	mfaChallengeTTL      = 5 * time.Minute
	webAuthnChallengeTTL = 5 * time.Minute
	emailOTPTTL          = 10 * time.Minute
	emailOTPMaxAttempts  = 5
	emailOTPCooldown     = 30 * time.Second
	emailOTPWindowMax    = 5
	emailOTPWindow       = 15 * time.Minute
	recoveryCodeCount    = 8
	recoveryAlphabet     = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
)

func (s *Server) registerV249AuthMFARoutes(mux *http.ServeMux) {
	// Pre-session Passkey passwordless login & 2FA step-up completion
	mux.HandleFunc("POST /api/v1/auth/passkeys/login/begin", s.handlePasskeyLoginBegin)
	mux.HandleFunc("POST /api/v1/auth/passkeys/login/finish", s.handlePasskeyLoginFinish)
	mux.HandleFunc("POST /api/v1/auth/mfa/passkey/begin", s.handleMFAPasskeyBegin)
	mux.HandleFunc("POST /api/v1/auth/mfa/passkey/finish", s.handleMFAPasskeyFinish)
	mux.HandleFunc("POST /api/v1/auth/mfa/email-otp/send", s.handleMFAEmailOTPSend)
	mux.HandleFunc("POST /api/v1/auth/mfa/email-otp/verify", s.handleMFAEmailOTPVerify)
	mux.HandleFunc("POST /api/v1/auth/mfa/recovery/verify", s.handleMFARecoveryVerify)

	// Authenticated self-service account security management
	mux.HandleFunc("GET /api/v1/auth/security", s.requireUser(s.handleGetAuthSecurity))
	mux.HandleFunc("POST /api/v1/auth/passkeys/register/begin", s.requireUser(s.handlePasskeyRegisterBegin))
	mux.HandleFunc("POST /api/v1/auth/passkeys/register/finish", s.requireUser(s.handlePasskeyRegisterFinish))
	mux.HandleFunc("PATCH /api/v1/auth/passkeys/{id}", s.requireUser(s.handleRenamePasskey))
	mux.HandleFunc("DELETE /api/v1/auth/passkeys/{id}", s.requireUser(s.handleDeletePasskey))
	mux.HandleFunc("PATCH /api/v1/auth/mfa/settings", s.requireUser(s.handleUpdateMFASettings))
	mux.HandleFunc("POST /api/v1/auth/mfa/email-otp/enable/begin", s.requireUser(s.handleEnableEmailOTPBegin))
	mux.HandleFunc("POST /api/v1/auth/mfa/email-otp/enable/confirm", s.requireUser(s.handleEnableEmailOTPConfirm))
	mux.HandleFunc("POST /api/v1/auth/mfa/recovery/regenerate", s.requireUser(s.handleRegenerateRecoveryCodes))

	// Workspace admin MFA recovery reset
	mux.HandleFunc("POST /api/v1/users/{id}/mfa/reset", s.requirePermission(rbac.PermUsersManage, s.handleAdminResetUserMFA))
}

func (s *Server) signMFAChallengeToken(userID, workspaceID string, ttl time.Duration) string {
	exp := time.Now().UTC().Add(ttl).Unix()
	nonceBytes := make([]byte, 12)
	_, _ = rand.Read(nonceBytes)
	payload := userID + "|" + workspaceID + "|" + strconv.FormatInt(exp, 10) + "|" + hex.EncodeToString(nonceBytes)
	payloadB64 := base64.RawURLEncoding.EncodeToString([]byte(payload))
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = mac.Write([]byte("ws-mfa-challenge-v1|" + payloadB64))
	return payloadB64 + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) verifyMFAChallengeToken(tok string) (userID, workspaceID string, ok bool) {
	parts := strings.Split(strings.TrimSpace(tok), ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = mac.Write([]byte("ws-mfa-challenge-v1|" + parts[0]))
	expectedSig := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(strings.ToLower(parts[1])), []byte(strings.ToLower(expectedSig))) {
		return "", "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", "", false
	}
	fields := strings.Split(string(raw), "|")
	if len(fields) != 4 || fields[0] == "" || fields[1] == "" {
		return "", "", false
	}
	expUnix, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || time.Now().UTC().Unix() > expUnix {
		return "", "", false
	}
	return fields[0], fields[1], true
}

func stripHostPort(host string) string {
	clean := strings.TrimSpace(host)
	if clean == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(clean); err == nil {
		return strings.Trim(h, "[]")
	}
	return strings.Trim(clean, "[]")
}

func (s *Server) resolveWebAuthnRPAndOrigin(r *http.Request) (rpID, expectedOrigin string, err error) {
	effectiveHost := strings.TrimSpace(r.Host)
	trustProxy := strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_PROXY_HEADERS")), "true")
	if trustProxy {
		if fh := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); fh != "" {
			effectiveHost = strings.TrimSpace(strings.Split(fh, ",")[0])
		}
	}
	if effectiveHost == "" {
		effectiveHost = "localhost"
	}
	hostNoPort := strings.ToLower(stripHostPort(effectiveHost))

	scheme := "http"
	if r.TLS != nil || (trustProxy && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")) {
		scheme = "https"
	}
	derivedOrigin := scheme + "://" + effectiveHost

	rpID = strings.ToLower(strings.TrimSpace(os.Getenv("WEBAUTHN_RP_ID")))
	if rpID == "" {
		rpID = hostNoPort
	} else if hostNoPort != rpID && !strings.HasSuffix(hostNoPort, "."+rpID) {
		return "", "", fmt.Errorf("request host %q is not within WEBAUTHN_RP_ID %q", hostNoPort, rpID)
	}

	reqOrigin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
	allowedOriginsRaw := strings.TrimSpace(os.Getenv("WEBAUTHN_ORIGINS"))
	if allowedOriginsRaw != "" {
		candidate := reqOrigin
		if candidate == "" {
			candidate = derivedOrigin
		}
		for _, item := range strings.Split(allowedOriginsRaw, ",") {
			clean := strings.TrimRight(strings.TrimSpace(item), "/")
			if clean != "" && strings.EqualFold(clean, candidate) {
				return rpID, clean, nil
			}
		}
		return "", "", fmt.Errorf("origin %q is not in WEBAUTHN_ORIGINS", candidate)
	}

	if reqOrigin != "" {
		parsed, pErr := url.Parse(reqOrigin)
		if pErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || !strings.EqualFold(parsed.Host, effectiveHost) {
			return "", "", fmt.Errorf("origin %q does not match host %q", reqOrigin, effectiveHost)
		}
		return rpID, parsed.Scheme + "://" + parsed.Host, nil
	}
	return rpID, derivedOrigin, nil
}

func (s *Server) resolveWorkspaceAuthSMTP(ctx context.Context, workspaceID string) (notify.SMTPConfig, string, bool) {
	if wsSMTP, err := s.repo.GetWorkspaceSMTPConfig(ctx, workspaceID); err == nil && wsSMTP != nil && wsSMTP.Enabled &&
		strings.TrimSpace(wsSMTP.Host) != "" && strings.TrimSpace(wsSMTP.FromAddr) != "" {
		port := strings.TrimSpace(wsSMTP.Port)
		if port == "" {
			port = "587"
		}
		return notify.SMTPConfig{
			Host: strings.TrimSpace(wsSMTP.Host),
			Port: port,
			User: strings.TrimSpace(wsSMTP.Username),
			Pass: wsSMTP.Password,
			From: strings.TrimSpace(wsSMTP.FromAddr),
		}, "workspace", true
	}
	if s.notifier != nil {
		envSMTP := s.notifier.EnvSMTP()
		if strings.TrimSpace(envSMTP.Host) != "" && strings.TrimSpace(envSMTP.From) != "" {
			return envSMTP, "env", true
		}
	}
	return notify.SMTPConfig{}, "", false
}

func maskEmail(email string) string {
	clean := strings.TrimSpace(email)
	parts := strings.SplitN(clean, "@", 2)
	if len(parts) != 2 {
		return "***"
	}
	local := parts[0]
	domain := parts[1]
	if len(local) <= 2 {
		return local[:1] + "***@" + domain
	}
	return local[:2] + "***@" + domain
}

func generateSixDigitOTP() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func (s *Server) hashOTPCode(challengeID, userID, purpose, code string) string {
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = mac.Write([]byte("ws-otp-v1|" + challengeID + "|" + userID + "|" + purpose + "|" + strings.TrimSpace(code)))
	return hex.EncodeToString(mac.Sum(nil))
}

func normalizeRecoveryCode(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, " ", "")
	return s
}

func hashRecoveryCode(userID, normalized string) string {
	sum := sha256.Sum256([]byte("ws-recovery-v1|" + userID + "|" + normalized))
	return hex.EncodeToString(sum[:])
}

func generateRecoveryCodes(userID string, count int) (plain []string, hashes []string, err error) {
	plain = make([]string, 0, count)
	hashes = make([]string, 0, count)
	alphaLen := big.NewInt(int64(len(recoveryAlphabet)))
	for i := 0; i < count; i++ {
		var buf strings.Builder
		for j := 0; j < 8; j++ {
			idx, rErr := rand.Int(rand.Reader, alphaLen)
			if rErr != nil {
				return nil, nil, rErr
			}
			buf.WriteByte(recoveryAlphabet[idx.Int64()])
		}
		raw8 := buf.String()
		formatted := raw8[:4] + "-" + raw8[4:]
		plain = append(plain, formatted)
		hashes = append(hashes, hashRecoveryCode(userID, raw8))
	}
	return plain, hashes, nil
}

func formatOTPEmail(locale, workspaceName, purpose, code, ip string) (subject, body string) {
	if parts := strings.Split(purpose, "|"); len(parts) == 6 && parts[0] == "refund" {
		return "WhySignage · Refund / Rimborso", fmt.Sprintf("Refund / Rimborso %s · %s\nOTP %s\nDo not share this code. Non condividere il codice.", parts[1], parts[3], code)
	}
	if strings.TrimSpace(workspaceName) == "" {
		workspaceName = "WhySignage"
	}
	loc := strings.ToLower(strings.TrimSpace(locale))
	if idx := strings.IndexByte(loc, '-'); idx > 0 {
		loc = loc[:idx]
	}
	ts := time.Now().UTC().Format("2006-01-02 15:04:05 UTC")
	switch loc {
	case "it":
		subject = fmt.Sprintf("[%s] Codice di verifica accesso", workspaceName)
		action := "completare l'accesso al tuo account"
		if purpose == "enable_email_otp" {
			action = "attivare la protezione OTP via email sul tuo account"
		}
		body = fmt.Sprintf("Usa questo codice monouso per %s su %s:\n\n    %s\n\nIl codice scade tra 10 minuti.\nRichiesta ricevuta il %s da IP %s.\n\nNon condividere mai questo codice con nessuno. Se non hai richiesto tu questo codice, cambia subito la password del tuo account.",
			action, workspaceName, code, ts, ip)
	case "es":
		subject = fmt.Sprintf("[%s] Codigo de verificacion de acceso", workspaceName)
		body = fmt.Sprintf("Usa este codigo de un solo uso para verificar tu cuenta en %s:\n\n    %s\n\nExpira en 10 minutos (%s, IP %s).\nNunca compartas este codigo con nadie.",
			workspaceName, code, ts, ip)
	case "fr":
		subject = fmt.Sprintf("[%s] Code de verification de connexion", workspaceName)
		body = fmt.Sprintf("Utilisez ce code a usage unique pour verifier votre compte sur %s:\n\n    %s\n\nExpire dans 10 minutes (%s, IP %s).\nNe partagez jamais ce code.",
			workspaceName, code, ts, ip)
	case "de":
		subject = fmt.Sprintf("[%s] Anmelde-Bestatigungscode", workspaceName)
		body = fmt.Sprintf("Verwenden Sie diesen Einmalcode zur Bestatigung Ihres Kontos bei %s:\n\n    %s\n\nGultig fur 10 Minuten (%s, IP %s).\nTeilen Sie diesen Code niemals mit Dritten.",
			workspaceName, code, ts, ip)
	default:
		subject = fmt.Sprintf("[%s] Sign-in verification code", workspaceName)
		action := "finish signing in to your account"
		if purpose == "enable_email_otp" {
			action = "enable Email OTP two-factor protection on your account"
		}
		body = fmt.Sprintf("Use this one-time code to %s on %s:\n\n    %s\n\nThis code expires in 10 minutes.\nRequested at %s from IP %s.\n\nNever share this code with anyone. If you did not request it, change your password immediately.",
			action, workspaceName, code, ts, ip)
	}
	return subject, body
}

func (s *Server) effectiveAuthBrandName(ctx context.Context, r *http.Request, workspaceID string) string {
	s.hooksMu.RLock()
	bp := s.brandingProvider
	s.hooksMu.RUnlock()
	if bp != nil {
		host := ""
		if r != nil {
			host = r.Host
		}
		if b, err := bp.ResolveBranding(ctx, workspaceID, host); err == nil {
			if name := strings.TrimSpace(b.BrandName); name != "" && name != "WhySignage" {
				return name
			}
		}
	}
	if ws, wErr := s.repo.GetWorkspaceByID(ctx, workspaceID); wErr == nil && ws != nil && strings.TrimSpace(ws.Name) != "" {
		return strings.TrimSpace(ws.Name)
	}
	return "WhySignage"
}

func (s *Server) issueAndSendEmailOTP(ctx context.Context, r *http.Request, u *db.User, purpose string, honorCooldown bool) (int, error) {
	if honorCooldown {
		if lastSent, ok, err := s.repo.GetLastOTPSentAt(ctx, u.ID); err == nil && ok {
			if since := time.Since(lastSent); since < emailOTPCooldown {
				waitSec := int((emailOTPCooldown - since).Seconds()) + 1
				return waitSec, fmt.Errorf("attendi %d secondi prima di richiedere un nuovo codice OTP", waitSec)
			}
		}
		if recent, err := s.repo.CountRecentOTPChallenges(ctx, u.ID, time.Now().UTC().Add(-emailOTPWindow)); err == nil && recent >= emailOTPWindowMax {
			return int(emailOTPWindow.Seconds()), errors.New("troppi codici OTP richiesti negli ultimi 15 minuti, riprova piu tardi")
		}
	}

	smtpCfg, _, ok := s.resolveWorkspaceAuthSMTP(ctx, u.WorkspaceID)
	if !ok {
		return 0, errors.New("server SMTP non configurato: abilitalo in Governance -> Notifiche Email (SMTP)")
	}

	code, err := generateSixDigitOTP()
	if err != nil {
		return 0, err
	}
	chID := uuid.NewString()
	ch := &db.OTPChallenge{
		ID:          chID,
		UserID:      u.ID,
		WorkspaceID: u.WorkspaceID,
		Purpose:     purpose,
		CodeHash:    s.hashOTPCode(chID, u.ID, purpose, code),
		MaxAttempts: emailOTPMaxAttempts,
		ExpiresAt:   time.Now().UTC().Add(emailOTPTTL).Format(time.RFC3339),
	}

	wsName := s.effectiveAuthBrandName(ctx, r, u.WorkspaceID)
	smtpCfg.To = u.Email
	subject, body := formatOTPEmail(u.Locale, wsName, purpose, code, clientIP(r))
	if err := notify.SendEmail(ctx, smtpCfg, subject, body); err != nil {
		return 0, fmt.Errorf("invio email OTP via SMTP fallito: %w", err)
	}
	if err := s.repo.CreateOTPChallenge(ctx, ch); err != nil {
		return 0, err
	}
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: u.WorkspaceID,
		ActorID:     u.ID,
		Action:      "AUTH_OTP_EMAIL_SENT",
		TargetType:  "user",
		TargetID:    u.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"purpose":%q,"ip":%q}`, purpose, clientIP(r)),
	})
	return 0, nil
}

func (s *Server) verifyActiveOTP(ctx context.Context, u *db.User, purpose, code string) error {
	cleanCode := strings.TrimSpace(code)
	if len(cleanCode) != 6 {
		return errors.New("codice OTP non valido (richieste 6 cifre)")
	}
	for i := 0; i < len(cleanCode); i++ {
		if cleanCode[i] < '0' || cleanCode[i] > '9' {
			return errors.New("codice OTP non valido (richieste 6 cifre)")
		}
	}
	ch, err := s.repo.GetLatestActiveOTPChallenge(ctx, u.ID, purpose)
	if err != nil {
		return errors.New("nessun codice OTP attivo o codice scaduto")
	}
	exp, pErr := time.Parse(time.RFC3339, ch.ExpiresAt)
	if pErr != nil || !time.Now().UTC().Before(exp) {
		_ = s.repo.BurnOTPChallenge(ctx, ch.ID)
		return errors.New("codice OTP scaduto, richiedine uno nuovo")
	}
	maxAttempts := ch.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = emailOTPMaxAttempts
	}
	// Atomically reserve an attempt slot in the database BEFORE comparing the OTP hash
	// so parallel requests can never evaluate more than maxAttempts codes against one challenge.
	attempts, allowed, rErr := s.repo.ReserveOTPChallengeAttempt(ctx, ch.ID, maxAttempts)
	if rErr != nil {
		return errors.New("impossibile verificare il codice OTP")
	}
	if !allowed {
		_ = s.repo.BurnOTPChallenge(ctx, ch.ID)
		return errors.New("troppi tentativi errati, richiedi un nuovo codice OTP")
	}
	expected := s.hashOTPCode(ch.ID, u.ID, purpose, cleanCode)
	if !hmac.Equal([]byte(expected), []byte(ch.CodeHash)) {
		if attempts >= maxAttempts {
			_ = s.repo.BurnOTPChallenge(ctx, ch.ID)
		}
		_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
			WorkspaceID: u.WorkspaceID,
			ActorID:     u.ID,
			Action:      "AUTH_MFA_FAILED",
			TargetType:  "user",
			TargetID:    u.ID,
			Severity:    "warning",
			DetailsJSON: fmt.Sprintf(`{"method":"email_otp","purpose":%q,"attempts":%d}`, purpose, attempts),
		})
		if attempts >= maxAttempts {
			return errors.New("codice OTP invalidato dopo 5 tentativi errati, richiedine uno nuovo")
		}
		return errors.New("codice OTP errato")
	}
	ok, err := s.repo.ConsumeOTPChallenge(ctx, ch.ID)
	if err != nil || !ok {
		return errors.New("codice OTP gia utilizzato")
	}
	return nil
}

// maybeRespondLoginMFA checks whether a password-authenticated user requires a second factor.
// Returns true if the MFA challenge response was written (stopping direct JWT issuance).
func (s *Server) maybeRespondLoginMFA(w http.ResponseWriter, r *http.Request, u *db.User) bool {
	ctx := r.Context()
	cfg, err := s.repo.GetUserMFASettings(ctx, u.ID, u.WorkspaceID)
	if err != nil || cfg == nil {
		return false
	}
	pks, _ := s.repo.ListUserPasskeys(ctx, u.ID)
	hasPasskeyMFA := cfg.PasskeyMFAEnabled && len(pks) > 0
	if !hasPasskeyMFA && !cfg.EmailOTPEnabled {
		return false
	}

	_, _, smtpConfigured := s.resolveWorkspaceAuthSMTP(ctx, u.WorkspaceID)
	unusedRecovery, _ := s.repo.CountUnusedRecoveryCodes(ctx, u.ID)

	methods := make([]string, 0, 3)
	if len(pks) > 0 {
		methods = append(methods, "passkey")
	}
	if cfg.EmailOTPEnabled && smtpConfigured {
		methods = append(methods, "email_otp")
	}
	if unusedRecovery > 0 {
		methods = append(methods, "recovery_code")
	}

	emailOTPSent := false
	smtpErrMsg := ""
	if cfg.EmailOTPEnabled && smtpConfigured && len(pks) == 0 {
		if _, sErr := s.issueAndSendEmailOTP(ctx, r, u, "login_mfa", true); sErr == nil {
			emailOTPSent = true
		} else {
			// If within cooldown, an OTP is likely still active; otherwise surface non-fatal warning.
			smtpErrMsg = sErr.Error()
		}
	}

	mfaToken := s.signMFAChallengeToken(u.ID, u.WorkspaceID, mfaChallengeTTL)
	resp := map[string]any{
		"mfa_required":     true,
		"mfa_token":        mfaToken,
		"methods":          methods,
		"email_otp_sent":   emailOTPSent,
		"masked_email":     maskEmail(u.Email),
		"smtp_unavailable": cfg.EmailOTPEnabled && !smtpConfigured,
	}
	if smtpErrMsg != "" {
		resp["email_otp_notice"] = smtpErrMsg
	}
	writeJSON(w, http.StatusOK, resp)
	return true
}

func (s *Server) ensureRecoveryCodesIfEmpty(ctx context.Context, userID string) ([]string, error) {
	rem, err := s.repo.CountUnusedRecoveryCodes(ctx, userID)
	if err != nil || rem > 0 {
		return nil, err
	}
	plain, hashes, err := generateRecoveryCodes(userID, recoveryCodeCount)
	if err != nil {
		return nil, err
	}
	if err := s.repo.ReplaceUserRecoveryCodes(ctx, userID, hashes); err != nil {
		return nil, err
	}
	return plain, nil
}

func (s *Server) handleGetAuthSecurity(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ctx := r.Context()
	cfg, err := s.repo.GetUserMFASettings(ctx, claims.UserID, claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	pks, err := s.repo.ListUserPasskeys(ctx, claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rem, _ := s.repo.CountUnusedRecoveryCodes(ctx, claims.UserID)
	_, smtpSrc, smtpOK := s.resolveWorkspaceAuthSMTP(ctx, claims.WorkspaceID)
	passkeyMFA := cfg.PasskeyMFAEnabled && len(pks) > 0
	writeJSON(w, http.StatusOK, map[string]any{
		"email_otp_enabled":        cfg.EmailOTPEnabled,
		"passkey_mfa_enabled":      passkeyMFA,
		"mfa_active":               cfg.EmailOTPEnabled || passkeyMFA,
		"smtp_configured":          smtpOK,
		"smtp_source":              smtpSrc,
		"passkeys":                 pks,
		"recovery_codes_remaining": rem,
	})
}

func (s *Server) handlePasskeyRegisterBegin(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ctx := r.Context()
	u, err := s.repo.GetUserByID(ctx, claims.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	rpID, expectedOrigin, err := s.resolveWebAuthnRPAndOrigin(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	chalBytes := make([]byte, 32)
	if _, err := rand.Read(chalBytes); err != nil {
		writeError(w, http.StatusInternalServerError, "failed generating challenge")
		return
	}
	chalB64 := webauthn.EncodeBase64URL(chalBytes)

	existing, _ := s.repo.ListUserPasskeys(ctx, u.ID)
	excludeCreds := make([]map[string]any, 0, len(existing))
	for _, pk := range existing {
		item := map[string]any{
			"type": "public-key",
			"id":   pk.CredentialID,
		}
		if len(pk.Transports) > 0 {
			item["transports"] = pk.Transports
		}
		excludeCreds = append(excludeCreds, item)
	}

	rpName := s.effectiveAuthBrandName(ctx, r, claims.WorkspaceID)

	ch := &db.WebAuthnChallenge{
		UserID:           u.ID,
		WorkspaceID:      claims.WorkspaceID,
		Purpose:          "register",
		ChallengeB64:     chalB64,
		RPID:             rpID,
		ExpectedOrigin:   expectedOrigin,
		UserVerification: "preferred",
		PasskeyName:      strings.TrimSpace(req.Name),
		ExpiresAt:        time.Now().UTC().Add(webAuthnChallengeTTL).Format(time.RFC3339),
	}
	if err := s.repo.CreateWebAuthnChallenge(ctx, ch); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	displayName := strings.TrimSpace(u.Name)
	if displayName == "" {
		displayName = u.Email
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"challenge_id": ch.ID,
		"publicKey": map[string]any{
			"challenge": chalB64,
			"rp": map[string]string{
				"id":   rpID,
				"name": rpName,
			},
			"user": map[string]string{
				"id":          webauthn.EncodeBase64URL([]byte(u.ID)),
				"name":        u.Email,
				"displayName": displayName,
			},
			"pubKeyCredParams": []map[string]any{
				{"type": "public-key", "alg": webauthn.AlgES256},
				{"type": "public-key", "alg": webauthn.AlgEdDSA},
				{"type": "public-key", "alg": webauthn.AlgRS256},
			},
			"timeout":            60000,
			"attestation":        "none",
			"excludeCredentials": excludeCreds,
			"authenticatorSelection": map[string]any{
				"residentKey":        "preferred",
				"requireResidentKey": false,
				"userVerification":   "preferred",
			},
		},
	})
}

func (s *Server) handlePasskeyRegisterFinish(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ctx := r.Context()
	var req struct {
		ChallengeID string                        `json:"challenge_id"`
		Name        string                        `json:"name"`
		Transports  []string                      `json:"transports"`
		Credential  webauthn.RegistrationResponse `json:"credential"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	ch, err := s.repo.ConsumeWebAuthnChallenge(ctx, strings.TrimSpace(req.ChallengeID), "register")
	if err != nil || ch.UserID != claims.UserID {
		writeError(w, http.StatusBadRequest, "challenge WebAuthn scaduto o non valido")
		return
	}

	vc, err := webauthn.VerifyRegistration(req.Credential, ch.ChallengeB64, ch.RPID, ch.ExpectedOrigin, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, dupErr := s.repo.GetUserPasskeyByCredentialID(ctx, vc.CredentialID); dupErr == nil {
		writeError(w, http.StatusConflict, "questa passkey e gia registrata")
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = strings.TrimSpace(ch.PasskeyName)
	}
	if name == "" {
		name = "Passkey " + time.Now().UTC().Format("2006-01-02")
	}
	transports := req.Transports
	if len(transports) == 0 {
		transports = req.Credential.Response.Transports
	}
	existing, _ := s.repo.ListUserPasskeys(ctx, claims.UserID)

	pk := &db.UserPasskey{
		UserID:         claims.UserID,
		WorkspaceID:    claims.WorkspaceID,
		Name:           name,
		CredentialID:   vc.CredentialID,
		PublicKeyB64:   vc.PublicKeyB64,
		COSEAlg:        vc.COSEAlg,
		SignCount:      vc.SignCount,
		AAGUID:         vc.AAGUID,
		Transports:     transports,
		BackupEligible: vc.BackupEligible,
		BackupState:    vc.BackupState,
	}
	if err := s.repo.CreateUserPasskey(ctx, pk); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Auto-enable passkey 2FA on first registered passkey so account protection activates immediately.
	if len(existing) == 0 {
		cfg, _ := s.repo.GetUserMFASettings(ctx, claims.UserID, claims.WorkspaceID)
		if cfg == nil {
			cfg = &db.UserMFASettings{UserID: claims.UserID, WorkspaceID: claims.WorkspaceID}
		}
		cfg.PasskeyMFAEnabled = true
		_ = s.repo.UpsertUserMFASettings(ctx, cfg)
	}
	newRecoveryCodes, _ := s.ensureRecoveryCodesIfEmpty(ctx, claims.UserID)

	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "PASSKEY_REGISTERED",
		TargetType:  "passkey",
		TargetID:    pk.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"name":%q,"cose_alg":%d,"backup_eligible":%v}`, pk.Name, pk.COSEAlg, pk.BackupEligible),
	})

	resp := map[string]any{
		"passkey": pk,
	}
	if len(newRecoveryCodes) > 0 {
		resp["recovery_codes"] = newRecoveryCodes
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleRenamePasskey(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name required")
		return
	}
	if err := s.repo.RenameUserPasskey(r.Context(), r.PathValue("id"), claims.UserID, req.Name); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "passkey not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	pk, err := s.repo.GetUserPasskeyByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pk)
}

func (s *Server) handleDeletePasskey(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ctx := r.Context()
	id := r.PathValue("id")
	if err := s.repo.DeleteUserPasskey(ctx, id, claims.UserID); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "passkey not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	remaining, _ := s.repo.ListUserPasskeys(ctx, claims.UserID)
	if len(remaining) == 0 {
		if cfg, err := s.repo.GetUserMFASettings(ctx, claims.UserID, claims.WorkspaceID); err == nil && cfg != nil && cfg.PasskeyMFAEnabled {
			cfg.PasskeyMFAEnabled = false
			_ = s.repo.UpsertUserMFASettings(ctx, cfg)
		}
	}
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "PASSKEY_DELETED",
		TargetType:  "passkey",
		TargetID:    id,
		Severity:    "warning",
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleUpdateMFASettings(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ctx := r.Context()
	u, err := s.repo.GetUserByID(ctx, claims.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	var req struct {
		PasskeyMFAEnabled *bool  `json:"passkey_mfa_enabled"`
		EmailOTPEnabled   *bool  `json:"email_otp_enabled"`
		CurrentPassword   string `json:"current_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	cfg, err := s.repo.GetUserMFASettings(ctx, u.ID, claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	disabling := (req.PasskeyMFAEnabled != nil && !*req.PasskeyMFAEnabled && cfg.PasskeyMFAEnabled) ||
		(req.EmailOTPEnabled != nil && !*req.EmailOTPEnabled && cfg.EmailOTPEnabled)
	if disabling {
		if !wscrypto.VerifyPassword(req.CurrentPassword, u.PasswordHash) {
			writeError(w, http.StatusUnauthorized, "password attuale richiesta per disattivare la protezione 2FA")
			return
		}
	}

	if req.EmailOTPEnabled != nil {
		if *req.EmailOTPEnabled {
			writeError(w, http.StatusBadRequest, "usa /api/v1/auth/mfa/email-otp/enable/begin per verificare e attivare OTP via email")
			return
		}
		cfg.EmailOTPEnabled = false
	}
	if req.PasskeyMFAEnabled != nil {
		if *req.PasskeyMFAEnabled {
			pks, _ := s.repo.ListUserPasskeys(ctx, u.ID)
			if len(pks) == 0 {
				writeError(w, http.StatusBadRequest, "registra almeno una passkey prima di abilitare la 2FA con passkey")
				return
			}
		}
		cfg.PasskeyMFAEnabled = *req.PasskeyMFAEnabled
	}

	if err := s.repo.UpsertUserMFASettings(ctx, cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     u.ID,
		Action:      "USER_MFA_SETTINGS_UPDATED",
		TargetType:  "user",
		TargetID:    u.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"email_otp_enabled":%v,"passkey_mfa_enabled":%v}`, cfg.EmailOTPEnabled, cfg.PasskeyMFAEnabled),
	})
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleEnableEmailOTPBegin(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ctx := r.Context()
	if s.otpLimiter != nil && !s.otpLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	u, err := s.repo.GetUserByID(ctx, claims.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !wscrypto.VerifyPassword(req.CurrentPassword, u.PasswordHash) {
		writeError(w, http.StatusUnauthorized, "password attuale non valida")
		return
	}
	if _, _, smtpOK := s.resolveWorkspaceAuthSMTP(ctx, claims.WorkspaceID); !smtpOK {
		writeError(w, http.StatusBadRequest, "configura e abilita prima un server SMTP in Governance -> Notifiche Email (SMTP)")
		return
	}
	if waitSec, err := s.issueAndSendEmailOTP(ctx, r, u, "enable_email_otp", true); err != nil {
		status := http.StatusBadGateway
		if waitSec > 0 {
			status = http.StatusTooManyRequests
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sent":           true,
		"email":          u.Email,
		"masked_email":   maskEmail(u.Email),
		"expires_in_sec": int(emailOTPTTL.Seconds()),
		"cooldown_sec":   int(emailOTPCooldown.Seconds()),
	})
}

func (s *Server) handleEnableEmailOTPConfirm(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ctx := r.Context()
	u, err := s.repo.GetUserByID(ctx, claims.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := s.verifyActiveOTP(ctx, u, "enable_email_otp", req.Code); err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	cfg, _ := s.repo.GetUserMFASettings(ctx, u.ID, claims.WorkspaceID)
	if cfg == nil {
		cfg = &db.UserMFASettings{UserID: u.ID, WorkspaceID: claims.WorkspaceID}
	}
	cfg.EmailOTPEnabled = true
	if err := s.repo.UpsertUserMFASettings(ctx, cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	newRecoveryCodes, _ := s.ensureRecoveryCodesIfEmpty(ctx, u.ID)
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     u.ID,
		Action:      "EMAIL_OTP_MFA_ENABLED",
		TargetType:  "user",
		TargetID:    u.ID,
		Severity:    "info",
	})
	resp := map[string]any{
		"email_otp_enabled": true,
	}
	if len(newRecoveryCodes) > 0 {
		resp["recovery_codes"] = newRecoveryCodes
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRegenerateRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ctx := r.Context()
	u, err := s.repo.GetUserByID(ctx, claims.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !wscrypto.VerifyPassword(req.CurrentPassword, u.PasswordHash) {
		writeError(w, http.StatusUnauthorized, "password attuale non valida")
		return
	}
	cfg, _ := s.repo.GetUserMFASettings(ctx, u.ID, claims.WorkspaceID)
	pks, _ := s.repo.ListUserPasskeys(ctx, u.ID)
	if (cfg == nil || !cfg.EmailOTPEnabled) && len(pks) == 0 {
		writeError(w, http.StatusBadRequest, "attiva almeno una passkey o OTP via email prima di generare codici di recupero")
		return
	}
	plain, hashes, err := generateRecoveryCodes(u.ID, recoveryCodeCount)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.repo.ReplaceUserRecoveryCodes(ctx, u.ID, hashes); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     u.ID,
		Action:      "MFA_RECOVERY_CODES_REGENERATED",
		TargetType:  "user",
		TargetID:    u.ID,
		Severity:    "warning",
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"recovery_codes": plain,
	})
}

func (s *Server) handlePasskeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	domainWS, bound, invalid := s.verifiedDomainWorkspace(r)
	if invalid {
		writeError(w, http.StatusForbidden, "invalid domain workspace signature")
		return
	}
	if s.loginLimiter != nil && !s.loginLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts, retry later")
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	rpID, expectedOrigin, err := s.resolveWebAuthnRPAndOrigin(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	chalBytes := make([]byte, 32)
	if _, err := rand.Read(chalBytes); err != nil {
		writeError(w, http.StatusInternalServerError, "failed generating challenge")
		return
	}
	chalB64 := webauthn.EncodeBase64URL(chalBytes)

	allowCreds := []map[string]any{}
	var targetUserID, targetWSID string
	if email := strings.ToLower(strings.TrimSpace(req.Email)); email != "" {
		if u, uErr := s.repo.GetUserByEmail(r.Context(), email); uErr == nil && u != nil && (!bound || u.WorkspaceID == domainWS) {
			if pks, lErr := s.repo.ListUserPasskeys(r.Context(), u.ID); lErr == nil && len(pks) > 0 {
				targetUserID = u.ID
				targetWSID = u.WorkspaceID
				for _, pk := range pks {
					item := map[string]any{"type": "public-key", "id": pk.CredentialID}
					if len(pk.Transports) > 0 {
						item["transports"] = pk.Transports
					}
					allowCreds = append(allowCreds, item)
				}
			}
		}
	}

	ch := &db.WebAuthnChallenge{
		UserID:           targetUserID,
		WorkspaceID:      targetWSID,
		Purpose:          "login_passwordless",
		ChallengeB64:     chalB64,
		RPID:             rpID,
		ExpectedOrigin:   expectedOrigin,
		UserVerification: "required",
		ExpiresAt:        time.Now().UTC().Add(webAuthnChallengeTTL).Format(time.RFC3339),
	}
	if err := s.repo.CreateWebAuthnChallenge(r.Context(), ch); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"challenge_id": ch.ID,
		"publicKey": map[string]any{
			"challenge":        chalB64,
			"rpId":             rpID,
			"timeout":          60000,
			"userVerification": "required",
			"allowCredentials": allowCreds,
		},
	})
}

func (s *Server) handlePasskeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	domainWS, bound, invalid := s.verifiedDomainWorkspace(r)
	if invalid {
		writeError(w, http.StatusForbidden, "invalid domain workspace signature")
		return
	}
	if s.loginLimiter != nil && !s.loginLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts, retry later")
		return
	}
	var req struct {
		ChallengeID string                     `json:"challenge_id"`
		Credential  webauthn.AssertionResponse `json:"credential"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	ch, err := s.repo.ConsumeWebAuthnChallenge(r.Context(), strings.TrimSpace(req.ChallengeID), "login_passwordless")
	if err != nil {
		writeError(w, http.StatusUnauthorized, "challenge passkey scaduto o non valido")
		return
	}

	credIDStr := strings.TrimSpace(req.Credential.ID)
	if credIDStr == "" {
		credIDStr = strings.TrimSpace(req.Credential.RawID)
	}
	rawCredID, err := webauthn.DecodeBase64URL(credIDStr)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "credential id non valido")
		return
	}
	normCredID := webauthn.EncodeBase64URL(rawCredID)
	pk, err := s.repo.GetUserPasskeyByCredentialID(r.Context(), normCredID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "passkey non riconosciuta")
		return
	}
	if ch.UserID != "" && pk.UserID != ch.UserID {
		writeError(w, http.StatusUnauthorized, "passkey non associata all'account richiesto")
		return
	}
	if req.Credential.Response.UserHandle != "" {
		if uh, uErr := webauthn.DecodeBase64URL(req.Credential.Response.UserHandle); uErr == nil && len(uh) > 0 && string(uh) != pk.UserID {
			writeError(w, http.StatusUnauthorized, "userHandle passkey non coerente")
			return
		}
	}
	u, err := s.repo.GetUserByID(r.Context(), pk.UserID)
	if err != nil || (bound && u.WorkspaceID != domainWS) {
		writeError(w, http.StatusUnauthorized, "account non autorizzato su questo dominio")
		return
	}

	stored := webauthn.StoredCredential{
		CredentialID:   pk.CredentialID,
		PublicKeyB64:   pk.PublicKeyB64,
		COSEAlg:        pk.COSEAlg,
		SignCount:      pk.SignCount,
		BackupEligible: pk.BackupEligible,
	}
	newCount, backupState, err := webauthn.VerifyAssertion(req.Credential, stored, ch.ChallengeB64, ch.RPID, ch.ExpectedOrigin, true)
	if err != nil {
		action := "AUTH_LOGIN_FAILED"
		if errors.Is(err, webauthn.ErrClonedCredential) {
			action = "PASSKEY_CLONE_SUSPECTED"
		}
		_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
			WorkspaceID: u.WorkspaceID,
			ActorID:     u.ID,
			Action:      action,
			TargetType:  "passkey",
			TargetID:    pk.ID,
			Severity:    "warning",
			DetailsJSON: fmt.Sprintf(`{"err":%q,"ip":%q}`, err.Error(), clientIP(r)),
		})
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	_ = s.repo.UpdateUserPasskeyUsage(r.Context(), pk.ID, newCount, backupState)

	token, err := s.signJWT(u)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: u.WorkspaceID,
		ActorID:     u.ID,
		Action:      "USER_LOGIN_PASSKEY",
		TargetType:  "passkey",
		TargetID:    pk.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"name":%q,"ip":%q}`, pk.Name, clientIP(r)),
	})
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "user": u})
}

func (s *Server) handleMFAPasskeyBegin(w http.ResponseWriter, r *http.Request) {
	if s.loginLimiter != nil && !s.loginLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts, retry later")
		return
	}
	var req struct {
		MFAToken string `json:"mfa_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	userID, wsID, ok := s.verifyMFAChallengeToken(req.MFAToken)
	if !ok {
		writeError(w, http.StatusUnauthorized, "sessione 2FA scaduta, ripeti il login")
		return
	}
	pks, err := s.repo.ListUserPasskeys(r.Context(), userID)
	if err != nil || len(pks) == 0 {
		writeError(w, http.StatusBadRequest, "nessuna passkey registrata per questo account")
		return
	}
	rpID, expectedOrigin, err := s.resolveWebAuthnRPAndOrigin(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	chalBytes := make([]byte, 32)
	if _, err := rand.Read(chalBytes); err != nil {
		writeError(w, http.StatusInternalServerError, "failed generating challenge")
		return
	}
	chalB64 := webauthn.EncodeBase64URL(chalBytes)

	allowCreds := make([]map[string]any, 0, len(pks))
	for _, pk := range pks {
		item := map[string]any{"type": "public-key", "id": pk.CredentialID}
		if len(pk.Transports) > 0 {
			item["transports"] = pk.Transports
		}
		allowCreds = append(allowCreds, item)
	}
	ch := &db.WebAuthnChallenge{
		UserID:           userID,
		WorkspaceID:      wsID,
		Purpose:          "login_mfa",
		ChallengeB64:     chalB64,
		RPID:             rpID,
		ExpectedOrigin:   expectedOrigin,
		UserVerification: "preferred",
		ExpiresAt:        time.Now().UTC().Add(webAuthnChallengeTTL).Format(time.RFC3339),
	}
	if err := s.repo.CreateWebAuthnChallenge(r.Context(), ch); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"challenge_id": ch.ID,
		"publicKey": map[string]any{
			"challenge":        chalB64,
			"rpId":             rpID,
			"timeout":          60000,
			"userVerification": "preferred",
			"allowCredentials": allowCreds,
		},
	})
}

func (s *Server) handleMFAPasskeyFinish(w http.ResponseWriter, r *http.Request) {
	if s.loginLimiter != nil && !s.loginLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts, retry later")
		return
	}
	var req struct {
		MFAToken    string                     `json:"mfa_token"`
		ChallengeID string                     `json:"challenge_id"`
		Credential  webauthn.AssertionResponse `json:"credential"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	userID, _, ok := s.verifyMFAChallengeToken(req.MFAToken)
	if !ok {
		writeError(w, http.StatusUnauthorized, "sessione 2FA scaduta, ripeti il login")
		return
	}
	ch, err := s.repo.ConsumeWebAuthnChallenge(r.Context(), strings.TrimSpace(req.ChallengeID), "login_mfa")
	if err != nil || ch.UserID != userID {
		writeError(w, http.StatusUnauthorized, "challenge 2FA passkey scaduto o non valido")
		return
	}

	credIDStr := strings.TrimSpace(req.Credential.ID)
	if credIDStr == "" {
		credIDStr = strings.TrimSpace(req.Credential.RawID)
	}
	rawCredID, err := webauthn.DecodeBase64URL(credIDStr)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "credential id non valido")
		return
	}
	pk, err := s.repo.GetUserPasskeyByCredentialID(r.Context(), webauthn.EncodeBase64URL(rawCredID))
	if err != nil || pk.UserID != userID {
		writeError(w, http.StatusUnauthorized, "passkey non associata a questo account")
		return
	}
	u, err := s.repo.GetUserByID(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "account non trovato")
		return
	}

	stored := webauthn.StoredCredential{
		CredentialID:   pk.CredentialID,
		PublicKeyB64:   pk.PublicKeyB64,
		COSEAlg:        pk.COSEAlg,
		SignCount:      pk.SignCount,
		BackupEligible: pk.BackupEligible,
	}
	newCount, backupState, err := webauthn.VerifyAssertion(req.Credential, stored, ch.ChallengeB64, ch.RPID, ch.ExpectedOrigin, false)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	_ = s.repo.UpdateUserPasskeyUsage(r.Context(), pk.ID, newCount, backupState)

	token, err := s.signJWT(u)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: u.WorkspaceID,
		ActorID:     u.ID,
		Action:      "USER_LOGIN_MFA_PASSKEY",
		TargetType:  "passkey",
		TargetID:    pk.ID,
		Severity:    "info",
	})
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "user": u})
}

func (s *Server) handleMFAEmailOTPSend(w http.ResponseWriter, r *http.Request) {
	if s.otpLimiter != nil && !s.otpLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	var req struct {
		MFAToken string `json:"mfa_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	userID, wsID, ok := s.verifyMFAChallengeToken(req.MFAToken)
	if !ok {
		writeError(w, http.StatusUnauthorized, "sessione 2FA scaduta, ripeti il login")
		return
	}
	cfg, err := s.repo.GetUserMFASettings(r.Context(), userID, wsID)
	if err != nil || !cfg.EmailOTPEnabled {
		writeError(w, http.StatusBadRequest, "OTP via email non attivo su questo account")
		return
	}
	u, err := s.repo.GetUserByID(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "account non trovato")
		return
	}
	if waitSec, err := s.issueAndSendEmailOTP(r.Context(), r, u, "login_mfa", true); err != nil {
		status := http.StatusBadGateway
		if waitSec > 0 {
			status = http.StatusTooManyRequests
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sent":           true,
		"masked_email":   maskEmail(u.Email),
		"expires_in_sec": int(emailOTPTTL.Seconds()),
		"cooldown_sec":   int(emailOTPCooldown.Seconds()),
	})
}

func (s *Server) handleMFAEmailOTPVerify(w http.ResponseWriter, r *http.Request) {
	if s.loginLimiter != nil && !s.loginLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many attempts, retry later")
		return
	}
	var req struct {
		MFAToken string `json:"mfa_token"`
		Code     string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	userID, wsID, ok := s.verifyMFAChallengeToken(req.MFAToken)
	if !ok {
		writeError(w, http.StatusUnauthorized, "sessione 2FA scaduta, ripeti il login")
		return
	}
	cfg, err := s.repo.GetUserMFASettings(r.Context(), userID, wsID)
	if err != nil || !cfg.EmailOTPEnabled {
		writeError(w, http.StatusBadRequest, "OTP via email non attivo su questo account")
		return
	}
	u, err := s.repo.GetUserByID(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "account non trovato")
		return
	}
	if err := s.verifyActiveOTP(r.Context(), u, "login_mfa", req.Code); err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	token, err := s.signJWT(u)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: u.WorkspaceID,
		ActorID:     u.ID,
		Action:      "USER_LOGIN_MFA_EMAIL_OTP",
		TargetType:  "user",
		TargetID:    u.ID,
		Severity:    "info",
	})
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "user": u})
}

func (s *Server) handleMFARecoveryVerify(w http.ResponseWriter, r *http.Request) {
	if s.loginLimiter != nil && !s.loginLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many attempts, retry later")
		return
	}
	var req struct {
		MFAToken     string `json:"mfa_token"`
		RecoveryCode string `json:"recovery_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	userID, _, ok := s.verifyMFAChallengeToken(req.MFAToken)
	if !ok {
		writeError(w, http.StatusUnauthorized, "sessione 2FA scaduta, ripeti il login")
		return
	}
	u, err := s.repo.GetUserByID(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "account non trovato")
		return
	}
	norm := normalizeRecoveryCode(req.RecoveryCode)
	if len(norm) < 8 {
		writeError(w, http.StatusUnauthorized, "codice di recupero non valido")
		return
	}
	consumed, err := s.repo.ConsumeUserRecoveryCode(r.Context(), u.ID, hashRecoveryCode(u.ID, norm))
	if err != nil || !consumed {
		_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
			WorkspaceID: u.WorkspaceID,
			ActorID:     u.ID,
			Action:      "AUTH_MFA_FAILED",
			TargetType:  "user",
			TargetID:    u.ID,
			Severity:    "warning",
			DetailsJSON: `{"method":"recovery_code"}`,
		})
		writeError(w, http.StatusUnauthorized, "codice di recupero errato o gia utilizzato")
		return
	}
	rem, _ := s.repo.CountUnusedRecoveryCodes(r.Context(), u.ID)
	token, err := s.signJWT(u)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: u.WorkspaceID,
		ActorID:     u.ID,
		Action:      "USER_LOGIN_RECOVERY_CODE",
		TargetType:  "user",
		TargetID:    u.ID,
		Severity:    "warning",
		DetailsJSON: fmt.Sprintf(`{"remaining_recovery_codes":%d}`, rem),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"token":                    token,
		"user":                     u,
		"remaining_recovery_codes": rem,
	})
}

func (s *Server) handleAdminResetUserMFA(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	targetID := r.PathValue("id")
	target, err := s.repo.GetUserByID(r.Context(), targetID)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if target.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if target.Role == "super_admin" && claims.Role != "super_admin" {
		writeError(w, http.StatusForbidden, "only super_admin can reset MFA for a super_admin")
		return
	}
	if err := s.repo.ResetUserMFA(r.Context(), target.ID, target.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "USER_MFA_ADMIN_RESET",
		TargetType:  "user",
		TargetID:    target.ID,
		Severity:    "warning",
		DetailsJSON: fmt.Sprintf(`{"target_email":%q}`, target.Email),
	})
	writeJSON(w, http.StatusOK, map[string]any{"reset": true, "user_id": target.ID})
}
