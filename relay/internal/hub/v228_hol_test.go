package hub

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func TestRelayControlFramesDoNotBlockBehindThrottledMedia(t *testing.T) {
	// Tight 1 Mbps bucket (~125 KB/s) with initial 1s burst = 125 KB
	relayHub := NewHub(1, 120, nil)
	relaySrv := httptest.NewServer(relayHub.Handler())
	defer relaySrv.Close()
	wsBase := "ws" + strings.TrimPrefix(relaySrv.URL, "http")

	edPub, edPriv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	serverID := "srv-hol-test-0001"

	srvWS, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/server", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srvWS.Close()

	if err := srvWS.WriteJSON(protocol.RelayEnvelope{
		Type:         "register_server",
		ServerID:     serverID,
		ServerPubB64: wscrypto.EncodeBase64(edPub),
		ServerX25519: wscrypto.EncodeBase64(xPub.Bytes()),
	}); err != nil {
		t.Fatal(err)
	}
	var ch protocol.RelayEnvelope
	if err := srvWS.ReadJSON(&ch); err != nil || ch.Type != "auth_challenge" {
		t.Fatalf("unexpected challenge: %+v err=%v", ch, err)
	}
	sig := wscrypto.SignEd25519(edPriv, []byte("whysignage-relay-auth:"+serverID+":"+ch.Nonce))
	if err := srvWS.WriteJSON(protocol.RelayEnvelope{
		Type:         "auth_response",
		ServerID:     serverID,
		SignatureB64: wscrypto.EncodeBase64(sig),
	}); err != nil {
		t.Fatal(err)
	}
	var regResp protocol.RelayEnvelope
	if err := srvWS.ReadJSON(&regResp); err != nil || regResp.Type != "registered" {
		t.Fatalf("unexpected register resp: %+v err=%v", regResp, err)
	}

	cliWS, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/client?server_id="+serverID, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cliWS.Close()
	var ready protocol.RelayEnvelope
	if err := cliWS.ReadJSON(&ready); err != nil || ready.Type != "session_ready" {
		t.Fatalf("expected session_ready, got %+v err=%v", ready, err)
	}

	// Send several large media frames that exhaust the 1 Mbps bucket (causing sleep inside media worker)
	bigPayload := strings.Repeat("A", 140000)
	for i := 0; i < 3; i++ {
		if err := srvWS.WriteJSON(protocol.RelayEnvelope{
			Type:          "frame",
			SessionID:     ready.SessionID,
			FrameClass:    "media",
			CiphertextB64: bigPayload,
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Immediately send a control frame and verify client receives it without waiting for multi-second media throttle
	ctrlSent := time.Now()
	if err := srvWS.WriteJSON(protocol.RelayEnvelope{
		Type:          "frame",
		SessionID:     ready.SessionID,
		FrameClass:    "control",
		CiphertextB64: "ping-control",
	}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	gotControl := false
	for !gotControl {
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for unthrottled control frame")
		default:
			var env protocol.RelayEnvelope
			_ = cliWS.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
			if err := cliWS.ReadJSON(&env); err != nil {
				continue
			}
			b, _ := json.Marshal(env)
			_ = b
			if env.FrameClass == "control" && env.CiphertextB64 == "ping-control" {
				if time.Since(ctrlSent) > 500*time.Millisecond {
					t.Fatalf("control frame delayed too long behind throttled media: %v", time.Since(ctrlSent))
				}
				gotControl = true
			}
		}
	}
}
