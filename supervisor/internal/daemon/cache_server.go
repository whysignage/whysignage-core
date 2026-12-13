package daemon

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/ntp"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/supervisor/internal/ota"
)

// TamperRecord captures a local Pre-Playback SHA-256 verification failure.
type TamperRecord struct {
	ExpectedSHA256 string `json:"expected_sha256"`
	ActualSHA256   string `json:"actual_sha256"`
	QuarantinedAt  string `json:"quarantined_at"`
	DetectedAtUTC  string `json:"detected_at_utc"`
}

type blobStatEntry struct {
	size    int64
	modNano int64
	inode   uint64
	sha256  string
}

// CacheServer exposes the local desktop Supervisor HTTP API for the Flutter player.
type CacheServer struct {
	cas       *storage.LocalCAS
	ota       *ota.ABUpdater
	ntpClient *ntp.Client
	ntpServer string
	dataDir   string
	startedAt time.Time
	logger    *slog.Logger

	mu                   sync.RWMutex
	lastNTP              *ntp.Sample
	tamperLog            []TamperRecord
	httpClient           *http.Client
	cacheOrigin          string
	rebootHook           func(mode string) error
	otaHealthCheck       func(ctx context.Context, binPath string) error
	slewHook             func(ctx context.Context, offsetMs int64, server string) error
	slewAttempts         int
	lastSlewAt           time.Time
	lastSlewMethod       string
	lastSlewError        string
	virtualSlewMs        float64
	watchdog             *Watchdog
	lastPlayerHeartbeat  time.Time
	lastPlayerDeviceID   string
	lastPlayerTemplateID string
	diagLogs             []LogEntry
	shellSessions        map[string]*shellSessionState
	ptySessions          map[string]*ptySession
	statHashCache        map[string]blobStatEntry
	helperToken          string
}

// NewCacheServer initializes the Supervisor local cache & telemetry HTTP server.
func NewCacheServer(dataDir, ntpServer string, logger *slog.Logger) (*CacheServer, error) {
	cas, err := storage.NewLocalCAS(dataDir)
	if err != nil {
		return nil, err
	}
	abUpdater, err := ota.NewABUpdater(dataDir, 30*time.Second)
	if err != nil {
		return nil, err
	}
	// Best-effort pre-seed Supervisor OTA trust store from verified zero-touch appliance provisioning.
	if prov, pErr := DiscoverApplianceProvisioning(); pErr == nil && prov != nil && strings.TrimSpace(prov.Envelope.ServerPublicKeyB64) != "" {
		if pubBytes, decErr := wscrypto.DecodeBase64(prov.Envelope.ServerPublicKeyB64); decErr == nil && len(pubBytes) == ed25519.PublicKeySize {
			_ = abUpdater.PinServerIdentity(pqc.PublicBundle{
				KeyID:          strings.TrimSpace(prov.Payload.ServerKeyID),
				Ed25519PubB64u: pqc.EncodeBase64URL(pubBytes),
				MLDSA65PubB64u: strings.TrimSpace(prov.Payload.ServerPubMLDSA65B64u),
			})
		}
	}
	if ntpServer == "" {
		ntpServer = "pool.ntp.org:123"
	}
	if logger == nil {
		logger = slog.Default()
	}
	publicClient := netguard.NewHTTPClient(60*time.Second, false)
	publicClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	cacheOrigin := strings.TrimSpace(os.Getenv("WHYSIGNAGE_HELPER_CACHE_ORIGIN"))
	if cacheOrigin != "" {
		u, err := url.Parse(cacheOrigin)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
			(u.Path != "" && u.Path != "/") || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, errors.New("WHYSIGNAGE_HELPER_CACHE_ORIGIN must be an HTTP(S) origin")
		}
		cacheOrigin = u.Scheme + "://" + u.Host
	}
	return &CacheServer{
		cas:           cas,
		ota:           abUpdater,
		ntpClient:     ntp.NewClient(),
		ntpServer:     ntpServer,
		dataDir:       dataDir,
		startedAt:     time.Now().UTC(),
		logger:        logger,
		httpClient:    publicClient,
		cacheOrigin:   cacheOrigin,
		statHashCache: make(map[string]blobStatEntry),
	}, nil
}

// OTA exposes the internal A/B updater instance.
func (cs *CacheServer) OTA() *ota.ABUpdater {
	return cs.ota
}

// SetOTAHealthCheck configures the post-swap A/B health check executed after staging an OTA binary.
func (cs *CacheServer) SetOTAHealthCheck(fn func(ctx context.Context, binPath string) error) {
	cs.mu.Lock()
	cs.otaHealthCheck = fn
	cs.mu.Unlock()
}

// SetNTPSlewHook configures a custom clock slew handler when NTP drift exceeds the 50ms threshold.
func (cs *CacheServer) SetNTPSlewHook(fn func(ctx context.Context, offsetMs int64, server string) error) {
	cs.mu.Lock()
	cs.slewHook = fn
	cs.mu.Unlock()
}

// SetWatchdog attaches the supervised player Watchdog for UI freeze heartbeats and player restarts.
func (cs *CacheServer) SetWatchdog(wd *Watchdog) {
	if wd != nil {
		wd.SetLogSink(cs.RecordLog)
	}
	cs.mu.Lock()
	cs.watchdog = wd
	cs.mu.Unlock()
}

func (cs *CacheServer) defaultNTPSlew(ctx context.Context, offsetMs int64, _ string) (string, error) {
	if _, err := exec.LookPath("chronyc"); err == nil {
		slewCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		cmd := exec.CommandContext(slewCtx, "chronyc", "-a", "burst", "2/4")
		if runErr := cmd.Run(); runErr == nil {
			return "chronyc_burst", nil
		}
	}
	cs.mu.Lock()
	// Converge virtual clock slew smoothly by up to ±25ms per tick toward offsetMs without sudden jumps.
	delta := float64(offsetMs) - cs.virtualSlewMs
	if delta > 25.0 {
		delta = 25.0
	} else if delta < -25.0 {
		delta = -25.0
	}
	cs.virtualSlewMs += delta
	cs.mu.Unlock()
	return "virtual_slew", nil
}

// RefreshNTP queries the configured SNTP server and caches the latest clock offset sample.
func (cs *CacheServer) RefreshNTP(ctx context.Context) (ntp.Sample, error) {
	cs.mu.RLock()
	ntpSrv := cs.ntpServer
	hook := cs.slewHook
	cs.mu.RUnlock()

	sample, err := cs.ntpClient.Query(ctx, ntpSrv)
	if err != nil {
		return ntp.Sample{}, err
	}
	cs.mu.Lock()
	cs.lastNTP = &sample
	cs.mu.Unlock()
	if sample.DriftWarning {
		cs.logger.Warn("ntp drift exceeded 50ms threshold", "offset_ms", sample.OffsetMs, "server", ntpSrv)
		var method string
		var slewErr error
		if hook != nil {
			method = "custom_hook"
			slewErr = hook(ctx, sample.OffsetMs, ntpSrv)
		} else {
			method, slewErr = cs.defaultNTPSlew(ctx, sample.OffsetMs, ntpSrv)
		}
		cs.mu.Lock()
		cs.slewAttempts++
		cs.lastSlewAt = time.Now().UTC()
		cs.lastSlewMethod = method
		if slewErr != nil {
			cs.lastSlewError = slewErr.Error()
		} else {
			cs.lastSlewError = ""
		}
		attempts := cs.slewAttempts
		cs.mu.Unlock()
		cs.logger.Warn("ntp gradual slew triggered", "method", method, "attempts", attempts, "offset_ms", sample.OffsetMs, "err", slewErr)
	}
	return sample, nil
}

// SetHelperToken configures the local Bearer token required on mutating/shell endpoints.
func (cs *CacheServer) SetHelperToken(tok string) {
	cs.mu.Lock()
	cs.helperToken = strings.TrimSpace(tok)
	cs.mu.Unlock()
}

// InitOrLoadHelperToken loads WHYSIGNAGE_HELPER_TOKEN or persists a random token in <dataDir>/helper.token (0600).
func (cs *CacheServer) InitOrLoadHelperToken() (string, error) {
	if envTok := strings.TrimSpace(os.Getenv("WHYSIGNAGE_HELPER_TOKEN")); envTok != "" {
		if len(envTok) < 24 {
			return "", errors.New("helper token is too short")
		}
		cs.SetHelperToken(envTok)
		return envTok, nil
	}
	if cs.dataDir == "" {
		return "", errors.New("helper data directory is required")
	}
	tokPath := filepath.Join(cs.dataDir, "helper.token")
	info, statErr := os.Lstat(tokPath)
	if statErr == nil {
		if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
			return "", errors.New("helper token file must be a private regular file")
		}
		raw, err := os.ReadFile(tokPath)
		if err != nil {
			return "", err
		}
		tok := strings.TrimSpace(string(raw))
		if len(tok) < 24 {
			return "", errors.New("helper token is missing or too short")
		}
		cs.SetHelperToken(tok)
		return tok, nil
	}
	if !errors.Is(statErr, os.ErrNotExist) {
		return "", statErr
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(buf)
	f, err := os.OpenFile(tokPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	_, writeErr := f.WriteString(tok + "\n")
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return "", err
	}
	cs.SetHelperToken(tok)
	return tok, nil
}

func (cs *CacheServer) requireLocalAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cs.mu.RLock()
		tok := cs.helperToken
		cs.mu.RUnlock()
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if tok == "" || !ok || subtle.ConstantTimeCompare([]byte(got), []byte(tok)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "helper unauthorized"})
			return
		}
		next(w, r)
	}
}

// Handler returns the local HTTP API served on 127.0.0.1:47890.
func (cs *CacheServer) Handler() http.Handler {
	mux := http.NewServeMux()
	auth := cs.requireLocalAuth
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "whysignage-helper"})
	})
	mux.HandleFunc("GET /api/sync/status", cs.handleSyncStatus)
	mux.HandleFunc("GET /api/telemetry", cs.handleTelemetry)
	mux.HandleFunc("GET /local/v1/telemetry", cs.handleTelemetry)
	mux.HandleFunc("PUT /local/v1/ntp-server", auth(cs.handleSetNTPServer))
	mux.HandleFunc("PUT /api/ntp-server", auth(cs.handleSetNTPServer))
	mux.HandleFunc("POST /api/cache/ensure", auth(cs.handleCacheEnsure))
	mux.HandleFunc("GET /api/cache/blobs/{sha256}", auth(cs.handleServeBlob))
	mux.HandleFunc("GET /api/tamper-events", cs.handleTamperEvents)
	mux.HandleFunc("GET /api/ota/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, cs.ota.Status())
	})
	mux.HandleFunc("GET /local/v1/ota/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, cs.ota.Status())
	})
	mux.HandleFunc("POST /api/ota/apply", auth(cs.handleOTAApply))
	mux.HandleFunc("POST /local/v1/ota/apply", auth(cs.handleOTAApply))
	mux.HandleFunc("GET /api/power/status", cs.handlePowerStatus)
	mux.HandleFunc("POST /api/power/state", auth(cs.handlePowerSet))
	mux.HandleFunc("PUT /api/power/schedule", auth(cs.handlePowerSchedule))
	mux.HandleFunc("PUT /api/cache/policy", auth(cs.handleCachePolicy))
	mux.HandleFunc("POST /local/v1/watchdog/heartbeat", cs.handleWatchdogHeartbeat)
	mux.HandleFunc("POST /api/watchdog/heartbeat", cs.handleWatchdogHeartbeat)
	mux.HandleFunc("GET /local/v1/watchdog/status", cs.handleWatchdogStatus)
	mux.HandleFunc("GET /api/watchdog/status", cs.handleWatchdogStatus)
	mux.HandleFunc("POST /api/system/reboot", auth(cs.handleSystemReboot))
	mux.HandleFunc("POST /local/v1/system/reboot", auth(cs.handleSystemReboot))
	mux.HandleFunc("POST /local/v1/shell/exec", auth(cs.handleShellExec))
	mux.HandleFunc("POST /local/v1/shell/interrupt", auth(cs.handleShellInterrupt))
	mux.HandleFunc("POST /local/v1/shell/pty/open", auth(cs.handlePTYOpen))
	mux.HandleFunc("POST /local/v1/shell/pty/input", auth(cs.handlePTYInput))
	mux.HandleFunc("POST /local/v1/shell/pty/resize", auth(cs.handlePTYResize))
	mux.HandleFunc("GET /local/v1/shell/pty/poll", auth(cs.handlePTYPoll))
	mux.HandleFunc("POST /local/v1/shell/pty/close", auth(cs.handlePTYClose))
	mux.HandleFunc("GET /local/v1/logs", auth(cs.handleLogs))
	mux.HandleFunc("GET /local/v1/support-bundle.zip", auth(cs.handleSupportBundle))
	mux.HandleFunc("GET /local/v1/provisioning", cs.handleGetProvisioning)
	return mux
}

func (cs *CacheServer) handleWatchdogHeartbeat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DeviceID   string `json:"device_id"`
		TemplateID string `json:"template_id"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	}
	now := time.Now().UTC()
	cs.mu.Lock()
	cs.lastPlayerHeartbeat = now
	if req.DeviceID != "" {
		cs.lastPlayerDeviceID = req.DeviceID
	}
	if req.TemplateID != "" {
		cs.lastPlayerTemplateID = req.TemplateID
	}
	wd := cs.watchdog
	cs.mu.Unlock()

	if wd != nil {
		wd.RecordHeartbeat(now, req.DeviceID, req.TemplateID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "ok",
		"recorded_at_utc": now.Format(time.RFC3339),
	})
}

func (cs *CacheServer) handleWatchdogStatus(w http.ResponseWriter, r *http.Request) {
	cs.mu.RLock()
	wd := cs.watchdog
	lastHB := cs.lastPlayerHeartbeat
	devID := cs.lastPlayerDeviceID
	tplID := cs.lastPlayerTemplateID
	cs.mu.RUnlock()

	if wd != nil {
		writeJSON(w, http.StatusOK, wd.Status())
		return
	}
	var hbStr string
	if !lastHB.IsZero() {
		hbStr = lastHB.Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, WatchdogStatus{
		Enabled:          false,
		Healthy:          true,
		LastHeartbeatUTC: hbStr,
		DeviceID:         devID,
		TemplateID:       tplID,
	})
}

// SetRebootHook installs a custom reboot handler for testing without restarting the host OS.
func (cs *CacheServer) SetRebootHook(fn func(mode string) error) {
	cs.mu.Lock()
	cs.rebootHook = fn
	cs.mu.Unlock()
}

func (cs *CacheServer) handleSystemReboot(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode string `json:"mode"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "os"
	}
	if mode != "os" && mode != "player" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "mode must be 'os' or 'player'"})
		return
	}

	cs.mu.RLock()
	hook := cs.rebootHook
	cs.mu.RUnlock()

	if hook != nil {
		if err := hook(mode); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		cs.logger.Info("system reboot hook invoked", "mode", mode)
		writeJSON(w, http.StatusAccepted, map[string]any{
			"status":   "reboot_scheduled",
			"mode":     mode,
			"executed": true,
			"message":  fmt.Sprintf("Riavvio %s eseguito tramite supervisor hook", mode),
		})
		return
	}

	if mode == "player" {
		cs.mu.RLock()
		wd := cs.watchdog
		cs.mu.RUnlock()
		if wd != nil && wd.RequestRestart() {
			cs.logger.Info("supervised player restart triggered via watchdog")
			writeJSON(w, http.StatusAccepted, map[string]any{
				"status":   "reboot_scheduled",
				"mode":     mode,
				"executed": true,
				"message":  "Riavvio player inviato al watchdog del supervisor",
			})
			return
		}
	}

	if mode == "os" && os.Getenv("WHYSIGNAGE_ALLOW_OS_REBOOT") == "1" {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "windows":
			cmd = exec.Command("shutdown", "/r", "/t", "2")
		default:
			cmd = exec.Command("shutdown", "-r", "now")
		}
		if err := cmd.Start(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		cs.logger.Info("system OS reboot triggered", "os", runtime.GOOS)
		writeJSON(w, http.StatusAccepted, map[string]any{
			"status":   "reboot_scheduled",
			"mode":     mode,
			"executed": true,
			"message":  "Comando riavvio OS inviato",
		})
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":   "reboot_scheduled",
		"mode":     mode,
		"executed": false,
		"message":  "Riavvio registrato (WHYSIGNAGE_ALLOW_OS_REBOOT=1 richiesto per reboot OS hardware)",
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (cs *CacheServer) handleSyncStatus(w http.ResponseWriter, r *http.Request) {
	cs.mu.RLock()
	sample := cs.lastNTP
	ntpSrv := cs.ntpServer
	slewAttempts := cs.slewAttempts
	lastSlewAt := cs.lastSlewAt
	lastSlewMethod := cs.lastSlewMethod
	lastSlewError := cs.lastSlewError
	virtualSlewMs := cs.virtualSlewMs
	cs.mu.RUnlock()

	var offsetMs int64
	var driftWarn bool
	var measuredAt string
	if sample != nil {
		offsetMs = sample.OffsetMs
		driftWarn = sample.DriftWarning
		measuredAt = sample.MeasuredAt.Format(time.RFC3339)
	}
	var lastSlewStr string
	if !lastSlewAt.IsZero() {
		lastSlewStr = lastSlewAt.Format(time.RFC3339)
	}
	effectiveOffsetMs := offsetMs
	if lastSlewMethod == "virtual_slew" {
		effectiveOffsetMs = int64(math.Round(virtualSlewMs))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"utc_now_ms":       time.Now().UTC().UnixMilli() + effectiveOffsetMs,
		"ntp_server":       ntpSrv,
		"ntp_offset_ms":    offsetMs,
		"drift_warning":    driftWarn,
		"measured_at":      measuredAt,
		"slew_active":      driftWarn,
		"slew_attempts":    slewAttempts,
		"last_slew_at":     lastSlewStr,
		"last_slew_method": lastSlewMethod,
		"last_slew_error":  lastSlewError,
		"virtual_slew_ms":  virtualSlewMs,
	})
}

func (cs *CacheServer) handleTelemetry(w http.ResponseWriter, r *http.Request) {
	diskFreeMB := freeDiskMB(cs.dataDir)
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)

	cs.mu.RLock()
	sample := cs.lastNTP
	tamperCount := len(cs.tamperLog)
	ntpServer := cs.ntpServer
	slewAttempts := cs.slewAttempts
	lastSlewAt := cs.lastSlewAt
	lastSlewMethod := cs.lastSlewMethod
	virtualSlewMs := cs.virtualSlewMs
	wd := cs.watchdog
	lastHB := cs.lastPlayerHeartbeat
	cs.mu.RUnlock()

	wdHealthy := true
	var wdRestarts, wdFreezeKills int
	var lastHBStr string
	if !lastHB.IsZero() {
		lastHBStr = lastHB.Format(time.RFC3339)
	}
	if wd != nil {
		st := wd.Status()
		wdHealthy = st.Healthy
		wdRestarts = st.Restarts
		wdFreezeKills = st.FreezeKills
		if st.LastHeartbeatUTC != "" {
			lastHBStr = st.LastHeartbeatUTC
		}
	}

	var offsetMs int64
	var driftWarn bool
	if sample != nil {
		offsetMs = sample.OffsetMs
		driftWarn = sample.DriftWarning
	}
	var lastSlewStr string
	if !lastSlewAt.IsZero() {
		lastSlewStr = lastSlewAt.Format(time.RFC3339)
	}
	memFreeMB := readMemoryFreeMB(memStats)
	socTempC := readSoCTempC()

	writeJSON(w, http.StatusOK, map[string]any{
		"os":                        runtime.GOOS,
		"arch":                      runtime.GOARCH,
		"cpus":                      runtime.NumCPU(),
		"heap_alloc_mb":             memStats.HeapAlloc / (1024 * 1024),
		"memory_free_mb":            memFreeMB,
		"disk_free_mb":              diskFreeMB,
		"soc_temp_c":                socTempC,
		"uptime_sec":                int64(time.Since(cs.startedAt).Seconds()),
		"ntp_server":                ntpServer,
		"ntp_offset_ms":             offsetMs,
		"drift_warning":             driftWarn,
		"slew_active":               driftWarn,
		"slew_attempts":             slewAttempts,
		"last_slew_at":              lastSlewStr,
		"last_slew_method":          lastSlewMethod,
		"virtual_slew_ms":           virtualSlewMs,
		"tamper_events":             tamperCount,
		"watchdog_healthy":          wdHealthy,
		"watchdog_restarts":         wdRestarts,
		"watchdog_freeze_kills":     wdFreezeKills,
		"last_player_heartbeat_utc": lastHBStr,
	})
}

func (cs *CacheServer) handleSetNTPServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NTPServer string `json:"ntp_server"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.NTPServer) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ntp_server required"})
		return
	}
	srv := strings.TrimSpace(req.NTPServer)
	if !strings.Contains(srv, ":") {
		srv += ":123"
	}
	cs.mu.Lock()
	cs.ntpServer = srv
	cs.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"ntp_server": srv})
}

func readSoCTempC() float64 {
	raw, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp")
	if err != nil {
		return 0
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
	if err != nil {
		return 0
	}
	if v > 200 {
		v = v / 1000.0
	}
	return v
}

func readMemoryFreeMB(ms runtime.MemStats) int64 {
	raw, err := os.ReadFile("/proc/meminfo")
	if err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "MemAvailable:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					if kb, pErr := strconv.ParseInt(fields[1], 10, 64); pErr == nil {
						return kb / 1024
					}
				}
			}
		}
	}
	if ms.Sys > ms.Alloc {
		return int64((ms.Sys - ms.Alloc) / (1024 * 1024))
	}
	return 0
}

func (cs *CacheServer) handleCacheEnsure(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL            string            `json:"url"`
		ExpectedSHA256 string            `json:"expected_sha256"`
		Headers        map[string]string `json:"headers,omitempty"`
		Emergency      bool              `json:"emergency,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil || req.URL == "" || req.ExpectedSHA256 == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "url and expected_sha256 required"})
		return
	}
	expected := strings.ToLower(strings.TrimSpace(req.ExpectedSHA256))

	digest, decodeErr := hex.DecodeString(expected)
	if decodeErr != nil || len(digest) != 32 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid SHA-256 digest"})
		return
	}

	if ok, err := cs.cas.Verify(r.Context(), expected); err == nil && ok {
		meta, _ := cs.cas.Stat(r.Context(), expected)
		writeJSON(w, http.StatusOK, map[string]any{"status": "cached", "sha256": meta.SHA256, "size_bytes": meta.SizeBytes})
		return
	}

	pol := cs.getDownloadPolicy()
	now := time.Now()
	if !pol.CanDownload(now, req.Emergency) {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":                "OUTSIDE_DOWNLOAD_WINDOW",
			"window_start_hhmm":    pol.WindowStartHHMM,
			"window_end_hhmm":      pol.WindowEndHHMM,
			"bypass_for_emergency": pol.BypassForEmergency,
		})
		return
	}

	httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, req.URL, nil)
	if err != nil || httpReq.URL.Hostname() == "" || httpReq.URL.User != nil || httpReq.URL.Fragment != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid download URL"})
		return
	}
	client := cs.httpClient
	origin := httpReq.URL.Scheme + "://" + httpReq.URL.Host
	if cs.cacheOrigin != "" && strings.EqualFold(origin, cs.cacheOrigin) {
		// Local upstream is operator-pinned explicitly. Never allow redirects or environment proxy.
		client = &http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		defer client.CloseIdleConnections()
		for k, v := range req.Headers {
			switch http.CanonicalHeaderKey(k) {
			case "Authorization", "X-Device-Id", "X-Device-Timestamp", "X-Device-Signature":
				httpReq.Header.Set(k, v)
			}
		}
	} else if httpReq.URL.Scheme != "https" || len(req.Headers) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unconfigured download origin or credentials"})
		return
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		cs.RecordLog("error", "cache", fmt.Sprintf("download error for %s: %v", expected, err))
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		cs.RecordLog("error", "cache", fmt.Sprintf("download HTTP %d for %s", resp.StatusCode, expected))
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("upstream returned %d", resp.StatusCode)})
		return
	}

	rate := pol.EffectiveRate(now, req.Emergency)
	bodyReader := storage.NewThrottledReader(r.Context(), http.MaxBytesReader(nil, resp.Body, 2<<30), rate)
	meta, err := cs.cas.Put(r.Context(), bodyReader)
	if err != nil {
		cs.RecordLog("error", "cache", fmt.Sprintf("cas put error for %s: %v", expected, err))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if meta.SHA256 != expected {
		qPath, _ := cs.cas.Quarantine(r.Context(), meta.SHA256, "download_hash_mismatch")
		cs.RecordLog("error", "tamper", fmt.Sprintf("download hash mismatch expected=%s actual=%s", expected, meta.SHA256))
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":           "TAMPER_DETECTED",
			"expected_sha256": expected,
			"actual_sha256":   meta.SHA256,
			"quarantined_at":  qPath,
		})
		return
	}

	cs.RecordLog("info", "cache", fmt.Sprintf("verified download %s (%d bytes)", meta.SHA256, meta.SizeBytes))
	writeJSON(w, http.StatusCreated, map[string]any{"status": "downloaded", "sha256": meta.SHA256, "size_bytes": meta.SizeBytes})
}

// handleServeBlob enforces the Pre-Playback Integrity Gate before serving any cached asset.
func (cs *CacheServer) handleServeBlob(w http.ResponseWriter, r *http.Request) {
	expected := strings.ToLower(strings.TrimSpace(r.PathValue("sha256")))
	meta, err := cs.cas.Stat(r.Context(), expected)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "blob not cached"})
		return
	}

	fi, statErr := os.Stat(meta.Path)
	strictVerify := strings.EqualFold(strings.TrimSpace(os.Getenv("WHYSIGNAGE_STRICT_VERIFY")), "true")
	actual := ""
	inode := fileInode(fi)
	if !strictVerify && statErr == nil && cs.statHashCache != nil {
		cs.mu.RLock()
		cached, ok := cs.statHashCache[expected]
		cs.mu.RUnlock()
		if ok && cached.size == fi.Size() && cached.modNano == fi.ModTime().UnixNano() && cached.inode == inode && cached.sha256 == expected {
			actual = cached.sha256
		}
	}
	if actual == "" {
		actual, _, err = wscrypto.SHA256File(meta.Path)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if actual == expected && statErr == nil {
			cs.mu.Lock()
			if cs.statHashCache == nil {
				cs.statHashCache = make(map[string]blobStatEntry)
			}
			cs.statHashCache[expected] = blobStatEntry{size: fi.Size(), modNano: fi.ModTime().UnixNano(), inode: inode, sha256: expected}
			cs.mu.Unlock()
		}
	}
	if actual != expected {
		cs.mu.Lock()
		delete(cs.statHashCache, expected)
		cs.mu.Unlock()
		qPath, _ := cs.cas.Quarantine(r.Context(), expected, "pre_playback_tamper")
		rec := TamperRecord{
			ExpectedSHA256: expected,
			ActualSHA256:   actual,
			QuarantinedAt:  qPath,
			DetectedAtUTC:  time.Now().UTC().Format(time.RFC3339),
		}
		cs.mu.Lock()
		cs.tamperLog = append(cs.tamperLog, rec)
		cs.mu.Unlock()
		cs.logger.Error("TAMPER_DETECTED on local cached blob", "expected", expected, "actual", actual, "quarantine", qPath)
		cs.RecordLog("error", "tamper", fmt.Sprintf("pre-playback tamper expected=%s actual=%s quarantine=%s", expected, actual, qPath))
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":            "TAMPER_DETECTED",
			"expected_sha256":  expected,
			"actual_sha256":    actual,
			"quarantined_path": qPath,
		})
		return
	}

	f, err := os.Open(meta.Path)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("X-Content-SHA256", expected)
	w.Header().Set("ETag", `"`+expected+`"`)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, expected, stat.ModTime(), f)
}

func (cs *CacheServer) handleTamperEvents(w http.ResponseWriter, r *http.Request) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	out := make([]TamperRecord, len(cs.tamperLog))
	copy(out, cs.tamperLog)
	writeJSON(w, http.StatusOK, out)
}

func (cs *CacheServer) handleOTAApply(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Envelope                   protocol.SignedOTAEnvelope `json:"envelope"`
		PinnedServerPubB64         string                     `json:"pinned_server_pub_b64"`
		PinnedServerPubMLDSA65B64u string                     `json:"pinned_server_pub_mldsa65_b64u,omitempty"`
		PinnedServerKeyID          string                     `json:"pinned_server_key_id,omitempty"`
		MinCryptoProfile           string                     `json:"min_crypto_profile,omitempty"`
		BinaryB64                  string                     `json:"binary_b64,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 128<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid ota apply json"})
		return
	}
	var edPubB64u string
	if strings.TrimSpace(req.PinnedServerPubB64) != "" {
		pubBytes, err := wscrypto.DecodeBase64(req.PinnedServerPubB64)
		if err != nil || len(pubBytes) != ed25519.PublicKeySize {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid pinned_server_pub_b64"})
			return
		}
		edPubB64u = pqc.EncodeBase64URL(pubBytes)
	} else if cs.ota.Status().PinnedServerEd25519B64 == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid pinned_server_pub_b64"})
		return
	}
	var binBytes []byte
	var err error
	if strings.TrimSpace(req.BinaryB64) != "" {
		binBytes, err = base64.StdEncoding.DecodeString(strings.TrimSpace(req.BinaryB64))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid binary_b64"})
			return
		}
	} else {
		// Fallback to cached CAS blob matching manifest binary_sha256 if already downloaded.
		var rawMan []byte
		if req.Envelope.EnvelopeV2 != nil && req.Envelope.EnvelopeV2.PayloadB64u != "" {
			rawMan, _ = pqc.DecodeStrictBase64URL(req.Envelope.EnvelopeV2.PayloadB64u)
		} else if req.Envelope.ManifestBytesB64 != "" {
			rawMan, _ = wscrypto.DecodeBase64(req.Envelope.ManifestBytesB64)
		}
		if len(rawMan) > 0 {
			var man protocol.OTAReleaseManifest
			if json.Unmarshal(rawMan, &man) == nil && man.BinarySHA256 != "" {
				if meta, stErr := cs.cas.Stat(r.Context(), man.BinarySHA256); stErr == nil {
					binBytes, _ = os.ReadFile(meta.Path)
				}
			}
		}
	}
	if len(binBytes) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ota binary bytes missing"})
		return
	}

	cs.mu.RLock()
	hc := cs.otaHealthCheck
	cs.mu.RUnlock()

	bundle := pqc.PublicBundle{
		KeyID:          strings.TrimSpace(req.PinnedServerKeyID),
		Ed25519PubB64u: edPubB64u,
		MLDSA65PubB64u: strings.TrimSpace(req.PinnedServerPubMLDSA65B64u),
	}
	res, err := cs.ota.ApplyUpdateHybrid(r.Context(), req.Envelope, bundle, strings.TrimSpace(req.MinCryptoProfile), binBytes, hc)
	if err != nil {
		cs.RecordLog("error", "ota", fmt.Sprintf("OTA apply failed: %v", err))
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	cs.RecordLog("info", "ota", fmt.Sprintf("OTA update applied version=%s active_slot=%s", res.ActiveVersion, res.ActiveSlot))
	if !res.RolledBack {
		if activeBin, bErr := cs.ota.CurrentBinary(); bErr == nil && activeBin != "" {
			cs.mu.RLock()
			wd := cs.watchdog
			cs.mu.RUnlock()
			if wd != nil {
				wd.UpdateBinPath(activeBin)
				wd.RequestRestart()
			}
		}
	}
	writeJSON(w, http.StatusOK, res)
}
