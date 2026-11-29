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

// Connector maintains an outbound authenticated WebSocket connection to whysignage-relay,
// enabling zero-config client access via Server ID without opening router ports.
type Connector struct {
	relayURL         string
	id               Identity
	edPriv           ed25519.PrivateKey
	xPriv            *ecdh.PrivateKey
	handler          http.Handler
	logger           *slog.Logger
	mu               sync.Mutex
	sessions         map[string][]byte
	negotiatedTier   string
	negotiatedRegion string
	effectiveCapMbps int
	writeMu          sync.Mutex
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
		relayURL: strings.TrimRight(relayURL, "/"),
		id:       id,
		edPriv:   ed25519.PrivateKey(edBytes),
		xPriv:    xPriv,
		handler:  handler,
		logger:   logger,
		sessions: make(map[string][]byte),
	}, nil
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

	conn, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return err
	}
	defer conn.Close()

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
		case "relay_data":
			c.handleRelayData(conn, env)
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

	_ = c.writeEnvelope(conn, protocol.RelayEnvelope{
		Type:         "server_handshake_ack",
		ServerID:     c.id.ServerID,
		SessionID:    env.SessionID,
		ServerX25519: c.id.PubX25519B64,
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
	respPayload, _ := json.Marshal(protocol.TunnelHTTPResponse{
		RequestID:  reqMsg.RequestID,
		StatusCode: resp.StatusCode,
		Headers:    respHeaders,
		BodyB64:    base64.StdEncoding.EncodeToString(respBody),
	})

	sealed, err := wscrypto.EncryptEnvelope(key, respPayload, []byte(env.SessionID))
	if err != nil {
		return
	}

	frameClass := "control"
	if strings.HasPrefix(reqMsg.Path, "/api/v1/device/blobs/") {
		frameClass = "media"
	}

	_ = c.writeEnvelope(conn, protocol.RelayEnvelope{
		Type:          "relay_data",
		ServerID:      c.id.ServerID,
		SessionID:     env.SessionID,
		FrameClass:    frameClass,
		CiphertextB64: wscrypto.EncodeBase64(sealed),
	})
}
