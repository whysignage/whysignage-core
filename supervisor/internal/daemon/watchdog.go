package daemon

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"time"
)

// RunWatchdog supervises an external player binary and restarts it with exponential backoff upon unexpected exit.
func RunWatchdog(ctx context.Context, binPath string, args []string, logger *slog.Logger) {
	if binPath == "" {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}

	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		cmd := exec.CommandContext(ctx, binPath, args...)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr

		started := time.Now()
		logger.Info("supervisor launching player", "bin", binPath)
		err := cmd.Run()
		if ctx.Err() != nil {
			return
		}

		// Reset backoff if the player ran stably for at least 30 seconds.
		if time.Since(started) > 30*time.Second {
			backoff = time.Second
		}
		logger.Warn("player process exited; restarting", "err", err, "backoff", backoff)

		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}
