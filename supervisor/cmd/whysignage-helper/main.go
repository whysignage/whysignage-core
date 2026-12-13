// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/supervisor/internal/daemon"
)

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func main() {
	dataDir := flag.String("data-dir", "./data/supervisor", "Local verified CAS and quarantine directory")
	listenAddr := flag.String("listen", envOr("HELPER_LISTEN_ADDR", "127.0.0.1:47890"), "Local HTTP listen address for Flutter player")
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
	run := func(parentCtx context.Context) error {
		ctx, stop := signal.NotifyContext(parentCtx, shutdownSignals()...)
		defer stop()

		cs, err := daemon.NewCacheServer(*dataDir, *ntpServer, logger)
		if err != nil {
			logger.Error("failed to initialize supervisor cache server", "err", err)
			return err
		}
		if host, _, err := net.SplitHostPort(*listenAddr); err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
			return fmt.Errorf("helper listen address must use a loopback IP")
		}
		if _, tokErr := cs.InitOrLoadHelperToken(); tokErr != nil {
			return fmt.Errorf("init helper bearer: %w", tokErr)
		}
		logger.Info("helper local bearer auth enabled")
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
		} else {
			cs.SetOTAHealthCheck(func(hcCtx context.Context, binPath string) error {
				info, stErr := os.Stat(binPath)
				if stErr != nil || info.Size() < 4 {
					return fmt.Errorf("ota binary missing or invalid: %v", stErr)
				}
				f, fErr := os.Open(binPath)
				if fErr != nil {
					return fErr
				}
				var magic [4]byte
				_, rErr := f.Read(magic[:])
				_ = f.Close()
				if rErr != nil {
					return rErr
				}
				isScript := magic[0] == '#' && magic[1] == '!'
				isELF := magic[0] == 0x7f && magic[1] == 'E' && magic[2] == 'L' && magic[3] == 'F'
				isPE := magic[0] == 'M' && magic[1] == 'Z'
				isMachO := (magic[0] == 0xfe && magic[1] == 0xed && magic[2] == 0xfa && (magic[3] == 0xce || magic[3] == 0xcf)) ||
					((magic[0] == 0xce || magic[0] == 0xcf) && magic[1] == 0xfa && magic[2] == 0xed && magic[3] == 0xfe) ||
					(magic[0] == 0xca && magic[1] == 0xfe && magic[2] == 0xba && magic[3] == 0xbe)
				if !isScript && !isELF && !isPE && !isMachO {
					return fmt.Errorf("ota binary unrecognized executable header: %x", magic)
				}
				if strings.EqualFold(strings.TrimSpace(os.Getenv("WHYSIGNAGE_OTA_SMOKE_PROBE")), "true") {
					probeCtx, cancel := context.WithTimeout(hcCtx, 5*time.Second)
					defer cancel()
					if runErr := exec.CommandContext(probeCtx, binPath, "--version").Run(); runErr != nil {
						return fmt.Errorf("ota binary smoke probe failed: %w", runErr)
					}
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
			tokenFile, err := filepath.Abs(filepath.Join(*dataDir, "helper.token"))
			if err != nil {
				return err
			}
			wd := daemon.NewWatchdog(daemon.WatchdogConfig{
				BinPath:       launchBin,
				Args:          args,
				Env:           append(os.Environ(), "WHYSIGNAGE_HELPER_TOKEN_FILE="+tokenFile),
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

		srvErrCh := make(chan error, 1)
		go func() {
			logger.Info("whysignage-helper listening", "addr", *listenAddr, "data_dir", *dataDir)
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Error("supervisor http server failed", "err", err)
				stop()
				srvErrCh <- err
			}
		}()

		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		logger.Info("whysignage-helper stopped")
		select {
		case err := <-srvErrCh:
			return err
		default:
			return nil
		}
	}

	if handled, err := runAsWindowsServiceIfNeeded(run); handled {
		if err != nil {
			os.Exit(1)
		}
		return
	}
	if err := run(context.Background()); err != nil {
		os.Exit(1)
	}
}
