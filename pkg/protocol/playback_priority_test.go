package protocol

import (
	"testing"
	"time"
)

func TestResolveZonePlaybackPriorityHierarchy(t *testing.T) {
	basePl := &PlaylistSpec{
		ID:            "pl-1",
		Name:          "Base Loop",
		SyncEnabled:   true,
		EpochAnchorMs: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC).UnixMilli(),
		Items: []PlaylistItemSpec{
			{ID: "base-1", MediaID: "m-base", Type: "video", DurationMs: 10000, Order: 0},
		},
	}

	timed := ZoneOverrideSpec{
		ID:             "ov-lunch",
		ZoneID:         "z1",
		MediaID:        "m-lunch",
		Type:           "image",
		StartTimeUTC:   "2026-11-26T00:00:00Z",
		EndTimeUTC:     "2026-11-27T00:00:00Z",
		RecurrenceRule: "daily",
		DailyStartHHMM: "12:00",
		DailyEndHHMM:   "12:05",
		Priority:       PriorityTimedSlot,
		Enabled:        true,
	}

	emergency := ZoneOverrideSpec{
		ID:       "ov-fire",
		ZoneID:   "*",
		MediaID:  "m-evac",
		Type:     "image",
		Priority: PriorityEmergency,
		Enabled:  true,
	}

	// 1. Before 12:00 -> base playlist (Priority 4)
	tBefore := time.Date(2026, 11, 26, 11, 59, 30, 0, time.UTC)
	d1 := ResolveZonePlayback(tBefore, "z1", []ZoneOverrideSpec{timed}, basePl)
	if d1.Priority != PriorityBase || d1.Source != "playlist" || d1.PlaylistItem.ID != "base-1" {
		t.Fatalf("expected PriorityBase before timed slot, got %+v", d1)
	}

	// 2. At 12:02 -> Timed Slot Override preempts base playlist (Priority 3)
	tDuring := time.Date(2026, 11, 26, 12, 2, 0, 0, time.UTC)
	d2 := ResolveZonePlayback(tDuring, "z1", []ZoneOverrideSpec{timed}, basePl)
	if d2.Priority != PriorityTimedSlot || d2.Source != "timed_slot" || d2.Override.ID != "ov-lunch" {
		t.Fatalf("expected PriorityTimedSlot at 12:02, got %+v", d2)
	}

	// 3. At 12:05 -> control returns automatically to base playlist (Priority 4)
	tAfter := time.Date(2026, 11, 26, 12, 5, 0, 0, time.UTC)
	d3 := ResolveZonePlayback(tAfter, "z1", []ZoneOverrideSpec{timed}, basePl)
	if d3.Priority != PriorityBase || d3.Source != "playlist" {
		t.Fatalf("expected PriorityBase after timed slot end, got %+v", d3)
	}

	// 4. Emergency (Priority 1) overrides everything including Timed Slot
	d4 := ResolveZonePlayback(tDuring, "z1", []ZoneOverrideSpec{timed, emergency}, basePl)
	if d4.Priority != PriorityEmergency || d4.Source != "emergency" || d4.Override.ID != "ov-fire" {
		t.Fatalf("expected PriorityEmergency to preempt timed slot, got %+v", d4)
	}

	// 5. Empty playlist & no overrides -> Fallback (Priority 5)
	d5 := ResolveZonePlayback(tBefore, "z1", nil, nil)
	if d5.Priority != PriorityFallback || d5.Source != "fallback" {
		t.Fatalf("expected PriorityFallback, got %+v", d5)
	}
}

func TestResolveZonePlaybackPlaylistDayparting(t *testing.T) {
	pl := &PlaylistSpec{
		ID:          "pl-daypart",
		Name:        "Daypart Loop",
		SyncEnabled: false,
		Items: []PlaylistItemSpec{
			{
				ID:         "item-morning",
				MediaID:    "m-morning",
				Type:       "image",
				DurationMs: 10000,
				ScheduleRule: &ItemScheduleRule{
					DaysOfWeek: []int{int(time.Thursday)},
					StartHHMM:  "08:00",
					EndHHMM:    "11:00",
				},
			},
		},
	}

	// 2026-11-26 is Thursday; 09:30 matches -> playlist
	tIn := time.Date(2026, 11, 26, 9, 30, 0, 0, time.UTC)
	dIn := ResolveZonePlayback(tIn, "z1", nil, pl)
	if dIn.Priority != PriorityBase || dIn.PlaylistItem == nil || dIn.PlaylistItem.ID != "item-morning" {
		t.Fatalf("expected item-morning during active daypart window, got %+v", dIn)
	}

	// 14:00 is outside [08:00, 11:00) -> no active items -> safe fallback
	tOut := time.Date(2026, 11, 26, 14, 0, 0, 0, time.UTC)
	dOut := ResolveZonePlayback(tOut, "z1", nil, pl)
	if dOut.Priority != PriorityFallback || dOut.Source != "fallback" {
		t.Fatalf("expected PriorityFallback outside daypart window, got %+v", dOut)
	}
}

func TestResolveActiveTemplateDayparting(t *testing.T) {
	defTpl := TemplateSpec{ID: "tpl-day", Name: "Day Layout"}
	eveningTpl := TemplateSpec{ID: "tpl-evening", Name: "Evening Layout"}
	schedules := []TemplateScheduleSpec{
		{
			ID:         "tsc-1",
			TemplateID: "tpl-evening",
			DaysOfWeek: []int{int(time.Thursday)},
			StartHHMM:  "18:00",
			EndHHMM:    "23:00",
			Priority:   2,
			Enabled:    true,
		},
	}

	// 20:30 Thursday -> Evening Layout
	if got := ResolveActiveTemplate(time.Date(2026, 11, 26, 20, 30, 0, 0, time.UTC), defTpl, []TemplateSpec{eveningTpl}, schedules); got.ID != "tpl-evening" {
		t.Fatalf("expected tpl-evening at 20:30, got %s", got.ID)
	}
	// 12:00 Thursday -> default Day Layout
	if got := ResolveActiveTemplate(time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC), defTpl, []TemplateSpec{eveningTpl}, schedules); got.ID != "tpl-day" {
		t.Fatalf("expected tpl-day at 12:00, got %s", got.ID)
	}
}
