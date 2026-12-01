package protocol

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
)

// ApplianceInitPayload contains zero-touch USB / first-boot configuration
// written to whysignage-init.json for Read-Only Appliance OS nodes.
type ApplianceInitPayload struct {
	Version         int    `json:"version"`
	ServerID        string `json:"server_id"`
	ServerURL       string `json:"server_url,omitempty"`
	RelayURL        string `json:"relay_url,omitempty"`
	EnrollmentToken string `json:"enrollment_token"`
	WifiSSID        string `json:"wifi_ssid,omitempty"`
	WifiPSK         string `json:"wifi_psk,omitempty"`
	WifiCountry     string `json:"wifi_country,omitempty"`
	Timezone        string `json:"timezone,omitempty"`
	NTPServer       string `json:"ntp_server,omitempty"`
	HostnamePrefix  string `json:"hostname_prefix,omitempty"`
	DisplayRotation int    `json:"display_rotation,omitempty"`
	ReadOnlyRootFS  bool   `json:"read_only_rootfs"`
	IssuedAtUTC     string `json:"issued_at_utc"`
}

// SignedApplianceInitEnvelope wraps a canonical JSON ApplianceInitPayload signed by the server's Ed25519 key.
type SignedApplianceInitEnvelope struct {
	PayloadBytesB64    string `json:"payload_bytes_b64"`
	SignatureB64       string `json:"signature_b64"`
	ServerPublicKeyB64 string `json:"server_public_key_b64"`
}

// SignApplianceInit serializes payload deterministically and signs it with serverPriv.
func SignApplianceInit(payload ApplianceInitPayload, serverPriv ed25519.PrivateKey) (SignedApplianceInitEnvelope, error) {
	if len(serverPriv) != ed25519.PrivateKeySize {
		return SignedApplianceInitEnvelope{}, errors.New("invalid ed25519 private key")
	}
	if payload.Version == 0 {
		payload.Version = 1
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return SignedApplianceInitEnvelope{}, err
	}
	sig := wscrypto.SignEd25519(serverPriv, raw)
	pub := serverPriv.Public().(ed25519.PublicKey)
	return SignedApplianceInitEnvelope{
		PayloadBytesB64:    wscrypto.EncodeBase64(raw),
		SignatureB64:       wscrypto.EncodeBase64(sig),
		ServerPublicKeyB64: wscrypto.EncodeBase64(pub),
	}, nil
}

// VerifyApplianceInit verifies signature and key consistency before decoding ApplianceInitPayload.
func VerifyApplianceInit(env SignedApplianceInitEnvelope, expectedPub ed25519.PublicKey) (*ApplianceInitPayload, error) {
	raw, err := wscrypto.DecodeBase64(env.PayloadBytesB64)
	if err != nil {
		return nil, errors.New("invalid appliance init payload encoding")
	}
	sig, err := wscrypto.DecodeBase64(env.SignatureB64)
	if err != nil {
		return nil, errors.New("invalid appliance init signature encoding")
	}
	embeddedPub, err := wscrypto.DecodeBase64(env.ServerPublicKeyB64)
	if err != nil || len(embeddedPub) != ed25519.PublicKeySize {
		return nil, errors.New("invalid server public key encoding")
	}
	pub := ed25519.PublicKey(embeddedPub)
	if len(expectedPub) == ed25519.PublicKeySize {
		if !wscrypto.VerifyEd25519(expectedPub, raw, sig) {
			return nil, errors.New("appliance init signature mismatch")
		}
	} else if !wscrypto.VerifyEd25519(pub, raw, sig) {
		return nil, errors.New("appliance init self-signature mismatch")
	}
	var payload ApplianceInitPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	return &payload, nil
}
