package discovery

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

func TestLANResponderMatchesAndStaysSilentOnMismatch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	responder := NewLANResponder(
		"127.0.0.1:0",
		8090,
		"http",
		func(_ context.Context, serverID string) bool {
			return strings.EqualFold(serverID, "srv-test-1234")
		},
		nil,
	)
	bound, err := responder.Start(ctx)
	if err != nil {
		t.Fatalf("failed to start responder: %v", err)
	}

	client, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to open client udp socket: %v", err)
	}
	defer client.Close()

	// 1. Non-matching Server ID gets zero response
	wrongReq, _ := json.Marshal(ProbePacket{
		Type:     "discover",
		Protocol: ProtocolVersion,
		ServerID: "srv-other-9999",
		Nonce:    "n-wrong",
	})
	if _, err := client.WriteTo(wrongReq, bound); err != nil {
		t.Fatalf("send wrong probe failed: %v", err)
	}
	_ = client.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	buf := make([]byte, 1024)
	if n, _, readErr := client.ReadFrom(buf); readErr == nil && n > 0 {
		t.Fatalf("expected zero reply for wrong server_id, got %s", string(buf[:n]))
	}

	// 2. Malformed packet gets zero response
	if _, err := client.WriteTo([]byte("{not-json"), bound); err != nil {
		t.Fatalf("send malformed probe failed: %v", err)
	}
	_ = client.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	if n, _, readErr := client.ReadFrom(buf); readErr == nil && n > 0 {
		t.Fatalf("expected zero reply for malformed probe, got %s", string(buf[:n]))
	}

	// 3. Matching Server ID (case-insensitive) receives exact offer packet
	matchReq, _ := json.Marshal(ProbePacket{
		Type:     "discover",
		Protocol: ProtocolVersion,
		ServerID: "SRV-TEST-1234",
		Nonce:    "nonce-abc",
	})
	if _, err := client.WriteTo(matchReq, bound); err != nil {
		t.Fatalf("send matching probe failed: %v", err)
	}
	_ = client.SetReadDeadline(time.Now().Add(1 * time.Second))
	n, _, err := client.ReadFrom(buf)
	if err != nil {
		t.Fatalf("expected offer response, got err: %v", err)
	}
	var offer OfferPacket
	if err := json.Unmarshal(buf[:n], &offer); err != nil {
		t.Fatalf("invalid offer json: %v", err)
	}
	if offer.Type != "offer" ||
		offer.Protocol != ProtocolVersion ||
		offer.ServerID != "srv-test-1234" ||
		offer.Nonce != "nonce-abc" ||
		offer.Scheme != "http" ||
		offer.Port != 8090 {
		t.Fatalf("unexpected offer packet: %+v", offer)
	}
}
