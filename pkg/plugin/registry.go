package plugin

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
)

// RegistryEntry describes a distributable plugin package in a signed registry catalog.
type RegistryEntry struct {
	ID               string                `json:"id"`
	Name             string                `json:"name"`
	Version          string                `json:"version"`
	Description      string                `json:"description"`
	Author           string                `json:"author"`
	License          string                `json:"license"`
	Categories       []string              `json:"categories,omitempty"`
	Changelog        string                `json:"changelog,omitempty"`
	MinCoreVersion   string                `json:"min_core_version,omitempty"`
	Urgent           bool                  `json:"urgent,omitempty"`
	VerifiedOfficial bool                  `json:"verified_official"`
	DownloadURL      string                `json:"download_url"`
	ZipSHA256        string                `json:"zip_sha256"`
	ZipSHA384        string                `json:"zip_sha384,omitempty"`
	BundleEnvelopeV2 *pqc.SignedEnvelopeV2 `json:"envelope_v2,omitempty"`
	Manifest         Manifest              `json:"manifest"`
}

// RegistryDocument is the signed catalog document describing available plugins.
type RegistryDocument struct {
	Version        int             `json:"version"`
	GeneratedAtUTC string          `json:"generated_at_utc"`
	Plugins        []RegistryEntry `json:"plugins"`
}

// SignedRegistryEnvelope wraps canonical RegistryDocument JSON bytes with Ed25519 + optional PQC v2 signatures.
type SignedRegistryEnvelope struct {
	RegistryBytesB64   string                `json:"registry_bytes_b64"`
	SignatureB64       string                `json:"signature_b64"`
	PublisherPublicKey string                `json:"publisher_public_key_b64"`
	PublisherBundle    *pqc.PublicBundle     `json:"publisher_bundle,omitempty"`
	EnvelopeV2         *pqc.SignedEnvelopeV2 `json:"envelope_v2,omitempty"`
}

// SignRegistryHybrid signs a RegistryDocument with both Ed25519 and ML-DSA-65 (`whysignage-plugin-v2`).
func SignRegistryHybrid(doc RegistryDocument, kp *pqc.HybridKeyPair, keyID string, seq uint64) (SignedRegistryEnvelope, error) {
	if kp == nil {
		return SignedRegistryEnvelope{}, errors.New("missing hybrid keypair")
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return SignedRegistryEnvelope{}, err
	}
	bundle := kp.Bundle(keyID)
	now := doc.GeneratedAtUTC
	_ = now
	envV2, err := pqc.SignEnvelopeV2(kp, keyID, pqc.DomainPluginV2, seq, raw, parseOrNow(doc.GeneratedAtUTC), parseOrNow(doc.GeneratedAtUTC).Add(365*24*3600e9))
	if err != nil {
		return SignedRegistryEnvelope{}, err
	}
	sigV1 := ed25519.Sign(kp.EdPriv, raw)
	return SignedRegistryEnvelope{
		RegistryBytesB64:   wscrypto.EncodeBase64(raw),
		SignatureB64:       wscrypto.EncodeBase64(sigV1),
		PublisherPublicKey: wscrypto.EncodeBase64(kp.EdPub),
		PublisherBundle:    &bundle,
		EnvelopeV2:         envV2,
	}, nil
}

// VerifySignedRegistryHybrid verifies the hybrid Ed25519 + ML-DSA-65 signature (`whysignage-plugin-v2`).
func VerifySignedRegistryHybrid(env SignedRegistryEnvelope, trustedPub pqc.PublicBundle, opts pqc.VerifyOptions) (*RegistryDocument, error) {
	if env.EnvelopeV2 == nil {
		if opts.MinCryptoProfile == pqc.ProfileHybridV2 {
			return nil, pqc.ErrDowngradeRejected
		}
		edPub, _, err := trustedPub.DecodePublicKeys()
		if err != nil {
			return nil, err
		}
		return VerifySignedRegistry(env, edPub)
	}
	opts.ExpectedDomainCtx = pqc.DomainPluginV2
	opts.SkipReplayCheck = true
	raw, err := pqc.VerifyEnvelopeV2(env.EnvelopeV2, trustedPub, opts)
	if err != nil {
		return nil, err
	}
	var doc RegistryDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse registry document: %w", err)
	}
	return &doc, nil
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

func parseOrNow(raw string) (t time.Time) {
	if raw != "" {
		if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
			return parsed.UTC()
		}
	}
	return time.Now().UTC()
}
