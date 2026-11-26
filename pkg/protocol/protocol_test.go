package protocol

import (
	"testing"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
)

func TestManifestSignAndVerify(t *testing.T) {
	pub, priv, err := wscrypto.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}
	otherPub, _, err := wscrypto.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}

	m := Manifest{
		Version:     1,
		ManifestID:  "man-1",
		WorkspaceID: "ws-1",
		DeviceID:    "dev-1",
		Template: TemplateSpec{
			ID: "tpl-1", Name: "Lobby", Width: 1920, Height: 1080,
			Zones: []ZoneSpec{{
				ID: "z1", Name: "Main", X: 0, Y: 0, W: 1, H: 1, ZIndex: 1,
				AudioEnabled: true, Volume: 80, PlaylistID: "pl-1",
			}},
		},
	}

	env, err := SignManifest(m, priv)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := VerifyManifest(env, pub)
	if err != nil {
		t.Fatalf("unexpected verify error: %v", err)
	}
	if verified.ManifestID != "man-1" || verified.Template.Zones[0].Volume != 80 {
		t.Fatalf("unexpected verified manifest: %+v", verified)
	}

	// Wrong pinned server key must reject
	if _, err := VerifyManifest(env, otherPub); err == nil {
		t.Fatal("expected verification failure with wrong server public key")
	}

	// Tampered signature must reject
	tampered := env
	tampered.SignatureB64 = "AAAA" + tampered.SignatureB64[4:]
	if _, err := VerifyManifest(tampered, pub); err == nil {
		t.Fatal("expected verification failure for tampered signature")
	}
}
