package api

import (
	"crypto/ed25519"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/plugin"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

//go:embed trust/registry-publisher.json
var officialRegistryPublisherJSON []byte

//go:embed trust/registry-publisher-2026-12.json
var archivedRegistryPublisherJSON []byte

// Keep the two previously trusted SDK releases readable until their original
// expiry. The selector only chooses a local pin. verifyPinnedRegistry still
// verifies the complete hybrid envelope before any entry is trusted.
func archivedRegistry(env *plugin.SignedRegistryEnvelope) bool {
	if env == nil || env.EnvelopeV2 == nil || env.EnvelopeV2.KeyID != "whysignage-sdk-prod-2026-12" || len(env.EnvelopeV2.PayloadB64u) > 8<<20 {
		return false
	}
	payload, err := pqc.DecodeStrictBase64URL(env.EnvelopeV2.PayloadB64u)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(payload)
	switch hex.EncodeToString(sum[:]) {
	case "a9dfb69201842f88b218eb4597f5956bac8897f3349d8068fc96a2221297e5d5", // v2.32.1
		"aa6c4b5a4b9f17723fd2d21ee977f856a1320286105c42872340a0f066301065": // v2.32.2
		return true
	}
	return false
}

// registryPublisher never pins keys advertised by a downloaded catalog. For the
// default registry, bootstrap with the public trust anchor shipped in Core.
func registryPublisher(regURL string) (pqc.PublicBundle, bool, error) {
	return registryPublisherFor(regURL, nil)
}

func registryPublisherFor(regURL string, env *plugin.SignedRegistryEnvelope) (pqc.PublicBundle, bool, error) {
	firstSet := func(names ...string) string {
		for _, name := range names {
			if v := strings.TrimSpace(os.Getenv(name)); v != "" {
				return v
			}
		}
		return ""
	}
	ed := firstSet("WHYSIGNAGE_OFFICIAL_REGISTRY_PUBKEY_B64", "WHYSIGNAGE_OFFICIAL_PLUGIN_PUBKEY_B64")
	ml := firstSet("WHYSIGNAGE_OFFICIAL_REGISTRY_MLDSA65_PUBKEY_B64U", "WHYSIGNAGE_OFFICIAL_PLUGIN_MLDSA65_PUBKEY_B64U")
	id := firstSet("WHYSIGNAGE_OFFICIAL_REGISTRY_KEY_ID")
	if ed == "" && ml == "" && id == "" {
		if regURL != defaultPluginRegistryURL {
			return pqc.PublicBundle{}, false, nil
		}
		var bundled pqc.PublicBundle
		pin := officialRegistryPublisherJSON
		if archivedRegistry(env) {
			pin = archivedRegistryPublisherJSON
		}
		if err := json.Unmarshal(pin, &bundled); err != nil {
			return bundled, false, err
		}
		if bundled.KeyID == "" || bundled.Ed25519PubB64u == "" || bundled.MLDSA65PubB64u == "" {
			return bundled, false, errors.New("bundled publisher public keys missing")
		}
		return bundled, true, nil
	}
	if ed == "" {
		return pqc.PublicBundle{}, false, errors.New("registry Ed25519 publisher pin required")
	}
	raw, err := wscrypto.DecodeBase64(ed)
	if err != nil {
		raw, err = base64.RawURLEncoding.Strict().DecodeString(ed)
	}
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return pqc.PublicBundle{}, false, errors.New("invalid registry Ed25519 publisher pin")
	}
	if ml != "" {
		v, e := base64.RawURLEncoding.Strict().DecodeString(ml)
		if e != nil || len(v) != pqc.MLDSA65PubSize {
			return pqc.PublicBundle{}, false, errors.New("invalid registry ML-DSA-65 publisher pin")
		}
	}
	return pqc.PublicBundle{KeyID: id, Ed25519PubB64u: pqc.EncodeBase64URL(raw), MLDSA65PubB64u: ml}, true, nil
}

func verifyPinnedRegistry(env plugin.SignedRegistryEnvelope, bundle pqc.PublicBundle) (*plugin.RegistryDocument, error) {
	if bundle.MLDSA65PubB64u != "" {
		if env.EnvelopeV2 == nil {
			return nil, errors.New("expected hybrid-signed plugin registry")
		}
		return plugin.VerifySignedRegistryHybrid(env, bundle, pqc.VerifyOptions{MinCryptoProfile: pqc.ProfileHybridV2, SkipReplayCheck: true})
	}
	if db.RequirePQCHybridEnabled() {
		return nil, errors.New("expected hybrid registry publisher pins")
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(bundle.Ed25519PubB64u)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("invalid pinned registry publisher")
	}
	return plugin.VerifySignedRegistry(env, ed25519.PublicKey(raw))
}
