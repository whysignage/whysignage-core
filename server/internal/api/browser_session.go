package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

const (
	browserCookieName = "whysignage_browser_read"
	browserCookiePath = "/api/v1/"
	browserGrantUse   = "browser_subresource"
	browserReadScope  = "console:read"
	browserGrantTTL   = 5 * time.Minute
)

func (s *Server) registerBrowserSessionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/browser-read", s.requireUser(s.handleBrowserReadSession))
	mux.HandleFunc("DELETE /api/v1/auth/browser-read", s.handleClearBrowserReadSession)
	mux.HandleFunc("POST /api/v1/auth/browser-bundles/{kind}/{id}", s.requireUser(s.handleBrowserBundleGrant))
	mux.HandleFunc("GET /api/v1/browser/bundles/{kind}/{id}/{grant}/{path...}", s.handleBrowserBundleAsset)
}

func browserRequestHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func browserRequestOriginMatches(r *http.Request) bool {
	raw := r.Header.Get("Origin")
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	scheme := "http"
	if browserRequestHTTPS(r) {
		scheme = "https"
	}
	return err == nil && u.Scheme == scheme && strings.EqualFold(u.Host, r.Host) &&
		u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == ""
}

func (s *Server) signBrowserGrant(claims *UserClaims, scope string) (string, time.Time, error) {
	now := time.Now()
	expiry := now.Add(browserGrantTTL)
	if e := claims.ExpiresAt; e != nil && e.Time.Before(expiry) {
		expiry = e.Time
	}
	out := UserClaims{
		UserID: claims.UserID, WorkspaceID: claims.WorkspaceID, Role: claims.Role, RoleID: claims.RoleID,
		SessionVersion: claims.SessionVersion, TokenUse: browserGrantUse,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: claims.UserID, Audience: jwt.ClaimStrings{scope},
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(expiry),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, &out).SignedString(s.jwtSecret)
	return token, expiry, err
}

func (s *Server) authenticateBrowserGrant(r *http.Request, token, scope string) (*UserClaims, int, string) {
	domainWS, bound, invalid := s.verifiedDomainWorkspace(r)
	if invalid {
		return nil, http.StatusForbidden, "invalid domain workspace signature"
	}
	claims := &UserClaims{}
	tok, err := jwt.ParseWithClaims(token, claims,
		func(*jwt.Token) (any, error) { return s.jwtSecret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(), jwt.WithAudience(scope))
	if err != nil || !tok.Valid || claims.TokenUse != browserGrantUse || len(claims.Audience) != 1 {
		return nil, http.StatusUnauthorized, "invalid or expired browser grant"
	}
	return s.validateLiveUserClaims(r, claims, domainWS, bound)
}

func browserReadCookie(r *http.Request, value string, expiry time.Time, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: browserCookieName, Path: browserCookiePath, Value: value,
		HttpOnly: true, Secure: browserRequestHTTPS(r), SameSite: http.SameSiteStrictMode,
		MaxAge: maxAge, Expires: expiry,
	}
}

func (s *Server) handleBrowserReadSession(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	tok, expiry, err := s.signBrowserGrant(claims, browserReadScope)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not issue browser grant")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.SetCookie(w, browserReadCookie(r, tok, expiry, max(1, int(time.Until(expiry).Seconds()))))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleClearBrowserReadSession(w http.ResponseWriter, r *http.Request) {
	// No credentials are necessary to clear one's own cookie, but prevent
	// third-party requests from clearing a same-origin console session.
	if !browserRequestOriginMatches(r) {
		writeError(w, http.StatusForbidden, "browser origin mismatch")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.SetCookie(w, browserReadCookie(r, "", time.Unix(1, 0), -1))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) authenticateBrowserRead(r *http.Request) (*UserClaims, int, string) {
	if r.Header.Get("Authorization") != "" {
		return s.authenticateUserRequest(r)
	}
	c, err := r.Cookie(browserCookieName)
	if err != nil {
		return nil, http.StatusUnauthorized, "missing browser grant"
	}
	return s.authenticateBrowserGrant(r, c.Value, browserReadScope)
}

func (s *Server) requireBrowserRead(next http.HandlerFunc, permits ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims, code, msg := s.authenticateBrowserRead(r)
		if claims == nil {
			writeError(w, code, msg)
			return
		}
		if len(permits) != 0 && !s.hasBrowserReadPermission(r, claims, permits...) {
			writeError(w, http.StatusForbidden, "missing required permission")
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		r = r.WithContext(context.WithValue(r.Context(), ctxUserClaims, claims))
		next(w, r)
	}
}

func (s *Server) hasBrowserReadPermission(r *http.Request, claims *UserClaims, permits ...string) bool {
	perms := s.resolveUserPermissions(r.Context(), claims)
	for _, p := range permits {
		if rbac.HasPermission(perms, p) {
			return true
		}
	}
	return false
}

func (s *Server) requireDashboardBrowserSession(w http.ResponseWriter, r *http.Request) {
	// A browser sends Origin on every WebSocket upgrade. Reject a different
	// origin even when a sibling origin is considered SameSite by the browser.
	if (r.Header.Get("Authorization") == "" || r.Header.Get("Origin") != "") &&
		!browserRequestOriginMatches(r) {
		writeError(w, http.StatusForbidden, "browser origin mismatch")
		return
	}
	s.requireBrowserRead(s.handleDashboardWS)(w, r)
}

func browserBundlePermission(kind string) string {
	switch kind {
	case "plugin":
		return rbac.PermPluginsManage
	case "html5":
		return rbac.PermMediaRead
	default:
		return ""
	}
}

func browserBundleScope(kind, id string) string {
	return fmt.Sprintf("bundle:%s:%s", kind, id)
}

func (s *Server) handleBrowserBundleGrant(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	kind, id := r.PathValue("kind"), r.PathValue("id")
	perm := browserBundlePermission(kind)
	if perm == "" {
		http.NotFound(w, r)
		return
	}
	if !s.hasBrowserReadPermission(r, claims, perm) {
		writeError(w, http.StatusForbidden, "missing required permission")
		return
	}
	grant, _, err := s.signBrowserGrant(claims, browserBundleScope(kind, id))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not issue preview grant")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{
		"asset_base": "/api/v1/browser/bundles/" + url.PathEscape(kind) + "/" + url.PathEscape(id) + "/" + grant + "/",
	})
}

func (s *Server) handleBrowserBundleAsset(w http.ResponseWriter, r *http.Request) {
	kind, id := r.PathValue("kind"), r.PathValue("id")
	perm := browserBundlePermission(kind)
	if perm == "" {
		http.NotFound(w, r)
		return
	}
	claims, code, msg := s.authenticateBrowserGrant(r, r.PathValue("grant"), browserBundleScope(kind, id))
	if claims == nil {
		writeError(w, code, msg)
		return
	}
	if !s.hasBrowserReadPermission(r, claims, perm) {
		writeError(w, http.StatusForbidden, "missing required permission")
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	if kind == "plugin" {
		s.servePluginAsset(w, r, claims.WorkspaceID, "", id, r.PathValue("path"), true)
	} else {
		s.serveHTML5BundleAsset(w, r, claims.WorkspaceID, id, r.PathValue("path"), true)
	}
}
