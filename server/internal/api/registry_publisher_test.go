package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestOfficialDefaultRegistryPublisherPin(t *testing.T) {
	for _, name := range []string{"WHYSIGNAGE_OFFICIAL_REGISTRY_PUBKEY_B64", "WHYSIGNAGE_OFFICIAL_PLUGIN_PUBKEY_B64", "WHYSIGNAGE_OFFICIAL_REGISTRY_MLDSA65_PUBKEY_B64U", "WHYSIGNAGE_OFFICIAL_PLUGIN_MLDSA65_PUBKEY_B64U", "WHYSIGNAGE_OFFICIAL_REGISTRY_KEY_ID"} {
		t.Setenv(name, "")
	}
	pin, trusted, err := registryPublisher(defaultPluginRegistryURL)
	if err != nil || !trusted {
		t.Fatalf("default official pin unavailable: %v", err)
	}
	material, _ := json.Marshal([]string{pin.KeyID, pin.Ed25519PubB64u, pin.MLDSA65PubB64u})
	hash := sha256.Sum256(material)
	if got := hex.EncodeToString(hash[:]); got != "a593a26c3621087edbd555e214687a44a46c0fec04eeda19363dc1463d22cdb0" {
		t.Fatalf("default publisher fingerprint differs: %s", got)
	}
	if _, trusted, err := registryPublisher("https://registry.example.test/catalog.json"); err != nil || trusted {
		t.Fatal("custom registry inherited the official publisher")
	}
}
