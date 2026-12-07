package pairing_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/pairing"
)

func FuzzPairingHandshake(f *testing.F) {
	dir := f.TempDir()
	database, err := db.Open(context.Background(), "sqlite://"+filepath.Join(dir, "fuzz.db"))
	if err != nil {
		f.Fatalf("db open: %v", err)
	}
	f.Cleanup(func() { _ = database.Close() })
	repo := db.NewRepository(database)
	ws, err := repo.EnsureDefaultWorkspace(context.Background())
	if err != nil {
		f.Fatalf("workspace: %v", err)
	}
	svc := pairing.NewService(repo)

	f.Add([]byte(`{"server_id":"` + ws.ServerID + `","device_pub_ed25519":"AAAA","code_commitment":"deadbeef","hostname":"tv-1"}`))
	f.Add([]byte(`{`))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		var req protocol.PairRequest
		if len(data) > 64*1024 {
			return
		}
		if err := json.Unmarshal(data, &req); err != nil {
			return
		}
		_, _, _ = svc.HandlePairRequest(context.Background(), "198.51.100.10", req)
	})
}
