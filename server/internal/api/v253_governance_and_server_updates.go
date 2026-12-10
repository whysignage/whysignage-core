package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/version"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/notify"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

var (
	v253SemverRe        = regexp.MustCompile(`^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$`)
	v253NotesMinCoreRe  = regexp.MustCompile(`(?im)min[_\s-]*core[_\s-]*version\s*[:=]\s*v?((?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*))`)
)

func (s *Server) registerV253Routes(mux *http.ServeMux) {
	// Self-hosted Core server self-update & Cloud Platform Super-Admin status
	requireSystemUpdateAdmin := func(next http.HandlerFunc) http.HandlerFunc {
		return s.requireUser(func(w http.ResponseWriter, r *http.Request) {
			claims := r.Context().Value(ctxUserClaims).(*UserClaims)
			if !s.userHasPermission(r.Context(), claims, rbac.PermSystemUpdate) || !s.isPlatformSuperAdmin(r, claims) {
				writeError(w, http.StatusForbidden, "only authorized platform/system administrator can manage server updates")
				return
			}
			next(w, r)
		})
	}
	mux.HandleFunc("GET /api/v1/system/updates/server-status", requireSystemUpdateAdmin(s.handleGetServerUpdateStatus))
	mux.HandleFunc("POST /api/v1/system/updates/apply-server", requireSystemUpdateAdmin(s.handleApplyServerUpdate))

	// User registration admin approval workflow
	mux.HandleFunc("POST /api/v1/users/{id}/approve", s.requirePermission(rbac.PermUsersManage, s.handleApproveUserRegistration))
	mux.HandleFunc("POST /api/v1/users/{id}/reject", s.requirePermission(rbac.PermUsersManage, s.handleRejectUserRegistration))

	// Urgent software update email alerts for the Update Manager
	mux.HandleFunc("GET /api/v1/updates/alert-config", s.requireAnyPermission(s.handleGetUpdateAlertConfig, rbac.PermSystemUpdate, rbac.PermOTAManage, rbac.PermPluginsManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("PUT /api/v1/updates/alert-config", s.requireAnyPermission(s.handleUpdateUpdateAlertConfig, rbac.PermSystemUpdate, rbac.PermOTAManage, rbac.PermWorkspaceManage))
	mux.HandleFunc("POST /api/v1/updates/alert-config/test", s.requireAnyPermission(s.handleTestUpdateAlertConfig, rbac.PermSystemUpdate, rbac.PermOTAManage, rbac.PermWorkspaceManage))
}

// SetServerUpdateHooks configures deterministic binary target and restart behavior for tests.
func (s *Server) SetServerUpdateHooks(binaryPath string, restartFn func()) {
	s.advSchedMu.Lock()
	defer s.advSchedMu.Unlock()
	s.serverUpdateBinaryPath = strings.TrimSpace(binaryPath)
	s.serverUpdateRestartFn = restartFn
}

func (s *Server) userHasPermission(ctx context.Context, claims *UserClaims, required string) bool {
	if claims == nil {
		return false
	}
	return rbac.HasPermission(s.resolveUserPermissions(ctx, claims), required)
}

func (s *Server) isCloudDeployment() bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("WHYSIGNAGE_DEPLOYMENT_MODE")), "cloud") {
		return true
	}
	return s.remoteWorkspacePolicy() != nil
}

func splitCSVLower(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		clean := strings.ToLower(strings.TrimSpace(part))
		if clean != "" {
			out = append(out, clean)
		}
	}
	return out
}

func (s *Server) isPlatformAdminWorkspace(workspaceID string) bool {
	ws := strings.ToLower(strings.TrimSpace(workspaceID))
	if ws == "" {
		return false
	}
	allowedWS := splitCSVLower(os.Getenv("CLOUD_PLATFORM_ADMIN_WORKSPACES"))
	if len(allowedWS) == 0 {
		allowedWS = []string{"ws-default"}
	}
	for _, a := range allowedWS {
		if ws == a {
			return true
		}
	}
	return false
}

func (s *Server) isPlatformSuperAdmin(r *http.Request, claims *UserClaims) bool {
	if claims == nil {
		return false
	}
	if r != nil {
		_, bound, invalid := s.verifiedDomainWorkspace(r)
		if invalid || bound {
			return false
		}
	}
	if s.isCloudDeployment() {
		if claims.Role != "super_admin" {
			return false
		}
		if !s.isPlatformAdminWorkspace(claims.WorkspaceID) {
			return false
		}
		allowedEmails := splitCSVLower(os.Getenv("CLOUD_PLATFORM_ADMIN_EMAILS"))
		if len(allowedEmails) > 0 {
			email := strings.ToLower(strings.TrimSpace(claims.Email))
			matched := false
			for _, ae := range allowedEmails {
				if email == ae {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		}
		return true
	}
	return s.userHasPermission(r.Context(), claims, rbac.PermSystemUpdate)
}

func writeCoreVersionIncompatibleError(w http.ResponseWriter, requiredMinCore string) {
	reqClean := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(requiredMinCore), "v"), "V")
	curClean := version.Normalized()
	writeJSON(w, http.StatusConflict, map[string]any{
		"error":                    fmt.Sprintf("Aggiorna prima il portale WhySignage Core alla versione >= v%s (versione attuale: v%s).", reqClean, curClean),
		"code":                     "core_version_too_old",
		"required_min_core_version": reqClean,
		"current_core_version":     curClean,
	})
}

func detectReleaseUrgency(title, body string, metaUrgent bool) bool {
	if metaUrgent {
		return true
	}
	combined := strings.ToLower(title + "\n" + body)
	for _, marker := range []string{
		"[urgent]", "[security]", "[critical]", "[hotfix]",
		"urgent: true", "severity: critical", "severity: high",
		"cve-20", "security advisory", "critical security",
	} {
		if strings.Contains(combined, marker) {
			return true
		}
	}
	return false
}

func extractMinCoreVersionFromNotes(notes string) string {
	m := v253NotesMinCoreRe.FindStringSubmatch(notes)
	if len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func parseEmailList(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	seen := map[string]bool{}
	out := make([]string, 0)
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n'
	}) {
		clean := strings.ToLower(strings.TrimSpace(part))
		if clean == "" {
			continue
		}
		if !validProvisionEmail(clean) {
			return nil, fmt.Errorf("invalid email address: %s", clean)
		}
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out, nil
}

func (s *Server) detectSelfUpdateCapability() (mode string, supported bool, targetBin string) {
	if updaterURL := strings.TrimSpace(os.Getenv("CORE_UPDATER_URL")); updaterURL != "" {
		return "updater_daemon", true, ""
	}
	s.advSchedMu.Lock()
	overrideBin := s.serverUpdateBinaryPath
	s.advSchedMu.Unlock()
	if overrideBin != "" {
		targetBin = overrideBin
	} else {
		exe, err := os.Executable()
		if err != nil {
			return "read_only_container", false, ""
		}
		if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
			exe = resolved
		}
		targetBin = exe
	}
	// Check if container without writable binary directory or explicit /.dockerenv
	dir := filepath.Dir(targetBin)
	probe, err := os.CreateTemp(dir, ".whysignage-update-probe-*")
	if err != nil {
		return "read_only_container", false, targetBin
	}
	probePath := probe.Name()
	_ = probe.Close()
	_ = os.Remove(probePath)
	return "binary", true, targetBin
}

func (s *Server) handleGetServerUpdateStatus(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.isPlatformSuperAdmin(r, claims) {
		writeError(w, http.StatusForbidden, "only platform super-admin can manage server updates")
		return
	}
	cached, _ := s.repo.ListUpstreamReleaseCache(r.Context())
	var coreCache *db.UpstreamReleaseCache
	for i := range cached {
		if cached[i].Component == "core" {
			coreCache = &cached[i]
			break
		}
	}
	curVer := version.Normalized()
	latestVer := ""
	releaseURL := ""
	releaseNotes := ""
	publishedAt := ""
	checkedAt := ""
	isUrgent := false
	avail := false
	if coreCache != nil {
		latestVer = coreCache.LatestVersion
		releaseURL = coreCache.ReleaseURL
		releaseNotes = coreCache.ReleaseNotes
		publishedAt = coreCache.PublishedAtUTC
		checkedAt = coreCache.CheckedAtUTC
		isUrgent = coreCache.IsUrgent
		avail = latestVer != "" && compareSemverStrings(latestVer, curVer) > 0
	}
	deployMode := "self_hosted"
	if s.isCloudDeployment() {
		deployMode = "cloud"
	}
	selfMode, supported, _ := s.detectSelfUpdateCapability()
	if deployMode == "cloud" {
		selfMode = "cloud_updater"
		supported = true
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deployment_mode":       deployMode,
		"can_update_server":     true,
		"core_version":          curVer,
		"latest_core_version":   latestVer,
		"update_available":      avail,
		"is_urgent":             isUrgent,
		"release_url":           releaseURL,
		"release_notes":         releaseNotes,
		"published_at_utc":      publishedAt,
		"checked_at_utc":        checkedAt,
		"self_update_mode":      selfMode,
		"self_update_supported": supported,
		"state":                 "idle",
	})
}

func parseSHA256Sums(raw, targetFilename string) (string, bool) {
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(strings.TrimSpace(fields[0]))
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		if name == targetFilename || filepath.Base(name) == targetFilename {
			if len(hash) == 64 {
				return hash, true
			}
		}
	}
	return "", false
}

func (s *Server) handleApplyServerUpdate(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.isPlatformSuperAdmin(r, claims) {
		writeError(w, http.StatusForbidden, "only platform super-admin can apply server updates")
		return
	}
	var req struct {
		TargetVersion string `json:"target_version"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)

	// Path 1: Delegate to external loopback updater daemon if configured
	if updaterURL := strings.TrimSpace(os.Getenv("CORE_UPDATER_URL")); updaterURL != "" {
		secret := strings.TrimSpace(os.Getenv("CORE_UPDATER_SECRET"))
		if secret == "" {
			secret = strings.TrimSpace(os.Getenv("WORKSPACE_POLICY_SECRET"))
		}
		if len(secret) < 32 {
			writeError(w, http.StatusServiceUnavailable, "updater daemon secret is not configured")
			return
		}
		payload, _ := json.Marshal(map[string]string{
			"core_version": strings.TrimSpace(req.TargetVersion),
		})
		fwdReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, strings.TrimRight(updaterURL, "/")+"/apply", bytes.NewReader(payload))
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		fwdReq.Header.Set("Authorization", "Bearer "+secret)
		fwdReq.Header.Set("Content-Type", "application/json")
		resp, err := (&http.Client{Timeout: 25 * time.Second}).Do(fwdReq)
		if err != nil {
			writeError(w, http.StatusBadGateway, "updater daemon unreachable: "+err.Error())
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if resp.StatusCode >= 400 {
			writeError(w, resp.StatusCode, string(body))
			return
		}
		_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
			WorkspaceID: claims.WorkspaceID,
			ActorID:     claims.UserID,
			Action:      "SYSTEM_CORE_UPDATE_TRIGGERED",
			TargetType:  "system",
			TargetID:    "core",
			Severity:    "warning",
			DetailsJSON: fmt.Sprintf(`{"mode":"updater_daemon","target_version":%q}`, strings.TrimSpace(req.TargetVersion)),
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(body)
		return
	}

	// Path 2: Self-hosted verified in-place binary update
	selfMode, supported, targetBin := s.detectSelfUpdateCapability()
	if !supported || selfMode != "binary" {
		writeError(w, http.StatusConflict, "server binary directory is read-only; configure CORE_UPDATER_URL or run the updater sidecar")
		return
	}

	// Fetch release metadata from GitHub Releases API (or configured mirror)
	relURL := fmt.Sprintf("%s/repos/whysignage/whysignage-core/releases/latest", s.resolvedReleasesAPIBase())
	if tv := strings.TrimSpace(req.TargetVersion); tv != "" {
		cleanTV := strings.TrimPrefix(strings.TrimPrefix(tv, "v"), "V")
		if !v253SemverRe.MatchString(cleanTV) {
			writeError(w, http.StatusBadRequest, "invalid target_version semver")
			return
		}
		relURL = fmt.Sprintf("%s/repos/whysignage/whysignage-core/releases/tags/v%s", s.resolvedReleasesAPIBase(), cleanTV)
	}
	if err := netguard.ValidateURL(relURL, netguard.AllowPrivateURLs()); err != nil {
		writeError(w, http.StatusBadRequest, "blocked release URL: "+err.Error())
		return
	}
	httpClient := netguard.NewHTTPClient(60*time.Second, netguard.AllowPrivateURLs())
	ghReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, relURL, nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	ghReq.Header.Set("Accept", "application/vnd.github+json")
	ghReq.Header.Set("User-Agent", "WhySignage-Core/"+version.Normalized())
	ghResp, err := httpClient.Do(ghReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed fetching core release metadata: "+err.Error())
		return
	}
	defer ghResp.Body.Close()
	if ghResp.StatusCode != http.StatusOK {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("core release metadata returned HTTP %d", ghResp.StatusCode))
		return
	}
	var gh struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(ghResp.Body, 2<<20)).Decode(&gh); err != nil {
		writeError(w, http.StatusBadGateway, "invalid release metadata json")
		return
	}
	targetVer := strings.TrimPrefix(strings.TrimSpace(gh.TagName), "v")
	if !v253SemverRe.MatchString(targetVer) {
		writeError(w, http.StatusBadGateway, "release tag is not valid semver")
		return
	}

	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	expectedBinName := fmt.Sprintf("whysignage-server-%s-%s%s", runtime.GOOS, runtime.GOARCH, ext)
	var binURL, sumsURL string
	for _, a := range gh.Assets {
		if a.Name == expectedBinName {
			binURL = a.BrowserDownloadURL
		} else if a.Name == "SHA256SUMS.txt" {
			sumsURL = a.BrowserDownloadURL
		}
	}
	if binURL == "" || sumsURL == "" {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("release v%s missing %s or SHA256SUMS.txt", targetVer, expectedBinName))
		return
	}
	if err := netguard.ValidateURL(sumsURL, netguard.AllowPrivateURLs()); err != nil {
		writeError(w, http.StatusBadRequest, "blocked checksum URL")
		return
	}
	if err := netguard.ValidateURL(binURL, netguard.AllowPrivateURLs()); err != nil {
		writeError(w, http.StatusBadRequest, "blocked binary URL")
		return
	}

	sumsReq, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, sumsURL, nil)
	sumsResp, err := httpClient.Do(sumsReq)
	if err != nil || sumsResp.StatusCode != http.StatusOK {
		if sumsResp != nil {
			_ = sumsResp.Body.Close()
		}
		writeError(w, http.StatusBadGateway, "failed downloading SHA256SUMS.txt")
		return
	}
	sumsBytes, _ := io.ReadAll(io.LimitReader(sumsResp.Body, 256<<10))
	_ = sumsResp.Body.Close()
	expectedSHA, ok := parseSHA256Sums(string(sumsBytes), expectedBinName)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "SHA256SUMS.txt missing checksum for "+expectedBinName)
		return
	}

	binReq, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, binURL, nil)
	binResp, err := httpClient.Do(binReq)
	if err != nil || binResp.StatusCode != http.StatusOK {
		if binResp != nil {
			_ = binResp.Body.Close()
		}
		writeError(w, http.StatusBadGateway, "failed downloading core binary")
		return
	}
	defer binResp.Body.Close()

	newPath := targetBin + ".new"
	f, err := os.OpenFile(newPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed creating staged binary: "+err.Error())
		return
	}
	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(binResp.Body, 256<<20)); err != nil {
		_ = f.Close()
		_ = os.Remove(newPath)
		writeError(w, http.StatusBadGateway, "failed writing staged binary: "+err.Error())
		return
	}
	_ = f.Close()
	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if actualSHA != expectedSHA {
		_ = os.Remove(newPath)
		writeError(w, http.StatusUnprocessableEntity, "core binary sha256 mismatch")
		return
	}

	prevPath := targetBin + ".prev"
	if origBytes, rErr := os.ReadFile(targetBin); rErr == nil {
		_ = os.WriteFile(prevPath, origBytes, 0o755)
	}
	if err := os.Rename(newPath, targetBin); err != nil {
		_ = os.Remove(newPath)
		writeError(w, http.StatusInternalServerError, "failed swapping server binary: "+err.Error())
		return
	}

	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "SYSTEM_CORE_UPDATED",
		TargetType:  "system",
		TargetID:    "core",
		Severity:    "warning",
		DetailsJSON: fmt.Sprintf(`{"from_version":%q,"target_version":%q,"sha256":%q}`, version.Normalized(), targetVer, actualSHA),
	})

	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":         "restarting",
		"from_version":   version.Normalized(),
		"target_version": targetVer,
		"sha256":         actualSHA,
		"backup_path":    prevPath,
	})

	s.advSchedMu.Lock()
	restartFn := s.serverUpdateRestartFn
	s.advSchedMu.Unlock()
	if restartFn != nil {
		restartFn()
	} else {
		go func() {
			time.Sleep(500 * time.Millisecond)
			if p, pErr := os.FindProcess(os.Getpid()); pErr == nil {
				_ = p.Signal(syscall.SIGTERM)
			}
		}()
	}
}

// --- User Registration Notification & Admin Approval ---

func (s *Server) resolveRegistrationNotifyRecipients(ctx context.Context, workspaceID, mode, customRaw string) []string {
	normMode, ok := db.NormalizeRegistrationNotifyMode(mode)
	if !ok || normMode == "none" {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0)
	add := func(em string) {
		clean := strings.ToLower(strings.TrimSpace(em))
		if clean != "" && validProvisionEmail(clean) && !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	if normMode == "admins" || normMode == "admins_and_custom" {
		if users, err := s.repo.ListUsers(ctx, workspaceID); err == nil {
			for _, u := range users {
				if u.ApprovalStatus != "" && u.ApprovalStatus != "approved" {
					continue
				}
				if u.Role == "super_admin" || u.Role == "admin" {
					add(u.Email)
					continue
				}
				perms := s.resolveUserPermissions(ctx, &UserClaims{
					UserID:      u.ID,
					WorkspaceID: u.WorkspaceID,
					Role:        u.Role,
					RoleID:      u.RoleID,
				})
				if rbac.HasPermission(perms, rbac.PermUsersManage) {
					add(u.Email)
				}
			}
		}
	}
	if normMode == "custom" || normMode == "admins_and_custom" {
		if parsed, err := parseEmailList(customRaw); err == nil {
			for _, em := range parsed {
				add(em)
			}
		}
	}
	sort.Strings(out)
	return out
}

func formatAdminNewUserNotificationEmail(locale, brandName, userName, userEmail, role, portalURL string, pendingApproval bool) (string, string) {
	if strings.TrimSpace(brandName) == "" {
		brandName = "WhySignage"
	}
	loc := strings.ToLower(strings.TrimSpace(locale))
	if idx := strings.IndexByte(loc, '-'); idx > 0 {
		loc = loc[:idx]
	}
	if loc == "it" {
		if pendingApproval {
			return fmt.Sprintf("[%s] Nuovo utente in attesa di approvazione: %s", brandName, userEmail),
				fmt.Sprintf("Un nuovo utente ha completato la verifica email su %s ed è in attesa di approvazione.\n\nNome: %s\nEmail: %s\nRuolo previsto: %s\n\nApri Governance -> Utenti sul portale per approvare o rifiutare l'accesso:\n%s",
					brandName, userName, userEmail, role, portalURL)
		}
		return fmt.Sprintf("[%s] Nuovo utente registrato: %s", brandName, userEmail),
			fmt.Sprintf("Un nuovo utente si è registrato autonomamente su %s.\n\nNome: %s\nEmail: %s\nRuolo assegnato: %s\n\nPortale: %s",
				brandName, userName, userEmail, role, portalURL)
	}
	if pendingApproval {
		return fmt.Sprintf("[%s] New user awaiting approval: %s", brandName, userEmail),
			fmt.Sprintf("A new user verified their email on %s and is awaiting administrator approval.\n\nName: %s\nEmail: %s\nDefault role: %s\n\nOpen Governance -> Users in the portal to approve or reject access:\n%s",
				brandName, userName, userEmail, role, portalURL)
	}
	return fmt.Sprintf("[%s] New user registered: %s", brandName, userEmail),
		fmt.Sprintf("A new user self-registered on %s.\n\nName: %s\nEmail: %s\nAssigned role: %s\n\nPortal: %s",
			brandName, userName, userEmail, role, portalURL)
}

func formatUserApprovalResultEmail(locale, brandName, userName, portalURL string, approved bool) (string, string) {
	if strings.TrimSpace(brandName) == "" {
		brandName = "WhySignage"
	}
	loc := strings.ToLower(strings.TrimSpace(locale))
	if idx := strings.IndexByte(loc, '-'); idx > 0 {
		loc = loc[:idx]
	}
	if loc == "it" {
		if approved {
			return fmt.Sprintf("[%s] Account approvato", brandName),
				fmt.Sprintf("Ciao %s,\n\nIl tuo account su %s è stato approvato dall'amministratore. Ora puoi accedere al portale:\n%s", userName, brandName, portalURL)
		}
		return fmt.Sprintf("[%s] Richiesta di registrazione non approvata", brandName),
			fmt.Sprintf("Ciao %s,\n\nLa tua richiesta di registrazione su %s non è stata approvata dall'amministratore.", userName, brandName)
	}
	if approved {
		return fmt.Sprintf("[%s] Your account has been approved", brandName),
			fmt.Sprintf("Hello %s,\n\nYour %s account has been approved by an administrator. You can now sign in:\n%s", userName, brandName, portalURL)
	}
	return fmt.Sprintf("[%s] Account registration not approved", brandName),
		fmt.Sprintf("Hello %s,\n\nYour registration request on %s was not approved by an administrator.", userName, brandName)
}

func (s *Server) sendUserRegistrationNotificationEmails(ctx context.Context, r *http.Request, pol *db.WorkspaceAuthPolicy, bound bool, u *db.User, pendingApproval bool) {
	if pol == nil || u == nil {
		return
	}
	recipients := s.resolveRegistrationNotifyRecipients(ctx, u.WorkspaceID, pol.RegistrationNotifyMode, pol.RegistrationNotifyEmails)
	if len(recipients) == 0 {
		return
	}
	smtpCfg, _, smtpOK := s.resolveWorkspaceAuthSMTP(ctx, u.WorkspaceID)
	if !smtpOK {
		return
	}
	ws, _ := s.repo.GetWorkspaceByID(ctx, u.WorkspaceID)
	locale := "it"
	if ws != nil && strings.TrimSpace(ws.DefaultLocale) != "" {
		locale = ws.DefaultLocale
	}
	brandName := s.effectiveAuthBrandName(ctx, r, u.WorkspaceID)
	portalURL := s.resolvePortalOrigin(ctx, r, u.WorkspaceID, bound)
	subject, body := formatAdminNewUserNotificationEmail(locale, brandName, u.Name, u.Email, u.Role, portalURL, pendingApproval)
	for _, rcpt := range recipients {
		cfgCopy := smtpCfg
		cfgCopy.To = rcpt
		_ = notify.SendEmail(ctx, cfgCopy, subject, body)
	}
}

func (s *Server) handleApproveUserRegistration(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	target, err := s.repo.GetUserByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if target.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.UpdateUserApprovalStatus(r.Context(), target.ID, "approved"); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	target.ApprovalStatus = "approved"
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "USER_REGISTRATION_APPROVED",
		TargetType:  "user",
		TargetID:    target.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"email":%q}`, target.Email),
	})
	if smtpCfg, _, smtpOK := s.resolveWorkspaceAuthSMTP(r.Context(), target.WorkspaceID); smtpOK {
		_, bound, _ := s.verifiedDomainWorkspace(r)
		brandName := s.effectiveAuthBrandName(r.Context(), r, target.WorkspaceID)
		portalURL := s.resolvePortalOrigin(r.Context(), r, target.WorkspaceID, bound)
		subj, body := formatUserApprovalResultEmail(target.Locale, brandName, target.Name, portalURL, true)
		smtpCfg.To = target.Email
		_ = notify.SendEmail(r.Context(), smtpCfg, subj, body)
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": target, "approved": true})
}

func (s *Server) handleRejectUserRegistration(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	target, err := s.repo.GetUserByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if target.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if target.Role == "super_admin" {
		writeError(w, http.StatusForbidden, "cannot reject super_admin")
		return
	}
	if err := s.repo.UpdateUserApprovalStatus(r.Context(), target.ID, "rejected"); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = s.repo.BumpUserSessionVersion(r.Context(), target.ID)
	target.ApprovalStatus = "rejected"
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "USER_REGISTRATION_REJECTED",
		TargetType:  "user",
		TargetID:    target.ID,
		Severity:    "warning",
		DetailsJSON: fmt.Sprintf(`{"email":%q}`, target.Email),
	})
	if smtpCfg, _, smtpOK := s.resolveWorkspaceAuthSMTP(r.Context(), target.WorkspaceID); smtpOK {
		_, bound, _ := s.verifiedDomainWorkspace(r)
		brandName := s.effectiveAuthBrandName(r.Context(), r, target.WorkspaceID)
		portalURL := s.resolvePortalOrigin(r.Context(), r, target.WorkspaceID, bound)
		subj, body := formatUserApprovalResultEmail(target.Locale, brandName, target.Name, portalURL, false)
		smtpCfg.To = target.Email
		_ = notify.SendEmail(r.Context(), smtpCfg, subj, body)
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": target, "rejected": true})
}

// --- Urgent Updates Email Alerts for the Update Manager ---

func (s *Server) handleGetUpdateAlertConfig(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cfg, err := s.repo.GetUpdateAlertConfig(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, smtpSrc, smtpOK := s.resolveWorkspaceAuthSMTP(r.Context(), claims.WorkspaceID)
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace_id":    cfg.WorkspaceID,
		"enabled":         cfg.Enabled,
		"only_urgent":     cfg.OnlyUrgent,
		"notify_mode":     cfg.NotifyMode,
		"notify_emails":   cfg.NotifyEmails,
		"updated_at":      cfg.UpdatedAt,
		"smtp_configured": smtpOK,
		"smtp_source":     smtpSrc,
	})
}

func (s *Server) handleUpdateUpdateAlertConfig(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Enabled      *bool   `json:"enabled"`
		OnlyUrgent   *bool   `json:"only_urgent"`
		NotifyMode   *string `json:"notify_mode"`
		NotifyEmails *string `json:"notify_emails"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	cfg, err := s.repo.GetUpdateAlertConfig(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	}
	if req.OnlyUrgent != nil {
		cfg.OnlyUrgent = *req.OnlyUrgent
	}
	if req.NotifyMode != nil {
		norm, ok := db.NormalizeUpdateAlertNotifyMode(*req.NotifyMode)
		if !ok {
			writeError(w, http.StatusBadRequest, "notify_mode must be update_managers, admins, custom, or update_managers_and_custom")
			return
		}
		cfg.NotifyMode = norm
	}
	if req.NotifyEmails != nil {
		parsed, pErr := parseEmailList(*req.NotifyEmails)
		if pErr != nil {
			writeError(w, http.StatusBadRequest, pErr.Error())
			return
		}
		cfg.NotifyEmails = strings.Join(parsed, ", ")
	}
	if err := s.repo.UpsertUpdateAlertConfig(r.Context(), cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "UPDATE_ALERT_CONFIG_UPDATED",
		TargetType:  "workspace",
		TargetID:    claims.WorkspaceID,
		DetailsJSON: fmt.Sprintf(`{"enabled":%v,"only_urgent":%v,"notify_mode":%q}`, cfg.Enabled, cfg.OnlyUrgent, cfg.NotifyMode),
	})
	_, smtpSrc, smtpOK := s.resolveWorkspaceAuthSMTP(r.Context(), claims.WorkspaceID)
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace_id":    cfg.WorkspaceID,
		"enabled":         cfg.Enabled,
		"only_urgent":     cfg.OnlyUrgent,
		"notify_mode":     cfg.NotifyMode,
		"notify_emails":   cfg.NotifyEmails,
		"updated_at":      cfg.UpdatedAt,
		"smtp_configured": smtpOK,
		"smtp_source":     smtpSrc,
	})
}

type urgentUpdateCandidate struct {
	Component string
	Version   string
	Urgent    bool
	Notes     string
	URL       string
	PermNeed  string
}

func (s *Server) resolveUpdateAlertRecipients(ctx context.Context, workspaceID string, cfg *db.UpdateAlertConfig, requiredPerms map[string]bool) []string {
	seen := map[string]bool{}
	out := make([]string, 0)
	add := func(em string) {
		clean := strings.ToLower(strings.TrimSpace(em))
		if clean != "" && validProvisionEmail(clean) && !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	if cfg.NotifyMode == "admins" || cfg.NotifyMode == "update_managers" || cfg.NotifyMode == "update_managers_and_custom" {
		if users, err := s.repo.ListUsers(ctx, workspaceID); err == nil {
			for _, u := range users {
				if u.ApprovalStatus != "" && u.ApprovalStatus != "approved" {
					continue
				}
				if cfg.NotifyMode == "admins" {
					if u.Role == "super_admin" || u.Role == "admin" {
						add(u.Email)
					}
					continue
				}
				perms := s.resolveUserPermissions(ctx, &UserClaims{
					UserID:      u.ID,
					WorkspaceID: u.WorkspaceID,
					Role:        u.Role,
					RoleID:      u.RoleID,
				})
				if len(requiredPerms) == 0 {
					if rbac.HasPermission(perms, rbac.PermSystemUpdate) || rbac.HasPermission(perms, rbac.PermOTAManage) || rbac.HasPermission(perms, rbac.PermPluginsManage) {
						add(u.Email)
					}
					continue
				}
				for reqP := range requiredPerms {
					if rbac.HasPermission(perms, reqP) {
						add(u.Email)
						break
					}
				}
			}
		}
	}
	if cfg.NotifyMode == "custom" || cfg.NotifyMode == "update_managers_and_custom" {
		if parsed, err := parseEmailList(cfg.NotifyEmails); err == nil {
			for _, em := range parsed {
				add(em)
			}
		}
	}
	sort.Strings(out)
	return out
}

func (s *Server) maybeDispatchUrgentUpdateAlerts(ctx context.Context, workspaceID string) (int, error) {
	cfg, err := s.repo.GetUpdateAlertConfig(ctx, workspaceID)
	if err != nil || !cfg.Enabled {
		return 0, err
	}
	smtpCfg, _, smtpOK := s.resolveWorkspaceAuthSMTP(ctx, workspaceID)
	if !smtpOK {
		return 0, nil
	}

	notifiedMap := map[string]string{}
	_ = json.Unmarshal([]byte(cfg.LastNotifiedJSON), &notifiedMap)

	candidates := make([]urgentUpdateCandidate, 0)
	cached, _ := s.repo.ListUpstreamReleaseCache(ctx)
	coreCur := version.Normalized()
	otaRels, _ := s.repo.ListOTAReleases(ctx, workspaceID)
	devices, _ := s.repo.ListDevices(ctx, workspaceID)
	latestPlayer, latestWeb := "", ""
	for _, r := range otaRels {
		osN := normalizeOTAOS(r.OSType)
		if osN == "web" || osN == "tizen" || osN == "webos" {
			if latestWeb == "" || compareSemverStrings(r.Version, latestWeb) > 0 {
				latestWeb = r.Version
			}
		} else if latestPlayer == "" || compareSemverStrings(r.Version, latestPlayer) > 0 {
			latestPlayer = r.Version
		}
	}
	for _, d := range devices {
		if strings.TrimSpace(d.AppVersion) == "" {
			continue
		}
		osN := normalizeOTAOS(d.OSType)
		if osN == "web" || osN == "tizen" || osN == "webos" {
			if latestWeb == "" || compareSemverStrings(d.AppVersion, latestWeb) > 0 {
				latestWeb = d.AppVersion
			}
		} else if latestPlayer == "" {
			latestPlayer = d.AppVersion
		}
	}

	for _, c := range cached {
		if c.Component == "core" {
			// Cloud multi-tenant isolation: never alert customer tenants about infrastructure Core updates.
			if s.isCloudDeployment() && !s.isPlatformAdminWorkspace(workspaceID) {
				continue
			}
			if c.LatestVersion != "" && compareSemverStrings(c.LatestVersion, coreCur) > 0 {
				candidates = append(candidates, urgentUpdateCandidate{
					Component: "core",
					Version:   c.LatestVersion,
					Urgent:    c.IsUrgent,
					Notes:     c.ReleaseNotes,
					URL:       c.ReleaseURL,
					PermNeed:  rbac.PermSystemUpdate,
				})
			}
		} else if c.Component == "player" {
			if c.LatestVersion != "" && (latestPlayer == "" || compareSemverStrings(c.LatestVersion, latestPlayer) > 0) {
				candidates = append(candidates, urgentUpdateCandidate{
					Component: "player",
					Version:   c.LatestVersion,
					Urgent:    c.IsUrgent,
					Notes:     c.ReleaseNotes,
					URL:       c.ReleaseURL,
					PermNeed:  rbac.PermOTAManage,
				})
			}
		} else if c.Component == "web-player" {
			if c.LatestVersion != "" && (latestWeb == "" || compareSemverStrings(c.LatestVersion, latestWeb) > 0) {
				candidates = append(candidates, urgentUpdateCandidate{
					Component: "web-player",
					Version:   c.LatestVersion,
					Urgent:    c.IsUrgent,
					Notes:     c.ReleaseNotes,
					URL:       c.ReleaseURL,
					PermNeed:  rbac.PermOTAManage,
				})
			}
		} else if c.Component == "plugin-registry" && len(c.AssetsJSON) > 0 {
			var regPlugins []plugin.RegistryEntry
			if json.Unmarshal(c.AssetsJSON, &regPlugins) == nil {
				installed, _ := s.repo.ListInstalledPlugins(ctx, workspaceID)
				instByID := make(map[string]db.InstalledPlugin, len(installed))
				for _, p := range installed {
					instByID[p.ID] = p
				}
				for _, rp := range regPlugins {
					if cur, ok := instByID[rp.ID]; ok && compareSemverStrings(rp.Version, cur.Version) > 0 {
						urg := detectReleaseUrgency(rp.Name, rp.Changelog, rp.Urgent)
						candidates = append(candidates, urgentUpdateCandidate{
							Component: "plugin:" + rp.ID,
							Version:   rp.Version,
							Urgent:    urg,
							Notes:     rp.Changelog,
							URL:       rp.DownloadURL,
							PermNeed:  rbac.PermPluginsManage,
						})
					}
				}
			}
		}
	}

	// Also check urgent OTA releases directly uploaded to this workspace
	for _, rel := range otaRels {
		if rel.IsUrgent {
			candidates = append(candidates, urgentUpdateCandidate{
				Component: "ota:" + rel.OSType + "/" + rel.Arch,
				Version:   rel.Version,
				Urgent:    true,
				Notes:     rel.ReleaseNotes,
				PermNeed:  rbac.PermOTAManage,
			})
		}
	}

	toNotify := make([]urgentUpdateCandidate, 0)
	reqPerms := map[string]bool{}
	for _, cand := range candidates {
		if cfg.OnlyUrgent && !cand.Urgent {
			continue
		}
		fp := cand.Component + ":" + cand.Version
		if _, already := notifiedMap[fp]; already {
			continue
		}
		toNotify = append(toNotify, cand)
		if cand.PermNeed != "" {
			reqPerms[cand.PermNeed] = true
		}
	}
	if len(toNotify) == 0 {
		return 0, nil
	}

	recipients := s.resolveUpdateAlertRecipients(ctx, workspaceID, cfg, reqPerms)
	if len(recipients) == 0 {
		return 0, nil
	}

	brandName := s.effectiveAuthBrandName(ctx, nil, workspaceID)
	hasUrgent := false
	var lines []string
	for _, item := range toNotify {
		tag := "Aggiornamento"
		if item.Urgent {
			tag = "URGENTE / SICUREZZA"
			hasUrgent = true
		}
		line := fmt.Sprintf("- [%s] %s -> v%s", tag, item.Component, item.Version)
		if item.Notes != "" {
			short := item.Notes
			if len(short) > 220 {
				short = short[:220] + "..."
			}
			line += "\n  Note: " + short
		}
		if item.URL != "" {
			line += "\n  Link: " + item.URL
		}
		lines = append(lines, line)
	}
	subject := fmt.Sprintf("[%s] Nuovi aggiornamenti disponibili", brandName)
	if hasUrgent {
		subject = fmt.Sprintf("[%s] [URGENTE] Aggiornamento critico disponibile", brandName)
	}
	body := fmt.Sprintf("Sono disponibili i seguenti aggiornamenti per la tua infrastruttura %s:\n\n%s\n\nAccedi al pannello Analytics & OTA -> Centro Aggiornamenti per verificare e pianificare o applicare l'aggiornamento.",
		brandName, strings.Join(lines, "\n\n"))

	sent := 0
	for _, rcpt := range recipients {
		cfgCopy := smtpCfg
		cfgCopy.To = rcpt
		if sErr := notify.SendEmail(ctx, cfgCopy, subject, body); sErr == nil {
			sent++
		}
	}
	if sent > 0 {
		nowStr := s.nowSmartUTC().Format(time.RFC3339)
		for _, item := range toNotify {
			notifiedMap[item.Component+":"+item.Version] = nowStr
		}
		rawMap, _ := json.Marshal(notifiedMap)
		cfg.LastNotifiedJSON = string(rawMap)
		_ = s.repo.UpsertUpdateAlertConfig(ctx, cfg)
		_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
			WorkspaceID: workspaceID,
			ActorID:     "system",
			Action:      "URGENT_UPDATE_ALERT_SENT",
			TargetType:  "workspace",
			TargetID:    workspaceID,
			Severity:    "warning",
			DetailsJSON: fmt.Sprintf(`{"recipients":%d,"updates_count":%d,"urgent":%v}`, sent, len(toNotify), hasUrgent),
		})
	}
	return sent, nil
}

func (s *Server) handleTestUpdateAlertConfig(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	cfg, err := s.repo.GetUpdateAlertConfig(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	smtpCfg, _, smtpOK := s.resolveWorkspaceAuthSMTP(r.Context(), claims.WorkspaceID)
	if !smtpOK {
		writeError(w, http.StatusBadRequest, "server SMTP non configurato: abilitalo in Governance -> Notifiche Email (SMTP)")
		return
	}
	recipients := s.resolveUpdateAlertRecipients(r.Context(), claims.WorkspaceID, cfg, nil)
	if len(recipients) == 0 {
		writeError(w, http.StatusBadRequest, "nessun destinatario configurato per gli avvisi aggiornamento")
		return
	}
	brandName := s.effectiveAuthBrandName(r.Context(), r, claims.WorkspaceID)
	subject := fmt.Sprintf("[%s] Test notifica aggiornamenti urgenti", brandName)
	body := fmt.Sprintf("Questa è un'email di prova del sistema di notifica aggiornamenti urgenti di %s.\nQuando verrà rilevato un aggiornamento critico/urgente, riceverai automaticamente un avviso a questo indirizzo.", brandName)
	sent := 0
	var lastErr error
	for _, rcpt := range recipients {
		cfgCopy := smtpCfg
		cfgCopy.To = rcpt
		if err := notify.SendEmail(r.Context(), cfgCopy, subject, body); err != nil {
			lastErr = err
		} else {
			sent++
		}
	}
	if sent == 0 && lastErr != nil {
		writeError(w, http.StatusBadGateway, "invio email test fallito: "+lastErr.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sent":       true,
		"recipients": recipients,
		"sent_count": sent,
	})
}

// validateAllowedGroupsForScope ensures a group-scoped role cannot modify workspace-wide update policies or unauthorized groups.
func (s *Server) validateAllowedGroupsForUpdateScope(ctx context.Context, r *http.Request, claims *UserClaims, scopeType, scopeID string) error {
	allowed := s.resolveUserAllowedGroups(ctx, r, claims)
	if len(allowed) == 0 {
		return nil
	}
	switch scopeType {
	case "workspace":
		return errors.New("group-scoped role cannot modify workspace-wide update policies")
	case "group":
		if !canAccessDeviceGroup(allowed, scopeID) {
			return errors.New("target group outside role allowed_group_ids scope")
		}
	case "device":
		dev, err := s.repo.GetDevice(ctx, scopeID)
		if err != nil || dev == nil || dev.WorkspaceID != claims.WorkspaceID {
			return errors.New("device not found")
		}
		if !canAccessDeviceGroup(allowed, dev.GroupID) {
			return errors.New("device outside role allowed_group_ids scope")
		}
	}
	return nil
}
