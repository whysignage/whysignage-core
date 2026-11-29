package workers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/notify"
	"github.com/whysignage/whysignage-core/server/internal/ws"
)

func TestProcessMediaLifecycleAll(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	ctx := context.Background()
	database, err := db.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "v222_lifecycle.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	repo := db.NewRepository(database)
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace: %v", err)
	}

	var mu sync.Mutex
	var events []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Event string `json:"event"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		events = append(events, body.Event)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := repo.CreateWebhook(ctx, &db.NotificationWebhook{
		WorkspaceID: wsModel.ID,
		Name:        "Lifecycle Hook",
		URL:         srv.URL,
		Events:      []string{"*"},
		Enabled:     true,
	}); err != nil {
		t.Fatalf("CreateWebhook: %v", err)
	}

	now := time.Now().UTC()
	expSoon := &db.MediaAsset{
		WorkspaceID: wsModel.ID,
		Filename:    "expiring-soon.jpg",
		MimeType:    "image/jpeg",
		SizeBytes:   123,
		DurationMs:  5000,
		SHA256Hash:  "aaaa1111bbbb2222cccc3333dddd4444eeee5555ffff66667777888899990000",
		ExpiresAt:   now.Add(6 * time.Hour).Format(time.RFC3339),
		AutoArchive: true,
	}
	if err := repo.CreateMediaAsset(ctx, expSoon); err != nil {
		t.Fatalf("create expiring soon asset: %v", err)
	}

	expiredArchive := &db.MediaAsset{
		WorkspaceID: wsModel.ID,
		Filename:    "already-expired.jpg",
		MimeType:    "image/jpeg",
		SizeBytes:   456,
		DurationMs:  5000,
		SHA256Hash:  "1111222233334444555566667777888899990000aaaabbbbccccddddeeeeffff",
		ExpiresAt:   now.Add(-1 * time.Hour).Format(time.RFC3339),
		AutoArchive: true,
	}
	if err := repo.CreateMediaAsset(ctx, expiredArchive); err != nil {
		t.Fatalf("create expired asset: %v", err)
	}

	sched := NewScheduler(repo, ws.NewHub(repo, nil), nil)
	sched.SetNotifier(notify.NewDispatcher(nil))

	archived, alerted := sched.ProcessMediaLifecycleAll(ctx)
	if archived != 1 || alerted != 1 {
		t.Fatalf("expected archived=1 alerted=1, got archived=%d alerted=%d", archived, alerted)
	}

	// Running again should not duplicate notification or re-archive already archived item.
	archived2, alerted2 := sched.ProcessMediaLifecycleAll(ctx)
	if archived2 != 0 || alerted2 != 0 {
		t.Fatalf("expected idempotent second run (0,0), got (%d,%d)", archived2, alerted2)
	}

	active, err := repo.ListMediaAssets(ctx, wsModel.ID)
	if err != nil {
		t.Fatalf("ListMediaAssets: %v", err)
	}
	if len(active) != 1 || active[0].ID != expSoon.ID {
		t.Fatalf("expected only expiring-soon active asset, got %#v", active)
	}

	allWithArchived, err := repo.ListMediaAssetsWithOptions(ctx, wsModel.ID, true)
	if err != nil {
		t.Fatalf("ListMediaAssetsWithOptions: %v", err)
	}
	if len(allWithArchived) != 2 {
		t.Fatalf("expected 2 total assets including archived, got %d", len(allWithArchived))
	}

	purged, err := repo.ListPurgedMediaHashes(ctx, wsModel.ID)
	if err != nil {
		t.Fatalf("ListPurgedMediaHashes: %v", err)
	}
	if len(purged) != 1 || purged[0] != expiredArchive.SHA256Hash {
		t.Fatalf("expected expired SHA in purged_media_hashes, got %#v", purged)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(events) != 2 {
		t.Fatalf("expected 2 webhook notifications (expiring + archived), got %#v", events)
	}
}
