package protocol

import (
	"testing"
	"time"
)

func TestMatchesRecurrenceRuleAndResolveZonePlayback(t *testing.T) {
	// 2026-11-30 is Monday, 2026-12-05 is Saturday, 2026-12-06 is Sunday.
	mon := time.Date(2026, 11, 30, 12, 2, 0, 0, time.UTC)
	wed := time.Date(2026, 12, 2, 12, 2, 0, 0, time.UTC)
	sat := time.Date(2026, 12, 5, 12, 2, 0, 0, time.UTC)
	sun := time.Date(2026, 12, 6, 12, 2, 0, 0, time.UTC)

	if !MatchesRecurrenceRule("weekends", sat.Weekday()) || !MatchesRecurrenceRule("weekends", sun.Weekday()) {
		t.Fatal("weekends should match Saturday and Sunday")
	}
	if MatchesRecurrenceRule("weekends", mon.Weekday()) {
		t.Fatal("weekends must not match Monday")
	}
	if !MatchesRecurrenceRule("mon,wed,fri", mon.Weekday()) || !MatchesRecurrenceRule("mon,wed,fri", wed.Weekday()) {
		t.Fatal("mon,wed,fri should match Monday and Wednesday")
	}
	if MatchesRecurrenceRule("mon,wed,fri", sat.Weekday()) {
		t.Fatal("mon,wed,fri must not match Saturday")
	}
	if !MatchesRecurrenceRule("RRULE:FREQ=WEEKLY;BYDAY=SA,SU", sat.Weekday()) || MatchesRecurrenceRule("RRULE:FREQ=WEEKLY;BYDAY=SA,SU", wed.Weekday()) {
		t.Fatal("RRULE BYDAY=SA,SU should only match weekend days")
	}
	if !MatchesRecurrenceRule("0,6", sun.Weekday()) || MatchesRecurrenceRule("0,6", mon.Weekday()) {
		t.Fatal("numeric day rule 0,6 should match Sunday and reject Monday")
	}

	ov := ZoneOverrideSpec{
		ID:             "ov-wknd",
		ZoneID:         "z-1",
		DailyStartHHMM: "12:00",
		DailyEndHHMM:   "12:05",
		RecurrenceRule: "weekends",
		Priority:       PriorityTimedSlot,
		Enabled:        true,
	}
	base := &PlaylistSpec{
		ID:    "pl-base",
		Items: []PlaylistItemSpec{{ID: "it-base", Type: "image", DurationMs: 5000}},
	}
	if dec := ResolveZonePlayback(mon, "z-1", []ZoneOverrideSpec{ov}, base); dec.Source != "playlist" {
		t.Fatalf("expected base playlist on Monday for weekends override, got %s", dec.Source)
	}
	if dec := ResolveZonePlayback(sat, "z-1", []ZoneOverrideSpec{ov}, base); dec.Source != "timed_slot" {
		t.Fatalf("expected timed_slot on Saturday for weekends override, got %s", dec.Source)
	}
}
