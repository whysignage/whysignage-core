package workers

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/ws"
)

func TestProcessTranscodeJobs(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "v223_workers.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	repo := db.NewRepository(database)
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace: %v", err)
	}
	cas, err := storage.NewLocalCAS(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalCAS: %v", err)
	}

	srcMeta, err := cas.Put(ctx, bytes.NewReader([]byte("raw-mov-source-bytes")))
	if err != nil {
		t.Fatalf("cas.Put: %v", err)
	}
	srcAsset := &db.MediaAsset{
		WorkspaceID: wsModel.ID,
		Filename:    "promo.mov",
		MimeType:    "video/quicktime",
		SizeBytes:   srcMeta.SizeBytes,
		DurationMs:  12000,
		SHA256Hash:  srcMeta.SHA256,
	}
	if err := repo.CreateMediaAsset(ctx, srcAsset); err != nil {
		t.Fatalf("CreateMediaAsset: %v", err)
	}
	job := &db.TranscodeJob{
		WorkspaceID:   wsModel.ID,
		MediaID:       srcAsset.ID,
		TargetProfile: "1080p_h264",
		Status:        "queued",
	}
	if err := repo.CreateTranscodeJob(ctx, job); err != nil {
		t.Fatalf("CreateTranscodeJob: %v", err)
	}

	sched := NewScheduler(repo, ws.NewHub(repo, nil), nil)
	sched.SetStorage(cas)
	sched.SetTranscoder(func(ctx context.Context, inputPath, profile, outputPath string) (string, error) {
		if err := os.WriteFile(outputPath, []byte("encoded-h264-1080p"), 0o600); err != nil {
			return "", err
		}
		return "video/mp4", nil
	})

	if n := sched.ProcessTranscodeJobs(ctx); n != 1 {
		t.Fatalf("expected 1 processed transcode job, got %d", n)
	}
	gotJob, err := repo.GetTranscodeJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("GetTranscodeJob: %v", err)
	}
	if gotJob.Status != "completed" || gotJob.ProgressPct != 100 || gotJob.OutputSHA256 == "" {
		t.Fatalf("unexpected completed job: %+v", gotJob)
	}
	gotAsset, err := repo.GetMediaAsset(ctx, srcAsset.ID)
	if err != nil {
		t.Fatalf("GetMediaAsset: %v", err)
	}
	if len(gotAsset.Variants) != 1 || gotAsset.Variants[0].Profile != "1080p_h264" || gotAsset.Variants[0].SHA256Hash != gotJob.OutputSHA256 {
		t.Fatalf("expected MediaVariant attached, got %+v", gotAsset.Variants)
	}
}
