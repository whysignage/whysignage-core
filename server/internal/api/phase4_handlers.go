package api

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/databound"
	"github.com/whysignage/whysignage-core/pkg/enterprise"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/videowall"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

var forbiddenPIIKeys = []string{
	"face_image",
	"raw_audio",
	"person_name",
	"biometric_template",
	"email",
	"phone",
}

func (s *Server) registerPhase4Routes(mux *http.ServeMux) {
	// Multi-Tenancy
	mux.HandleFunc("GET /api/v1/enterprise/tenants", s.requirePermission(rbac.PermWorkspaceManage, s.handleListTenants))
	mux.HandleFunc("POST /api/v1/enterprise/tenants", s.requirePermission(rbac.PermWorkspaceManage, s.handleCreateTenant))
	mux.HandleFunc("POST /api/v1/enterprise/tenants/{id}/switch", s.requirePermission(rbac.PermWorkspaceManage, s.handleSwitchTenant))

	// White-Label Branding
	mux.HandleFunc("GET /api/v1/branding", s.handlePublicBranding)
	mux.HandleFunc("PUT /api/v1/enterprise/branding", s.requirePermission(rbac.PermWorkspaceManage, s.handleUpdateBranding))

	// Commercial Open-Core Licensing
	mux.HandleFunc("GET /api/v1/enterprise/license", s.requirePermission(rbac.PermWorkspaceManage, s.handleGetLicense))
	mux.HandleFunc("PUT /api/v1/enterprise/license", s.requirePermission(rbac.PermWorkspaceManage, s.handleUpdateLicense))

	// Enterprise SSO (OIDC / SAML 2.0 / LDAP)
	mux.HandleFunc("GET /api/v1/sso/providers/public", s.handlePublicSSOProviders)
	mux.HandleFunc("GET /api/v1/enterprise/sso/providers", s.requirePermission(rbac.PermWorkspaceManage, s.handleListSSOProviders))
	mux.HandleFunc("POST /api/v1/enterprise/sso/providers", s.requirePermission(rbac.PermWorkspaceManage, s.handleCreateSSOProvider))
	mux.HandleFunc("DELETE /api/v1/enterprise/sso/providers/{id}", s.requirePermission(rbac.PermWorkspaceManage, s.handleDeleteSSOProvider))
	mux.HandleFunc("GET /api/v1/auth/sso/oidc/{id}/start", s.handleOIDCStart)
	mux.HandleFunc("GET /api/v1/auth/sso/oidc/{id}/callback", s.handleOIDCCallback)
	mux.HandleFunc("POST /api/v1/auth/sso/oidc/{id}/callback", s.handleOIDCCallback)
	mux.HandleFunc("GET /api/v1/auth/sso/saml/{id}/metadata", s.handleSAMLMetadata)
	mux.HandleFunc("GET /api/v1/auth/sso/saml/{id}/login", s.handleSAMLLogin)
	mux.HandleFunc("POST /api/v1/auth/sso/saml/{id}/acs", s.handleSAMLACS)
	mux.HandleFunc("POST /api/v1/auth/sso/ldap/{id}/login", s.handleLDAPLogin)

	// GDPR-Safe Edge AI & Hardware Sensors
	mux.HandleFunc("POST /api/v1/device/edge-ai/events", s.requireDevice(false, s.handleIngestEdgeAIEvents))
	mux.HandleFunc("GET /api/v1/analytics/edge-ai", s.requirePermission(rbac.PermAnalyticsRead, s.handleEdgeAISummary))

	// Data-Bound Dynamic Widgets (JSON REST, CSV, RSS, Manual Offline)
	mux.HandleFunc("GET /api/v1/databound/sources", s.requirePermission(rbac.PermPlaylistsRead, s.handleListDataBoundSources))
	mux.HandleFunc("POST /api/v1/databound/sources", s.requirePermission(rbac.PermPlaylistsWrite, s.handleCreateDataBoundSource))
	mux.HandleFunc("PUT /api/v1/databound/sources/{id}/rows", s.requirePermission(rbac.PermPlaylistsWrite, s.handleUpdateDataBoundRows))
	mux.HandleFunc("POST /api/v1/databound/sources/{id}/sync", s.requirePermission(rbac.PermPlaylistsWrite, s.handleSyncDataBoundSource))
	mux.HandleFunc("GET /api/v1/databound/sources/{id}/data", s.requirePermission(rbac.PermPlaylistsRead, s.handleGetDataBoundData))
	mux.HandleFunc("DELETE /api/v1/databound/sources/{id}", s.requirePermission(rbac.PermPlaylistsWrite, s.handleDeleteDataBoundSource))

	// Videowall & Bezel Compensation
	mux.HandleFunc("GET /api/v1/videowalls", s.requirePermission(rbac.PermTemplatesRead, s.handleListVideowalls))
	mux.HandleFunc("POST /api/v1/videowalls", s.requirePermission(rbac.PermTemplatesWrite, s.handleCreateVideowall))
	mux.HandleFunc("PUT /api/v1/videowalls/{id}", s.requirePermission(rbac.PermTemplatesWrite, s.handleUpdateVideowall))
	mux.HandleFunc("GET /api/v1/videowalls/{id}/tiles", s.requirePermission(rbac.PermTemplatesRead, s.handleGetVideowallTiles))
	mux.HandleFunc("DELETE /api/v1/videowalls/{id}", s.requirePermission(rbac.PermTemplatesWrite, s.handleDeleteVideowall))
}

func (s *Server) handleListTenants(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListTenantWorkspaces(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if claims.Role != "super_admin" {
		filtered := make([]db.TenantSummary, 0, 1)
		for _, t := range list {
			if t.ID == claims.WorkspaceID {
				filtered = append(filtered, t)
			}
		}
		list = filtered
	}
	if list == nil {
		list = []db.TenantSummary{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateTenant(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if claims.Role != "super_admin" {
		writeError(w, http.StatusForbidden, "only super_admin can create tenant workspaces")
		return
	}
	if err := s.enforceEnterpriseFeature(r.Context(), claims.WorkspaceID, "multi_tenant"); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	var req struct {
		Name   string `json:"name"`
		Locale string `json:"locale"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "tenant name required")
		return
	}
	tenantLocale := "it"
	if strings.TrimSpace(req.Locale) != "" {
		normLoc, ok := normalizeSupportedLocale(req.Locale)
		if !ok {
			writeError(w, http.StatusBadRequest, "locale must be one of: "+supportedLocalesList)
			return
		}
		tenantLocale = normLoc
	}
	ws, err := s.repo.CreateTenantWorkspace(r.Context(), strings.TrimSpace(req.Name), tenantLocale)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.onTenantCreatedMu.RLock()
	cb := s.onTenantCreated
	s.onTenantCreatedMu.RUnlock()
	if cb != nil {
		cb(ws)
	}
	writeJSON(w, http.StatusCreated, ws)
}

func (s *Server) handleSwitchTenant(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if claims.Role != "super_admin" {
		writeError(w, http.StatusForbidden, "only super_admin can switch tenant context")
		return
	}
	targetWS, err := s.repo.GetWorkspaceByID(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "tenant workspace not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	roleObj, _ := s.repo.GetRoleBySlug(r.Context(), targetWS.ID, "super_admin")
	roleID := "role-super-admin"
	if roleObj != nil {
		roleID = roleObj.ID
	}
	token, err := s.signJWT(&db.User{
		ID:          claims.UserID,
		WorkspaceID: targetWS.ID,
		Email:       claims.Email,
		Role:        "super_admin",
		RoleID:      roleID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":     token,
		"workspace": targetWS,
	})
}

func (s *Server) handlePublicBranding(w http.ResponseWriter, r *http.Request) {
	domain := strings.TrimSpace(r.URL.Query().Get("domain"))
	if domain != "" {
		b, err := s.repo.GetBrandingByDomain(r.Context(), domain)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, b)
		return
	}
	wsID := strings.TrimSpace(r.URL.Query().Get("workspace_id"))
	if wsID == "" {
		wsID = "ws-default"
	}
	b, err := s.repo.GetBranding(r.Context(), wsID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) handleUpdateBranding(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.enforceEnterpriseFeature(r.Context(), claims.WorkspaceID, "white_label"); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	var b db.TenantBranding
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		writeError(w, http.StatusBadRequest, "invalid branding json")
		return
	}
	b.WorkspaceID = claims.WorkspaceID
	if strings.TrimSpace(b.BrandName) == "" {
		b.BrandName = "WhySignage"
	}
	if err := s.repo.SaveBranding(r.Context(), &b); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if devs, err := s.repo.ListDevices(r.Context(), claims.WorkspaceID); err == nil {
		for _, d := range devs {
			if d.PairingStatus == "approved" {
				s.hub.SendToDevice(d.ID, "manifest_update", map[string]string{"branding": "updated"})
			}
		}
	}
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "branding_updated", b)
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) handleGetLicense(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	lic, err := s.repo.GetLatestLicense(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, lic)
}

// defaultVendorLicensePubKeyB64 pins official WhySignage vendor Ed25519 license verification when WHYSIGNAGE_LICENSE_PUBKEY_B64 is unset.
const defaultVendorLicensePubKeyB64 = "oB1V1dY8rH2vD3v4Q2iG7u7P5rX1m6Y9cQ8wH2bZ0tA="

func (s *Server) handleUpdateLicense(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		ClaimsB64     string `json:"claims_b64"`
		SignatureB64  string `json:"signature_b64"`
		PublicKeyB64  string `json:"public_key_b64"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ClaimsB64 == "" || req.SignatureB64 == "" {
		writeError(w, http.StatusBadRequest, "claims_b64 and signature_b64 required")
		return
	}
	pinnedB64 := strings.TrimSpace(os.Getenv("WHYSIGNAGE_LICENSE_PUBKEY_B64"))
	var verifyKeyB64 string
	if pinnedB64 != "" {
		if req.PublicKeyB64 != "" && strings.TrimSpace(req.PublicKeyB64) != pinnedB64 {
			writeError(w, http.StatusUnauthorized, "untrusted license public_key_b64")
			return
		}
		verifyKeyB64 = pinnedB64
	} else if os.Getenv("WHYSIGNAGE_ALLOW_DEV_LICENSE_KEY") == "1" && strings.TrimSpace(req.PublicKeyB64) != "" {
		verifyKeyB64 = strings.TrimSpace(req.PublicKeyB64)
	} else {
		verifyKeyB64 = defaultVendorLicensePubKeyB64
	}
	pubBytes, err := wscrypto.DecodeBase64(verifyKeyB64)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		writeError(w, http.StatusBadRequest, "invalid ed25519 license public key")
		return
	}
	verified, err := enterprise.VerifyLicense(enterprise.SignedLicense{
		ClaimsB64:    req.ClaimsB64,
		SignatureB64: req.SignatureB64,
	}, ed25519.PublicKey(pubBytes), time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	claimsRaw, decErr := wscrypto.DecodeBase64(req.ClaimsB64)
	if decErr != nil || len(claimsRaw) == 0 {
		claimsRaw, _ = json.Marshal(verified)
	}
	rec := &db.EnterpriseLicenseRecord{
		WorkspaceID:  claims.WorkspaceID,
		OrgName:      verified.OrgName,
		Tier:         verified.Tier,
		ClaimsJSON:   string(claimsRaw),
		SignatureB64: req.SignatureB64,
		ExpiresAt:    verified.ExpiresAtUTC,
	}
	if err := s.repo.SaveLicense(r.Context(), rec); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "ENTERPRISE_LICENSE_UPDATED",
		TargetType:  "workspace",
		TargetID:    claims.WorkspaceID,
		DetailsJSON: `{"tier":"` + verified.Tier + `","org_name":"` + verified.OrgName + `"}`,
	})
	writeJSON(w, http.StatusOK, map[string]any{"record": rec, "verified": verified})
}

func (s *Server) handlePublicSSOProviders(w http.ResponseWriter, r *http.Request) {
	wsID := strings.TrimSpace(r.URL.Query().Get("workspace_id"))
	domain := strings.TrimSpace(r.URL.Query().Get("domain"))
	if wsID == "" && domain == "" {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	if wsID == "" && domain != "" {
		if b, err := s.repo.GetBrandingByDomain(r.Context(), domain); err == nil &&
			strings.EqualFold(strings.TrimSpace(b.Domain), domain) {
			wsID = b.WorkspaceID
		} else if !strings.EqualFold(domain, "localhost") && domain != "127.0.0.1" {
			writeJSON(w, http.StatusOK, []any{})
			return
		}
	}
	list, err := s.repo.ListSSOProviders(r.Context(), wsID, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	type publicProvider struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
		Name string `json:"name"`
	}
	out := make([]publicProvider, 0, len(list))
	for _, p := range list {
		out = append(out, publicProvider{ID: p.ID, Kind: p.Kind, Name: p.Name})
	}
	writeJSON(w, http.StatusOK, out)
}

func redactSecretConfigMap(cfg map[string]any) map[string]any {
	if cfg == nil {
		return nil
	}
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		low := strings.ToLower(strings.TrimSpace(k))
		if low == "password" || low == "api_key" || low == "client_secret" || low == "secret" || low == "bind_password" || low == "token" || strings.HasSuffix(low, "_secret") || strings.HasSuffix(low, "_password") {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				out[k] = "***REDACTED***"
				continue
			}
		}
		out[k] = v
	}
	return out
}

func (s *Server) handleListSSOProviders(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListSSOProviders(r.Context(), claims.WorkspaceID, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []db.SSOProviderRecord{}
	}
	for i := range list {
		list[i].Config = redactSecretConfigMap(list[i].Config)
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateSSOProvider(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req db.SSOProviderRecord
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Kind) == "" || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "sso provider kind and name required")
		return
	}
	req.WorkspaceID = claims.WorkspaceID
	req.Enabled = true
	if err := s.repo.SaveSSOProvider(r.Context(), &req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handleDeleteSSOProvider(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	rec, err := s.repo.GetSSOProvider(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "sso provider not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteSSOProvider(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func oidcConfigFromMap(m map[string]any) enterprise.OIDCConfig {
	str := func(k string) string {
		if v, ok := m[k].(string); ok {
			return v
		}
		return ""
	}
	return enterprise.OIDCConfig{
		ClientID:     str("client_id"),
		ClientSecret: str("client_secret"),
		AuthorizeURL: str("authorize_url"),
		TokenURL:     str("token_url"),
		UserinfoURL:  str("userinfo_url"),
		JWKSURL:      str("jwks_url"),
		Issuer:       str("issuer"),
		RedirectURI:  str("redirect_uri"),
		Scopes:       str("scopes"),
	}
}

type oidcPendingPKCE struct {
	Verifier string
	Exp      time.Time
}

var (
	oidcConsumedMu     sync.Mutex
	oidcConsumedStates = make(map[string]time.Time)
	oidcPKCEVerifiers  = make(map[string]oidcPendingPKCE)
)

func saveOIDCPKCEVerifier(state, verifier string) {
	oidcConsumedMu.Lock()
	defer oidcConsumedMu.Unlock()
	now := time.Now().UTC()
	for k, v := range oidcPKCEVerifiers {
		if now.After(v.Exp) {
			delete(oidcPKCEVerifiers, k)
		}
	}
	oidcPKCEVerifiers[state] = oidcPendingPKCE{Verifier: verifier, Exp: now.Add(10 * time.Minute)}
}

func popOIDCPKCEVerifier(state string) string {
	oidcConsumedMu.Lock()
	defer oidcConsumedMu.Unlock()
	entry, ok := oidcPKCEVerifiers[state]
	delete(oidcPKCEVerifiers, state)
	if !ok || time.Now().UTC().After(entry.Exp) {
		return ""
	}
	return entry.Verifier
}

func (s *Server) signOIDCState(provID string) string {
	nonce := uuid.NewString()
	exp := time.Now().UTC().Add(10 * time.Minute).Unix()
	msg := provID + ":" + nonce + ":" + strconv.FormatInt(exp, 10)
	mac := hmac.New(sha256.New, s.jwtSecret)
	mac.Write([]byte(msg))
	return nonce + "." + strconv.FormatInt(exp, 10) + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) verifyAndConsumeOIDCState(provID, state string) bool {
	parts := strings.Split(strings.TrimSpace(state), ".")
	if len(parts) != 3 {
		return false
	}
	expUnix, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return false
	}
	exp := time.Unix(expUnix, 0).UTC()
	now := time.Now().UTC()
	if now.After(exp) {
		return false
	}
	msg := provID + ":" + parts[0] + ":" + parts[1]
	mac := hmac.New(sha256.New, s.jwtSecret)
	mac.Write([]byte(msg))
	expected := mac.Sum(nil)
	got, err := hex.DecodeString(parts[2])
	if err != nil || !hmac.Equal(got, expected) {
		return false
	}
	oidcConsumedMu.Lock()
	defer oidcConsumedMu.Unlock()
	for k, e := range oidcConsumedStates {
		if now.After(e) {
			delete(oidcConsumedStates, k)
		}
	}
	key := provID + ":" + parts[0]
	if _, seen := oidcConsumedStates[key]; seen {
		return false
	}
	oidcConsumedStates[key] = exp
	return true
}

func (s *Server) handleOIDCStart(w http.ResponseWriter, r *http.Request) {
	prov, err := s.repo.GetSSOProvider(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "sso provider not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !prov.Enabled {
		writeError(w, http.StatusForbidden, "sso provider disabled")
		return
	}
	state := s.signOIDCState(prov.ID)
	verifier := uuid.NewString() + uuid.NewString()
	authURL, err := enterprise.BuildOIDCAuthorizeURL(oidcConfigFromMap(prov.Config), state, verifier)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saveOIDCPKCEVerifier(state, verifier)
	writeJSON(w, http.StatusOK, map[string]string{
		"authorize_url": authURL,
		"state":         state,
		"code_verifier": verifier,
	})
}

func (s *Server) enforceEnterpriseFeature(ctx context.Context, workspaceID, feature string) error {
	if strings.ToLower(strings.TrimSpace(os.Getenv("WHYSIGNAGE_ENFORCE_LICENSE"))) != "true" {
		return nil
	}
	lic, err := s.repo.GetLatestLicense(ctx, workspaceID)
	if err != nil || lic == nil || strings.TrimSpace(lic.ClaimsJSON) == "" {
		return errors.New("enterprise license required for " + feature)
	}
	var claims enterprise.LicenseClaims
	if err := json.Unmarshal([]byte(lic.ClaimsJSON), &claims); err != nil {
		return errors.New("invalid enterprise license claims")
	}
	if claims.ExpiresAtUTC != "" {
		if exp, pErr := time.Parse(time.RFC3339, claims.ExpiresAtUTC); pErr == nil && time.Now().UTC().After(exp) {
			return errors.New("enterprise license expired")
		}
	}
	if feature != "" && feature != "device_quota" && len(claims.Features) > 0 {
		hasFeature := false
		for _, f := range claims.Features {
			if strings.EqualFold(strings.TrimSpace(f), feature) || strings.TrimSpace(f) == "*" {
				hasFeature = true
				break
			}
		}
		if !hasFeature {
			return errors.New("enterprise license does not include feature: " + feature)
		}
	}
	if feature == "device_quota" && claims.MaxDevices > 0 {
		if devs, lErr := s.repo.ListDevices(ctx, workspaceID); lErr == nil {
			activeCount := 0
			for _, d := range devs {
				if strings.EqualFold(d.PairingStatus, "approved") {
					activeCount++
				}
			}
			if activeCount >= claims.MaxDevices {
				return errors.New("enterprise license max_devices quota reached")
			}
		}
	}
	return nil
}

func (s *Server) jitProvisionSSOUser(w http.ResponseWriter, r *http.Request, workspaceID string, id enterprise.SSOIdentity, redirectBrowser bool) {
	if err := s.enforceEnterpriseFeature(r.Context(), workspaceID, "sso"); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	u, err := s.repo.GetUserByEmail(r.Context(), id.Email)
	if errors.Is(err, db.ErrNotFound) {
		if q, active := s.checkTenantBillingActive(r.Context(), workspaceID); !active {
			writeError(w, http.StatusPaymentRequired, "BILLING_SUSPENDED: tenant billing account is suspended")
			return
		} else if q != nil && q.MaxUsers > 0 {
			if userCount, cntErr := s.repo.CountUsersByWorkspace(r.Context(), workspaceID); cntErr == nil && userCount >= q.MaxUsers {
				writeError(w, http.StatusPaymentRequired, "QUOTA_EXCEEDED: max_users limit reached")
				return
			}
		}
		pwHash, _ := wscrypto.HashPassword(uuid.NewString())
		role := "editor"
		if len(id.Groups) > 0 {
			switch strings.ToLower(strings.TrimSpace(id.Groups[0])) {
			case "admin":
				role = "admin"
			case "approver":
				role = "approver"
			case "tech_operator":
				role = "tech_operator"
			case "viewer":
				role = "viewer"
			}
		}
		u = &db.User{
			WorkspaceID:  workspaceID,
			Email:        id.Email,
			Name:         id.Name,
			PasswordHash: pwHash,
			Role:         role,
			Locale:       "it",
		}
		if err := s.repo.CreateUser(r.Context(), u); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if u.WorkspaceID != workspaceID {
		writeError(w, http.StatusForbidden, "SSO cross-tenant account mismatch")
		return
	}
	token, err := s.signJWT(u)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: workspaceID,
		ActorID:     u.ID,
		Action:      "SSO_USER_LOGIN",
		TargetType:  "user",
		TargetID:    u.ID,
		DetailsJSON: `{"email":"` + u.Email + `"}`,
	})
	if redirectBrowser {
		http.Redirect(w, r, "/#sso_token="+url.QueryEscape(token), http.StatusFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":    token,
		"user":     u,
		"identity": id,
	})
}

func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	prov, err := s.repo.GetSSOProvider(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "sso provider not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !prov.Enabled {
		writeError(w, http.StatusForbidden, "sso provider disabled")
		return
	}
	var req struct {
		Code         string `json:"code"`
		CodeVerifier string `json:"code_verifier"`
		State        string `json:"state"`
		IDToken      string `json:"id_token"`
	}
	isBrowserGET := r.Method == http.MethodGet
	if isBrowserGET {
		req.Code = strings.TrimSpace(r.URL.Query().Get("code"))
		req.State = strings.TrimSpace(r.URL.Query().Get("state"))
		req.CodeVerifier = strings.TrimSpace(r.URL.Query().Get("code_verifier"))
		req.IDToken = strings.TrimSpace(r.URL.Query().Get("id_token"))
	} else if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.Code == "" && req.IDToken == "") {
		writeError(w, http.StatusBadRequest, "code or id_token required")
		return
	}
	if req.Code == "" && req.IDToken == "" {
		writeError(w, http.StatusBadRequest, "code or id_token required")
		return
	}
	if strings.TrimSpace(req.State) == "" {
		writeError(w, http.StatusUnauthorized, "OIDC state parameter required")
		return
	}
	if !s.verifyAndConsumeOIDCState(prov.ID, req.State) {
		writeError(w, http.StatusUnauthorized, "invalid or replayed OIDC state")
		return
	}
	if strings.TrimSpace(req.CodeVerifier) == "" {
		req.CodeVerifier = popOIDCPKCEVerifier(req.State)
	}

	httpClient := netguard.NewHTTPClient(10*time.Second, netguard.AllowPrivateURLs())
	cfg := oidcConfigFromMap(prov.Config)

	if req.IDToken != "" {
		if strings.TrimSpace(cfg.JWKSURL) == "" {
			writeError(w, http.StatusUnauthorized, "oidc jwks_url required to verify id_token")
			return
		}
		if err := netguard.ValidateURL(cfg.JWKSURL, netguard.AllowPrivateURLs()); err != nil {
			writeError(w, http.StatusBadRequest, "invalid jwks_url: "+err.Error())
			return
		}
		resp, jErr := httpClient.Get(strings.TrimSpace(cfg.JWKSURL))
		if jErr != nil || resp.StatusCode != http.StatusOK {
			writeError(w, http.StatusUnauthorized, "failed fetching OIDC JWKS")
			return
		}
		jwksRaw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		resp.Body.Close()
		id, vErr := enterprise.VerifyIDToken(req.IDToken, jwksRaw, cfg.ClientID, cfg.Issuer, time.Now().UTC())
		if vErr != nil {
			writeError(w, http.StatusUnauthorized, vErr.Error())
			return
		}
		s.jitProvisionSSOUser(w, r, prov.WorkspaceID, id, isBrowserGET)
		return
	}

	id, err := enterprise.ExchangeOIDCCode(r.Context(), httpClient, cfg, req.Code, req.CodeVerifier)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	s.jitProvisionSSOUser(w, r, prov.WorkspaceID, id, isBrowserGET)
}

func (s *Server) handleSAMLMetadata(w http.ResponseWriter, r *http.Request) {
	prov, err := s.repo.GetSSOProvider(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "sso provider not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !strings.EqualFold(prov.Kind, "saml") {
		writeError(w, http.StatusBadRequest, "provider is not SAML")
		return
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "localhost"
	}
	base := scheme + "://" + host
	acsURL := base + "/api/v1/auth/sso/saml/" + prov.ID + "/acs"
	entityID := ""
	if v, ok := prov.Config["entity_id"].(string); ok {
		entityID = strings.TrimSpace(v)
	}
	if entityID == "" {
		entityID = base + "/api/v1/auth/sso/saml/" + prov.ID + "/metadata"
	}
	metaXML, err := enterprise.BuildSAMLSPMetadataXML(entityID, acsURL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/samlmetadata+xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(metaXML)
}

func (s *Server) handleSAMLLogin(w http.ResponseWriter, r *http.Request) {
	prov, err := s.repo.GetSSOProvider(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "sso provider not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !prov.Enabled {
		writeError(w, http.StatusForbidden, "sso provider disabled")
		return
	}
	if !strings.EqualFold(prov.Kind, "saml") {
		writeError(w, http.StatusBadRequest, "provider is not SAML")
		return
	}
	ssoURL, _ := prov.Config["sso_url"].(string)
	if strings.TrimSpace(ssoURL) == "" {
		ssoURL, _ = prov.Config["entry_point"].(string)
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "localhost"
	}
	base := scheme + "://" + host
	acsURL := base + "/api/v1/auth/sso/saml/" + prov.ID + "/acs"
	entityID, _ := prov.Config["entity_id"].(string)
	if strings.TrimSpace(entityID) == "" {
		entityID = base + "/api/v1/auth/sso/saml/" + prov.ID + "/metadata"
	}
	redirURL, err := enterprise.BuildSAMLAuthnRequestURL(ssoURL, strings.TrimSpace(entityID), acsURL, "id-"+uuid.NewString()[:8], time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json") {
		writeJSON(w, http.StatusOK, map[string]string{"redirect_url": redirURL})
		return
	}
	http.Redirect(w, r, redirURL, http.StatusFound)
}

func (s *Server) handleSAMLACS(w http.ResponseWriter, r *http.Request) {
	prov, err := s.repo.GetSSOProvider(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "sso provider not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !prov.Enabled {
		writeError(w, http.StatusForbidden, "sso provider disabled")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed reading SAMLResponse")
		return
	}
	// Accept application/x-www-form-urlencoded (SAMLResponse=...), JSON {"saml_response":"..."}, or raw XML/Base64.
	payload := raw
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/x-www-form-urlencoded") {
		if vals, pErr := url.ParseQuery(string(raw)); pErr == nil && vals.Get("SAMLResponse") != "" {
			payload = []byte(vals.Get("SAMLResponse"))
		}
	} else if len(raw) > 0 && raw[0] == '{' {
		var body struct {
			SAMLResponse string `json:"saml_response"`
		}
		if err := json.Unmarshal(raw, &body); err == nil && body.SAMLResponse != "" {
			payload = []byte(body.SAMLResponse)
		}
	}
	var certPEM []byte
	if c, ok := prov.Config["idp_cert_pem"].(string); ok {
		certPEM = []byte(c)
	}
	allowUnsigned := false
	if v, ok := prov.Config["allow_unsigned_dev"].(bool); ok {
		allowUnsigned = v
	}
	expectedAudience, _ := prov.Config["entity_id"].(string)
	id, assertionID, expStr, err := enterprise.VerifySAMLResponseStrict(payload, certPEM, strings.TrimSpace(expectedAudience), allowUnsigned, time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	if assertionID != "" {
		ok, cErr := s.repo.ConsumeSAMLAssertion(r.Context(), prov.ID+":"+assertionID, expStr)
		if cErr != nil || !ok {
			writeError(w, http.StatusUnauthorized, "replayed SAML assertion")
			return
		}
	}
	redirectBrowser := strings.Contains(ct, "application/x-www-form-urlencoded") &&
		strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html")
	s.jitProvisionSSOUser(w, r, prov.WorkspaceID, id, redirectBrowser)
}

func (s *Server) handleLDAPLogin(w http.ResponseWriter, r *http.Request) {
	prov, err := s.repo.GetSSOProvider(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "sso provider not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !prov.Enabled {
		writeError(w, http.StatusForbidden, "sso provider disabled")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "username and password required")
		return
	}
	str := func(k string) string {
		if v, ok := prov.Config[k].(string); ok {
			return v
		}
		return ""
	}
	useTLS, _ := prov.Config["use_tls"].(bool)
	useStartTLS, _ := prov.Config["use_starttls"].(bool)
	id, err := enterprise.AuthenticateLDAP(r.Context(), enterprise.LDAPConfig{
		Address:        str("address"),
		UseTLS:         useTLS,
		UseStartTLS:    useStartTLS,
		BaseDN:         str("base_dn"),
		UserDNTemplate: str("user_dn_template"),
		BindDN:         str("bind_dn"),
		BindPassword:   str("bind_password"),
		UserFilter:     str("user_filter"),
		EmailDomain:    str("email_domain"),
	}, req.Username, req.Password)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	s.jitProvisionSSOUser(w, r, prov.WorkspaceID, id, false)
}

func findForbiddenPIIField(val any) string {
	switch x := val.(type) {
	case map[string]any:
		for k, v := range x {
			low := strings.ToLower(strings.TrimSpace(k))
			for _, forbidden := range forbiddenPIIKeys {
				if low == forbidden {
					return k
				}
			}
			if nested := findForbiddenPIIField(v); nested != "" {
				return nested
			}
		}
	case []any:
		for _, item := range x {
			if nested := findForbiddenPIIField(item); nested != "" {
				return nested
			}
		}
	}
	return ""
}

func (s *Server) handleIngestEdgeAIEvents(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed reading payload")
		return
	}
	var anyPayload any
	if err := json.Unmarshal(raw, &anyPayload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid edge ai json")
		return
	}
	if badKey := findForbiddenPIIField(anyPayload); badKey != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "GDPR_PII_REJECTED",
			"field": badKey,
		})
		return
	}

	var events []db.EdgeAIEvent
	_ = json.Unmarshal(raw, &events)
	if len(events) == 0 {
		if _, isMap := anyPayload.(map[string]any); isMap {
			var singleEv db.EdgeAIEvent
			if json.Unmarshal(raw, &singleEv) == nil {
				events = []db.EdgeAIEvent{singleEv}
			}
		}
	}
	for i := range events {
		events[i].DeviceID = dev.ID
		if events[i].ZoneID == "" {
			events[i].ZoneID = "main"
		}
		if events[i].SensorKind == "" {
			events[i].SensorKind = "vision_anonymous"
		}
	}
	if err := s.repo.InsertEdgeAIEvents(r.Context(), dev.WorkspaceID, events); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.evaluateEdgeAITriggers(r.Context(), dev, events)
	for _, ev := range events {
		s.dispatchWASMPluginEvent(r.Context(), dev.WorkspaceID, "ai_telemetry", map[string]any{
			"device_id":   dev.ID,
			"zone_id":     ev.ZoneID,
			"sensor_kind": ev.SensorKind,
			"occupancy":   ev.OccupancyCount,
			"dwell_ms":    ev.DwellMsAvg,
			"intent":      ev.Intent,
			"ambient_lux": ev.AmbientLux,
		})
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ingested": len(events)})
}

func (s *Server) evaluateEdgeAITriggers(ctx context.Context, dev *db.Device, events []db.EdgeAIEvent) {
	rules, err := s.repo.ListTriggerRules(ctx, dev.WorkspaceID)
	if err != nil || len(rules) == 0 {
		return
	}
	now := time.Now().UTC()
	for _, ev := range events {
		for _, rule := range rules {
			if !rule.Enabled {
				continue
			}
			srcLow := strings.ToLower(strings.TrimSpace(rule.SourceType))
			if srcLow != "edge_ai" && srcLow != "ai" && srcLow != "sensor" {
				continue
			}
			if !s.triggerMatchesDevice(rule, dev) {
				continue
			}
			if cond := strings.TrimSpace(rule.ConditionExpr); cond != "" {
				intentLower := strings.ToLower(ev.Intent)
				kindLower := strings.ToLower(ev.SensorKind)
				condLower := strings.ToLower(cond)
				if !strings.Contains(condLower, intentLower) && !strings.Contains(condLower, kindLower) &&
					!(strings.Contains(condLower, "occupancy") && ev.OccupancyCount > 0) {
					continue
				}
			}
			durSec := rule.DurationSec
			if durSec <= 0 {
				durSec = 30
			}
			ov := &db.ZoneOverride{
				WorkspaceID:     dev.WorkspaceID,
				Name:            fmt.Sprintf("EDGE_AI: %s (%s)", rule.Name, ev.SensorKind),
				ZoneID:          rule.ZoneID,
				TargetDeviceIDs: rule.TargetDeviceIDs,
				TargetTagExpr:   rule.TargetTagExpr,
				MediaID:         rule.MediaID,
				MediaType:       rule.MediaType,
				URL:             rule.URL,
				StartTimeUTC:    now.Format(time.RFC3339),
				EndTimeUTC:      now.Add(time.Duration(durSec) * time.Second).Format(time.RFC3339),
				Priority:        protocol.PriorityTrigger,
				Enabled:         true,
			}
			if s.repo.SaveZoneOverride(ctx, ov) == nil {
				s.notifyOverrideDevices(ctx, dev.WorkspaceID, ov.TargetDeviceIDs, ov.ID)
				s.hub.BroadcastWorkspace(dev.WorkspaceID, "override_updated", ov)
				s.hub.BroadcastWorkspace(dev.WorkspaceID, "trigger_fired", map[string]any{
					"rule_id":     rule.ID,
					"name":        rule.Name,
					"source":      "edge_ai",
					"device_id":   dev.ID,
					"override_id": ov.ID,
				})
				s.dispatchWASMPluginEvent(ctx, dev.WorkspaceID, "trigger_fired", map[string]any{
					"rule_id":     rule.ID,
					"source":      "edge_ai",
					"device_id":   dev.ID,
					"override_id": ov.ID,
				})
			}
		}
	}
}

func (s *Server) handleEdgeAISummary(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	sum, err := s.repo.SummarizeEdgeAI(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) handleListDataBoundSources(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListDataBoundSources(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []db.DataBoundSourceRecord{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateDataBoundSource(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		db.DataBoundSourceRecord
		Rows    []map[string]any `json:"rows"`
		CSVText string           `json:"csv_text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name required")
		return
	}
	src := req.DataBoundSourceRecord
	src.WorkspaceID = claims.WorkspaceID
	if strings.TrimSpace(src.Kind) == "" {
		if strings.TrimSpace(src.URL) == "" {
			src.Kind = "manual"
		} else {
			src.Kind = "json_rest"
		}
	}
	if src.Kind != "manual" && strings.TrimSpace(src.URL) == "" && len(req.Rows) == 0 && strings.TrimSpace(req.CSVText) == "" {
		writeError(w, http.StatusBadRequest, "url or inline rows required")
		return
	}
	if len(req.Rows) > 0 {
		raw, _ := json.Marshal(req.Rows)
		src.CachedRowsJSON = string(raw)
		src.LastSyncAt = time.Now().UTC().Format(time.RFC3339)
	} else if strings.TrimSpace(req.CSVText) != "" {
		rows, parseErr := databound.ParseBytes("csv", "", []byte(req.CSVText))
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid csv_text: "+parseErr.Error())
			return
		}
		raw, _ := json.Marshal(rows)
		src.CachedRowsJSON = string(raw)
		src.LastSyncAt = time.Now().UTC().Format(time.RFC3339)
	}
	if err := s.repo.SaveDataBoundSource(r.Context(), &src); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "databound_updated", src)
	writeJSON(w, http.StatusCreated, src)
}

func (s *Server) handleUpdateDataBoundRows(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	src, err := s.repo.GetDataBoundSource(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "databound source not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if src.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Rows    []map[string]any `json:"rows"`
		CSVText string           `json:"csv_text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	rows := req.Rows
	if strings.TrimSpace(req.CSVText) != "" {
		parsed, parseErr := databound.ParseBytes("csv", "", []byte(req.CSVText))
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid csv_text: "+parseErr.Error())
			return
		}
		rows = parsed
	}
	if rows == nil {
		rows = []map[string]any{}
	}
	raw, _ := json.Marshal(rows)
	if err := s.repo.UpdateDataBoundCache(r.Context(), src.ID, string(raw), ""); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, _ := s.repo.GetDataBoundSource(r.Context(), src.ID)
	s.notifyDataBoundDevices(r.Context(), claims.WorkspaceID, src.ID)
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "databound_updated", map[string]any{"source_id": src.ID, "count": len(rows)})
	writeJSON(w, http.StatusOK, map[string]any{"source": updated, "rows": rows, "count": len(rows)})
}

func (s *Server) notifyDataBoundDevices(ctx context.Context, workspaceID, sourceID string) {
	playlists, err := s.repo.ListPlaylists(ctx, workspaceID)
	if err != nil {
		return
	}
	plSet := make(map[string]struct{})
	for _, pl := range playlists {
		for _, it := range pl.Items {
			if it.DataSourceID == sourceID {
				plSet[pl.ID] = struct{}{}
				break
			}
		}
	}
	if len(plSet) == 0 {
		// Also check templates whose zones use fixed_item referencing sourceID directly.
		templates, err := s.repo.ListTemplates(ctx, workspaceID)
		if err != nil {
			return
		}
		affected := make(map[string]struct{})
		for _, tpl := range templates {
			for _, z := range tpl.Zones {
				if z.FixedItem != nil && z.FixedItem.DataSourceID == sourceID {
					affected[tpl.ID] = struct{}{}
					break
				}
			}
		}
		s.notifyTemplateDevices(ctx, workspaceID, affected, map[string]string{"databound_source_id": sourceID})
		return
	}
	templates, err := s.repo.ListTemplates(ctx, workspaceID)
	if err != nil {
		return
	}
	affected := make(map[string]struct{})
	for _, tpl := range templates {
		for _, z := range tpl.Zones {
			if _, ok := plSet[z.PlaylistID]; ok {
				affected[tpl.ID] = struct{}{}
				break
			}
			if z.FixedItem != nil && z.FixedItem.DataSourceID == sourceID {
				affected[tpl.ID] = struct{}{}
				break
			}
		}
	}
	s.notifyTemplateDevices(ctx, workspaceID, affected, map[string]string{"databound_source_id": sourceID})
}

func (s *Server) handleSyncDataBoundSource(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	src, err := s.repo.GetDataBoundSource(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "databound source not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if src.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := netguard.ValidateURL(src.URL, netguard.AllowPrivateURLs()); err != nil {
		writeError(w, http.StatusBadRequest, "invalid or blocked databound url: "+err.Error())
		return
	}
	rows, syncErr := databound.FetchAndParse(r.Context(), netguard.NewHTTPClient(10*time.Second, netguard.AllowPrivateURLs()), databound.SourceSpec{
		Kind:     src.Kind,
		URL:      src.URL,
		RootPath: src.RootPath,
		Headers:  src.Headers,
	})
	if syncErr != nil {
		_ = s.repo.UpdateDataBoundCache(r.Context(), src.ID, src.CachedRowsJSON, syncErr.Error())
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": syncErr.Error()})
		return
	}
	raw, _ := json.Marshal(rows)
	if err := s.repo.UpdateDataBoundCache(r.Context(), src.ID, string(raw), ""); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyDataBoundDevices(r.Context(), src.WorkspaceID, src.ID)
	s.hub.BroadcastWorkspace(src.WorkspaceID, "databound_updated", map[string]any{"source_id": src.ID, "count": len(rows)})
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "count": len(rows)})
}

func (s *Server) handleGetDataBoundData(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	src, err := s.repo.GetDataBoundSource(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "databound source not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if src.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(src.CachedRowsJSON))
}

func (s *Server) handleDeleteDataBoundSource(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	src, err := s.repo.GetDataBoundSource(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "databound source not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if src.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteDataBoundSource(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListVideowalls(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListVideowalls(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []videowall.WallLayout{}
	}
	writeJSON(w, http.StatusOK, list)
}

func videowallDeviceSet(wall videowall.WallLayout) map[string]struct{} {
	set := make(map[string]struct{})
	for _, devID := range wall.Assignments {
		if devID != "" {
			set[devID] = struct{}{}
		}
	}
	for _, t := range wall.Tiles {
		if t.DeviceID != "" {
			set[t.DeviceID] = struct{}{}
		}
	}
	return set
}

func (s *Server) checkVideowallLockConflicts(ctx context.Context, prevSet, nextSet map[string]struct{}) []string {
	var locked []string
	check := make(map[string]struct{})
	for devID := range nextSet {
		if prevSet == nil {
			check[devID] = struct{}{}
		} else if _, existed := prevSet[devID]; !existed {
			check[devID] = struct{}{}
		}
	}
	for devID := range prevSet {
		if _, stillPresent := nextSet[devID]; !stillPresent {
			check[devID] = struct{}{}
		}
	}
	for devID := range check {
		if dev, err := s.repo.GetDevice(ctx, devID); err == nil && dev.AssignmentLocked {
			locked = append(locked, devID)
		}
	}
	return locked
}

func (s *Server) handleCreateVideowall(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var wall videowall.WallLayout
	if err := json.NewDecoder(r.Body).Decode(&wall); err != nil || strings.TrimSpace(wall.Name) == "" {
		writeError(w, http.StatusBadRequest, "videowall name and dimensions required")
		return
	}
	if _, err := videowall.ComputeAllTiles(wall); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	nextSet := videowallDeviceSet(wall)
	if locked := s.checkVideowallLockConflicts(r.Context(), nil, nextSet); len(locked) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":             "selected display(s) assignment is locked",
			"locked_device_ids": locked,
		})
		return
	}
	wall.WorkspaceID = claims.WorkspaceID
	if err := s.repo.SaveVideowall(r.Context(), &wall); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for devID := range nextSet {
		if dev, err := s.repo.GetDevice(r.Context(), devID); err == nil && dev.WorkspaceID == claims.WorkspaceID {
			s.hub.SendToDevice(devID, "manifest_update", map[string]string{"videowall_id": wall.ID})
		}
	}
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "videowall_updated", wall)
	writeJSON(w, http.StatusCreated, wall)
}

func (s *Server) handleGetVideowallTiles(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	wall, err := s.repo.GetVideowall(r.Context(), r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "videowall not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if wall.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	tiles, err := videowall.ComputeAllTiles(*wall)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"wall": wall, "tiles": tiles})
}

func (s *Server) handleUpdateVideowall(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetVideowall(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "videowall not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var wall videowall.WallLayout
	if err := json.NewDecoder(r.Body).Decode(&wall); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	wall.ID = id
	wall.WorkspaceID = claims.WorkspaceID
	if strings.TrimSpace(wall.Name) == "" {
		wall.Name = prev.Name
	}
	if len(wall.Tiles) == 0 {
		if wall.Rows <= 0 {
			wall.Rows = prev.Rows
		}
		if wall.Cols <= 0 {
			wall.Cols = prev.Cols
		}
	}
	if wall.ScreenWidthMM <= 0 {
		wall.ScreenWidthMM = prev.ScreenWidthMM
	}
	if wall.ScreenHeightMM <= 0 {
		wall.ScreenHeightMM = prev.ScreenHeightMM
	}
	tiles, err := videowall.ComputeAllTiles(wall)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	prevSet := videowallDeviceSet(*prev)
	nextSet := videowallDeviceSet(wall)
	if locked := s.checkVideowallLockConflicts(r.Context(), prevSet, nextSet); len(locked) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":             "selected display(s) assignment is locked",
			"locked_device_ids": locked,
		})
		return
	}
	if err := s.repo.UpdateVideowall(r.Context(), &wall); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	affected := make(map[string]struct{})
	for devID := range prevSet {
		affected[devID] = struct{}{}
	}
	for devID := range nextSet {
		affected[devID] = struct{}{}
	}
	for devID := range affected {
		if dev, err := s.repo.GetDevice(r.Context(), devID); err == nil && dev.WorkspaceID == claims.WorkspaceID {
			s.hub.SendToDevice(devID, "manifest_update", map[string]string{"videowall_id": wall.ID})
		}
	}
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "videowall_updated", wall)
	writeJSON(w, http.StatusOK, map[string]any{"wall": wall, "tiles": tiles})
}

func (s *Server) handleDeleteVideowall(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	prev, err := s.repo.GetVideowall(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "videowall not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteVideowall(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if prev != nil {
		for devID := range videowallDeviceSet(*prev) {
			s.hub.SendToDevice(devID, "manifest_update", map[string]string{"videowall_deleted": id})
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
