package workers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestSchedulerDataBoundSyncAndMQTTTrigger(t *testing.T) {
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
