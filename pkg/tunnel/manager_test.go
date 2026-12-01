package tunnel_test

import (
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/tunnel"
)

func TestRelayManagerMultiTenantRoutingAndIdempotency(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}

	var mu sync.Mutex
	serverConns := make(map[string]*websocket.Conn)
	serverPubs := make(map[string]ed25519.PublicKey)

	relayMux := http.NewServeMux()
	relayMux.HandleFunc("/ws/server", func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		var reg protocol.RelayEnvelope
		if err := ws.ReadJSON(&reg); err != nil || reg.Type != "register_server" {
			_ = ws.Close()
			return
		}
		pubBytes, _ := wscrypto.DecodeBase64(reg.ServerPubB64)
		nonce := "nonce-" + reg.ServerID
		_ = ws.WriteJSON(protocol.RelayEnvelope{
			Type:  "auth_challenge",
			Nonce: nonce,
		})
		var authResp protocol.RelayEnvelope
		if err := ws.ReadJSON(&authResp); err != nil || authResp.Type != "auth_response" {
			_ = ws.Close()
			return
		}
		sig, _ := wscrypto.DecodeBase64(authResp.SignatureB64)
		msg := []byte("whysignage-relay-auth:" + reg.ServerID + ":" + nonce)
		if !wscrypto.VerifyEd25519(ed25519.PublicKey(pubBytes), msg, sig) {
			_ = ws.WriteJSON(protocol.RelayEnvelope{Type: "error", Error: "bad signature"})
			_ = ws.Close()
			return
		}
		if err := ws.WriteJSON(protocol.RelayEnvelope{Type: "registered", ServerID: reg.ServerID}); err != nil {
			_ = ws.Close()
			return
		}
		mu.Lock()
		serverConns[reg.ServerID] = ws
		serverPubs[reg.ServerID] = ed25519.PublicKey(pubBytes)
		mu.Unlock()
	})

	relaySrv := httptest.NewServer(relayMux)
	defer relaySrv.Close()

	// Inner HTTP handler verifies forwarded path
	innerHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("served:" + r.URL.Path))
	})

	mgr := tunnel.NewManager(relaySrv.URL, innerHandler, nil)

	makeIdentity := func(serverID string) tunnel.Identity {
		edPub, edPriv, _ := wscrypto.GenerateEd25519KeyPair()
		xPriv, xPub, _ := wscrypto.GenerateX25519KeyPair()
		return tunnel.Identity{
			ServerID:       serverID,
			PubEd25519B64:  wscrypto.EncodeBase64(edPub),
			PrivEd25519B64: wscrypto.EncodeBase64(edPriv),
			PubX25519B64:   wscrypto.EncodeBase64(xPub.Bytes()),
			PrivX25519B64:  wscrypto.EncodeBase64(xPriv.Bytes()),
		}
	}

	id1 := makeIdentity("srv-tenant-1")
	id2 := makeIdentity("srv-tenant-2")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := mgr.EnsureIdentity(ctx, id1); err != nil {
		t.Fatal(err)
	}
	// Duplicate registration for same ServerID must be idempotent
	if err := mgr.EnsureIdentity(ctx, id1); err != nil {
		t.Fatal(err)
	}
	if err := mgr.EnsureIdentity(ctx, id2); err != nil {
		t.Fatal(err)
	}

	if mgr.Count() != 2 {
		t.Fatalf("expected 2 managed identities, got %d", mgr.Count())
	}
	ids := mgr.ServerIDs()
	if len(ids) != 2 || ids[0] != "srv-tenant-1" || ids[1] != "srv-tenant-2" {
		t.Fatalf("unexpected ServerIDs: %+v", ids)
	}

	// Wait until both tenant connectors complete Ed25519 auth with the mock relay
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(serverConns)
		mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	mu.Lock()
	c1 := serverConns["srv-tenant-1"]
	c2 := serverConns["srv-tenant-2"]
	mu.Unlock()
	if c1 == nil || c2 == nil {
		t.Fatalf("expected both tenant connectors registered, got c1=%v c2=%v", c1 != nil, c2 != nil)
	}
	defer c1.Close()
	defer c2.Close()

	// Perform E2E encrypted HTTP request over each tenant's registered tunnel connection
	verifyTunnel := func(ws *websocket.Conn, sid string) {
		cliXPriv, cliXPub, _ := wscrypto.GenerateX25519KeyPair()
		sessionID := "sess-" + sid
		if err := ws.WriteJSON(protocol.RelayEnvelope{
			Type:         "client_handshake",
			ServerID:     sid,
			SessionID:    sessionID,
			ClientX25519: wscrypto.EncodeBase64(cliXPub.Bytes()),
		}); err != nil {
			t.Fatal(err)
		}
		var ack protocol.RelayEnvelope
		if err := ws.ReadJSON(&ack); err != nil || ack.Type != "server_handshake_ack" {
			t.Fatalf("[%s] expected server_handshake_ack, got %+v (err=%v)", sid, ack, err)
		}
		srvXBytes, _ := wscrypto.DecodeBase64(ack.ServerX25519)
		srvXPub, _ := ecdh.X25519().NewPublicKey(srvXBytes)
		key, err := wscrypto.DeriveSessionKey(cliXPriv, srvXPub, []byte(sessionID), "whysignage-relay-e2e-v1")
		if err != nil {
			t.Fatal(err)
		}

		reqRaw, _ := json.Marshal(protocol.TunnelHTTPRequest{
			RequestID: "req-" + sid,
			Method:    "GET",
			Path:      "/ping-" + sid,
		})
		sealed, _ := wscrypto.EncryptEnvelope(key, reqRaw, []byte(sessionID))
		if err := ws.WriteJSON(protocol.RelayEnvelope{
			Type:          "relay_data",
			ServerID:      sid,
			SessionID:     sessionID,
			FrameClass:    "control",
			CiphertextB64: wscrypto.EncodeBase64(sealed),
		}); err != nil {
			t.Fatal(err)
		}
		var respEnv protocol.RelayEnvelope
		if err := ws.ReadJSON(&respEnv); err != nil {
			t.Fatal(err)
		}
		ct, _ := wscrypto.DecodeBase64(respEnv.CiphertextB64)
		plain, err := wscrypto.DecryptEnvelope(key, ct, []byte(sessionID))
		if err != nil {
			t.Fatal(err)
		}
		var httpResp protocol.TunnelHTTPResponse
		_ = json.Unmarshal(plain, &httpResp)
		body, _ := base64.StdEncoding.DecodeString(httpResp.BodyB64)
		if httpResp.StatusCode != 200 || !strings.Contains(string(body), "served:/ping-"+sid) {
			t.Fatalf("[%s] unexpected tunnel HTTP response: %d %s", sid, httpResp.StatusCode, string(body))
		}
	}

	verifyTunnel(c1, "srv-tenant-1")
	verifyTunnel(c2, "srv-tenant-2")
}
