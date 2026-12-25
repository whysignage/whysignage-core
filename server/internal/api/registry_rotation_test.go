package api

import (
	"encoding/json"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"os"
	"testing"
	"time"
)

// RELEASE_FIXTURES points to downloaded registry.signed.json files named
// registry2322.json, registry2321.json, registry2320.json, registry2310.json
// and registry2300.json. Only v2.32.1 and v2.32.2 were trusted before rotation.
func TestReleasedRegistries(t *testing.T) {
	for _, name := range []string{"WHYSIGNAGE_OFFICIAL_REGISTRY_PUBKEY_B64", "WHYSIGNAGE_OFFICIAL_PLUGIN_PUBKEY_B64", "WHYSIGNAGE_OFFICIAL_REGISTRY_MLDSA65_PUBKEY_B64U", "WHYSIGNAGE_OFFICIAL_PLUGIN_MLDSA65_PUBKEY_B64U", "WHYSIGNAGE_OFFICIAL_REGISTRY_KEY_ID"} {
		t.Setenv(name, "")
	}

	kp, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	prev := officialRegistryPublisherJSON
	defer func() { officialRegistryPublisherJSON = prev }()
	next := kp.Bundle("test-rotation-only")
	officialRegistryPublisherJSON, err = json.Marshal(next)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := plugin.SignRegistryHybrid(plugin.RegistryDocument{Version: 1, GeneratedAtUTC: time.Now().UTC().Format(time.RFC3339)}, kp, next.KeyID, 1)
	if err != nil {
		t.Fatal(err)
	}
	newpin, ok, err := registryPublisherFor(defaultPluginRegistryURL, &signed)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if _, err = verifyPinnedRegistry(signed, newpin); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("RELEASE_FIXTURES") == "" {
		return
	}
	for _, tag := range []string{"2322", "2321", "2320", "2310", "2300"} {
		var env plugin.SignedRegistryEnvelope
		data, err := os.ReadFile(os.Getenv("RELEASE_FIXTURES") + "/registry" + tag + ".json")
		if err != nil || json.Unmarshal(data, &env) != nil {
			t.Fatal(tag)
		}
		pin, ok, err := registryPublisherFor(defaultPluginRegistryURL, &env)
		if err != nil || !ok {
			t.Fatal(err)
		}
		_, err = verifyPinnedRegistry(env, pin)
		t.Log(tag, err == nil)
		if _, trusted, _ := registryPublisherFor("https://fixture.invalid/catalog", &env); trusted {
			t.Fatal("custom registry inherited archive pin")
		}
		if tag == "2322" {
			altered := *env.EnvelopeV2
			altered.PayloadB64u = "YWJj"
			env.EnvelopeV2 = &altered
			if archivedRegistry(&env) {
				t.Fatal("unexpected historical payload")
			}
		}

		if (tag == "2321" || tag == "2322") != (err == nil) {
			t.Error(tag, err)
		}
	}
}
