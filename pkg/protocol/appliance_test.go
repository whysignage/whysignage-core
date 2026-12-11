package protocol

import (
	"crypto/ed25519"
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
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

func TestApplianceInitHybridSignAndVerify(t *testing.T) {
	kp, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	env, err := SignApplianceInitHybrid(ApplianceInitPayload{
		ServerID:        "srv-pqc-init",
		ServerURL:       "https://signage.example.com",
		EnrollmentToken: "enr-pqc-1",
		ReadOnlyRootFS:  true,
	}, kp, "srv_init_k1", 1)
	if err != nil {
		t.Fatalf("SignApplianceInitHybrid: %v", err)
	}
	decoded, err := VerifyApplianceInit(env, kp.EdPub)
	if err != nil {
		t.Fatalf("VerifyApplianceInit hybrid: %v", err)
	}
	if decoded.ServerKeyID != "srv_init_k1" || decoded.ServerPubMLDSA65B64u != pqc.EncodeBase64URL(kp.MLDSAPub.Bytes()) {
		t.Fatalf("unexpected hybrid appliance init payload: %+v", decoded)
	}

	// Stripping EnvelopeV2 while keeping server_pub_mldsa65_b64u MUST fail.
	stripped := env
	stripped.EnvelopeV2 = nil
	if _, err := VerifyApplianceInit(stripped, kp.EdPub); err == nil {
		t.Fatal("expected rejection when server_pub_mldsa65_b64u lacks verified envelope_v2")
	}

	// Corrupting 1 bit of ML-DSA-65 signature MUST fail.
	badML := env
	v2Copy := *env.EnvelopeV2
	rawSig, _ := pqc.DecodeStrictBase64URL(v2Copy.Signatures.MLDSA65B64u)
	rawSig[0] ^= 0x01
	v2Copy.Signatures.MLDSA65B64u = pqc.EncodeBase64URL(rawSig)
	badML.EnvelopeV2 = &v2Copy
	if _, err := VerifyApplianceInit(badML, kp.EdPub); err == nil {
		t.Fatal("expected rejection when appliance init ML-DSA-65 signature is corrupted")
	}
}
