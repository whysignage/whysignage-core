// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/relay/internal/hub"
)

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	port := os.Getenv("RELAY_PORT")
	if port == "" {
		port = "8443"
	}
	capMbps := envInt("RELAY_BANDWIDTH_CAP_MBPS", 5)
	proCapMbps := envInt("RELAY_PRO_CAP_MBPS", 0)
	rpm := envInt("RELAY_RATE_LIMIT_RPM", 120)
	region := strings.TrimSpace(os.Getenv("RELAY_REGION"))
	if region == "" {
		region = "default"
	}

	h := hub.NewHub(capMbps, rpm, logger)
	h.SetRegion(region)
	h.SetProBandwidthCapMbps(proCapMbps)
	if pubB64 := strings.TrimSpace(os.Getenv("RELAY_LICENSE_PUBKEY_B64")); pubB64 != "" {
		if pub, err := wscrypto.DecodeBase64(pubB64); err == nil && len(pub) == ed25519.PublicKeySize {
			h.SetLicensePublicKey(ed25519.PublicKey(pub))
		} else {
			logger.Warn("invalid RELAY_LICENSE_PUBKEY_B64 ignored")
		}
	}
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           h.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Info("whysignage-relay listening", "port", port, "bandwidth_cap_mbps", capMbps)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("relay server failed", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	logger.Info("whysignage-relay stopped")
}
