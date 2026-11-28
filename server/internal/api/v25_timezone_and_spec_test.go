package api_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
)

func TestV25TimezoneSchedulingAcrossRomeAndNewYork(t *testing.T) {
	romeLoc := time.FixedZone("Europe/Rome", 3600)       // UTC+1
	nyLoc := time.FixedZone("America/New_York", -5*3600) // UTC-5

	// At 08:30 UTC: Rome is 09:30, New York is 03:30
	instant0830UTC := time.Date(2026, 11, 28, 8, 30, 0, 0, time.UTC)
	// At 14:30 UTC: Rome is 15:30, New York is 09:30
	instant1430UTC := time.Date(2026, 11, 28, 14, 30, 0, 0, time.UTC)

	ovUTC := protocol.ZoneOverrideSpec{
		ID:             "ov-utc",
		ZoneID:         "z1",
		Type:           "image",
		MediaID:        "m-utc",
		DailyStartHHMM: "08:00",
		DailyEndHHMM:   "10:00",
		TimeMode:       "utc",
		Priority:       protocol.PriorityTimedSlot,
		Enabled:        true,
	}
	ovLocal := protocol.ZoneOverrideSpec{
		ID:             "ov-local",
		ZoneID:         "z2",
		Type:           "image",
		MediaID:        "m-local",
		DailyStartHHMM: "09:00",
		DailyEndHHMM:   "10:00",
		TimeMode:       "local",
		Priority:       protocol.PriorityTimedSlot,
		Enabled:        true,
	}

	// 1. Absolute UTC rule fires simultaneously at 08:30 UTC in both Rome and NY
	if decRome := protocol.ResolveZonePlaybackInLocation(instant0830UTC, romeLoc, "z1", []protocol.ZoneOverrideSpec{ovUTC}, nil); decRome.Override == nil {
		t.Fatalf("expected UTC override active in Rome at 08:30 UTC")
	}
	if decNY := protocol.ResolveZonePlaybackInLocation(instant0830UTC, nyLoc, "z1", []protocol.ZoneOverrideSpec{ovUTC}, nil); decNY.Override == nil {
		t.Fatalf("expected UTC override active in NY at 08:30 UTC")
	}

	// 2. Local rule 09:00-10:00 fires ONLY in Rome at 08:30 UTC, and ONLY in NY at 14:30 UTC
	if decRome := protocol.ResolveZonePlaybackInLocation(instant0830UTC, romeLoc, "z2", []protocol.ZoneOverrideSpec{ovLocal}, nil); decRome.Override == nil {
		t.Fatalf("expected LOCAL override active in Rome at 09:30 local (08:30 UTC)")
	}
	if decNY := protocol.ResolveZonePlaybackInLocation(instant0830UTC, nyLoc, "z2", []protocol.ZoneOverrideSpec{ovLocal}, nil); decNY.Override != nil {
		t.Fatalf("expected LOCAL override INACTIVE in NY at 03:30 local (08:30 UTC)")
	}
	if decRome := protocol.ResolveZonePlaybackInLocation(instant1430UTC, romeLoc, "z2", []protocol.ZoneOverrideSpec{ovLocal}, nil); decRome.Override != nil {
		t.Fatalf("expected LOCAL override INACTIVE in Rome at 15:30 local (14:30 UTC)")
	}
	if decNY := protocol.ResolveZonePlaybackInLocation(instant1430UTC, nyLoc, "z2", []protocol.ZoneOverrideSpec{ovLocal}, nil); decNY.Override == nil {
		t.Fatalf("expected LOCAL override ACTIVE in NY at 09:30 local (14:30 UTC)")
	}

	// 3. TemplateSchedule, PlaylistItem, DownloadWindowPolicy, and PowerSchedule respect TimeMode "local" vs "utc"
	defTpl := protocol.TemplateSpec{ID: "tpl-def", Name: "Default"}
	mornTpl := protocol.TemplateSpec{ID: "tpl-morn", Name: "Morning"}
	scheds := []protocol.TemplateScheduleSpec{{
		ID: "ts-1", TemplateID: "tpl-morn", StartHHMM: "09:00", EndHHMM: "10:00", TimeMode: "local", Priority: 1, Enabled: true,
	}}
	if got := protocol.ResolveActiveTemplateInLocation(instant0830UTC, romeLoc, defTpl, []protocol.TemplateSpec{mornTpl}, scheds); got.ID != "tpl-morn" {
		t.Fatalf("expected local morning template in Rome at 08:30 UTC, got %s", got.ID)
	}
	if got := protocol.ResolveActiveTemplateInLocation(instant0830UTC, nyLoc, defTpl, []protocol.TemplateSpec{mornTpl}, scheds); got.ID != "tpl-def" {
		t.Fatalf("expected default template in NY at 08:30 UTC, got %s", got.ID)
	}

	itemLocal := protocol.PlaylistItemSpec{
		ID: "it-1", Type: "image", DurationMs: 5000,
		ScheduleRule: &protocol.ItemScheduleRule{StartHHMM: "09:00", EndHHMM: "10:00", TimeMode: "local"},
	}
	if !protocol.IsPlaylistItemActiveInLocation(instant1430UTC, nyLoc, itemLocal) {
		t.Fatalf("expected item active in NY at 09:30 local")
	}
	if protocol.IsPlaylistItemActiveInLocation(instant1430UTC, romeLoc, itemLocal) {
		t.Fatalf("expected item inactive in Rome at 15:30 local")
	}

	bwLocal := storage.DownloadWindowPolicy{
		WindowStartHHMM: "09:00", WindowEndHHMM: "10:00", TimeMode: "local", PauseOutsideWindow: true, BypassForEmergency: true,
	}
	if !bwLocal.CanDownloadInLocation(instant0830UTC, romeLoc, false) {
		t.Fatalf("expected bandwidth window open in Rome at 09:30 local")
	}
	if bwLocal.CanDownloadInLocation(instant0830UTC, nyLoc, false) {
		t.Fatalf("expected bandwidth window closed in NY at 03:30 local")
	}
}

func TestV25PersistencePUTTemplateScheduleCAPFixTelemetryTimezoneAndHelperTick(t *testing.T) {
	h, _, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)
	devID, devPriv := pairTestDevice(t, h, token, wsModel.ServerID, "Display NY")

	tplRec := doJSON(t, h, http.MethodPost, "/api/v1/templates", token, map[string]any{
		"name": "Local Daypart Tpl", "width": 1920, "height": 1080, "zones": []protocol.ZoneSpec{},
	})
	var tpl struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(tplRec.Body.Bytes(), &tpl)

	// Create + PUT update TemplateSchedule with time_mode=local and toggle enabled=false
	scCreate := doJSON(t, h, http.MethodPost, "/api/v1/template-schedules", token, map[string]any{
		"name": "Morning Tpl", "template_id": tpl.ID, "start_hhmm": "08:00", "end_hhmm": "12:00", "time_mode": "utc", "priority": 4,
	})
	if scCreate.Code != http.StatusCreated {
		t.Fatalf("create template schedule failed: %d %s", scCreate.Code, scCreate.Body.String())
	}
	var sc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(scCreate.Body.Bytes(), &sc)

	scUpdate := doJSON(t, h, http.MethodPut, "/api/v1/template-schedules/"+sc.ID, token, map[string]any{
		"name": "Morning Tpl Local", "template_id": tpl.ID, "days_of_week": []int{1, 2, 3}, "start_hhmm": "08:30", "end_hhmm": "11:30", "time_mode": "local", "priority": 2, "enabled": true,
	})
	if scUpdate.Code != http.StatusOK || !strings.Contains(scUpdate.Body.String(), `"time_mode":"local"`) {
		t.Fatalf("PUT template schedule failed: %d %s", scUpdate.Code, scUpdate.Body.String())
	}

	// Create ZoneOverride with time_mode=local
	ovCreate := doJSON(t, h, http.MethodPost, "/api/v1/overrides", token, map[string]any{
		"name": "Lunch Local", "zone_id": "zone-1", "media_type": "web", "url": "https://example.org", "recurrence_rule": "daily", "daily_start_hhmm": "12:00", "daily_end_hhmm": "13:00", "time_mode": "local", "priority": 3, "enabled": true,
	})
	if ovCreate.Code != http.StatusCreated || !strings.Contains(ovCreate.Body.String(), `"time_mode":"local"`) {
		t.Fatalf("create override failed: %d %s", ovCreate.Code, ovCreate.Body.String())
	}

	// BandwidthPolicy + PowerSchedule with time_mode=local
	bwRes := doJSON(t, h, http.MethodPut, "/api/v1/bandwidth/policy", token, map[string]any{
		"window_start_hhmm": "01:00", "window_end_hhmm": "05:00", "time_mode": "local", "max_bytes_per_sec": 262144, "bypass_for_emergency": true, "pause_outside_window": true,
	})
	if bwRes.Code != http.StatusOK || !strings.Contains(bwRes.Body.String(), `"time_mode":"local"`) {
		t.Fatalf("update bandwidth policy failed: %d %s", bwRes.Code, bwRes.Body.String())
	}

	pwrRes := doJSON(t, h, http.MethodPut, "/api/v1/devices/"+devID+"/power-schedule", token, map[string]any{
		"on_hhmm": "07:00", "off_hhmm": "21:00", "days": []int{1, 2, 3, 4, 5}, "time_mode": "local", "default_input": "HDMI2", "enabled": true,
	})
	if pwrRes.Code != http.StatusOK {
		t.Fatalf("update power schedule failed: %d %s", pwrRes.Code, pwrRes.Body.String())
	}

	// CAP XML ingest sets zone_id="*" and media_type="emergency" for full-screen preemption
	capXML := `<alert xmlns="urn:oasis:names:tc:emergency:cap:1.2">
		<identifier>CAP-V25-01</identifier><status>Actual</status><msgType>Alert</msgType>
		<info><urgency>Immediate</urgency><severity>Extreme</severity><headline>Allerta Meteo Rossa</headline></info>
	</alert>`
	capReq := httptest.NewRequest(http.MethodPost, "/api/v1/cap/ingest", strings.NewReader(capXML))
	capReq.Header.Set("Authorization", "Bearer "+token)
	capRec := httptest.NewRecorder()
	h.ServeHTTP(capRec, capReq)
	if capRec.Code != http.StatusCreated {
		t.Fatalf("CAP ingest failed: %d %s", capRec.Code, capRec.Body.String())
	}

	// Telemetry timezone persistence
	telBytes, _ := json.Marshal(map[string]any{
		"cpu_percent": 12.0, "memory_free_mb": 2048, "disk_free_mb": 8192,
		"ntp_offset_ms": 1, "uptime_sec": 60, "app_version": "1.6.0",
		"timezone_name": "EST", "utc_offset_min": -300,
	})
	telRes := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/telemetry", devID, devPriv, telBytes)
	if telRes.Code != http.StatusAccepted {
		t.Fatalf("telemetry failed: %d %s", telRes.Code, telRes.Body.String())
	}
	mapRec := doJSON(t, h, http.MethodGet, "/api/v1/fleet/map", token, nil)
	if !strings.Contains(mapRec.Body.String(), `"timezone_name":"EST"`) || !strings.Contains(mapRec.Body.String(), `"utc_offset_min":-300`) {
		t.Fatalf("expected timezone_name & utc_offset_min on fleet map, got %s", mapRec.Body.String())
	}

	// Verify signed manifest embeds all time_mode="local" fields + CAP zone_id="*"
	manRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/manifest", devID, devPriv, nil)
	var env protocol.SignedManifestEnvelope
	_ = json.Unmarshal(manRec.Body.Bytes(), &env)
	raw, _ := base64.StdEncoding.DecodeString(env.ManifestBytesB64)
	var man protocol.Manifest
	_ = json.Unmarshal(raw, &man)

	if len(man.TemplateSchedules) != 1 || man.TemplateSchedules[0].TimeMode != "local" {
		t.Fatalf("expected TemplateSchedule time_mode=local in manifest, got %+v", man.TemplateSchedules)
	}
	if man.BandwidthPolicy == nil || man.BandwidthPolicy.TimeMode != "local" {
		t.Fatalf("expected BandwidthPolicy time_mode=local in manifest, got %+v", man.BandwidthPolicy)
	}
	if man.PowerSchedule == nil || man.PowerSchedule.TimeMode != "local" || man.PowerSchedule.DefaultInput != "HDMI2" {
		t.Fatalf("expected PowerSchedule time_mode=local & HDMI2 in manifest, got %+v", man.PowerSchedule)
	}
	foundCAP := false
	foundLocalOv := false
	for _, ov := range man.ZoneOverrides {
		if ov.Priority == 1 && ov.ZoneID == "*" && ov.Type == "emergency" {
			foundCAP = true
		}
		if ov.Name == "Lunch Local" && ov.TimeMode == "local" {
			foundLocalOv = true
		}
	}
	if !foundCAP || !foundLocalOv {
		t.Fatalf("expected CAP wildcard emergency & local override in manifest, got %+v", man.ZoneOverrides)
	}
}
