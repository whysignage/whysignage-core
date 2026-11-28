package daemon

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func startMockDriftedSNTPServer(t *testing.T, drift time.Duration) (string, func()) {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	done := make(chan struct{})
	const ntpEpochOffset = 2208988800

	writeTS := func(buf []byte, off int, tm time.Time) {
		secs := uint32(tm.Unix() + ntpEpochOffset)
		frac := uint32((uint64(tm.Nanosecond()) << 32) / 1e9)
		binary.BigEndian.PutUint32(buf[off:off+4], secs)
		binary.BigEndian.PutUint32(buf[off+4:off+8], frac)
	}

	go func() {
		buf := make([]byte, 48)
		for {
			_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			n, addr, rErr := conn.ReadFrom(buf)
			select {
			case <-done:
				return
			default:
			}
			if rErr != nil || n < 48 {
				continue
			}
			now := time.Now().UTC().Add(drift)
			resp := make([]byte, 48)
			resp[0] = 0x24 // VN=4, Mode=4 (Server)
			resp[1] = 1
			copy(resp[24:32], buf[40:48]) // Originate timestamp
			writeTS(resp, 32, now)        // Receive timestamp
			writeTS(resp, 40, now)        // Transmit timestamp
			_, _ = conn.WriteTo(resp, addr)
		}
	}()

	return conn.LocalAddr().String(), func() {
		close(done)
		_ = conn.Close()
	}
}

func TestSupervisorNTPSlewTriggeredOnExcessiveDrift(t *testing.T) {
	ntpAddr, stopSNTP := startMockDriftedSNTPServer(t, 250*time.Millisecond)
	defer stopSNTP()

	cs, err := NewCacheServer(t.TempDir(), ntpAddr, nil)
	if err != nil {
		t.Fatal(err)
	}

	var hookCalls int
	var hookOffset int64
	cs.SetNTPSlewHook(func(ctx context.Context, offsetMs int64, server string) error {
		hookCalls++
		hookOffset = offsetMs
		return nil
	})

	sample, err := cs.RefreshNTP(t.Context())
	if err != nil {
		t.Fatalf("RefreshNTP: %v", err)
	}
	if !sample.DriftWarning {
		t.Fatalf("expected DriftWarning=true on +250ms mock SNTP server, got %+v", sample)
	}
	if hookCalls != 1 || hookOffset <= 50 {
		t.Fatalf("expected slew hook invoked once with offset > 50ms, got calls=%d offset=%d", hookCalls, hookOffset)
	}

	h := cs.Handler()
	syncRec := httptest.NewRecorder()
	h.ServeHTTP(syncRec, httptest.NewRequest(http.MethodGet, "/api/sync/status", nil))
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync status code=%d", syncRec.Code)
	}
	var syncBody map[string]any
	_ = json.Unmarshal(syncRec.Body.Bytes(), &syncBody)
	if syncBody["drift_warning"] != true || syncBody["slew_active"] != true {
		t.Fatalf("expected drift_warning & slew_active true, got %+v", syncBody)
	}
	if syncBody["slew_attempts"] != float64(1) || syncBody["last_slew_method"] != "custom_hook" {
		t.Fatalf("unexpected slew metadata in /api/sync/status: %+v", syncBody)
	}

	telRec := httptest.NewRecorder()
	h.ServeHTTP(telRec, httptest.NewRequest(http.MethodGet, "/api/telemetry", nil))
	if telRec.Code != http.StatusOK {
		t.Fatalf("telemetry code=%d", telRec.Code)
	}
	var telBody map[string]any
	_ = json.Unmarshal(telRec.Body.Bytes(), &telBody)
	if telBody["slew_attempts"] != float64(1) || telBody["slew_active"] != true {
		t.Fatalf("expected slew telemetry in /api/telemetry, got %+v", telBody)
	}

	// Default virtual slew fallback without hook
	csDefault, err := NewCacheServer(t.TempDir(), ntpAddr, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := csDefault.RefreshNTP(t.Context()); err != nil {
		t.Fatalf("default RefreshNTP: %v", err)
	}
	defRec := httptest.NewRecorder()
	csDefault.Handler().ServeHTTP(defRec, httptest.NewRequest(http.MethodGet, "/api/sync/status", nil))
	var defBody map[string]any
	_ = json.Unmarshal(defRec.Body.Bytes(), &defBody)
	if defBody["slew_attempts"] != float64(1) || defBody["last_slew_method"] == "" {
		t.Fatalf("expected default slew attempts recorded, got %+v", defBody)
	}
}
