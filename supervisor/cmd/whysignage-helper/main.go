package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/supervisor/internal/daemon"
)

func main() {
	dataDir := flag.String("data-dir", "./data/supervisor", "Local verified CAS and quarantine directory")
	listenAddr := flag.String("listen", "127.0.0.1:47890", "Local HTTP listen address for Flutter player")
	ntpServer := flag.String("ntp-server", "pool.ntp.org:123", "SNTP server host:port")
	playerBin := flag.String("player-bin", "", "Optional path to whysignage-player binary to supervise")
	playerArgs := flag.String("player-args", "", "Space-separated arguments passed to player-bin")
	watchdogFreezeSec := flag.Int("watchdog-freeze-sec", 90, "Kill and restart supervised player if no UI heartbeat is received within N seconds (0 disables freeze detection)")
	otaHealthCmd := flag.String("ota-health-cmd", os.Getenv("OTA_HEALTH_CMD"), "Optional shell command executed with new OTA binary path as $1 and WHYSIGNAGE_OTA_BIN; non-zero exit triggers automatic A/B rollback")
	verifyInitPath := flag.String("verify-init", "", "Verify Ed25519 signature of whysignage-init.json and print verified JSON payload to stdout")
	flag.Parse()

	if cleanInit := strings.TrimSpace(*verifyInitPath); cleanInit != "" {
		prov, vErr := daemon.VerifyApplianceInitFile(cleanInit)
		if vErr != nil {
			fmt.Fprintf(os.Stderr, "whysignage-init verification failed: %v\n", vErr)
			os.Exit(1)
		}
		out, _ := json.MarshalIndent(prov.Payload, "", "  ")
		fmt.Println(string(out))
		return
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), shutdownSignals()...)
	defer stop()

	cs, err := daemon.NewCacheServer(*dataDir, *ntpServer, logger)
	if err != nil {
		logger.Error("failed to initialize supervisor cache server", "err", err)
		os.Exit(1)
	}
	if cmdStr := strings.TrimSpace(*otaHealthCmd); cmdStr != "" {
		cs.SetOTAHealthCheck(func(hcCtx context.Context, binPath string) error {
			c := exec.CommandContext(hcCtx, "sh", "-c", cmdStr, "whysignage-ota-health", binPath)
			c.Env = append(os.Environ(), "WHYSIGNAGE_OTA_BIN="+binPath)
			out, runErr := c.CombinedOutput()
			if runErr != nil {
				return fmt.Errorf("%w: %s", runErr, strings.TrimSpace(string(out)))
			}
			return nil
		})
	}

	// Periodic SNTP sync check every 60s
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		_, _ = cs.RefreshNTP(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = cs.RefreshNTP(ctx)
			}
		}
	}()

	// Autonomous Power Schedule evaluation every 30s (HDMI-CEC / DDC-CI wake & sleep)
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = cs.TickPowerSchedule(ctx, time.Now())
			}
		}
	}()

	launchBin := strings.TrimSpace(*playerBin)
	if launchBin == "" && strings.EqualFold(strings.TrimSpace(os.Getenv("WHYSIGNAGE_USE_OTA_BINARY")), "1") {
		if otaBin, oErr := cs.OTA().CurrentBinary(); oErr == nil && otaBin != "" {
			launchBin = otaBin
		}
	}
	if launchBin != "" {
		var args []string
		if strings.TrimSpace(*playerArgs) != "" {
			args = strings.Fields(*playerArgs)
		}
		freezeDur := time.Duration(max(0, *watchdogFreezeSec)) * time.Second
		startupGrace := max(45*time.Second, freezeDur)
		wd := daemon.NewWatchdog(daemon.WatchdogConfig{
			BinPath:       launchBin,
			Args:          args,
			FreezeTimeout: freezeDur,
			StartupGrace:  startupGrace,
			Logger:        logger,
		})
		cs.SetWatchdog(wd)
		go wd.Run(ctx)
	}

	srv := &http.Server{
		Addr:              *listenAddr,
		Handler:           cs.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Info("whysignage-helper listening", "addr", *listenAddr, "data_dir", *dataDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("supervisor http server failed", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	logger.Info("whysignage-helper stopped")
}
