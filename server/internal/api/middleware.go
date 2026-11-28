package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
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
	UserID      string `json:"uid"`
	WorkspaceID string `json:"wid"`
	Email       string `json:"email"`
	Role        string `json:"role"`
	RoleID      string `json:"rid,omitempty"`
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
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		parts := strings.Split(fwd, ",")
		return strings.TrimSpace(parts[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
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

func (s *Server) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if strings.HasPrefix(r.URL.Path, "/wayfinder/pwa/") ||
			(strings.HasPrefix(r.URL.Path, "/api/v1/plugins/") && strings.Contains(r.URL.Path, "/assets/")) ||
			strings.HasPrefix(r.URL.Path, "/api/v1/media/html5/") {
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		} else {
			w.Header().Set("X-Frame-Options", "DENY")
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
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Device-ID, X-Device-Timestamp, X-Device-Signature, X-WhySignage-Timestamp, X-WhySignage-Nonce, X-WhySignage-Signature, X-WhySignage-API-Key")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) signJWT(u *db.User) (string, error) {
	claims := UserClaims{
		UserID:      u.ID,
		WorkspaceID: u.WorkspaceID,
		Email:       u.Email,
		Role:        u.Role,
		RoleID:      u.RoleID,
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
	return claims, nil
}

func (s *Server) requireUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tokenStr := ""
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
			tokenStr = strings.TrimPrefix(auth, "Bearer ")
		} else if q := r.URL.Query().Get("token"); q != "" {
			tokenStr = q
		}
		if tokenStr == "" {
			writeError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		claims, err := s.parseJWT(tokenStr)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		ctx := context.WithValue(r.Context(), ctxUserClaims, claims)
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) resolveUserRoleID(ctx context.Context, claims *UserClaims) string {
	if claims == nil {
		return ""
	}
	if strings.TrimSpace(claims.RoleID) != "" {
		return claims.RoleID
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
		if roleObj, err := s.repo.GetRole(r.Context(), claims.RoleID); err == nil {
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
		if roleObj, err := s.repo.GetRole(ctx, claims.RoleID); err == nil {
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
		if roleObj, err := s.repo.GetRole(ctx, claims.RoleID); err == nil {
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
	return s.requireUser(func(w http.ResponseWriter, r *http.Request) {
		claims := r.Context().Value(ctxUserClaims).(*UserClaims)
		perms := s.resolveUserPermissions(r.Context(), claims)
		if !rbac.HasPermission(perms, perm) {
			writeError(w, http.StatusForbidden, "missing required permission: "+perm)
			return
		}
		next(w, r)
	})
}

// requireDevice authenticates paired or pending devices using Ed25519 request signatures.
func (s *Server) requireDevice(allowPending bool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
			writeError(w, http.StatusUnauthorized, "missing device authentication headers")
			return
		}
		ts, err := wscrypto.ParseTimestampHeader(tsRaw)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "invalid device timestamp")
			return
		}

		dev, err := s.repo.GetDevice(r.Context(), devID)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unknown device")
			return
		}
		if dev.PairingStatus == "revoked" {
			writeError(w, http.StatusForbidden, "device revoked")
			return
		}
		if !allowPending && dev.PairingStatus != "approved" {
			writeError(w, http.StatusForbidden, "device not approved")
			return
		}

		pubBytes, err := wscrypto.DecodeBase64(dev.PubEd25519)
		if err != nil || len(pubBytes) != ed25519.PublicKeySize {
			writeError(w, http.StatusUnauthorized, "invalid device key")
			return
		}

		var body []byte
		if r.Body != nil {
			body, err = io.ReadAll(io.LimitReader(r.Body, 1<<20))
			if err != nil {
				writeError(w, http.StatusBadRequest, "failed to read request body")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}

		if err := wscrypto.VerifyDeviceRequest(ed25519.PublicKey(pubBytes), r.Method, r.URL.Path, ts, body, sigB64, 5*time.Minute); err != nil {
			writeError(w, http.StatusUnauthorized, err.Error())
			return
		}

		ctx := context.WithValue(r.Context(), ctxDevice, dev)
		ctx = context.WithValue(ctx, ctxRawBody, body)
		next(w, r.WithContext(ctx))
	}
}
