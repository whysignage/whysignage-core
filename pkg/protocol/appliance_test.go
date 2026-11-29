package protocol

import (
	"crypto/ed25519"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
)

func TestApplianceInitSignAndVerify(t *testing.T) {
	pub, priv, err := wscrypto.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}
	payload := ApplianceInitPayload{
		Version:         1,
		ServerID:        "srv-test-1234",
		ServerURL:       "https://signage.local",
		EnrollmentToken: "enr-abc123",
		WifiSSID:        "RetailGuest",
		WifiPSK:         "secret123",
		Timezone:        "Europe/Rome",
		NTPServer:       "pool.ntp.org:123",
		ReadOnlyRootFS:  true,
		IssuedAtUTC:     "2026-11-29T10:00:00Z",
	}
	env, err := SignApplianceInit(payload, priv)
	if err != nil {
		t.Fatalf("SignApplianceInit: %v", err)
	}
	decoded, err := VerifyApplianceInit(env, pub)
	if err != nil {
		t.Fatalf("VerifyApplianceInit: %v", err)
	}
	if decoded.EnrollmentToken != "enr-abc123" || !decoded.ReadOnlyRootFS || decoded.WifiSSID != "RetailGuest" {
		t.Fatalf("unexpected decoded payload: %+v", decoded)
	}

	_, otherPriv, _ := wscrypto.GenerateEd25519KeyPair()
	if _, err := VerifyApplianceInit(env, otherPriv.Public().(ed25519.PublicKey)); err == nil {
		t.Fatal("expected verification failure under wrong expected public key")
	}
}
