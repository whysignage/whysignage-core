package enterprise

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
)

// LicenseClaims describes an Open-Core commercial entitlement payload.
type LicenseClaims struct {
	LicenseID    string   `json:"license_id"`
	OrgName      string   `json:"org_name"`
	Tier         string   `json:"tier"` // community, pro, enterprise
	Features     []string `json:"features"`
	MaxDevices   int      `json:"max_devices"`
	MaxTenants   int      `json:"max_tenants"`
	ExpiresAtUTC string   `json:"expires_at_utc"`
}

// SignedLicense wraps canonical JSON claims with an Ed25519 signature.
type SignedLicense struct {
	ClaimsB64    string `json:"claims_b64"`
	SignatureB64 string `json:"signature_b64"`
}

// SignLicense serializes claims and signs them using the vendor Ed25519 private key.
func SignLicense(claims LicenseClaims, priv ed25519.PrivateKey) (SignedLicense, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return SignedLicense{}, errors.New("invalid ed25519 private key")
	}
	raw, err := json.Marshal(claims)
	if err != nil {
		return SignedLicense{}, err
	}
	sig := wscrypto.SignEd25519(priv, raw)
	return SignedLicense{
		ClaimsB64:    wscrypto.EncodeBase64(raw),
		SignatureB64: wscrypto.EncodeBase64(sig),
	}, nil
}

// VerifyLicense validates signature and expiration timestamp.
func VerifyLicense(signed SignedLicense, pub ed25519.PublicKey, now time.Time) (LicenseClaims, error) {
	if len(pub) != ed25519.PublicKeySize {
		return LicenseClaims{}, errors.New("invalid ed25519 public key")
	}
	raw, err := wscrypto.DecodeBase64(signed.ClaimsB64)
	if err != nil {
		return LicenseClaims{}, errors.New("invalid license claims encoding")
	}
	sig, err := wscrypto.DecodeBase64(signed.SignatureB64)
	if err != nil {
		return LicenseClaims{}, errors.New("invalid license signature encoding")
	}
	if !wscrypto.VerifyEd25519(pub, raw, sig) {
		return LicenseClaims{}, errors.New("license signature verification failed")
	}
	var claims LicenseClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return LicenseClaims{}, err
	}
	if claims.ExpiresAtUTC != "" {
		exp, err := time.Parse(time.RFC3339, claims.ExpiresAtUTC)
		if err != nil {
			return LicenseClaims{}, errors.New("invalid license expires_at_utc")
		}
		if now.UTC().After(exp) {
			return LicenseClaims{}, errors.New("enterprise license expired")
		}
	}
	return claims, nil
}
