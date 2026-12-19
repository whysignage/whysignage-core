package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestMatchdayAuthorizedOperatorAndAssignedDisplay(t *testing.T) {
	h, repo, ws := newTestServer(t)
	token := setupAdminToken(t, h)
	const root = "/api/v1/plugins/matchday/games"
	if r := doJSON(t, h, http.MethodPost, root, token, nil); r.Code != 404 {
		t.Fatalf("uninstalled %d", r.Code)
	}
	p := &db.InstalledPlugin{ID: "com.whysignage.matchday", WorkspaceID: ws.ID, Name: "Matchday", Version: "0.1.0", Enabled: true}
	if err := repo.UpsertInstalledPlugin(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if r := doJSON(t, h, http.MethodPost, root, token, nil); r.Code != 404 {
		t.Fatalf("unsigned %d", r.Code)
	}
	p.VerifiedOfficial = true
	if err := repo.UpsertInstalledPlugin(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if r := doJSON(t, h, http.MethodPost, root, "", nil); r.Code != 401 {
		t.Fatalf("anonymous %d", r.Code)
	}
	r := doJSON(t, h, http.MethodPost, root, token, nil)
	if r.Code != 201 {
		t.Fatalf("create %d %s", r.Code, r.Body)
	}
	var created struct{ ID string }
	if err := json.Unmarshal(r.Body.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatal(err, r.Body.String())
	}
	cmd := map[string]any{"revision": 0, "command": map[string]any{"type": "score", "side": "home", "value": 3}}
	if r := doJSON(t, h, http.MethodPost, root+"/"+created.ID+"/commands", token, cmd); r.Code != 200 {
		t.Fatalf("score %d %s", r.Code, r.Body)
	}
	if r := doJSON(t, h, http.MethodPost, root+"/"+created.ID+"/commands", token, cmd); r.Code != 409 {
		t.Fatalf("stale %d %s", r.Code, r.Body)
	}
	if r := doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", token, map[string]int{"open_minutes": 15}); r.Code != 200 {
		t.Fatalf("pairing window %d: %s", r.Code, r.Body)
	}
	pub, priv, _ := wscrypto.GenerateEd25519KeyPair()
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	pub64 := wscrypto.EncodeBase64(pub)
	const code = "MATC-HD01"
	r = doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{ServerID: ws.ServerID, DevicePubEd25519: pub64, DevicePubX25519: wscrypto.EncodeBase64(xPub.Bytes()), CodeCommitment: wscrypto.ComputeCodeCommitment(code, pub64), Hostname: "scoreboard-display", OSType: "linux"})
	var paired protocol.PairResponse
	if err := json.Unmarshal(r.Body.Bytes(), &paired); err != nil || paired.DeviceID == "" {
		t.Fatal(err, r.Body.String())
	}
	if r := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+paired.DeviceID+"/approve", token, protocol.ApproveDeviceRequest{ConfirmationCode: code, Name: "Scoreboard"}); r.Code != 200 {
		t.Fatalf("approve %d %s", r.Code, r.Body)
	}
	read := "/api/v1/device/plugins/matchday/games/" + created.ID
	binding := root + "/" + created.ID + "/devices/" + paired.DeviceID
	if r := doDeviceSigned(t, h, http.MethodGet, read, paired.DeviceID, priv, nil); r.Code != 404 {
		t.Fatalf("unassigned %d", r.Code)
	}
	if r := doJSON(t, h, http.MethodPut, binding, token, nil); r.Code != 204 {
		t.Fatalf("assign %d %s", r.Code, r.Body)
	}
	if r := doDeviceSigned(t, h, http.MethodGet, read, paired.DeviceID, priv, nil); r.Code != 200 || !strings.Contains(r.Body.String(), `"score":3`) || !strings.Contains(r.Body.String(), `"TRIPLA +3"`) || strings.Contains(r.Body.String(), `"undo":`) {
		t.Fatalf("display %d %s", r.Code, r.Body)
	}
	alertCmd := map[string]any{"revision": 1, "command": map[string]any{"type": "alert", "code": "irs"}}
	if r := doJSON(t, h, http.MethodPost, root+"/"+created.ID+"/commands", token, alertCmd); r.Code != 200 {
		t.Fatalf("alert %d %s", r.Code, r.Body)
	}
	if r := doDeviceSigned(t, h, http.MethodGet, read, paired.DeviceID, priv, nil); r.Code != 200 || !strings.Contains(r.Body.String(), `"INSTANT REPLAY"`) {
		t.Fatalf("display alert %d %s", r.Code, r.Body)
	}
	if r := doJSON(t, h, http.MethodDelete, binding, token, nil); r.Code != 204 {
		t.Fatalf("unassign %d %s", r.Code, r.Body)
	}
	if r := doDeviceSigned(t, h, http.MethodGet, read, paired.DeviceID, priv, nil); r.Code != 404 {
		t.Fatalf("revoked %d", r.Code)
	}
}
