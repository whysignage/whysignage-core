package power

import (
	"context"
	"testing"
	"time"
)

type spyDriver struct {
	onCalls      int
	standbyCalls int
}

func (s *spyDriver) Name() string { return "spy" }
func (s *spyDriver) PowerOn(_ context.Context, _ string) error {
	s.onCalls++
	return nil
}
func (s *spyDriver) Standby(_ context.Context) error {
	s.standbyCalls++
	return nil
}

func TestPowerControllerScheduleAndManualOverride(t *testing.T) {
	drv := &spyDriver{}
	ctrl := NewController(drv)
	ctrl.UpdateSchedule(PowerSchedule{
		Enabled:      true,
		WakeHHMM:     "08:00",
		SleepHHMM:    "18:00",
		DaysOfWeek:   []int{1, 2, 3, 4, 5}, // Mon..Fri
		DefaultInput: "HDMI1",
	})

	ctx := context.Background()
	// Thursday 20:00 -> should standby
	evening := time.Date(2026, 11, 26, 20, 0, 0, 0, time.UTC)
	changed, st, err := ctrl.EvaluateSchedule(ctx, evening)
	if err != nil || !changed || st.DisplayOn {
		t.Fatalf("expected transition to standby at 20:00, changed=%v st=%+v err=%v", changed, st, err)
	}

	// Same window -> no duplicate call
	changed, _, err = ctrl.EvaluateSchedule(ctx, evening.Add(15*time.Minute))
	if err != nil || changed || drv.standbyCalls != 1 {
		t.Fatalf("expected no duplicate standby call, changed=%v standbyCalls=%d", changed, drv.standbyCalls)
	}

	// Friday 09:00 -> should wake
	morning := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	changed, st, err = ctrl.EvaluateSchedule(ctx, morning)
	if err != nil || !changed || !st.DisplayOn || drv.onCalls != 1 {
		t.Fatalf("expected wake at 09:00, changed=%v st=%+v onCalls=%d", changed, st, drv.onCalls)
	}

	// Sunday 10:00 -> day not in schedule -> standby
	sunday := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	changed, st, err = ctrl.EvaluateSchedule(ctx, sunday)
	if err != nil || !changed || st.DisplayOn {
		t.Fatalf("expected standby on Sunday, changed=%v st=%+v", changed, st)
	}

	// Manual power on works regardless of day
	st, err = ctrl.SetPower(ctx, true, "HDMI2")
	if err != nil || !st.DisplayOn || st.Input != "HDMI2" || st.Mode != "manual" {
		t.Fatalf("unexpected manual SetPower state: %+v err=%v", st, err)
	}
}
