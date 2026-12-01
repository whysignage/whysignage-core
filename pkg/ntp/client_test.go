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
		resp[1] = 2    // Stratum 2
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

func TestSNTPServerRoundTrip(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv := NewServer("127.0.0.1:0")
	addr, err := srv.Start(ctx)
	if err != nil {
		t.Fatalf("failed to start sntp server: %v", err)
	}
	defer func() { _ = srv.Close() }()

	client := NewClient()
	sample, err := client.Query(ctx, addr.String())
	if err != nil {
		t.Fatalf("sntp query failed: %v", err)
	}
	if sample.DriftWarning {
		t.Fatalf("expected no drift warning against local clock, got offset=%dms", sample.OffsetMs)
	}
	if sample.OffsetMs < -50 || sample.OffsetMs > 50 {
		t.Fatalf("expected offset within +-50ms, got %dms", sample.OffsetMs)
	}
}
