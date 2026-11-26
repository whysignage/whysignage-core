package ntp

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestSNTPClientAgainstLocalMockServer(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()

	// Simulated server clock is +120ms ahead of local client clock
	skew := 120 * time.Millisecond
	baseTime := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)

	go func() {
		buf := make([]byte, 48)
		n, addr, err := pc.ReadFrom(buf)
		if err != nil || n < 48 {
			return
		}
		resp := make([]byte, 48)
		resp[0] = 0x24 // VN=4, Mode=4 (Server)
		copy(resp[24:32], buf[40:48]) // Originate = client T1
		serverNow := baseTime.Add(skew)
		encodeNTPTimestamp(resp[32:40], serverNow)
		encodeNTPTimestamp(resp[40:48], serverNow)
		_, _ = pc.WriteTo(resp, addr)
	}()

	client := &Client{Now: func() time.Time { return baseTime }}
	sample, err := client.Query(context.Background(), pc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	if sample.OffsetMs < 110 || sample.OffsetMs > 130 {
		t.Fatalf("expected offset ~120ms, got %dms", sample.OffsetMs)
	}
	if !sample.DriftWarning {
		t.Fatal("expected DriftWarning=true for 120ms offset")
	}
}
