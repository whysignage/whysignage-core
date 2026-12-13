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
	if got := hex.EncodeToString(hash[:]); got != "17c607181889844f30d5c306989db0e3c9a7832119bd72b1aaa378149ecca43a" {
		t.Fatalf("default publisher fingerprint differs: %s", got)
	}
	if _, trusted, err := registryPublisher("https://registry.example.test/catalog.json"); err != nil || trusted {
		t.Fatal("custom registry inherited the official publisher")
	}
}
