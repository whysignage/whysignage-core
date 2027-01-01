package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/version"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

type ctxKey string

const (
	ctxUserClaims ctxKey = "user_claims"
	ctxDevice     ctxKey = "device"
	ctxRawBody    ctxKey = "raw_body"
)

type UserClaims struct {
	UserID         string `json:"uid"`
	WorkspaceID    string `json:"wid"`
	Email          string `json:"email"`
	Role           string `json:"role"`
	RoleID         string `json:"rid,omitempty"`
	TokenUse       string `json:"use,omitempty"`
	SessionVersion int    `json:"sv,omitempty"`
	jwt.RegisteredClaims
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func clientIP(r *http.Request) string {
	trustProxy := strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_PROXY_HEADERS")), "true")
	return netguard.ExtractClientIPString(r, trustProxy)
}

type ipRateLimiter struct {
	mu      sync.Mutex
	maxHits int
	window  time.Duration
	hits    map[string][]time.Time
}

func newIPRateLimiter(maxHits int, window time.Duration) *ipRateLimiter {
	return &ipRateLimiter{
		maxHits: maxHits,
		window:  window,
		hits:    make(map[string][]time.Time),
	}
}

func (l *ipRateLimiter) Allow(ip string) bool {
	now := time.Now().UTC()
	cutoff := now.Add(-l.window)
	l.mu.Lock()
	defer l.mu.Unlock()
	prev := l.hits[ip]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= l.maxHits {
		l.hits[ip] = kept
		return false
	}
	l.hits[ip] = append(kept, now)
	return true
}

func parseWebPlayerOrigins() []string {
	raw := strings.TrimSpace(os.Getenv("WEB_PLAYER_ORIGINS"))
	if raw == "" {
		return nil
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\r' || r == '\n'
	})
	var out []string
	seen := make(map[string]struct{}, len(fields))
	for _, f := range fields {
		clean := strings.TrimRight(strings.TrimSpace(f), "/")
		if clean == "" || strings.ContainsAny(clean, " \t\r\n;'\"") {
			continue
		}
		if clean == "*" ||
			strings.HasPrefix(clean, "http://") ||
			strings.HasPrefix(clean, "https://") ||
			strings.HasPrefix(clean, "file://") ||
			strings.HasPrefix(clean, "app://") ||
			strings.HasPrefix(clean, "capacitor://") {
			if _, ok := seen[clean]; !ok {
				seen[clean] = struct{}{}
				out = append(out, clean)
			}
		}
	}
	return out
}

func webPlayerFrameAncestorsDirective() string {
	origins := parseWebPlayerOrigins()
	if len(origins) == 0 {
		return "frame-ancestors *"
	}
	for _, o := range origins {
		if o == "*" {
			return "frame-ancestors *"
		}
	}
	return "frame-ancestors 'self' " + strings.Join(origins, " ")
}

func webPlayerMediaPermissionsPolicy() string {
	origins := parseWebPlayerOrigins()
	if len(origins) == 0 {
		return "camera=*, microphone=*, geolocation=()"
	}
	var quoted []string
	for _, o := range origins {
		if o == "*" {
			return "camera=*, microphone=*, geolocation=()"
		}
		quoted = append(quoted, `"`+o+`"`)
	}
	allowList := "self " + strings.Join(quoted, " ")
	return "camera=(" + allowList + "), microphone=(" + allowList + "), geolocation=()"
}

func isDeviceEmbeddableWidgetPath(p string) bool {
	return (strings.HasPrefix(p, "/api/v1/device/plugins/") && strings.Contains(p, "/assets/")) ||
		strings.HasPrefix(p, "/api/v1/device/html5/")
}

func isDOOHPublicMediaPath(p string) bool {
	return strings.HasPrefix(p, "/api/v1/public/adv/dooh/") && strings.HasSuffix(p, "/media")
}

func isSignageBoardPath(p string) bool {
	return p == "/showroom.html" || strings.HasPrefix(p, "/wayfinder/pwa/") ||
		strings.HasPrefix(p, "/queue/board/") ||
		strings.HasPrefix(p, "/menu/board/") ||
		strings.HasPrefix(p, "/weather/board/") ||
		strings.HasPrefix(p, "/airport/board/") ||
		strings.HasPrefix(p, "/train/board/") ||
		strings.HasPrefix(p, "/ops/room/") ||
		strings.HasPrefix(p, "/ops/reviews/") ||
		strings.HasPrefix(p, "/q/") ||
		strings.HasPrefix(p, "/qr/")
}

func (s *Server) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		switch {
		case isDeviceEmbeddableWidgetPath(p):
			w.Header().Set("Permissions-Policy", webPlayerMediaPermissionsPolicy())
			w.Header().Set("Content-Security-Policy", webPlayerFrameAncestorsDirective())
		case isDOOHPublicMediaPath(p):
			// handlePublicAdvDOOHMedia sets strict sandbox CSP with webPlayerFrameAncestorsDirective and omits X-Frame-Options.
		case strings.HasPrefix(p, "/menu/") && r.URL.Query().Get("embed") == "1":
			w.Header().Set("Content-Security-Policy", "frame-ancestors *")
		case strings.HasPrefix(p, "/queue/book/"):
			// Dynamic strict Content-Security-Policy frame-ancestors is applied per location inside handleQueueBookingPage.
		case strings.HasPrefix(p, "/api/v1/public/ops/proxy/"):
			// Authenticated dashboard proxy handles upstream frame-ancestors/X-Frame-Options stripping explicitly.
		case isSignageBoardPath(p):
			w.Header().Set("Content-Security-Policy", webPlayerFrameAncestorsDirective())
		case (strings.HasPrefix(p, "/api/v1/plugins/") && strings.Contains(p, "/assets/")) ||
			strings.HasPrefix(p, "/api/v1/media/html5/") ||
			strings.HasPrefix(p, "/queue/") ||
			strings.HasPrefix(p, "/menu/") ||
			strings.HasPrefix(p, "/weather/") ||
			strings.HasPrefix(p, "/airport/") ||
			strings.HasPrefix(p, "/train/") ||
			strings.HasPrefix(p, "/ops/") ||
			strings.HasPrefix(p, "/sponsor/report/") ||
			strings.HasPrefix(p, "/r/"):
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		default:
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'; object-src 'none'; base-uri 'self'")
			w.Header().Set("Cross-Origin-Opener-Policy", "same-origin-allow-popups")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		allowedRaw := strings.TrimSpace(os.Getenv("CORS_ALLOWED_ORIGINS"))
		reqOrigin := r.Header.Get("Origin")
		if allowedRaw == "" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		} else if reqOrigin != "" {
			for _, allowed := range strings.Split(allowedRaw, ",") {
				if strings.TrimSpace(allowed) == reqOrigin {
					w.Header().Set("Access-Control-Allow-Origin", reqOrigin)
					w.Header().Set("Vary", "Origin")
					break
				}
			}
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Device-ID, X-Device-Timestamp, X-Device-Signature, X-Device-Min-Core-Version, X-WhySignage-Timestamp, X-WhySignage-Nonce, X-WhySignage-Signature, X-WhySignage-API-Key, X-WhySignage-Embed-Token, Mcp-Session-Id, MCP-Protocol-Version, X-Agent-Timestamp, X-Agent-Nonce, X-Agent-Signature, X-WhySignage-Agent-Token")
		w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id, MCP-Protocol-Version, X-WhySignage-Core-Version")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) signJWT(u *db.User) (string, error) {
	sv := 0
	if s.repo != nil && u != nil && u.ID != "" {
		if v, err := s.repo.GetUserSessionVersion(context.Background(), u.ID); err == nil && v > 0 {
			sv = v
		}
	}
	claims := UserClaims{
		UserID:         u.ID,
		WorkspaceID:    u.WorkspaceID,
		Email:          u.Email,
		Role:           u.Role,
		RoleID:         u.RoleID,
		SessionVersion: sv,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   u.ID,
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString(s.jwtSecret)
}

func (s *Server) parseJWT(tokenStr string) (*UserClaims, error) {
	tok, err := jwt.ParseWithClaims(tokenStr, &UserClaims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrTokenSignatureInvalid
		}
		return s.jwtSecret, nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := tok.Claims.(*UserClaims)
	if !ok || !tok.Valid {
		return nil, jwt.ErrTokenInvalidClaims
	}
	if claims.TokenUse != "" && claims.TokenUse != "session" {
		return nil, jwt.ErrTokenInvalidClaims
	}
	return claims, nil
}

func (s *Server) authenticateUserRequest(r *http.Request) (*UserClaims, int, string) {
	domainWS, bound, invalid := s.verifiedDomainWorkspace(r)
	if invalid {
		return nil, http.StatusForbidden, "invalid domain workspace signature"
	}
	tokenStr := ""
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		tokenStr = strings.TrimPrefix(auth, "Bearer ")
	}
	if tokenStr == "" {
		return nil, http.StatusUnauthorized, "missing bearer token"
	}
	claims, err := s.parseJWT(tokenStr)
	if err != nil {
		return nil, http.StatusUnauthorized, "invalid or expired token"
	}
	return s.validateLiveUserClaims(r, claims, domainWS, bound)
}

func (s *Server) validateLiveUserClaims(r *http.Request, claims *UserClaims, domainWS string, bound bool) (*UserClaims, int, string) {
	if dbUser, uErr := s.repo.GetUserByID(r.Context(), claims.UserID); uErr != nil {
		return nil, http.StatusUnauthorized, "user session revoked"
	} else if dbUser != nil {
		if dbUser.ApprovalStatus != "" && dbUser.ApprovalStatus != "approved" {
			return nil, http.StatusForbidden, "account pending administrator approval"
		}
		if curSV, svErr := s.repo.GetUserSessionVersion(r.Context(), dbUser.ID); svErr == nil && claims.SessionVersion < curSV {
			return nil, http.StatusUnauthorized, "user session revoked"
		}
		if claims.WorkspaceID == dbUser.WorkspaceID {
			claims.Role = dbUser.Role
			claims.RoleID = dbUser.RoleID
		} else if dbUser.Role != "super_admin" {
			return nil, http.StatusForbidden, "workspace role mismatch"
		}
	}
	if bound && claims.WorkspaceID != domainWS {
		return nil, http.StatusForbidden, "workspace does not match custom domain"
	}
	return claims, http.StatusOK, ""
}

func (s *Server) requireUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims, code, msg := s.authenticateUserRequest(r)
		if claims == nil {
			writeError(w, code, msg)
			return
		}
		ctx := context.WithValue(r.Context(), ctxUserClaims, claims)
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) signScopedCookieToken(scope, subjectID string, ttl time.Duration) string {
	exp := time.Now().UTC().Add(ttl).Unix()
	payload := scope + "|" + subjectID + "|" + strconv.FormatInt(exp, 10)
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = mac.Write([]byte("ws-subresource-cookie-v1:" + payload))
	return payload + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) verifyScopedCookieToken(tok, expectedScope, expectedSubject string) (string, bool) {
	parts := strings.Split(strings.TrimSpace(tok), ".")
	if len(parts) != 2 {
		return "", false
	}
	fields := strings.Split(parts[0], "|")
	if len(fields) != 3 || fields[0] != expectedScope || (expectedSubject != "" && fields[1] != expectedSubject) {
		return "", false
	}
	expUnix, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || time.Now().UTC().Unix() > expUnix {
		return "", false
	}
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = mac.Write([]byte("ws-subresource-cookie-v1:" + parts[0]))
	expectedSig := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(strings.ToLower(parts[1])), []byte(strings.ToLower(expectedSig))) {
		return "", false
	}
	return fields[1], true
}

func (s *Server) authenticateUserSubresource(w http.ResponseWriter, r *http.Request, kind, targetID, cookiePath string) (string, bool) {
	scope := browserBundleScope(kind, targetID)
	perm := browserBundlePermission(kind)
	name := "ws_subres_u_" + targetID
	if r.Header.Get("Authorization") != "" {
		claims, code, msg := s.authenticateUserRequest(r)
		if claims == nil {
			writeError(w, code, msg)
			return "", false
		}
		if !s.hasBrowserReadPermission(r, claims, perm) {
			writeError(w, http.StatusForbidden, "missing required permission")
			return "", false
		}
		if signed, expiry, err := s.signBrowserGrant(claims, scope); err == nil {
			http.SetCookie(w, &http.Cookie{
				Name: name, Value: signed, Path: cookiePath, HttpOnly: true,
				Secure: browserRequestHTTPS(r), SameSite: http.SameSiteStrictMode,
				Expires: expiry, MaxAge: max(1, int(time.Until(expiry).Seconds())),
			})
		}
		return claims.WorkspaceID, true
	}
	if c, err := r.Cookie(name); err == nil {
		if claims, _, _ := s.authenticateBrowserGrant(r, c.Value, scope); claims != nil &&
			s.hasBrowserReadPermission(r, claims, perm) {
			return claims.WorkspaceID, true
		}
	}
	writeError(w, http.StatusUnauthorized, "missing bearer token or browser bundle grant")
	return "", false
}

func (s *Server) authenticateDeviceSubresource(w http.ResponseWriter, r *http.Request, scope, targetID, cookiePath string) (string, bool) {
	wsID, _, ok := s.authenticateDeviceSubresourceWithDevice(w, r, scope, targetID, cookiePath)
	return wsID, ok
}

func (s *Server) authenticateDeviceSubresourceWithDevice(w http.ResponseWriter, r *http.Request, scope, targetID, cookiePath string) (string, string, bool) {
	if dev, _, _, _ := s.authenticateDevice(r, false); dev != nil {
		isHTTPS := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
		sameSite := http.SameSiteLaxMode
		if isHTTPS {
			sameSite = http.SameSiteNoneMode
		}
		http.SetCookie(w, &http.Cookie{
			Name:     "ws_subres_d_" + targetID,
			Value:    s.signScopedCookieToken(scope+":"+targetID, dev.WorkspaceID+"|"+dev.ID, 15*time.Minute),
			Path:     cookiePath,
			HttpOnly: true,
			Secure:   isHTTPS,
			SameSite: sameSite,
			MaxAge:   900,
		})
		return dev.WorkspaceID, dev.ID, true
	}
	if c, err := r.Cookie("ws_subres_d_" + targetID); err == nil {
		if subject, ok := s.verifyScopedCookieToken(c.Value, scope+":"+targetID, ""); ok {
			parts := strings.SplitN(subject, "|", 2)
			if len(parts) == 2 {
				return parts[0], parts[1], true
			}
			return subject, "", true
		}
	}
	writeError(w, http.StatusUnauthorized, "device authentication required")
	return "", "", false
}

func (s *Server) resolveUserRoleID(ctx context.Context, claims *UserClaims) string {
	if claims == nil {
		return ""
	}
	if strings.TrimSpace(claims.RoleID) != "" {
		if role, err := s.repo.GetRole(ctx, claims.RoleID); err == nil && role.WorkspaceID == claims.WorkspaceID {
			return role.ID
		}
		return ""
	}
	if strings.TrimSpace(claims.Role) != "" {
		if roleObj, err := s.repo.GetRoleBySlug(ctx, claims.WorkspaceID, claims.Role); err == nil {
			return roleObj.ID
		}
	}
	return ""
}

func (s *Server) isAdminUser(r *http.Request, claims *UserClaims) bool {
	if claims.Role == "super_admin" || claims.Role == "admin" {
		return true
	}
	if claims.RoleID != "" {
		if roleObj, err := s.repo.GetRole(r.Context(), claims.RoleID); err == nil && roleObj.WorkspaceID == claims.WorkspaceID {
			return rbac.HasPermission(roleObj.Permissions, rbac.PermAll) || rbac.HasPermission(roleObj.Permissions, rbac.PermUsersManage)
		}
	}
	return false
}

func (s *Server) resolveUserAllowedGroups(ctx context.Context, r *http.Request, claims *UserClaims) []string {
	if claims == nil || s.isAdminUser(r, claims) {
		return nil
	}
	if strings.TrimSpace(claims.RoleID) != "" {
		if roleObj, err := s.repo.GetRole(ctx, claims.RoleID); err == nil && roleObj.WorkspaceID == claims.WorkspaceID {
			return roleObj.AllowedGroupIDs
		}
	}
	if strings.TrimSpace(claims.Role) != "" {
		if roleObj, err := s.repo.GetRoleBySlug(ctx, claims.WorkspaceID, claims.Role); err == nil {
			return roleObj.AllowedGroupIDs
		}
	}
	return nil
}

func canAccessDeviceGroup(allowedGroups []string, groupID string) bool {
	if len(allowedGroups) == 0 {
		return true
	}
	groupID = strings.TrimSpace(groupID)
	return groupID != "" && slices.Contains(allowedGroups, groupID)
}

func (s *Server) resolveUserPermissions(ctx context.Context, claims *UserClaims) []string {
	if claims == nil {
		return nil
	}
	if claims.Role == "super_admin" {
		return []string{rbac.PermAll}
	}
	if claims.RoleID != "" {
		if roleObj, err := s.repo.GetRole(ctx, claims.RoleID); err == nil && roleObj.WorkspaceID == claims.WorkspaceID {
			return roleObj.Permissions
		}
	}
	if claims.Role != "" {
		if roleObj, err := s.repo.GetRoleBySlug(ctx, claims.WorkspaceID, claims.Role); err == nil {
			return roleObj.Permissions
		}
	}
	return nil
}

func (s *Server) requirePermission(perm string, next http.HandlerFunc) http.HandlerFunc {
	return s.requireAnyPermission(next, perm)
}

func (s *Server) requireAnyPermission(next http.HandlerFunc, permsRequired ...string) http.HandlerFunc {
	return s.requireUser(func(w http.ResponseWriter, r *http.Request) {
		claims := r.Context().Value(ctxUserClaims).(*UserClaims)
		perms := s.resolveUserPermissions(r.Context(), claims)
		allowed := false
		for _, p := range permsRequired {
			if rbac.HasPermission(perms, p) {
				allowed = true
				break
			}
		}
		if !allowed {
			need := strings.Join(permsRequired, " or ")
			writeError(w, http.StatusForbidden, "missing required permission: "+need)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if err := s.checkWorkspaceBillingActive(r.Context(), claims.WorkspaceID); err != nil {
				writeError(w, http.StatusPaymentRequired, err.Error())
				return
			}
		}
		next(w, r)
	})
}

func (s *Server) authenticateDevice(r *http.Request, allowPending bool) (*db.Device, []byte, int, string) {
	devID := strings.TrimSpace(r.Header.Get("X-Device-ID"))
	if devID == "" {
		devID = strings.TrimSpace(r.URL.Query().Get("device_id"))
	}
	tsRaw := strings.TrimSpace(r.Header.Get("X-Device-Timestamp"))
	if tsRaw == "" {
		tsRaw = strings.TrimSpace(r.URL.Query().Get("ts"))
	}
	sigB64 := strings.TrimSpace(r.Header.Get("X-Device-Signature"))
	if sigB64 == "" {
		sigB64 = strings.TrimSpace(r.URL.Query().Get("sig"))
	}

	if devID == "" || tsRaw == "" || sigB64 == "" {
		return nil, nil, http.StatusUnauthorized, "missing device authentication headers"
	}
	ts, err := wscrypto.ParseTimestampHeader(tsRaw)
	if err != nil {
		return nil, nil, http.StatusUnauthorized, "invalid device timestamp"
	}

	dev, err := s.repo.GetDevice(r.Context(), devID)
	if err != nil {
		return nil, nil, http.StatusUnauthorized, "unknown device"
	}
	if dev.PairingStatus == "revoked" {
		return nil, nil, http.StatusForbidden, "device revoked"
	}
	if !allowPending && dev.PairingStatus != "approved" {
		return nil, nil, http.StatusForbidden, "device not approved"
	}

	pubBytes, err := wscrypto.DecodeBase64(dev.PubEd25519)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return nil, nil, http.StatusUnauthorized, "invalid device key"
	}

	var body []byte
	if r.Body != nil {
		const maxSignedDeviceBody = 1 << 20
		body, err = io.ReadAll(io.LimitReader(r.Body, maxSignedDeviceBody+1))
		if err != nil {
			return nil, nil, http.StatusBadRequest, "failed to read request body"
		}
		if len(body) > maxSignedDeviceBody {
			return nil, nil, http.StatusRequestEntityTooLarge, "device request body too large"
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
	}

	if err := wscrypto.VerifyDeviceRequest(ed25519.PublicKey(pubBytes), r.Method, r.URL.Path, ts, body, sigB64, 5*time.Minute); err != nil {
		return nil, nil, http.StatusUnauthorized, err.Error()
	}
	return dev, body, http.StatusOK, ""
}

// These discrete signed actions produce side effects which should execute
// once per signed request. Continuous telemetry and playback retain legacy semantics.
func isDiscreteSignedDeviceAction(method, path string) bool {
	if method != http.MethodPost {
		return false
	}
	switch path {
	case "/api/v1/triggers/hid", "/api/v1/device/tamper-alert", "/api/v1/device/ota/report", "/api/v1/device/edge-ai/events":
		return true
	}
	return false
}

// requireDevice authenticates paired or pending devices using Ed25519 request signatures.
func (s *Server) requireDevice(allowPending bool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-WhySignage-Core-Version", version.Normalized())
		dev, body, code, errMsg := s.authenticateDevice(r, allowPending)
		if dev == nil {
			writeError(w, code, errMsg)
			return
		}
		if isDiscreteSignedDeviceAction(r.Method, r.URL.Path) {
			signature := strings.TrimSpace(r.Header.Get("X-Device-Signature"))
			if signature == "" {
				signature = strings.TrimSpace(r.URL.Query().Get("sig"))
			}
			rawSig, err := wscrypto.DecodeBase64(signature)
			if err != nil {
				writeError(w, http.StatusUnauthorized, "invalid device signature")
				return
			}
			fingerprint := sha256.Sum256(append([]byte(dev.ID+"\x00"), rawSig...))
			fresh, err := s.repo.ConsumeReplayNonce(r.Context(), "device:"+hex.EncodeToString(fingerprint[:]), 10*time.Minute+time.Second)
			if err != nil {
				writeError(w, http.StatusServiceUnavailable, "device action temporarily unavailable")
				return
			}
			if !fresh {
				writeJSON(w, http.StatusAccepted, map[string]string{"status": "already_received"})
				return
			}
		}
		ctx := context.WithValue(r.Context(), ctxDevice, dev)
		ctx = context.WithValue(ctx, ctxRawBody, body)
		next(w, r.WithContext(ctx))
	}
}
