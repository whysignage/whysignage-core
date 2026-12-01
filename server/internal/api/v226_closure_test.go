package api_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/ws"
)

func TestV226SecuritySSRFCASIsolationAndPTYRoutes(t *testing.T) {
	// 1. SSRF validation strictly blocks loopback and link-local metadata when private opt-in is unset.
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "")
	if err := netguard.ValidateURL("http://127.0.0.1:8080/admin", false); err == nil {
		t.Fatal("expected loopback URL to be rejected by netguard")
	}
	if err := netguard.ValidateURL("http://169.254.169.254/latest/meta-data/", false); err == nil {
		t.Fatal("expected cloud metadata URL to be rejected by netguard")
	}
	if err := netguard.ValidateURL("file:///etc/passwd", false); err == nil {
		t.Fatal("expected non-http scheme to be rejected by netguard")
	}

	// 2. Server isolation: cross-workspace CAS blob denied + WASM runtime sanity
	h, repo, ws1 := newTestServer(t)
	admin1 := setupAdminToken(t, h)

	// Pair approved device in ws1
	_ = doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", admin1, map[string]int{"open_minutes": 15})
	pub, priv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	devPubB64 := wscrypto.EncodeBase64(pub)
	pr := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID: ws1.ServerID, DevicePubEd25519: devPubB64, DevicePubX25519: wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment: wscrypto.ComputeCodeCommitment("1111-2222", devPubB64),
		Hostname: "kiosk-sec", OSType: "linux", Resolution: "1920x1080", AppVersion: "2.26.0",
	})
	var pairRes protocol.PairResponse
	_ = json.Unmarshal(pr.Body.Bytes(), &pairRes)
	_ = doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairRes.DeviceID+"/approve", admin1, protocol.ApproveDeviceRequest{
		Name: "Sec Display", ConfirmationCode: "1111-2222",
	})

	// Seed foreign workspace media asset (not referenced by ws1) -> device in ws1 must get 403/404 on /blobs/{sha}
	foreignSHA := wscrypto.SHA256Bytes([]byte("secret-tenant-b-media-bytes"))
	foreignWS, err := repo.CreateWorkspace(context.Background(), "Foreign Workspace", "en")
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	_ = repo.CreateMediaAsset(context.Background(), &db.MediaAsset{
		ID: "m-foreign", WorkspaceID: foreignWS.ID, Filename: "confidential.png", MimeType: "image/png", SHA256Hash: foreignSHA, SizeBytes: 27,
	})
	blobRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/device/blobs/"+foreignSHA, pairRes.DeviceID, ed25519.PrivateKey(priv), nil)
	if blobRec.Code == http.StatusOK {
		t.Fatalf("expected cross-workspace blob access denied, got 200 OK")
	}

	// WASM runtime sanity
	rt := plugin.NewRuntime()
	if rt == nil {
		t.Fatal("expected non-nil plugin.Runtime")
	}
	_ = ws.PTYOutputChunk{}

	// 3. PTY HTTP routes: role-admin forbidden; super_admin reaches tunnel (409 offline when WS not attached)
	_ = doJSON(t, h, http.MethodPost, "/api/v1/users", admin1, map[string]any{
		"email": "admin.pty@whysignage.com", "name": "Admin", "password": "password1234", "role_id": "role-admin",
	})
	wsAdminTok := loginUserToken(t, h, "admin.pty@whysignage.com", "password1234")
	if den := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairRes.DeviceID+"/shell/pty/open", wsAdminTok, map[string]int{"rows": 24, "cols": 80}); den.Code != http.StatusForbidden {
		t.Fatalf("expected role-admin 403 on pty/open, got %d", den.Code)
	}
	if off := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pairRes.DeviceID+"/shell/pty/open", admin1, map[string]int{"rows": 24, "cols": 80}); off.Code != http.StatusConflict {
		t.Fatalf("expected super_admin 409 offline tunnel on pty/open, got %d", off.Code)
	}
}
