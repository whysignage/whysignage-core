package hub

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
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

func (tb *tokenBucket) consume(bytesCount int) {
	if tb == nil || bytesCount <= 0 {
		return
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
			return
		}
		needed := (float64(bytesCount) - tb.tokens) / tb.refillRate
		tb.mu.Unlock()
		time.Sleep(time.Duration(needed * float64(time.Second)))
	}
}

type serverEntry struct {
	serverID string
	pubEd    ed25519.PublicKey
	pubX25519 string
	conn     *websocket.Conn
	writeMu  sync.Mutex
	bucket   *tokenBucket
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
	rateLimitRPM     int
	logger           *slog.Logger
	upgrader         websocket.Upgrader

	mu      sync.RWMutex
	servers map[string]*serverEntry
	clients map[string]*clientEntry

	limiter *ratelimit.Limiter
}

// NewHub initializes a Relay Hub. Set bandwidthCapMbps=0 for unlimited Tier 2 self-hosted operation.
func NewHub(bandwidthCapMbps, rateLimitRPM int, logger *slog.Logger) *Hub {
	if logger == nil {
		logger = slog.Default()
	}
	if rateLimitRPM <= 0 {
		rateLimitRPM = 120
	}
	return &Hub{
		bandwidthCapMbps: bandwidthCapMbps,
		rateLimitRPM:     rateLimitRPM,
		logger:           logger,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
		servers: make(map[string]*serverEntry),
		clients: make(map[string]*clientEntry),
		limiter: ratelimit.New(rateLimitRPM, rateLimitRPM*3, time.Minute),
	}
}

// SetSubnetRateLimit configures the per-subnet (/24 IPv4, /48 IPv6) request limit per minute.
func (h *Hub) SetSubnetRateLimit(maxPerSubnet int) {
	h.limiter.SetSubnetLimit(maxPerSubnet)
}

func extractClientIP(r *http.Request) string {
	if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); fwd != "" {
		if first, _, ok := strings.Cut(fwd, ","); ok {
			return strings.TrimSpace(first)
		}
		return fwd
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
	mux.HandleFunc("GET /ws/server", h.handleServerWS)
	mux.HandleFunc("GET /ws/client", h.handleClientWS)
	return mux
}

func (h *Hub) handleStats(w http.ResponseWriter, r *http.Request) {
	h.mu.RLock()
	srvCount := len(h.servers)
	cliCount := len(h.clients)
	h.mu.RUnlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"connected_servers":  srvCount,
		"active_sessions":    cliCount,
		"bandwidth_cap_mbps": h.bandwidthCapMbps,
		"active_bans":        h.limiter.ActiveBans(time.Now()),
	})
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

	entry := &serverEntry{
		serverID:  reg.ServerID,
		pubEd:     pubEd,
		pubX25519: reg.ServerX25519,
		conn:      conn,
		bucket:    newTokenBucket(h.bandwidthCapMbps),
	}

	h.mu.Lock()
	if prev, ok := h.servers[reg.ServerID]; ok {
		_ = prev.conn.Close()
	}
	h.servers[reg.ServerID] = entry
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		if cur, ok := h.servers[reg.ServerID]; ok && cur == entry {
			delete(h.servers, reg.ServerID)
		}
		h.mu.Unlock()
	}()

	if err := entry.writeEnv(protocol.RelayEnvelope{Type: "registered", ServerID: reg.ServerID}); err != nil {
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
		if cli == nil {
			continue
		}
		// Apply Tier 1 fair-use throttling only to bulk media frames; control frames remain unthrottled.
		if env.FrameClass == "media" && entry.bucket != nil {
			entry.bucket.consume(len(env.CiphertextB64))
		}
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
		h.mu.Unlock()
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
