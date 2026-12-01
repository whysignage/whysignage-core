package workers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestSchedulerTriggerFeedsJSONWeatherAndRSSWithCondition(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	ctx := context.Background()
	database, err := db.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "v210_feeds.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	repo := db.NewRepository(database)
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace: %v", err)
	}

	hotWeatherSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"current":{"temperature_2m":36.5,"condition":"Heatwave"}}`))
	}))
	defer hotWeatherSrv.Close()

	coolWeatherSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"current":{"temperature_2m":21.0,"condition":"Mild"}}`))
	}))
	defer coolWeatherSrv.Close()

	rssSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<?xml version="1.0"?><rss><channel><item><title>Traffico regolare</title></item><item><title>ALLERTA Meteo Temporali</title></item></channel></rss>`))
	}))
	defer rssSrv.Close()

	_ = repo.SaveTriggerRule(ctx, &db.TriggerRule{
		WorkspaceID:   wsModel.ID,
		Name:          "Promo Caldo",
		SourceType:    "weather",
		ZoneID:        "main",
		MediaType:     "web",
		URL:           hotWeatherSrv.URL,
		ConditionExpr: "current.temperature_2m > 32",
		DurationSec:   300,
		Enabled:       true,
	})
	_ = repo.SaveTriggerRule(ctx, &db.TriggerRule{
		WorkspaceID:   wsModel.ID,
		Name:          "Promo Caldo Non Attiva",
		SourceType:    "json",
		ZoneID:        "main",
		MediaType:     "web",
		URL:           coolWeatherSrv.URL,
		ConditionExpr: "current.temperature_2m > 32",
		DurationSec:   300,
		Enabled:       true,
	})
	_ = repo.SaveTriggerRule(ctx, &db.TriggerRule{
		WorkspaceID:   wsModel.ID,
		Name:          "RSS Protezione Civile",
		SourceType:    "rss",
		ZoneID:        "main",
		MediaType:     "web",
		URL:           rssSrv.URL,
		ConditionExpr: "title contains allerta",
		DurationSec:   240,
		Enabled:       true,
	})

	sched := NewScheduler(repo, nil, nil)
	if fired := sched.SyncTriggerFeedsAll(ctx); fired != 2 {
		t.Fatalf("expected 2 overrides (weather + rss matched), got %d", fired)
	}
	if fired := sched.SyncTriggerFeedsAll(ctx); fired != 0 {
		t.Fatalf("expected 0 duplicate overrides on second poll, got %d", fired)
	}

	ovs, _ := repo.ListZoneOverrides(ctx, wsModel.ID)
	if len(ovs) != 2 {
		t.Fatalf("expected exactly 2 overrides in DB, got %d: %+v", len(ovs), ovs)
	}
	var hasWeather, hasRSS bool
	for _, ov := range ovs {
		if ov.Priority == protocol.PriorityTrigger && strings.Contains(ov.Name, "current.temperature_2m > 32") {
			hasWeather = true
		}
		if ov.Priority == protocol.PriorityTrigger && strings.Contains(ov.Name, "title contains allerta") {
			hasRSS = true
		}
	}
	if !hasWeather || !hasRSS {
		t.Fatalf("expected weather and rss overrides, got %+v", ovs)
	}
}
