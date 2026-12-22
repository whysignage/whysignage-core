package api

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/workers"
)

func (s *Server) handleListOpsAuthProxies(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListOpsAuthProxies(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateOpsAuthProxy(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "auth-dashboard-proxy:header_token") {
		return
	}
	var req struct {
		Name               string            `json:"name"`
		Slug               string            `json:"slug"`
		TargetURL          string            `json:"target_url"`
		AuthType           string            `json:"auth_type"`
		HeaderName         string            `json:"header_name"`
		Secret             string            `json:"secret"`
		ExtraHeaders       map[string]string `json:"extra_headers"`
		LoginSteps         []map[string]any  `json:"login_steps"`
		CropRectSelector   string            `json:"crop_rect_selector"`
		RefreshIntervalSec int               `json:"refresh_interval_sec"`
		StripFrameHeaders  *bool             `json:"strip_frame_headers"`
		FallbackMediaID    string            `json:"fallback_media_id"`
		AlertOnError       *bool             `json:"alert_on_error"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.TargetURL) == "" {
		writeError(w, http.StatusBadRequest, "name and target_url are required")
		return
	}
	if err := netguard.ValidateURL(req.TargetURL, netguard.AllowPrivateURLs()); err != nil {
		writeError(w, http.StatusBadRequest, "blocked target_url: "+err.Error())
		return
	}
	authType := strings.ToLower(strings.TrimSpace(req.AuthType))
	if authType == "" {
		authType = "bearer"
	}
	if authType == "sso_snapshot" || len(req.LoginSteps) > 0 {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "auth-dashboard-proxy:headless_snapshot_sso") {
			return
		}
	}
	strip := true
	if req.StripFrameHeaders != nil {
		strip = *req.StripFrameHeaders
	}
	alertErr := true
	if req.AlertOnError != nil {
		alertErr = *req.AlertOnError
	}
	p := &db.OpsAuthProxy{
		WorkspaceID:        claims.WorkspaceID,
		Name:               strings.TrimSpace(req.Name),
		Slug:               req.Slug,
		TargetURL:          strings.TrimSpace(req.TargetURL),
		AuthType:           authType,
		HeaderName:         strings.TrimSpace(req.HeaderName),
		LoginSteps:         req.LoginSteps,
		CropRectSelector:   strings.TrimSpace(req.CropRectSelector),
		RefreshIntervalSec: req.RefreshIntervalSec,
		StripFrameHeaders:  strip,
		FallbackMediaID:    strings.TrimSpace(req.FallbackMediaID),
		AlertOnError:       alertErr,
	}
	if err := s.repo.CreateOpsAuthProxy(r.Context(), p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	changed := false
	if strings.TrimSpace(req.Secret) != "" {
		enc, err := workers.EncryptAESVaultSecret(s.jwtSecret, claims.WorkspaceID, "proxy:"+p.ID, req.Secret)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		p.SecretEnc = enc
		changed = true
	}
	if len(req.ExtraHeaders) > 0 {
		rawExtra, _ := json.Marshal(req.ExtraHeaders)
		enc, err := workers.EncryptAESVaultSecret(s.jwtSecret, claims.WorkspaceID, "proxy-headers:"+p.ID, string(rawExtra))
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		p.ExtraHeadersEnc = enc
		changed = true
	}
	if changed {
		_ = s.repo.UpdateOpsAuthProxy(r.Context(), p)
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleUpdateOpsAuthProxy(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	p, err := s.repo.GetOpsAuthProxy(r.Context(), id)
	if err != nil || p == nil || p.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "auth proxy not found")
		return
	}
	var req struct {
		Name               string            `json:"name"`
		TargetURL          string            `json:"target_url"`
		AuthType           string            `json:"auth_type"`
		HeaderName         string            `json:"header_name"`
		Secret             string            `json:"secret"`
		ExtraHeaders       map[string]string `json:"extra_headers"`
		LoginSteps         []map[string]any  `json:"login_steps"`
		CropRectSelector   string            `json:"crop_rect_selector"`
		RefreshIntervalSec int               `json:"refresh_interval_sec"`
		StripFrameHeaders  *bool             `json:"strip_frame_headers"`
		FallbackMediaID    string            `json:"fallback_media_id"`
		AlertOnError       *bool             `json:"alert_on_error"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.TargetURL) != "" {
		if err := netguard.ValidateURL(req.TargetURL, netguard.AllowPrivateURLs()); err != nil {
			writeError(w, http.StatusBadRequest, "blocked target_url: "+err.Error())
			return
		}
		p.TargetURL = strings.TrimSpace(req.TargetURL)
	}
	if strings.TrimSpace(req.Name) != "" {
		p.Name = strings.TrimSpace(req.Name)
	}
	if strings.TrimSpace(req.AuthType) != "" {
		p.AuthType = strings.ToLower(strings.TrimSpace(req.AuthType))
	}
	if strings.TrimSpace(req.HeaderName) != "" {
		p.HeaderName = strings.TrimSpace(req.HeaderName)
	}
	if req.LoginSteps != nil {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "auth-dashboard-proxy:headless_snapshot_sso") {
			return
		}
		p.LoginSteps = req.LoginSteps
	}
	if req.CropRectSelector != "" {
		p.CropRectSelector = req.CropRectSelector
	}
	if req.RefreshIntervalSec >= 15 {
		p.RefreshIntervalSec = req.RefreshIntervalSec
	}
	if req.StripFrameHeaders != nil {
		p.StripFrameHeaders = *req.StripFrameHeaders
	}
	if req.FallbackMediaID != "" {
		p.FallbackMediaID = req.FallbackMediaID
	}
	if req.AlertOnError != nil {
		p.AlertOnError = *req.AlertOnError
	}
	if strings.TrimSpace(req.Secret) != "" {
		enc, err := workers.EncryptAESVaultSecret(s.jwtSecret, claims.WorkspaceID, "proxy:"+p.ID, req.Secret)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		p.SecretEnc = enc
	}
	if len(req.ExtraHeaders) > 0 {
		rawExtra, _ := json.Marshal(req.ExtraHeaders)
		enc, err := workers.EncryptAESVaultSecret(s.jwtSecret, claims.WorkspaceID, "proxy-headers:"+p.ID, string(rawExtra))
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		p.ExtraHeadersEnc = enc
	}
	if err := s.repo.UpdateOpsAuthProxy(r.Context(), p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleDeleteOpsAuthProxy(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := s.repo.DeleteOpsAuthProxy(r.Context(), r.PathValue("id"), claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) signProxyToken(p *db.OpsAuthProxy, expUnix int64) string {
	msg := fmt.Sprintf("%s:%s:%s:%d", p.WorkspaceID, p.ID, p.Slug, expUnix)
	mac := hmac.New(sha256.New, s.jwtSecret)
	_, _ = mac.Write([]byte("ops-proxy:" + msg))
	sig := hex.EncodeToString(mac.Sum(nil))
	return fmt.Sprintf("%d.%s", expUnix, sig)
}

func (s *Server) verifyProxyToken(p *db.OpsAuthProxy, token string) bool {
	if p == nil {
		return false
	}
	parts := strings.SplitN(strings.TrimSpace(token), ".", 2)
	if len(parts) != 2 {
		return false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Now().UTC().Unix() > exp {
		return false
	}
	expected := s.signProxyToken(p, exp)
	return hmac.Equal([]byte(token), []byte(expected))
}

func (s *Server) authorizePublicOpsAuthProxy(r *http.Request, p *db.OpsAuthProxy) bool {
	if p == nil {
		return false
	}
	candidates := []string{
		r.URL.Query().Get("token"),
		r.Header.Get("X-WhySignage-Proxy-Token"),
		r.Header.Get("X-Proxy-Token"),
	}
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		candidates = append(candidates, strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")))
	}
	for _, tok := range candidates {
		if tok != "" && s.verifyProxyToken(p, tok) {
			return true
		}
	}
	return false
}

func (s *Server) handleIssueAuthProxyToken(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	p, err := s.repo.GetOpsAuthProxy(r.Context(), id)
	if err != nil || p == nil || p.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "auth proxy not found")
		return
	}
	exp := time.Now().UTC().Add(1 * time.Hour).Unix()
	tok := s.signProxyToken(p, exp)
	writeJSON(w, http.StatusOK, map[string]any{
		"token":         tok,
		"expires_at":    time.Unix(exp, 0).UTC().Format(time.RFC3339),
		"proxy_path":    fmt.Sprintf("/api/v1/public/ops/proxy/%s?token=%s", p.Slug, tok),
		"snapshot_path": fmt.Sprintf("/api/v1/public/ops/proxy/%s/snapshot?token=%s", p.Slug, tok),
	})
}

const maxOpsSnapshot = 8 << 20

func safeOpsSnapshot(raw []byte) ([]byte, bool) {
	if len(raw) == 0 || len(raw) > maxOpsSnapshot {
		return nil, false
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "png" && format != "jpeg") ||
		cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 4096 || cfg.Height > 4096 {
		return nil, false
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, false
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil || out.Len() > maxOpsSnapshot {
		return nil, false
	}
	return out.Bytes(), true
}

func writeOpsSnapshot(w http.ResponseWriter, encoded string) bool {
	if len(encoded) > base64.StdEncoding.EncodedLen(maxOpsSnapshot) {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return false
	}
	safe, ok := safeOpsSnapshot(raw)
	if !ok {
		return false
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-WhySignage-Fallback", "snapshot")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-SHA256", sha256HexBytes(safe))
	_, _ = w.Write(safe)
	return true
}

func (s *Server) handleUploadAuthProxySnapshot(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "auth-dashboard-proxy:headless_snapshot_sso") {
		return
	}
	id := r.PathValue("id")
	p, err := s.repo.GetOpsAuthProxy(r.Context(), id)
	if err != nil || p == nil || p.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "auth proxy not found")
		return
	}
	var req struct {
		SnapshotB64 string `json:"snapshot_b64"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, int64(base64.StdEncoding.EncodedLen(maxOpsSnapshot))+4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.SnapshotB64))
	if err != nil || len(raw) == 0 {
		writeError(w, http.StatusBadRequest, "valid base64 snapshot required")
		return
	}
	safe, ok := safeOpsSnapshot(raw)
	if !ok {
		writeError(w, http.StatusBadRequest, "valid bounded PNG or JPEG snapshot required")
		return
	}
	p.SnapshotB64 = base64.StdEncoding.EncodeToString(safe)
	p.SnapshotSHA256 = sha256HexBytes(safe)
	p.SnapshotAt = time.Now().UTC().Format(time.RFC3339)
	if err := s.repo.UpdateOpsAuthProxy(r.Context(), p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	exp := time.Now().UTC().Add(1 * time.Hour).Unix()
	tok := s.signProxyToken(p, exp)
	writeJSON(w, http.StatusOK, map[string]any{
		"snapshot_sha256": p.SnapshotSHA256,
		"snapshot_at":     p.SnapshotAt,
		"token":           tok,
		"expires_at":      time.Unix(exp, 0).UTC().Format(time.RFC3339),
		"snapshot_path":   fmt.Sprintf("/api/v1/public/ops/proxy/%s/snapshot?token=%s", p.Slug, tok),
	})
}

func (s *Server) handlePublicOpsAuthProxyFetch(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	p, err := s.repo.GetOpsAuthProxyBySlug(r.Context(), slug)
	if err != nil || !s.authorizePublicOpsAuthProxy(r, p) {
		writeError(w, http.StatusUnauthorized, "invalid or expired proxy token")
		return
	}

	headers := map[string]string{}
	if strings.TrimSpace(p.SecretEnc) != "" {
		plain, decErr := workers.DecryptAESVaultSecret(s.jwtSecret, p.WorkspaceID, "proxy:"+p.ID, p.SecretEnc)
		if decErr == nil && strings.TrimSpace(plain) != "" {
			switch p.AuthType {
			case "bearer":
				if !strings.HasPrefix(strings.ToLower(plain), "bearer ") {
					plain = "Bearer " + plain
				}
				headers["Authorization"] = plain
			case "basic":
				if !strings.HasPrefix(strings.ToLower(plain), "basic ") {
					plain = "Basic " + base64.StdEncoding.EncodeToString([]byte(plain))
				}
				headers["Authorization"] = plain
			case "cookie":
				headers["Cookie"] = plain
			default:
				hName := strings.TrimSpace(p.HeaderName)
				if hName == "" {
					hName = "X-API-Key"
				}
				headers[hName] = plain
			}
		}
	}
	if strings.TrimSpace(p.ExtraHeadersEnc) != "" {
		if plainExtra, decErr := workers.DecryptAESVaultSecret(s.jwtSecret, p.WorkspaceID, "proxy-headers:"+p.ID, p.ExtraHeadersEnc); decErr == nil {
			var extra map[string]string
			if json.Unmarshal([]byte(plainExtra), &extra) == nil {
				for k, v := range extra {
					headers[k] = v
				}
			}
		}
	}

	body, status, upHeaders, fErr := s.safeFetchURL(r.Context(), p.TargetURL, headers)
	p.LastStatusCode = status
	if fErr != nil || status >= 400 {
		errMsg := fmt.Sprintf("upstream status %d", status)
		if fErr != nil {
			errMsg = fErr.Error()
		}
		p.LastError = errMsg
		_ = s.repo.UpdateOpsAuthProxy(r.Context(), p)
		if p.AlertOnError {
			s.dispatchNotifications(p.WorkspaceID, "auth_proxy_error", map[string]any{
				"proxy_id":    p.ID,
				"proxy_name":  p.Name,
				"slug":        p.Slug,
				"status_code": status,
				"error":       errMsg,
			})
		}
		if p.SnapshotB64 != "" && writeOpsSnapshot(w, p.SnapshotB64) {
			return
		}
		w.Header().Set("X-WhySignage-Auth-Alert", "true")
		writeError(w, http.StatusBadGateway, errMsg)
		return
	}

	p.LastError = ""
	_ = s.repo.UpdateOpsAuthProxy(r.Context(), p)

	// External active content must never inherit the console origin or its API access.
	ct, _, _ := mime.ParseMediaType(upHeaders.Get("Content-Type"))
	switch ct {
	case "text/html", "text/plain", "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		ct = "application/octet-stream"
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-SHA256", sha256HexBytes(body))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (s *Server) handlePublicOpsAuthProxySnapshot(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	p, err := s.repo.GetOpsAuthProxyBySlug(r.Context(), slug)
	if err != nil || !s.authorizePublicOpsAuthProxy(r, p) {
		writeError(w, http.StatusUnauthorized, "invalid or expired proxy token")
		return
	}
	if !writeOpsSnapshot(w, p.SnapshotB64) {
		writeError(w, http.StatusNotFound, "snapshot not available")
	}
}
