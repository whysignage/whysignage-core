package api

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func buildTimezoneGTFSZip(t *testing.T, agencyTZ string, calendarDays string, depTime string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string]string{
		"agency.txt":        "agency_id,agency_name,agency_url,agency_timezone\nAG1,Local Transit,https://transit.example.com," + agencyTZ + "\n",
		"stops.txt":         "stop_id,stop_name,stop_lat,stop_lon\nST1,Central Station,35.6812,139.7671\n",
		"routes.txt":        "route_id,agency_id,route_short_name,route_color\nR1,AG1,JY,80C342\n",
		"trips.txt":         "trip_id,route_id,service_id,trip_headsign\nT1,R1,SVC1,Tokyo Loop\n",
		"stop_times.txt":    "trip_id,arrival_time,departure_time,stop_id,stop_sequence\nT1," + depTime + "," + depTime + ",ST1,1\n",
		"calendar.txt":      calendarDays,
		"calendar_dates.txt": "service_id,date,exception_type\n",
	}
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		_, _ = io.WriteString(w, content)
	}
	_ = zw.Close()
	return buf.Bytes()
}

func TestV244GTFSAgencyTimezoneAndLocalCalendar(t *testing.T) {
	// Tokyo (UTC+9): 2026-06-15T10:30:00Z == 19:30:00 JST.
	// Departure at 20:00:00 JST must be ~30 minutes away, NOT -570/+570 UTC-shifted.
	tokyoCal := "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\nSVC1,1,1,1,1,1,1,1,20260101,20261231\n"
	tokyoZip := buildTimezoneGTFSZip(t, "Asia/Tokyo", tokyoCal, "20:00:00")
	board := &db.AdvTransitBoard{Latitude: 35.6812, Longitude: 139.7671, RadiusMeters: 1000, MinWalkMinutes: 0}

	nowUTC := time.Date(2026, 6, 15, 10, 30, 0, 0, time.UTC)
	deps, matched, err := ParseGTFSStaticZIP(tokyoZip, board, nowUTC)
	if err != nil {
		t.Fatalf("ParseGTFSStaticZIP Tokyo error: %v", err)
	}
	if matched != 1 || len(deps) != 1 {
		t.Fatalf("expected 1 matched stop and 1 departure, got matched=%d deps=%d", matched, len(deps))
	}
	if deps[0].MinutesAway != 30 {
		t.Fatalf("Tokyo MinutesAway = %d, want 30 (UTC 10:30 = 19:30 JST vs 20:00 JST)", deps[0].MinutesAway)
	}
	tokyoLoc, _ := time.LoadLocation("Asia/Tokyo")
	wantEpoch := time.Date(2026, 6, 15, 20, 0, 0, 0, tokyoLoc).UTC().Unix()
	if deps[0].DepartureEpoch != wantEpoch {
		t.Fatalf("Tokyo DepartureEpoch = %d, want %d", deps[0].DepartureEpoch, wantEpoch)
	}

	// Local weekday boundary test:
	// 2026-06-14T16:00:00Z (Sunday UTC) is 2026-06-15 01:00:00 JST (MONDAY in Tokyo).
	// A service running ONLY on Monday must be active in Tokyo at 2026-06-14T16:00:00Z!
	monOnlyCal := "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\nSVC1,1,0,0,0,0,0,0,20260101,20261231\n"
	monZip := buildTimezoneGTFSZip(t, "Asia/Tokyo", monOnlyCal, "01:25:00")
	sundayUTC := time.Date(2026, 6, 14, 16, 0, 0, 0, time.UTC)
	monDeps, _, err := ParseGTFSStaticZIP(monZip, board, sundayUTC)
	if err != nil {
		t.Fatalf("ParseGTFSStaticZIP Tokyo Monday boundary error: %v", err)
	}
	if len(monDeps) != 1 || monDeps[0].MinutesAway != 25 {
		t.Fatalf("expected Monday-only Tokyo service at Sunday 16:00 UTC (Monday 01:00 JST) with 25 min away, got %+v", monDeps)
	}

	// Rome CEST (UTC+2): 2026-06-15T12:00:00Z == 14:00:00 CEST.
	romeCal := "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\nSVC1,1,1,1,1,1,1,1,20260101,20261231\n"
	romeZip := buildTimezoneGTFSZip(t, "Europe/Rome", romeCal, "14:20:00")
	romeBoard := &db.AdvTransitBoard{Latitude: 35.6812, Longitude: 139.7671, RadiusMeters: 1000, MinWalkMinutes: 0}
	romeDeps, _, err := ParseGTFSStaticZIP(romeZip, romeBoard, time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ParseGTFSStaticZIP Rome error: %v", err)
	}
	if len(romeDeps) != 1 || romeDeps[0].MinutesAway != 20 {
		t.Fatalf("Rome CEST MinutesAway = %+v, want 20", romeDeps)
	}
}

func TestV244EcoPowerTimezoneAndInstantSunComparison(t *testing.T) {
	// 1. Italy summer/winter local open/close schedule (08:30 - 19:30 Europe/Rome)
	romeCfg := &db.AdvEcoPowerConfig{
		OpenTime:      "08:30",
		CloseTime:     "19:30",
		AutoSunsetDim: false,
		Latitude:      45.4642,
		Longitude:     9.1900,
		Timezone:      "Europe/Rome",
	}
	// Summer (CEST = UTC+2): 19:15 CEST == 17:15 UTC -> still OPEN; 19:45 CEST == 17:45 UTC -> CLOSED
	act, _, _ := evaluateEcoPowerDesiredState(romeCfg, time.Date(2026, 6, 15, 17, 15, 0, 0, time.UTC))
	if act != "power_on" {
		t.Fatalf("19:15 CEST should be power_on, got %s", act)
	}
	act, _, reason := evaluateEcoPowerDesiredState(romeCfg, time.Date(2026, 6, 15, 17, 45, 0, 0, time.UTC))
	if act != "power_off" || reason != "outside_operating_schedule" {
		t.Fatalf("19:45 CEST should be power_off outside schedule, got %s (%s)", act, reason)
	}
	// Winter (CET = UTC+1): 19:15 CET == 18:15 UTC -> still OPEN; 19:45 CET == 18:45 UTC -> CLOSED
	act, _, _ = evaluateEcoPowerDesiredState(romeCfg, time.Date(2026, 1, 15, 18, 15, 0, 0, time.UTC))
	if act != "power_on" {
		t.Fatalf("19:15 CET should be power_on, got %s", act)
	}
	act, _, _ = evaluateEcoPowerDesiredState(romeCfg, time.Date(2026, 1, 15, 18, 45, 0, 0, time.UTC))
	if act != "power_off" {
		t.Fatalf("19:45 CET should be power_off, got %s", act)
	}

	// 2. Japan (Asia/Tokyo, sunrise ~19:25 UTC prev day, sunset ~10:00 UTC):
	// Previously UTC string comparison broke around 12:00 JST (03:00 UTC) because "03:00" < "19:25"!
	tokyoCfg := &db.AdvEcoPowerConfig{
		OpenTime:      "07:00",
		CloseTime:     "23:00",
		AutoSunsetDim: true,
		NightDimPct:   25,
		Latitude:      35.6762,
		Longitude:     139.6503,
		Timezone:      "Asia/Tokyo",
	}
	// Noon JST (03:00 UTC) MUST be daylight power_on (100%)
	act, br, reason := evaluateEcoPowerDesiredState(tokyoCfg, time.Date(2026, 6, 15, 3, 0, 0, 0, time.UTC))
	if act != "power_on" || br != 100 {
		t.Fatalf("Tokyo noon (03:00 UTC = 12:00 JST) must be power_on 100%%, got %s (%d%%, %s)", act, br, reason)
	}
	// 20:30 JST (11:30 UTC) is after sunset -> MUST dim
	act, br, _ = evaluateEcoPowerDesiredState(tokyoCfg, time.Date(2026, 6, 15, 11, 30, 0, 0, time.UTC))
	if act != "dim" || br != 25 {
		t.Fatalf("Tokyo 20:30 JST (11:30 UTC) must be dimmed 25%%, got %s (%d%%)", act, br)
	}

	// 3. Americas (America/New_York, sunrise ~09:25 UTC, sunset ~00:30 UTC NEXT day):
	// Previously UTC string comparison always failed ("16:00" >= "00:30" was ALWAYS true)!
	nycCfg := &db.AdvEcoPowerConfig{
		OpenTime:      "07:00",
		CloseTime:     "23:30",
		AutoSunsetDim: true,
		NightDimPct:   30,
		Latitude:      40.7128,
		Longitude:     -74.0060,
		Timezone:      "America/New_York",
	}
	// Noon EDT (16:00 UTC) MUST be daylight power_on (100%)
	act, br, reason = evaluateEcoPowerDesiredState(nycCfg, time.Date(2026, 6, 15, 16, 0, 0, 0, time.UTC))
	if act != "power_on" || br != 100 {
		t.Fatalf("NYC noon (16:00 UTC = 12:00 EDT) must be power_on 100%%, got %s (%d%%, %s)", act, br, reason)
	}
	// 21:30 EDT (01:30 UTC next day) -> after sunset, must dim!
	act, br, _ = evaluateEcoPowerDesiredState(nycCfg, time.Date(2026, 6, 16, 1, 30, 0, 0, time.UTC))
	if act != "dim" || br != 30 {
		t.Fatalf("NYC 21:30 EDT (01:30 UTC) must be dimmed 30%%, got %s (%d%%)", act, br)
	}
}
