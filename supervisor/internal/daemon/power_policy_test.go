package daemon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/supervisor/internal/power"
)

func TestSupervisorPowerAndDownloadWindowPolicy(t *testing.T) {
	cs, err := NewCacheServer(t.TempDir(), "", nil)
	if err != nil {
		t.Fatalf("NewCacheServer failed: %v", err)
	}
	h := authenticatedHelper(cs)

	// 1. Check initial power status
	req := httptest.NewRequest(http.MethodGet, "/api/power/status", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/power/status failed: %d", rec.Code)
	}

	// 2. Toggle display state manually
	stateReq := httptest.NewRequest(http.MethodPost, "/api/power/state", bytes.NewBufferString(`{"display_on":false,"input":"HDMI2"}`))
	stateRec := httptest.NewRecorder()
	h.ServeHTTP(stateRec, stateReq)
	if stateRec.Code != http.StatusOK {
		t.Fatalf("POST /api/power/state failed: %d %s", stateRec.Code, stateRec.Body.String())
	}
	var st map[string]any
	_ = json.Unmarshal(stateRec.Body.Bytes(), &st)
	if st["display_on"] != false || st["input"] != "HDMI2" || st["mode"] != "manual" {
		t.Fatalf("unexpected power state: %+v", st)
	}

	// 3. Update power schedule
	schedReq := httptest.NewRequest(http.MethodPut, "/api/power/schedule", bytes.NewBufferString(`{"enabled":true,"wake_hhmm":"07:30","sleep_hhmm":"21:00","days_of_week":[1,2,3,4,5],"default_input":"HDMI1"}`))
	schedRec := httptest.NewRecorder()
	h.ServeHTTP(schedRec, schedReq)
	if schedRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/power/schedule failed: %d", schedRec.Code)
	}

	// 4. Configure closed download window + upstream blob -> 429 for normal, 201 for emergency
	now := time.Now()
	closedStart := now.Add(2 * time.Hour).Format("15:04")
	closedEnd := now.Add(3 * time.Hour).Format("15:04")
	polBody := fmt.Sprintf(`{"window_start_hhmm":%q,"window_end_hhmm":%q,"max_bytes_per_sec":0,"bypass_for_emergency":true,"pause_outside_window":true}`, closedStart, closedEnd)
	polReq := httptest.NewRequest(http.MethodPut, "/api/cache/policy", bytes.NewBufferString(polBody))
	polRec := httptest.NewRecorder()
	h.ServeHTTP(polRec, polReq)
	if polRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/cache/policy failed: %d", polRec.Code)
	}

	blob := []byte("cap-emergency-asset")
	sum := sha256.Sum256(blob)
	digest := hex.EncodeToString(sum[:])

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(blob)
	}))
	defer upstream.Close()
	cs.cacheOrigin = upstream.URL

	blockedReq := httptest.NewRequest(http.MethodPost, "/api/cache/ensure", bytes.NewBufferString(fmt.Sprintf(`{"url":%q,"expected_sha256":%q,"emergency":false}`, upstream.URL, digest)))
	blockedRec := httptest.NewRecorder()
	h.ServeHTTP(blockedRec, blockedReq)
	if blockedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 OUTSIDE_DOWNLOAD_WINDOW, got %d %s", blockedRec.Code, blockedRec.Body.String())
	}

	emergReq := httptest.NewRequest(http.MethodPost, "/api/cache/ensure", bytes.NewBufferString(fmt.Sprintf(`{"url":%q,"expected_sha256":%q,"emergency":true}`, upstream.URL, digest)))
	emergRec := httptest.NewRecorder()
	h.ServeHTTP(emergRec, emergReq)
	if emergRec.Code != http.StatusCreated {
		t.Fatalf("expected emergency download to bypass closed window (201), got %d %s", emergRec.Code, emergRec.Body.String())
	}

	// 5. Autonomous TickPowerSchedule & TimeMode local vs utc evaluation
	romeLoc := time.FixedZone("Europe/Rome", 3600)       // UTC+1
	nyLoc := time.FixedZone("America/New_York", -5*3600) // UTC-5
	t0830UTC := time.Date(2026, 11, 28, 8, 30, 0, 0, time.UTC)

	pwrLocal := power.PowerSchedule{Enabled: true, WakeHHMM: "09:00", SleepHHMM: "10:00", TimeMode: "local"}
	if !power.EvaluatePowerScheduleInLocation(pwrLocal, t0830UTC, romeLoc) {
		t.Fatalf("expected power schedule ON in Rome at 09:30 local (08:30 UTC)")
	}
	if power.EvaluatePowerScheduleInLocation(pwrLocal, t0830UTC, nyLoc) {
		t.Fatalf("expected power schedule OFF in NY at 03:30 local (08:30 UTC)")
	}

	utcSchedReq := httptest.NewRequest(http.MethodPut, "/api/power/schedule", bytes.NewBufferString(`{"enabled":true,"wake_hhmm":"09:00","sleep_hhmm":"10:00","time_mode":"utc"}`))
	utcSchedRec := httptest.NewRecorder()
	h.ServeHTTP(utcSchedRec, utcSchedReq)
	if utcSchedRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/power/schedule failed: %d", utcSchedRec.Code)
	}
	stOff, err := cs.TickPowerSchedule(context.Background(), time.Date(2026, 11, 28, 22, 0, 0, 0, time.UTC))
	if err != nil || stOff.DisplayOn {
		t.Fatalf("expected TickPowerSchedule DisplayOn=false at 22:00 UTC, got %+v err=%v", stOff, err)
	}
	stOn, err := cs.TickPowerSchedule(context.Background(), time.Date(2026, 11, 28, 9, 30, 0, 0, time.UTC))
	if err != nil || !stOn.DisplayOn {
		t.Fatalf("expected TickPowerSchedule DisplayOn=true at 09:30 UTC, got %+v err=%v", stOn, err)
	}
}
