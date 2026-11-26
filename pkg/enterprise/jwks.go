package enterprise

import (
	"crypto"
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
	N   string `json:"n"`
	E   string `json:"e"`
}

// VerifyIDTokenRS256 verifies an OIDC RS256 JWT id_token against a JWK Set JSON payload.
func VerifyIDTokenRS256(tokenStr string, jwksJSON []byte, expectedAud string, now time.Time) (SSOIdentity, error) {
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
	if hdr.Alg != "RS256" {
		return SSOIdentity{}, fmt.Errorf("unsupported id_token alg: %q", hdr.Alg)
	}

	var doc jwksDoc
	if err := json.Unmarshal(jwksJSON, &doc); err != nil {
		return SSOIdentity{}, fmt.Errorf("invalid JWKS JSON: %w", err)
	}

	pubKey, err := selectRSAPublicKey(doc.Keys, hdr.Kid)
	if err != nil {
		return SSOIdentity{}, err
	}

	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return SSOIdentity{}, errors.New("invalid JWT signature encoding")
	}
	signingInput := []byte(parts[0] + "." + parts[1])
	digest := sha256.Sum256(signingInput)
	if err := rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, digest[:], sigBytes); err != nil {
		return SSOIdentity{}, errors.New("id_token RSA signature verification failed")
	}

	claimBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return SSOIdentity{}, errors.New("invalid JWT claims encoding")
	}
	var claims struct {
		Email  string   `json:"email"`
		Name   string   `json:"name"`
		Groups []string `json:"groups"`
		Exp    int64    `json:"exp"`
		Aud    any      `json:"aud"`
	}
	if err := json.Unmarshal(claimBytes, &claims); err != nil {
		return SSOIdentity{}, errors.New("invalid JWT claims JSON")
	}
	if claims.Exp > 0 && now.UTC().Unix() >= claims.Exp {
		return SSOIdentity{}, errors.New("id_token expired")
	}
	if expectedAud != "" && !matchesAudience(claims.Aud, expectedAud) {
		return SSOIdentity{}, errors.New("id_token audience mismatch")
	}
	if strings.TrimSpace(claims.Email) == "" {
		return SSOIdentity{}, errors.New("id_token missing email claim")
	}
	name := strings.TrimSpace(claims.Name)
	if name == "" {
		name = strings.Split(claims.Email, "@")[0]
	}
	return SSOIdentity{
		Email:  strings.TrimSpace(claims.Email),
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
