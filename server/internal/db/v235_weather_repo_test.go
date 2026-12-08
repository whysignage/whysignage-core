package db

import (
	"context"
	"testing"
)

func TestV235WeatherRepositoryLifecycle(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer d.Close()

	repo := NewRepository(d)
	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("workspace: %v", err)
	}

	cfg := &WeatherConfig{
		WorkspaceID: ws.ID,
		Slug:        "milano-hall",
		Name:        "Hall Milano",
		City:        "Milano",
		Country:     "IT",
		Latitude:    45.4642,
		Longitude:   9.1900,
		Provider:    "met_norway",
		ShowHourly:  true,
		ShowDaily:   true,
	}
	if err := repo.CreateWeatherConfig(ctx, cfg); err != nil {
		t.Fatalf("create weather config: %v", err)
	}

	snap := &WeatherSnapshot{
		Provider:    "met_norway",
		Attribution: "Weather data from MET Norway",
		FetchedAt:   nowRFC3339(),
		Condition:   "clear",
		TempC:       21.4,
	}
	if err := repo.SaveWeatherSnapshot(ctx, cfg.ID, snap, ""); err != nil {
		t.Fatalf("save snapshot: %v", err)
	}

	got, err := repo.GetWeatherConfigBySlug(ctx, "milano-hall")
	if err != nil || got.CachedSnapshot == nil || got.CachedSnapshot.TempC != 21.4 {
		t.Fatalf("unexpected cached weather config: %+v err=%v", got, err)
	}
}
