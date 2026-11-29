package workers

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/notify"
)

func TestSchedulerWorkspaceSMTPWithoutWebhooks(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "v219_smtp.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	repo := db.NewRepository(database)
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace: %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock smtp: %v", err)
	}
	defer ln.Close()

	var mu sync.Mutex
	var captured strings.Builder
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("220 mock.smtp ESMTP\r\n"))
		r := bufio.NewReader(conn)
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				mu.Lock()
				captured.WriteString(line)
				mu.Unlock()
				if strings.TrimSpace(line) == "." {
					inData = false
					_, _ = conn.Write([]byte("250 OK queued\r\n"))
				}
				continue
			}
			upper := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				_, _ = conn.Write([]byte("250-mock.smtp\r\n250 OK\r\n"))
			case strings.HasPrefix(upper, "MAIL FROM:"), strings.HasPrefix(upper, "RCPT TO:"):
				_, _ = conn.Write([]byte("250 OK\r\n"))
			case strings.HasPrefix(upper, "DATA"):
				inData = true
				_, _ = conn.Write([]byte("354 End data with <CR><LF>.<CR><LF>\r\n"))
			case strings.HasPrefix(upper, "QUIT"):
				_, _ = conn.Write([]byte("221 Bye\r\n"))
				return
			default:
				_, _ = conn.Write([]byte("250 OK\r\n"))
			}
		}
	}()

	host, port, _ := net.SplitHostPort(ln.Addr().String())
	if err := repo.UpsertWorkspaceSMTPConfig(ctx, &db.WorkspaceSMTPConfig{
		WorkspaceID: wsModel.ID,
		Host:        host,
		Port:        port,
		FromAddr:    "alerts@whysignage.local",
		ToAddrs:     "ops@whysignage.local",
		Enabled:     true,
	}); err != nil {
		t.Fatalf("UpsertWorkspaceSMTPConfig: %v", err)
	}

	// Register an approved device whose last_heartbeat is stale (> 30s) and verify 0 webhooks exist.
	dev := &db.Device{
		WorkspaceID:   wsModel.ID,
		Name:          "Lobby Kiosk",
		Hostname:      "lobby-1",
		OSType:        "linux",
		PairingStatus: "pending",
		PubEd25519:    "k-smtp-test",
		Status:        "online",
	}
	if err := repo.UpsertPendingDevice(ctx, dev); err != nil {
		t.Fatalf("UpsertPendingDevice: %v", err)
	}
	if err := repo.ApproveDevice(ctx, dev.ID, "Lobby Kiosk", "", ""); err != nil {
		t.Fatalf("ApproveDevice: %v", err)
	}
	// Force update status + stale heartbeat directly
	if _, err := database.Exec(ctx, `UPDATE devices SET status = 'online', last_heartbeat = ? WHERE id = ?`,
		time.Now().UTC().Add(-2*time.Minute).Format(time.RFC3339), dev.ID); err != nil {
		t.Fatalf("update heartbeat: %v", err)
	}

	sched := NewScheduler(repo, nil, slog.Default())
	sched.SetOfflineThreshold(30 * time.Second)
	sched.SetNotifier(notify.NewDispatcher(nil))

	alerted := sched.CheckOfflineDevicesAll(ctx)
	if alerted != 1 {
		t.Fatalf("expected 1 offline alert, got %d", alerted)
	}

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for workspace SMTP email delivery")
	}

	mu.Lock()
	mailBody := captured.String()
	mu.Unlock()
	if !strings.Contains(mailBody, "Subject: [WhySignage] device_offline") || !strings.Contains(mailBody, "Lobby Kiosk") {
		t.Fatalf("expected device_offline SMTP message with Lobby Kiosk, got:\n%s", mailBody)
	}
}

func TestSchedulerNextcloudFolderPeriodicSync(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	ctx := context.Background()
	tmp := t.TempDir()
	database, err := db.Open(ctx, "sqlite://"+filepath.Join(tmp, "v219_nextcloud.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	repo := db.NewRepository(database)
	wsModel, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace: %v", err)
	}
	cas, err := storage.NewLocalCAS(filepath.Join(tmp, "cas"))
	if err != nil {
		t.Fatalf("NewLocalCAS: %v", err)
	}

	imgPayload := []byte("<svg xmlns='http://www.w3.org/2000/svg'><rect width='10' height='10'/></svg>")
	expectedSum := sha256.Sum256(imgPayload)
	expectedHex := hex.EncodeToString(expectedSum[:])

	ncSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "PROPFIND":
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:">
  <d:response><d:href>/dav/folder/</d:href><d:propstat><d:prop></d:prop></d:propstat></d:response>
  <d:response><d:href>/dav/folder/logo.svg</d:href><d:propstat><d:prop><d:getcontenttype>image/svg+xml</d:getcontenttype><d:getcontentlength>84</d:getcontentlength></d:prop></d:propstat></d:response>
  <d:response><d:href>/dav/folder/notes.txt</d:href><d:propstat><d:prop><d:getcontenttype>text/plain</d:getcontenttype><d:getcontentlength>12</d:getcontentlength></d:prop></d:propstat></d:response>
</d:multistatus>`))
		case http.MethodGet:
			if strings.HasSuffix(r.URL.Path, "/logo.svg") {
				w.Header().Set("Content-Type", "image/svg+xml")
				_, _ = w.Write(imgPayload)
				return
			}
			http.NotFound(w, r)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer ncSrv.Close()

	// Create Nextcloud integration WITHOUT any DataBoundSource (tests no longer skip workspace!)
	ncInt := &db.IntegrationRecord{
		WorkspaceID: wsModel.ID,
		Kind:        "nextcloud",
		Name:        "Cartella Vetrine",
		BaseURL:     ncSrv.URL + "/dav/folder/",
		Enabled:     true,
		Config:      map[string]any{"username": "signage", "password": "secret"},
	}
	if err := repo.SaveIntegration(ctx, ncInt); err != nil {
		t.Fatalf("SaveIntegration: %v", err)
	}

	sched := NewScheduler(repo, nil, slog.Default())
	sched.SetStorage(cas)

	if synced := sched.SyncIntegrationsAll(ctx); synced != 1 {
		t.Fatalf("expected 1 synced nextcloud integration on first run, got %d", synced)
	}

	assets, err := repo.ListMediaAssets(ctx, wsModel.ID)
	if err != nil || len(assets) != 1 {
		t.Fatalf("expected 1 imported media asset, got %d err=%v", len(assets), err)
	}
	if assets[0].Filename != "logo.svg" || assets[0].MimeType != "image/svg+xml" || assets[0].SHA256Hash != expectedHex {
		t.Fatalf("unexpected imported asset metadata: %+v", assets[0])
	}

	// Second tick should deduplicate by SHA-256 and import 0 duplicates
	if synced := sched.SyncIntegrationsAll(ctx); synced != 0 {
		t.Fatalf("expected 0 newly imported integrations on deduplicated second run, got %d", synced)
	}
}
