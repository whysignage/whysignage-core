package tunnel

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
)

// Identity carries the workspace server identity and keys needed to authenticate and terminate E2E tunnels.
type Identity struct {
	ServerID         string
	PubEd25519B64    string
	PrivEd25519B64   string
	PubX25519B64     string
	PrivX25519B64    string
	LicenseClaimsB64 string
	LicenseSigB64    string
}

// VirtualWSOpener bridges E2E relay-tunneled device WebSocket frames into the central WS hub.
type VirtualWSOpener func(ctx context.Context, path string, headers map[string]string, push func(any) error, closeFn func()) (onMsg func([]byte), cleanup func(), statusCode int, errMsg string)

type virtualWSSession struct {
	onMsg   func([]byte)
	cleanup func()
}

// Connector maintains an outbound authenticated WebSocket connection to whysignage-relay,
// enabling zero-config client access via Server ID without opening router ports.
type Connector struct {
	relayURL         string
	id               Identity
	edPriv           ed25519.PrivateKey
	xPriv            *ecdh.PrivateKey
	handler          http.Handler
	wsOpener         VirtualWSOpener
	logger           *slog.Logger
	mu               sync.Mutex
	sessions         map[string][]byte
	wsSessions       map[string]*virtualWSSession
	activeConn       *websocket.Conn
	negotiatedTier   string
	negotiatedRegion string
	effectiveCapMbps int
	writeMu          sync.Mutex
	relaySem         chan struct{}
}

// Tier returns the negotiated relay service tier ("community", "self_hosted", or "relay_pro").
func (c *Connector) Tier() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.negotiatedTier
}

// NewConnector creates a relay tunnel connector for server Identity id.
func NewConnector(relayURL string, id Identity, handler http.Handler, logger *slog.Logger) (*Connector, error) {
	edBytes, err := wscrypto.DecodeBase64(id.PrivEd25519B64)
	if err != nil {
		return nil, err
	}
	xBytes, err := wscrypto.DecodeBase64(id.PrivX25519B64)
	if err != nil {
		return nil, err
	}
	xPriv, err := ecdh.X25519().NewPrivateKey(xBytes)
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Connector{
		relayURL:   strings.TrimRight(relayURL, "/"),
		id:         id,
		edPriv:     ed25519.PrivateKey(edBytes),
		xPriv:      xPriv,
		handler:    handler,
		logger:     logger,
		sessions:   make(map[string][]byte),
		wsSessions: make(map[string]*virtualWSSession),
		relaySem:   make(chan struct{}, 32),
	}, nil
}

// SetVirtualWSOpener registers a callback used to attach tunneled device WS sessions to the central WS hub.
func (c *Connector) SetVirtualWSOpener(fn VirtualWSOpener) {
	c.mu.Lock()
	c.wsOpener = fn
	c.mu.Unlock()
}

// Run connects and reconnects to the relay until ctx is canceled.
func (c *Connector) Run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		if err := c.connectOnce(ctx); err != nil && ctx.Err() == nil {
			c.logger.Warn("relay tunnel disconnected, reconnecting", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func (c *Connector) connectOnce(ctx context.Context) error {
	wsURL := c.relayURL
	if strings.HasPrefix(wsURL, "http://") {
		wsURL = "ws://" + strings.TrimPrefix(wsURL, "http://")
	} else if strings.HasPrefix(wsURL, "https://") {
		wsURL = "wss://" + strings.TrimPrefix(wsURL, "https://")
	}
	wsURL += "/ws/server"

	dialer := *websocket.DefaultDialer
	dialer.TLSClientConfig = pqc.M2MClientTLSConfig(nil)
	conn, _, err := dialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.activeConn = conn
	c.mu.Unlock()
	defer func() {
		c.closeAllWSSessions()
		c.mu.Lock()
		if c.activeConn == conn {
			c.activeConn = nil
		}
		c.mu.Unlock()
		_ = conn.Close()
	}()

	if err := c.writeEnvelope(conn, protocol.RelayEnvelope{
		Type:             "register_server",
		ServerID:         c.id.ServerID,
		ServerPubB64:     c.id.PubEd25519B64,
		ServerX25519:     c.id.PubX25519B64,
		LicenseClaimsB64: c.id.LicenseClaimsB64,
		LicenseSigB64:    c.id.LicenseSigB64,
	}); err != nil {
		return err
	}

	var challenge protocol.RelayEnvelope
	if err := conn.ReadJSON(&challenge); err != nil {
		return err
	}
	if challenge.Type != "auth_challenge" || challenge.Nonce == "" {
		return errors.New("unexpected relay challenge message")
	}
	sig := wscrypto.SignEd25519(c.edPriv, []byte("whysignage-relay-auth:"+c.id.ServerID+":"+challenge.Nonce))
	if err := c.writeEnvelope(conn, protocol.RelayEnvelope{
		Type:         "auth_response",
		ServerID:     c.id.ServerID,
		SignatureB64: wscrypto.EncodeBase64(sig),
	}); err != nil {
		return err
	}

	var registered protocol.RelayEnvelope
	if err := conn.ReadJSON(&registered); err != nil {
		return err
	}
	if registered.Type != "registered" {
		return errors.New("relay rejected server registration: " + registered.Error)
	}
	c.mu.Lock()
	c.negotiatedTier = registered.Tier
	c.negotiatedRegion = registered.Region
	c.effectiveCapMbps = registered.EffectiveCapMbps
	c.mu.Unlock()

	c.logger.Info("connected to whysignage-relay", "server_id", c.id.ServerID, "tier", registered.Tier, "region", registered.Region, "cap_mbps", registered.EffectiveCapMbps)

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		var env protocol.RelayEnvelope
		if err := conn.ReadJSON(&env); err != nil {
			return err
		}
		switch env.Type {
		case "client_handshake":
			c.handleClientHandshake(conn, env)
		case "client_close":
			c.closeWSSession(env.SessionID)
			c.mu.Lock()
			delete(c.sessions, env.SessionID)
			c.mu.Unlock()
		case "relay_data":
			if c.relaySem == nil {
				c.handleRelayData(conn, env)
			} else {
				c.relaySem <- struct{}{}
				go func(e protocol.RelayEnvelope) {
					defer func() { <-c.relaySem }()
					c.handleRelayData(conn, e)
				}(env)
			}
		}
	}
}

func (c *Connector) closeWSSession(sessionID string) {
	c.mu.Lock()
	vs := c.wsSessions[sessionID]
	delete(c.wsSessions, sessionID)
	c.mu.Unlock()
	if vs != nil && vs.cleanup != nil {
		vs.cleanup()
	}
}

func (c *Connector) closeAllWSSessions() {
	c.mu.Lock()
	all := make([]*virtualWSSession, 0, len(c.wsSessions))
	for _, vs := range c.wsSessions {
		all = append(all, vs)
	}
	c.wsSessions = make(map[string]*virtualWSSession)
	c.mu.Unlock()
	for _, vs := range all {
		if vs != nil && vs.cleanup != nil {
			vs.cleanup()
		}
	}
}

func (c *Connector) writeEnvelope(conn *websocket.Conn, env protocol.RelayEnvelope) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return conn.WriteJSON(env)
}

func (c *Connector) handleClientHandshake(conn *websocket.Conn, env protocol.RelayEnvelope) {
	clientPubBytes, err := wscrypto.DecodeBase64(env.ClientX25519)
	if err != nil {
		return
	}
	clientPub, err := ecdh.X25519().NewPublicKey(clientPubBytes)
	if err != nil {
		return
	}
	key, err := wscrypto.DeriveSessionKey(c.xPriv, clientPub, []byte(env.SessionID), "whysignage-relay-e2e-v1")
	if err != nil {
		return
	}
	c.mu.Lock()
	c.sessions[env.SessionID] = key
	c.mu.Unlock()

	xSig := wscrypto.SignEd25519(c.edPriv, []byte("whysignage-x25519:"+c.id.ServerID+":"+env.SessionID+":"+c.id.PubX25519B64))
	_ = c.writeEnvelope(conn, protocol.RelayEnvelope{
		Type:         "server_handshake_ack",
		ServerID:     c.id.ServerID,
		SessionID:    env.SessionID,
		ServerX25519: c.id.PubX25519B64,
		SignatureB64: wscrypto.EncodeBase64(xSig),
		FrameClass:   "control",
	})
}

func (c *Connector) handleRelayData(conn *websocket.Conn, env protocol.RelayEnvelope) {
	c.mu.Lock()
	key, ok := c.sessions[env.SessionID]
	c.mu.Unlock()
	if !ok {
		return
	}

	ct, err := wscrypto.DecodeBase64(env.CiphertextB64)
	if err != nil {
		return
	}
	plain, err := wscrypto.DecryptEnvelope(key, ct, []byte(env.SessionID))
	if err != nil {
		return
	}

	var reqMsg protocol.TunnelHTTPRequest
	if err := json.Unmarshal(plain, &reqMsg); err != nil {
		return
	}

	if reqMsg.Method == "WS_OPEN" || reqMsg.Method == "WS_MSG" || reqMsg.Method == "WS_CLOSE" {
		c.handleTunnelWSFrame(conn, env.SessionID, key, reqMsg)
		return
	}

	var bodyBytes []byte
	if reqMsg.BodyB64 != "" {
		bodyBytes, _ = base64.StdEncoding.DecodeString(reqMsg.BodyB64)
	}

	httpReq, err := http.NewRequest(reqMsg.Method, reqMsg.Path, bytes.NewReader(bodyBytes))
	if err != nil {
		return
	}
	for k, v := range reqMsg.Headers {
		httpReq.Header.Set(k, v)
	}
	httpReq.RemoteAddr = "127.0.0.1:0"

	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, httpReq)
	resp := rec.Result()
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)

	respHeaders := make(map[string]string)
	for k, vals := range resp.Header {
		if len(vals) > 0 {
			respHeaders[k] = vals[0]
		}
	}
	frameClass := "control"
	if strings.HasPrefix(reqMsg.Path, "/api/v1/device/blobs/") {
		frameClass = "media"
	}

	const maxChunkRawBytes = 512 * 1024
	if len(respBody) <= maxChunkRawBytes {
		respPayload, _ := json.Marshal(protocol.TunnelHTTPResponse{
			RequestID:  reqMsg.RequestID,
			StatusCode: resp.StatusCode,
			Headers:    respHeaders,
			BodyB64:    base64.StdEncoding.EncodeToString(respBody),
		})
		sealed, sErr := wscrypto.EncryptEnvelope(key, respPayload, []byte(env.SessionID))
		if sErr != nil {
			return
		}
		_ = c.writeEnvelope(conn, protocol.RelayEnvelope{
			Type:          "relay_data",
			ServerID:      c.id.ServerID,
			SessionID:     env.SessionID,
			FrameClass:    frameClass,
			CiphertextB64: wscrypto.EncodeBase64(sealed),
		})
		return
	}

	totalChunks := (len(respBody) + maxChunkRawBytes - 1) / maxChunkRawBytes
	for i := 0; i < totalChunks; i++ {
		start := i * maxChunkRawBytes
		end := min(len(respBody), start+maxChunkRawBytes)
		chunkMsg := protocol.TunnelHTTPResponse{
			RequestID:  reqMsg.RequestID,
			StatusCode: resp.StatusCode,
			BodyB64:    base64.StdEncoding.EncodeToString(respBody[start:end]),
			ChunkIndex: i,
			ChunkTotal: totalChunks,
		}
		if i == 0 {
			chunkMsg.Headers = respHeaders
		}
		respPayload, _ := json.Marshal(chunkMsg)
		sealed, sErr := wscrypto.EncryptEnvelope(key, respPayload, []byte(env.SessionID))
		if sErr != nil {
			return
		}
		if wErr := c.writeEnvelope(conn, protocol.RelayEnvelope{
			Type:          "relay_data",
			ServerID:      c.id.ServerID,
			SessionID:     env.SessionID,
			FrameClass:    frameClass,
			CiphertextB64: wscrypto.EncodeBase64(sealed),
		}); wErr != nil {
			return
		}
	}
}

func (c *Connector) handleTunnelWSFrame(conn *websocket.Conn, sessionID string, key []byte, reqMsg protocol.TunnelHTTPRequest) {
	sendEncrypted := func(reqID string, status int, bodyBytes []byte) error {
		respPayload, _ := json.Marshal(protocol.TunnelHTTPResponse{
			RequestID:  reqID,
			StatusCode: status,
			BodyB64:    base64.StdEncoding.EncodeToString(bodyBytes),
		})
		sealed, err := wscrypto.EncryptEnvelope(key, respPayload, []byte(sessionID))
		if err != nil {
			return err
		}
		return c.writeEnvelope(conn, protocol.RelayEnvelope{
			Type:          "relay_data",
			ServerID:      c.id.ServerID,
			SessionID:     sessionID,
			FrameClass:    "control",
			CiphertextB64: wscrypto.EncodeBase64(sealed),
		})
	}

	switch reqMsg.Method {
	case "WS_OPEN":
		c.mu.Lock()
		opener := c.wsOpener
		c.mu.Unlock()
		if opener == nil {
			_ = sendEncrypted(reqMsg.RequestID, http.StatusNotImplemented, []byte("virtual ws bridge not configured"))
			return
		}
		pushFn := func(v any) error {
			raw, _ := json.Marshal(v)
			return sendEncrypted("ws_push", 200, raw)
		}
		closeFn := func() {
			_ = sendEncrypted("ws_close", 410, nil)
		}
		onMsg, cleanup, code, errMsg := opener(context.Background(), reqMsg.Path, reqMsg.Headers, pushFn, closeFn)
		if code != http.StatusSwitchingProtocols {
			_ = sendEncrypted(reqMsg.RequestID, code, []byte(errMsg))
			return
		}
		c.closeWSSession(sessionID)
		c.mu.Lock()
		c.wsSessions[sessionID] = &virtualWSSession{onMsg: onMsg, cleanup: cleanup}
		c.mu.Unlock()
		_ = sendEncrypted(reqMsg.RequestID, http.StatusSwitchingProtocols, []byte(`{"ws":"connected"}`))
	case "WS_MSG":
		var bodyBytes []byte
		if reqMsg.BodyB64 != "" {
			bodyBytes, _ = base64.StdEncoding.DecodeString(reqMsg.BodyB64)
		}
		c.mu.Lock()
		vs := c.wsSessions[sessionID]
		c.mu.Unlock()
		if vs != nil && vs.onMsg != nil && len(bodyBytes) > 0 {
			vs.onMsg(bodyBytes)
		}
	case "WS_CLOSE":
		c.closeWSSession(sessionID)
	}
}
