package protocol

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
)

// OTAReleaseManifest describes a signed software release for a channel/OS/arch.
type OTAReleaseManifest struct {
	ReleaseID    string `json:"release_id"`
	Channel      string `json:"channel"` // stable, beta, canary
	Version      string `json:"version"`
	OSType       string `json:"os_type"`
	Arch         string `json:"arch"`
	BinarySHA256 string `json:"binary_sha256"`
	SizeBytes    int64  `json:"size_bytes"`
	DownloadPath string `json:"download_path"`
	ReleaseNotes string `json:"release_notes,omitempty"`
	IssuedAtUTC  string `json:"issued_at_utc"`
}

// SignedOTAEnvelope wraps canonical OTAReleaseManifest JSON bytes with an Ed25519 signature.
type SignedOTAEnvelope struct {
	ManifestBytesB64   string `json:"manifest_bytes_b64"`
	SignatureB64       string `json:"signature_b64"`
	ServerPublicKeyB64 string `json:"server_public_key_b64"`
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
