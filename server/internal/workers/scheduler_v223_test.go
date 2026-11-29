package workers

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/ws"
)

func TestProcessTranscodeJobsAndSyncAuthWebSources(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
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

	// 1. Transcoding pipeline test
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
	sched.SetSecret([]byte("super-secret-vault-key-32-bytes!!"))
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

	// 2. AuthWebSource encrypted credential injection + CAS snapshot test
	var seenAuth string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><head><title>KPI Q4</title></head><body>Revenue +24%</body></html>"))
	}))
	defer upstream.Close()

	src := &db.AuthWebSource{
		WorkspaceID:      wsModel.ID,
		Name:             "PowerBI Executive",
		TargetURL:        upstream.URL,
		AuthType:         "bearer",
		Mode:             "snapshot",
		RefreshIntervalS: 60,
		Enabled:          true,
	}
	if err := repo.SaveAuthWebSource(ctx, src); err != nil {
		t.Fatalf("SaveAuthWebSource: %v", err)
	}
	enc, err := EncryptVaultSecret([]byte("super-secret-vault-key-32-bytes!!"), wsModel.ID, src.ID, `{"token":"pbi-secret-999"}`)
	if err != nil {
		t.Fatalf("EncryptVaultSecret: %v", err)
	}
	src.SecretEnc = enc
	if err := repo.SaveAuthWebSource(ctx, src); err != nil {
		t.Fatalf("SaveAuthWebSource secret: %v", err)
	}

	if synced := sched.SyncAuthWebSourcesAll(ctx); synced != 1 {
		t.Fatalf("expected 1 synced AuthWebSource, got %d", synced)
	}
	if seenAuth != "Bearer pbi-secret-999" {
		t.Fatalf("expected injected Authorization header, got %q", seenAuth)
	}
	updatedSrc, err := repo.GetAuthWebSource(ctx, src.ID)
	if err != nil || updatedSrc.LastSnapshotMediaID == "" {
		t.Fatalf("expected LastSnapshotMediaID set, got %+v err=%v", updatedSrc, err)
	}
	snapAsset, err := repo.GetMediaAsset(ctx, updatedSrc.LastSnapshotMediaID)
	if err != nil || snapAsset.MimeType != "image/svg+xml" || snapAsset.SizeBytes == 0 {
		t.Fatalf("unexpected snapshot asset: %+v err=%v", snapAsset, err)
	}
}
