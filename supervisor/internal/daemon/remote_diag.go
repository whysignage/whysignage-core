package daemon

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxDiagLogs        = 1000
	maxShellOutputSize = 64 * 1024
)

// LogEntry holds a structured local supervisor or player log line for live log streaming.
type LogEntry struct {
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`
	Source    string `json:"source"`
	Message   string `json:"message"`
}

type shellSessionState struct {
	mu     sync.Mutex
	cwd    string
	cancel context.CancelFunc
}

func (cs *CacheServer) getShellSession(sessionID string) *shellSessionState {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		sid = "default"
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.shellSessions == nil {
		cs.shellSessions = make(map[string]*shellSessionState)
	}
	st, ok := cs.shellSessions[sid]
	if !ok {
		home, _ := os.UserHomeDir()
		if home == "" {
			home = "/"
		}
		st = &shellSessionState{cwd: home}
		cs.shellSessions[sid] = st
	}
	return st
}

// RecordLog appends an entry into the thread-safe supervisor ring buffer (capped at maxDiagLogs).
func (cs *CacheServer) RecordLog(level, source, msg string) {
	entry := LogEntry{
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Level:     strings.ToLower(strings.TrimSpace(level)),
		Source:    strings.TrimSpace(source),
		Message:   msg,
	}
	if entry.Level == "" {
		entry.Level = "info"
	}
	if entry.Source == "" {
		entry.Source = "supervisor"
	}
	cs.mu.Lock()
	cs.diagLogs = append(cs.diagLogs, entry)
	if len(cs.diagLogs) > maxDiagLogs {
		cs.diagLogs = cs.diagLogs[len(cs.diagLogs)-maxDiagLogs:]
	}
	cs.mu.Unlock()
}

// ListLogs returns up to tail recent diagnostic log entries.
func (cs *CacheServer) ListLogs(tail int) []LogEntry {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	if tail <= 0 || tail >= len(cs.diagLogs) {
		out := make([]LogEntry, len(cs.diagLogs))
		copy(out, cs.diagLogs)
		return out
	}
	start := len(cs.diagLogs) - tail
	out := make([]LogEntry, tail)
	copy(out, cs.diagLogs[start:])
	return out
}

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	rem := l.limit - l.buf.Len()
	if rem <= 0 {
		l.truncated = true
		return len(p), nil
	}
	if len(p) > rem {
		l.buf.Write(p[:rem])
		l.truncated = true
		return len(p), nil
	}
	return l.buf.Write(p)
}

func remoteShellEnabled() bool {
	return os.Getenv("WHYSIGNAGE_ENABLE_REMOTE_SHELL") == "1" &&
		os.Getenv("WHYSIGNAGE_DISABLE_REMOTE_SHELL") != "1"
}

func (cs *CacheServer) handleShellExec(w http.ResponseWriter, r *http.Request) {
	if !remoteShellEnabled() {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "remote shell disabled by local appliance policy"})
		return
	}
	var req struct {
		Command    string `json:"command"`
		SessionID  string `json:"session_id"`
		TimeoutSec int    `json:"timeout_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Command) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "command is required"})
		return
	}
	timeout := req.TimeoutSec
	if timeout <= 0 {
		timeout = 10
	}
	if timeout > 30 {
		timeout = 30
	}

	sess := cs.getShellSession(req.SessionID)
	sess.mu.Lock()
	cwd := sess.cwd
	sess.mu.Unlock()

	execCtx, cancel := context.WithTimeout(r.Context(), time.Duration(timeout)*time.Second)
	sess.mu.Lock()
	sess.cancel = cancel
	sess.mu.Unlock()
	defer func() {
		cancel()
		sess.mu.Lock()
		sess.cancel = nil
		sess.mu.Unlock()
	}()

	const cwdMarker = "__WS_CWD__="
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		wrapped := req.Command + " & echo " + cwdMarker + "%CD%"
		cmd = exec.CommandContext(execCtx, "cmd", "/C", wrapped)
	} else {
		wrapped := req.Command + "; __ws_ec=$?; printf '\\n" + cwdMarker + "%s\\n' \"$PWD\"; exit $__ws_ec"
		cmd = exec.CommandContext(execCtx, "sh", "-c", wrapped)
	}
	if cwd != "" {
		if info, err := os.Stat(cwd); err == nil && info.IsDir() {
			cmd.Dir = cwd
		}
	}
	stdout := &limitedBuffer{limit: maxShellOutputSize}
	stderr := &limitedBuffer{limit: maxShellOutputSize}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	start := time.Now()
	err := cmd.Run()
	elapsedMs := time.Since(start).Milliseconds()

	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
			if stderr.buf.Len() == 0 {
				_, _ = stderr.Write([]byte(err.Error()))
			}
		}
	}

	rawOut := stdout.buf.String()
	nextCwd := cwd
	if idx := strings.LastIndex(rawOut, cwdMarker); idx >= 0 {
		after := strings.TrimSpace(rawOut[idx+len(cwdMarker):])
		if nl := strings.IndexByte(after, '\n'); nl >= 0 {
			after = after[:nl]
		}
		if after = strings.TrimSpace(after); after != "" {
			if st, stErr := os.Stat(after); stErr == nil && st.IsDir() {
				nextCwd = filepath.Clean(after)
				sess.mu.Lock()
				sess.cwd = nextCwd
				sess.mu.Unlock()
			}
		}
		rawOut = strings.TrimRight(rawOut[:idx], "\r\n")
		if rawOut != "" {
			rawOut += "\n"
		}
	}

	cs.RecordLog("warn", "shell", fmt.Sprintf("[%s] exec (%dms exit=%d): %s", cwd, elapsedMs, exitCode, req.Command))
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id":  req.SessionID,
		"cwd":         nextCwd,
		"exit_code":   exitCode,
		"stdout":      rawOut,
		"stderr":      stderr.buf.String(),
		"duration_ms": elapsedMs,
		"truncated":   stdout.truncated || stderr.truncated,
	})
}

func (cs *CacheServer) handleShellInterrupt(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	sess := cs.getShellSession(req.SessionID)
	sess.mu.Lock()
	cancel := sess.cancel
	sess.mu.Unlock()
	interrupted := false
	if cancel != nil {
		cancel()
		interrupted = true
	}
	writeJSON(w, http.StatusOK, map[string]any{"interrupted": interrupted})
}

func (cs *CacheServer) handleLogs(w http.ResponseWriter, r *http.Request) {
	tail := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("tail")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			tail = v
		}
	}
	entries := cs.ListLogs(tail)
	if strings.EqualFold(r.URL.Query().Get("include_os"), "true") {
		if osLogs := collectOSLogs(r.Context(), tail); osLogs != "" {
			for _, line := range strings.Split(strings.TrimSpace(osLogs), "\n") {
				if strings.TrimSpace(line) == "" {
					continue
				}
				entries = append(entries, LogEntry{
					Timestamp: time.Now().UTC().Format(time.RFC3339),
					Level:     "info",
					Source:    "os",
					Message:   line,
				})
			}
		}
	}
	writeJSON(w, http.StatusOK, entries)
}

func (cs *CacheServer) handleSupportBundle(w http.ResponseWriter, r *http.Request) {
	hostname, _ := os.Hostname()
	cs.mu.RLock()
	lastHB := cs.lastPlayerHeartbeat
	lastDev := cs.lastPlayerDeviceID
	lastTpl := cs.lastPlayerTemplateID
	tamperCopy := make([]TamperRecord, len(cs.tamperLog))
	copy(tamperCopy, cs.tamperLog)
	lastNTP := cs.lastNTP
	ntpServer := cs.ntpServer
	cs.mu.RUnlock()

	var wdStatus any = map[string]string{"status": "not_attached"}
	if cs.watchdog != nil {
		wdStatus = cs.watchdog.Status()
	}

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	sysInfo := map[string]any{
		"hostname":        hostname,
		"os":              runtime.GOOS,
		"arch":            runtime.GOARCH,
		"go_version":      runtime.Version(),
		"uptime_sec":      int64(time.Since(cs.startedAt).Seconds()),
		"data_dir":        cs.dataDir,
		"ntp_server":      ntpServer,
		"last_ntp_sample": lastNTP,
		"mem_alloc_bytes": mem.Alloc,
	}
	telemetrySnapshot := map[string]any{
		"last_player_heartbeat_utc": lastHB,
		"last_device_id":            lastDev,
		"last_template_id":          lastTpl,
		"tamper_events":             tamperCopy,
	}

	logs := cs.ListLogs(500)
	var logTxt strings.Builder
	for _, entry := range logs {
		logTxt.WriteString(fmt.Sprintf("[%s] [%s] [%s] %s\n", entry.Timestamp, entry.Level, entry.Source, entry.Message))
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	addJSON := func(name string, v any) {
		f, err := zw.Create(name)
		if err != nil {
			return
		}
		b, _ := json.MarshalIndent(v, "", "  ")
		_, _ = f.Write(b)
	}
	addJSON("system_info.json", sysInfo)
	addJSON("telemetry.json", telemetrySnapshot)
	addJSON("ota_status.json", cs.ota.Status())
	addJSON("watchdog.json", wdStatus)
	if f, err := zw.Create("logs.txt"); err == nil {
		_, _ = f.Write([]byte(logTxt.String()))
	}
	if osLogs := collectOSLogs(r.Context(), 100); osLogs != "" {
		if f, err := zw.Create("os_logs.txt"); err == nil {
			_, _ = f.Write([]byte(osLogs))
		}
	}
	_ = zw.Close()

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="support-bundle.zip"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}
