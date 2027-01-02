// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/whysignage/whysignage-core/pkg/discovery"
	"github.com/whysignage/whysignage-core/pkg/hooks"
	"github.com/whysignage/whysignage-core/pkg/ntp"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/pkg/tunnel"
	"github.com/whysignage/whysignage-core/server/internal/api"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/workers"
)

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	port := envOr("PORT", "8080")
	dbURL := envOr("DATABASE_URL", "sqlite://./data/whysignage.db")
	storageDir := envOr("STORAGE_DIR", "./data/cas")
	if os.Getenv("WS_MAIL_STATE") == "" && os.Getenv("STATE_DIRECTORY") == "" {
		if dir, err := filepath.Abs(filepath.Join(storageDir, "..", "mailguard")); err == nil {
			os.Setenv("WS_MAIL_STATE", dir)
		}
	}
	relayURL := os.Getenv("RELAY_URL")

	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		secretPath := filepath.Join(storageDir, ".server_secret")
		if raw, err := os.ReadFile(secretPath); err == nil {
			if persisted := strings.TrimSpace(string(raw)); len(persisted) >= 32 {
				jwtSecret = persisted
			}
		}
		if jwtSecret == "" {
			b := make([]byte, 32)
			_, _ = rand.Read(b)
			jwtSecret = hex.EncodeToString(b)
			_ = os.MkdirAll(storageDir, 0o755)
			if wErr := os.WriteFile(secretPath, []byte(jwtSecret+"\n"), 0o600); wErr != nil {
				logger.Warn("JWT_SECRET not set and failed to persist .server_secret; using ephemeral key", "err", wErr)
			} else {
				logger.Info("JWT_SECRET not set; persisted generated secret for encrypted vault stability", "path", secretPath)
			}
		}
	}

	isProd := pqc.IsProductionEnv()
	serverKEK, kekSource, kekErr := pqc.ResolveServerKEK([]byte(jwtSecret), isProd)
	if kekErr != nil {
		logger.Error("refusing startup: invalid key encryption key configuration", "production", isProd, "err", kekErr)
		os.Exit(1)
	}
	if kekSource == "dev_jwt_fallback" {
		logger.Warn("WHYSIGNAGE_KEY_ENCRYPTION_KEY not set; using JWT_SECRET-derived KEK in development mode only")
	}

	database, err := db.Open(ctx, dbURL)
	if err != nil {
		logger.Error("failed to open database", "err", err)
		os.Exit(1)
	}
	defer database.Close()

	repo := db.NewRepository(database)
	repo.SetKEK(serverKEK)
	if err := repo.SealLegacyIntegrationConfig(ctx); err != nil {
		logger.Error("could not secure legacy integration configuration")
		os.Exit(1)
	}
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		logger.Error("failed to initialize workspace", "err", err)
		os.Exit(1)
	}
	if mErr := repo.MigrateWorkspaceKeysAtRest(ctx, pqc.LegacyJWTSecretKEK([]byte(jwtSecret))); mErr != nil {
		logger.Warn("workspace private key at-rest migration warning", "err", mErr)
	}
	if refreshedWS, rErr := repo.GetWorkspaceByID(ctx, wsModel.ID); rErr == nil && refreshedWS != nil {
		wsModel = refreshedWS
	}

	cas, err := storage.NewStore(storage.Config{
		Driver:      envOr("STORAGE_DRIVER", "local"),
		LocalRoot:   storageDir,
		S3Bucket:    os.Getenv("S3_BUCKET"),
		S3Region:    envOr("S3_REGION", "us-east-1"),
		S3Endpoint:  os.Getenv("S3_ENDPOINT"),
		S3AccessKey: os.Getenv("S3_ACCESS_KEY"),
		S3SecretKey: os.Getenv("S3_SECRET_KEY"),
	})
	if err != nil {
		logger.Error("failed to initialize CAS storage", "err", err)
		os.Exit(1)
	}

	srv := api.NewServer(repo, cas, []byte(jwtSecret), logger)
	if endpoint := os.Getenv("WORKSPACE_POLICY_URL"); endpoint != "" {
		policy, err := hooks.NewRemoteWorkspacePolicy(endpoint, os.Getenv("WORKSPACE_POLICY_SECRET"))
		if err != nil {
			logger.Error("invalid workspace policy configuration", "err", err)
			os.Exit(1)
		}
		srv.SetBrandingProvider(policy)
		srv.SetTenantResolver(policy)
	}
	sched := workers.NewScheduler(repo, srv.Hub(), logger)
	sched.SetStorage(cas)
	sched.SetNotifier(srv.Notifier())
	sched.SetTenantResolver(srv.TenantResolver())
	sched.SetAdvancedSyncHook(srv.RunAdvancedSuiteBackgroundTick)
	sched.Start(ctx)
	go srv.RunAppConnections(ctx)
	srv.StartSecurityGuards(ctx)
	handler := srv.Handler()

	if sntpAddr := strings.TrimSpace(os.Getenv("SNTP_LISTEN_ADDR")); sntpAddr != "" {
		sntpSrv := ntp.NewServer(sntpAddr)
		if boundAddr, err := sntpSrv.Start(ctx); err != nil {
			logger.Error("failed to start built-in SNTP server", "addr", sntpAddr, "err", err)
		} else {
			logger.Info("built-in SNTP v4 server listening", "addr", boundAddr.String())
		}
	}

	discPort := strings.TrimSpace(envOr("LAN_DISCOVERY_PORT", strconv.Itoa(discovery.DefaultPort)))
	if httpPort, portErr := strconv.Atoi(strings.TrimSpace(port)); portErr == nil &&
		httpPort > 0 &&
		discPort != "0" &&
		!strings.EqualFold(discPort, "disabled") &&
		!strings.EqualFold(discPort, "off") {
		responder := discovery.NewLANResponder(
			":"+discPort,
			httpPort,
			envOr("PUBLIC_SCHEME", "http"),
			func(matchCtx context.Context, serverID string) bool {
				matched, matchErr := repo.HasWorkspaceServerID(matchCtx, serverID)
				return matchErr == nil && matched
			},
			logger,
		)
		if boundAddr, err := responder.Start(ctx); err != nil {
			logger.Warn("failed to start LAN discovery responder", "addr", ":"+discPort, "err", err)
		} else {
			logger.Info("LAN auto-discovery responder listening", "addr", boundAddr.String(), "http_port", httpPort)
		}
	}

	if relayURL != "" {
		tunnelMgr := tunnel.NewManager(relayURL, handler, logger)
		tunnelMgr.SetVirtualWSOpener(srv.OpenTunnelDeviceWS)
		registerTenantTunnel := func(w *db.Workspace) {
			if w == nil || strings.TrimSpace(w.ServerID) == "" {
				return
			}
			idPayload := tunnel.Identity{
				ServerID:       w.ServerID,
				PubEd25519B64:  w.ServerPubEd25519,
				PrivEd25519B64: w.ServerPrivEd25519,
				PubX25519B64:   w.ServerPubX25519,
				PrivX25519B64:  w.ServerPrivX25519,
			}
			if regErr := tunnelMgr.EnsureIdentity(ctx, idPayload); regErr != nil {
				logger.Error("failed to initialize relay connector", "server_id", w.ServerID, "err", regErr)
			}
		}
		registerTenantTunnel(wsModel)
		srv.SetOnWorkspaceProvisioned(registerTenantTunnel)
		if os.Getenv("WORKSPACE_POLICY_URL") != "" {
			if allWS, listErr := repo.ListWorkspaces(ctx); listErr == nil {
				for i := range allWS {
					if allWS[i].ID == wsModel.ID {
						continue
					}
					w := allWS[i]
					registerTenantTunnel(&w)
				}
			}
		} else if extraIDs, listErr := srv.TenantResolver().ListActiveWorkspaceIDs(ctx); listErr == nil {
			for _, id := range extraIDs {
				if id == wsModel.ID {
					continue
				}
				if tenantWS, getErr := repo.GetWorkspaceByID(ctx, id); getErr == nil {
					registerTenantTunnel(tenantWS)
				}
			}
		}
	}

	certFile := strings.TrimSpace(os.Getenv("TLS_CERT_FILE"))
	keyFile := strings.TrimSpace(os.Getenv("TLS_KEY_FILE"))
	allowLegacyTLS12 := strings.EqualFold(strings.TrimSpace(os.Getenv("ALLOW_LEGACY_TLS12_DASHBOARD")), "true")

	httpSrv := &http.Server{
		Addr:              ":" + port,
		Handler:           pqc.HTTPMiddleware(handler, srv.TLSStats(), logger),
		ReadHeaderTimeout: 10 * time.Second,
	}
	useTLS := false
	if certFile != "" && keyFile != "" {
		cert, tlsErr := tls.LoadX509KeyPair(certFile, keyFile)
		if tlsErr != nil {
			logger.Error("failed loading TLS cert/key", "err", tlsErr)
			os.Exit(1)
		}
		httpSrv.TLSConfig = pqc.ServerTLSConfig(allowLegacyTLS12, cert)
		useTLS = true
	}

	go func() {
		logger.Info("whysignage-server listening", "port", port, "server_id", wsModel.ServerID, "db_dialect", database.Dialect, "tls_pqc", useTLS)
		var serveErr error
		if useTLS {
			serveErr = httpSrv.ListenAndServeTLS("", "")
		} else {
			serveErr = httpSrv.ListenAndServe()
		}
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			logger.Error("http server failed", "err", serveErr)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	logger.Info("whysignage-server stopped")
}
