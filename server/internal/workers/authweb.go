package workers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/ws"
)

// AuthWebSecretPayload stores encrypted dashboard credentials in auth_web_sources.secret_enc.
type AuthWebSecretPayload struct {
	Token    string            `json:"token,omitempty"`
	Username string            `json:"username,omitempty"`
	Password string            `json:"password,omitempty"`
	Cookie   string            `json:"cookie,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
	Script   string            `json:"script,omitempty"`
}

func deriveVaultKey(secret []byte) []byte {
	h := sha256.Sum256(secret)
	return h[:]
}

// EncryptVaultSecret seals credentials using ChaCha20-Poly1305 bound to workspaceID and sourceID.
func EncryptVaultSecret(secret []byte, workspaceID, sourceID, plaintext string) (string, error) {
	if strings.TrimSpace(plaintext) == "" {
		return "", nil
	}
	if len(secret) == 0 {
		return "", errors.New("vault encryption key unavailable")
	}
	aad := []byte(workspaceID + ":" + sourceID)
	sealed, err := wscrypto.EncryptEnvelope(deriveVaultKey(secret), []byte(plaintext), aad)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptVaultSecret unseals credentials stored by EncryptVaultSecret.
func DecryptVaultSecret(secret []byte, workspaceID, sourceID, encoded string) (string, error) {
	if strings.TrimSpace(encoded) == "" {
		return "", nil
	}
	if len(secret) == 0 {
		return "", errors.New("vault decryption key unavailable")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	aad := []byte(workspaceID + ":" + sourceID)
	plain, err := wscrypto.DecryptEnvelope(deriveVaultKey(secret), raw, aad)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// ApplyAuthWebCredentials injects decrypted credentials into an outbound HTTP request.
func ApplyAuthWebCredentials(req *http.Request, authType string, creds AuthWebSecretPayload) {
	for k, v := range creds.Headers {
		if strings.TrimSpace(k) != "" && v != "" {
			req.Header.Set(k, v)
		}
	}
	switch strings.ToLower(strings.TrimSpace(authType)) {
	case "bearer":
		if creds.Token != "" {
			req.Header.Set("Authorization", "Bearer "+creds.Token)
		}
	case "basic":
		if creds.Username != "" || creds.Password != "" {
			req.SetBasicAuth(creds.Username, creds.Password)
		}
	case "cookie":
		if creds.Cookie != "" {
			req.Header.Set("Cookie", creds.Cookie)
		}
	default:
		if creds.Token != "" {
			req.Header.Set("Authorization", "Bearer "+creds.Token)
		} else if creds.Cookie != "" {
			req.Header.Set("Cookie", creds.Cookie)
		}
	}
}

// SetSecret sets the server master secret used to decrypt AuthWebSource credentials.
func (s *Scheduler) SetSecret(secret []byte) {
	s.mu.Lock()
	s.secret = append([]byte(nil), secret...)
	s.mu.Unlock()
}

// SetHTTPClient sets an optional HTTP client used by AuthWeb sync workers.
func (s *Scheduler) SetHTTPClient(c *http.Client) {
	s.mu.Lock()
	s.httpClient = c
	s.mu.Unlock()
}

// SyncAuthWebSourcesAll refreshes due snapshot-mode AuthWebSources across all tenant workspaces.
func (s *Scheduler) SyncAuthWebSourcesAll(ctx context.Context) int {
	if s.cas == nil {
		return 0
	}
	tenants, err := s.repo.ListTenantWorkspaces(ctx)
	if err != nil {
		return 0
	}
	s.mu.Lock()
	secret := append([]byte(nil), s.secret...)
	client := s.httpClient
	s.mu.Unlock()

	now := time.Now().UTC()
	synced := 0
	for _, t := range tenants {
		sources, err := s.repo.ListAuthWebSources(ctx, t.ID)
		if err != nil {
			continue
		}
		for i := range sources {
			src := sources[i]
			if !src.Enabled || !strings.EqualFold(src.Mode, "snapshot") {
				continue
			}
			if src.LastSyncAt != "" {
				if lastT, pErr := time.Parse(time.RFC3339, src.LastSyncAt); pErr == nil {
					if now.Sub(lastT) < time.Duration(src.RefreshIntervalS)*time.Second {
						continue
					}
				}
			}
			if _, sErr := SyncAuthWebSourceWithClient(ctx, s.repo, s.cas, s.hub, secret, client, &src); sErr == nil {
				synced++
			}
		}
	}
	return synced
}

// SyncAuthWebSource forces an immediate snapshot sync for a single AuthWebSource.
func (s *Scheduler) SyncAuthWebSource(ctx context.Context, src *db.AuthWebSource) (*db.MediaAsset, error) {
	s.mu.Lock()
	secret := append([]byte(nil), s.secret...)
	client := s.httpClient
	s.mu.Unlock()
	return SyncAuthWebSourceWithClient(ctx, s.repo, s.cas, s.hub, secret, client, src)
}

var htmlTitleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
var htmlTagStripRe = regexp.MustCompile(`(?s)<[^>]*>`)

// SyncAuthWebSourceWithClient fetches an authenticated web dashboard snapshot, stores it in CAS, and notifies workspace devices.
func SyncAuthWebSourceWithClient(
	ctx context.Context,
	repo *db.Repository,
	cas storage.CASStore,
	hub *ws.Hub,
	secret []byte,
	client *http.Client,
	src *db.AuthWebSource,
) (*db.MediaAsset, error) {
	if cas == nil {
		return nil, errors.New("CAS store not configured")
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}

	var creds AuthWebSecretPayload
	if strings.TrimSpace(src.SecretEnc) != "" {
		plain, err := DecryptVaultSecret(secret, src.WorkspaceID, src.ID, src.SecretEnc)
		if err != nil {
			_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, src.LastSnapshotMediaID, time.Now().UTC().Format(time.RFC3339), "decrypt credentials: "+err.Error())
			return nil, err
		}
		if strings.TrimSpace(plain) != "" {
			if jErr := json.Unmarshal([]byte(plain), &creds); jErr != nil {
				creds.Token = strings.TrimSpace(plain)
			}
		}
	}

	// Prefer headless Chromium screenshot when binary exists and no custom HTTP client mock is active.
	var snapBytes []byte
	var snapMime, snapExt string
	if chromeBin := findChromiumBin(); chromeBin != "" && client.Transport == nil && creds.Token == "" && creds.Cookie == "" && len(creds.Headers) == 0 {
		if pngData, cErr := captureChromiumScreenshot(ctx, chromeBin, src.TargetURL, src.ViewportWidth, src.ViewportHeight); cErr == nil && len(pngData) > 0 {
			snapBytes = pngData
			snapMime = "image/png"
			snapExt = ".png"
		}
	}

	if len(snapBytes) == 0 {
		reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, src.TargetURL, nil)
		if err != nil {
			_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, src.LastSnapshotMediaID, time.Now().UTC().Format(time.RFC3339), err.Error())
			return nil, err
		}
		ApplyAuthWebCredentials(req, src.AuthType, creds)
		resp, err := client.Do(req)
		if err != nil {
			_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, src.LastSnapshotMediaID, time.Now().UTC().Format(time.RFC3339), err.Error())
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			err := fmt.Errorf("upstream HTTP %d", resp.StatusCode)
			_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, src.LastSnapshotMediaID, time.Now().UTC().Format(time.RFC3339), err.Error())
			return nil, err
		}
		bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if err != nil {
			_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, src.LastSnapshotMediaID, time.Now().UTC().Format(time.RFC3339), err.Error())
			return nil, err
		}
		ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
		switch {
		case strings.HasPrefix(ct, "image/png"):
			snapBytes, snapMime, snapExt = bodyBytes, "image/png", ".png"
		case strings.HasPrefix(ct, "image/jpeg"):
			snapBytes, snapMime, snapExt = bodyBytes, "image/jpeg", ".jpg"
		case strings.HasPrefix(ct, "application/pdf"):
			snapBytes, snapMime, snapExt = bodyBytes, "application/pdf", ".pdf"
		case strings.HasPrefix(ct, "image/svg+xml"):
			snapBytes, snapMime, snapExt = bodyBytes, "image/svg+xml", ".svg"
		default:
			snapBytes = renderCapturedHTMLSnapshotSVG(src.Name, src.TargetURL, string(bodyBytes), src.ViewportWidth, src.ViewportHeight)
			snapMime, snapExt = "image/svg+xml", ".svg"
		}
	}

	meta, err := cas.Put(ctx, bytes.NewReader(snapBytes))
	if err != nil {
		return nil, err
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	asset := &db.MediaAsset{
		WorkspaceID:   src.WorkspaceID,
		Filename:      "dashboard-" + src.ID + snapExt,
		MimeType:      snapMime,
		SizeBytes:     meta.SizeBytes,
		DurationMs:    15000,
		SHA256Hash:    meta.SHA256,
		Tags:          []string{"authweb", "authweb:" + src.ID, src.Name},
		SourceAssetID: src.ID,
	}
	if err := repo.CreateMediaAsset(ctx, asset); err != nil {
		return nil, err
	}
	_ = repo.ClearPurgedMediaHash(ctx, src.WorkspaceID, meta.SHA256)
	_ = repo.UpdateAuthWebSourceSync(ctx, src.ID, asset.ID, nowStr, "")

	if hub != nil {
		hub.BroadcastWorkspace(src.WorkspaceID, "authweb_synced", map[string]any{
			"source_id": src.ID,
			"media_id":  asset.ID,
			"synced_at": nowStr,
		})
	}
	return asset, nil
}

func findChromiumBin() string {
	if custom := strings.TrimSpace(os.Getenv("CHROME_BIN")); custom != "" {
		return custom
	}
	for _, candidate := range []string{"chromium", "chromium-browser", "google-chrome"} {
		if p, err := exec.LookPath(candidate); err == nil {
			return p
		}
	}
	return ""
}

func captureChromiumScreenshot(ctx context.Context, binPath, targetURL string, w, h int) ([]byte, error) {
	if w <= 0 {
		w = 1920
	}
	if h <= 0 {
		h = 1080
	}
	tmpDir, err := os.MkdirTemp("", "ws-chrome-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)
	outPng := filepath.Join(tmpDir, "shot.png")
	runCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(
		runCtx,
		binPath,
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		fmt.Sprintf("--window-size=%d,%d", w, h),
		"--screenshot="+outPng,
		targetURL,
	)
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return os.ReadFile(outPng)
}

func renderCapturedHTMLSnapshotSVG(name, targetURL, rawBody string, w, h int) []byte {
	if w <= 0 {
		w = 1920
	}
	if h <= 0 {
		h = 1080
	}
	title := name
	if m := htmlTitleRe.FindStringSubmatch(rawBody); len(m) == 2 && strings.TrimSpace(m[1]) != "" {
		title = strings.TrimSpace(htmlTagStripRe.ReplaceAllString(m[1], ""))
	}
	textExtract := strings.TrimSpace(htmlTagStripRe.ReplaceAllString(rawBody, " "))
	textExtract = strings.Join(strings.Fields(textExtract), " ")
	if len(textExtract) > 220 {
		textExtract = textExtract[:220] + "..."
	}
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 1200 675">
  <rect width="1200" height="675" fill="#0f172a"/>
  <rect x="48" y="48" width="1104" height="579" rx="20" fill="#111827" stroke="#334155" stroke-width="2"/>
  <text x="84" y="112" fill="#38bdf8" font-family="sans-serif" font-size="20" font-weight="bold">AUTHENTICATED DASHBOARD SNAPSHOT</text>
  <text x="84" y="164" fill="#f8fafc" font-family="sans-serif" font-size="38" font-weight="bold">%s</text>
  <text x="84" y="210" fill="#94a3b8" font-family="monospace" font-size="18">%s</text>
  <line x1="84" y1="246" x2="1116" y2="246" stroke="#1e293b" stroke-width="2"/>
  <text x="84" y="305" fill="#e2e8f0" font-family="sans-serif" font-size="22">%s</text>
  <text x="84" y="590" fill="#64748b" font-family="monospace" font-size="16">Synced UTC: %s</text>
</svg>`,
		w, h,
		html.EscapeString(title),
		html.EscapeString(targetURL),
		html.EscapeString(textExtract),
		time.Now().UTC().Format(time.RFC3339),
	)
	return []byte(svg)
}
