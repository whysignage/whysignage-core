package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/supervisor/internal/power"
)

type cachePhase3State struct {
	powerCtrl      *power.Controller
	downloadPolicy storage.DownloadWindowPolicy
}

var (
	phase3StatesMu sync.Mutex
	phase3States   = make(map[*CacheServer]*cachePhase3State)
)

func (cs *CacheServer) phase3State() *cachePhase3State {
	phase3StatesMu.Lock()
	defer phase3StatesMu.Unlock()
	if st, ok := phase3States[cs]; ok {
		return st
	}
	st := &cachePhase3State{
		powerCtrl: power.NewController(power.CompositeDriver{}),
		downloadPolicy: storage.DownloadWindowPolicy{
			BypassForEmergency: true,
			PauseOutsideWindow: false,
		},
	}
	phase3States[cs] = st
	return st
}

func (cs *CacheServer) getDownloadPolicy() storage.DownloadWindowPolicy {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	return cs.phase3State().downloadPolicy
}

func (cs *CacheServer) setDownloadPolicy(pol storage.DownloadWindowPolicy) {
	st := cs.phase3State()
	cs.mu.Lock()
	st.downloadPolicy = pol
	cs.mu.Unlock()
}

func (cs *CacheServer) handlePowerStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, cs.phase3State().powerCtrl.Status())
}

func (cs *CacheServer) handlePowerSet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DisplayOn bool   `json:"display_on"`
		Input     string `json:"input,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	st, err := cs.phase3State().powerCtrl.SetPower(r.Context(), req.DisplayOn, req.Input)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (cs *CacheServer) handlePowerSchedule(w http.ResponseWriter, r *http.Request) {
	var sched power.PowerSchedule
	if err := json.NewDecoder(r.Body).Decode(&sched); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid power schedule json"})
		return
	}
	st := cs.phase3State().powerCtrl.UpdateSchedule(sched)
	writeJSON(w, http.StatusOK, st)
}

func (cs *CacheServer) handleCachePolicy(w http.ResponseWriter, r *http.Request) {
	var pol storage.DownloadWindowPolicy
	if err := json.NewDecoder(r.Body).Decode(&pol); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid download policy json"})
		return
	}
	cs.setDownloadPolicy(pol)
	writeJSON(w, http.StatusOK, pol)
}

// TickPowerSchedule evaluates the configured HDMI-CEC/DDC power schedule using the NTP-adjusted clock.
func (cs *CacheServer) TickPowerSchedule(ctx context.Context, now time.Time) (power.PowerState, error) {
	cs.mu.RLock()
	sample := cs.lastNTP
	cs.mu.RUnlock()
	adjustedNow := now
	if sample != nil && sample.OffsetMs != 0 {
		adjustedNow = now.Add(time.Duration(sample.OffsetMs) * time.Millisecond)
	}
	_, st, err := cs.phase3State().powerCtrl.EvaluateSchedule(ctx, adjustedNow)
	return st, err
}
