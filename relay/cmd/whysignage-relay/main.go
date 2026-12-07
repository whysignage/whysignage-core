// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/whysignage/whysignage-core/pkg/pqc"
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
	rpm := envInt("RELAY_RATE_LIMIT_RPM", 120)
	region := strings.TrimSpace(os.Getenv("RELAY_REGION"))
	if region == "" {
		region = "default"
	}

	h := hub.NewHub(capMbps, rpm, logger)
	h.SetRegion(region)

	tlsStats := pqc.NewTLSStats()
	certFile := strings.TrimSpace(os.Getenv("RELAY_TLS_CERT_FILE"))
	if certFile == "" {
		certFile = strings.TrimSpace(os.Getenv("TLS_CERT_FILE"))
	}
	keyFile := strings.TrimSpace(os.Getenv("RELAY_TLS_KEY_FILE"))
	if keyFile == "" {
		keyFile = strings.TrimSpace(os.Getenv("TLS_KEY_FILE"))
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           pqc.HTTPMiddleware(h.Handler(), tlsStats, logger),
		ReadHeaderTimeout: 10 * time.Second,
	}

	useTLS := false
	if certFile != "" && keyFile != "" {
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			logger.Error("failed to load relay TLS keypair", "err", err)
			os.Exit(1)
		}
		srv.TLSConfig = pqc.ServerTLSConfig(false, cert)
		useTLS = true
	}

	go func() {
		logger.Info("whysignage-relay listening", "port", port, "bandwidth_cap_mbps", capMbps, "tls_pqc", useTLS)
		var serveErr error
		if useTLS {
			serveErr = srv.ListenAndServeTLS("", "")
		} else {
			serveErr = srv.ListenAndServe()
		}
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			logger.Error("relay server failed", "err", serveErr)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	logger.Info("whysignage-relay stopped")
}
