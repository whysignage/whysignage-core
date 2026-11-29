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
	"github.com/whysignage/whysignage-core/pkg/enterprise"
	"github.com/whysignage/whysignage-core/pkg/tunnel"
)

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

func TestRelayProTierEntitlementAndPrometheusMetrics(t *testing.T) {
	vendorPub, vendorPriv, err := wscrypto.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}

	relayHub := NewHub(5, 120, nil)
	relayHub.SetRegion("eu-south-1")
	relayHub.SetLicensePublicKey(vendorPub)
	relayHub.SetProBandwidthCapMbps(0)

	relaySrv := httptest.NewServer(relayHub.Handler())
	defer relaySrv.Close()

	dummyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1. Community server (no license) -> tier="community"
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
		t.Fatalf("expected community tier without license, got %q", got)
	}

	// 2. Relay Pro server (valid Ed25519 signed enterprise license) -> tier="relay_pro"
	signedLic, err := enterprise.SignLicense(enterprise.LicenseClaims{
		LicenseID:    "lic-pro-1",
		OrgName:      "Acme Signage",
		Tier:         "pro",
		Features:     []string{"relay_pro", "multi_tenant"},
		ExpiresAtUTC: time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339),
	}, vendorPriv)
	if err != nil {
		t.Fatal(err)
	}
	proPub, proPriv, _ := wscrypto.GenerateEd25519KeyPair()
	proXPriv, proXPub, _ := wscrypto.GenerateX25519KeyPair()
	proConn, err := tunnel.NewConnector(relaySrv.URL, tunnel.Identity{
		ServerID:         "srv-pro1-0002-0002",
		PubEd25519B64:    wscrypto.EncodeBase64(proPub),
		PrivEd25519B64:   wscrypto.EncodeBase64(proPriv),
		PubX25519B64:     wscrypto.EncodeBase64(proXPub.Bytes()),
		PrivX25519B64:    wscrypto.EncodeBase64(proXPriv.Bytes()),
		LicenseClaimsB64: signedLic.ClaimsB64,
		LicenseSigB64:    signedLic.SignatureB64,
	}, dummyHandler, nil)
	if err != nil {
		t.Fatal(err)
	}
	go proConn.Run(ctx)
	if got := waitForConnectorTier(t, proConn); got != "relay_pro" {
		t.Fatalf("expected relay_pro tier with valid license, got %q", got)
	}

	// 3. Expired or tampered license degrades safely to "community"
	expiredLic, _ := enterprise.SignLicense(enterprise.LicenseClaims{
		LicenseID:    "lic-exp",
		OrgName:      "Expired Org",
		Tier:         "enterprise",
		Features:     []string{"relay_pro"},
		ExpiresAtUTC: time.Now().UTC().Add(-1 * time.Hour).Format(time.RFC3339),
	}, vendorPriv)
	expPub, expPriv, _ := wscrypto.GenerateEd25519KeyPair()
	expXPriv, expXPub, _ := wscrypto.GenerateX25519KeyPair()
	expConn, err := tunnel.NewConnector(relaySrv.URL, tunnel.Identity{
		ServerID:         "srv-exp3-0003-0003",
		PubEd25519B64:    wscrypto.EncodeBase64(expPub),
		PrivEd25519B64:   wscrypto.EncodeBase64(expPriv),
		PubX25519B64:     wscrypto.EncodeBase64(expXPub.Bytes()),
		PrivX25519B64:    wscrypto.EncodeBase64(expXPriv.Bytes()),
		LicenseClaimsB64: expiredLic.ClaimsB64,
		LicenseSigB64:    expiredLic.SignatureB64,
	}, dummyHandler, nil)
	if err != nil {
		t.Fatal(err)
	}
	go expConn.Run(ctx)
	if got := waitForConnectorTier(t, expConn); got != "community" {
		t.Fatalf("expected expired license to degrade to community, got %q", got)
	}

	// 4. Verify /api/v1/relay/stats & /metrics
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
	if stats.Region != "eu-south-1" || stats.ConnectedServers != 3 || stats.Tiers["relay_pro"] != 1 || stats.Tiers["community"] != 2 {
		t.Fatalf("unexpected relay stats: %+v", stats)
	}

	metricsResp, err := http.Get(relaySrv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer metricsResp.Body.Close()
	rawMetrics, _ := io.ReadAll(metricsResp.Body)
	metricsText := string(rawMetrics)
	if !strings.Contains(metricsText, `whysignage_relay_connected_servers{region="eu-south-1",tier="relay_pro"} 1`) ||
		!strings.Contains(metricsText, `whysignage_relay_connected_servers{region="eu-south-1",tier="community"} 2`) {
		t.Fatalf("unexpected Prometheus metrics output:\n%s", metricsText)
	}
}
