package daemon

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"github.com/whysignage/whysignage-core/pkg/protocol"
)

// VerifiedProvisioning holds verified zero-touch appliance bootstrap configuration.
type VerifiedProvisioning struct {
	Path     string                             `json:"path"`
	Envelope protocol.SignedApplianceInitEnvelope `json:"envelope"`
	Payload  protocol.ApplianceInitPayload       `json:"payload"`
}

// VerifyApplianceInitFile loads and verifies a signed whysignage-init.json bundle using Ed25519.
func VerifyApplianceInitFile(path string) (*VerifiedProvisioning, error) {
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
	payload, err := protocol.VerifyApplianceInit(env, nil)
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
