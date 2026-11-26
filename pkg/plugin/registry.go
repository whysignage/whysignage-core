package plugin

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
)

// RegistryEntry describes a distributable plugin package in a signed registry catalog.
type RegistryEntry struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Version          string   `json:"version"`
	Description      string   `json:"description"`
	Author           string   `json:"author"`
	License          string   `json:"license"`
	Categories       []string `json:"categories,omitempty"`
	VerifiedOfficial bool     `json:"verified_official"`
	DownloadURL      string   `json:"download_url"`
	ZipSHA256        string   `json:"zip_sha256"`
	Manifest         Manifest `json:"manifest"`
}

// RegistryDocument is the signed catalog document describing available plugins.
type RegistryDocument struct {
	Version        int             `json:"version"`
	GeneratedAtUTC string          `json:"generated_at_utc"`
	Plugins        []RegistryEntry `json:"plugins"`
}

// SignedRegistryEnvelope wraps canonical RegistryDocument JSON bytes with an Ed25519 signature.
type SignedRegistryEnvelope struct {
	RegistryBytesB64   string `json:"registry_bytes_b64"`
	SignatureB64       string `json:"signature_b64"`
	PublisherPublicKey string `json:"publisher_public_key_b64"`
}

// SignRegistry signs a RegistryDocument with an Ed25519 private key.
func SignRegistry(doc RegistryDocument, priv ed25519.PrivateKey) (SignedRegistryEnvelope, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return SignedRegistryEnvelope{}, errors.New("invalid Ed25519 private key size")
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return SignedRegistryEnvelope{}, err
	}
	pub := priv.Public().(ed25519.PublicKey)
	sig := ed25519.Sign(priv, raw)
	return SignedRegistryEnvelope{
		RegistryBytesB64:   wscrypto.EncodeBase64(raw),
		SignatureB64:       wscrypto.EncodeBase64(sig),
		PublisherPublicKey: wscrypto.EncodeBase64(pub),
	}, nil
}

// VerifySignedRegistry verifies an Ed25519 signed registry catalog against trustedPub.
func VerifySignedRegistry(env SignedRegistryEnvelope, trustedPub ed25519.PublicKey) (*RegistryDocument, error) {
	if len(trustedPub) != ed25519.PublicKeySize {
		return nil, errors.New("invalid trusted publisher public key")
	}
	raw, err := wscrypto.DecodeBase64(env.RegistryBytesB64)
	if err != nil {
		return nil, fmt.Errorf("decode registry bytes: %w", err)
	}
	sig, err := wscrypto.DecodeBase64(env.SignatureB64)
	if err != nil {
		return nil, fmt.Errorf("decode registry signature: %w", err)
	}
	if !ed25519.Verify(trustedPub, raw, sig) {
		return nil, errors.New("registry Ed25519 signature verification failed")
	}
	var doc RegistryDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse registry document: %w", err)
	}
	return &doc, nil
}
