package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/whysignage/whysignage-core/internal/mailguard"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/notify"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

const (
	passwordResetTTL       = 30 * time.Minute
	passwordResetCooldown  = 60 * time.Second
	passwordResetWindow    = 15 * time.Minute
	passwordResetWindowMax = 5
	userRegistrationTTL    = 24 * time.Hour
)

func (s *Server) registerV250AuthRecoveryRoutes(mux *http.ServeMux) {
	// Public pre-session recovery & tenant self-registration endpoints
	mux.HandleFunc("POST /api/v1/auth/password-reset/request", s.handlePasswordResetRequest)
	mux.HandleFunc("POST /api/v1/auth/password-reset/confirm", s.handlePasswordResetConfirm)
	mux.HandleFunc("POST /api/v1/auth/register/request", s.handleUserRegistrationRequest)
	mux.HandleFunc("POST /api/v1/auth/register/confirm", s.handleUserRegistrationConfirm)

	// Workspace admin policy & user recovery controls
	mux.HandleFunc("GET /api/v1/workspace/auth-policy", s.requireAnyPermission(s.handleGetWorkspaceAuthPolicy, rbac.PermWorkspaceManage, rbac.PermUsersManage))
	mux.HandleFunc("PUT /api/v1/workspace/auth-policy", s.requirePermission(rbac.PermWorkspaceManage, s.handleUpdateWorkspaceAuthPolicy))
	mux.HandleFunc("POST /api/v1/users/{id}/password-reset", s.requirePermission(rbac.PermUsersManage, s.handleAdminSendUserPasswordReset))
}

func generateRecoverySecretToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func hashAuthRecoveryToken(purpose, rawToken string) string {
	sum := sha256.Sum256([]byte("ws-" + purpose + "-v1|" + strings.TrimSpace(rawToken)))
	return hex.EncodeToString(sum[:])
}

func sanitizePortalHost(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" || strings.ContainsAny(clean, " \t\r\n/@\\") {
		return ""
	}
	for _, r := range clean {
		if unicode.IsControl(r) {
			return ""
		}
	}
	if h, p, err := net.SplitHostPort(clean); err == nil {
		if h == "" || strings.ContainsAny(h, "/@\\") {
			return ""
		}
		if p == "443" || p == "80" {
			return strings.TrimSuffix(strings.ToLower(h), ".")
		}
		return strings.TrimSuffix(strings.ToLower(h), ".") + ":" + p
	}
	return strings.TrimSuffix(strings.ToLower(clean), ".")
}

func (s *Server) resolvePortalOrigin(ctx context.Context, r *http.Request, workspaceID string, bound bool) string {
	if bound && r != nil {
		// bound is true ONLY when verifiedDomainWorkspace(r) cryptographically verified
		// X-WhySignage-Domain-Signature over r.Host from the trusted reverse proxy.
		if host := sanitizePortalHost(r.Host); host != "" {
			scheme := "https"
			if r.TLS == nil && !strings.EqualFold(strings.TrimSpace(os.Getenv("PUBLIC_SCHEME")), "https") &&
				!(strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_PROXY_HEADERS")), "true") && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")) {
				if isLoopbackHostOnly(host) {
					scheme = "http"
				}
			}
			return scheme + "://" + host
		}
	}
	// Prefer a verified white-label custom domain configured for this workspace so emails never leak the shared host.
	s.hooksMu.RLock()
	bp := s.brandingProvider
	s.hooksMu.RUnlock()
	if bp != nil && workspaceID != "" {
		if b, err := bp.ResolveBranding(ctx, workspaceID, ""); err == nil {
			if dom := sanitizePortalHost(b.Domain); dom != "" {
				return "https://" + dom
			}
		}
	}
	// Resolve strictly from trusted server-side configuration (PUBLIC_BASE_URL, PUBLIC_ORIGIN,
	// verified workspace branding, or explicit https CORS_ALLOWED_ORIGINS). Never trust r.Host.
	if base, ok := s.configuredPublicBaseURL(ctx, workspaceID); ok {
		return base
	}
	scheme := "http"
	if strings.EqualFold(strings.TrimSpace(os.Getenv("PUBLIC_SCHEME")), "https") ||
		(r != nil && r.TLS != nil) ||
		(r != nil && strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_PROXY_HEADERS")), "true") &&
			strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")) {
		scheme = "https"
	}
	// Only permit loopback r.Host for local developer browser workflows; never reflect arbitrary hosts.
	if r != nil {
		if host := sanitizePortalHost(r.Host); host != "" && isLoopbackHostOnly(host) {
			return scheme + "://" + host
		}
	}
	return "http://localhost:8080"
}

func formatPasswordResetEmail(locale, brandName, resetURL, ip string) (subject, body string) {
	if strings.TrimSpace(brandName) == "" {
		brandName = "WhySignage"
	}
	loc := strings.ToLower(strings.TrimSpace(locale))
	if idx := strings.IndexByte(loc, '-'); idx > 0 {
		loc = loc[:idx]
	}
	ts := time.Now().UTC().Format("2006-01-02 15:04:05 UTC")
	switch loc {
	case "it":
		subject = fmt.Sprintf("[%s] Reimposta la tua password", brandName)
		body = fmt.Sprintf("Abbiamo ricevuto una richiesta per reimpostare la password del tuo account su %s.\n\nApri questo link monouso entro 30 minuti per impostare una nuova password:\n%s\n\nRichiesta ricevuta il %s da IP %s.\nSe non hai richiesto tu il reset, puoi ignorare questa email: la tua password attuale resterà invariata.",
			brandName, resetURL, ts, ip)
	case "es":
		subject = fmt.Sprintf("[%s] Restablece tu contraseña", brandName)
		body = fmt.Sprintf("Hemos recibido una solicitud para restablecer la contraseña de tu cuenta en %s.\n\nAbre este enlace de un solo uso en los próximos 30 minutos:\n%s\n\nSolicitud recibida el %s desde la IP %s.\nSi no solicitaste este cambio, ignora este mensaje.",
			brandName, resetURL, ts, ip)
	case "fr":
		subject = fmt.Sprintf("[%s] Réinitialisez votre mot de passe", brandName)
		body = fmt.Sprintf("Nous avons reçu une demande de réinitialisation de mot de passe pour votre compte sur %s.\n\nOuvrez ce lien à usage unique dans les 30 prochaines minutes :\n%s\n\nDemande reçue le %s depuis l'IP %s.\nSi vous n'êtes pas à l'origine de cette demande, ignorez cet e-mail.",
			brandName, resetURL, ts, ip)
	case "de":
		subject = fmt.Sprintf("[%s] Passwort zurücksetzen", brandName)
		body = fmt.Sprintf("Wir haben eine Anfrage zum Zurücksetzen Ihres Passworts bei %s erhalten.\n\nÖffnen Sie diesen einmaligen Link innerhalb von 30 Minuten:\n%s\n\nAnfrage am %s von IP %s.\nWenn Sie dies nicht angefordert haben, können Sie diese E-Mail ignorieren.",
			brandName, resetURL, ts, ip)
	default:
		subject = fmt.Sprintf("[%s] Reset your password", brandName)
		body = fmt.Sprintf("We received a request to reset the password for your %s account.\n\nOpen this single-use link within 30 minutes to set a new password:\n%s\n\nRequested at %s from IP %s.\nIf you did not request a password reset, you can safely ignore this email.",
			brandName, resetURL, ts, ip)
	}
	return subject, body
}

func formatUserRegistrationEmail(locale, brandName, name, registerURL string) (subject, body string) {
	if strings.TrimSpace(brandName) == "" {
		brandName = "WhySignage"
	}
	loc := strings.ToLower(strings.TrimSpace(locale))
	if idx := strings.IndexByte(loc, '-'); idx > 0 {
		loc = loc[:idx]
	}
	switch loc {
	case "it":
		subject = fmt.Sprintf("[%s] Conferma la tua registrazione", brandName)
		body = fmt.Sprintf("Ciao %s,\n\nConferma il tuo indirizzo email per attivare il tuo account su %s:\n%s\n\nIl link scade tra 24 ore. Se non hai richiesto tu questa registrazione, ignora questa email.",
			name, brandName, registerURL)
	case "es":
		subject = fmt.Sprintf("[%s] Confirma tu registro", brandName)
		body = fmt.Sprintf("Hola %s,\n\nConfirma tu correo electrónico para activar tu cuenta en %s:\n%s\n\nEl enlace caduca en 24 horas. Si no solicitaste este registro, ignora este mensaje.",
			name, brandName, registerURL)
	case "fr":
		subject = fmt.Sprintf("[%s] Confirmez votre inscription", brandName)
		body = fmt.Sprintf("Bonjour %s,\n\nConfirmez votre adresse e-mail pour activer votre compte sur %s :\n%s\n\nCe lien expire dans 24 heures.",
			name, brandName, registerURL)
	case "de":
		subject = fmt.Sprintf("[%s] Registrierung bestätigen", brandName)
		body = fmt.Sprintf("Hallo %s,\n\nBestätigen Sie Ihre E-Mail-Adresse, um Ihr Konto bei %s zu aktivieren:\n%s\n\nDer Link ist 24 Stunden gültig.",
			name, brandName, registerURL)
	default:
		subject = fmt.Sprintf("[%s] Confirm your account registration", brandName)
		body = fmt.Sprintf("Hello %s,\n\nConfirm your email address to activate your account on %s:\n%s\n\nThis link expires in 24 hours. If you did not request this account, you can safely ignore this email.",
			name, brandName, registerURL)
	}
	return subject, body
}

func (s *Server) handlePasswordResetRequest(w http.ResponseWriter, r *http.Request) {
	domainWS, bound, invalid := s.verifiedDomainWorkspace(r)
	if invalid {
		writeError(w, http.StatusForbidden, "invalid domain workspace signature")
		return
	}
	if s.recoveryLimiter != nil && !s.recoveryLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many password reset requests, retry later")
		return
	}
	var req struct {
		mailguard.Form
		Email  string `json:"email"`
		Locale string `json:"locale"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	cleanEmail := strings.ToLower(strings.TrimSpace(req.Email))
	if !validProvisionEmail(cleanEmail) {
		writeError(w, http.StatusBadRequest, "valid email required")
		return
	}

	// Uniform 200 OK response prevents email & tenant enumeration.
	respondOK := func() {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}

	if !req.Allow(&s.mailGate, w, "reset", clientIP(r)) {
		return
	}
	if err := mailguard.Auth("reset", clientIP(r), cleanEmail); err != nil {
		respondOK()
		return
	}
	ctx := r.Context()
	u, err := s.repo.GetUserByEmail(ctx, cleanEmail)
	if err != nil || u == nil {
		respondOK()
		return
	}
	if bound && u.WorkspaceID != domainWS {
		respondOK()
		return
	}
	if u.ApprovalStatus != "" && u.ApprovalStatus != "approved" {
		respondOK()
		return
	}

	pol, pErr := s.repo.GetWorkspaceAuthPolicy(ctx, u.WorkspaceID)
	if pErr != nil || !pol.AllowPasswordReset {
		_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
			WorkspaceID: u.WorkspaceID,
			ActorID:     u.ID,
			Action:      "AUTH_PASSWORD_RESET_BLOCKED_BY_POLICY",
			TargetType:  "user",
			TargetID:    u.ID,
			Severity:    "warning",
			DetailsJSON: fmt.Sprintf(`{"ip":%q}`, clientIP(r)),
		})
		respondOK()
		return
	}

	if lastAt, ok, lErr := s.repo.GetLastPasswordResetCreatedAt(ctx, u.ID); lErr == nil && ok {
		if time.Since(lastAt) < passwordResetCooldown {
			respondOK()
			return
		}
	}
	if recent, cErr := s.repo.CountRecentPasswordResets(ctx, u.ID, time.Now().UTC().Add(-passwordResetWindow)); cErr == nil && recent >= passwordResetWindowMax {
		respondOK()
		return
	}

	smtpCfg, _, smtpOK := s.resolveWorkspaceAuthSMTP(ctx, u.WorkspaceID)
	if !smtpOK {
		respondOK()
		return
	}

	rawToken, err := generateRecoverySecretToken()
	if err != nil {
		respondOK()
		return
	}
	rec := &db.PasswordResetToken{
		UserID:      u.ID,
		WorkspaceID: u.WorkspaceID,
		TokenHash:   hashAuthRecoveryToken("pw-reset", rawToken),
		InitiatedBy: "self",
		RequestIP:   clientIP(r),
		ExpiresAt:   time.Now().UTC().Add(passwordResetTTL).Format(time.RFC3339),
	}
	if err := s.repo.CreatePasswordResetToken(ctx, rec); err != nil {
		respondOK()
		return
	}

	effLocale := strings.TrimSpace(req.Locale)
	if effLocale == "" {
		effLocale = u.Locale
	}
	if normLoc, ok := normalizeSupportedLocale(effLocale); ok {
		effLocale = normLoc
	} else {
		effLocale = "en"
	}
	origin := s.resolvePortalOrigin(ctx, r, u.WorkspaceID, bound)
	resetURL := origin + "/?reset_token=" + url.QueryEscape(rawToken) + "&lang=" + url.QueryEscape(effLocale)
	brandName := s.effectiveAuthBrandName(ctx, r, u.WorkspaceID)
	subject, body := formatPasswordResetEmail(effLocale, brandName, resetURL, clientIP(r))
	smtpCfg.To = u.Email
	if sendErr := notify.SendChannel(ctx, smtpCfg, subject, body, "reset"); sendErr == nil {
		_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
			WorkspaceID: u.WorkspaceID,
			ActorID:     u.ID,
			Action:      "AUTH_PASSWORD_RESET_REQUESTED",
			TargetType:  "user",
			TargetID:    u.ID,
			Severity:    "info",
			DetailsJSON: fmt.Sprintf(`{"ip":%q,"initiated_by":"self"}`, clientIP(r)),
		})
	}
	respondOK()
}

func (s *Server) handlePasswordResetConfirm(w http.ResponseWriter, r *http.Request) {
	domainWS, bound, invalid := s.verifiedDomainWorkspace(r)
	if invalid {
		writeError(w, http.StatusForbidden, "invalid domain workspace signature")
		return
	}
	if s.loginLimiter != nil && !s.loginLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many attempts, retry later")
		return
	}
	var req struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	rawTok := strings.TrimSpace(req.Token)
	if len(rawTok) < 32 {
		writeError(w, http.StatusBadRequest, "link di reset non valido o scaduto")
		return
	}
	if len(req.NewPassword) < 8 || len(req.NewPassword) > 1024 {
		writeError(w, http.StatusBadRequest, "la nuova password deve contenere almeno 8 caratteri")
		return
	}

	ctx := r.Context()
	tokenHash := hashAuthRecoveryToken("pw-reset", rawTok)
	tok, err := s.repo.GetPasswordResetTokenByHash(ctx, tokenHash)
	if err != nil || tok.UsedAt != "" {
		writeError(w, http.StatusBadRequest, "link di reset non valido o scaduto")
		return
	}
	exp, expErr := time.Parse(time.RFC3339, tok.ExpiresAt)
	if expErr != nil || !time.Now().UTC().Before(exp) {
		writeError(w, http.StatusBadRequest, "link di reset non valido o scaduto")
		return
	}
	if bound && tok.WorkspaceID != domainWS {
		writeError(w, http.StatusForbidden, "token non valido per questo dominio")
		return
	}
	if tok.InitiatedBy == "self" {
		if pol, pErr := s.repo.GetWorkspaceAuthPolicy(ctx, tok.WorkspaceID); pErr == nil && pol != nil && !pol.AllowPasswordReset {
			writeError(w, http.StatusForbidden, "il recupero password self-service è disabilitato per questo tenant")
			return
		}
	}

	u, err := s.repo.GetUserByID(ctx, tok.UserID)
	if err != nil || u == nil {
		writeError(w, http.StatusBadRequest, "link di reset non valido o scaduto")
		return
	}
	if u.ApprovalStatus != "" && u.ApprovalStatus != "approved" {
		writeError(w, http.StatusForbidden, "account in attesa di approvazione da parte dell'amministratore")
		return
	}
	hashed, err := wscrypto.HashPassword(req.NewPassword)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.repo.ConsumePasswordResetToken(ctx, tokenHash); err != nil {
		writeError(w, http.StatusBadRequest, "link di reset già utilizzato o scaduto")
		return
	}
	if err := s.repo.UpdateUserProfile(ctx, u.ID, "", "", hashed); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = s.repo.BumpUserSessionVersion(ctx, u.ID)
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: u.WorkspaceID,
		ActorID:     u.ID,
		Action:      "USER_PASSWORD_RESET_COMPLETED",
		TargetType:  "user",
		TargetID:    u.ID,
		Severity:    "warning",
		DetailsJSON: fmt.Sprintf(`{"initiated_by":%q,"ip":%q}`, tok.InitiatedBy, clientIP(r)),
	})

	updated, _ := s.repo.GetUserByID(ctx, u.ID)
	if updated == nil {
		updated = u
	}
	// Preserve 2FA: if Passkey MFA or Email OTP is active on this account, require MFA step-up before issuing session JWT.
	if handled := s.maybeRespondLoginMFA(w, r, updated); handled {
		return
	}
	jwtTok, err := s.signJWT(updated)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token": jwtTok,
		"user":  updated,
	})
}

func (s *Server) handleUserRegistrationRequest(w http.ResponseWriter, r *http.Request) {
	domainWS, bound, invalid := s.verifiedDomainWorkspace(r)
	if invalid {
		writeError(w, http.StatusForbidden, "invalid domain workspace signature")
		return
	}
	if s.recoveryLimiter != nil && !s.recoveryLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many registration requests, retry later")
		return
	}
	if s.remoteWorkspacePolicy() != nil && !bound {
		writeError(w, http.StatusForbidden, "tenant user registration is only available on the tenant portal domain")
		return
	}

	ctx := r.Context()
	targetWSID := domainWS
	if !bound {
		ws, err := s.repo.GetDefaultWorkspace(ctx)
		if err != nil || ws == nil {
			writeError(w, http.StatusServiceUnavailable, "workspace unavailable")
			return
		}
		targetWSID = ws.ID
	}

	pol, err := s.repo.GetWorkspaceAuthPolicy(ctx, targetWSID)
	if err != nil || !pol.AllowUserRegistration {
		writeError(w, http.StatusForbidden, "la registrazione di nuovi utenti è disabilitata per questo tenant")
		return
	}

	existingUsers, _ := s.repo.ListUsers(ctx, targetWSID)
	if qErr := s.checkWorkspaceQuota(ctx, targetWSID, "users", int64(len(existingUsers))); qErr != nil {
		writeError(w, http.StatusPaymentRequired, qErr.Error())
		return
	}

	smtpCfg, _, smtpOK := s.resolveWorkspaceAuthSMTP(ctx, targetWSID)
	if !smtpOK {
		writeError(w, http.StatusServiceUnavailable, "server SMTP non configurato per la verifica email")
		return
	}

	var req struct {
		mailguard.Form
		Email  string `json:"email"`
		Name   string `json:"name"`
		Locale string `json:"locale"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	cleanEmail := strings.ToLower(strings.TrimSpace(req.Email))
	cleanName := strings.TrimSpace(req.Name)
	if !validProvisionEmail(cleanEmail) || !validProvisionText(cleanName, 1, 80) {
		writeError(w, http.StatusBadRequest, "valid email and name required")
		return
	}
	if s.isDisposableEmailBlockEnabled() {
		s.hooksMu.RLock()
		dg := s.disposableGuard
		s.hooksMu.RUnlock()
		if dg != nil {
			if err := dg.ValidateEmail(ctx, cleanEmail, req.Locale); err != nil {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]string{
					"error": err.Error(),
					"code":  "disposable_email_not_allowed",
				})
				return
			}
		}
	}

	if !req.Allow(&s.mailGate, w, "register", clientIP(r)) {
		return
	}
	if err := mailguard.Auth("register", clientIP(r), cleanEmail); err != nil {
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
		return
	}
	// Anti-enumeration: do not reveal if email already exists.
	if existing, _ := s.repo.GetUserByEmail(ctx, cleanEmail); existing != nil {
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
		return
	}

	effLocale := strings.TrimSpace(req.Locale)
	if normLoc, ok := normalizeSupportedLocale(effLocale); ok {
		effLocale = normLoc
	} else {
		effLocale = "en"
	}
	safeRole, ok := db.NormalizeRegistrationDefaultRole(pol.RegistrationDefaultRole)
	if !ok {
		safeRole = "viewer"
	}
	rawToken, err := generateRecoverySecretToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed generating token")
		return
	}
	regTok := &db.UserRegistrationToken{
		WorkspaceID: targetWSID,
		Email:       cleanEmail,
		Name:        cleanName,
		Locale:      effLocale,
		Role:        safeRole,
		TokenHash:   hashAuthRecoveryToken("user-reg", rawToken),
		RequestIP:   clientIP(r),
		ExpiresAt:   time.Now().UTC().Add(userRegistrationTTL).Format(time.RFC3339),
	}
	if err := s.repo.CreateUserRegistrationToken(ctx, regTok); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	origin := s.resolvePortalOrigin(ctx, r, targetWSID, bound)
	registerURL := origin + "/?register_token=" + url.QueryEscape(rawToken) + "&lang=" + url.QueryEscape(effLocale)
	brandName := s.effectiveAuthBrandName(ctx, r, targetWSID)
	subject, body := formatUserRegistrationEmail(effLocale, brandName, cleanName, registerURL)
	smtpCfg.To = cleanEmail
	if err := notify.SendChannel(ctx, smtpCfg, subject, body, "register"); err != nil {
		writeError(w, http.StatusServiceUnavailable, "impossibile inviare l'email di verifica")
		return
	}
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: targetWSID,
		ActorID:     cleanEmail,
		Action:      "AUTH_USER_REGISTRATION_REQUESTED",
		TargetType:  "user",
		TargetID:    cleanEmail,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"ip":%q,"role":%q}`, clientIP(r), safeRole),
	})
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (s *Server) handleUserRegistrationConfirm(w http.ResponseWriter, r *http.Request) {
	domainWS, bound, invalid := s.verifiedDomainWorkspace(r)
	if invalid {
		writeError(w, http.StatusForbidden, "invalid domain workspace signature")
		return
	}
	if s.loginLimiter != nil && !s.loginLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many attempts, retry later")
		return
	}
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	rawTok := strings.TrimSpace(req.Token)
	if len(rawTok) < 32 {
		writeError(w, http.StatusBadRequest, "link di registrazione non valido o scaduto")
		return
	}
	if len(req.Password) < 8 || len(req.Password) > 1024 {
		writeError(w, http.StatusBadRequest, "la password deve contenere almeno 8 caratteri")
		return
	}

	ctx := r.Context()
	tokenHash := hashAuthRecoveryToken("user-reg", rawTok)
	regTok, err := s.repo.GetUserRegistrationTokenByHash(ctx, tokenHash)
	if err != nil || regTok.UsedAt != "" {
		writeError(w, http.StatusBadRequest, "link di registrazione non valido o scaduto")
		return
	}
	exp, expErr := time.Parse(time.RFC3339, regTok.ExpiresAt)
	if expErr != nil || !time.Now().UTC().Before(exp) {
		writeError(w, http.StatusBadRequest, "link di registrazione non valido o scaduto")
		return
	}
	if bound && regTok.WorkspaceID != domainWS {
		writeError(w, http.StatusForbidden, "token non valido per questo dominio")
		return
	}
	pol, err := s.repo.GetWorkspaceAuthPolicy(ctx, regTok.WorkspaceID)
	if err != nil || !pol.AllowUserRegistration {
		writeError(w, http.StatusForbidden, "la registrazione di nuovi utenti è disabilitata per questo tenant")
		return
	}
	if s.isDisposableEmailBlockEnabled() {
		s.hooksMu.RLock()
		dg := s.disposableGuard
		s.hooksMu.RUnlock()
		if dg != nil {
			if err := dg.ValidateEmail(ctx, regTok.Email, regTok.Locale); err != nil {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]string{
					"error": err.Error(),
					"code":  "disposable_email_not_allowed",
				})
				return
			}
		}
	}

	existingUsers, _ := s.repo.ListUsers(ctx, regTok.WorkspaceID)
	if qErr := s.checkWorkspaceQuota(ctx, regTok.WorkspaceID, "users", int64(len(existingUsers))); qErr != nil {
		writeError(w, http.StatusPaymentRequired, qErr.Error())
		return
	}
	if existing, _ := s.repo.GetUserByEmail(ctx, regTok.Email); existing != nil {
		writeError(w, http.StatusConflict, "questa email è già registrata")
		return
	}

	hashed, err := wscrypto.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.repo.ConsumeUserRegistrationToken(ctx, tokenHash); err != nil {
		writeError(w, http.StatusBadRequest, "link di registrazione già utilizzato o scaduto")
		return
	}

	safeRole, ok := db.NormalizeRegistrationDefaultRole(regTok.Role)
	if !ok {
		safeRole = "viewer"
	}
	approvalStatus := "approved"
	if pol.RequireUserApproval {
		approvalStatus = "pending"
	}
	u := &db.User{
		WorkspaceID:    regTok.WorkspaceID,
		Email:          regTok.Email,
		Name:           regTok.Name,
		PasswordHash:   hashed,
		Role:           safeRole,
		Locale:         regTok.Locale,
		ApprovalStatus: approvalStatus,
	}
	if err := s.repo.CreateUser(ctx, u); err != nil {
		writeError(w, http.StatusConflict, "impossibile creare l'account")
		return
	}

	s.sendUserRegistrationNotificationEmails(ctx, r, pol, bound, u, pol.RequireUserApproval)

	if pol.RequireUserApproval {
		_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
			WorkspaceID: u.WorkspaceID,
			ActorID:     u.ID,
			Action:      "USER_REGISTRATION_PENDING_APPROVAL",
			TargetType:  "user",
			TargetID:    u.ID,
			Severity:    "info",
			DetailsJSON: fmt.Sprintf(`{"email":%q,"role":%q,"ip":%q}`, u.Email, u.Role, clientIP(r)),
		})
		writeJSON(w, http.StatusAccepted, map[string]any{
			"pending_approval": true,
			"email":            u.Email,
			"message":          "Registrazione confermata. Il tuo account è in attesa di approvazione da parte dell'amministratore.",
		})
		return
	}

	jwtTok, err := s.signJWT(u)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: u.WorkspaceID,
		ActorID:     u.ID,
		Action:      "USER_SELF_REGISTERED",
		TargetType:  "user",
		TargetID:    u.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"email":%q,"role":%q,"ip":%q}`, u.Email, u.Role, clientIP(r)),
	})
	writeJSON(w, http.StatusCreated, map[string]any{
		"token": jwtTok,
		"user":  u,
	})
}

func (s *Server) handleGetWorkspaceAuthPolicy(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ctx := r.Context()
	pol, err := s.repo.GetWorkspaceAuthPolicy(ctx, claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, smtpSrc, smtpOK := s.resolveWorkspaceAuthSMTP(ctx, claims.WorkspaceID)
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace_id":               pol.WorkspaceID,
		"allow_password_reset":       pol.AllowPasswordReset,
		"allow_user_registration":    pol.AllowUserRegistration,
		"registration_default_role":  pol.RegistrationDefaultRole,
		"require_user_approval":      pol.RequireUserApproval,
		"registration_notify_mode":   pol.RegistrationNotifyMode,
		"registration_notify_emails": pol.RegistrationNotifyEmails,
		"updated_at":                 pol.UpdatedAt,
		"smtp_configured":            smtpOK,
		"smtp_source":                smtpSrc,
	})
}

func (s *Server) handleUpdateWorkspaceAuthPolicy(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ctx := r.Context()
	if err := s.checkWorkspaceBillingActive(ctx, claims.WorkspaceID); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	var req struct {
		AllowPasswordReset       *bool   `json:"allow_password_reset"`
		AllowUserRegistration    *bool   `json:"allow_user_registration"`
		RegistrationDefaultRole  *string `json:"registration_default_role"`
		RequireUserApproval      *bool   `json:"require_user_approval"`
		RegistrationNotifyMode   *string `json:"registration_notify_mode"`
		RegistrationNotifyEmails *string `json:"registration_notify_emails"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	pol, err := s.repo.GetWorkspaceAuthPolicy(ctx, claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.AllowPasswordReset != nil {
		pol.AllowPasswordReset = *req.AllowPasswordReset
	}
	if req.AllowUserRegistration != nil {
		pol.AllowUserRegistration = *req.AllowUserRegistration
	}
	if req.RegistrationDefaultRole != nil {
		normRole, ok := db.NormalizeRegistrationDefaultRole(*req.RegistrationDefaultRole)
		if !ok {
			writeError(w, http.StatusBadRequest, "registration_default_role must be viewer or editor")
			return
		}
		pol.RegistrationDefaultRole = normRole
	}
	if req.RequireUserApproval != nil {
		pol.RequireUserApproval = *req.RequireUserApproval
	}
	if req.RegistrationNotifyMode != nil {
		normMode, ok := db.NormalizeRegistrationNotifyMode(*req.RegistrationNotifyMode)
		if !ok {
			writeError(w, http.StatusBadRequest, "registration_notify_mode must be none, admins, custom, or admins_and_custom")
			return
		}
		pol.RegistrationNotifyMode = normMode
	}
	if req.RegistrationNotifyEmails != nil {
		parsed, pErr := parseEmailList(*req.RegistrationNotifyEmails)
		if pErr != nil {
			writeError(w, http.StatusBadRequest, pErr.Error())
			return
		}
		pol.RegistrationNotifyEmails = strings.Join(parsed, ", ")
	}
	if err := s.repo.UpsertWorkspaceAuthPolicy(ctx, pol); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "WORKSPACE_AUTH_POLICY_UPDATED",
		TargetType:  "workspace",
		TargetID:    claims.WorkspaceID,
		Severity:    "warning",
		DetailsJSON: fmt.Sprintf(`{"allow_password_reset":%v,"allow_user_registration":%v,"registration_default_role":%q,"require_user_approval":%v,"registration_notify_mode":%q}`,
			pol.AllowPasswordReset, pol.AllowUserRegistration, pol.RegistrationDefaultRole, pol.RequireUserApproval, pol.RegistrationNotifyMode),
	})
	_, smtpSrc, smtpOK := s.resolveWorkspaceAuthSMTP(ctx, claims.WorkspaceID)
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace_id":               pol.WorkspaceID,
		"allow_password_reset":       pol.AllowPasswordReset,
		"allow_user_registration":    pol.AllowUserRegistration,
		"registration_default_role":  pol.RegistrationDefaultRole,
		"require_user_approval":      pol.RequireUserApproval,
		"registration_notify_mode":   pol.RegistrationNotifyMode,
		"registration_notify_emails": pol.RegistrationNotifyEmails,
		"updated_at":                 pol.UpdatedAt,
		"smtp_configured":            smtpOK,
		"smtp_source":                smtpSrc,
	})
}

func (s *Server) handleAdminSendUserPasswordReset(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	ctx := r.Context()
	if err := s.checkWorkspaceBillingActive(ctx, claims.WorkspaceID); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	targetID := r.PathValue("id")
	target, err := s.repo.GetUserByID(ctx, targetID)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if target.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if target.Role == "super_admin" && claims.Role != "super_admin" {
		writeError(w, http.StatusForbidden, "only super_admin can send password reset for a super_admin")
		return
	}
	smtpCfg, _, smtpOK := s.resolveWorkspaceAuthSMTP(ctx, claims.WorkspaceID)
	if !smtpOK {
		writeError(w, http.StatusBadRequest, "server SMTP non configurato: abilitalo in Governance -> Notifiche Email (SMTP)")
		return
	}
	rawToken, err := generateRecoverySecretToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed generating token")
		return
	}
	rec := &db.PasswordResetToken{
		UserID:      target.ID,
		WorkspaceID: target.WorkspaceID,
		TokenHash:   hashAuthRecoveryToken("pw-reset", rawToken),
		InitiatedBy: "admin",
		RequestIP:   clientIP(r),
		ExpiresAt:   time.Now().UTC().Add(passwordResetTTL).Format(time.RFC3339),
	}
	if err := s.repo.CreatePasswordResetToken(ctx, rec); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	_, bound, _ := s.verifiedDomainWorkspace(r)
	effLocale := target.Locale
	if normLoc, ok := normalizeSupportedLocale(effLocale); ok {
		effLocale = normLoc
	} else {
		effLocale = "en"
	}
	origin := s.resolvePortalOrigin(ctx, r, target.WorkspaceID, bound)
	resetURL := origin + "/?reset_token=" + url.QueryEscape(rawToken) + "&lang=" + url.QueryEscape(effLocale)
	brandName := s.effectiveAuthBrandName(ctx, r, target.WorkspaceID)
	subject, body := formatPasswordResetEmail(effLocale, brandName, resetURL, clientIP(r))
	smtpCfg.To = target.Email
	if err := notify.SendChannel(ctx, smtpCfg, subject, body, "admin-reset"); err != nil {
		writeError(w, http.StatusBadGateway, "invio email reset password via SMTP fallito: "+err.Error())
		return
	}
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "USER_PASSWORD_RESET_ADMIN_SENT",
		TargetType:  "user",
		TargetID:    target.ID,
		Severity:    "warning",
		DetailsJSON: fmt.Sprintf(`{"target_email":%q}`, target.Email),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"sent":  true,
		"email": target.Email,
	})
}
