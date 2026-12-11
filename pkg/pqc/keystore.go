package pqc

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

const sealedPrefix = "enc:v1:"

func deriveKEKFromRaw(raw string) [32]byte {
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

func isLoopbackHostname(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" {
		return false
	}
	if splitH, _, err := net.SplitHostPort(h); err == nil {
		h = splitH
	}
	h = strings.ToLower(strings.Trim(h, "[]"))
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

// IsProductionEnv reports whether the current process environment represents a production deployment
// where a dedicated WHYSIGNAGE_KEY_ENCRYPTION_KEY is mandatory.
func IsProductionEnv() bool {
	for _, key := range []string{"WHYSIGNAGE_ENV", "APP_ENV", "GO_ENV"} {
		if v := strings.ToLower(strings.TrimSpace(os.Getenv(key))); v != "" {
			if v == "development" || v == "dev" || v == "test" {
				return false
			}
			if v == "production" || v == "prod" {
				return true
			}
		}
	}
	reqPQC := strings.ToLower(strings.TrimSpace(os.Getenv("REQUIRE_PQC_HYBRID")))
	if reqPQC == "1" || reqPQC == "true" || reqPQC == "yes" {
		return true
	}
	if strings.TrimSpace(os.Getenv("TLS_CERT_FILE")) != "" ||
		strings.TrimSpace(os.Getenv("WORKSPACE_POLICY_URL")) != "" {
		return true
	}
	for _, key := range []string{"PUBLIC_BASE_URL", "PUBLIC_ORIGIN"} {
		raw := strings.TrimSpace(os.Getenv(key))
		if raw == "" {
			continue
		}
		if u, err := url.Parse(raw); err == nil && strings.EqualFold(u.Scheme, "https") && u.Host != "" && !isLoopbackHostname(u.Host) {
			return true
		}
	}
	return false
}

// HasConfiguredEnvKEK reports whether WHYSIGNAGE_KEY_ENCRYPTION_KEY or WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE is set.
func HasConfiguredEnvKEK() bool {
	return strings.TrimSpace(os.Getenv("WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE")) != "" ||
		strings.TrimSpace(os.Getenv("WHYSIGNAGE_KEY_ENCRYPTION_KEY")) != ""
}

// LegacyBootstrapKEK returns the historical v2.30-v2.54.2 static fallback KEK strictly for
// read-only migration unsealing of legacy workspaces; it must NEVER be used to seal new keys.
func LegacyBootstrapKEK() [32]byte {
	return sha256.Sum256([]byte("whysignage-kek-fallback-v2:"))
}

// LegacyJWTSecretKEK returns the historical JWT_SECRET-derived KEK strictly for one-time
// migration unsealing when an existing deployment adopts a dedicated WHYSIGNAGE_KEY_ENCRYPTION_KEY.
func LegacyJWTSecretKEK(jwtSecret []byte) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte("whysignage-kek-fallback-v2:"))
	_, _ = h.Write(jwtSecret)
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// ResolveServerKEK resolves the server Key Encryption Key at startup.
// In production, a dedicated WHYSIGNAGE_KEY_ENCRYPTION_KEY (or WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE)
// of at least 32 characters and distinct from JWT_SECRET is mandatory.
// In development, fallback to JWT_SECRET is allowed with source="dev_jwt_fallback".
func ResolveServerKEK(jwtSecret []byte, isProduction bool) (kek [32]byte, source string, err error) {
	var raw string
	if p := strings.TrimSpace(os.Getenv("WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE")); p != "" {
		b, rErr := os.ReadFile(p)
		if rErr != nil {
			return [32]byte{}, "", fmt.Errorf("failed reading WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE %q: %w", p, rErr)
		}
		raw = strings.TrimSpace(string(b))
		if raw == "" {
			return [32]byte{}, "", fmt.Errorf("WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE %q is empty", p)
		}
	}
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("WHYSIGNAGE_KEY_ENCRYPTION_KEY"))
	}
	if raw != "" {
		if len(raw) < 32 || strings.HasPrefix(strings.ToUpper(raw), "CHANGE_ME") {
			return [32]byte{}, "", errors.New("WHYSIGNAGE_KEY_ENCRYPTION_KEY must be at least 32 characters (64 hex chars recommended) and not a CHANGE_ME placeholder")
		}
		if len(jwtSecret) > 0 && subtle.ConstantTimeCompare([]byte(raw), jwtSecret) == 1 {
			return [32]byte{}, "", errors.New("WHYSIGNAGE_KEY_ENCRYPTION_KEY must be distinct from JWT_SECRET")
		}
		return deriveKEKFromRaw(raw), "dedicated_kek", nil
	}
	if isProduction {
		return [32]byte{}, "", errors.New("WHYSIGNAGE_KEY_ENCRYPTION_KEY (or WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE) is required in production; generate one with: openssl rand -hex 32")
	}
	if len(jwtSecret) == 0 {
		return [32]byte{}, "", errors.New("fallback secret required when WHYSIGNAGE_KEY_ENCRYPTION_KEY is unset in development")
	}
	return DeriveKEK(jwtSecret), "dev_jwt_fallback", nil
}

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
		return deriveKEKFromRaw(raw)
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
