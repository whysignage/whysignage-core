package pqc

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"strings"
)

const sealedPrefix = "enc:v1:"

// DeriveKEK derives a 32-byte Key Encryption Key from WHYSIGNAGE_KEY_ENCRYPTION_KEY,
// WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE, or fallbackSecret (never logs secret values).
func DeriveKEK(fallbackSecret []byte) [32]byte {
	var raw string
	if p := strings.TrimSpace(os.Getenv("WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE")); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			raw = strings.TrimSpace(string(b))
		}
	}
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("WHYSIGNAGE_KEY_ENCRYPTION_KEY"))
	}
	if raw != "" {
		if len(raw) == 64 {
			if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) == 32 {
				var out [32]byte
				copy(out[:], decoded)
				return out
			}
		}
		if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil && len(decoded) == 32 {
			var out [32]byte
			copy(out[:], decoded)
			return out
		}
		if decoded, err := base64.RawURLEncoding.DecodeString(raw); err == nil && len(decoded) == 32 {
			var out [32]byte
			copy(out[:], decoded)
			return out
		}
		return sha256.Sum256([]byte("whysignage-kek-v2:" + raw))
	}
	h := sha256.New()
	_, _ = h.Write([]byte("whysignage-kek-fallback-v2:"))
	_, _ = h.Write(fallbackSecret)
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// SealSecret encrypts plaintext secret key material using AES-256-GCM.
func SealSecret(kek [32]byte, plaintext []byte) (string, error) {
	if len(plaintext) == 0 {
		return "", errors.New("empty secret")
	}
	block, err := aes.NewCipher(kek[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nonce, nonce, plaintext, []byte("whysignage-pqc-seed-v2"))
	return sealedPrefix + base64.RawURLEncoding.EncodeToString(ct), nil
}

// OpenSecret decrypts an AES-256-GCM sealed secret (with "enc:v1:" prefix).
func OpenSecret(kek [32]byte, encoded string) ([]byte, error) {
	clean := strings.TrimSpace(encoded)
	if !strings.HasPrefix(clean, sealedPrefix) {
		return nil, errors.New("missing enc:v1: sealed prefix")
	}
	raw, err := DecodeStrictBase64URL(strings.TrimPrefix(clean, sealedPrefix))
	if err != nil {
		return nil, errors.New("invalid sealed secret encoding")
	}
	block, err := aes.NewCipher(kek[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize()+gcm.Overhead() {
		return nil, errors.New("sealed secret truncated")
	}
	nonce := raw[:gcm.NonceSize()]
	ct := raw[gcm.NonceSize():]
	return gcm.Open(nil, nonce, ct, []byte("whysignage-pqc-seed-v2"))
}
