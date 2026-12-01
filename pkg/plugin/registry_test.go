package plugin

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
)

func TestSignedRegistryVerifyAndTamperRejection(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)

	doc := RegistryDocument{
		Version:        1,
		GeneratedAtUTC: "2026-11-26T15:00:00Z",
		Plugins: []RegistryEntry{
			{
				ID:               "com.whysignage.wayfinder",
				Name:             "Wayfinder",
				Version:          "1.2.0",
				VerifiedOfficial: true,
				DownloadURL:      "https://plugins.whysignage.com/wayfinder-1.2.0.zip",
				ZipSHA256:        "0123456789abcdef",
			},
		},
	}

	env, err := SignRegistry(doc, priv)
	if err != nil {
		t.Fatalf("SignRegistry: %v", err)
	}
	verified, err := VerifySignedRegistry(env, pub)
	if err != nil {
		t.Fatalf("VerifySignedRegistry: %v", err)
	}
	if len(verified.Plugins) != 1 || verified.Plugins[0].ID != "com.whysignage.wayfinder" {
		t.Fatalf("unexpected verified registry content: %+v", verified)
	}

	if _, err := VerifySignedRegistry(env, otherPub); err == nil {
		t.Fatal("expected error for wrong publisher public key")
	}

	tampered := env
	tampered.SignatureB64 = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=="
	if _, err := VerifySignedRegistry(tampered, pub); err == nil {
		t.Fatal("expected error for tampered signature")
	}
}
