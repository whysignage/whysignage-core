package enterprise

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

type jwksDoc struct {
	Keys []jwkKey `json:"keys"`
}

type jwkKey struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Crv string `json:"crv"`
	N   string `json:"n"`
	E   string `json:"e"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

// VerifyIDTokenRS256 verifies an OIDC RS256/ES256 JWT id_token against a JWK Set JSON payload.
func VerifyIDTokenRS256(tokenStr string, jwksJSON []byte, expectedAud string, now time.Time) (SSOIdentity, error) {
	return VerifyIDToken(tokenStr, jwksJSON, expectedAud, "", now)
}

// VerifyIDToken verifies an OIDC RS256 or ES256 JWT id_token against a JWK Set JSON payload, enforcing aud/iss/exp.
func VerifyIDToken(tokenStr string, jwksJSON []byte, expectedAud, expectedIss string, now time.Time) (SSOIdentity, error) {
	parts := strings.Split(strings.TrimSpace(tokenStr), ".")
	if len(parts) != 3 {
		return SSOIdentity{}, errors.New("invalid JWT format")
	}

	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return SSOIdentity{}, errors.New("invalid JWT header encoding")
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return SSOIdentity{}, errors.New("invalid JWT header JSON")
	}

	var doc jwksDoc
	if err := json.Unmarshal(jwksJSON, &doc); err != nil {
		return SSOIdentity{}, fmt.Errorf("invalid JWKS JSON: %w", err)
	}

	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return SSOIdentity{}, errors.New("invalid JWT signature encoding")
	}
	signingInput := []byte(parts[0] + "." + parts[1])
	digest := sha256.Sum256(signingInput)

	switch hdr.Alg {
	case "RS256":
		pubKey, err := selectRSAPublicKey(doc.Keys, hdr.Kid)
		if err != nil {
			return SSOIdentity{}, err
		}
		if err := rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, digest[:], sigBytes); err != nil {
			return SSOIdentity{}, errors.New("id_token RSA signature verification failed")
		}
	case "ES256":
		ecPub, err := selectECPublicKey(doc.Keys, hdr.Kid)
		if err != nil {
			return SSOIdentity{}, err
		}
		if len(sigBytes) != 64 {
			return SSOIdentity{}, errors.New("invalid ES256 signature length")
		}
		r := new(big.Int).SetBytes(sigBytes[:32])
		s := new(big.Int).SetBytes(sigBytes[32:])
		if !ecdsa.Verify(ecPub, digest[:], r, s) {
			return SSOIdentity{}, errors.New("id_token ECDSA signature verification failed")
		}
	default:
		return SSOIdentity{}, fmt.Errorf("unsupported id_token alg: %q", hdr.Alg)
	}

	claimBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return SSOIdentity{}, errors.New("invalid JWT claims encoding")
	}
	var claims struct {
		Email  string   `json:"email"`
		Sub    string   `json:"sub"`
		Name   string   `json:"name"`
		Groups []string `json:"groups"`
		Exp    int64    `json:"exp"`
		Iss    string   `json:"iss"`
		Aud    any      `json:"aud"`
	}
	if err := json.Unmarshal(claimBytes, &claims); err != nil {
		return SSOIdentity{}, errors.New("invalid JWT claims JSON")
	}
	if claims.Exp > 0 && now.UTC().Unix() >= claims.Exp {
		return SSOIdentity{}, errors.New("id_token expired")
	}
	if expIss := strings.TrimSpace(expectedIss); expIss != "" && strings.TrimSpace(claims.Iss) != expIss {
		return SSOIdentity{}, errors.New("id_token issuer mismatch")
	}
	if expectedAud != "" && !matchesAudience(claims.Aud, expectedAud) {
		return SSOIdentity{}, errors.New("id_token audience mismatch")
	}
	email := strings.TrimSpace(claims.Email)
	if email == "" && strings.Contains(claims.Sub, "@") {
		email = strings.TrimSpace(claims.Sub)
	}
	if email == "" {
		return SSOIdentity{}, errors.New("id_token missing email claim")
	}
	name := strings.TrimSpace(claims.Name)
	if name == "" {
		name = strings.Split(email, "@")[0]
	}
	return SSOIdentity{
		Email:  email,
		Name:   name,
		Groups: claims.Groups,
	}, nil
}

func selectRSAPublicKey(keys []jwkKey, kid string) (*rsa.PublicKey, error) {
	for _, k := range keys {
		if !strings.EqualFold(k.Kty, "RSA") {
			continue
		}
		if kid != "" && k.Kid != "" && k.Kid != kid {
			continue
		}
		nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil || len(nBytes) == 0 {
			continue
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil || len(eBytes) == 0 {
			continue
		}
		e := 0
		for _, b := range eBytes {
			e = (e << 8) | int(b)
		}
		if e < 3 {
			continue
		}
		return &rsa.PublicKey{
			N: new(big.Int).SetBytes(nBytes),
			E: e,
		}, nil
	}
	return nil, errors.New("matching RSA JWK not found")
}

func selectECPublicKey(keys []jwkKey, kid string) (*ecdsa.PublicKey, error) {
	for _, k := range keys {
		if !strings.EqualFold(k.Kty, "EC") || (k.Crv != "" && k.Crv != "P-256") {
			continue
		}
		if kid != "" && k.Kid != "" && k.Kid != kid {
			continue
		}
		xb, errX := base64.RawURLEncoding.DecodeString(k.X)
		yb, errY := base64.RawURLEncoding.DecodeString(k.Y)
		if errX != nil || errY != nil || len(xb) == 0 || len(yb) == 0 {
			continue
		}
		return &ecdsa.PublicKey{
			Curve: elliptic.P256(),
			X:     new(big.Int).SetBytes(xb),
			Y:     new(big.Int).SetBytes(yb),
		}, nil
	}
	return nil, errors.New("matching EC P-256 JWK not found")
}

func matchesAudience(aud any, expected string) bool {
	switch v := aud.(type) {
	case string:
		return v == expected
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && s == expected {
				return true
			}
		}
	}
	return false
}
