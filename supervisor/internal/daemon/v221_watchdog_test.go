package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWatchdogFreezeKillAndRestart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	wd := NewWatchdog(WatchdogConfig{
		BinPath:       "sh",
		Args:          []string{"-c", "sleep 30"},
		FreezeTimeout: 150 * time.Millisecond,
		StartupGrace:  100 * time.Millisecond,
		PollInterval:  30 * time.Millisecond,
	})
	go wd.Run(ctx)

	var firstPID int
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st := wd.Status()
		if st.Running && st.PlayerPID > 0 {
			firstPID = st.PlayerPID
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if firstPID == 0 {
		t.Fatal("expected supervised child process to start")
	}

	deadline = time.Now().Add(3 * time.Second)
	var restarted bool
	for time.Now().Before(deadline) {
		st := wd.Status()
		if st.FreezeKills >= 1 && st.Restarts >= 1 && st.Running && st.PlayerPID > 0 && st.PlayerPID != firstPID {
			restarted = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !restarted {
		t.Fatalf("expected freeze kill and respawn with new PID, got status %+v (firstPID=%d)", wd.Status(), firstPID)
	}
}

func TestWatchdogHeartbeatKeepAliveAndManualPlayerRestart(t *testing.T) {
	cs, err := NewCacheServer(t.TempDir(), "127.0.0.1:0", nil)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	wd := NewWatchdog(WatchdogConfig{
		BinPath:       "sh",
		Args:          []string{"-c", "sleep 30"},
		FreezeTimeout: 250 * time.Millisecond,
		StartupGrace:  150 * time.Millisecond,
		PollInterval:  30 * time.Millisecond,
	})
	cs.SetWatchdog(wd)
	go wd.Run(ctx)

	h := authenticatedHelper(cs)

	// Wait for first PID
	var initialPID int
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st := wd.Status()
		if st.Running && st.PlayerPID > 0 {
			initialPID = st.PlayerPID
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if initialPID == 0 {
		t.Fatal("expected supervised process to start")
	}

	// Send periodic UI heartbeats past StartupGrace + FreezeTimeout -> must keep process alive with FreezeKills == 0
	for i := 0; i < 6; i++ {
		req := httptest.NewRequest(http.MethodPost, "/local/v1/watchdog/heartbeat", bytes.NewReader([]byte(`{"device_id":"dev-1","template_id":"tpl-main"}`)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("heartbeat failed: %d %s", rec.Code, rec.Body.String())
		}
		time.Sleep(70 * time.Millisecond)
	}

	stReq := httptest.NewRequest(http.MethodGet, "/local/v1/watchdog/status", nil)
	stRec := httptest.NewRecorder()
	h.ServeHTTP(stRec, stReq)
	var st WatchdogStatus
	_ = json.Unmarshal(stRec.Body.Bytes(), &st)
	if st.FreezeKills != 0 || !st.Healthy || st.DeviceID != "dev-1" || st.TemplateID != "tpl-main" {
		t.Fatalf("expected healthy watchdog with zero freeze kills during heartbeats, got %+v", st)
	}

	// Trigger manual player restart via /local/v1/system/reboot {"mode":"player"}
	rebReq := httptest.NewRequest(http.MethodPost, "/local/v1/system/reboot", bytes.NewReader([]byte(`{"mode":"player"}`)))
	rebReq.Header.Set("Content-Type", "application/json")
	rebRec := httptest.NewRecorder()
	h.ServeHTTP(rebRec, rebReq)
	if rebRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 on player reboot, got %d %s", rebRec.Code, rebRec.Body.String())
	}

	deadline = time.Now().Add(2 * time.Second)
	var manualDone bool
	for time.Now().Before(deadline) {
		cur := wd.Status()
		if cur.ManualRestarts >= 1 && cur.Running && cur.PlayerPID > 0 && cur.PlayerPID != initialPID {
			manualDone = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !manualDone {
		t.Fatalf("expected manual restart to respawn new PID, got %+v", wd.Status())
	}
}
