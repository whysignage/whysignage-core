package crypto

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestServerIDAndVerificationCode(t *testing.T) {
	sid, err := GenerateServerID()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sid, "srv-") || len(sid) != 18 {
		t.Fatalf("unexpected server id format: %q", sid)
	}

	code, err := GenerateVerificationCode()
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 9 || code[4] != '-' {
		t.Fatalf("unexpected verification code format: %q", code)
	}
}

func TestCodeCommitmentAndSASGoldenVectors(t *testing.T) {
	const (
		code      = "k7x9-m2p4"
		devicePub = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
		serverPub = "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB="
	)
	commitment := ComputeCodeCommitment(code, devicePub)
	if !VerifyCodeCommitment("K7X9 M2P4", devicePub, commitment) {
		t.Fatal("normalized code commitment failed")
	}
	if VerifyCodeCommitment("ZZZZ-ZZZZ", devicePub, commitment) {
		t.Fatal("wrong code commitment unexpectedly verified")
	}

	// Deterministic golden vector verified identically in Dart client tests.
	const wantCommitment = "1dab9c24e9f8b9d0ef0b7c1383c10e1b0d834e69425da7a88bafb5b28a4abe22"
	if commitment != wantCommitment {
		t.Fatalf("commitment vector mismatch: got %s, want %s", commitment, wantCommitment)
	}

	sas := ComputeSAS(serverPub, devicePub)
	const wantSAS = "XDJC-4N0K"
	if sas != wantSAS {
		t.Fatalf("SAS vector mismatch: got %s, want %s", sas, wantSAS)
	}
}

func TestE2EEnvelopeRoundTrip(t *testing.T) {
	privA, pubA, err := GenerateX25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}
	privB, pubB, err := GenerateX25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}

	keyA, err := DeriveSessionKey(privA, pubB, []byte("salt-1"), "whysignage-tunnel-v1")
	if err != nil {
		t.Fatal(err)
	}
	keyB, err := DeriveSessionKey(privB, pubA, []byte("salt-1"), "whysignage-tunnel-v1")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(keyA, keyB) {
		t.Fatal("derived session keys do not match")
	}

	plain := []byte(`{"hello":"whysignage"}`)
	aad := []byte("srv-1234")
	ct, err := EncryptEnvelope(keyA, plain, aad)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecryptEnvelope(keyB, ct, aad)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("decrypted mismatch: got %q, want %q", got, plain)
	}
	if _, err := DecryptEnvelope(keyB, ct, []byte("wrong-aad")); err == nil {
		t.Fatal("expected AAD mismatch failure")
	}
}

func TestDeviceRequestSigningAndArgon2(t *testing.T) {
	pub, priv, err := GenerateEd25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Now().Unix()
	body := []byte(`{"status":"ok"}`)
	sig := SignDeviceRequest(priv, "POST", "/api/v1/device/tamper-alert", ts, body)
	if err := VerifyDeviceRequest(pub, "POST", "/api/v1/device/tamper-alert", ts, body, sig, 5*time.Minute); err != nil {
		t.Fatalf("unexpected verify error: %v", err)
	}
	if err := VerifyDeviceRequest(pub, "POST", "/api/v1/device/tamper-alert", ts, []byte(`{"status":"tampered"}`), sig, 5*time.Minute); err == nil {
		t.Fatal("expected body mismatch to fail verification")
	}

	pwHash, err := HashPassword("correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword("correct-horse-battery", pwHash) {
		t.Fatal("expected password verification to pass")
	}
	if VerifyPassword("wrong-password", pwHash) {
		t.Fatal("expected wrong password to fail")
	}
}
