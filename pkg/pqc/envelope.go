package pqc

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
)

const (
	EnvelopeVersionV2 = 2

	ProfileEd25519V1 = "ed25519-v1"
	ProfileHybridV2  = "hybrid-ed25519-mldsa65-v2"

	DomainManifestV2      = "whysignage-manifest-v2"
	DomainPairingV2       = "whysignage-pairing-v2"
	DomainPluginV2        = "whysignage-plugin-v2"
	DomainOTAV2           = "whysignage-ota-v2"
	DomainKeyRotationV2   = "whysignage-key-rotation-v2"   //gitleaks:allow
	DomainKeyBindingV2    = "whysignage-key-binding-v2"    //gitleaks:allow
	DomainApplianceInitV2 = "whysignage-appliance-init-v2"

	DefaultMaxEnvelopeBytes = 2 << 20 // 2 MiB
	ClockSkewTolerance      = 5 * time.Minute

	Ed25519PubSize  = ed25519.PublicKeySize  // 32
	Ed25519SeedSize = ed25519.SeedSize       // 32
	Ed25519SigSize  = ed25519.SignatureSize  // 64
	MLDSA65PubSize  = mldsa65.PublicKeySize  // 1952
	MLDSA65SeedSize = mldsa65.SeedSize       // 32
	MLDSA65SigSize  = mldsa65.SignatureSize  // 3309

	crockfordAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
)

var (
	ErrEnvelopeTooLarge      = errors.New("pqc envelope exceeds maximum allowed size")
	ErrInvalidEncoding       = errors.New("pqc envelope contains non-canonical base64url or whitespace")
	ErrInvalidSignatureSize  = errors.New("pqc signature has unexpected byte length")
	ErrDowngradeRejected     = errors.New("pqc crypto_profile violates min_crypto_profile anti-downgrade pin")
	ErrDomainNotAllowed      = errors.New("pqc domain_ctx is not in strict allowlist or mismatches expected context")
	ErrReplayDetected        = errors.New("pqc sequence_number replay detected")
	ErrEnvelopeTimestamp     = errors.New("pqc envelope issued_at_utc/expires_at_utc validation failed")
	ErrHybridVerifyFailed    = errors.New("pqc hybrid signature verification failed (Ed25519 AND ML-DSA-65 required)")
	ErrInvalidPublicKey      = errors.New("pqc invalid public key dimensions")
	ErrMalformedEnvelope     = errors.New("pqc malformed envelope header or version")
	ErrKeyIDMismatch         = errors.New("pqc envelope key_id does not match pinned key_id")
)

var allowedDomains = map[string]bool{
	DomainManifestV2:      true,
	DomainPairingV2:       true,
	DomainPluginV2:        true,
	DomainOTAV2:           true,
	DomainKeyRotationV2:   true,
	DomainKeyBindingV2:    true,
	DomainApplianceInitV2: true,
}

// IsAllowedDomain returns true if ctx belongs to the strict PQC v2 domain separation allowlist.
func IsAllowedDomain(ctx string) bool {
	return allowedDomains[ctx]
}

// ProfileRank orders cryptographic profiles monotonically to prevent downgrade attacks.
func ProfileRank(profile string) int {
	switch profile {
	case ProfileEd25519V1:
		return 1
	case ProfileHybridV2:
		return 2
	default:
		return 0
	}
}

// DecodeStrictBase64URL decodes unpadded Base64URL and strictly rejects padding or whitespace.
func DecodeStrictBase64URL(s string) ([]byte, error) {
	if s == "" {
		return nil, ErrInvalidEncoding
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		valid := (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') ||
			c == '-' ||
			c == '_'
		if !valid {
			return nil, ErrInvalidEncoding
		}
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	if err != nil {
		return nil, ErrInvalidEncoding
	}
	return b, nil
}

// EncodeBase64URL encodes raw bytes without padding using strict RFC 4648 Base64URL.
func EncodeBase64URL(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

// HybridKeyPair bundles Ed25519 and FIPS 204 ML-DSA-65 keys derived deterministically from 32-byte seeds.
type HybridKeyPair struct {
	EdSeed    [Ed25519SeedSize]byte
	MLDSASeed [MLDSA65SeedSize]byte
	EdPub     ed25519.PublicKey
	EdPriv    ed25519.PrivateKey
	MLDSAPub  *mldsa65.PublicKey
	MLDSAPriv *mldsa65.PrivateKey
}

// GenerateHybridKeyPair generates a fresh Ed25519 + ML-DSA-65 (FIPS 204) keypair.
func GenerateHybridKeyPair() (*HybridKeyPair, error) {
	var edSeed [Ed25519SeedSize]byte
	var mldsaSeed [MLDSA65SeedSize]byte
	if _, err := rand.Read(edSeed[:]); err != nil {
		return nil, err
	}
	if _, err := rand.Read(mldsaSeed[:]); err != nil {
		return nil, err
	}
	return NewHybridKeyPairFromSeeds(edSeed, mldsaSeed), nil
}

// NewHybridKeyPairFromSeeds deterministically expands Ed25519 and ML-DSA-65 keypairs from 32-byte seeds.
func NewHybridKeyPairFromSeeds(edSeed [Ed25519SeedSize]byte, mldsaSeed [MLDSA65SeedSize]byte) *HybridKeyPair {
	edPriv := ed25519.NewKeyFromSeed(edSeed[:])
	edPub := edPriv.Public().(ed25519.PublicKey)
	mlPub, mlPriv := mldsa65.NewKeyFromSeed(&mldsaSeed)
	return &HybridKeyPair{
		EdSeed:    edSeed,
		MLDSASeed: mldsaSeed,
		EdPub:     edPub,
		EdPriv:    edPriv,
		MLDSAPub:  mlPub,
		MLDSAPriv: mlPriv,
	}
}

// PublicBundle exports raw public keys for verification and pinning.
type PublicBundle struct {
	KeyID          string `json:"key_id"`
	Ed25519PubB64u string `json:"ed25519_pub_b64u"`
	MLDSA65PubB64u string `json:"mldsa65_pub_b64u"`
}

// Bundle returns the PublicBundle for keyID.
func (kp *HybridKeyPair) Bundle(keyID string) PublicBundle {
	return PublicBundle{
		KeyID:          keyID,
		Ed25519PubB64u: EncodeBase64URL(kp.EdPub),
		MLDSA65PubB64u: EncodeBase64URL(kp.MLDSAPub.Bytes()),
	}
}

// DecodePublicKeys validates and parses both Ed25519 (32 B) and ML-DSA-65 (1952 B) public keys.
func (b PublicBundle) DecodePublicKeys() (ed25519.PublicKey, *mldsa65.PublicKey, error) {
	edRaw, err := DecodeStrictBase64URL(b.Ed25519PubB64u)
	if err != nil || len(edRaw) != Ed25519PubSize {
		return nil, nil, ErrInvalidPublicKey
	}
	mlRaw, err := DecodeStrictBase64URL(b.MLDSA65PubB64u)
	if err != nil || len(mlRaw) != MLDSA65PubSize {
		return nil, nil, ErrInvalidPublicKey
	}
	var mlPub mldsa65.PublicKey
	if err := mlPub.UnmarshalBinary(mlRaw); err != nil {
		return nil, nil, ErrInvalidPublicKey
	}
	return ed25519.PublicKey(edRaw), &mlPub, nil
}

// SignaturesV2 holds the mandatory dual signatures in raw Base64URL format.
type SignaturesV2 struct {
	Ed25519B64u string `json:"ed25519_b64u"`
	MLDSA65B64u string `json:"mldsa65_b64u"`
}

// SignedEnvelopeV2 is the PQC hybrid v2 envelope signing raw Base64URL payload bytes without JSON re-canonicalization.
type SignedEnvelopeV2 struct {
	Version        int          `json:"version"`
	CryptoProfile  string       `json:"crypto_profile"`
	DomainCtx      string       `json:"domain_ctx"`
	KeyID          string       `json:"key_id"`
	SequenceNumber uint64       `json:"sequence_number"`
	IssuedAtUTC    string       `json:"issued_at_utc"`
	ExpiresAtUTC   string       `json:"expires_at_utc"`
	PayloadB64u    string       `json:"payload_b64u"`
	Signatures     SignaturesV2 `json:"signatures"`
}

// BuildSigningInput constructs the deterministic domain-bound transcript hashed with SHA-384 over rawPayloadBytes.
func BuildSigningInput(env *SignedEnvelopeV2, rawPayloadBytes []byte) ([]byte, error) {
	if env == nil || env.Version != EnvelopeVersionV2 {
		return nil, ErrMalformedEnvelope
	}
	for _, field := range []string{env.CryptoProfile, env.DomainCtx, env.KeyID, env.IssuedAtUTC, env.ExpiresAtUTC} {
		if field == "" || strings.ContainsRune(field, '|') || strings.ContainsAny(field, " \t\r\n") {
			return nil, ErrMalformedEnvelope
		}
	}
	sum := sha512.Sum384(rawPayloadBytes)
	hexHash := hex.EncodeToString(sum[:])
	transcript := "v2|" +
		env.CryptoProfile + "|" +
		env.DomainCtx + "|" +
		env.KeyID + "|" +
		strconv.FormatUint(env.SequenceNumber, 10) + "|" +
		env.IssuedAtUTC + "|" +
		env.ExpiresAtUTC + "|" +
		hexHash
	return []byte(transcript), nil
}

func ed25519DomainMessage(domainCtx string, signingInput []byte) []byte {
	msg := make([]byte, 0, len(domainCtx)+1+len(signingInput))
	msg = append(msg, domainCtx...)
	msg = append(msg, 0x00)
	msg = append(msg, signingInput...)
	return msg
}

// SignEnvelopeV2 creates a SignedEnvelopeV2 with both Ed25519 and FIPS 204 ML-DSA-65 signatures.
func SignEnvelopeV2(
	kp *HybridKeyPair,
	keyID string,
	domainCtx string,
	seq uint64,
	rawPayload []byte,
	issuedAt time.Time,
	expiresAt time.Time,
) (*SignedEnvelopeV2, error) {
	if kp == nil || len(kp.EdPriv) != ed25519.PrivateKeySize || kp.MLDSAPriv == nil {
		return nil, errors.New("pqc missing hybrid signing keys")
	}
	if !IsAllowedDomain(domainCtx) {
		return nil, ErrDomainNotAllowed
	}
	if keyID == "" || strings.ContainsRune(keyID, '|') {
		return nil, ErrMalformedEnvelope
	}
	if issuedAt.IsZero() {
		issuedAt = time.Now().UTC()
	}
	if expiresAt.IsZero() {
		expiresAt = issuedAt.Add(7 * 24 * time.Hour)
	}
	env := &SignedEnvelopeV2{
		Version:        EnvelopeVersionV2,
		CryptoProfile:  ProfileHybridV2,
		DomainCtx:      domainCtx,
		KeyID:          keyID,
		SequenceNumber: seq,
		IssuedAtUTC:    issuedAt.UTC().Format(time.RFC3339),
		ExpiresAtUTC:   expiresAt.UTC().Format(time.RFC3339),
		PayloadB64u:    EncodeBase64URL(rawPayload),
	}
	signingInput, err := BuildSigningInput(env, rawPayload)
	if err != nil {
		return nil, err
	}
	edSig := ed25519.Sign(kp.EdPriv, ed25519DomainMessage(domainCtx, signingInput))
	var mlSig [MLDSA65SigSize]byte
	if err := mldsa65.SignTo(kp.MLDSAPriv, signingInput, []byte(domainCtx), false, mlSig[:]); err != nil {
		return nil, err
	}
	env.Signatures = SignaturesV2{
		Ed25519B64u: EncodeBase64URL(edSig),
		MLDSA65B64u: EncodeBase64URL(mlSig[:]),
	}
	return env, nil
}

// VerifyOptions controls anti-downgrade, domain, replay, size, and offline-safe time verification.
type VerifyOptions struct {
	ExpectedDomainCtx string
	MinCryptoProfile  string
	LastAcceptedSeq   uint64
	SkipReplayCheck   bool
	MaxEnvelopeBytes  int
	NowUTC            time.Time
	Offline           bool
	SkipTimeCheck     bool
}

// ParseAndVerifyEnvelopeV2 enforces size bounds before JSON parsing, then calls VerifyEnvelopeV2.
func ParseAndVerifyEnvelopeV2(rawEnvelopeJSON []byte, pub PublicBundle, opts VerifyOptions) (*SignedEnvelopeV2, []byte, error) {
	maxBytes := opts.MaxEnvelopeBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxEnvelopeBytes
	}
	if len(rawEnvelopeJSON) == 0 || len(rawEnvelopeJSON) > maxBytes {
		return nil, nil, ErrEnvelopeTooLarge
	}
	var env SignedEnvelopeV2
	if err := json.Unmarshal(rawEnvelopeJSON, &env); err != nil {
		return nil, nil, ErrMalformedEnvelope
	}
	payload, err := VerifyEnvelopeV2(&env, pub, opts)
	if err != nil {
		return nil, nil, err
	}
	return &env, payload, nil
}

// VerifyEnvelopeV2 validates a SignedEnvelopeV2 strictly following the 6-step verification order:
// 1) strict sizes/encoding, 2) anti-downgrade, 3) domain allowlist, 4) monotonic replay,
// 5) offline-safe timestamps, 6) dual AND verification (Ed25519 && ML-DSA-65).
func VerifyEnvelopeV2(env *SignedEnvelopeV2, pub PublicBundle, opts VerifyOptions) ([]byte, error) {
	if env == nil || env.Version != EnvelopeVersionV2 {
		return nil, ErrMalformedEnvelope
	}
	maxBytes := opts.MaxEnvelopeBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxEnvelopeBytes
	}
	// 1. Pre-crypto size & strict encoding checks
	if len(env.PayloadB64u) > maxBytes ||
		len(env.Signatures.Ed25519B64u) > 256 ||
		len(env.Signatures.MLDSA65B64u) > 8192 {
		return nil, ErrEnvelopeTooLarge
	}
	edSig, err := DecodeStrictBase64URL(env.Signatures.Ed25519B64u)
	if err != nil {
		return nil, ErrInvalidEncoding
	}
	if len(edSig) != Ed25519SigSize {
		return nil, ErrInvalidSignatureSize
	}
	mlSig, err := DecodeStrictBase64URL(env.Signatures.MLDSA65B64u)
	if err != nil {
		return nil, ErrInvalidEncoding
	}
	if len(mlSig) != MLDSA65SigSize {
		return nil, ErrInvalidSignatureSize
	}
	rawPayload, err := DecodeStrictBase64URL(env.PayloadB64u)
	if err != nil {
		return nil, ErrInvalidEncoding
	}
	edPub, mlPub, err := pub.DecodePublicKeys()
	if err != nil {
		return nil, err
	}
	if pub.KeyID != "" && env.KeyID != pub.KeyID {
		return nil, ErrKeyIDMismatch
	}

	// 2. Anti-downgrade check
	minProfile := opts.MinCryptoProfile
	if minProfile == "" {
		minProfile = ProfileHybridV2
	}
	if ProfileRank(env.CryptoProfile) == 0 || ProfileRank(env.CryptoProfile) < ProfileRank(minProfile) {
		return nil, ErrDowngradeRejected
	}

	// 3. Domain separation allowlist
	if !IsAllowedDomain(env.DomainCtx) ||
		(opts.ExpectedDomainCtx != "" && env.DomainCtx != opts.ExpectedDomainCtx) {
		return nil, ErrDomainNotAllowed
	}

	// 4. Monotonic anti-replay check
	if !opts.SkipReplayCheck && env.SequenceNumber <= opts.LastAcceptedSeq {
		return nil, ErrReplayDetected
	}

	// 5. Offline-safe time validation
	issuedAt, err := time.Parse(time.RFC3339, env.IssuedAtUTC)
	if err != nil {
		return nil, ErrEnvelopeTimestamp
	}
	expiresAt, err := time.Parse(time.RFC3339, env.ExpiresAtUTC)
	if err != nil || !expiresAt.After(issuedAt) {
		return nil, ErrEnvelopeTimestamp
	}
	if !opts.SkipTimeCheck {
		now := opts.NowUTC
		if now.IsZero() {
			now = time.Now().UTC()
		}
		if issuedAt.After(now.Add(ClockSkewTolerance)) {
			return nil, ErrEnvelopeTimestamp
		}
		if !opts.Offline && now.After(expiresAt.Add(ClockSkewTolerance)) {
			return nil, ErrEnvelopeTimestamp
		}
	}

	// 6. Dual AND signature verification (never short-circuit)
	signingInput, err := BuildSigningInput(env, rawPayload)
	if err != nil {
		return nil, err
	}
	edOK := ed25519.Verify(edPub, ed25519DomainMessage(env.DomainCtx, signingInput), edSig)
	mlOK := mldsa65.Verify(mlPub, signingInput, []byte(env.DomainCtx), mlSig)
	if !(edOK && mlOK) {
		return nil, ErrHybridVerifyFailed
	}
	return rawPayload, nil
}

// ComputePublicKeyFingerprint computes SHA256_B64U(pub_ed25519 || pub_mldsa65) for compact pairing QRs.
func ComputePublicKeyFingerprint(pubEd, pubMLDSA []byte) (string, error) {
	if len(pubEd) != Ed25519PubSize || len(pubMLDSA) != MLDSA65PubSize {
		return "", ErrInvalidPublicKey
	}
	h := sha256.New()
	_, _ = h.Write(pubEd)
	_, _ = h.Write(pubMLDSA)
	return EncodeBase64URL(h.Sum(nil)), nil
}

// BuildCompactPairingQRv2 creates a compact (< 180 chars) Zero-Trust Pairing v2 URI without raw PQ keys.
func BuildCompactPairingQRv2(playerID string, pubEd, pubMLDSA, nonce []byte) (string, error) {
	if strings.TrimSpace(playerID) == "" || len(nonce) != 16 {
		return "", ErrMalformedEnvelope
	}
	fp, err := ComputePublicKeyFingerprint(pubEd, pubMLDSA)
	if err != nil {
		return "", err
	}
	uri := fmt.Sprintf("whysignage://pair/v2?pid=%s&fp=%s&n=%s&pqc=1",
		strings.TrimSpace(playerID),
		fp,
		EncodeBase64URL(nonce),
	)
	if len(uri) >= 180 {
		return "", fmt.Errorf("compact QR URI exceeded 180 chars (%d)", len(uri))
	}
	return uri, nil
}

// ComputeSASv2 derives the 8-char (XXXX-XXXX) Crockford Base32 SAS bound to both Ed25519 and ML-DSA-65 keys + nonce.
func ComputeSASv2(serverEd, serverMLDSA, playerEd, playerMLDSA, nonce []byte) (string, error) {
	if len(serverEd) != Ed25519PubSize ||
		len(serverMLDSA) != MLDSA65PubSize ||
		len(playerEd) != Ed25519PubSize ||
		len(playerMLDSA) != MLDSA65PubSize ||
		len(nonce) == 0 {
		return "", ErrInvalidPublicKey
	}
	h := sha256.New()
	_, _ = h.Write([]byte("whysignage-sas-v2|"))
	_, _ = h.Write(serverEd)
	_, _ = h.Write(serverMLDSA)
	_, _ = h.Write(playerEd)
	_, _ = h.Write(playerMLDSA)
	_, _ = h.Write(nonce)
	sum := h.Sum(nil)

	// Extract first 40 bits as 8 x 5-bit big-endian indices for deterministic cross-language equality.
	var acc uint64
	for i := 0; i < 5; i++ {
		acc = (acc << 8) | uint64(sum[i])
	}
	out := make([]byte, 8)
	for i := 0; i < 8; i++ {
		shift := uint(35 - i*5)
		idx := (acc >> shift) & 0x1F
		out[i] = crockfordAlphabet[idx]
	}
	return string(out[0:4]) + "-" + string(out[4:8]), nil
}

// HybridKeyBindingPayload cryptographically binds a server's Ed25519 public key to its
// ML-DSA-65 public key and key_id, signed by BOTH Ed25519 and ML-DSA-65 (proof-of-possession).
type HybridKeyBindingPayload struct {
	PublicKey  PublicBundle `json:"public_key"`
	BoundAtUTC string       `json:"bound_at_utc"`
}

// SignHybridKeyBindingCert signs a server hybrid key binding certificate using both Ed25519 and ML-DSA-65.
// This allows a client/Supervisor that only holds a legacy Ed25519 pin to cryptographically verify
// and ratchet up to the server's ML-DSA-65 public key without trusting unattested caller inputs.
func SignHybridKeyBindingCert(
	kp *HybridKeyPair,
	keyID string,
	seq uint64,
	now time.Time,
) (*SignedEnvelopeV2, error) {
	if kp == nil || strings.TrimSpace(keyID) == "" {
		return nil, ErrMalformedEnvelope
	}
	bundle := kp.Bundle(keyID)
	if _, _, err := bundle.DecodePublicKeys(); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	payload := HybridKeyBindingPayload{
		PublicKey:  bundle,
		BoundAtUTC: now.UTC().Format(time.RFC3339),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return SignEnvelopeV2(kp, keyID, DomainKeyBindingV2, seq, raw, now, now.Add(365*24*time.Hour))
}

// VerifyHybridKeyBindingCert verifies a server hybrid key binding certificate strictly against
// an already-pinned Ed25519 public key (strict base64url), proving BOTH that the pinned Ed25519
// private key attested the ML-DSA-65 public key + key_id AND that the signer holds the ML-DSA-65 private key.
func VerifyHybridKeyBindingCert(cert *SignedEnvelopeV2, pinnedEd25519PubB64u string, opts VerifyOptions) (PublicBundle, error) {
	if cert == nil || cert.Version != EnvelopeVersionV2 {
		return PublicBundle{}, ErrMalformedEnvelope
	}
	maxBytes := opts.MaxEnvelopeBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxEnvelopeBytes
	}
	if len(cert.PayloadB64u) > maxBytes {
		return PublicBundle{}, ErrEnvelopeTooLarge
	}
	pinnedEdRaw, err := DecodeStrictBase64URL(pinnedEd25519PubB64u)
	if err != nil || len(pinnedEdRaw) != Ed25519PubSize {
		return PublicBundle{}, ErrInvalidPublicKey
	}
	rawPayload, err := DecodeStrictBase64URL(cert.PayloadB64u)
	if err != nil {
		return PublicBundle{}, ErrInvalidEncoding
	}
	var payload HybridKeyBindingPayload
	if err := json.Unmarshal(rawPayload, &payload); err != nil {
		return PublicBundle{}, ErrMalformedEnvelope
	}
	if payload.PublicKey.Ed25519PubB64u != pinnedEd25519PubB64u {
		return PublicBundle{}, ErrKeyIDMismatch
	}
	if strings.TrimSpace(payload.PublicKey.KeyID) == "" || payload.PublicKey.KeyID != cert.KeyID {
		return PublicBundle{}, ErrKeyIDMismatch
	}
	if _, _, err := payload.PublicKey.DecodePublicKeys(); err != nil {
		return PublicBundle{}, err
	}
	opts.ExpectedDomainCtx = DomainKeyBindingV2
	opts.MinCryptoProfile = ProfileHybridV2
	if _, err := VerifyEnvelopeV2(cert, payload.PublicKey, opts); err != nil {
		return PublicBundle{}, err
	}
	return payload.PublicKey, nil
}

// KeyRotationCertPayload delegates trust from an existing key_id to a new hybrid PublicBundle.
type KeyRotationCertPayload struct {
	OldKeyID     string        `json:"old_key_id"`
	OldPublicKey *PublicBundle `json:"old_public_key,omitempty"`
	NewPublicKey PublicBundle  `json:"new_public_key"`
	RotatedAtUTC string        `json:"rotated_at_utc"`
}

// SignKeyRotationCert signs a zero-downtime key rotation certificate with the old hybrid keypair.
func SignKeyRotationCert(
	oldKP *HybridKeyPair,
	oldKeyID string,
	newBundle PublicBundle,
	seq uint64,
	now time.Time,
) (*SignedEnvelopeV2, error) {
	if oldKP == nil {
		return nil, errors.New("pqc missing old hybrid signing keys")
	}
	if _, _, err := newBundle.DecodePublicKeys(); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	oldBundle := oldKP.Bundle(oldKeyID)
	payload := KeyRotationCertPayload{
		OldKeyID:     oldKeyID,
		OldPublicKey: &oldBundle,
		NewPublicKey: newBundle,
		RotatedAtUTC: now.UTC().Format(time.RFC3339),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return SignEnvelopeV2(oldKP, oldKeyID, DomainKeyRotationV2, seq, raw, now, now.Add(365*24*time.Hour))
}

// VerifyKeyRotationCert validates a rotation certificate using oldPub and extracts the new PublicBundle.
func VerifyKeyRotationCert(cert *SignedEnvelopeV2, oldPub PublicBundle, opts VerifyOptions) (*KeyRotationCertPayload, error) {
	opts.ExpectedDomainCtx = DomainKeyRotationV2
	if opts.MinCryptoProfile == "" {
		opts.MinCryptoProfile = ProfileHybridV2
	}
	raw, err := VerifyEnvelopeV2(cert, oldPub, opts)
	if err != nil {
		return nil, err
	}
	var payload KeyRotationCertPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, ErrMalformedEnvelope
	}
	if (oldPub.KeyID != "" && payload.OldKeyID != oldPub.KeyID) ||
		payload.OldKeyID != cert.KeyID ||
		strings.TrimSpace(payload.NewPublicKey.KeyID) == "" {
		return nil, ErrKeyIDMismatch
	}
	if payload.OldPublicKey != nil {
		if payload.OldPublicKey.KeyID != payload.OldKeyID ||
			payload.OldPublicKey.Ed25519PubB64u != oldPub.Ed25519PubB64u ||
			payload.OldPublicKey.MLDSA65PubB64u != oldPub.MLDSA65PubB64u {
			return nil, ErrKeyIDMismatch
		}
	}
	if _, _, err := payload.NewPublicKey.DecodePublicKeys(); err != nil {
		return nil, err
	}
	return &payload, nil
}

// VerifyKeyRotationCertFromPinnedEd25519 validates a rotation certificate starting from an Ed25519-only
// pin, requiring OldPublicKey to be embedded in the signed payload and match pinnedEd25519PubB64u.
func VerifyKeyRotationCertFromPinnedEd25519(cert *SignedEnvelopeV2, pinnedEd25519PubB64u string, opts VerifyOptions) (*KeyRotationCertPayload, error) {
	if cert == nil || cert.Version != EnvelopeVersionV2 {
		return nil, ErrMalformedEnvelope
	}
	maxBytes := opts.MaxEnvelopeBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxEnvelopeBytes
	}
	if len(cert.PayloadB64u) > maxBytes {
		return nil, ErrEnvelopeTooLarge
	}
	pinnedEdRaw, err := DecodeStrictBase64URL(pinnedEd25519PubB64u)
	if err != nil || len(pinnedEdRaw) != Ed25519PubSize {
		return nil, ErrInvalidPublicKey
	}
	rawPayload, err := DecodeStrictBase64URL(cert.PayloadB64u)
	if err != nil {
		return nil, ErrInvalidEncoding
	}
	var payload KeyRotationCertPayload
	if err := json.Unmarshal(rawPayload, &payload); err != nil {
		return nil, ErrMalformedEnvelope
	}
	if payload.OldPublicKey == nil ||
		payload.OldPublicKey.Ed25519PubB64u != pinnedEd25519PubB64u ||
		strings.TrimSpace(payload.OldPublicKey.KeyID) == "" ||
		payload.OldPublicKey.KeyID != payload.OldKeyID ||
		payload.OldKeyID != cert.KeyID {
		return nil, ErrKeyIDMismatch
	}
	if _, _, err := payload.OldPublicKey.DecodePublicKeys(); err != nil {
		return nil, err
	}
	return VerifyKeyRotationCert(cert, *payload.OldPublicKey, opts)
}
