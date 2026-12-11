package protocol

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
)

// OTAApplyPolicy tells staging-capable players whether to only pre-download in background
// or also apply/restart right now according to maintenance windows and progressive rollout waves.
type OTAApplyPolicy struct {
	Mode           string `json:"mode"`                      // smart_off_hours | custom_window | manual | immediate
	AllowDownload  bool   `json:"allow_download"`
	AllowApplyNow  bool   `json:"allow_apply_now"`
	Reason         string `json:"reason,omitempty"`
	ScheduleSource string `json:"schedule_source,omitempty"` // device_power_schedule | eco_power_standby | store_closed_hours | custom_window | fallback_night_window | immediate
	NextWindowUTC  string `json:"next_window_utc,omitempty"`
	RolloutID      string `json:"rollout_id,omitempty"`
	WaveIndex      int    `json:"wave_index,omitempty"`
}

// OTAReleaseManifest describes a signed software release for a channel/OS/arch.
type OTAReleaseManifest struct {
	ReleaseID      string          `json:"release_id"`
	Channel        string          `json:"channel"` // stable, beta, canary
	Version        string          `json:"version"`
	OSType         string          `json:"os_type"`
	Arch           string          `json:"arch"`
	BinarySHA256   string          `json:"binary_sha256"`
	SizeBytes      int64           `json:"size_bytes"`
	DownloadPath   string          `json:"download_path"`
	MinCoreVersion string          `json:"min_core_version,omitempty"`
	Urgent         bool            `json:"urgent,omitempty"`
	ReleaseNotes   string          `json:"release_notes,omitempty"`
	IssuedAtUTC    string          `json:"issued_at_utc"`
	ApplyPolicy    *OTAApplyPolicy `json:"apply_policy,omitempty"`
}

// SignedOTAEnvelope wraps canonical OTAReleaseManifest JSON bytes with an Ed25519 signature
// and optionally attaches a PQC v2 hybrid envelope (Ed25519 + ML-DSA-65).
type SignedOTAEnvelope struct {
	ManifestBytesB64     string                `json:"manifest_bytes_b64"`
	SignatureB64         string                `json:"signature_b64"`
	ServerPublicKeyB64   string                `json:"server_public_key_b64"`
	ServerCoreVersion    string                `json:"server_core_version,omitempty"`
	EnvelopeV2           *pqc.SignedEnvelopeV2 `json:"envelope_v2,omitempty"`
	KeyRotationCert      *pqc.SignedEnvelopeV2 `json:"key_rotation_cert,omitempty"`
	HybridKeyBindingCert *pqc.SignedEnvelopeV2 `json:"hybrid_key_binding_cert,omitempty"`
	ApplyPolicy          *OTAApplyPolicy       `json:"apply_policy,omitempty"`
}

// SignOTAManifestHybrid dual-signs an OTA release manifest with legacy Ed25519 and PQC v2 (Ed25519 + ML-DSA-65).
func SignOTAManifestHybrid(
	m OTAReleaseManifest,
	kp *pqc.HybridKeyPair,
	keyID string,
	seq uint64,
	rotCert *pqc.SignedEnvelopeV2,
) (SignedOTAEnvelope, error) {
	if kp == nil {
		return SignedOTAEnvelope{}, errors.New("missing hybrid keypair")
	}
	now := time.Now().UTC()
	if m.IssuedAtUTC == "" {
		m.IssuedAtUTC = now.Format(time.RFC3339)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return SignedOTAEnvelope{}, err
	}
	sigV1 := wscrypto.SignEd25519(kp.EdPriv, raw)
	envV2, err := pqc.SignEnvelopeV2(kp, keyID, pqc.DomainOTAV2, seq, raw, now, now.Add(30*24*time.Hour))
	if err != nil {
		return SignedOTAEnvelope{}, err
	}
	bindingCert, err := pqc.SignHybridKeyBindingCert(kp, keyID, seq, now)
	if err != nil {
		return SignedOTAEnvelope{}, err
	}
	return SignedOTAEnvelope{
		ManifestBytesB64:     wscrypto.EncodeBase64(raw),
		SignatureB64:         wscrypto.EncodeBase64(sigV1),
		ServerPublicKeyB64:   wscrypto.EncodeBase64(kp.EdPub),
		EnvelopeV2:           envV2,
		KeyRotationCert:      rotCert,
		HybridKeyBindingCert: bindingCert,
	}, nil
}

// VerifyOTAManifestHybrid verifies an OTA envelope under PQC v2 (anti-downgrade + replay + AND).
func VerifyOTAManifestHybrid(env SignedOTAEnvelope, pub pqc.PublicBundle, opts pqc.VerifyOptions) (*OTAReleaseManifest, error) {
	if env.EnvelopeV2 == nil {
		if opts.MinCryptoProfile == pqc.ProfileHybridV2 {
			return nil, pqc.ErrDowngradeRejected
		}
		edPub, _, err := pub.DecodePublicKeys()
		if err != nil {
			return nil, err
		}
		return VerifyOTAManifest(env, edPub)
	}
	opts.ExpectedDomainCtx = pqc.DomainOTAV2
	raw, err := pqc.VerifyEnvelopeV2(env.EnvelopeV2, pub, opts)
	if err != nil {
		return nil, err
	}
	var m OTAReleaseManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// SignOTAManifest signs an OTA release manifest with the server's Ed25519 private key.
func SignOTAManifest(m OTAReleaseManifest, priv ed25519.PrivateKey) (SignedOTAEnvelope, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return SignedOTAEnvelope{}, errors.New("invalid ed25519 private key")
	}
	if m.IssuedAtUTC == "" {
		m.IssuedAtUTC = time.Now().UTC().Format(time.RFC3339)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return SignedOTAEnvelope{}, err
	}
	sig := wscrypto.SignEd25519(priv, raw)
	pub := priv.Public().(ed25519.PublicKey)
	return SignedOTAEnvelope{
		ManifestBytesB64:   wscrypto.EncodeBase64(raw),
		SignatureB64:       wscrypto.EncodeBase64(sig),
		ServerPublicKeyB64: wscrypto.EncodeBase64(pub),
	}, nil
}

// VerifyOTAManifest verifies the Ed25519 signature against pinnedServerPub before decoding.
func VerifyOTAManifest(env SignedOTAEnvelope, pinnedServerPub ed25519.PublicKey) (*OTAReleaseManifest, error) {
	if len(pinnedServerPub) != ed25519.PublicKeySize {
		return nil, errors.New("invalid pinned server public key")
	}
	raw, err := wscrypto.DecodeBase64(env.ManifestBytesB64)
	if err != nil {
		return nil, errors.New("invalid ota manifest base64")
	}
	sig, err := wscrypto.DecodeBase64(env.SignatureB64)
	if err != nil {
		return nil, errors.New("invalid ota signature encoding")
	}
	if !wscrypto.VerifyEd25519(pinnedServerPub, raw, sig) {
		return nil, errors.New("ota ed25519 signature verification failed")
	}
	var m OTAReleaseManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}
