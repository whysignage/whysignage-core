package hub

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/tunnel"
)

func TestRelayE2ETunnelAndAntiSquatting(t *testing.T) {
	relayHub := NewHub(5, 120, nil)
	relaySrv := httptest.NewServer(relayHub.Handler())
	defer relaySrv.Close()

	// 1. Setup workspace + inner server handler
	edPub, edPriv, _ := wscrypto.GenerateEd25519KeyPair()
	xPriv, xPub, _ := wscrypto.GenerateX25519KeyPair()
	serverID := "srv-abcd-efgh-jkmn"
	wsIdentity := tunnel.Identity{
		ServerID:       serverID,
		PubEd25519B64:  wscrypto.EncodeBase64(edPub),
		PrivEd25519B64: wscrypto.EncodeBase64(edPriv),
		PubX25519B64:   wscrypto.EncodeBase64(xPub.Bytes()),
		PrivX25519B64:  wscrypto.EncodeBase64(xPriv.Bytes()),
	}

	innerHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","via":"e2e-tunnel"}`))
	})

	conn, err := tunnel.NewConnector(relaySrv.URL, wsIdentity, innerHandler, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go conn.Run(ctx)

	// Wait until server registers on relay
	wsBase := "ws" + strings.TrimPrefix(relaySrv.URL, "http")
	var cliWS *websocket.Conn
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		c, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/client?server_id="+serverID, nil)
		if err == nil {
			var ready protocol.RelayEnvelope
			if err := c.ReadJSON(&ready); err == nil && ready.Type == "session_ready" {
				cliWS = c
				break
			}
			_ = c.Close()
		}
		time.Sleep(50 * time.Millisecond)
	}
	if cliWS == nil {
		t.Fatal("client failed to attach to registered server via relay")
	}
	defer cliWS.Close()

	// 2. Client performs X25519 E2E handshake
	cliXPriv, cliXPub, _ := wscrypto.GenerateX25519KeyPair()
	if err := cliWS.WriteJSON(protocol.RelayEnvelope{
		Type:         "client_handshake",
		ClientX25519: wscrypto.EncodeBase64(cliXPub.Bytes()),
	}); err != nil {
		t.Fatal(err)
	}
	var ack protocol.RelayEnvelope
	if err := cliWS.ReadJSON(&ack); err != nil || ack.Type != "server_handshake_ack" {
		t.Fatalf("expected server_handshake_ack, got %+v (err=%v)", ack, err)
	}

	srvXPubBytes, _ := wscrypto.DecodeBase64(ack.ServerX25519)
	srvXPub, _ := ecdh.X25519().NewPublicKey(srvXPubBytes)
	sessionKey, err := wscrypto.DeriveSessionKey(cliXPriv, srvXPub, []byte(ack.SessionID), "whysignage-relay-e2e-v1")
	if err != nil {
		t.Fatal(err)
	}

	// 3. Send E2E-encrypted HTTP GET /healthz through the relay
	reqRaw, _ := json.Marshal(protocol.TunnelHTTPRequest{
		RequestID: "req-1",
		Method:    "GET",
		Path:      "/healthz",
	})
	sealed, _ := wscrypto.EncryptEnvelope(sessionKey, reqRaw, []byte(ack.SessionID))
	if err := cliWS.WriteJSON(protocol.RelayEnvelope{
		Type:          "relay_data",
		FrameClass:    "control",
		CiphertextB64: wscrypto.EncodeBase64(sealed),
	}); err != nil {
		t.Fatal(err)
	}

	var respEnv protocol.RelayEnvelope
	if err := cliWS.ReadJSON(&respEnv); err != nil {
		t.Fatal(err)
	}
	ctBytes, _ := wscrypto.DecodeBase64(respEnv.CiphertextB64)
	plain, err := wscrypto.DecryptEnvelope(sessionKey, ctBytes, []byte(ack.SessionID))
	if err != nil {
		t.Fatal(err)
	}
	var httpResp protocol.TunnelHTTPResponse
	_ = json.Unmarshal(plain, &httpResp)
	bodyBytes, _ := base64.StdEncoding.DecodeString(httpResp.BodyB64)
	if httpResp.StatusCode != 200 || !strings.Contains(string(bodyBytes), "e2e-tunnel") {
		t.Fatalf("unexpected tunneled response: status=%d body=%s", httpResp.StatusCode, string(bodyBytes))
	}

	// 4. Verify squatting attempt with wrong signature is rejected
	sqConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/server", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sqConn.Close()
	_ = sqConn.WriteJSON(protocol.RelayEnvelope{
		Type:         "register_server",
		ServerID:     serverID,
		ServerPubB64: wscrypto.EncodeBase64(edPub),
	})
	var ch protocol.RelayEnvelope
	_ = sqConn.ReadJSON(&ch)
	_ = sqConn.WriteJSON(protocol.RelayEnvelope{
		Type:         "auth_response",
		ServerID:     serverID,
		SignatureB64: wscrypto.EncodeBase64(make([]byte, 64)),
	})
	var errEnv protocol.RelayEnvelope
	if err := sqConn.ReadJSON(&errEnv); err != nil || errEnv.Type != "error" {
		t.Fatalf("expected relay error for forged server signature, got %+v", errEnv)
	}
}
