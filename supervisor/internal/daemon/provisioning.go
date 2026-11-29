package daemon

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func loadPinnedProvisioningPubKey() (ed25519.PublicKey, error) {
	rawB64 := strings.TrimSpace(os.Getenv("WHYSIGNAGE_PROVISIONING_PUBKEY_B64"))
	if rawB64 == "" {
		rawB64 = strings.TrimSpace(os.Getenv("WHYSIGNAGE_APPLIANCE_INIT_PUBKEY_B64"))
	}
	if rawB64 == "" {
		if data, err := os.ReadFile("/etc/whysignage/provisioning.pub"); err == nil {
			rawB64 = strings.TrimSpace(string(data))
		}
	}
	if rawB64 == "" {
		if strings.EqualFold(strings.TrimSpace(os.Getenv("WHYSIGNAGE_ALLOW_UNPINNED_PROVISIONING")), "true") {
			return nil, nil
		}
		return nil, errors.New("pinned provisioning public key required (set WHYSIGNAGE_PROVISIONING_PUBKEY_B64 or WHYSIGNAGE_ALLOW_UNPINNED_PROVISIONING=true for dev)")
	}
	pub, err := base64.StdEncoding.DecodeString(rawB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("invalid pinned provisioning ed25519 public key")
	}
	return ed25519.PublicKey(pub), nil
}

// VerifiedProvisioning holds verified zero-touch appliance bootstrap configuration.
type VerifiedProvisioning struct {
	Path     string                             `json:"path"`
	Envelope protocol.SignedApplianceInitEnvelope `json:"envelope"`
	Payload  protocol.ApplianceInitPayload       `json:"payload"`
}

// VerifyApplianceInitFile loads and verifies a signed whysignage-init.json bundle using Ed25519.
func VerifyApplianceInitFile(path string) (*VerifiedProvisioning, error) {
	pinnedPub, err := loadPinnedProvisioningPubKey()
	if err != nil {
		return nil, err
	}
	return VerifyApplianceInitFileWithPub(path, pinnedPub)
}

// VerifyApplianceInitFileWithPub loads and verifies a signed whysignage-init.json bundle against an explicit pinned key.
func VerifyApplianceInitFileWithPub(path string, expectedPub ed25519.PublicKey) (*VerifiedProvisioning, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var env protocol.SignedApplianceInitEnvelope
	if err := json.Unmarshal(raw, &env); err != nil || env.PayloadBytesB64 == "" {
		// Also accept wrapped {"envelope":..., "payload":...} written by firstboot script
		var wrapped struct {
			Envelope protocol.SignedApplianceInitEnvelope `json:"envelope"`
		}
		if wErr := json.Unmarshal(raw, &wrapped); wErr != nil || wrapped.Envelope.PayloadBytesB64 == "" {
			if err != nil {
				return nil, err
			}
			return nil, os.ErrInvalid
		}
		env = wrapped.Envelope
	}
	payload, err := protocol.VerifyApplianceInit(env, expectedPub)
	if err != nil {
		return nil, err
	}
	return &VerifiedProvisioning{
		Path:     path,
		Envelope: env,
		Payload:  *payload,
	}, nil
}

// DiscoverApplianceProvisioning scans standard zero-touch USB/boot paths for a signed whysignage-init.json bundle.
func DiscoverApplianceProvisioning() (*VerifiedProvisioning, error) {
	candidates := []string{
		strings.TrimSpace(os.Getenv("WHYSIGNAGE_INIT_FILE")),
		"/var/lib/whysignage/provisioning.json",
		"/var/lib/whysignage/whysignage-init.json",
		"/boot/firmware/whysignage-init.json",
		"/boot/whysignage-init.json",
	}
	for _, p := range candidates {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err != nil {
			continue
		}
		return VerifyApplianceInitFile(p)
	}
	return nil, os.ErrNotExist
}

func (cs *CacheServer) handleGetProvisioning(w http.ResponseWriter, r *http.Request) {
	prov, err := DiscoverApplianceProvisioning()
	if err != nil {
		if os.IsNotExist(err) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no verified provisioning bundle found"})
			return
		}
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, prov)
}
