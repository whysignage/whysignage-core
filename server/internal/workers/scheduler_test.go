package workers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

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
