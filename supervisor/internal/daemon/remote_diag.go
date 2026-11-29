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
	"runtime"
	"strconv"
	"strings"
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

func (cs *CacheServer) handleShellExec(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("WHYSIGNAGE_DISABLE_REMOTE_SHELL") == "1" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "remote shell disabled by local appliance policy"})
		return
	}
	var req struct {
		Command    string `json:"command"`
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

	execCtx, cancel := context.WithTimeout(r.Context(), time.Duration(timeout)*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(execCtx, "cmd", "/C", req.Command)
	} else {
		cmd = exec.CommandContext(execCtx, "sh", "-c", req.Command)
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

	cs.RecordLog("warn", "shell", fmt.Sprintf("exec (%dms exit=%d): %s", elapsedMs, exitCode, req.Command))
	writeJSON(w, http.StatusOK, map[string]any{
		"exit_code":   exitCode,
		"stdout":      stdout.buf.String(),
		"stderr":      stderr.buf.String(),
		"duration_ms": elapsedMs,
		"truncated":   stdout.truncated || stderr.truncated,
	})
}

func (cs *CacheServer) handleLogs(w http.ResponseWriter, r *http.Request) {
	tail := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("tail")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			tail = v
		}
	}
	writeJSON(w, http.StatusOK, cs.ListLogs(tail))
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
	_ = zw.Close()

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="support-bundle.zip"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}
