// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/whysignage/whysignage-core/edgecache/internal/proxy"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	port := envOr("EDGECACHE_PORT", "8090")
	upstream := envOr("UPSTREAM_URL", "http://127.0.0.1:8080")
	cacheDir := envOr("CACHE_DIR", "./data/edgecache")
	maxRate, _ := strconv.ParseInt(envOr("EDGECACHE_MAX_RATE_BPS", "0"), 10, 64)
	maxCacheMB, _ := strconv.ParseInt(envOr("EDGECACHE_MAX_CACHE_MB", "0"), 10, 64)

	ec, err := proxy.New(cacheDir, upstream, maxRate)
	if err != nil {
		logger.Error("failed to initialize edge cache", "err", err)
		os.Exit(1)
	}
	if maxCacheMB > 0 {
		ec.SetMaxCacheBytes(maxCacheMB * 1024 * 1024)
		logger.Info("edge-cache LRU disk budget configured", "max_cache_mb", maxCacheMB)
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           ec.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Info("whysignage-edge-cache listening", "port", port, "upstream", upstream, "cache_dir", cacheDir)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("edge-cache listen error", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
