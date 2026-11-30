package hub

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/enterprise"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/ratelimit"
)

type tokenBucket struct {
	tokens     float64
	maxTokens  float64
	refillRate float64 // bytes per second
	lastRefill time.Time
	mu         sync.Mutex
}

func newTokenBucket(mbps int) *tokenBucket {
	if mbps <= 0 {
		return nil
	}
	bps := float64(mbps) * 1_000_000.0 / 8.0
	return &tokenBucket{
		tokens:     bps,
		maxTokens:  bps * 2,
		refillRate: bps,
		lastRefill: time.Now(),
	}
}

func (tb *tokenBucket) consume(done <-chan struct{}, bytesCount int) bool {
	if tb == nil || bytesCount <= 0 {
		return true
	}
	for {
		tb.mu.Lock()
		now := time.Now()
		elapsed := now.Sub(tb.lastRefill).Seconds()
		tb.tokens += elapsed * tb.refillRate
		if tb.tokens > tb.maxTokens {
			tb.tokens = tb.maxTokens
		}
		tb.lastRefill = now
		if tb.tokens >= float64(bytesCount) {
			tb.tokens -= float64(bytesCount)
			tb.mu.Unlock()
			return true
		}
		needed := (float64(bytesCount) - tb.tokens) / tb.refillRate
		tb.mu.Unlock()
		wait := time.Duration(needed * float64(time.Second))
		if wait < time.Millisecond {
			wait = time.Millisecond
		}
		select {
		case <-done:
			return false
		case <-time.After(wait):
		}
	}
}

type relayMediaJob struct {
	cli *clientEntry
	env protocol.RelayEnvelope
}

type serverEntry struct {
	serverID         string
	pubEd            ed25519.PublicKey
	pubX25519        string
	conn             *websocket.Conn
	writeMu          sync.Mutex
	bucket           *tokenBucket
	tier             string
	effectiveCapMbps int
	mediaQueue       chan relayMediaJob
	done             chan struct{}
}

func (se *serverEntry) writeEnv(env protocol.RelayEnvelope) error {
	se.writeMu.Lock()
	defer se.writeMu.Unlock()
	_ = se.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return se.conn.WriteJSON(env)
}

type clientEntry struct {
	sessionID string
	serverID  string
	conn      *websocket.Conn
	writeMu   sync.Mutex
}

func (ce *clientEntry) writeEnv(env protocol.RelayEnvelope) error {
	ce.writeMu.Lock()
	defer ce.writeMu.Unlock()
	_ = ce.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return ce.conn.WriteJSON(env)
}

// Hub implements the Tier 1/2 Rendezvous & E2E Relay router.
// Payloads stay end-to-end encrypted between server and player; the relay cannot decrypt data.
type Hub struct {
	bandwidthCapMbps int
	proCapMbps       int
	rateLimitRPM     int
	region           string
	licensePubKey    ed25519.PublicKey
	logger           *slog.Logger
	upgrader         websocket.Upgrader

	mu            sync.RWMutex
	servers       map[string]*serverEntry
	pinnedServers map[string]string
	statePath     string
	clients       map[string]*clientEntry

	limiter              *ratelimit.Limiter
	mediaBytesRelayed    atomic.Int64
	controlFramesRelayed atomic.Int64
	throttledFrames      atomic.Int64
}

// NewHub initializes a Relay Hub. Set bandwidthCapMbps=0 for unlimited Tier 2 self-hosted operation.
func NewHub(bandwidthCapMbps, rateLimitRPM int, logger *slog.Logger) *Hub {
	if logger == nil {
		logger = slog.Default()
	}
	if rateLimitRPM <= 0 {
		rateLimitRPM = 120
	}
	h := &Hub{
		bandwidthCapMbps: bandwidthCapMbps,
		proCapMbps:       0,
		rateLimitRPM:     rateLimitRPM,
		region:           "default",
		logger:           logger,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
		servers:       make(map[string]*serverEntry),
		pinnedServers: make(map[string]string),
		statePath:     strings.TrimSpace(os.Getenv("RELAY_STATE_PATH")),
		clients:       make(map[string]*clientEntry),
		limiter:       ratelimit.New(rateLimitRPM, rateLimitRPM*3, time.Minute),
	}
	h.loadPinnedState()
	return h
}

func (h *Hub) loadPinnedState() {
	if h.statePath == "" {
		return
	}
	raw, err := os.ReadFile(h.statePath)
	if err != nil {
		return
	}
	var m map[string]string
	if json.Unmarshal(raw, &m) == nil && len(m) > 0 {
		h.mu.Lock()
		for k, v := range m {
			h.pinnedServers[k] = v
		}
		h.mu.Unlock()
	}
}

func (h *Hub) savePinnedStateLocked() {
	if h.statePath == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(h.statePath), 0o755)
	raw, err := json.MarshalIndent(h.pinnedServers, "", "  ")
	if err != nil {
		return
	}
	tmp := h.statePath + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, h.statePath)
	}
}

// SetRegion configures the geographic region label reported in stats, handshakes, and Prometheus metrics.
func (h *Hub) SetRegion(region string) {
	if r := strings.TrimSpace(region); r != "" {
		h.mu.Lock()
		h.region = r
		h.mu.Unlock()
	}
}

// SetLicensePublicKey configures the vendor Ed25519 public key used to verify Relay Pro licenses.
func (h *Hub) SetLicensePublicKey(pub ed25519.PublicKey) {
	h.mu.Lock()
	h.licensePubKey = append(ed25519.PublicKey(nil), pub...)
	h.mu.Unlock()
}

// SetProBandwidthCapMbps sets the bandwidth cap for authenticated Relay Pro servers (0 = unlimited).
func (h *Hub) SetProBandwidthCapMbps(mbps int) {
	h.mu.Lock()
	h.proCapMbps = max(0, mbps)
	h.mu.Unlock()
}

func (h *Hub) resolveServerTier(reg protocol.RelayEnvelope) (tier string, capMbps int, region string) {
	h.mu.RLock()
	baseCap := h.bandwidthCapMbps
	proCap := h.proCapMbps
	pub := h.licensePubKey
	region = h.region
	h.mu.RUnlock()

	if baseCap <= 0 {
		return "self_hosted", 0, region
	}
	if len(pub) == ed25519.PublicKeySize &&
		strings.TrimSpace(reg.LicenseClaimsB64) != "" &&
		strings.TrimSpace(reg.LicenseSigB64) != "" {
		claims, err := enterprise.VerifyLicense(enterprise.SignedLicense{
			ClaimsB64:    strings.TrimSpace(reg.LicenseClaimsB64),
			SignatureB64: strings.TrimSpace(reg.LicenseSigB64),
		}, pub, time.Now().UTC())
		if err == nil && (strings.EqualFold(claims.Tier, "enterprise") ||
			strings.EqualFold(claims.Tier, "agency") ||
			strings.EqualFold(claims.Tier, "pro") ||
			slices.Contains(claims.Features, "relay_pro")) {
			return "relay_pro", proCap, region
		}
	}
	return "community", baseCap, region
}

// SetSubnetRateLimit configures the per-subnet (/24 IPv4, /48 IPv6) request limit per minute.
func (h *Hub) SetSubnetRateLimit(maxPerSubnet int) {
	h.limiter.SetSubnetLimit(maxPerSubnet)
}

func extractClientIP(r *http.Request) string {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_PROXY_HEADERS")), "true") {
		if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); fwd != "" {
			if first, _, ok := strings.Cut(fwd, ","); ok {
				return strings.TrimSpace(first)
			}
			return fwd
		}
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

func (h *Hub) allowIPWithRetryAfter(r *http.Request, now time.Time) (bool, time.Duration) {
	return h.limiter.AllowWithRetryAfter(extractClientIP(r), now)
}

func writeRateLimited(w http.ResponseWriter, retryAfter time.Duration) {
	sec := max(1, int(math.Ceil(retryAfter.Seconds())))
	w.Header().Set("Retry-After", strconv.Itoa(sec))
	http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
}

// Handler returns the Relay HTTP/WebSocket handler.
func (h *Hub) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","service":"whysignage-relay"}`))
	})
	mux.HandleFunc("GET /api/v1/relay/stats", h.handleStats)
	mux.HandleFunc("GET /metrics", h.handleMetrics)
	mux.HandleFunc("GET /ws/server", h.handleServerWS)
	mux.HandleFunc("GET /ws/client", h.handleClientWS)
	return mux
}

func (h *Hub) handleStats(w http.ResponseWriter, r *http.Request) {
	h.mu.RLock()
	srvCount := len(h.servers)
	cliCount := len(h.clients)
	region := h.region
	tiers := map[string]int{"community": 0, "relay_pro": 0, "self_hosted": 0}
	for _, s := range h.servers {
		if s.tier != "" {
			tiers[s.tier]++
		}
	}
	h.mu.RUnlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"region":                 region,
		"connected_servers":      srvCount,
		"active_sessions":        cliCount,
		"bandwidth_cap_mbps":     h.bandwidthCapMbps,
		"active_bans":            h.limiter.ActiveBans(time.Now()),
		"tiers":                  tiers,
		"media_bytes_relayed":    h.mediaBytesRelayed.Load(),
		"control_frames_relayed": h.controlFramesRelayed.Load(),
		"throttled_frames":       h.throttledFrames.Load(),
	})
}

func (h *Hub) handleMetrics(w http.ResponseWriter, r *http.Request) {
	h.mu.RLock()
	region := h.region
	cliCount := len(h.clients)
	tiers := map[string]int{"community": 0, "relay_pro": 0, "self_hosted": 0}
	for _, s := range h.servers {
		if s.tier != "" {
			tiers[s.tier]++
		}
	}
	h.mu.RUnlock()

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	var b strings.Builder
	b.WriteString("# HELP whysignage_relay_connected_servers Connected server tunnels by region and tier\n")
	b.WriteString("# TYPE whysignage_relay_connected_servers gauge\n")
	for _, tier := range []string{"community", "relay_pro", "self_hosted"} {
		fmt.Fprintf(&b, "whysignage_relay_connected_servers{region=%q,tier=%q} %d\n", region, tier, tiers[tier])
	}
	fmt.Fprintf(&b, "# TYPE whysignage_relay_active_sessions gauge\nwhysignage_relay_active_sessions{region=%q} %d\n", region, cliCount)
	fmt.Fprintf(&b, "# TYPE whysignage_relay_media_bytes_total counter\nwhysignage_relay_media_bytes_total{region=%q} %d\n", region, h.mediaBytesRelayed.Load())
	fmt.Fprintf(&b, "# TYPE whysignage_relay_control_frames_total counter\nwhysignage_relay_control_frames_total{region=%q} %d\n", region, h.controlFramesRelayed.Load())
	fmt.Fprintf(&b, "# TYPE whysignage_relay_throttled_frames_total counter\nwhysignage_relay_throttled_frames_total{region=%q} %d\n", region, h.throttledFrames.Load())
	fmt.Fprintf(&b, "# TYPE whysignage_relay_active_bans gauge\nwhysignage_relay_active_bans{region=%q} %d\n", region, h.limiter.ActiveBans(time.Now()))
	_, _ = w.Write([]byte(b.String()))
}

func (h *Hub) handleServerWS(w http.ResponseWriter, r *http.Request) {
	if ok, retryAfter := h.allowIPWithRetryAfter(r, time.Now()); !ok {
		writeRateLimited(w, retryAfter)
		return
	}
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	var reg protocol.RelayEnvelope
	if err := conn.ReadJSON(&reg); err != nil || reg.Type != "register_server" || reg.ServerID == "" {
		return
	}
	pubBytes, err := wscrypto.DecodeBase64(reg.ServerPubB64)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		_ = conn.WriteJSON(protocol.RelayEnvelope{Type: "error", Error: "invalid server ed25519 key"})
		return
	}
	pubEd := ed25519.PublicKey(pubBytes)

	nonceRaw := make([]byte, 16)
	_, _ = rand.Read(nonceRaw)
	nonce := hex.EncodeToString(nonceRaw)

	if err := conn.WriteJSON(protocol.RelayEnvelope{
		Type:     "auth_challenge",
		ServerID: reg.ServerID,
		Nonce:    nonce,
	}); err != nil {
		return
	}

	var auth protocol.RelayEnvelope
	if err := conn.ReadJSON(&auth); err != nil || auth.Type != "auth_response" {
		return
	}
	sig, err := wscrypto.DecodeBase64(auth.SignatureB64)
	if err != nil || !wscrypto.VerifyEd25519(pubEd, []byte("whysignage-relay-auth:"+reg.ServerID+":"+nonce), sig) {
		_ = conn.WriteJSON(protocol.RelayEnvelope{Type: "error", Error: "server ownership proof failed"})
		return
	}

	tier, effectiveCap, region := h.resolveServerTier(reg)
	entry := &serverEntry{
		serverID:         reg.ServerID,
		pubEd:            pubEd,
		pubX25519:        reg.ServerX25519,
		conn:             conn,
		bucket:           newTokenBucket(effectiveCap),
		tier:             tier,
		effectiveCapMbps: effectiveCap,
		mediaQueue:       make(chan relayMediaJob, 256),
		done:             make(chan struct{}),
	}

	mediaDone := make(chan struct{})
	go func() {
		defer close(mediaDone)
		for job := range entry.mediaQueue {
			if entry.bucket != nil {
				h.throttledFrames.Add(1)
				if !entry.bucket.consume(entry.done, len(job.env.CiphertextB64)) {
					return
				}
			}
			_ = job.cli.writeEnv(job.env)
		}
	}()

	h.mu.Lock()
	if pinnedPub, pinned := h.pinnedServers[reg.ServerID]; pinned && pinnedPub != reg.ServerPubB64 {
		h.mu.Unlock()
		_ = conn.WriteJSON(protocol.RelayEnvelope{Type: "error", Error: "server_id pinned to a different public key"})
		return
	}
	h.pinnedServers[reg.ServerID] = reg.ServerPubB64
	h.savePinnedStateLocked()
	if prev, ok := h.servers[reg.ServerID]; ok {
		_ = prev.conn.Close()
	}
	h.servers[reg.ServerID] = entry
	h.mu.Unlock()

	defer func() {
		close(entry.done)
		close(entry.mediaQueue)
		<-mediaDone
		h.mu.Lock()
		if cur, ok := h.servers[reg.ServerID]; ok && cur == entry {
			delete(h.servers, reg.ServerID)
		}
		h.mu.Unlock()
	}()

	if err := entry.writeEnv(protocol.RelayEnvelope{
		Type:             "registered",
		ServerID:         reg.ServerID,
		Tier:             tier,
		EffectiveCapMbps: effectiveCap,
		Region:           region,
	}); err != nil {
		return
	}

	for {
		var env protocol.RelayEnvelope
		if err := conn.ReadJSON(&env); err != nil {
			return
		}
		if env.SessionID == "" {
			continue
		}
		h.mu.RLock()
		cli := h.clients[env.SessionID]
		h.mu.RUnlock()
		if cli == nil || cli.serverID != reg.ServerID {
			continue
		}
		// Apply Tier 1 fair-use throttling off the read loop so control frames are never blocked by bulk media.
		if env.FrameClass == "media" {
			h.mediaBytesRelayed.Add(int64(len(env.CiphertextB64)))
			select {
			case entry.mediaQueue <- relayMediaJob{cli: cli, env: env}:
			default:
				h.throttledFrames.Add(1)
			}
			continue
		}
		h.controlFramesRelayed.Add(1)
		_ = cli.writeEnv(env)
	}
}

func (h *Hub) handleClientWS(w http.ResponseWriter, r *http.Request) {
	if ok, retryAfter := h.allowIPWithRetryAfter(r, time.Now()); !ok {
		writeRateLimited(w, retryAfter)
		return
	}
	serverID := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("server_id")))
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	sidBytes := make([]byte, 12)
	_, _ = rand.Read(sidBytes)
	sessionID := "ses-" + hex.EncodeToString(sidBytes)

	h.mu.RLock()
	srv := h.servers[serverID]
	h.mu.RUnlock()
	if srv == nil {
		// Uniform response without enumerating other servers
		_ = conn.WriteJSON(protocol.RelayEnvelope{Type: "session_unavailable", SessionID: sessionID})
		return
	}

	cli := &clientEntry{sessionID: sessionID, serverID: serverID, conn: conn}
	h.mu.Lock()
	h.clients[sessionID] = cli
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		delete(h.clients, sessionID)
		target := h.servers[serverID]
		h.mu.Unlock()
		if target != nil {
			_ = target.writeEnv(protocol.RelayEnvelope{
				Type:      "client_close",
				ServerID:  serverID,
				SessionID: sessionID,
			})
		}
	}()

	_ = cli.writeEnv(protocol.RelayEnvelope{
		Type:         "session_ready",
		ServerID:     serverID,
		SessionID:    sessionID,
		ServerPubB64: wscrypto.EncodeBase64(srv.pubEd),
		ServerX25519: srv.pubX25519,
	})

	for {
		var env protocol.RelayEnvelope
		if err := conn.ReadJSON(&env); err != nil {
			return
		}
		env.ServerID = serverID
		env.SessionID = sessionID
		h.mu.RLock()
		target := h.servers[serverID]
		h.mu.RUnlock()
		if target == nil {
			return
		}
		if err := target.writeEnv(env); err != nil {
			return
		}
	}
}
