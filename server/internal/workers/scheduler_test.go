package workers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/notify"
)

func TestSchedulerDataBoundSyncAndMQTTTrigger(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	ctx := context.Background()
	database, err := db.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "workers.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	repo := db.NewRepository(database)
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace: %v", err)
	}

	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"item":"Coffee","price":"1.50"}]`))
	}))
	defer feed.Close()

	src := &db.DataBoundSourceRecord{
		WorkspaceID: wsModel.ID,
		Name:        "Menu Auto",
		Kind:        "json_rest",
		URL:         feed.URL,
	}
	if err := repo.SaveDataBoundSource(ctx, src); err != nil {
		t.Fatalf("SaveDataBoundSource: %v", err)
	}

	rule := &db.TriggerRule{
		WorkspaceID: wsModel.ID,
		Name:        "whysignage/triggers/door_open",
		SourceType:  "mqtt",
		ZoneID:      "main",
		MediaType:   "web",
		URL:         "https://welcome.local",
		DurationSec: 45,
		Enabled:     true,
	}
	if err := repo.SaveTriggerRule(ctx, rule); err != nil {
		t.Fatalf("SaveTriggerRule: %v", err)
	}

	sched := NewScheduler(repo, nil, nil)
	if n := sched.SyncDataBoundAll(ctx); n != 1 {
		t.Fatalf("expected 1 synced databound source, got %d", n)
	}
	updatedSrc, _ := repo.GetDataBoundSource(ctx, src.ID)
	if !strings.Contains(updatedSrc.CachedRowsJSON, "Coffee") {
		t.Fatalf("expected Coffee cached by background sync, got %s", updatedSrc.CachedRowsJSON)
	}

	if fired := sched.ProcessMQTTMessage(ctx, "whysignage/triggers/door_open", []byte(`{"door":"front"}`)); fired != 1 {
		t.Fatalf("expected 1 MQTT trigger override created, got %d", fired)
	}
	ovs, _ := repo.ListZoneOverrides(ctx, wsModel.ID)
	if len(ovs) != 1 || ovs[0].Priority != 2 {
		t.Fatalf("expected Priority 2 ZoneOverride from MQTT trigger, got %+v", ovs)
	}
}

func TestSchedulerTriggerFeedsICalAndCAP(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "feeds.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	repo := db.NewRepository(database)
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace: %v", err)
	}

	now := time.Now().UTC()
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	icsBody := fmt.Sprintf("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:room-1\r\nSUMMARY:Board Meeting\r\nDTSTART:%s\r\nDTEND:%s\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n",
		now.Add(-5*time.Minute).Format("20060102T150405Z"),
		now.Add(25*time.Minute).Format("20060102T150405Z"),
	)
	icalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(icsBody))
	}))
	defer icalSrv.Close()

	capSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<alert><identifier>cap-fire-99</identifier><status>Actual</status><msgType>Alert</msgType><info><urgency>Immediate</urgency><severity>Extreme</severity><headline>Evacuate Building</headline></info></alert>`))
	}))
	defer capSrv.Close()

	_ = repo.SaveTriggerRule(ctx, &db.TriggerRule{
		WorkspaceID: wsModel.ID,
		Name:        "Room A Busy",
		SourceType:  "ical",
		ZoneID:      "main",
		MediaType:   "web",
		URL:         icalSrv.URL,
		DurationSec: 300,
		Enabled:     true,
	})
	_ = repo.SaveTriggerRule(ctx, &db.TriggerRule{
		WorkspaceID: wsModel.ID,
		Name:        "CAP Feed",
		SourceType:  "cap",
		ZoneID:      "main",
		MediaType:   "web",
		URL:         capSrv.URL,
		DurationSec: 120,
		Enabled:     true,
	})

	sched := NewScheduler(repo, nil, nil)
	if fired := sched.SyncTriggerFeedsAll(ctx); fired != 2 {
		t.Fatalf("expected 2 overrides from iCal + CAP polling, got %d", fired)
	}
	// Second run must deduplicate already active overrides
	if fired := sched.SyncTriggerFeedsAll(ctx); fired != 0 {
		t.Fatalf("expected 0 duplicate overrides on second poll, got %d", fired)
	}

	ovs, _ := repo.ListZoneOverrides(ctx, wsModel.ID)
	var hasP1, hasP2 bool
	for _, ov := range ovs {
		if ov.Priority == protocol.PriorityEmergency && strings.Contains(ov.Name, "cap-fire-99") {
			hasP1 = true
		}
		if ov.Priority == protocol.PriorityTrigger && strings.Contains(ov.Name, "Board Meeting") {
			hasP2 = true
		}
	}
	if !hasP1 || !hasP2 {
		t.Fatalf("expected Priority 1 CAP and Priority 2 CalDAV overrides, got %+v", ovs)
	}
}

func TestSchedulerOfflineWatchdogDeduplicatesAndRecovers(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	ctx := context.Background()
	database, err := db.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "watchdog.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	repo := db.NewRepository(database)
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace: %v", err)
	}

	var webhookCalls int
	var lastEvent string
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhookCalls++
		raw, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		if ev, ok := m["event"].(string); ok {
			lastEvent = ev
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	_ = repo.CreateWebhook(ctx, &db.NotificationWebhook{
		WorkspaceID: wsModel.ID,
		Name:        "OpsWatchdog",
		URL:         hookSrv.URL,
		Events:      []string{"device_offline"},
		Enabled:     true,
	})

	dev := &db.Device{
		ID:             "dev-watchdog-1",
		WorkspaceID:    wsModel.ID,
		Name:           "Totem Ingresso",
		Hostname:       "totem-01",
		Resolution:     "1920x1080",
		OSType:         "linux",
		AppVersion:     "2.6.0",
		PubEd25519:     "test-pub-ed",
		PubX25519:      "test-pub-x",
		CodeCommitment: "commit-1",
		CodeExpiresAt:  time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
	}
	if err := repo.UpsertPendingDevice(ctx, dev); err != nil {
		t.Fatalf("UpsertPendingDevice: %v", err)
	}
	if err := repo.ApproveDevice(ctx, dev.ID, "Totem Ingresso", "", ""); err != nil {
		t.Fatalf("ApproveDevice: %v", err)
	}
	staleHB := time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339)
	_, _ = database.Exec(ctx, `UPDATE devices SET status = 'online', last_heartbeat = ? WHERE id = ?`,
		staleHB, dev.ID)

	sched := NewScheduler(repo, nil, nil)
	sched.SetNotifier(notify.NewDispatcher(nil))
	sched.SetOfflineThreshold(2 * time.Minute)

	if alerted := sched.CheckOfflineDevicesAll(ctx); alerted != 1 {
		t.Fatalf("expected 1 offline alert, got %d", alerted)
	}
	if curDev, err := repo.GetDevice(ctx, dev.ID); err != nil || curDev.Status != "offline" || curDev.LastHeartbeat != staleHB {
		t.Fatalf("expected device status='offline' with preserved last_heartbeat %s, got %+v (err=%v)", staleHB, curDev, err)
	}
	if webhookCalls != 1 || lastEvent != "device_offline" {
		t.Fatalf("expected 1 webhook dispatch with device_offline, calls=%d ev=%s", webhookCalls, lastEvent)
	}
	// Second tick while still offline must deduplicate
	if alerted := sched.CheckOfflineDevicesAll(ctx); alerted != 0 {
		t.Fatalf("expected 0 duplicate alerts on second check, got %d", alerted)
	}

	// Device recovers -> clears dedup, then going offline again re-alerts
	if err := repo.UpdateDeviceStatus(ctx, dev.ID, "online", "{}"); err != nil {
		t.Fatalf("UpdateDeviceStatus: %v", err)
	}
	if alerted := sched.CheckOfflineDevicesAll(ctx); alerted != 0 {
		t.Fatalf("expected 0 alerts when online, got %d", alerted)
	}
	_, _ = database.Exec(ctx, `UPDATE devices SET last_heartbeat = ? WHERE id = ?`,
		time.Now().UTC().Add(-5*time.Minute).Format(time.RFC3339), dev.ID)
	if alerted := sched.CheckOfflineDevicesAll(ctx); alerted != 1 {
		t.Fatalf("expected 1 alert after recovery & repeat outage, got %d", alerted)
	}
}

func TestV213SchedulerDataBoundSkipsManualAndCAPDispatchesEmergencyWebhook(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	ctx := context.Background()
	database, err := db.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "v213-sched.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	repo := db.NewRepository(database)
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace: %v", err)
	}

	// 1. Manual DataBound source with no URL should be skipped cleanly; JSON feed should sync & broadcast
	_ = repo.SaveDataBoundSource(ctx, &db.DataBoundSourceRecord{
		WorkspaceID:    wsModel.ID,
		Name:           "Manual Menu",
		Kind:           "manual",
		CachedRowsJSON: `[{"item":"Coffee"}]`,
	})
	remoteFeed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"item":"Espresso","price":"1.50"}]`))
	}))
	defer remoteFeed.Close()

	_ = repo.SaveDataBoundSource(ctx, &db.DataBoundSourceRecord{
		WorkspaceID:    wsModel.ID,
		Name:           "Remote Prices",
		Kind:           "json_rest",
		URL:            remoteFeed.URL,
		CachedRowsJSON: `[]`,
	})

	// 2. CAP emergency feed should trigger emergency webhook
	var hookEvent string
	var hookCalls int
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hookCalls++
		raw, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		if ev, ok := m["event"].(string); ok {
			hookEvent = ev
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	_ = repo.CreateWebhook(ctx, &db.NotificationWebhook{
		WorkspaceID: wsModel.ID,
		Name:        "EmergencyHook",
		URL:         hookSrv.URL,
		Events:      []string{"emergency"},
		Enabled:     true,
	})

	capSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<alert xmlns="urn:oasis:names:tc:emergency:cap:1.2">
			<identifier>cap-v213-1</identifier>
			<msgType>Alert</msgType>
			<info>
				<severity>Extreme</severity>
				<urgency>Immediate</urgency>
				<headline>Evacuazione immediata test</headline>
			</info>
		</alert>`))
	}))
	defer capSrv.Close()

	_ = repo.SaveTriggerRule(ctx, &db.TriggerRule{
		WorkspaceID: wsModel.ID,
		Name:        "CAP Feed",
		SourceType:  "cap",
		URL:         capSrv.URL,
		ZoneID:      "*",
		MediaType:   "emergency",
		DurationSec: 120,
		Enabled:     true,
	})

	sched := NewScheduler(repo, nil, nil)
	sched.SetNotifier(notify.NewDispatcher(nil))

	if synced := sched.SyncDataBoundAll(ctx); synced != 1 {
		t.Fatalf("expected 1 synced remote databound source (skipping manual), got %d", synced)
	}
	sources, _ := repo.ListDataBoundSources(ctx, wsModel.ID)
	for _, s := range sources {
		if s.Name == "Manual Menu" && s.LastError != "" {
			t.Fatalf("expected manual source to have no sync error, got %q", s.LastError)
		}
		if s.Name == "Remote Prices" && !strings.Contains(s.CachedRowsJSON, "Espresso") {
			t.Fatalf("expected remote feed cached rows updated, got %s", s.CachedRowsJSON)
		}
	}

	if fired := sched.SyncTriggerFeedsAll(ctx); fired != 1 {
		t.Fatalf("expected 1 CAP trigger fired, got %d", fired)
	}
	if hookCalls != 1 || hookEvent != "emergency" {
		t.Fatalf("expected 1 emergency webhook dispatch, calls=%d event=%s", hookCalls, hookEvent)
	}
}

func TestSchedulerRetentionGCAndMQTTWildcards(t *testing.T) {
	if !matchMQTTTopic("sensors/+/temp", "sensors/lobby/temp") {
		t.Fatal("expected single-level + wildcard match")
	}
	if matchMQTTTopic("sensors/+/temp", "sensors/lobby/zone/temp") {
		t.Fatal("expected + not to match multiple levels")
	}
	if !matchMQTTTopic("sensors/#", "sensors/lobby/zone/temp") {
		t.Fatal("expected multi-level # wildcard match")
	}

	ctx := context.Background()
	database, err := db.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "gc.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	repo := db.NewRepository(database)
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace: %v", err)
	}
	if err := repo.SetWorkspaceRetentionDays(ctx, wsModel.ID, 7); err != nil {
		t.Fatalf("SetWorkspaceRetentionDays: %v", err)
	}

	cas, err := storage.NewLocalCAS(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalCAS: %v", err)
	}
	meta, err := cas.Put(ctx, strings.NewReader("archived-blob"))
	if err != nil {
		t.Fatalf("cas.Put: %v", err)
	}
	oldAsset := &db.MediaAsset{
		WorkspaceID: wsModel.ID,
		Filename:    "old-archived.png",
		MimeType:    "image/png",
		SizeBytes:   meta.SizeBytes,
		DurationMs:  5000,
		SHA256Hash:  meta.SHA256,
		ArchivedAt:  time.Now().Add(-10 * 24 * time.Hour).UTC().Format(time.RFC3339),
	}
	if err := repo.CreateMediaAsset(ctx, oldAsset); err != nil {
		t.Fatalf("CreateMediaAsset: %v", err)
	}
	_ = repo.ArchiveMediaAsset(ctx, oldAsset.ID, time.Now().Add(-10*24*time.Hour).UTC().Format(time.RFC3339))

	sched := NewScheduler(repo, nil, nil)
	sched.SetStorage(cas)
	sched.ProcessMediaLifecycleAll(ctx)

	if _, gErr := repo.GetMediaAsset(ctx, oldAsset.ID); gErr == nil {
		t.Fatal("expected expired archived media asset to be deleted by retention GC")
	}
	if rc, _, oErr := cas.Open(ctx, meta.SHA256); oErr == nil {
		_ = rc.Close()
		t.Fatal("expected CAS blob to be deleted by retention GC")
	}
}
