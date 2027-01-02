package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/whysignage/whysignage-core/internal/mailguard"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gorilla/websocket"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/entitlements"
	"github.com/whysignage/whysignage-core/pkg/hooks"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/pkg/tagexpr"
	"github.com/whysignage/whysignage-core/pkg/videowall"
	"github.com/whysignage/whysignage-core/pkg/wayfinder"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/integrations"
	"github.com/whysignage/whysignage-core/server/internal/notify"
	"github.com/whysignage/whysignage-core/server/internal/pairing"
	"github.com/whysignage/whysignage-core/server/internal/pluginstore"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
	"github.com/whysignage/whysignage-core/server/internal/workers"
	"github.com/whysignage/whysignage-core/server/internal/ws"
	"github.com/whysignage/whysignage-core/server/webui"
)

// Server exposes the HTTP + WebSocket API and embedded web dashboard.
type Server struct {
	mailGate                mailguard.Gate
	repo                    *db.Repository
	cas                     storage.CASStore
	pairing                 *pairing.Service
	hub                     *ws.Hub
	notifier                *notify.Dispatcher
	jwtSecret               []byte
	loginLimiter            *ipRateLimiter
	recoveryLimiter         *ipRateLimiter
	otpLimiter              *ipRateLimiter
	pairLimiter             *ipRateLimiter
	queueLimiter            *ipRateLimiter
	queueSSE                *queueSSEBroker
	menuLimiter             *ipRateLimiter
	menuSSE                 *menuSSEBroker
	qrLimiter               *ipRateLimiter
	qrSecuritySSE           *menuSSEBroker
	airportSSE              *menuSSEBroker
	trainSSE                *menuSSEBroker
	weatherHTTP             *http.Client
	airportHTTP             *http.Client
	trainHTTP               *http.Client
	bookingLimiter          *ipRateLimiter
	aiLimiter               *ipRateLimiter
	aiHTTP                  *http.Client
	entitlements            *entitlements.EntitlementResolver
	opsHTTP                 *http.Client
	remotePinFailures       map[string]pinFailureBucket
	remotePinMu             sync.Mutex
	geocodeBaseURL          string
	pendingLocMu            sync.Mutex
	pendingLocReq           map[string]time.Time
	hooksMu                 sync.RWMutex
	authProvider            hooks.AuthProvider
	tenantResolver          hooks.TenantResolver
	brandingProvider        hooks.BrandingProvider
	pluginLoader            hooks.PluginLoader
	commercialModules       []hooks.CommercialModule
	onWorkspaceProv         func(*db.Workspace)
	logger                  *slog.Logger
	upgrader                websocket.Upgrader
	agentRuntime            *agenticRuntime
	agentModerator          AgentContentModerator
	kek                     [32]byte
	tlsStats                *pqc.TLSStats
	advSchedMu              sync.Mutex
	ecoPowerLastState       map[string]string
	hoursDutyLastPlaylist   map[string]string
	upstreamReleasesBaseURL string
	pluginRegistryURL       string
	smartUpdatesClock       func() time.Time
	serverUpdateBinaryPath  string
	serverUpdateRestartFn   func()
	torGuard                *netguard.TorGuard
	disposableGuard         *netguard.DisposableEmailGuard
}

// TLSStats returns live TLS KEM telemetry counters for instrumentation middleware.
func (s *Server) TLSStats() *pqc.TLSStats {
	return s.tlsStats
}

// NewServer constructs an API Server instance.
func NewServer(repo *db.Repository, cas storage.CASStore, jwtSecret []byte, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	geoBase := strings.TrimSpace(os.Getenv("GEOCODE_BASE_URL"))
	if geoBase == "" {
		geoBase = "https://nominatim.openstreetmap.org"
	}
	entResolver, _ := entitlements.NewDefaultResolver()
	s := &Server{
		repo:              repo,
		cas:               cas,
		pairing:           pairing.NewService(repo),
		hub:               ws.NewHub(repo, logger),
		notifier:          notify.NewDispatcher(logger),
		jwtSecret:         jwtSecret,
		loginLimiter:      newIPRateLimiter(15, time.Minute),
		recoveryLimiter:   newIPRateLimiter(10, 5*time.Minute),
		otpLimiter:        newIPRateLimiter(10, time.Minute),
		pairLimiter:       newIPRateLimiter(20, time.Minute),
		queueLimiter:      newIPRateLimiter(25, time.Minute),
		queueSSE:          newQueueSSEBroker(),
		menuLimiter:       newIPRateLimiter(30, time.Minute),
		menuSSE:           newMenuSSEBroker(),
		qrLimiter:         newIPRateLimiter(60, time.Minute),
		qrSecuritySSE:     newMenuSSEBroker(),
		airportSSE:        newMenuSSEBroker(),
		trainSSE:          newMenuSSEBroker(),
		weatherHTTP:       netguard.NewHTTPClient(8*time.Second, netguard.AllowPrivateURLs()),
		airportHTTP:       netguard.NewHTTPClient(8*time.Second, netguard.AllowPrivateURLs()),
		trainHTTP:         netguard.NewHTTPClient(8*time.Second, netguard.AllowPrivateURLs()),
		bookingLimiter:    newIPRateLimiter(12, time.Minute),
		aiLimiter:         newIPRateLimiter(30, time.Minute),
		aiHTTP:            netguard.NewHTTPClient(60*time.Second, netguard.AllowPrivateURLs()),
		entitlements:      entResolver,
		opsHTTP:           netguard.NewHTTPClient(10*time.Second, netguard.AllowPrivateURLs()),
		remotePinFailures: make(map[string]pinFailureBucket),
		geocodeBaseURL:    strings.TrimRight(geoBase, "/"),
		pendingLocReq:     make(map[string]time.Time),
		authProvider:      hooks.CommunityAuthProvider{},
		tenantResolver:    hooks.CommunityTenantResolver{},
		brandingProvider:  hooks.CommunityBrandingProvider{},
		pluginLoader:      hooks.CommunityPluginLoader{},
		logger:            logger,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
		agentRuntime:          newAgenticRuntime(),
		tlsStats:              pqc.NewTLSStats(),
		ecoPowerLastState:     make(map[string]string),
		hoursDutyLastPlaylist: make(map[string]string),
		torGuard:              netguard.NewTorGuard(netguard.TorGuardConfig{Logger: logger}),
		disposableGuard:       netguard.NewDisposableEmailGuard(netguard.DisposableGuardConfig{Logger: logger}),
	}
	var kek [32]byte
	if repo != nil && repo.HasExplicitKEK() {
		kek = repo.ActiveKEK()
	} else {
		kek = pqc.DeriveKEK(jwtSecret)
	}
	s.kek = kek
	s.pairing.SetKEK(s.kek)
	if repo != nil {
		repo.SetKEK(s.kek)
	}
	s.hub.SetOnTamperAlert(func(workspaceID, deviceID, deviceName string, alert protocol.TamperAlertPayload) {
		s.dispatchNotifications(workspaceID, "tamper", map[string]any{
			"device_id":       deviceID,
			"device_name":     deviceName,
			"asset_id":        alert.AssetID,
			"expected_sha256": alert.ExpectedSHA256,
			"actual_sha256":   alert.ActualSHA256,
			"quarantined_at":  alert.QuarantinedAt,
		})
	})
	workers.RegisterTranscodeCompleteHook(repo, func(hookCtx context.Context, wsID, mediaID string) {
		s.notifyMediaDevices(hookCtx, wsID, mediaID)
		s.notifySmartPlaylistDevices(hookCtx, wsID)
	})
	s.backfillVideoMetadata(context.Background())
	s.refreshOfficialPluginAssets(context.Background())
	return s
}

func (s *Server) refreshOfficialPluginAssets(ctx context.Context) {
	if s.repo == nil || s.cas == nil {
		return
	}
	workspaces, err := s.repo.ListWorkspaces(ctx)
	if err != nil {
		return
	}
	for _, ws := range workspaces {
		installed, lErr := s.repo.ListInstalledPlugins(ctx, ws.ID)
		if lErr != nil {
			continue
		}
		for _, p := range installed {
			if !p.VerifiedOfficial {
				continue
			}
			entry, ok := pluginstore.FindByID(p.ID)
			if !ok {
				continue
			}
			if strings.TrimSpace(p.Version) != strings.TrimSpace(entry.Manifest.Version) || !manifestJSONMatchesCatalog(p.ManifestJSON, entry.Manifest) {
				continue
			}
			for _, f := range pluginstore.CatalogPluginAssets(entry) {
				wantSHA := wscrypto.SHA256Bytes(f.Content)
				cur, gErr := s.repo.GetPluginAsset(ctx, ws.ID, p.ID, f.Path)
				if gErr == nil && cur != nil && strings.EqualFold(cur.SHA256, wantSHA) {
					continue
				}
				if meta, pErr := s.cas.Put(ctx, bytes.NewReader(f.Content)); pErr == nil {
					_ = s.repo.UpsertPluginAsset(ctx, &db.PluginAsset{
						WorkspaceID: ws.ID,
						PluginID:    p.ID,
						AssetPath:   f.Path,
						SHA256:      meta.SHA256,
						MimeType:    f.MimeType,
					})
				}
			}
		}
	}
}

// SetGeocodeBaseURL overrides the geocoding upstream URL (primarily for unit tests).
func (s *Server) SetGeocodeBaseURL(u string) {
	s.geocodeBaseURL = strings.TrimRight(strings.TrimSpace(u), "/")
}

// SetAuthProvider mounts an optional enterprise AuthProvider extension.
func (s *Server) SetAuthProvider(p hooks.AuthProvider) {
	if p == nil {
		p = hooks.CommunityAuthProvider{}
	}
	s.hooksMu.Lock()
	s.authProvider = p
	s.hooksMu.Unlock()
}

// SetTenantResolver mounts an optional commercial TenantResolver extension.
func (s *Server) SetTenantResolver(r hooks.TenantResolver) {
	if r == nil {
		r = hooks.CommunityTenantResolver{}
	}
	s.hooksMu.Lock()
	s.tenantResolver = r
	s.hooksMu.Unlock()
	if s.pairing != nil {
		s.pairing.SetTenantResolver(r)
	}
}

// TenantResolver returns the active TenantResolver hook.
func (s *Server) TenantResolver() hooks.TenantResolver {
	s.hooksMu.RLock()
	defer s.hooksMu.RUnlock()
	return s.tenantResolver
}

// SetBrandingProvider mounts an optional white-label BrandingProvider extension.
func (s *Server) SetBrandingProvider(b hooks.BrandingProvider) {
	if b == nil {
		b = hooks.CommunityBrandingProvider{}
	}
	s.hooksMu.Lock()
	s.brandingProvider = b
	s.hooksMu.Unlock()
}

// SetPluginLoader mounts an optional PluginLoader authorization hook.
func (s *Server) SetPluginLoader(l hooks.PluginLoader) {
	if l == nil {
		l = hooks.CommunityPluginLoader{}
	}
	s.hooksMu.Lock()
	s.pluginLoader = l
	s.hooksMu.Unlock()
}

// RegisterCommercialModule mounts an optional CommercialModule (e.g. DOOH, AuthWeb) onto the core mux.
func (s *Server) RegisterCommercialModule(m hooks.CommercialModule) {
	if m == nil {
		return
	}
	s.hooksMu.Lock()
	s.commercialModules = append(s.commercialModules, m)
	s.hooksMu.Unlock()
}

// SetOnWorkspaceProvisioned registers a callback invoked when a managed workspace is provisioned.
func (s *Server) SetOnWorkspaceProvisioned(fn func(*db.Workspace)) {
	s.hooksMu.Lock()
	s.onWorkspaceProv = fn
	s.hooksMu.Unlock()
}

func (s *Server) remoteWorkspacePolicy() *hooks.RemoteWorkspacePolicy {
	s.hooksMu.RLock()
	tr := s.tenantResolver
	s.hooksMu.RUnlock()
	p, _ := tr.(*hooks.RemoteWorkspacePolicy)
	return p
}

func (s *Server) checkWorkspaceBillingActive(ctx context.Context, workspaceID string) error {
	s.hooksMu.RLock()
	tr := s.tenantResolver
	s.hooksMu.RUnlock()
	if tr == nil {
		return nil
	}
	return tr.CheckBillingActive(ctx, workspaceID)
}

func (s *Server) verifiedDomainWorkspace(r *http.Request) (wsID string, bound bool, invalid bool) {
	domainWS := strings.TrimSpace(r.Header.Get("X-WhySignage-Domain-Workspace"))
	domainSig := strings.TrimSpace(r.Header.Get("X-WhySignage-Domain-Signature"))
	if domainWS == "" && domainSig == "" {
		return "", false, false
	}
	policy := s.remoteWorkspacePolicy()
	if policy == nil || domainWS == "" || domainSig == "" || !policy.VerifyDomainHeader(r.Host, domainWS, domainSig) {
		return "", false, true
	}
	return domainWS, true, false
}

func (s *Server) checkWorkspaceQuota(ctx context.Context, workspaceID, resource string, currentUsage int64) error {
	s.hooksMu.RLock()
	tr := s.tenantResolver
	s.hooksMu.RUnlock()
	if tr == nil {
		return nil
	}
	if err := tr.CheckBillingActive(ctx, workspaceID); err != nil {
		return err
	}
	if resource != "" {
		return tr.CheckQuota(ctx, workspaceID, resource, currentUsage)
	}
	return nil
}

func (s *Server) authorizePlugin(ctx context.Context, workspaceID, pluginID string) error {
	s.hooksMu.RLock()
	pl := s.pluginLoader
	s.hooksMu.RUnlock()
	if pl == nil {
		return nil
	}
	return pl.AuthorizePlugin(ctx, workspaceID, pluginID)
}

// Hub exposes the internal WebSocket hub to background workers.
func (s *Server) Hub() *ws.Hub { return s.hub }

// OpenTunnelDeviceWS bridges an E2E Relay tunnel session into the real-time device WebSocket hub.
func (s *Server) OpenTunnelDeviceWS(ctx context.Context, path string, headers map[string]string, push func(any) error, closeFn func()) (onMsg func([]byte), cleanup func(), statusCode int, errMsg string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, nil, http.StatusBadRequest, err.Error()
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	dev, _, code, msg := s.authenticateDevice(req, false)
	if dev == nil {
		return nil, nil, code, msg
	}
	unreg := s.hub.RegisterVirtualDevice(ctx, dev, push, closeFn)
	return func(raw []byte) {
		var env protocol.WSMessage
		if json.Unmarshal(raw, &env) == nil && env.Type != "" {
			s.hub.HandleDeviceMessage(ctx, dev, env)
		}
	}, unreg, http.StatusSwitchingProtocols, ""
}

// Notifier exposes the multi-channel notification dispatcher to background workers.
func (s *Server) Notifier() *notify.Dispatcher { return s.notifier }

// Handler builds the root http.Handler with all Phase 1 routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /api/v1/capabilities", s.handleCapabilities)
	mux.HandleFunc("GET /api/v1/branding", s.handlePublicBranding)
	mux.HandleFunc("GET /api/v1/sso/providers/public", s.handlePublicSSOProviders)
	mux.HandleFunc("GET /api/v1/public/discovery", s.handlePublicDiscovery)
	mux.HandleFunc("GET /api/v1/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /api/v1/auth/setup", s.handleAuthSetup)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleAuthLogin)
	mux.HandleFunc("GET /api/v1/auth/me", s.requireUser(s.handleAuthMe))
	mux.HandleFunc("POST /internal/workspace-provision", s.handleInternalWorkspaceProvision)

	// Zero-Trust Pairing endpoints
	mux.HandleFunc("POST /api/v1/pair/request", s.handlePairRequest)
	mux.HandleFunc("GET /api/v1/pair/status/{device_id}", s.handlePairStatus)

	// Workspace management
	mux.HandleFunc("GET /api/v1/workspace", s.requireUser(s.handleGetWorkspace))
	mux.HandleFunc("GET /api/v1/workspace/widget-themes", s.requirePermission(rbac.PermWorkspaceManage, s.widgetThemes))
	mux.HandleFunc("PUT /api/v1/workspace/widget-themes", s.requirePermission(rbac.PermWorkspaceManage, s.widgetThemes))
	mux.HandleFunc("PATCH /api/v1/workspace", s.requirePermission(rbac.PermWorkspaceManage, s.handleUpdateWorkspace))
	mux.HandleFunc("POST /api/v1/workspace/pairing-window", s.requirePermission(rbac.PermDevicesApprove, s.handleSetPairingWindow))

	// Devices & Groups & Enrollment Tokens
	mux.HandleFunc("GET /api/v1/devices", s.requirePermission(rbac.PermDevicesRead, s.handleListDevices))
	mux.HandleFunc("POST /api/v1/devices/bulk", s.requirePermission(rbac.PermDevicesWrite, s.handleBulkDevices))
	mux.HandleFunc("POST /api/v1/devices/{id}/approve", s.requirePermission(rbac.PermDevicesApprove, s.handleApproveDevice))
	mux.HandleFunc("POST /api/v1/devices/{id}/revoke", s.requirePermission(rbac.PermDevicesApprove, s.handleRevokeDevice))
	mux.HandleFunc("PATCH /api/v1/devices/{id}", s.requirePermission(rbac.PermDevicesWrite, s.handlePatchDevice))
	mux.HandleFunc("DELETE /api/v1/devices/{id}", s.requirePermission(rbac.PermDevicesWrite, s.handleDeleteDevice))

	mux.HandleFunc("GET /api/v1/groups", s.requirePermission(rbac.PermDevicesRead, s.handleListGroups))
	mux.HandleFunc("POST /api/v1/groups", s.requirePermission(rbac.PermDevicesWrite, s.handleCreateGroup))
	mux.HandleFunc("PATCH /api/v1/groups/{id}", s.requirePermission(rbac.PermDevicesWrite, s.handleUpdateGroup))
	mux.HandleFunc("DELETE /api/v1/groups/{id}", s.requirePermission(rbac.PermDevicesWrite, s.handleDeleteGroup))

	mux.HandleFunc("GET /api/v1/enrollment-tokens", s.requirePermission(rbac.PermDevicesApprove, s.handleListEnrollmentTokens))
	mux.HandleFunc("POST /api/v1/enrollment-tokens", s.requirePermission(rbac.PermDevicesApprove, s.handleCreateEnrollmentToken))
	mux.HandleFunc("DELETE /api/v1/enrollment-tokens/{id}", s.requirePermission(rbac.PermDevicesApprove, s.handleDeleteEnrollmentToken))

	// Media CAS
	mux.HandleFunc("GET /api/v1/media", s.requirePermission(rbac.PermMediaRead, s.handleListMedia))
	s.registerStockLibrary(mux)
	mux.HandleFunc("POST /api/v1/media", s.requirePermission(rbac.PermMediaWrite, s.handleUploadMedia))
	mux.HandleFunc("PATCH /api/v1/media/{id}", s.requirePermission(rbac.PermMediaWrite, s.handleUpdateMedia))
	mux.HandleFunc("PATCH /api/v1/media/{id}/approval", s.requirePermission(rbac.PermApprovalsReview, s.handleUpdateMediaApproval))
	mux.HandleFunc("GET /api/v1/media/{id}/content", s.requireBrowserRead(s.handleMediaContent, rbac.PermMediaRead))
	mux.HandleFunc("GET /api/v1/media/{id}/thumbnail", s.requireBrowserRead(s.handleMediaThumbnail, rbac.PermMediaRead))
	mux.HandleFunc("DELETE /api/v1/media/{id}", s.requirePermission(rbac.PermMediaWrite, s.handleDeleteMedia))

	// Templates & Playlists & Publish
	mux.HandleFunc("GET /api/v1/templates", s.requirePermission(rbac.PermTemplatesRead, s.handleListTemplates))
	mux.HandleFunc("POST /api/v1/templates", s.requirePermission(rbac.PermTemplatesWrite, s.handleCreateTemplate))
	mux.HandleFunc("GET /api/v1/templates/{id}", s.requirePermission(rbac.PermTemplatesRead, s.handleGetTemplate))
	mux.HandleFunc("PUT /api/v1/templates/{id}", s.requirePermission(rbac.PermTemplatesWrite, s.handleUpdateTemplate))
	mux.HandleFunc("DELETE /api/v1/templates/{id}", s.requirePermission(rbac.PermTemplatesWrite, s.handleDeleteTemplate))

	mux.HandleFunc("GET /api/v1/playlists", s.requirePermission(rbac.PermPlaylistsRead, s.handleListPlaylists))
	mux.HandleFunc("POST /api/v1/playlists", s.requirePermission(rbac.PermPlaylistsWrite, s.handleCreatePlaylist))
	mux.HandleFunc("GET /api/v1/playlists/{id}", s.requirePermission(rbac.PermPlaylistsRead, s.handleGetPlaylist))
	mux.HandleFunc("PUT /api/v1/playlists/{id}", s.requirePermission(rbac.PermPlaylistsWrite, s.handleUpdatePlaylist))
	mux.HandleFunc("DELETE /api/v1/playlists/{id}", s.requirePermission(rbac.PermPlaylistsWrite, s.handleDeletePlaylist))

	mux.HandleFunc("POST /api/v1/publish", s.requirePermission(rbac.PermTemplatesWrite, s.handlePublish))
	mux.HandleFunc("GET /api/v1/audit-logs", s.requirePermission(rbac.PermAnalyticsRead, s.handleListAuditLogs))

	// Phase 2 routes (RBAC, Approvals, Timed Overrides, Fleet Map, Analytics, Plugin Store, OTA)
	s.registerPhase2Routes(mux)
	s.registerPhase3Routes(mux)
	s.registerPhase4Routes(mux)
	s.registerV12Routes(mux)
	s.registerMatchdayRoutes(mux)
	s.registerV13Routes(mux)
	s.registerV14Routes(mux)
	s.registerV15Routes(mux)
	s.registerV222Routes(mux)
	s.registerV223Routes(mux)
	s.registerV227AgenticRoutes(mux)
	s.registerV229AudioRoutes(mux)
	s.registerV230PQCRoutes(mux)
	s.registerV231CapabilitiesRoutes(mux)
	s.registerV232QueueRoutes(mux)
	s.registerV233MenuRoutes(mux)
	s.registerV234QRRoutes(mux)
	s.registerV235WeatherRoutes(mux)
	s.registerV236AirportRoutes(mux)
	s.registerV237AIRoutes(mux)
	s.registerV238OpsRoutes(mux)
	s.registerV239TrainRoutes(mux)
	s.registerV240QueueBookingRoutes(mux)
	s.registerV241AdvancedRoutes(mux)
	s.registerV242QRSecurityRoutes(mux)
	s.registerV249AuthMFARoutes(mux)
	s.registerV250AuthRecoveryRoutes(mux)
	s.registerV252SmartUpdatesRoutes(mux)
	s.registerV253Routes(mux)
	s.registerV254AgentSecurityRoutes(mux)
	s.registerBrowserSessionRoutes(mux)

	// Authenticated Device endpoints
	mux.HandleFunc("GET /api/v1/device/manifest", s.requireDevice(false, s.handleDeviceManifest))
	mux.HandleFunc("GET /api/v1/device/blobs/{sha256}", s.requireDevice(false, s.handleDeviceBlob))
	mux.HandleFunc("POST /api/v1/device/tamper-alert", s.requireDevice(false, s.handleDeviceTamperAlert))
	mux.HandleFunc("GET /api/v1/sdk/whysignage-sdk.js", s.handleServeSDKJS)
	mux.HandleFunc("GET /api/v1/device/sdk/whysignage-sdk.js", s.handleServeSDKJS)

	// WebSockets
	mux.HandleFunc("GET /api/v1/ws/device", s.requireDevice(false, s.handleDeviceWS))
	mux.HandleFunc("GET /api/v1/ws/dashboard", s.requireDashboardBrowserSession)

	// Optional Open-Core commercial hooks & modules
	s.hooksMu.RLock()
	authP := s.authProvider
	tenantR := s.tenantResolver
	brandingP := s.brandingProvider
	modules := append([]hooks.CommercialModule(nil), s.commercialModules...)
	s.hooksMu.RUnlock()
	if authP != nil {
		authP.RegisterRoutes(mux)
	}
	if tenantR != nil {
		tenantR.RegisterRoutes(mux)
	}
	if brandingP != nil {
		brandingP.RegisterRoutes(mux)
	}
	for _, m := range modules {
		if m != nil {
			m.RegisterRoutes(mux)
		}
	}

	// Embedded Web Dashboard SPA
	mux.Handle("/", webui.Handler())

	return s.withTorGuard(s.withSecurityHeaders(s.withCORS(s.withAgentHardDenylist(mux))))
}

func (s *Server) isTorBlockEnabled() bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("TOR_BLOCK_ENABLED")))
	if raw == "false" || raw == "0" || raw == "off" {
		return false
	}
	if raw == "true" || raw == "1" || raw == "on" {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("BLOCK_TOR")), "true") {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("WHYSIGNAGE_DEPLOYMENT_MODE")), "cloud")
}

func (s *Server) isDisposableEmailBlockEnabled() bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("DISPOSABLE_EMAIL_BLOCK_ENABLED")))
	if raw == "false" || raw == "0" || raw == "off" {
		return false
	}
	if raw == "true" || raw == "1" || raw == "on" {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("BLOCK_DISPOSABLE_EMAIL")), "true") {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("WHYSIGNAGE_DEPLOYMENT_MODE")), "cloud")
}

// StartSecurityGuards launches background Tor exit feed & disposable email feed sync when active.
func (s *Server) StartSecurityGuards(ctx context.Context) {
	if s == nil {
		return
	}
	if s.isTorBlockEnabled() && s.torGuard != nil {
		s.torGuard.Start(ctx)
	}
	if s.isDisposableEmailBlockEnabled() && s.disposableGuard != nil {
		s.disposableGuard.Start(ctx)
	}
}

// SetTorGuard overrides the TorGuard instance (intended for tests or custom feed configuration).
func (s *Server) SetTorGuard(g *netguard.TorGuard) {
	s.hooksMu.Lock()
	s.torGuard = g
	s.hooksMu.Unlock()
}

// SetDisposableEmailGuard overrides the DisposableEmailGuard instance (intended for tests).
func (s *Server) SetDisposableEmailGuard(g *netguard.DisposableEmailGuard) {
	s.hooksMu.Lock()
	s.disposableGuard = g
	s.hooksMu.Unlock()
}

func (s *Server) withTorGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.isTorBlockEnabled() {
			s.hooksMu.RLock()
			tg := s.torGuard
			s.hooksMu.RUnlock()
			if tg != nil {
				tg.Wrap(next).ServeHTTP(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "whysignage-server",
	})
}

func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	_, domainBound, domainInvalid := s.verifiedDomainWorkspace(r)
	if domainInvalid {
		writeError(w, http.StatusForbidden, "invalid domain workspace signature")
		return
	}
	s.hooksMu.RLock()
	authP := s.authProvider
	tenantR := s.tenantResolver
	brandingP := s.brandingProvider
	pluginL := s.pluginLoader
	modules := append([]hooks.CommercialModule(nil), s.commercialModules...)
	s.hooksMu.RUnlock()

	edition := "community"
	var features []string
	if _, ok := tenantR.(hooks.CommunityTenantResolver); !ok && tenantR != nil {
		edition = "enterprise"
		features = append(features, "quotas", "billing")
		if _, remote := tenantR.(*hooks.RemoteWorkspacePolicy); !remote {
			features = append(features, "multi_tenant")
		} else if !domainBound {
			features = append(features, "managed_billing")
		}
	}
	if _, ok := authP.(hooks.CommunityAuthProvider); !ok && authP != nil {
		edition = "enterprise"
		features = append(features, "sso")
	}
	if _, ok := brandingP.(hooks.CommunityBrandingProvider); !ok && brandingP != nil {
		edition = "enterprise"
		features = append(features, "white_label")
		if _, remote := brandingP.(*hooks.RemoteWorkspacePolicy); remote && !domainBound {
			features = append(features, "managed_branding")
		}
	}
	if _, ok := pluginL.(hooks.CommunityPluginLoader); !ok && pluginL != nil {
		features = append(features, "commercial_plugins")
	}
	for _, m := range modules {
		if m != nil {
			features = append(features, m.Features()...)
		}
	}
	if features == nil {
		features = []string{}
	}
	writeJSON(w, http.StatusOK, hooks.Capabilities{
		Edition:  edition,
		Features: features,
	})
}

func (s *Server) handlePublicBranding(w http.ResponseWriter, r *http.Request) {
	domainWS, bound, invalid := s.verifiedDomainWorkspace(r)
	if invalid {
		writeError(w, http.StatusForbidden, "invalid domain workspace signature")
		return
	}
	wsID := strings.TrimSpace(r.URL.Query().Get("workspace_id"))
	if bound {
		wsID = domainWS
	}
	if wsID == "" {
		wsID = "ws-default"
	}
	domain := strings.TrimSpace(r.URL.Query().Get("domain"))
	if domain == "" {
		domain = r.Host
	}
	s.hooksMu.RLock()
	bp := s.brandingProvider
	s.hooksMu.RUnlock()
	if bp == nil {
		bp = hooks.CommunityBrandingProvider{}
	}
	info, err := bp.ResolveBranding(r.Context(), wsID, domain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handlePublicSSOProviders(w http.ResponseWriter, r *http.Request) {
	wsID := strings.TrimSpace(r.URL.Query().Get("workspace_id"))
	if wsID == "" {
		wsID = "ws-default"
	}
	s.hooksMu.RLock()
	ap := s.authProvider
	s.hooksMu.RUnlock()
	if ap == nil {
		ap = hooks.CommunityAuthProvider{}
	}
	providers, err := ap.ListPublicProviders(r.Context(), wsID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if providers == nil {
		providers = []hooks.PublicAuthProvider{}
	}
	writeJSON(w, http.StatusOK, providers)
}

func (s *Server) handlePublicDiscovery(w http.ResponseWriter, r *http.Request) {
	if !s.pairLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	serverID := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("server_id")))
	if serverID == "" {
		writeError(w, http.StatusNotFound, "server not found")
		return
	}
	matched, err := s.repo.HasWorkspaceServerID(r.Context(), serverID)
	if err != nil || !matched {
		writeError(w, http.StatusNotFound, "server not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"matched":   true,
		"server_id": serverID,
		"service":   "whysignage-server",
	})
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	domainWS, bound, invalid := s.verifiedDomainWorkspace(r)
	if invalid {
		writeError(w, http.StatusForbidden, "invalid domain workspace signature")
		return
	}
	count, err := s.repo.CountUsers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	targetWSID := domainWS
	if !bound {
		if ws, wErr := s.repo.GetDefaultWorkspace(r.Context()); wErr == nil && ws != nil {
			targetWSID = ws.ID
		}
	}
	isSharedCloudHost := s.remoteWorkspacePolicy() != nil && !bound
	allowPasswordReset := false
	allowUserRegistration := false
	smtpOK := false
	if count > 0 && targetWSID != "" {
		pol, pErr := s.repo.GetWorkspaceAuthPolicy(r.Context(), targetWSID)
		_, _, smtpOK = s.resolveWorkspaceAuthSMTP(r.Context(), targetWSID)
		if pErr == nil && pol != nil {
			allowPasswordReset = pol.AllowPasswordReset && smtpOK
			allowUserRegistration = !isSharedCloudHost && pol.AllowUserRegistration && smtpOK
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"needs_setup":             count == 0,
		"domain_bound":            bound,
		"smtp_configured":         smtpOK,
		"allow_password_reset":    allowPasswordReset,
		"allow_user_registration": allowUserRegistration,
	})
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	count, err := s.repo.CountUsers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if count > 0 {
		writeError(w, http.StatusConflict, "setup already completed")
		return
	}
	var req struct {
		Email         string `json:"email"`
		Name          string `json:"name"`
		Password      string `json:"password"`
		WorkspaceName string `json:"workspace_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Email) == "" || len(req.Password) < 8 {
		writeError(w, http.StatusBadRequest, "valid email and password (>=8 chars) required")
		return
	}

	wsModel, err := s.repo.EnsureDefaultWorkspace(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if strings.TrimSpace(req.WorkspaceName) != "" {
		_ = s.repo.UpdateWorkspace(r.Context(), wsModel.ID, req.WorkspaceName, wsModel.UIMode, wsModel.DefaultLocale, wsModel.MaxPendingDevices)
	}

	hash, err := wscrypto.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Admin"
	}
	u := &db.User{
		WorkspaceID:  wsModel.ID,
		Email:        strings.ToLower(strings.TrimSpace(req.Email)),
		Name:         name,
		PasswordHash: hash,
		Role:         "super_admin",
		Locale:       wsModel.DefaultLocale,
	}
	if err := s.repo.CreateUser(r.Context(), u); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	token, err := s.signJWT(u)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: wsModel.ID,
		ActorID:     u.ID,
		Action:      "ADMIN_INITIALIZED",
		TargetType:  "user",
		TargetID:    u.ID,
	})
	writeJSON(w, http.StatusCreated, map[string]any{"token": token, "user": u})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	domainWS, bound, invalid := s.verifiedDomainWorkspace(r)
	if invalid {
		writeError(w, http.StatusForbidden, "invalid domain workspace signature")
		return
	}
	if s.loginLimiter != nil && !s.loginLimiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts, retry later")
		return
	}
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	u, err := s.repo.GetUserByEmail(r.Context(), strings.ToLower(strings.TrimSpace(req.Email)))
	if err != nil || !wscrypto.VerifyPassword(req.Password, u.PasswordHash) || (bound && u.WorkspaceID != domainWS) {
		wsID := "ws-default"
		targetID := strings.ToLower(strings.TrimSpace(req.Email))
		if u != nil && u.WorkspaceID != "" {
			wsID = u.WorkspaceID
			targetID = u.ID
		}
		_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
			WorkspaceID: wsID,
			ActorID:     targetID,
			Action:      "AUTH_LOGIN_FAILED",
			TargetType:  "user",
			TargetID:    targetID,
			Severity:    "warning",
			DetailsJSON: fmt.Sprintf(`{"ip":%q}`, clientIP(r)),
		})
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if u.ApprovalStatus == "pending" {
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error": "Il tuo account è in attesa di approvazione da parte dell'amministratore.",
			"code":  "user_pending_approval",
		})
		return
	}
	if u.ApprovalStatus == "rejected" {
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error": "La richiesta di registrazione per questo account non è stata approvata.",
			"code":  "user_registration_rejected",
		})
		return
	}
	if handled := s.maybeRespondLoginMFA(w, r, u); handled {
		return
	}
	token, err := s.signJWT(u)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: u.WorkspaceID,
		ActorID:     u.ID,
		Action:      "USER_LOGIN",
		TargetType:  "user",
		TargetID:    u.ID,
	})
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "user": u})
}

func validProvisionEmail(email string) bool {
	if len(email) < 3 || len(email) > 254 || strings.ContainsFunc(email, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return false
	}
	at := strings.IndexByte(email, '@')
	if at <= 0 || at >= len(email)-3 || strings.IndexByte(email[at+1:], '@') >= 0 {
		return false
	}
	domain := email[at+1:]
	return strings.Contains(domain, ".") && !strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".")
}

func validProvisionText(value string, minRunes, maxRunes int) bool {
	count := utf8.RuneCountInString(value)
	return count >= minRunes && count <= maxRunes && !strings.ContainsFunc(value, unicode.IsControl)
}

func (s *Server) handleInternalWorkspaceProvision(w http.ResponseWriter, r *http.Request) {
	policy := s.remoteWorkspacePolicy()
	authHdr := r.Header.Get("Authorization")
	serviceToken := strings.TrimPrefix(authHdr, "Bearer ")
	provisionSecret := strings.TrimSpace(os.Getenv("WORKSPACE_PROVISION_SECRET"))
	authorized := false
	if policy != nil && strings.HasPrefix(authHdr, "Bearer ") {
		if provisionSecret != "" {
			authorized = len(provisionSecret) >= 32 && subtle.ConstantTimeCompare([]byte(serviceToken), []byte(provisionSecret)) == 1
		} else {
			authorized = policy.VerifyServiceSecret(serviceToken)
		}
	}
	if !authorized {
		http.NotFound(w, r)
		return
	}
	var req struct {
		Email         string `json:"email"`
		Name          string `json:"name"`
		WorkspaceName string `json:"workspace_name"`
		Password      string `json:"password"`
		Locale        string `json:"locale"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid provisioning payload")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	name := strings.TrimSpace(req.Name)
	wsName := strings.TrimSpace(req.WorkspaceName)
	if !validProvisionEmail(email) || !validProvisionText(name, 1, 80) || !validProvisionText(wsName, 1, 80) || len(req.Password) < 8 || len(req.Password) > 1024 {
		writeError(w, http.StatusBadRequest, "valid email, name, workspace_name and password (>=8 chars) required")
		return
	}
	locale := "it"
	if strings.TrimSpace(req.Locale) != "" {
		normLoc, ok := normalizeSupportedLocale(req.Locale)
		if !ok {
			writeError(w, http.StatusBadRequest, "locale must be one of: "+supportedLocalesList)
			return
		}
		locale = normLoc
	}
	if s.isDisposableEmailBlockEnabled() {
		s.hooksMu.RLock()
		dg := s.disposableGuard
		s.hooksMu.RUnlock()
		if dg != nil {
			if err := dg.ValidateEmail(r.Context(), email, locale); err != nil {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]string{
					"error": err.Error(),
					"code":  "disposable_email_not_allowed",
				})
				return
			}
		}
	}
	if existing, err := s.repo.GetUserByEmail(r.Context(), email); err == nil && existing != nil {
		writeError(w, http.StatusConflict, "email already registered")
		return
	}
	ws, err := s.repo.CreateWorkspace(r.Context(), wsName, locale)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	roleObj, err := s.repo.GetRoleBySlug(r.Context(), ws.ID, "admin")
	if err != nil || roleObj == nil {
		_ = s.repo.DeleteWorkspace(r.Context(), ws.ID)
		writeError(w, http.StatusInternalServerError, "admin role unavailable")
		return
	}
	hash, err := wscrypto.HashPassword(req.Password)
	if err != nil {
		_ = s.repo.DeleteWorkspace(r.Context(), ws.ID)
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := &db.User{
		WorkspaceID:  ws.ID,
		Email:        email,
		Name:         name,
		PasswordHash: hash,
		Role:         "admin",
		RoleID:       roleObj.ID,
		Locale:       locale,
	}
	if err := s.repo.CreateUser(r.Context(), u); err != nil {
		_ = s.repo.DeleteWorkspace(r.Context(), ws.ID)
		writeError(w, http.StatusConflict, "email already registered")
		return
	}
	token, err := s.signJWT(u)
	if err != nil {
		_ = s.repo.DeleteWorkspace(r.Context(), ws.ID)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: ws.ID,
		ActorID:     u.ID,
		Action:      "WORKSPACE_PROVISIONED",
		TargetType:  "workspace",
		TargetID:    ws.ID,
	})
	s.hooksMu.RLock()
	provCB := s.onWorkspaceProv
	s.hooksMu.RUnlock()
	if provCB != nil {
		provCB(ws)
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"workspace_id": ws.ID,
		"server_id":    ws.ServerID,
		"token":        token,
		"user":         u,
	})
}

func (s *Server) handlePairRequest(w http.ResponseWriter, r *http.Request) {
	var req protocol.PairRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid pairing payload")
		return
	}
	resp, dev, err := s.pairing.HandlePairRequest(r.Context(), clientIP(r), req)
	if err != nil {
		if errors.Is(err, pairing.ErrRateLimited) {
			retryAfterSec := 15
			var rlErr *pairing.RateLimitError
			if errors.As(err, &rlErr) && rlErr.RetryAfter > 0 {
				retryAfterSec = max(1, int(math.Ceil(rlErr.RetryAfter.Seconds())))
			}
			w.Header().Set("Retry-After", strconv.Itoa(retryAfterSec))
			writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if dev != nil {
		s.hub.BroadcastWorkspace(dev.WorkspaceID, "device_pending", dev)
	}
	writeJSON(w, http.StatusAccepted, resp)
}

func (s *Server) handlePairStatus(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("device_id")
	tsRaw := r.Header.Get("X-Device-Timestamp")
	sigB64 := r.Header.Get("X-Device-Signature")
	decoyPending := func() {
		writeJSON(w, http.StatusOK, protocol.PairStatusResponse{
			Status:   "pending",
			DeviceID: deviceID,
		})
	}
	dev, err := s.repo.GetDevice(r.Context(), deviceID)
	if err != nil {
		// Zero-Information Disclosure: unknown/decoy device IDs look pending without leaking workspace existence.
		decoyPending()
		return
	}

	ts, err := wscrypto.ParseTimestampHeader(tsRaw)
	if err != nil {
		decoyPending()
		return
	}
	pubBytes, err := wscrypto.DecodeBase64(dev.PubEd25519)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		decoyPending()
		return
	}
	if err := wscrypto.VerifyDeviceRequest(ed25519.PublicKey(pubBytes), r.Method, r.URL.Path, ts, nil, sigB64, 5*time.Minute); err != nil {
		decoyPending()
		return
	}

	out := protocol.PairStatusResponse{
		Status:   dev.PairingStatus,
		DeviceID: dev.ID,
	}
	if dev.PairingStatus == "pending" && dev.SAS != "" {
		out.SAS = dev.SAS
	} else if dev.PairingStatus == "approved" {
		wsModel, err := s.repo.GetWorkspaceByID(r.Context(), dev.WorkspaceID)
		if err == nil {
			out.ServerPublicKey = wsModel.ServerPubEd25519
			out.ServerX25519Key = wsModel.ServerPubX25519
			out.CryptoProfile = dev.CryptoProfile
			out.PairingNonce = dev.PairingNonce
			if dev.CryptoProfile == pqc.ProfileHybridV2 {
				_, keyID, kErr := s.repo.EnsureWorkspaceHybridKeys(r.Context(), wsModel, s.kek)
				if kErr == nil {
					out.ServerPubMLDSA65 = wsModel.ServerPubMLDSA65
					out.ServerKeyID = keyID
				}
				if dev.PairingCertV2JSON != "" {
					var certEnv pqc.SignedEnvelopeV2
					if json.Unmarshal([]byte(dev.PairingCertV2JSON), &certEnv) == nil {
						out.PairingCertV2 = &certEnv
					}
				}
				out.KeyRotationCert = parseKeyRotationCert(wsModel.KeyRotationCertJSON)
			}
			out.SAS = dev.SAS
			out.WorkspaceID = wsModel.ID
			out.TemplateID = dev.TemplateID
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) activeWorkspaceID(r *http.Request) string {
	if claims, ok := r.Context().Value(ctxUserClaims).(*UserClaims); ok && claims != nil && claims.WorkspaceID != "" {
		return claims.WorkspaceID
	}
	return "ws-default"
}

func (s *Server) handleGetWorkspace(w http.ResponseWriter, r *http.Request) {
	wsModel, err := s.repo.GetWorkspaceByID(r.Context(), s.activeWorkspaceID(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, wsModel)
}

func (s *Server) handleUpdateWorkspace(w http.ResponseWriter, r *http.Request) {
	wsID := s.activeWorkspaceID(r)
	wsModel, err := s.repo.GetWorkspaceByID(r.Context(), wsID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		Name                string  `json:"name"`
		UIMode              string  `json:"ui_mode"`
		DefaultLocale       string  `json:"default_locale"`
		MaxPendingDevices   int     `json:"max_pending_devices"`
		RetentionDays       int     `json:"retention_days"`
		KioskUnlockPassword *string `json:"kiosk_unlock_password"`
		MapTileURL          *string `json:"map_tile_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.MapTileURL != nil {
		cleanTile := strings.TrimSpace(*req.MapTileURL)
		if cleanTile != "" && !strings.HasPrefix(cleanTile, "http://") && !strings.HasPrefix(cleanTile, "https://") {
			writeError(w, http.StatusBadRequest, "map_tile_url must start with http:// or https://")
			return
		}
		if err := s.repo.SetWorkspaceMapTileURL(r.Context(), wsModel.ID, cleanTile); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if req.Name == "" {
		req.Name = wsModel.Name
	}
	if req.UIMode != "easy" && req.UIMode != "pro" {
		req.UIMode = wsModel.UIMode
	}
	if req.DefaultLocale == "" {
		req.DefaultLocale = wsModel.DefaultLocale
	} else {
		loc, ok := normalizeSupportedLocale(req.DefaultLocale)
		if !ok {
			writeError(w, http.StatusBadRequest, "default_locale must be one of: "+supportedLocalesList)
			return
		}
		req.DefaultLocale = loc
	}
	if req.MaxPendingDevices <= 0 {
		req.MaxPendingDevices = wsModel.MaxPendingDevices
	}
	if req.KioskUnlockPassword != nil {
		rawPw := *req.KioskUnlockPassword
		nextHash := ""
		if strings.TrimSpace(rawPw) != "" {
			if len(rawPw) < 4 {
				writeError(w, http.StatusBadRequest, "kiosk_unlock_password must be at least 4 characters")
				return
			}
			hashed, hashErr := wscrypto.HashKioskPassword(rawPw)
			if hashErr != nil {
				writeError(w, http.StatusInternalServerError, hashErr.Error())
				return
			}
			nextHash = hashed
		}
		if err := s.repo.SetWorkspaceKioskPasswordHash(r.Context(), wsModel.ID, nextHash); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if devs, listErr := s.repo.ListDevices(r.Context(), wsModel.ID); listErr == nil {
			for _, d := range devs {
				if d.PairingStatus == "approved" {
					s.hub.SendToDevice(d.ID, "manifest_update", map[string]any{"reason": "kiosk_password_updated"})
				}
			}
		}
		if claims, ok := r.Context().Value(ctxUserClaims).(*UserClaims); ok && claims != nil {
			_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
				WorkspaceID: wsModel.ID,
				ActorID:     claims.UserID,
				Action:      "WORKSPACE_KIOSK_PASSWORD_UPDATED",
				TargetType:  "workspace",
				TargetID:    wsModel.ID,
				Severity:    "info",
				DetailsJSON: fmt.Sprintf(`{"kiosk_password_set":%v}`, nextHash != ""),
			})
		}
	}
	if err := s.repo.UpdateWorkspace(r.Context(), wsModel.ID, req.Name, req.UIMode, req.DefaultLocale, req.MaxPendingDevices); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.RetentionDays > 0 {
		if err := s.repo.SetWorkspaceRetentionDays(r.Context(), wsModel.ID, req.RetentionDays); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	updated, _ := s.repo.GetWorkspaceByID(r.Context(), wsModel.ID)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleSetPairingWindow(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	wsModel, err := s.repo.GetWorkspaceByID(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		OpenMinutes int `json:"open_minutes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	until := ""
	if req.OpenMinutes > 0 {
		if req.OpenMinutes > 1440 {
			req.OpenMinutes = 1440
		}
		until = time.Now().UTC().Add(time.Duration(req.OpenMinutes) * time.Minute).Format(time.RFC3339)
	}
	if err := s.repo.SetPairingWindow(r.Context(), wsModel.ID, until); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: wsModel.ID,
		ActorID:     claims.UserID,
		Action:      "PAIRING_WINDOW_UPDATED",
		TargetType:  "workspace",
		TargetID:    wsModel.ID,
		DetailsJSON: fmt.Sprintf(`{"open_minutes":%d,"until":%q}`, req.OpenMinutes, until),
	})
	updated, _ := s.repo.GetWorkspaceByID(r.Context(), wsModel.ID)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	devs, err := s.repo.ListDevices(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	allowedGroups := s.resolveUserAllowedGroups(r.Context(), r, claims)
	if len(allowedGroups) > 0 {
		filtered := make([]db.Device, 0, len(devs))
		for _, d := range devs {
			if canAccessDeviceGroup(allowedGroups, d.GroupID) {
				filtered = append(filtered, d)
			}
		}
		devs = filtered
	}
	if devs == nil {
		devs = []db.Device{}
	}
	writeJSON(w, http.StatusOK, devs)
}

func (s *Server) handleApproveDevice(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existingDev, err := s.repo.GetDevice(r.Context(), id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existingDev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req protocol.ApproveDeviceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	defer s.pairing.LockActivation()()
	approvedCount, err := s.repo.CountApprovedDevices(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not count approved screens")
		return
	}
	if err := s.checkWorkspaceQuota(r.Context(), claims.WorkspaceID, "devices", int64(approvedCount)); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	dev, err := s.pairing.ApproveDevice(r.Context(), claims.UserID, id, req)
	if err != nil {
		switch {
		case errors.Is(err, pairing.ErrDeviceNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, pairing.ErrInvalidCode):
			writeError(w, http.StatusForbidden, err.Error())
		default:
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	s.hub.BroadcastWorkspace(dev.WorkspaceID, "device_approved", dev)
	writeJSON(w, http.StatusOK, dev)
}

func (s *Server) handleRevokeDevice(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existingDev, err := s.repo.GetDevice(r.Context(), id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existingDev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if !canAccessDeviceGroup(s.resolveUserAllowedGroups(r.Context(), r, claims), existingDev.GroupID) {
		writeError(w, http.StatusForbidden, "forbidden device group")
		return
	}
	if err := s.pairing.RevokeDevice(r.Context(), claims.UserID, id); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	s.hub.KickDevice(id)
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "device_revoked", map[string]string{"device_id": id})
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (s *Server) handlePatchDevice(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetDevice(r.Context(), id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	allowedGroups := s.resolveUserAllowedGroups(r.Context(), r, claims)
	if !canAccessDeviceGroup(allowedGroups, existing.GroupID) {
		writeError(w, http.StatusForbidden, "device outside role allowed_group_ids scope")
		return
	}
	var req struct {
		Name             *string   `json:"name"`
		GroupID          *string   `json:"group_id"`
		TemplateID       *string   `json:"template_id"`
		AssignmentLocked *bool     `json:"assignment_locked"`
		Tags             *[]string `json:"tags"`
		DeviceMode       *string   `json:"device_mode"`
		BillingProfile   *string   `json:"billing_profile"`
		AudioProfileID   *string   `json:"audio_profile_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.GroupID != nil && !canAccessDeviceGroup(allowedGroups, *req.GroupID) {
		writeError(w, http.StatusForbidden, "target group outside role allowed_group_ids scope")
		return
	}
	if req.TemplateID != nil && !s.workspaceTemplateAllowed(r.Context(), claims.WorkspaceID, *req.TemplateID) {
		writeError(w, http.StatusBadRequest, "invalid template reference")
		return
	}
	if req.GroupID != nil && *req.GroupID != "" {
		g, err := s.repo.GetGroup(r.Context(), *req.GroupID)
		if err != nil || g.WorkspaceID != claims.WorkspaceID {
			writeError(w, http.StatusBadRequest, "invalid group reference")
			return
		}
	}
	effectiveLocked := existing.AssignmentLocked
	if req.AssignmentLocked != nil {
		effectiveLocked = *req.AssignmentLocked
	}
	if existing.AssignmentLocked && effectiveLocked && req.TemplateID != nil && *req.TemplateID != existing.TemplateID {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":     "device template/videowall assignment is locked",
			"device_id": id,
		})
		return
	}
	if req.AssignmentLocked != nil {
		if err := s.repo.SetDeviceAssignmentLock(r.Context(), id, *req.AssignmentLocked); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	name := existing.Name
	groupID := existing.GroupID
	templateID := existing.TemplateID
	if req.Name != nil {
		name = *req.Name
	}
	if req.GroupID != nil {
		groupID = *req.GroupID
	}
	if req.TemplateID != nil {
		templateID = *req.TemplateID
	}
	if err := s.repo.UpdateDeviceAssignment(r.Context(), id, name, groupID, templateID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.Tags != nil {
		if _, tErr := s.repo.UpdateDeviceTags(r.Context(), id, *req.Tags); tErr != nil {
			writeError(w, http.StatusInternalServerError, tErr.Error())
			return
		}
	}
	if req.DeviceMode != nil || req.BillingProfile != nil || req.AudioProfileID != nil {
		nextMode := existing.DeviceMode
		if req.DeviceMode != nil {
			nextMode = *req.DeviceMode
		}
		nextBilling := existing.BillingProfile
		if req.BillingProfile != nil {
			nextBilling = *req.BillingProfile
		} else if req.DeviceMode != nil {
			nextBilling = ""
		}
		nextAudioProfileID := existing.AudioProfileID
		if req.AudioProfileID != nil {
			nextAudioProfileID = *req.AudioProfileID
		}
		if aErr := s.repo.UpdateDeviceAudioFields(r.Context(), id, nextMode, nextBilling, nextAudioProfileID); aErr != nil {
			writeError(w, http.StatusInternalServerError, aErr.Error())
			return
		}
	}
	s.hub.SendToDevice(id, "manifest_update", map[string]string{"template_id": templateID, "group_id": groupID})
	dev, _ := s.repo.GetDevice(r.Context(), id)
	writeJSON(w, http.StatusOK, dev)
}

func (s *Server) handleDeleteDevice(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetDevice(r.Context(), id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	allowedGroups := s.resolveUserAllowedGroups(r.Context(), r, claims)
	if !canAccessDeviceGroup(allowedGroups, existing.GroupID) {
		writeError(w, http.StatusForbidden, "device outside role allowed_group_ids scope")
		return
	}
	s.hub.KickDevice(id)
	if err := s.repo.DeleteDevice(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "DEVICE_DELETED",
		TargetType:  "device",
		TargetID:    id,
		DetailsJSON: fmt.Sprintf(`{"name":%q}`, existing.Name),
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleBulkDevices(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		DeviceIDs  []string `json:"device_ids"`
		Action     string   `json:"action"`
		TemplateID string   `json:"template_id"`
		GroupID    string   `json:"group_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if len(req.DeviceIDs) == 0 {
		writeError(w, http.StatusBadRequest, "device_ids must not be empty")
		return
	}
	switch req.Action {
	case "assign_template", "assign_group", "display_on", "display_off", "check_ota", "reload_manifest", "reboot":
	default:
		writeError(w, http.StatusBadRequest, "unsupported bulk action")
		return
	}
	if req.Action == "check_ota" && !s.userHasPermission(r.Context(), claims, rbac.PermOTAManage) {
		writeError(w, http.StatusForbidden, "missing required permission: "+rbac.PermOTAManage)
		return
	}

	if req.Action == "assign_template" && !s.workspaceTemplateAllowed(r.Context(), claims.WorkspaceID, req.TemplateID) {
		writeError(w, http.StatusBadRequest, "invalid template reference")
		return
	}
	if req.Action == "assign_group" && req.GroupID != "" {
		g, err := s.repo.GetGroup(r.Context(), req.GroupID)
		if err != nil || g.WorkspaceID != claims.WorkspaceID {
			writeError(w, http.StatusBadRequest, "invalid group reference")
			return
		}
	}
	allowedGroups := s.resolveUserAllowedGroups(r.Context(), r, claims)
	if len(allowedGroups) > 0 {
		if req.Action == "assign_group" && !canAccessDeviceGroup(allowedGroups, req.GroupID) {
			writeError(w, http.StatusForbidden, "target group outside role allowed_group_ids scope")
			return
		}
		for _, devID := range req.DeviceIDs {
			devID = strings.TrimSpace(devID)
			if devID == "" {
				continue
			}
			dev, err := s.repo.GetDevice(r.Context(), devID)
			if err == nil && dev.WorkspaceID == claims.WorkspaceID && !canAccessDeviceGroup(allowedGroups, dev.GroupID) {
				writeError(w, http.StatusForbidden, "device outside role allowed_group_ids scope")
				return
			}
		}
	}

	updated := make([]string, 0, len(req.DeviceIDs))
	skippedLocked := make([]string, 0)
	dispatchedWS := 0
	seen := make(map[string]struct{}, len(req.DeviceIDs))

	for _, devID := range req.DeviceIDs {
		devID = strings.TrimSpace(devID)
		if devID == "" {
			continue
		}
		if _, dup := seen[devID]; dup {
			continue
		}
		seen[devID] = struct{}{}

		dev, err := s.repo.GetDevice(r.Context(), devID)
		if err != nil || dev.WorkspaceID != claims.WorkspaceID || dev.PairingStatus != "approved" {
			continue
		}

		switch req.Action {
		case "assign_template":
			if dev.AssignmentLocked {
				skippedLocked = append(skippedLocked, dev.ID)
				continue
			}
			if err := s.repo.PublishDeviceTemplate(r.Context(), claims.WorkspaceID, dev.ID, req.TemplateID); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if s.hub.SendToDevice(dev.ID, "manifest_update", map[string]string{
				"template_id": req.TemplateID,
				"group_id":    dev.GroupID,
			}) {
				dispatchedWS++
			}
			updated = append(updated, dev.ID)
		case "assign_group":
			if err := s.repo.UpdateDeviceAssignment(r.Context(), dev.ID, dev.Name, req.GroupID, dev.TemplateID); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if s.hub.SendToDevice(dev.ID, "manifest_update", map[string]string{
				"template_id": dev.TemplateID,
				"group_id":    req.GroupID,
			}) {
				dispatchedWS++
			}
			updated = append(updated, dev.ID)
		case "display_on", "display_off", "check_ota", "reboot":
			if s.hub.SendToDevice(dev.ID, "command", map[string]string{"action": req.Action}) {
				dispatchedWS++
			}
			updated = append(updated, dev.ID)
		case "reload_manifest":
			if s.hub.SendToDevice(dev.ID, "manifest_update", map[string]string{"reason": "bulk_reload"}) {
				dispatchedWS++
			}
			updated = append(updated, dev.ID)
		}
	}

	detailsRaw, _ := json.Marshal(map[string]any{
		"action":         req.Action,
		"updated_count":  len(updated),
		"skipped_locked": skippedLocked,
		"dispatched_ws":  dispatchedWS,
	})
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "FLEET_BULK_ACTION",
		TargetType:  "fleet",
		TargetID:    req.Action,
		DetailsJSON: string(detailsRaw),
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"action":         req.Action,
		"updated":        updated,
		"skipped_locked": skippedLocked,
		"dispatched_ws":  dispatchedWS,
	})
}

func (s *Server) handleListGroups(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	groups, err := s.repo.ListGroups(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if groups == nil {
		groups = []db.DeviceGroup{}
	}
	writeJSON(w, http.StatusOK, groups)
}

func validateApprovalPolicy(raw string) (string, bool) {
	p := strings.ToLower(strings.TrimSpace(raw))
	if p == "" {
		return "none", true
	}
	switch p {
	case "none", "single", "quorum", "unanimous":
		return p, true
	default:
		return "", false
	}
}

func (s *Server) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		Name                string `json:"name"`
		Description         string `json:"description"`
		KioskUnlockPassword string `json:"kiosk_unlock_password"`
		ApprovalPolicy      string `json:"approval_policy"`
		RequiredApprovals   int    `json:"required_approvals"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "group name required")
		return
	}
	policy, ok := validateApprovalPolicy(req.ApprovalPolicy)
	if !ok {
		writeError(w, http.StatusBadRequest, "approval_policy must be none, single, quorum, or unanimous")
		return
	}
	reqApprovals := req.RequiredApprovals
	if reqApprovals < 1 {
		reqApprovals = 1
	}
	if (policy == "quorum" || policy == "unanimous") && reqApprovals < 2 {
		reqApprovals = 2
	}
	kioskHash := ""
	if strings.TrimSpace(req.KioskUnlockPassword) != "" {
		if len(req.KioskUnlockPassword) < 4 {
			writeError(w, http.StatusBadRequest, "kiosk_unlock_password must be at least 4 characters")
			return
		}
		hashed, hashErr := wscrypto.HashKioskPassword(req.KioskUnlockPassword)
		if hashErr != nil {
			writeError(w, http.StatusInternalServerError, hashErr.Error())
			return
		}
		kioskHash = hashed
	}
	g := &db.DeviceGroup{
		WorkspaceID:             claims.WorkspaceID,
		Name:                    strings.TrimSpace(req.Name),
		Description:             req.Description,
		KioskUnlockPasswordHash: kioskHash,
		ApprovalPolicy:          policy,
		RequiredApprovals:       reqApprovals,
	}
	if err := s.repo.CreateGroup(r.Context(), g); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, g)
}

func (s *Server) handleUpdateGroup(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetGroup(r.Context(), id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "group not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	var req struct {
		Name                *string `json:"name"`
		Description         *string `json:"description"`
		KioskUnlockPassword *string `json:"kiosk_unlock_password"`
		ApprovalPolicy      *string `json:"approval_policy"`
		RequiredApprovals   *int    `json:"required_approvals"`
		AudioProfileID      *string `json:"audio_profile_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	name := existing.Name
	desc := existing.Description
	kioskHash := existing.KioskUnlockPasswordHash
	approvalPolicy := existing.ApprovalPolicy
	requiredApprovals := existing.RequiredApprovals
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		desc = *req.Description
	}
	if req.ApprovalPolicy != nil {
		p, ok := validateApprovalPolicy(*req.ApprovalPolicy)
		if !ok {
			writeError(w, http.StatusBadRequest, "approval_policy must be none, single, quorum, or unanimous")
			return
		}
		approvalPolicy = p
	}
	if req.RequiredApprovals != nil {
		requiredApprovals = *req.RequiredApprovals
	}
	if requiredApprovals < 1 {
		requiredApprovals = 1
	}
	if (approvalPolicy == "quorum" || approvalPolicy == "unanimous") && requiredApprovals < 2 {
		requiredApprovals = 2
	}
	if req.KioskUnlockPassword != nil {
		rawPw := *req.KioskUnlockPassword
		if strings.TrimSpace(rawPw) == "" {
			kioskHash = ""
		} else if len(rawPw) < 4 {
			writeError(w, http.StatusBadRequest, "kiosk_unlock_password must be at least 4 characters")
			return
		} else {
			hashed, hashErr := wscrypto.HashKioskPassword(rawPw)
			if hashErr != nil {
				writeError(w, http.StatusInternalServerError, hashErr.Error())
				return
			}
			kioskHash = hashed
		}
	}
	if err := s.repo.UpdateGroup(r.Context(), id, name, desc, kioskHash); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.repo.UpdateGroupGovernance(r.Context(), id, approvalPolicy, requiredApprovals); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.AudioProfileID != nil {
		if err := s.repo.UpdateGroupAudioProfile(r.Context(), id, *req.AudioProfileID); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if req.KioskUnlockPassword != nil || req.AudioProfileID != nil {
		if devs, listErr := s.repo.ListDevices(r.Context(), claims.WorkspaceID); listErr == nil {
			for _, d := range devs {
				if d.PairingStatus == "approved" && d.GroupID == id {
					s.hub.SendToDevice(d.ID, "manifest_update", map[string]any{"reason": "group_config_updated"})
				}
			}
		}
	}
	updated, _ := s.repo.GetGroup(r.Context(), id)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetGroup(r.Context(), id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "group not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	roles, err := s.repo.ListRoles(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot check group references")
		return
	}
	for _, role := range roles {
		if slices.Contains(role.AllowedGroupIDs, id) {
			writeError(w, http.StatusConflict, "group referenced by a role; update or remove the role first")
			return
		}
	}
	var affectedIDs []string
	if devs, listErr := s.repo.ListDevices(r.Context(), claims.WorkspaceID); listErr == nil {
		for _, d := range devs {
			if d.PairingStatus == "approved" && d.GroupID == id {
				affectedIDs = append(affectedIDs, d.ID)
			}
		}
	}
	if err := s.repo.DeleteGroup(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, devID := range affectedIDs {
		s.hub.SendToDevice(devID, "manifest_update", map[string]any{"reason": "kiosk_password_updated"})
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListEnrollmentTokens(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	items, err := s.repo.ListEnrollmentTokens(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []db.EnrollmentToken{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateEnrollmentToken(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		TargetGroupID         string `json:"target_group_id"`
		MaxUses               int    `json:"max_uses"`
		TTLMinutes            int    `json:"ttl_minutes"`
		RequireManualApproval bool   `json:"require_manual_approval"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.MaxUses <= 0 {
		req.MaxUses = 10
	}
	if req.TTLMinutes <= 0 {
		req.TTLMinutes = 30
	}
	rawToken, err := wscrypto.GenerateEnrollmentToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	etk := &db.EnrollmentToken{
		WorkspaceID:           claims.WorkspaceID,
		TokenHash:             wscrypto.HashToken(rawToken),
		TargetGroupID:         req.TargetGroupID,
		MaxUses:               req.MaxUses,
		ExpiresAt:             time.Now().UTC().Add(time.Duration(req.TTLMinutes) * time.Minute).Format(time.RFC3339),
		RequireManualApproval: req.RequireManualApproval,
	}
	if err := s.repo.CreateEnrollmentToken(r.Context(), etk); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	wsModel, _ := s.repo.GetWorkspaceByID(r.Context(), claims.WorkspaceID)
	serverID := ""
	if wsModel != nil {
		serverID = wsModel.ServerID
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":      rawToken,
		"qr_payload": fmt.Sprintf("whysignage://enroll?server_id=%s&token=%s", serverID, rawToken),
		"info":       etk,
	})
}

func (s *Server) handleDeleteEnrollmentToken(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	tok, err := s.repo.GetEnrollmentToken(r.Context(), id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "enrollment token not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if tok.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteEnrollmentToken(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListMedia(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	incRaw := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("include_archived")))
	includeArchived := incRaw == "1" || incRaw == "true" || incRaw == "yes"
	items, err := s.repo.ListMediaAssetsWithOptions(r.Context(), claims.WorkspaceID, includeArchived)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []db.MediaAsset{}
	}
	writeJSON(w, http.StatusOK, items)
}

func parseFormTags(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	if strings.HasPrefix(raw, "[") {
		var list []string
		if json.Unmarshal([]byte(raw), &list) == nil {
			return db.NormalizeMediaTags(list)
		}
	}
	return db.NormalizeMediaTags(strings.Split(raw, ","))
}

func (s *Server) handleUploadMedia(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if err := r.ParseMultipartForm(128 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart upload: "+err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing 'file' field")
		return
	}
	defer file.Close()

	durationMs := int64(10000)
	if rawDur := r.FormValue("duration_ms"); rawDur != "" {
		if v, err := strconv.ParseInt(rawDur, 10, 64); err == nil && v > 0 {
			durationMs = v
		}
	}
	durationDetected := r.FormValue("duration_detected") == "1" || r.FormValue("duration_detected") == "true"
	rawHasAudio := strings.TrimSpace(r.FormValue("has_audio"))
	hasAudio := rawHasAudio == "1" || rawHasAudio == "true"
	tags := parseFormTags(r.FormValue("tags"))
	normValidFrom, normExpiresAt, lcErr := validateLifecycleWindow(r.FormValue("valid_from"), r.FormValue("expires_at"))
	if lcErr != nil {
		writeError(w, http.StatusBadRequest, lcErr.Error())
		return
	}
	rawAutoArch := strings.TrimSpace(r.FormValue("auto_archive"))
	autoArchive := rawAutoArch == "1" || rawAutoArch == "true"
	var chromaKey *protocol.ChromaKeySpec
	if rawChroma := strings.TrimSpace(r.FormValue("chroma_key")); rawChroma != "" {
		var ck protocol.ChromaKeySpec
		if json.Unmarshal([]byte(rawChroma), &ck) == nil {
			chromaKey = &ck
		}
	}

	usedBytes, _ := s.repo.GetWorkspaceStorageBytes(r.Context(), claims.WorkspaceID)
	if err := s.checkWorkspaceQuota(r.Context(), claims.WorkspaceID, "max_file_bytes", header.Size); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	if err := s.checkWorkspaceQuota(r.Context(), claims.WorkspaceID, "storage_bytes", usedBytes+header.Size); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}

	canonicalMime, magicErr := ValidateMediaStream(header.Filename, file, header.Size)
	if magicErr != nil {
		writeError(w, http.StatusUnsupportedMediaType, magicErr.Error())
		return
	}

	blobMeta, err := s.cas.Put(r.Context(), file)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.checkWorkspaceQuota(r.Context(), claims.WorkspaceID, "max_file_bytes", blobMeta.SizeBytes); err != nil {
		if cnt, _ := s.repo.CountMediaReferencesBySHA256(r.Context(), blobMeta.SHA256); cnt == 0 {
			_ = s.cas.Delete(r.Context(), blobMeta.SHA256)
		}
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}
	if err := s.checkWorkspaceQuota(r.Context(), claims.WorkspaceID, "storage_bytes", usedBytes+blobMeta.SizeBytes); err != nil {
		if cnt, _ := s.repo.CountMediaReferencesBySHA256(r.Context(), blobMeta.SHA256); cnt == 0 {
			_ = s.cas.Delete(r.Context(), blobMeta.SHA256)
		}
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}

	mimeType := canonicalMime

	if strings.HasPrefix(mimeType, "video/") || strings.HasPrefix(mimeType, "audio/") {
		if probedDur, probedAudio, ok := probeMediaCAS(r.Context(), s.cas, blobMeta.SHA256, mimeType); ok {
			if probedDur > 0 && (!durationDetected || durationMs == 10000) {
				durationMs = probedDur
			} else if probedDur > 0 {
				// Prefer ffprobe millisecond precision when available.
				durationMs = probedDur
			}
			if rawHasAudio == "" {
				hasAudio = probedAudio
			}
		}
	}

	var audioLoudnessLUFS *float64
	if strings.HasPrefix(mimeType, "audio/") {
		audioLoudnessLUFS = probeAudioLoudnessCAS(r.Context(), s.cas, blobMeta.SHA256, mimeType)
	}

	asset := &db.MediaAsset{
		WorkspaceID:  claims.WorkspaceID,
		Filename:     header.Filename,
		MimeType:     mimeType,
		SizeBytes:    blobMeta.SizeBytes,
		DurationMs:   durationMs,
		SHA256Hash:   blobMeta.SHA256,
		Tags:         tags,
		ChromaKey:    chromaKey,
		HasAudio:     hasAudio,
		LoudnessLUFS: audioLoudnessLUFS,
		ValidFrom:    normValidFrom,
		ExpiresAt:    normExpiresAt,
		AutoArchive:  autoArchive,
	}
	if err := s.repo.CreateMediaAsset(r.Context(), asset); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.ClearPurgedMediaHash(r.Context(), claims.WorkspaceID, blobMeta.SHA256)
	s.enqueueDefaultTranscode(r.Context(), asset)
	if len(asset.Tags) > 0 {
		s.notifySmartPlaylistDevices(r.Context(), claims.WorkspaceID)
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "MEDIA_UPLOADED",
		TargetType:  "media_asset",
		TargetID:    asset.ID,
		DetailsJSON: fmt.Sprintf(`{"filename":%q,"sha256":%q,"bytes":%d,"duration_ms":%d}`, asset.Filename, asset.SHA256Hash, asset.SizeBytes, asset.DurationMs),
	})
	writeJSON(w, http.StatusCreated, asset)
}

func (s *Server) handleUpdateMedia(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetMediaAsset(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "media asset not found")
		return
	}
	if existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}

	var req struct {
		Tags        *[]string               `json:"tags"`
		DurationMs  *int64                  `json:"duration_ms"`
		HasAudio    *bool                   `json:"has_audio"`
		ChromaKey   *protocol.ChromaKeySpec `json:"chroma_key"`
		ValidFrom   *string                 `json:"valid_from"`
		ExpiresAt   *string                 `json:"expires_at"`
		AutoArchive *bool                   `json:"auto_archive"`
		ArchivedAt  *string                 `json:"archived_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Tags != nil {
		existing.Tags = db.NormalizeMediaTags(*req.Tags)
	}
	if req.DurationMs != nil && *req.DurationMs > 0 {
		existing.DurationMs = *req.DurationMs
	}
	if req.HasAudio != nil {
		existing.HasAudio = *req.HasAudio
	}
	if req.ChromaKey != nil {
		existing.ChromaKey = req.ChromaKey
	}
	nextFrom := existing.ValidFrom
	if req.ValidFrom != nil {
		nextFrom = *req.ValidFrom
	}
	nextExp := existing.ExpiresAt
	if req.ExpiresAt != nil {
		nextExp = *req.ExpiresAt
	}
	normFrom, normExp, lcErr := validateLifecycleWindow(nextFrom, nextExp)
	if lcErr != nil {
		writeError(w, http.StatusBadRequest, lcErr.Error())
		return
	}
	if req.ExpiresAt != nil && normExp != existing.ExpiresAt {
		existing.ExpiryNotifiedAt = ""
	}
	existing.ValidFrom = normFrom
	existing.ExpiresAt = normExp
	if req.AutoArchive != nil {
		existing.AutoArchive = *req.AutoArchive
	}
	if req.ArchivedAt != nil {
		existing.ArchivedAt = strings.TrimSpace(*req.ArchivedAt)
	}
	if err := s.repo.UpdateMediaAsset(r.Context(), existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "media_updated", existing)
	s.notifyMediaDevices(r.Context(), claims.WorkspaceID, existing.ID)
	s.notifySmartPlaylistDevices(r.Context(), claims.WorkspaceID)
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) notifyMediaDevices(ctx context.Context, workspaceID, mediaID string) {
	affectedPlaylists := make(map[string]struct{})
	if pls, err := s.repo.ListPlaylists(ctx, workspaceID); err == nil {
		for _, pl := range pls {
			for _, it := range pl.Items {
				if it.MediaID == mediaID {
					affectedPlaylists[pl.ID] = struct{}{}
					break
				}
			}
		}
	}
	affectedTemplates := make(map[string]struct{})
	if tpls, err := s.repo.ListTemplates(ctx, workspaceID); err == nil {
		for _, tpl := range tpls {
			for _, z := range tpl.Zones {
				if _, ok := affectedPlaylists[z.PlaylistID]; ok || (z.FixedItem != nil && z.FixedItem.MediaID == mediaID) {
					affectedTemplates[tpl.ID] = struct{}{}
					break
				}
			}
		}
	}
	if len(affectedPlaylists) > 0 || len(affectedTemplates) > 0 {
		s.notifyContentDevices(ctx, workspaceID, affectedTemplates, affectedPlaylists, map[string]string{"media_id": mediaID})
	}
	if ovs, err := s.repo.ListZoneOverrides(ctx, workspaceID); err == nil {
		for _, ov := range ovs {
			if ov.Enabled && ov.MediaID == mediaID {
				s.notifyOverrideDevices(ctx, workspaceID, ov.TargetDeviceIDs, ov.ID)
			}
		}
	}
}

func (s *Server) backfillVideoMetadata(ctx context.Context) {
	tenants, err := s.repo.ListWorkspaces(ctx)
	if err != nil {
		return
	}
	for _, tenant := range tenants {
		assets, err := s.repo.ListMediaAssets(ctx, tenant.ID)
		if err != nil {
			continue
		}
		for i := range assets {
			a := assets[i]
			if !strings.HasPrefix(a.MimeType, "video/") && !strings.HasPrefix(a.MimeType, "audio/") {
				continue
			}
			if a.DurationMs != 10000 || a.HasAudio {
				continue
			}
			durMs, hasAudio, ok := probeMediaCAS(ctx, s.cas, a.SHA256Hash, a.MimeType)
			if !ok {
				continue
			}
			changed := false
			if durMs > 0 && durMs != a.DurationMs {
				a.DurationMs = durMs
				changed = true
			}
			if hasAudio && !a.HasAudio {
				a.HasAudio = true
				changed = true
			}
			if changed {
				if updErr := s.repo.UpdateMediaAsset(ctx, &a); updErr == nil {
					s.logger.Info("backfilled media metadata", "media_id", a.ID, "duration_ms", a.DurationMs, "has_audio", a.HasAudio)
				}
			}
		}
	}
}

func guessMimeFromFilename(name string) string {
	return integrations.GuessMimeFromFilename(name)
}

func (s *Server) handleMediaContent(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	asset, err := s.repo.GetMediaAsset(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "media asset not found")
		return
	}
	if asset.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	rc, _, err := s.cas.Open(r.Context(), asset.SHA256Hash)
	if err != nil {
		writeError(w, http.StatusNotFound, "blob missing from CAS")
		return
	}
	defer rc.Close()
	ct := strings.ToLower(strings.TrimSpace(strings.SplitN(asset.MimeType, ";", 2)[0]))
	if !strings.HasPrefix(ct, "audio/") && !strings.HasPrefix(ct, "video/") &&
		!slices.Contains([]string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "image/bmp"}, ct) {
		ct = "application/octet-stream"
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": asset.Filename}))
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-SHA256", asset.SHA256Hash)
	if r.Header.Get("X-WhySignage-Authorize-Only") == "1" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.ServeContent(w, r, asset.Filename, time.Time{}, rc)
}

func (s *Server) handleDeleteMedia(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	asset, err := s.repo.GetMediaAsset(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "media asset not found")
		return
	}
	if asset.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteMediaAsset(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if asset != nil {
		workers.PurgeDeletedMediaBlobs(r.Context(), s.repo, s.cas, s.hub, claims.WorkspaceID, asset)
		s.notifyMediaDevices(r.Context(), claims.WorkspaceID, asset.ID)
		s.notifySmartPlaylistDevices(r.Context(), claims.WorkspaceID)
		s.hub.BroadcastWorkspace(claims.WorkspaceID, "media_deleted", map[string]string{
			"id":          asset.ID,
			"sha256_hash": asset.SHA256Hash,
		})
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "MEDIA_DELETED",
		TargetType:  "media",
		TargetID:    id,
		DetailsJSON: fmt.Sprintf(`{"filename":%q}`, asset.Filename),
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	items, err := s.repo.ListTemplates(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []db.Template{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateTemplate(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var t db.Template
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	t.ID = ""
	t.WorkspaceID = claims.WorkspaceID
	if !s.workspaceZonesAllowed(r.Context(), claims.WorkspaceID, t.Zones) {
		writeError(w, http.StatusBadRequest, "invalid workspace content reference")
		return
	}
	if t.Width <= 0 {
		t.Width = 1920
	}
	if t.Height <= 0 {
		t.Height = 1080
	}
	if err := s.repo.SaveTemplate(r.Context(), &t); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) handleGetTemplate(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	t, err := s.repo.GetTemplate(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "template not found")
		return
	}
	if t.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func findModifiedApprovalProtectedZone(prevZones, nextZones []protocol.ZoneSpec) *protocol.ZoneSpec {
	nextByID := make(map[string]protocol.ZoneSpec, len(nextZones))
	for _, z := range nextZones {
		nextByID[z.ID] = z
	}
	for i := range prevZones {
		pz := prevZones[i]
		if pz.ApprovalPolicy == "" || pz.ApprovalPolicy == "none" {
			continue
		}
		nz, exists := nextByID[pz.ID]
		if !exists {
			copyZone := pz
			return &copyZone
		}
		pb, _ := json.Marshal(pz)
		nb, _ := json.Marshal(nz)
		if string(pb) != string(nb) {
			copyZone := pz
			return &copyZone
		}
	}
	return nil
}

func (s *Server) computeZoneRequiredApprovals(ctx context.Context, workspaceID string, z protocol.ZoneSpec) int {
	switch z.ApprovalPolicy {
	case "quorum":
		if z.ApprovalQuorum >= 2 {
			return z.ApprovalQuorum
		}
		return 2
	case "unanimous":
		if len(z.ApproverRoleIDs) > 0 {
			return len(z.ApproverRoleIDs)
		}
		reqApprovals := 0
		if roles, err := s.repo.ListRoles(ctx, workspaceID); err == nil {
			for _, role := range roles {
				if rbac.HasPermission(role.Permissions, rbac.PermApprovalsReview) {
					reqApprovals++
				}
			}
		}
		if reqApprovals < 2 {
			reqApprovals = 2
		}
		return reqApprovals
	default:
		return 1
	}
}

func (s *Server) findGatedDeviceGroup(ctx context.Context, workspaceID string, templateIDs map[string]struct{}, playlistID string) *db.DeviceGroup {
	devs, err := s.repo.ListDevices(ctx, workspaceID)
	if err != nil {
		return nil
	}
	groupSet := make(map[string]struct{})
	for _, d := range devs {
		if d.PairingStatus != "approved" || d.GroupID == "" {
			continue
		}
		matched := false
		if _, ok := templateIDs[d.TemplateID]; ok {
			matched = true
		}
		if !matched {
			if outs, oErr := s.repo.ListDisplayOutputs(ctx, d.ID); oErr == nil {
				for _, o := range outs {
					if !o.Enabled {
						continue
					}
					if _, ok := templateIDs[o.TemplateID]; ok || (playlistID != "" && o.PlaylistID == playlistID) {
						matched = true
						break
					}
				}
			}
		}
		if matched {
			groupSet[d.GroupID] = struct{}{}
		}
	}
	if len(groupSet) == 0 {
		return nil
	}
	gids := make([]string, 0, len(groupSet))
	for gid := range groupSet {
		gids = append(gids, gid)
	}
	slices.Sort(gids)
	for _, gid := range gids {
		grp, gErr := s.repo.GetGroup(ctx, gid)
		if gErr == nil && grp.WorkspaceID == workspaceID && grp.ApprovalPolicy != "" && grp.ApprovalPolicy != "none" {
			return grp
		}
	}
	return nil
}

func (s *Server) respondPendingGroupApproval(
	w http.ResponseWriter,
	r *http.Request,
	claims *UserClaims,
	g *db.DeviceGroup,
	resourceType, resourceID string,
	payloadObj, currentObj any,
) {
	reqApprovals := 1
	switch strings.ToLower(g.ApprovalPolicy) {
	case "quorum", "unanimous":
		reqApprovals = g.RequiredApprovals
		if reqApprovals < 2 {
			reqApprovals = 2
		}
	}
	payloadRaw, _ := json.Marshal(payloadObj)
	ar := &db.ApprovalRequest{
		WorkspaceID:       claims.WorkspaceID,
		ResourceType:      resourceType,
		ResourceID:        resourceID,
		ZoneID:            g.ID,
		SubmittedBy:       claims.UserID,
		Status:            "pending_approval",
		Policy:            g.ApprovalPolicy,
		RequiredApprovals: reqApprovals,
		PayloadJSON:       string(payloadRaw),
		Reviews:           []db.ApprovalReview{},
	}
	if err := s.repo.CreateApprovalRequest(r.Context(), ar); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "approval_created", ar)
	reviewURL := s.buildTrustedNotificationApprovalURL(r.Context(), ar)
	s.dispatchNotifications(claims.WorkspaceID, "approval", map[string]any{
		"request_id":    ar.ID,
		"resource_type": ar.ResourceType,
		"resource_id":   ar.ResourceID,
		"zone_id":       ar.ZoneID,
		"status":        ar.Status,
		"review_url":    reviewURL,
	})
	resp := map[string]any{
		"status":           "pending_approval",
		"approval_request": ar,
	}
	resp[resourceType] = currentObj
	writeJSON(w, http.StatusAccepted, resp)
}

func (s *Server) handleUpdateTemplate(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	var t db.Template
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	isAdmin := s.isAdminUser(r, claims)
	userRoleID := s.resolveUserRoleID(r.Context(), claims)
	prev, prevErr := s.repo.GetTemplate(r.Context(), id)
	if prevErr == nil {
		if prev.WorkspaceID != claims.WorkspaceID {
			writeError(w, http.StatusForbidden, "forbidden workspace")
			return
		}
		if err := rbac.ValidateZoneOwnership(userRoleID, isAdmin, prev.Zones, t.Zones); err != nil {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
	}
	t.ID = id
	t.WorkspaceID = claims.WorkspaceID
	if !s.workspaceZonesAllowed(r.Context(), claims.WorkspaceID, t.Zones) {
		writeError(w, http.StatusBadRequest, "invalid workspace content reference")
		return
	}
	if t.Width <= 0 {
		t.Width = 1920
	}
	if t.Height <= 0 {
		t.Height = 1080
	}
	if prevErr == nil && !isAdmin {
		if protected := findModifiedApprovalProtectedZone(prev.Zones, t.Zones); protected != nil {
			reqApprovals := s.computeZoneRequiredApprovals(r.Context(), claims.WorkspaceID, *protected)
			payloadRaw, _ := json.Marshal(t)
			ar := &db.ApprovalRequest{
				WorkspaceID:       claims.WorkspaceID,
				ResourceType:      "template",
				ResourceID:        t.ID,
				ZoneID:            protected.ID,
				SubmittedBy:       claims.UserID,
				Status:            "pending_approval",
				Policy:            protected.ApprovalPolicy,
				RequiredApprovals: reqApprovals,
				PayloadJSON:       string(payloadRaw),
				Reviews:           []db.ApprovalReview{},
			}
			if err := s.repo.CreateApprovalRequest(r.Context(), ar); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			s.hub.BroadcastWorkspace(claims.WorkspaceID, "approval_created", ar)
			reviewURL := s.buildTrustedNotificationApprovalURL(r.Context(), ar)
			s.dispatchNotifications(claims.WorkspaceID, "approval", map[string]any{
				"request_id":    ar.ID,
				"resource_type": ar.ResourceType,
				"resource_id":   ar.ResourceID,
				"zone_id":       ar.ZoneID,
				"status":        ar.Status,
				"review_url":    reviewURL,
			})
			writeJSON(w, http.StatusAccepted, map[string]any{
				"status":           "pending_approval",
				"approval_request": ar,
				"template":         prev,
			})
			return
		}
		if g := s.findGatedDeviceGroup(r.Context(), claims.WorkspaceID, map[string]struct{}{t.ID: {}}, ""); g != nil {
			s.respondPendingGroupApproval(w, r, claims, g, "template", t.ID, t, prev)
			return
		}
	}
	if err := s.repo.SaveTemplate(r.Context(), &t); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyTemplateDevices(r.Context(), claims.WorkspaceID, map[string]struct{}{t.ID: {}}, map[string]string{"template_id": t.ID})
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) notifyTemplateDevices(ctx context.Context, workspaceID string, templateIDs map[string]struct{}, payload map[string]string) {
	s.notifyContentDevices(ctx, workspaceID, templateIDs, nil, payload)
}

func (s *Server) notifyContentDevices(ctx context.Context, workspaceID string, templateIDs, playlistIDs map[string]struct{}, payload map[string]string) {
	if len(templateIDs) == 0 && len(playlistIDs) == 0 {
		return
	}
	devs, err := s.repo.ListDevices(ctx, workspaceID)
	if err != nil {
		return
	}
	scheduledTargets := make(map[string]struct{})
	scheduleAll := false
	if len(templateIDs) > 0 {
		if scheds, err := s.repo.ListTemplateSchedules(ctx, workspaceID); err == nil {
			for _, sc := range scheds {
				if !sc.Enabled {
					continue
				}
				if _, ok := templateIDs[sc.TemplateID]; !ok {
					continue
				}
				if len(sc.TargetDeviceIDs) == 0 {
					scheduleAll = true
					break
				}
				for _, devID := range sc.TargetDeviceIDs {
					scheduledTargets[devID] = struct{}{}
				}
			}
		}
	}

	wallMatched := make(map[string]struct{})
	if len(playlistIDs) > 0 {
		if walls, wErr := s.repo.ListVideowalls(ctx, workspaceID); wErr == nil {
			for _, w := range walls {
				if w.PlaylistID != "" {
					if _, ok := playlistIDs[w.PlaylistID]; ok {
						for devID := range videowallDeviceSet(w) {
							wallMatched[devID] = struct{}{}
						}
					}
				}
			}
		}
	}

	matched := 0
	delivered := 0
	for _, d := range devs {
		if d.PairingStatus != "approved" {
			continue
		}
		_, directMatch := templateIDs[d.TemplateID]
		if !directMatch {
			if _, ok := wallMatched[d.ID]; ok {
				directMatch = true
			}
		}
		if !directMatch {
			if outs, oErr := s.repo.ListDisplayOutputs(ctx, d.ID); oErr == nil {
				for _, o := range outs {
					if !o.Enabled {
						continue
					}
					if _, ok := templateIDs[o.TemplateID]; ok {
						directMatch = true
						break
					}
					if o.PlaylistID != "" {
						if _, ok := playlistIDs[o.PlaylistID]; ok {
							directMatch = true
							break
						}
					}
				}
			}
		}
		_, schedMatch := scheduledTargets[d.ID]
		if directMatch || scheduleAll || schedMatch {
			matched++
			if s.hub.SendToDevice(d.ID, "manifest_update", payload) {
				delivered++
			}
		}
	}
	s.logger.Info("manifest_update pushed", "matched_devices", matched, "delivered_ws", delivered)
}

func (s *Server) handleDeleteTemplate(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	tpl, err := s.repo.GetTemplate(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "template not found")
		return
	}
	if tpl.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeleteTemplate(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "TEMPLATE_DELETED",
		TargetType:  "template",
		TargetID:    id,
		DetailsJSON: fmt.Sprintf(`{"name":%q}`, tpl.Name),
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListPlaylists(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	items, err := s.repo.ListPlaylists(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []db.Playlist{}
	}
	for i := range items {
		if strings.TrimSpace(items[i].SmartRule) != "" {
			if resolved, rErr := resolveSmartPlaylistItems(r.Context(), s.repo, claims.WorkspaceID, &items[i]); rErr == nil {
				items[i].Items = resolved
			}
		}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreatePlaylist(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var p db.Playlist
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := validateSmartPlaylistConfig(&p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p.ID = ""
	p.WorkspaceID = claims.WorkspaceID
	for _, item := range p.Items {
		if !s.workspaceItemAllowed(r.Context(), claims.WorkspaceID, item) {
			writeError(w, http.StatusBadRequest, "invalid workspace content reference")
			return
		}
	}
	if p.EpochAnchorMs <= 0 {
		p.EpochAnchorMs = 1767225600000
	}
	if err := s.repo.SavePlaylist(r.Context(), &p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if p.SmartRule != "" {
		if resolved, rErr := resolveSmartPlaylistItems(r.Context(), s.repo, claims.WorkspaceID, &p); rErr == nil {
			p.Items = resolved
		}
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleGetPlaylist(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	p, err := s.repo.GetPlaylist(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "playlist not found")
		return
	}
	if p.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if strings.TrimSpace(p.SmartRule) != "" {
		if resolved, rErr := resolveSmartPlaylistItems(r.Context(), s.repo, claims.WorkspaceID, p); rErr == nil {
			p.Items = resolved
		}
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleUpdatePlaylist(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	var p db.Playlist
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := validateSmartPlaylistConfig(&p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p.ID = id
	p.WorkspaceID = claims.WorkspaceID
	for _, item := range p.Items {
		if !s.workspaceItemAllowed(r.Context(), claims.WorkspaceID, item) {
			writeError(w, http.StatusBadRequest, "invalid workspace content reference")
			return
		}
	}
	if p.EpochAnchorMs <= 0 {
		p.EpochAnchorMs = 1767225600000
	}

	prev, prevErr := s.repo.GetPlaylist(r.Context(), id)
	if prevErr == nil && prev.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	isAdmin := s.isAdminUser(r, claims)
	if !isAdmin {
		userRoleID := s.resolveUserRoleID(r.Context(), claims)
		if tpls, err := s.repo.ListTemplates(r.Context(), claims.WorkspaceID); err == nil {
			var approvalZone *protocol.ZoneSpec
			for _, tpl := range tpls {
				for i := range tpl.Zones {
					z := tpl.Zones[i]
					if z.PlaylistID != id {
						continue
					}
					if z.OwnerRoleID != "" && z.OwnerRoleID != userRoleID {
						writeError(w, http.StatusForbidden, fmt.Sprintf("playlist is used by zone %q owned by role %q", z.Name, z.OwnerRoleID))
						return
					}
					if approvalZone == nil && z.ApprovalPolicy != "" && z.ApprovalPolicy != "none" {
						copyZone := z
						approvalZone = &copyZone
					}
				}
			}
			if approvalZone != nil {
				reqApprovals := s.computeZoneRequiredApprovals(r.Context(), claims.WorkspaceID, *approvalZone)
				payloadRaw, _ := json.Marshal(p)
				ar := &db.ApprovalRequest{
					WorkspaceID:       claims.WorkspaceID,
					ResourceType:      "playlist",
					ResourceID:        p.ID,
					ZoneID:            approvalZone.ID,
					SubmittedBy:       claims.UserID,
					Status:            "pending_approval",
					Policy:            approvalZone.ApprovalPolicy,
					RequiredApprovals: reqApprovals,
					PayloadJSON:       string(payloadRaw),
					Reviews:           []db.ApprovalReview{},
				}
				if err := s.repo.CreateApprovalRequest(r.Context(), ar); err != nil {
					writeError(w, http.StatusInternalServerError, err.Error())
					return
				}
				s.hub.BroadcastWorkspace(claims.WorkspaceID, "approval_created", ar)
				reviewURL := s.buildTrustedNotificationApprovalURL(r.Context(), ar)
				s.dispatchNotifications(claims.WorkspaceID, "approval", map[string]any{
					"request_id":    ar.ID,
					"resource_type": ar.ResourceType,
					"resource_id":   ar.ResourceID,
					"zone_id":       ar.ZoneID,
					"status":        ar.Status,
					"review_url":    reviewURL,
				})
				var existing any = prev
				if prevErr != nil {
					existing = nil
				}
				writeJSON(w, http.StatusAccepted, map[string]any{
					"status":           "pending_approval",
					"approval_request": ar,
					"playlist":         existing,
				})
				return
			}
			// Also check whether any DeviceGroup referencing a template/playlist via devices/outputs enforces ApprovalPolicy.
			usedTplIDs := make(map[string]struct{})
			for _, tpl := range tpls {
				for _, z := range tpl.Zones {
					if z.PlaylistID == id {
						usedTplIDs[tpl.ID] = struct{}{}
					}
				}
			}
			if g := s.findGatedDeviceGroup(r.Context(), claims.WorkspaceID, usedTplIDs, id); g != nil {
				var existing any = prev
				if prevErr != nil {
					existing = nil
				}
				s.respondPendingGroupApproval(w, r, claims, g, "playlist", p.ID, p, existing)
				return
			}
		}
	}

	if err := s.repo.SavePlaylist(r.Context(), &p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if p.SmartRule != "" {
		if resolved, rErr := resolveSmartPlaylistItems(r.Context(), s.repo, claims.WorkspaceID, &p); rErr == nil {
			p.Items = resolved
		}
	}
	affected := make(map[string]struct{})
	if tpls, err := s.repo.ListTemplates(r.Context(), claims.WorkspaceID); err == nil {
		for _, tpl := range tpls {
			for _, z := range tpl.Zones {
				if z.PlaylistID == p.ID {
					affected[tpl.ID] = struct{}{}
					break
				}
			}
		}
	}
	s.notifyContentDevices(r.Context(), claims.WorkspaceID, affected, map[string]struct{}{p.ID: {}}, map[string]string{"playlist_id": p.ID})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "playlist_updated", p)
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleDeletePlaylist(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	pl, err := s.repo.GetPlaylist(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "playlist not found")
		return
	}
	if pl.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}
	if err := s.repo.DeletePlaylist(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "PLAYLIST_DELETED",
		TargetType:  "playlist",
		TargetID:    id,
		DetailsJSON: fmt.Sprintf(`{"name":%q}`, pl.Name),
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePublish(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	var req struct {
		TemplateID    string   `json:"template_id"`
		DeviceIDs     []string `json:"device_ids"`
		GroupIDs      []string `json:"group_ids"`
		TargetTagExpr string   `json:"target_tag_expr"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.TemplateID == "" {
		writeError(w, http.StatusBadRequest, "template_id is required")
		return
	}
	if err := tagexpr.Validate(req.TargetTagExpr); err != nil {
		writeError(w, http.StatusBadRequest, "invalid target_tag_expr: "+err.Error())
		return
	}
	tpl, err := s.repo.GetTemplate(r.Context(), req.TemplateID)
	if err != nil {
		writeError(w, http.StatusNotFound, "template not found")
		return
	}
	if tpl.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusForbidden, "forbidden workspace")
		return
	}

	targetSet := make(map[string]struct{})
	for _, id := range req.DeviceIDs {
		targetSet[id] = struct{}{}
	}
	allowedGroups := s.resolveUserAllowedGroups(r.Context(), r, claims)
	if len(allowedGroups) > 0 {
		for _, gid := range req.GroupIDs {
			if !canAccessDeviceGroup(allowedGroups, gid) {
				writeError(w, http.StatusForbidden, "group outside role allowed_group_ids scope")
				return
			}
		}
	}
	if len(req.GroupIDs) > 0 {
		groupSet := make(map[string]struct{})
		for _, gid := range req.GroupIDs {
			groupSet[gid] = struct{}{}
		}
		allDevs, _ := s.repo.ListDevices(r.Context(), claims.WorkspaceID)
		for _, d := range allDevs {
			if _, ok := groupSet[d.GroupID]; ok {
				targetSet[d.ID] = struct{}{}
			}
		}
	}
	if strings.TrimSpace(req.TargetTagExpr) != "" {
		allDevs, _ := s.repo.ListDevices(r.Context(), claims.WorkspaceID)
		for _, d := range allDevs {
			if !canAccessDeviceGroup(allowedGroups, d.GroupID) {
				continue
			}
			if matched, mErr := tagexpr.Matches(req.TargetTagExpr, d.Tags); mErr == nil && matched {
				targetSet[d.ID] = struct{}{}
			}
		}
	}

	targetDeviceIDs := make([]string, 0, len(targetSet))
	groupCheckSet := make(map[string]struct{})
	for _, gid := range req.GroupIDs {
		if strings.TrimSpace(gid) != "" {
			groupCheckSet[strings.TrimSpace(gid)] = struct{}{}
		}
	}
	for devID := range targetSet {
		dev, devErr := s.repo.GetDevice(r.Context(), devID)
		if devErr != nil || dev.WorkspaceID != claims.WorkspaceID {
			continue
		}
		if !canAccessDeviceGroup(allowedGroups, dev.GroupID) {
			writeError(w, http.StatusForbidden, "device outside role allowed_group_ids scope")
			return
		}
		targetDeviceIDs = append(targetDeviceIDs, devID)
		if strings.TrimSpace(dev.GroupID) != "" {
			groupCheckSet[strings.TrimSpace(dev.GroupID)] = struct{}{}
		}
	}
	slices.Sort(targetDeviceIDs)

	if !s.isAdminUser(r, claims) && len(groupCheckSet) > 0 {
		groupIDsList := make([]string, 0, len(groupCheckSet))
		for gid := range groupCheckSet {
			groupIDsList = append(groupIDsList, gid)
		}
		slices.Sort(groupIDsList)
		for _, gid := range groupIDsList {
			grp, grpErr := s.repo.GetGroup(r.Context(), gid)
			if grpErr == nil && grp.WorkspaceID == claims.WorkspaceID && grp.ApprovalPolicy != "" && grp.ApprovalPolicy != "none" {
				reqApprovals := 1
				switch grp.ApprovalPolicy {
				case "quorum", "unanimous":
					reqApprovals = grp.RequiredApprovals
					if reqApprovals < 2 {
						reqApprovals = 2
					}
				}
				payloadRaw, _ := json.Marshal(map[string]any{
					"template_id":   tpl.ID,
					"template_name": tpl.Name,
					"device_ids":    targetDeviceIDs,
					"group_id":      grp.ID,
					"group_name":    grp.Name,
				})
				ar := &db.ApprovalRequest{
					WorkspaceID:       claims.WorkspaceID,
					ResourceType:      "publish",
					ResourceID:        tpl.ID,
					ZoneID:            grp.ID,
					SubmittedBy:       claims.UserID,
					Status:            "pending_approval",
					Policy:            grp.ApprovalPolicy,
					RequiredApprovals: reqApprovals,
					PayloadJSON:       string(payloadRaw),
					Reviews:           []db.ApprovalReview{},
				}
				if err := s.repo.CreateApprovalRequest(r.Context(), ar); err != nil {
					writeError(w, http.StatusInternalServerError, err.Error())
					return
				}
				s.hub.BroadcastWorkspace(claims.WorkspaceID, "approval_updated", ar)
				reviewURL := s.buildTrustedNotificationApprovalURL(r.Context(), ar)
				s.dispatchNotifications(claims.WorkspaceID, "approval", map[string]any{
					"request_id":    ar.ID,
					"resource_type": ar.ResourceType,
					"resource_id":   ar.ResourceID,
					"zone_id":       ar.ZoneID,
					"status":        ar.Status,
					"review_url":    reviewURL,
				})
				writeJSON(w, http.StatusAccepted, map[string]any{
					"status":           "pending_approval",
					"approval_request": ar,
				})
				return
			}
		}
	}

	var updated []string
	var skippedLocked []string
	for _, devID := range targetDeviceIDs {
		dev, err := s.repo.GetDevice(r.Context(), devID)
		if err != nil || dev.WorkspaceID != claims.WorkspaceID {
			continue
		}
		if dev.AssignmentLocked {
			if dev.TemplateID != req.TemplateID {
				skippedLocked = append(skippedLocked, devID)
				continue
			}
		}
		if err := s.repo.PublishDeviceTemplate(r.Context(), claims.WorkspaceID, devID, req.TemplateID); err == nil {
			s.hub.SendToDevice(devID, "manifest_update", map[string]string{"template_id": req.TemplateID})
			updated = append(updated, devID)
		}
	}
	if len(updated) == 0 && len(skippedLocked) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":             "selected display(s) assignment is locked",
			"locked_device_ids": skippedLocked,
		})
		return
	}

	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: claims.WorkspaceID,
		ActorID:     claims.UserID,
		Action:      "TEMPLATE_PUBLISHED",
		TargetType:  "template",
		TargetID:    req.TemplateID,
		DetailsJSON: fmt.Sprintf(`{"device_count":%d}`, len(updated)),
	})
	s.hub.BroadcastWorkspace(claims.WorkspaceID, "manifest_published", map[string]any{
		"template_id": req.TemplateID,
		"device_ids":  updated,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"template_id":       req.TemplateID,
		"published":         updated,
		"locked_device_ids": skippedLocked,
	})
}

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	limit := 200
	offset := 0
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if rawOffset := strings.TrimSpace(r.URL.Query().Get("offset")); rawOffset != "" {
		if parsed, err := strconv.Atoi(rawOffset); err == nil && parsed >= 0 {
			offset = parsed
		}
	}
	if limit > 1000 {
		limit = 1000
	}
	fromUTC := strings.TrimSpace(r.URL.Query().Get("from"))
	toUTC := strings.TrimSpace(r.URL.Query().Get("to"))
	if len(fromUTC) == 10 {
		fromUTC += "T00:00:00Z"
	}
	if len(toUTC) == 10 {
		toUTC += "T23:59:59Z"
	}
	actorID := strings.TrimSpace(r.URL.Query().Get("actor_id"))
	logs, err := s.repo.ListAuditLogsFiltered(r.Context(), claims.WorkspaceID, fromUTC, toUTC, actorID, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	sevFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("severity")))
	actFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("action")))

	filtered := make([]db.AuditLog, 0, len(logs))
	for _, entry := range logs {
		if sevFilter != "" && strings.ToLower(entry.Severity) != sevFilter {
			continue
		}
		if actFilter != "" && strings.ToLower(entry.Action) != actFilter {
			continue
		}
		if q != "" {
			haystack := strings.ToLower(entry.Action + " " + entry.ActorID + " " + entry.TargetType + " " + entry.TargetID + " " + entry.DetailsJSON)
			if !strings.Contains(haystack, q) {
				continue
			}
		}
		filtered = append(filtered, entry)
	}

	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("format")), "csv") {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="whysignage-audit-log.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"id", "created_at", "severity", "action", "actor_id", "target_type", "target_id", "details_json"})
		for _, entry := range filtered {
			_ = cw.Write([]string{
				entry.ID,
				entry.CreatedAt,
				entry.Severity,
				entry.Action,
				entry.ActorID,
				entry.TargetType,
				entry.TargetID,
				entry.DetailsJSON,
			})
		}
		cw.Flush()
		return
	}
	writeJSON(w, http.StatusOK, filtered)
}

func extractDevicePluginID(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	pathStr := trimmed
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		parsed, err := url.Parse(trimmed)
		if err != nil {
			return ""
		}
		pathStr = parsed.Path
	}
	const prefix = "/api/v1/device/plugins/"
	idx := strings.Index(pathStr, prefix)
	if idx < 0 {
		return ""
	}
	rest := pathStr[idx+len(prefix):]
	parts := strings.Split(rest, "/")
	if len(parts) < 3 || parts[1] != "assets" || strings.TrimSpace(parts[0]) == "" {
		return ""
	}
	unescaped, err := url.PathUnescape(parts[0])
	if err != nil || strings.TrimSpace(unescaped) == "" {
		return parts[0]
	}
	return unescaped
}

func computeExtendedOutputCrop(o db.DisplayOutput, fallbackRes string) (cropX, cropY, cropW, cropH float64, tileW, tileH int) {
	tileW, tileH = videowall.ParseResolutionPx(o.Resolution)
	if tileW <= 0 || tileH <= 0 {
		tileW, tileH = videowall.ParseResolutionPx(fallbackRes)
	}
	if tileW <= 0 || tileH <= 0 {
		tileW, tileH = 1920, 1080
	}
	totalW, totalH := float64(tileW), float64(tileH)
	var leftPx, rightPx, topPx, bottomPx float64
	if o.BezelConfig != nil {
		if o.BezelConfig.TotalCanvasWidthPx > 0 {
			totalW = float64(o.BezelConfig.TotalCanvasWidthPx)
		}
		if o.BezelConfig.TotalCanvasHeightPx > 0 {
			totalH = float64(o.BezelConfig.TotalCanvasHeightPx)
		}
		// Standard 55" signage active width ~1210mm, height ~680mm for physical bezel offset conversion.
		pxPerMM := float64(tileW) / 1210.0
		pyPerMM := float64(tileH) / 680.0
		leftPx = math.Max(0, o.BezelConfig.LeftMM) * pxPerMM
		rightPx = math.Max(0, o.BezelConfig.RightMM) * pxPerMM
		topPx = math.Max(0, o.BezelConfig.TopMM) * pyPerMM
		bottomPx = math.Max(0, o.BezelConfig.BottomMM) * pyPerMM
	}
	effTotalW := math.Max(totalW, float64(o.XOffset)+leftPx+float64(tileW)+rightPx)
	effTotalH := math.Max(totalH, float64(o.YOffset)+topPx+float64(tileH)+bottomPx)
	cropX = math.Max(0, math.Min(0.95, (float64(o.XOffset)+leftPx)/effTotalW))
	cropY = math.Max(0, math.Min(0.95, (float64(o.YOffset)+topPx)/effTotalH))
	cropW = math.Max(0.05, math.Min(1-cropX, float64(tileW)/effTotalW))
	cropH = math.Max(0.05, math.Min(1-cropY, float64(tileH)/effTotalH))
	return cropX, cropY, cropW, cropH, tileW, tileH
}

func (s *Server) handleDeviceManifest(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	wsModel, err := s.repo.GetWorkspaceByID(r.Context(), dev.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	manifest := s.buildDeviceManifest(r.Context(), wsModel, dev, strings.TrimSpace(r.URL.Query().Get("output")), r.Host, scheme+"://"+r.Host)
	env, status, errMsg := s.dualSignManifestForDevice(r.Context(), wsModel, dev, manifest)
	if errMsg != "" {
		writeError(w, status, errMsg)
		return
	}
	writeJSON(w, http.StatusOK, env)
}

func (s *Server) buildDeviceManifest(ctx context.Context, wsModel *db.Workspace, dev *db.Device, outputQuery, requestHost string, requestOrigin ...string) protocol.Manifest {

	tplSpec := protocol.TemplateSpec{
		ID:     "fallback-default",
		Name:   "WhySignage Safe Fallback",
		Width:  1920,
		Height: 1080,
		Zones:  []protocol.ZoneSpec{},
	}
	var playlists []protocol.PlaylistSpec
	assetMap := make(map[string]protocol.AssetSpec)
	plSeen := make(map[string]bool)
	var dataSources []protocol.DataSourceSnapshotSpec
	dsSeen := make(map[string]bool)
	pluginSeen := make(map[string]bool)
	var widgetTheme *pluginTheme
	var checkedTheme bool

	collectPluginWidgetAssets := func(rawURL string) {
		pluginID := extractDevicePluginID(rawURL)
		if pluginID == "" || pluginSeen[pluginID] {
			return
		}
		pluginSeen[pluginID] = true
		installed, err := s.repo.GetInstalledPlugin(ctx, wsModel.ID, pluginID)
		if err != nil || installed == nil || !installed.Enabled {
			return
		}
		widgetContext := &protocol.PluginWidgetContext{
			PluginID: pluginID,
			Config:   pluginWidgetManifestConfig(installed, requestOrigin),
		}
		if !checkedTheme {
			widgetTheme = s.manifestWidgetTheme(ctx, wsModel.ID, dev)
			checkedTheme = true
		}
		delete(widgetContext.Config, "ws_theme")
		if widgetTheme != nil && pluginID != "com.whysignage.emergency-override" {
			if widgetContext.Config == nil {
				widgetContext.Config = map[string]any{}
			}
			widgetContext.Config["ws_theme"] = widgetTheme
		}
		pAssets, pErr := s.repo.ListPluginAssets(ctx, wsModel.ID, pluginID)
		if pErr != nil {
			return
		}
		for _, pa := range pAssets {
			key := "plugin-asset:" + pluginID + ":" + pa.AssetPath
			if _, exists := assetMap[key]; exists {
				continue
			}
			asset := protocol.AssetSpec{
				ID:           key,
				Filename:     pa.AssetPath,
				MimeType:     pa.MimeType,
				SHA256Hash:   pa.SHA256,
				DownloadPath: "/api/v1/device/blobs/" + pa.SHA256,
				Tags:         []string{"plugin_asset", "plugin:" + pluginID},
			}
			if strings.Contains(strings.ToLower(pa.MimeType), "text/html") {
				asset.PluginWidgetContext = widgetContext
			}
			assetMap[key] = asset
		}
	}

	collectItemAssets := func(item protocol.PlaylistItemSpec) {
		collectPluginWidgetAssets(item.URL)
		if item.DataSourceID != "" && !dsSeen[item.DataSourceID] {
			dsSeen[item.DataSourceID] = true
			if src, dsErr := s.repo.GetDataBoundSource(ctx, item.DataSourceID); dsErr == nil && src.WorkspaceID == wsModel.ID {
				var parsedRows []map[string]any
				if src.CachedRowsJSON != "" {
					_ = json.Unmarshal([]byte(src.CachedRowsJSON), &parsedRows)
				}
				if parsedRows == nil {
					parsedRows = []map[string]any{}
				}
				dataSources = append(dataSources, protocol.DataSourceSnapshotSpec{
					ID:         src.ID,
					Name:       src.Name,
					Kind:       src.Kind,
					CachedRows: parsedRows,
					SyncedAt:   src.LastSyncAt,
				})
			}
		}
		if item.MediaID == "" {
			return
		}
		if _, exists := assetMap[item.MediaID]; exists {
			return
		}
		if asset, err := s.repo.GetMediaAsset(ctx, item.MediaID); err == nil && asset.WorkspaceID == wsModel.ID && asset.ArchivedAt == "" {
			selMime, selSHA, selSize := selectBestAssetVariant(*asset, dev.TelemetryJSON, dev.Resolution)
			assetMap[item.MediaID] = protocol.AssetSpec{
				ID:             asset.ID,
				Filename:       asset.Filename,
				MimeType:       selMime,
				SizeBytes:      selSize,
				DurationMs:     asset.DurationMs,
				SHA256Hash:     selSHA,
				DownloadPath:   "/api/v1/device/blobs/" + selSHA,
				Tags:           asset.Tags,
				HasAudio:       asset.HasAudio,
				ChromaKey:      asset.ChromaKey,
				ValidFrom:      asset.ValidFrom,
				ExpiresAt:      asset.ExpiresAt,
				ImpressionURLs: asset.ImpressionURLs,
				NURL:           asset.NURL,
			}
		}
	}

	hoursSwitchMap := map[string]string{}
	if hoursCfgs, hErr := s.repo.ListAdvHoursDutyConfigs(ctx, wsModel.ID); hErr == nil && len(hoursCfgs) > 0 {
		nowUTC := time.Now().UTC()
		for i := range hoursCfgs {
			hc := &hoursCfgs[i]
			if hc.OpenPlaylistID == "" || hc.ClosedPlaylistID == "" {
				continue
			}
			isOpen, _, _, _, _ := evaluateVenueOpenState(hc, nowUTC)
			desired := hc.OpenPlaylistID
			if !isOpen {
				desired = hc.ClosedPlaylistID
			}
			hoursSwitchMap[hc.OpenPlaylistID] = desired
			hoursSwitchMap[hc.ClosedPlaylistID] = desired
		}
	}

	collectTemplateAssets := func(zones []protocol.ZoneSpec) {
		for i := range zones {
			if !s.workspacePlaylistAllowed(ctx, wsModel.ID, zones[i].PlaylistID) {
				zones[i].PlaylistID = ""
			}
			if !s.workspaceTemplateAllowed(ctx, wsModel.ID, zones[i].ReturnTemplateID) {
				zones[i].ReturnTemplateID = ""
			}
			if zones[i].FixedItem != nil && !s.workspaceItemAllowed(ctx, wsModel.ID, *zones[i].FixedItem) {
				zones[i].FixedItem = nil
			}
			if nextID, ok := hoursSwitchMap[zones[i].PlaylistID]; ok && nextID != "" {
				zones[i].PlaylistID = nextID
			}
		}
		for _, z := range zones {
			if z.PlaylistID != "" && !plSeen[z.PlaylistID] {
				plSeen[z.PlaylistID] = true
				if pl, err := s.repo.GetPlaylist(ctx, z.PlaylistID); err == nil && pl.WorkspaceID == wsModel.ID {
					rawItems := pl.Items
					if strings.TrimSpace(pl.SmartRule) != "" {
						if resolved, rErr := resolveSmartPlaylistItems(ctx, s.repo, wsModel.ID, pl); rErr == nil {
							rawItems = resolved
						} else {
							rawItems = []protocol.PlaylistItemSpec{}
						}
					}
					effectiveItems := make([]protocol.PlaylistItemSpec, 0, len(rawItems))
					for _, item := range rawItems {
						if !s.workspaceItemAllowed(ctx, wsModel.ID, item) {
							continue
						}
						if item.MediaID != "" {
							if a, aErr := s.repo.GetMediaAsset(ctx, item.MediaID); aErr == nil {
								apLow := strings.ToLower(strings.TrimSpace(a.ApprovalStatus))
								if a.ArchivedAt != "" || apLow == "pending" || apLow == "rejected" {
									continue
								}
							}
						}
						effectiveItems = append(effectiveItems, item)
					}
					playlists = append(playlists, protocol.PlaylistSpec{
						ID:                         pl.ID,
						Name:                       pl.Name,
						SyncEnabled:                pl.SyncEnabled,
						EpochAnchorMs:              pl.EpochAnchorMs,
						DefaultTransition:          pl.DefaultTransition,
						DefaultTransitionDirection: pl.DefaultTransitionDirection,
						Items:                      effectiveItems,
					})
					for _, item := range effectiveItems {
						collectItemAssets(item)
					}
				}
			} else if z.PlaylistID == "" && z.FixedItem != nil {
				collectItemAssets(*z.FixedItem)
			}
		}
	}

	outputs, _ := s.repo.ListDisplayOutputs(ctx, dev.ID)
	displayOutputSpecs := make([]protocol.DisplayOutputSpec, 0, len(outputs))
	matchedOutputTemplateID := ""
	var matchedOutput *db.DisplayOutput
	for i := range outputs {
		o := outputs[i]
		if o.WorkspaceID != wsModel.ID || !s.workspaceTemplateAllowed(ctx, wsModel.ID, o.TemplateID) || !s.workspacePlaylistAllowed(ctx, wsModel.ID, o.PlaylistID) {
			continue
		}
		spec := protocol.DisplayOutputSpec{
			ID:          o.ID,
			OutputPort:  o.OutputPort,
			Name:        o.Name,
			TemplateID:  o.TemplateID,
			PlaylistID:  o.PlaylistID,
			Resolution:  o.Resolution,
			Orientation: o.Orientation,
			XOffset:     o.XOffset,
			YOffset:     o.YOffset,
			Mode:        o.Mode,
			BezelConfig: o.BezelConfig,
			Enabled:     o.Enabled,
		}
		if o.Mode == "extended_videowall" {
			cx, cy, cw, ch, _, _ := computeExtendedOutputCrop(o, dev.Resolution)
			spec.CropX = cx
			spec.CropY = cy
			spec.CropW = cw
			spec.CropH = ch
		}
		displayOutputSpecs = append(displayOutputSpecs, spec)
		if outputQuery != "" && o.Enabled && (strings.EqualFold(o.OutputPort, outputQuery) || o.ID == outputQuery) {
			cp := o
			matchedOutput = &cp
			if o.TemplateID != "" {
				matchedOutputTemplateID = o.TemplateID
			}
		}
	}

	activeTemplateID := dev.TemplateID
	if matchedOutputTemplateID != "" {
		activeTemplateID = matchedOutputTemplateID
	}
	if matchedOutput != nil && matchedOutput.TemplateID == "" && matchedOutput.PlaylistID != "" {
		tw, th := videowall.ParseResolutionPx(matchedOutput.Resolution)
		if tw <= 0 || th <= 0 {
			tw, th = 1920, 1080
		}
		tplSpec = protocol.TemplateSpec{
			ID:     "out-tpl-" + matchedOutput.ID,
			Name:   matchedOutput.Name,
			Width:  tw,
			Height: th,
			Zones: []protocol.ZoneSpec{
				{
					ID:           "out-main-" + matchedOutput.ID,
					Name:         matchedOutput.OutputPort,
					X:            0,
					Y:            0,
					W:            1,
					H:            1,
					ZIndex:       1,
					Fit:          "cover",
					AudioEnabled: matchedOutput.XOffset == 0 && matchedOutput.YOffset == 0,
					Volume:       100,
					PlaylistID:   matchedOutput.PlaylistID,
				},
			},
		}
		collectTemplateAssets(tplSpec.Zones)
	} else if activeTemplateID != "" {
		if tpl, err := s.repo.GetTemplate(ctx, activeTemplateID); err == nil && tpl.WorkspaceID == wsModel.ID {
			tplSpec = protocol.TemplateSpec{
				ID:     tpl.ID,
				Name:   tpl.Name,
				Width:  tpl.Width,
				Height: tpl.Height,
				Zones:  tpl.Zones,
			}
			collectTemplateAssets(tpl.Zones)
		}
	}

	// Videowall tile orchestration: compute crop geometry for extended_videowall output OR workspace videowalls
	var videowallTileSpec *protocol.VideowallTileSpec
	if matchedOutput != nil && matchedOutput.Mode == "extended_videowall" {
		cropX, cropY, cropW, cropH, tileW, tileH := computeExtendedOutputCrop(*matchedOutput, dev.Resolution)
		videowallTileSpec = &protocol.VideowallTileSpec{
			WallID:       "ext-" + matchedOutput.ID,
			WallName:     matchedOutput.Name,
			Orientation:  matchedOutput.Orientation,
			TileWidthPx:  tileW,
			TileHeightPx: tileH,
			CropX:        cropX,
			CropY:        cropY,
			CropW:        cropW,
			CropH:        cropH,
		}
	} else if walls, vwErr := s.repo.ListVideowalls(ctx, wsModel.ID); vwErr == nil && matchedOutputTemplateID == "" && (matchedOutput == nil || matchedOutput.PlaylistID == "") {
		for _, wall := range walls {
			wallForDevice := wall
			if len(wall.Tiles) > 0 {
				if devWPx, devHPx := videowall.ParseResolutionPx(dev.Resolution); devWPx > 0 && devHPx > 0 {
					updatedTiles := make([]videowall.WallTilePlacement, len(wall.Tiles))
					copy(updatedTiles, wall.Tiles)
					changed := false
					for i := range updatedTiles {
						if updatedTiles[i].DeviceID == dev.ID && (updatedTiles[i].WidthPx <= 0 || updatedTiles[i].HeightPx <= 0) {
							updatedTiles[i].WidthPx = devWPx
							updatedTiles[i].HeightPx = devHPx
							changed = true
						}
					}
					if changed {
						wallForDevice.Tiles = updatedTiles
					}
				}
			}
			tile, matched, tileErr := videowall.ComputeDeviceTileCrop(wallForDevice, dev.ID)
			if tileErr != nil || !matched {
				continue
			}
			videowallTileSpec = &protocol.VideowallTileSpec{
				WallID:              wall.ID,
				WallName:            wall.Name,
				Row:                 tile.Row,
				Col:                 tile.Col,
				Rows:                wall.Rows,
				Cols:                wall.Cols,
				Orientation:         tile.Orientation,
				Rotation:            tile.Rotation,
				TileWidthPx:         tile.WidthPx,
				TileHeightPx:        tile.HeightPx,
				TileWidthMM:         tile.TileWidthMM,
				TileHeightMM:        tile.TileHeightMM,
				CropX:               tile.CropX,
				CropY:               tile.CropY,
				CropW:               tile.CropW,
				CropH:               tile.CropH,
				TotalCanvasWidthMM:  tile.TotalCanvasWidthMM,
				TotalCanvasHeightMM: tile.TotalCanvasHeightMM,
			}
			if wall.PlaylistID != "" {
				vwW, vwH := videowall.CanvasAspectPx(wallForDevice)
				isPrimaryAudio := (tile.Row == 0 && tile.Col == 0) || (tile.OffsetXMM == 0 && tile.OffsetYMM == 0)
				tplSpec = protocol.TemplateSpec{
					ID:     "vw-tpl-" + wall.ID,
					Name:   wall.Name,
					Width:  vwW,
					Height: vwH,
					Zones: []protocol.ZoneSpec{
						{
							ID:           "vw-main",
							Name:         wall.Name,
							X:            0,
							Y:            0,
							W:            1,
							H:            1,
							ZIndex:       1,
							Fit:          "cover",
							AudioEnabled: isPrimaryAudio,
							Volume:       80,
							PlaylistID:   wall.PlaylistID,
						},
					},
				}
				collectTemplateAssets(tplSpec.Zones)
			}
			break
		}
	}

	// Offline Wayfinder building graphs embedded in manifest
	var wayfinderBuildings []wayfinder.Building
	if bldgs, wfErr := s.repo.ListWayfinderBuildings(ctx, wsModel.ID); wfErr == nil {
		for _, b := range bldgs {
			g := b.Graph
			if g.ID == "" {
				g.ID = b.ID
			}
			wayfinderBuildings = append(wayfinderBuildings, g)
		}
	}

	var extraTemplates []protocol.TemplateSpec
	var tplSchedules []protocol.TemplateScheduleSpec
	extraTplSeen := map[string]bool{tplSpec.ID: true}
	if allScheds, err := s.repo.ListTemplateSchedules(ctx, wsModel.ID); err == nil {
		for _, sc := range allScheds {
			if !s.workspaceTemplateAllowed(ctx, wsModel.ID, sc.TemplateID) {
				continue
			}
			if !sc.Enabled {
				continue
			}
			if len(sc.TargetDeviceIDs) > 0 && !containsStr(sc.TargetDeviceIDs, dev.ID) {
				continue
			}
			if strings.TrimSpace(sc.TargetTagExpr) != "" {
				matched, mErr := tagexpr.Matches(sc.TargetTagExpr, dev.Tags)
				if mErr != nil || !matched {
					continue
				}
			}
			tplSchedules = append(tplSchedules, protocol.TemplateScheduleSpec{
				ID:         sc.ID,
				Name:       sc.Name,
				TemplateID: sc.TemplateID,
				StartDate:  sc.StartDate,
				EndDate:    sc.EndDate,
				DaysOfWeek: sc.DaysOfWeek,
				StartHHMM:  sc.StartHHMM,
				EndHHMM:    sc.EndHHMM,
				TimeMode:   sc.TimeMode,
				Priority:   sc.Priority,
				Enabled:    sc.Enabled,
			})
			if !extraTplSeen[sc.TemplateID] {
				if extraTpl, err := s.repo.GetTemplate(ctx, sc.TemplateID); err == nil && extraTpl.WorkspaceID == wsModel.ID {
					extraTplSeen[sc.TemplateID] = true
					extraTemplates = append(extraTemplates, protocol.TemplateSpec{
						ID:     extraTpl.ID,
						Name:   extraTpl.Name,
						Width:  extraTpl.Width,
						Height: extraTpl.Height,
						Zones:  extraTpl.Zones,
					})
					collectTemplateAssets(extraTpl.Zones)
				}
			}
		}
	}
	for _, o := range outputs {
		if o.WorkspaceID != wsModel.ID || !s.workspaceTemplateAllowed(ctx, wsModel.ID, o.TemplateID) || !s.workspacePlaylistAllowed(ctx, wsModel.ID, o.PlaylistID) {
			continue
		}
		if !o.Enabled {
			continue
		}
		if o.TemplateID == "" && o.PlaylistID != "" {
			synID := "out-tpl-" + o.ID
			if !extraTplSeen[synID] {
				extraTplSeen[synID] = true
				tw, th := videowall.ParseResolutionPx(o.Resolution)
				if tw <= 0 || th <= 0 {
					tw, th = 1920, 1080
				}
				synTpl := protocol.TemplateSpec{
					ID:     synID,
					Name:   o.Name,
					Width:  tw,
					Height: th,
					Zones: []protocol.ZoneSpec{
						{
							ID:           "out-main-" + o.ID,
							Name:         o.OutputPort,
							X:            0,
							Y:            0,
							W:            1,
							H:            1,
							ZIndex:       1,
							Fit:          "cover",
							AudioEnabled: o.XOffset == 0 && o.YOffset == 0,
							Volume:       100,
							PlaylistID:   o.PlaylistID,
						},
					},
				}
				extraTemplates = append(extraTemplates, synTpl)
				collectTemplateAssets(synTpl.Zones)
			}
			continue
		}
		if o.TemplateID == "" || extraTplSeen[o.TemplateID] {
			continue
		}
		if extraTpl, err := s.repo.GetTemplate(ctx, o.TemplateID); err == nil && extraTpl.WorkspaceID == wsModel.ID {
			extraTplSeen[o.TemplateID] = true
			extraTemplates = append(extraTemplates, protocol.TemplateSpec{
				ID:     extraTpl.ID,
				Name:   extraTpl.Name,
				Width:  extraTpl.Width,
				Height: extraTpl.Height,
				Zones:  extraTpl.Zones,
			})
			collectTemplateAssets(extraTpl.Zones)
		}
	}

	// Include active Phase 2 ZoneOverrides targeting this device
	var zoneOverrides []protocol.ZoneOverrideSpec
	if allOverrides, err := s.repo.ListZoneOverrides(ctx, wsModel.ID); err == nil {
		for _, ov := range allOverrides {
			if !ov.Enabled || !s.workspaceTemplateAllowed(ctx, wsModel.ID, ov.TemplateID) || !s.workspaceItemAllowed(ctx, wsModel.ID, protocol.PlaylistItemSpec{MediaID: ov.MediaID}) {
				continue
			}
			if len(ov.TargetDeviceIDs) > 0 && !containsStr(ov.TargetDeviceIDs, dev.ID) {
				continue
			}
			if strings.TrimSpace(ov.TargetTagExpr) != "" {
				matched, mErr := tagexpr.Matches(ov.TargetTagExpr, dev.Tags)
				if mErr != nil || !matched {
					continue
				}
			}
			if ov.MediaID != "" {
				if asset, err := s.repo.GetMediaAsset(ctx, ov.MediaID); err == nil && asset.WorkspaceID == wsModel.ID {
					apLow := strings.ToLower(strings.TrimSpace(asset.ApprovalStatus))
					if asset.ArchivedAt != "" || apLow == "pending" || apLow == "rejected" {
						continue
					}
					if _, exists := assetMap[ov.MediaID]; !exists {
						selMime, selSHA, selSize := selectBestAssetVariant(*asset, dev.TelemetryJSON, dev.Resolution)
						assetMap[ov.MediaID] = protocol.AssetSpec{
							ID:           asset.ID,
							Filename:     asset.Filename,
							MimeType:     selMime,
							SizeBytes:    selSize,
							DurationMs:   asset.DurationMs,
							SHA256Hash:   selSHA,
							DownloadPath: "/api/v1/device/blobs/" + selSHA,
							Tags:         asset.Tags,
							HasAudio:     asset.HasAudio,
							ChromaKey:    asset.ChromaKey,
							ValidFrom:    asset.ValidFrom,
							ExpiresAt:    asset.ExpiresAt,
						}
					}
				}
			}
			zoneOverrides = append(zoneOverrides, protocol.ZoneOverrideSpec{
				ID:             ov.ID,
				Name:           ov.Name,
				ZoneID:         ov.ZoneID,
				TemplateID:     ov.TemplateID,
				MediaID:        ov.MediaID,
				Type:           ov.MediaType,
				URL:            ov.URL,
				StartTimeUTC:   ov.StartTimeUTC,
				EndTimeUTC:     ov.EndTimeUTC,
				RecurrenceRule: ov.RecurrenceRule,
				DailyStartHHMM: ov.DailyStartHHMM,
				DailyEndHHMM:   ov.DailyEndHHMM,
				TimeMode:       ov.TimeMode,
				Priority:       ov.Priority,
				Enabled:        ov.Enabled,
			})
			if ov.TemplateID != "" && !extraTplSeen[ov.TemplateID] {
				if extraTpl, tErr := s.repo.GetTemplate(ctx, ov.TemplateID); tErr == nil && extraTpl.WorkspaceID == wsModel.ID {
					extraTplSeen[ov.TemplateID] = true
					extraTemplates = append(extraTemplates, protocol.TemplateSpec{
						ID:     extraTpl.ID,
						Name:   extraTpl.Name,
						Width:  extraTpl.Width,
						Height: extraTpl.Height,
						Zones:  extraTpl.Zones,
					})
					collectTemplateAssets(extraTpl.Zones)
				}
			}
			collectPluginWidgetAssets(ov.URL)
		}
	}

	audioLayer := s.buildAudioLayerForDevice(ctx, wsModel.ID, dev, assetMap)

	if doohConfigs, dErr := s.repo.ListAdvDOOHVastConfigs(ctx, wsModel.ID); dErr == nil {
		for _, dc := range doohConfigs {
			if !dc.Enabled || dc.CachedCreative == nil || dc.CachedCreative.Blocked || dc.CachedCreative.CachedMediaSHA256 == "" {
				continue
			}
			cr := dc.CachedCreative
			key := "adv-dooh-" + dc.ID
			if _, exists := assetMap[key]; exists {
				continue
			}
			assetMap[key] = protocol.AssetSpec{
				ID:           key,
				Filename:     "dooh-" + dc.Slug,
				MimeType:     cr.MimeType,
				SizeBytes:    cr.CachedMediaSizeBytes,
				DurationMs:   int64(cr.DurationSec) * 1000,
				SHA256Hash:   cr.CachedMediaSHA256,
				DownloadPath: "/api/v1/device/blobs/" + cr.CachedMediaSHA256,
				Tags:         []string{"adv-dooh", "slug:" + dc.Slug},
			}
		}
	}

	assets := make([]protocol.AssetSpec, 0, len(assetMap))
	for _, a := range assetMap {
		assets = append(assets, a)
	}
	if playlists == nil {
		playlists = []protocol.PlaylistSpec{}
	}

	var devCfgSpec *protocol.DeviceConfigSpec
	if devCfg, cfgErr := s.repo.GetDeviceConfig(ctx, dev.ID); cfgErr == nil {
		effectiveKioskHash := devCfg.KioskUnlockPasswordHash
		if effectiveKioskHash == "" && dev.GroupID != "" {
			if grp, grpErr := s.repo.GetGroup(ctx, dev.GroupID); grpErr == nil && grp.WorkspaceID == wsModel.ID {
				effectiveKioskHash = grp.KioskUnlockPasswordHash
			}
		}
		if effectiveKioskHash == "" {
			effectiveKioskHash = wsModel.KioskUnlockPasswordHash
		}
		devCfgSpec = &protocol.DeviceConfigSpec{
			RotationDegrees:         devCfg.RotationDegrees,
			MasterVolume:            devCfg.MasterVolume,
			BandwidthKbps:           devCfg.BandwidthKbps,
			ScreenshotIntervalSec:   devCfg.ScreenshotIntervalSec,
			Resolution:              devCfg.Resolution,
			NTPServer:               devCfg.NTPServer,
			Fullscreen:              devCfg.Fullscreen,
			AlwaysOnTop:             devCfg.AlwaysOnTop,
			KioskMode:               devCfg.KioskMode,
			ForceTemplateResolution: devCfg.ForceTemplateResolution,
			DisplayFit:              devCfg.DisplayFit,
			LetterboxColor:          devCfg.LetterboxColor,
			KioskUnlockPasswordHash: effectiveKioskHash,
			EmergencyArrowDirection: devCfg.EmergencyArrowDirection,
			EdgeCacheURL:            devCfg.EdgeCacheURL,
			EdgeCacheToken:          devCfg.EdgeCacheToken,
		}
	}

	var bwSpec *protocol.BandwidthPolicySpec
	if bwPol, bwErr := s.repo.GetBandwidthPolicy(ctx, dev.WorkspaceID); bwErr == nil {
		if bwPol.MaxBytesPerSec > 0 || bwPol.WindowStartHHMM != "" || bwPol.PauseOutsideWindow {
			bwSpec = &protocol.BandwidthPolicySpec{
				WindowStartHHMM:    bwPol.WindowStartHHMM,
				WindowEndHHMM:      bwPol.WindowEndHHMM,
				TimeMode:           bwPol.TimeMode,
				MaxBytesPerSec:     bwPol.MaxBytesPerSec,
				BypassForEmergency: bwPol.BypassForEmergency,
				PauseOutsideWindow: bwPol.PauseOutsideWindow,
			}
		}
	}

	var pwrSpec *protocol.PowerScheduleSpec
	if rawPwr, pwrErr := s.repo.GetDevicePowerSchedule(ctx, dev.ID); pwrErr == nil && len(rawPwr) > 2 {
		var pwrDTO struct {
			Enabled      bool   `json:"enabled"`
			WakeHHMM     string `json:"wake_hhmm"`
			OnHHMM       string `json:"on_hhmm"`
			SleepHHMM    string `json:"sleep_hhmm"`
			OffHHMM      string `json:"off_hhmm"`
			DaysOfWeek   []int  `json:"days_of_week"`
			Days         []int  `json:"days"`
			TimeMode     string `json:"time_mode"`
			DefaultInput string `json:"default_input"`
		}
		if json.Unmarshal(rawPwr, &pwrDTO) == nil {
			wake := pwrDTO.WakeHHMM
			if wake == "" {
				wake = pwrDTO.OnHHMM
			}
			sleep := pwrDTO.SleepHHMM
			if sleep == "" {
				sleep = pwrDTO.OffHHMM
			}
			days := pwrDTO.DaysOfWeek
			if len(days) == 0 {
				days = pwrDTO.Days
			}
			if pwrDTO.Enabled || wake != "" || sleep != "" {
				pwrSpec = &protocol.PowerScheduleSpec{
					Enabled:      pwrDTO.Enabled,
					WakeHHMM:     wake,
					SleepHHMM:    sleep,
					DaysOfWeek:   days,
					TimeMode:     pwrDTO.TimeMode,
					DefaultInput: pwrDTO.DefaultInput,
				}
			}
		}
	}

	activeHashSet := make(map[string]struct{}, len(assets))
	for _, a := range assets {
		activeHashSet[strings.ToLower(a.SHA256Hash)] = struct{}{}
	}
	var purgedAssetHashes []string
	if purgedList, pErr := s.repo.ListPurgedMediaHashes(ctx, wsModel.ID); pErr == nil {
		for _, h := range purgedList {
			nh := strings.ToLower(strings.TrimSpace(h))
			if nh == "" {
				continue
			}
			if _, stillActive := activeHashSet[nh]; !stillActive {
				purgedAssetHashes = append(purgedAssetHashes, nh)
			}
		}
	}

	fallbackLabel := wsModel.Name
	fallbackSpec := protocol.FallbackSpec{
		Mode:  "built_in_brand",
		Label: fallbackLabel,
	}
	s.hooksMu.RLock()
	bp := s.brandingProvider
	s.hooksMu.RUnlock()
	if bp == nil {
		bp = hooks.CommunityBrandingProvider{}
	}
	if brand, bErr := bp.ResolveBranding(ctx, wsModel.ID, requestHost); bErr == nil {
		if strings.TrimSpace(brand.BrandName) != "" && brand.BrandName != "WhySignage" {
			fallbackSpec.Label = brand.BrandName
		}
		fallbackSpec.Subtitle = brand.Subtitle
		fallbackSpec.LogoURL = brand.LogoURL
		fallbackSpec.PrimaryColor = brand.PrimaryColor
		fallbackSpec.HidePoweredBy = brand.HidePoweredBy
	}

	s.appendOpsDataSources(ctx, wsModel.ID, &dataSources)
	s.appendTrainDataSources(ctx, wsModel.ID, &dataSources)
	s.appendAdvDataSources(ctx, wsModel.ID, &dataSources)
	s.populateImplicitZonePluginPermissions(ctx, wsModel.ID, playlists, zoneOverrides, &tplSpec, extraTemplates)

	return protocol.Manifest{
		Version:            1,
		ManifestID:         fmt.Sprintf("man-%d", time.Now().UTC().UnixMilli()),
		WorkspaceID:        wsModel.ID,
		DeviceID:           dev.ID,
		IssuedAtUTC:        time.Now().UTC().Format(time.RFC3339),
		Locale:             wsModel.DefaultLocale,
		Template:           tplSpec,
		ExtraTemplates:     extraTemplates,
		TemplateSchedules:  tplSchedules,
		Playlists:          playlists,
		Assets:             assets,
		ZoneOverrides:      zoneOverrides,
		DeviceConfig:       devCfgSpec,
		BandwidthPolicy:    bwSpec,
		PowerSchedule:      pwrSpec,
		Fallback:           fallbackSpec,
		DataSources:        dataSources,
		VideowallTile:      videowallTileSpec,
		WayfinderBuildings: wayfinderBuildings,
		PurgedAssetHashes:  purgedAssetHashes,
		HasLocation:        dev.Lat != nil && dev.Lng != nil,
		DeviceMode:         db.NormalizeDeviceMode(dev.DeviceMode),
		AudioLayer:         audioLayer,
		DisplayOutputs:     displayOutputSpecs,
	}
}

func (s *Server) populateImplicitZonePluginPermissions(
	ctx context.Context,
	workspaceID string,
	playlists []protocol.PlaylistSpec,
	zoneOverrides []protocol.ZoneOverrideSpec,
	primaryTpl *protocol.TemplateSpec,
	extraTpls []protocol.TemplateSpec,
) {
	if s == nil || s.repo == nil || strings.TrimSpace(workspaceID) == "" {
		return
	}
	// A display without a plugin zone needs no plugin metadata. Resolve once
	// per manifest so that updates and revocations are never cached across requests.
	var permsByPluginID map[string][]string
	loadPermissions := func() map[string][]string {
		installed, err := s.repo.ListEnabledPluginManifests(ctx, workspaceID)
		if err != nil || len(installed) == 0 {
			return nil
		}
		permsByPluginID := make(map[string][]string, len(installed))
		for _, p := range installed {

			var perms []string
			if strings.TrimSpace(p.ManifestJSON) != "" {
				var man plugin.Manifest
				if json.Unmarshal([]byte(p.ManifestJSON), &man) == nil && len(man.Permissions) > 0 {
					perms = man.Permissions
				}
			}
			if len(perms) == 0 {
				if entry, ok := pluginstore.FindByID(p.ID); ok && len(entry.Manifest.Permissions) > 0 {
					perms = entry.Manifest.Permissions
				}
			}
			if len(perms) > 0 {
				permsByPluginID[p.ID] = perms
			}
		}
		return permsByPluginID
	}
	plItems := make(map[string][]protocol.PlaylistItemSpec, len(playlists))
	for _, pl := range playlists {
		plItems[pl.ID] = pl.Items
	}
	applyToTemplate := func(tpl *protocol.TemplateSpec) {
		if tpl == nil {
			return
		}
		for zi := range tpl.Zones {
			z := &tpl.Zones[zi]
			if len(z.AllowedActions) > 0 {
				continue
			}
			var urls []string
			for _, it := range plItems[z.PlaylistID] {
				if strings.TrimSpace(it.URL) != "" {
					urls = append(urls, it.URL)
				}
			}
			if z.FixedItem != nil && strings.TrimSpace(z.FixedItem.URL) != "" {
				urls = append(urls, z.FixedItem.URL)
			}
			for _, ov := range zoneOverrides {
				if !ov.Enabled || strings.TrimSpace(ov.URL) == "" {
					continue
				}
				if ov.ZoneID != "" && ov.ZoneID != z.ID {
					continue
				}
				if ov.TemplateID != "" && ov.TemplateID != tpl.ID {
					continue
				}
				urls = append(urls, ov.URL)
			}
			if len(urls) == 0 {
				continue
			}
			seen := make(map[string]struct{})
			var derived []string
			for _, u := range urls {
				pid := extractDevicePluginID(u)
				if pid == "" {
					continue
				}
				if permsByPluginID == nil {
					permsByPluginID = loadPermissions()
					if permsByPluginID == nil {
						permsByPluginID = map[string][]string{}
					}
				}
				for _, perm := range permsByPluginID[pid] {
					clean := strings.TrimSpace(perm)
					if clean == "" {
						continue
					}
					if _, dup := seen[clean]; dup {
						continue
					}
					seen[clean] = struct{}{}
					derived = append(derived, clean)
				}
			}
			if len(derived) > 0 {
				z.AllowedActions = derived
			}
		}
	}
	applyToTemplate(primaryTpl)
	for i := range extraTpls {
		applyToTemplate(&extraTpls[i])
	}
}

type throttledReadSeeker struct {
	tr io.Reader
	rs io.ReadSeeker
}

func (t *throttledReadSeeker) Read(p []byte) (int, error) {
	return t.tr.Read(p)
}

func (t *throttledReadSeeker) Seek(offset int64, whence int) (int64, error) {
	return t.rs.Seek(offset, whence)
}

const whySignageSDKJS = `(function(){
  if (window.WhySignage && window.WhySignage.__initialized && window.WhySignage.version === '2.28.0') return;
  var existing = window.WhySignage || {};
  var listeners = existing._listeners || {};
  var ctx = Object.assign({ deviceId: 'unpaired', workspaceId: 'default', zoneId: 'main', locale: (navigator.language || 'it'), allowedPermissions: [], config: {} }, window.__WHYSIGNAGE_CONTEXT__ || {});
  var cfg = (ctx.config && typeof ctx.config === 'object') ? ctx.config : (existing._config || {});
  ctx.config = cfg;
  function emitLocal(name, detail) {
    window.dispatchEvent(new CustomEvent('whysignage:' + name, { detail: detail }));
    var list = listeners[name] || [];
    for (var i = 0; i < list.length; i++) {
      try { list[i](detail); } catch (e) {}
    }
  }
  function resolveTrustedParentOrigin() {
    var candidates = [
      window.__WHYSIGNAGE_TRUSTED_PARENT_ORIGIN__,
      ctx.trustedParentOrigin,
      window.location && window.location.origin
    ];
    for (var i = 0; i < candidates.length; i++) {
      var raw = candidates[i];
      if (!raw || typeof raw !== 'string') continue;
      try {
        var u = new URL(raw);
        var loopback = u.hostname === 'localhost' || u.hostname === '127.0.0.1' || u.hostname === '[::1]';
        if ((u.protocol === 'https:' || (u.protocol === 'http:' && (loopback || raw === window.location.origin))) && raw === u.origin) {
          return u.origin;
        }
      } catch (e) {}
    }
    return '';
  }
  function sendNative(action, params, deeplinkUri) {
    var payload = Object.assign({ action: action, params: params || {} }, deeplinkUri ? { uri: deeplinkUri } : {});
    if (window.WhySignageNative && typeof window.WhySignageNative.postMessage === 'function') {
      try {
        window.WhySignageNative.postMessage(JSON.stringify(payload));
        return Promise.resolve({ dispatched: true, transport: 'native' });
      } catch (e) {
        return Promise.resolve({ dispatched: false, transport: 'native' });
      }
    }
    if (window.parent && window.parent !== window) {
      var targetOrigin = resolveTrustedParentOrigin();
      if (!targetOrigin) {
        return Promise.resolve({ dispatched: false, transport: 'none', reason: 'untrusted_parent_origin' });
      }
      try {
        return new Promise(function(resolve) {
          var requestId = 'ws-' + Date.now() + '-' + Math.random();
          function done(ok) {
            clearTimeout(timer);
            window.removeEventListener('message', ack);
            resolve({ dispatched: ok, transport: 'postMessage' });
          }
          function ack(e) {
            if (e.source === window.parent && e.origin === targetOrigin && e.data &&
                e.data.type === 'response' && e.data.id === requestId) done(e.data.ok === true);
          }
          var timer = setTimeout(function(){done(false);}, 3000);
          window.addEventListener('message', ack);
          try {
            window.parent.postMessage({ type:'whysignage:widget_event', id:requestId, action:action, name:action,
              payload:deeplinkUri ? { uri:deeplinkUri } : (params || {}) }, targetOrigin);
          } catch(e) { done(false); }
        });
      } catch (e) {
        return Promise.resolve({ dispatched: false, transport: 'postMessage' });
      }
    }
    return Promise.resolve({ dispatched: false, transport: 'none' });
  }
  function buildDeeplink(path, q) {
    var qs = [];
    for (var k in q) {
      if (Object.prototype.hasOwnProperty.call(q, k) && q[k] !== undefined && q[k] !== null) {
        qs.push(encodeURIComponent(k) + '=' + encodeURIComponent(String(q[k])));
      }
    }
    return 'whysignage://' + path + (qs.length ? '?' + qs.join('&') : '');
  }
  window.WhySignage = Object.assign(existing, {
    _initialized: true,
    __initialized: true,
    version: '2.28.0',
    init: function(opts) {
      if (opts && Array.isArray(opts.permissions)) ctx.allowedPermissions = opts.permissions;
      return Promise.resolve({ initialized: true, version: '2.28.0' });
    },
    getContext: function() { return Object.assign({}, ctx, { config: cfg }); },
    getConfig: function() { return cfg; },
    on: function(ev, fn) {
      listeners[ev] = listeners[ev] || [];
      listeners[ev].push(fn);
      return function() { listeners[ev] = (listeners[ev] || []).filter(function(f){ return f !== fn; }); };
    },
    emitEvent: function(name, payload) {
      return sendNative('events.emit', { name: name, meta: JSON.stringify(payload || {}) }, buildDeeplink('events/emit', { name: name, meta: JSON.stringify(payload || {}) }));
    },
    triggerZone: function(zoneId, mediaId, url) {
      emitLocal('trigger', { zone_id: zoneId, media_id: mediaId, url: url });
    },
    playlist: { switch: function(id, zone) { return sendNative('playlist.switch', { id: id, zone: zone }, buildDeeplink('playlist/switch', { id: id, zone: zone })); } },
    template: { load: function(id) { return sendNative('template.load', { id: id }, buildDeeplink('template/load', { id: id })); } },
    zone: {
      setMuted: function(zone, muted) { return sendNative('zone.mute', { zone: zone, muted: !!muted }, buildDeeplink('zone/mute', { zone: zone, muted: !!muted })); },
      setVolume: function(zone, volume) { return sendNative('zone.volume', { zone: zone, volume: Number(volume) }, buildDeeplink('zone/volume', { zone: zone, volume: Number(volume) })); }
    },
    wayfinder: {
      open: function(destOrBuilding, optsOrDest) {
        var bldg = (optsOrDest && typeof optsOrDest === 'object' && optsOrDest.buildingId) ? optsOrDest.buildingId : (typeof optsOrDest === 'string' ? destOrBuilding : ((cfg && cfg.building_id) || 'bldg-hq'));
        var dest = (typeof optsOrDest === 'string') ? optsOrDest : destOrBuilding;
        var params = { id: bldg, building: bldg, dest: dest };
        return sendNative('wayfinder.open', params, buildDeeplink('wayfinder/open', params));
      }
    },
    events: {
      emit: function(name, payload) { return window.WhySignage.emitEvent(name, payload); },
      on: function(ev, fn) { return window.WhySignage.on(ev, fn); }
    },
    storage: {
      get: function(key) { try { return Promise.resolve(window.localStorage.getItem('whysignage:' + key)); } catch (e) { return Promise.resolve(null); } },
      set: function(key, val) { try { window.localStorage.setItem('whysignage:' + key, String(val)); } catch (e) {} return sendNative('storage.kv', { key: key, value: String(val) }); },
      remove: function(key) { try { window.localStorage.removeItem('whysignage:' + key); } catch (e) {} return sendNative('storage.kv', { key: key, op: 'delete' }); }
    },
    locale: { set: function(loc) { return sendNative('locale.set', { lang: loc, loc: loc }, buildDeeplink('locale/set', { lang: loc, loc: loc })); } },
    http: { fetch: function(url, opts) { return sendNative('network.http', Object.assign({ url: url }, opts || {}), buildDeeplink('network/http', { url: url, method: (opts && opts.method) || 'GET' })); } },
    videowall: { syncStatus: function(st) { return sendNative('videowall.sync', st || {}, buildDeeplink('videowall/sync', st || {})); } },
    ai: {
      reportPresence: function(occupancyCount, dwellMsAvg, extra) {
        var p = Object.assign({ sensor_kind: 'vision_anonymous', occupancy_count: Number(occupancyCount || 0), dwell_ms_avg: Number(dwellMsAvg || 0) }, extra || {});
        return sendNative('ai.vision.anonymous', p, buildDeeplink('ai/vision/anonymous', p));
      },
      reportAnonymousAudience: function(p) {
        var pay = Object.assign({ sensor_kind: 'vision_anonymous' }, p || {});
        return sendNative('ai.vision.anonymous', pay, buildDeeplink('ai/vision/anonymous', pay));
      },
      emitVoiceIntent: function(p) {
        var pay = Object.assign({ sensor_kind: 'voice_local' }, p || {});
        return sendNative('ai.voice.local', pay, buildDeeplink('ai/voice/local', pay));
      },
      getTelemetry: function() { return sendNative('ai.getTelemetry', {}); },
      voiceAsk: function(p) { return sendNative('ai.voice.ask', p || {}); }
    },
    sensors: { emitReading: function(p) { return sendNative('sensors.read', p || {}, buildDeeplink('sensors/read', p || {})); } }
  });
  window.addEventListener('message', function(e) {
    if (!e || !e.data || !window.parent || e.source !== window.parent) return;
    var trusted = resolveTrustedParentOrigin();
    if (!trusted || e.origin !== trusted) return;
    if (e.data.type === 'whysignage:plugin_config' && e.data.config) {
      cfg = e.data.config;
      ctx.config = cfg;
      emitLocal('config', cfg);
    }
  });
  if (cfg.proxy_token && (ctx.pluginId === 'com.whysignage.auth-dashboard-proxy' || ctx.pluginId === 'com.whysignage.grafana')) {
    function refreshProxy() {
      fetch(window.location.href, { cache:'no-store', mode:'same-origin', headers:{'X-WhySignage-Refresh-Proxy':'1'} })
        .then(function(res){ if(!res.ok) throw new Error('device authentication required'); return res.json(); })
        .then(function(result){
          if (!result.token) throw new Error('missing token');
          delete cfg.server_url;
          cfg.proxy_token = result.token;
          emitLocal('config',cfg);
          setTimeout(refreshProxy, 45*60*1000);
        }).catch(function(){setTimeout(refreshProxy,60000);});
    }
    setTimeout(refreshProxy,45*60*1000);
  }
  emitLocal('ready', { version: '2.28.0' });
})();
`

func (s *Server) handleServeSDKJS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write([]byte(whySignageSDKJS))
}

// emergencyBlobAllowed checks the active server-owned assignment rather than
// trusting a device-supplied query flag to bypass its bandwidth policy.
func (s *Server) emergencyBlobAllowed(ctx context.Context, dev *db.Device, sha string, now time.Time) bool {
	overrides, err := s.repo.ListZoneOverrides(ctx, dev.WorkspaceID)
	if err != nil {
		return false
	}
	for _, ov := range overrides {
		if !ov.Enabled || ov.Priority < protocol.PriorityEmergency || ov.MediaID == "" ||
			(len(ov.TargetDeviceIDs) != 0 && !containsStr(ov.TargetDeviceIDs, dev.ID)) {
			continue
		}
		start, startErr := time.Parse(time.RFC3339, ov.StartTimeUTC)
		end, endErr := time.Parse(time.RFC3339, ov.EndTimeUTC)
		if startErr != nil || endErr != nil || now.Before(start) || !now.Before(end) ||
			ov.RecurrenceRule != "" || ov.DailyStartHHMM != "" || ov.DailyEndHHMM != "" {
			continue
		}
		if strings.TrimSpace(ov.TargetTagExpr) != "" {
			if ok, err := tagexpr.Matches(ov.TargetTagExpr, dev.Tags); err != nil || !ok {
				continue
			}
		}
		asset, err := s.repo.GetMediaAsset(ctx, ov.MediaID)
		if err != nil || asset.WorkspaceID != dev.WorkspaceID || asset.ArchivedAt != "" ||
			strings.EqualFold(asset.ApprovalStatus, "pending") || strings.EqualFold(asset.ApprovalStatus, "rejected") {
			continue
		}
		_, expectedSHA, _ := selectBestAssetVariant(*asset, dev.TelemetryJSON, dev.Resolution)
		if strings.EqualFold(expectedSHA, sha) {
			return true
		}
	}
	return false
}

func (s *Server) handleDeviceBlob(w http.ResponseWriter, r *http.Request) {
	dev, _ := r.Context().Value(ctxDevice).(*db.Device)
	shaHex := strings.ToLower(strings.TrimSpace(r.PathValue("sha256")))
	var effectiveRate int64
	if dev != nil {
		if okRef, _ := s.repo.WorkspaceReferencesSHA256(r.Context(), dev.WorkspaceID, shaHex); !okRef {
			writeError(w, http.StatusNotFound, "blob not found")
			return
		}
		emergency := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("emergency")), "true") &&
			s.emergencyBlobAllowed(r.Context(), dev, shaHex, time.Now().UTC())
		if pol, pErr := s.repo.GetBandwidthPolicy(r.Context(), dev.WorkspaceID); pErr == nil {
			if !pol.CanDownload(time.Now().UTC(), emergency) {
				w.Header().Set("Retry-After", "300")
				writeError(w, http.StatusTooManyRequests, "download paused outside configured bandwidth window")
				return
			}
			effectiveRate = pol.EffectiveRate(time.Now().UTC(), emergency)
		}
		if devCfg, cErr := s.repo.GetDeviceConfig(r.Context(), dev.ID); cErr == nil && devCfg.BandwidthKbps > 0 && !emergency {
			devBytesPerSec := int64(devCfg.BandwidthKbps) * 1024 / 8
			if devBytesPerSec > 0 && (effectiveRate == 0 || devBytesPerSec < effectiveRate) {
				effectiveRate = devBytesPerSec
			}
		}
	}
	rc, meta, err := s.cas.Open(r.Context(), shaHex)
	if err != nil {
		writeError(w, http.StatusNotFound, "blob not found")
		return
	}
	defer rc.Close()

	w.Header().Set("X-Content-SHA256", meta.SHA256)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	if effectiveRate > 0 {
		w.Header().Set("X-RateLimit-BytesPerSec", strconv.FormatInt(effectiveRate, 10))
	}
	if r.Header.Get("X-WhySignage-Authorize-Only") == "1" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var contentReader io.ReadSeeker = rc
	if effectiveRate > 0 {
		contentReader = &throttledReadSeeker{
			tr: storage.NewThrottledReader(r.Context(), rc, effectiveRate),
			rs: rc,
		}
	}
	http.ServeContent(w, r, meta.SHA256, time.Time{}, contentReader)
}

func (s *Server) handleDeviceTamperAlert(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	rawBody, _ := r.Context().Value(ctxRawBody).([]byte)
	var alert protocol.TamperAlertPayload
	_ = json.Unmarshal(rawBody, &alert)

	_ = s.repo.UpdateDeviceStatus(r.Context(), dev.ID, "tamper_alert", "")
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{
		WorkspaceID: dev.WorkspaceID,
		ActorID:     dev.ID,
		Action:      "TAMPER_DETECTED",
		TargetType:  "media_asset",
		TargetID:    alert.AssetID,
		Severity:    "critical",
		DetailsJSON: fmt.Sprintf(`{"expected_sha256":%q,"actual_sha256":%q,"quarantined_at":%q}`, alert.ExpectedSHA256, alert.ActualSHA256, alert.QuarantinedAt),
	})
	s.hub.BroadcastWorkspace(dev.WorkspaceID, "tamper_alert", map[string]any{
		"device_id": dev.ID,
		"alert":     alert,
	})
	s.dispatchNotifications(dev.WorkspaceID, "tamper", map[string]any{
		"device_id":       dev.ID,
		"device_name":     dev.Name,
		"asset_id":        alert.AssetID,
		"expected_sha256": alert.ExpectedSHA256,
		"actual_sha256":   alert.ActualSHA256,
		"quarantined_at":  alert.QuarantinedAt,
	})
	s.dispatchWASMPluginEvent(r.Context(), dev.WorkspaceID, "tamper_alert", map[string]any{
		"device_id":       dev.ID,
		"asset_id":        alert.AssetID,
		"expected_sha256": alert.ExpectedSHA256,
		"actual_sha256":   alert.ActualSHA256,
	})
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "recorded"})
}

func (s *Server) handleDeviceWS(w http.ResponseWriter, r *http.Request) {
	dev := r.Context().Value(ctxDevice).(*db.Device)
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	go func(wsID, devID, devName string) {
		evCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.dispatchWASMPluginEvent(evCtx, wsID, "device_online", map[string]any{
			"device_id": devID,
			"name":      devName,
		})
	}(dev.WorkspaceID, dev.ID, dev.Name)
	s.hub.RegisterDevice(r.Context(), dev, conn)
	go func(wsID, devID, devName string) {
		evCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.dispatchWASMPluginEvent(evCtx, wsID, "device_offline", map[string]any{
			"device_id": devID,
			"name":      devName,
		})
	}(dev.WorkspaceID, dev.ID, dev.Name)
}

func (s *Server) handleDashboardWS(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	perms := s.resolveUserPermissions(r.Context(), claims)
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	if claims.ExpiresAt != nil {
		_ = conn.SetReadDeadline(claims.ExpiresAt.Time)
	}
	s.hub.RegisterDashboard(conn, claims.WorkspaceID, perms)
}
