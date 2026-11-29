package daemon

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// WatchdogConfig configures the supervised player process launcher and GPU/UI freeze detector.
type WatchdogConfig struct {
	BinPath       string
	Args          []string
	FreezeTimeout time.Duration // 0 disables freeze detection kill
	StartupGrace  time.Duration // Defaults to FreezeTimeout when <= 0
	PollInterval  time.Duration // Defaults to min(1s, FreezeTimeout/4), min 25ms
	Logger        *slog.Logger
}

// WatchdogStatus describes live health and restart statistics of the supervised player.
type WatchdogStatus struct {
	Enabled           bool   `json:"enabled"`
	Running           bool   `json:"running"`
	PlayerPID         int    `json:"player_pid"`
	Healthy           bool   `json:"healthy"`
	Restarts          int    `json:"restarts"`
	FreezeKills       int    `json:"freeze_kills"`
	ManualRestarts    int    `json:"manual_restarts"`
	LastHeartbeatUTC  string `json:"last_heartbeat_utc,omitempty"`
	LastRestartReason string `json:"last_restart_reason,omitempty"`
	DeviceID          string `json:"device_id,omitempty"`
	TemplateID        string `json:"template_id,omitempty"`
	FreezeTimeoutSec  int    `json:"freeze_timeout_sec"`
}

// Watchdog supervises the external player binary, monitors UI heartbeats, and restarts frozen/crashed processes.
type Watchdog struct {
	cfg       WatchdogConfig
	logger    *slog.Logger
	restartCh chan struct{}

	mu                sync.RWMutex
	running           bool
	playerPID         int
	healthy           bool
	restarts          int
	freezeKills       int
	manualRestarts    int
	startedAt         time.Time
	lastHeartbeat     time.Time
	lastRestartReason string
	deviceID          string
	templateID        string
}

// NewWatchdog builds a configured Watchdog supervisor.
func NewWatchdog(cfg WatchdogConfig) *Watchdog {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.FreezeTimeout > 0 {
		if cfg.StartupGrace <= 0 {
			cfg.StartupGrace = cfg.FreezeTimeout
		}
		if cfg.PollInterval <= 0 {
			p := min(time.Second, cfg.FreezeTimeout/4)
			if p < 25*time.Millisecond {
				p = 25 * time.Millisecond
			}
			cfg.PollInterval = p
		}
	} else if cfg.PollInterval <= 0 {
		cfg.PollInterval = time.Second
	}
	return &Watchdog{
		cfg:       cfg,
		logger:    logger,
		restartCh: make(chan struct{}, 1),
		healthy:   true,
	}
}

// RecordHeartbeat records a live UI/render heartbeat from the supervised Flutter player.
func (w *Watchdog) RecordHeartbeat(at time.Time, deviceID, templateID string) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	w.mu.Lock()
	w.lastHeartbeat = at.UTC()
	w.healthy = true
	if deviceID != "" {
		w.deviceID = deviceID
	}
	if templateID != "" {
		w.templateID = templateID
	}
	w.mu.Unlock()
}

// RequestRestart queues an immediate supervised restart of the player process.
func (w *Watchdog) RequestRestart() bool {
	if w.cfg.BinPath == "" {
		return false
	}
	select {
	case w.restartCh <- struct{}{}:
		return true
	default:
		return true
	}
}

// Status returns a thread-safe snapshot of watchdog state.
func (w *Watchdog) Status() WatchdogStatus {
	w.mu.RLock()
	defer w.mu.RUnlock()

	now := time.Now().UTC()
	healthy := w.healthy
	if w.running && w.cfg.FreezeTimeout > 0 {
		graceElapsed := !w.startedAt.IsZero() && now.Sub(w.startedAt) >= w.cfg.StartupGrace
		if !graceElapsed {
			healthy = true
		} else if w.lastHeartbeat.Before(w.startedAt) || now.Sub(w.lastHeartbeat) > w.cfg.FreezeTimeout {
			healthy = false
		}
	}

	var hbStr string
	if !w.lastHeartbeat.IsZero() {
		hbStr = w.lastHeartbeat.UTC().Format(time.RFC3339)
	}
	return WatchdogStatus{
		Enabled:           w.cfg.BinPath != "",
		Running:           w.running,
		PlayerPID:         w.playerPID,
		Healthy:           healthy,
		Restarts:          w.restarts,
		FreezeKills:       w.freezeKills,
		ManualRestarts:    w.manualRestarts,
		LastHeartbeatUTC:  hbStr,
		LastRestartReason: w.lastRestartReason,
		DeviceID:          w.deviceID,
		TemplateID:        w.templateID,
		FreezeTimeoutSec:  int(w.cfg.FreezeTimeout.Seconds()),
	}
}

// Run supervises the configured player binary until ctx is canceled.
func (w *Watchdog) Run(ctx context.Context) {
	if w.cfg.BinPath == "" {
		return
	}

	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}

		cmd := exec.Command(w.cfg.BinPath, w.cfg.Args...)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr

		started := time.Now().UTC()
		w.logger.Info("supervisor launching player", "bin", w.cfg.BinPath)
		if err := cmd.Start(); err != nil {
			w.mu.Lock()
			w.running = false
			w.playerPID = 0
			w.healthy = false
			w.restarts++
			w.lastRestartReason = "start_failed"
			w.mu.Unlock()
			w.logger.Warn("player failed to start; retrying", "err", err, "backoff", backoff)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 30*time.Second)
			continue
		}

		pid := cmd.Process.Pid
		w.mu.Lock()
		w.running = true
		w.playerPID = pid
		w.healthy = true
		w.startedAt = started
		w.mu.Unlock()

		waitCh := make(chan error, 1)
		go func() {
			waitCh <- cmd.Wait()
		}()

		immediateRestart, exitErr := w.monitorProcess(ctx, cmd, started, waitCh)

		w.mu.Lock()
		w.running = false
		w.playerPID = 0
		w.mu.Unlock()

		if ctx.Err() != nil {
			return
		}

		if immediateRestart {
			backoff = time.Second
			continue
		}

		// Reset backoff if the player ran stably for at least 30 seconds.
		if time.Since(started) > 30*time.Second {
			backoff = time.Second
		}
		w.logger.Warn("player process exited; restarting", "err", exitErr, "backoff", backoff)

		select {
		case <-ctx.Done():
			return
		case <-w.restartCh:
			backoff = time.Second
			continue
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (w *Watchdog) monitorProcess(ctx context.Context, cmd *exec.Cmd, started time.Time, waitCh <-chan error) (immediateRestart bool, exitErr error) {
	ticker := time.NewTicker(w.cfg.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			_ = terminateProcess(cmd, waitCh)
			return false, ctx.Err()

		case exitErr = <-waitCh:
			w.mu.Lock()
			w.restarts++
			w.lastRestartReason = "process_exit"
			w.mu.Unlock()
			return false, exitErr

		case <-w.restartCh:
			w.mu.Lock()
			w.manualRestarts++
			w.restarts++
			w.lastRestartReason = "manual_restart"
			w.mu.Unlock()
			w.logger.Info("watchdog restarting player on request", "pid", cmd.Process.Pid)
			err := terminateProcess(cmd, waitCh)
			return true, err

		case now := <-ticker.C:
			if w.cfg.FreezeTimeout <= 0 || now.Sub(started) < w.cfg.StartupGrace {
				continue
			}
			w.mu.RLock()
			lastHB := w.lastHeartbeat
			w.mu.RUnlock()
			if lastHB.Before(started) || now.Sub(lastHB) > w.cfg.FreezeTimeout {
				w.mu.Lock()
				w.healthy = false
				w.freezeKills++
				w.restarts++
				w.lastRestartReason = "freeze_timeout"
				w.mu.Unlock()
				w.logger.Warn("player UI freeze detected; killing and restarting", "pid", cmd.Process.Pid, "freeze_timeout", w.cfg.FreezeTimeout)
				err := terminateProcess(cmd, waitCh)
				return false, err
			}
		}
	}
}

func terminateProcess(cmd *exec.Cmd, waitCh <-chan error) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-waitCh:
		return err
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
		return <-waitCh
	}
}

// RunWatchdog supervises an external player binary and restarts it with exponential backoff upon unexpected exit.
func RunWatchdog(ctx context.Context, binPath string, args []string, logger *slog.Logger) {
	wd := NewWatchdog(WatchdogConfig{
		BinPath: binPath,
		Args:    args,
		Logger:  logger,
	})
	wd.Run(ctx)
}
