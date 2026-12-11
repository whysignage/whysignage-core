package protocol

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"strings"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
)

// ApplianceInitPayload contains zero-touch USB / first-boot configuration
// written to whysignage-init.json for Read-Only Appliance OS nodes.
type ApplianceInitPayload struct {
	Version              int    `json:"version"`
	ServerID             string `json:"server_id"`
	ServerURL            string `json:"server_url,omitempty"`
	RelayURL             string `json:"relay_url,omitempty"`
	EnrollmentToken      string `json:"enrollment_token"`
	WifiSSID             string `json:"wifi_ssid,omitempty"`
	WifiPSK              string `json:"wifi_psk,omitempty"`
	WifiCountry          string `json:"wifi_country,omitempty"`
	Timezone             string `json:"timezone,omitempty"`
	NTPServer            string `json:"ntp_server,omitempty"`
	HostnamePrefix       string `json:"hostname_prefix,omitempty"`
	DisplayRotation      int    `json:"display_rotation,omitempty"`
	ReadOnlyRootFS       bool   `json:"read_only_rootfs"`
	IssuedAtUTC          string `json:"issued_at_utc"`
	ServerKeyID          string `json:"server_key_id,omitempty"`
	ServerPubMLDSA65B64u string `json:"server_pub_mldsa65_b64u,omitempty"`
}

// SignedApplianceInitEnvelope wraps a canonical JSON ApplianceInitPayload signed by the server's Ed25519 key
// and optionally dual-signed with PQC v2 (Ed25519 + ML-DSA-65).
type SignedApplianceInitEnvelope struct {
	PayloadBytesB64    string                `json:"payload_bytes_b64"`
	SignatureB64       string                `json:"signature_b64"`
	ServerPublicKeyB64 string                `json:"server_public_key_b64"`
	EnvelopeV2         *pqc.SignedEnvelopeV2 `json:"envelope_v2,omitempty"`
}

// SignApplianceInitHybrid embeds the server's hybrid PQC key identity into payload and dual-signs it
// with legacy Ed25519 plus SignedEnvelopeV2 (Ed25519 AND ML-DSA-65 on DomainApplianceInitV2).
func SignApplianceInitHybrid(payload ApplianceInitPayload, kp *pqc.HybridKeyPair, keyID string, seq uint64) (SignedApplianceInitEnvelope, error) {
	if kp == nil || len(kp.EdPriv) != ed25519.PrivateKeySize || kp.MLDSAPriv == nil {
		return SignedApplianceInitEnvelope{}, errors.New("missing hybrid keypair")
	}
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return SignedApplianceInitEnvelope{}, errors.New("missing server key_id")
	}
	now := time.Now().UTC()
	if payload.Version == 0 {
		payload.Version = 2
	}
	if payload.IssuedAtUTC == "" {
		payload.IssuedAtUTC = now.Format(time.RFC3339)
	}
	payload.ServerKeyID = keyID
	payload.ServerPubMLDSA65B64u = pqc.EncodeBase64URL(kp.MLDSAPub.Bytes())
	raw, err := json.Marshal(payload)
	if err != nil {
		return SignedApplianceInitEnvelope{}, err
	}
	sig := wscrypto.SignEd25519(kp.EdPriv, raw)
	envV2, err := pqc.SignEnvelopeV2(kp, keyID, pqc.DomainApplianceInitV2, seq, raw, now, now.Add(365*24*time.Hour))
	if err != nil {
		return SignedApplianceInitEnvelope{}, err
	}
	return SignedApplianceInitEnvelope{
		PayloadBytesB64:    wscrypto.EncodeBase64(raw),
		SignatureB64:       wscrypto.EncodeBase64(sig),
		ServerPublicKeyB64: wscrypto.EncodeBase64(kp.EdPub),
		EnvelopeV2:         envV2,
	}, nil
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
	if env.EnvelopeV2 != nil || strings.TrimSpace(payload.ServerPubMLDSA65B64u) != "" {
		mlPub := strings.TrimSpace(payload.ServerPubMLDSA65B64u)
		keyID := strings.TrimSpace(payload.ServerKeyID)
		if mlPub == "" || keyID == "" {
			return nil, errors.New("appliance init hybrid envelope missing server_key_id or server_pub_mldsa65_b64u")
		}
		if env.EnvelopeV2 == nil {
			return nil, errors.New("appliance init declares server_pub_mldsa65_b64u without verified hybrid envelope_v2")
		}
		verifyEd := pub
		if len(expectedPub) == ed25519.PublicKeySize {
			if !bytes.Equal(pub, expectedPub) {
				return nil, errors.New("appliance init server_public_key_b64 mismatch against expected key")
			}
			verifyEd = expectedPub
		}
		bundle := pqc.PublicBundle{
			KeyID:          keyID,
			Ed25519PubB64u: pqc.EncodeBase64URL(verifyEd),
			MLDSA65PubB64u: mlPub,
		}
		if _, _, kErr := bundle.DecodePublicKeys(); kErr != nil {
			return nil, errors.New("invalid appliance init hybrid public key bundle")
		}
		v2Raw, vErr := pqc.VerifyEnvelopeV2(env.EnvelopeV2, bundle, pqc.VerifyOptions{
			ExpectedDomainCtx: pqc.DomainApplianceInitV2,
			MinCryptoProfile:  pqc.ProfileHybridV2,
			SkipReplayCheck:   true,
			SkipTimeCheck:     true,
		})
		if vErr != nil {
			return nil, vErr
		}
		if !bytes.Equal(v2Raw, raw) {
			return nil, errors.New("appliance init hybrid payload mismatch")
		}
	}
	return &payload, nil
}
