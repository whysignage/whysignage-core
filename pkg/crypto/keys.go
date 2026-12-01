package crypto

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const crockfordAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// GenerateEd25519KeyPair creates a new Ed25519 signing keypair.
func GenerateEd25519KeyPair() (ed25519.PublicKey, ed25519.PrivateKey, error) {
	return ed25519.GenerateKey(rand.Reader)
}

// GenerateX25519KeyPair creates a new X25519 ECDH keypair for E2E tunnel encryption.
func GenerateX25519KeyPair() (*ecdh.PrivateKey, *ecdh.PublicKey, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	return priv, priv.PublicKey(), nil
}

// EncodeBase64 encodes raw bytes using standard Base64.
func EncodeBase64(b []byte) string {
	return base64.StdEncoding.EncodeToString(b)
}

// DecodeBase64 decodes standard Base64 bytes.
func DecodeBase64(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(strings.TrimSpace(s))
}

// SignEd25519 signs message bytes with an Ed25519 private key.
func SignEd25519(priv ed25519.PrivateKey, msg []byte) []byte {
	return ed25519.Sign(priv, msg)
}

// VerifyEd25519 verifies an Ed25519 signature over msg.
func VerifyEd25519(pub ed25519.PublicKey, msg, sig []byte) bool {
	if len(pub) != ed25519.PublicKeySize || len(sig) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(pub, msg, sig)
}

func randomCrockford(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	out := make([]byte, n)
	for i, b := range buf {
		out[i] = crockfordAlphabet[b&0x1F]
	}
	return string(out), nil
}

// GenerateServerID returns a high-entropy Server ID (60 bits) formatted as srv-xxxx-xxxx-xxxx.
func GenerateServerID() (string, error) {
	raw, err := randomCrockford(12)
	if err != nil {
		return "", err
	}
	lower := strings.ToLower(raw)
	return fmt.Sprintf("srv-%s-%s-%s", lower[0:4], lower[4:8], lower[8:12]), nil
}

// GenerateVerificationCode returns an 8-char (40-bit) one-time confirmation code formatted as XXXX-XXXX.
func GenerateVerificationCode() (string, error) {
	raw, err := randomCrockford(8)
	if err != nil {
		return "", err
	}
	return raw[0:4] + "-" + raw[4:8], nil
}

// NormalizeVerificationCode canonicalizes user-entered confirmation codes for commitment verification.
func NormalizeVerificationCode(code string) string {
	upper := strings.ToUpper(strings.TrimSpace(code))
	var b strings.Builder
	b.Grow(len(upper))
	for _, r := range upper {
		switch r {
		case '-', ' ', '\t', '\n', '\r':
			continue
		case 'O':
			b.WriteByte('0')
		case 'I', 'L':
			b.WriteByte('1')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ComputeCodeCommitment computes the SHA-256 hex commitment binding the confirmation code to the device's Ed25519 public key.
func ComputeCodeCommitment(code, devicePubEd25519B64 string) string {
	norm := NormalizeVerificationCode(code)
	sum := sha256.Sum256([]byte("whysignage-pair-v1:" + norm + ":" + strings.TrimSpace(devicePubEd25519B64)))
	return hex.EncodeToString(sum[:])
}

// VerifyCodeCommitment checks a candidate confirmation code against the stored commitment in constant time.
func VerifyCodeCommitment(code, devicePubEd25519B64, expectedHex string) bool {
	computed := ComputeCodeCommitment(code, devicePubEd25519B64)
	exp := strings.ToLower(strings.TrimSpace(expectedHex))
	if len(computed) != len(exp) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(computed), []byte(exp)) == 1
}

// ComputeSAS derives an 8-char (XXXX-XXXX) Short Authentication String from the server and device Ed25519 public keys.
func ComputeSAS(serverPubEd25519B64, devicePubEd25519B64 string) string {
	sum := sha256.Sum256([]byte("whysignage-sas-v1:" + strings.TrimSpace(serverPubEd25519B64) + ":" + strings.TrimSpace(devicePubEd25519B64)))
	out := make([]byte, 8)
	for i := 0; i < 8; i++ {
		out[i] = crockfordAlphabet[sum[i]&0x1F]
	}
	return string(out[0:4]) + "-" + string(out[4:8])
}

// GenerateEnrollmentToken generates a 128-bit URL-safe enrollment token.
func GenerateEnrollmentToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken hashes a bearer/enrollment token with SHA-256 for safe database storage.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

const (
	argonTime    uint32 = 2
	argonMemory  uint32 = 64 * 1024
	argonThreads uint8  = 2
	argonKeyLen  uint32 = 32
)

// HashPassword hashes a plaintext password using Argon2id.
func HashPassword(password string) (string, error) {
	if len(password) < 8 {
		return "", errors.New("password must be at least 8 characters")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf(
		"$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argonMemory,
		argonTime,
		argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// VerifyPassword verifies a plaintext password against a stored Argon2id hash.
func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var mem uint32
	var t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &t, &p); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, t, mem, p, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}
