package mqttclient

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"sync"
	"testing"
	"time"
)

type capturedFrame struct {
	topic   string
	payload []byte
}

func startMockBroker(t *testing.T) (string, func() []capturedFrame, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock broker: %v", err)
	}

	var mu sync.Mutex
	var frames []capturedFrame

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					hdr, body, err := readFrame(r)
					if err != nil {
						return
					}
					switch hdr >> 4 {
					case 1: // CONNECT -> CONNACK
						_, _ = c.Write([]byte{0x20, 0x02, 0x00, 0x00})
					case 3: // PUBLISH
						if len(body) >= 2 {
							tLen := int(binary.BigEndian.Uint16(body[:2]))
							if 2+tLen <= len(body) {
								topic := string(body[2 : 2+tLen])
								payload := append([]byte(nil), body[2+tLen:]...)
								mu.Lock()
								frames = append(frames, capturedFrame{topic: topic, payload: payload})
								mu.Unlock()
							}
						}
					case 8: // SUBSCRIBE -> SUBACK
						if len(body) >= 2 {
							_, _ = c.Write([]byte{0x90, 0x03, body[0], body[1], 0x00})
						}
					case 14: // DISCONNECT
						return
					}
				}
			}(conn)
		}
	}()

	return ln.Addr().String(), func() []capturedFrame {
			mu.Lock()
			defer mu.Unlock()
			out := make([]capturedFrame, len(frames))
			copy(out, frames)
			return out
		}, func() {
			_ = ln.Close()
		}
}

func TestMQTTClientAndHomeAssistantDiscovery(t *testing.T) {
	addr, getFrames, closeBroker := startMockBroker(t)
	defer closeBroker()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	client, err := Dial(ctx, Options{
		BrokerAddr: addr,
		ClientID:   "test-player",
		Username:   "ha",
		Password:   "secret",
	})
	if err != nil {
		t.Fatalf("Dial failed: %v", err)
	}
	defer client.Close()

	if err := client.Subscribe(ctx, "whysignage/dev-1/power/set"); err != nil {
		t.Fatalf("Subscribe failed: %v", err)
	}
	if err := PublishAutoDiscovery(ctx, client, "dev-1", "Lobby Totem", "whysignage/dev-1"); err != nil {
		t.Fatalf("PublishAutoDiscovery failed: %v", err)
	}

	// Give mock broker goroutine a moment to record all incoming publishes.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) && len(getFrames()) < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	got := getFrames()
	if len(got) != 2 {
		t.Fatalf("expected 2 Home Assistant discovery frames, got %d", len(got))
	}
	for _, f := range got {
		var parsed map[string]any
		if err := json.Unmarshal(f.payload, &parsed); err != nil {
			t.Fatalf("invalid discovery json on %s: %v", f.topic, err)
		}
		if parsed["unique_id"] == nil {
			t.Fatalf("missing unique_id in discovery payload on %s", f.topic)
		}
	}
}
