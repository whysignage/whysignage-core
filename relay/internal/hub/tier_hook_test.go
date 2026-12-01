// SPDX-License-Identifier: AGPL-3.0-or-later

package hub

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/tunnel"
)

type mockRelayProValidator struct{}

func (mockRelayProValidator) ResolveTier(claimsB64, sigB64 string, baseCapMbps int) (string, int) {
	if baseCapMbps <= 0 {
		return "self_hosted", 0
	}
	if claimsB64 == "pro-claims" && sigB64 == "pro-sig" {
		return "relay_pro", 0
	}
	return "community", baseCapMbps
}

func waitForConnectorTier(t *testing.T, conn *tunnel.Connector) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if tier := conn.Tier(); tier != "" {
			return tier
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("timed out waiting for relay connector to register")
	return ""
}

func TestRelayTierHookDefaultAndCustomValidator(t *testing.T) {
	relayHub := NewHub(5, 120, nil)
	relayHub.SetRegion("eu-south-1")
	relayHub.SetTierValidator(mockRelayProValidator{})

	relaySrv := httptest.NewServer(relayHub.Handler())
	defer relaySrv.Close()

	dummyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	commPub, commPriv, _ := wscrypto.GenerateEd25519KeyPair()
	commXPriv, commXPub, _ := wscrypto.GenerateX25519KeyPair()
	commConn, err := tunnel.NewConnector(relaySrv.URL, tunnel.Identity{
		ServerID:       "srv-comm-0001-0001",
		PubEd25519B64:  wscrypto.EncodeBase64(commPub),
		PrivEd25519B64: wscrypto.EncodeBase64(commPriv),
		PubX25519B64:   wscrypto.EncodeBase64(commXPub.Bytes()),
		PrivX25519B64:  wscrypto.EncodeBase64(commXPriv.Bytes()),
	}, dummyHandler, nil)
	if err != nil {
		t.Fatal(err)
	}
	go commConn.Run(ctx)
	if got := waitForConnectorTier(t, commConn); got != "community" {
		t.Fatalf("expected community tier, got %q", got)
	}

	proPub, proPriv, _ := wscrypto.GenerateEd25519KeyPair()
	proXPriv, proXPub, _ := wscrypto.GenerateX25519KeyPair()
	proConn, err := tunnel.NewConnector(relaySrv.URL, tunnel.Identity{
		ServerID:         "srv-pro1-0002-0002",
		PubEd25519B64:    wscrypto.EncodeBase64(proPub),
		PrivEd25519B64:   wscrypto.EncodeBase64(proPriv),
		PubX25519B64:     wscrypto.EncodeBase64(proXPub.Bytes()),
		PrivX25519B64:    wscrypto.EncodeBase64(proXPriv.Bytes()),
		LicenseClaimsB64: "pro-claims",
		LicenseSigB64:    "pro-sig",
	}, dummyHandler, nil)
	if err != nil {
		t.Fatal(err)
	}
	go proConn.Run(ctx)
	if got := waitForConnectorTier(t, proConn); got != "relay_pro" {
		t.Fatalf("expected relay_pro tier from custom hook, got %q", got)
	}

	statsResp, err := http.Get(relaySrv.URL + "/api/v1/relay/stats")
	if err != nil {
		t.Fatal(err)
	}
	defer statsResp.Body.Close()
	var stats struct {
		Region           string         `json:"region"`
		ConnectedServers int            `json:"connected_servers"`
		Tiers            map[string]int `json:"tiers"`
	}
	_ = json.NewDecoder(statsResp.Body).Decode(&stats)
	if stats.Region != "eu-south-1" || stats.ConnectedServers != 2 || stats.Tiers["relay_pro"] != 1 || stats.Tiers["community"] != 1 {
		t.Fatalf("unexpected relay stats: %+v", stats)
	}

	metricsResp, err := http.Get(relaySrv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer metricsResp.Body.Close()
	rawMetrics, _ := io.ReadAll(metricsResp.Body)
	if !strings.Contains(string(rawMetrics), `whysignage_relay_connected_servers{region="eu-south-1",tier="relay_pro"} 1`) {
		t.Fatalf("unexpected metrics output:\n%s", string(rawMetrics))
	}
}
