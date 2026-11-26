package enterprise

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"testing"
	"time"
)

func signRS256Token(t *testing.T, priv *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	hdrRaw, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": kid})
	clmRaw, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hdrRaw) + "." + base64.RawURLEncoding.EncodeToString(clmRaw)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("rsa sign failed: %v", err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestVerifyIDTokenRS256JWKS(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	jwks, _ := json.Marshal(map[string]any{
		"keys": []map[string]any{
			{
				"kty": "RSA",
				"kid": "key-2026",
				"use": "sig",
				"alg": "RS256",
				"n":   base64.RawURLEncoding.EncodeToString(priv.PublicKey.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(priv.PublicKey.E)).Bytes()),
			},
		},
	})

	now := time.Date(2026, 11, 26, 15, 10, 0, 0, time.UTC)
	validTok := signRS256Token(t, priv, "key-2026", map[string]any{
		"email":  "oidc.jwks@acme.com",
		"name":   "JWKS Verified User",
		"aud":    "whysignage-web",
		"exp":    now.Add(15 * time.Minute).Unix(),
		"groups": []string{"admins"},
	})

	id, err := VerifyIDTokenRS256(validTok, jwks, "whysignage-web", now)
	if err != nil || id.Email != "oidc.jwks@acme.com" || id.Name != "JWKS Verified User" {
		t.Fatalf("VerifyIDTokenRS256 failed: id=%+v err=%v", id, err)
	}

	// Wrong audience rejected
	if _, err := VerifyIDTokenRS256(validTok, jwks, "other-client", now); err == nil {
		t.Fatalf("expected audience mismatch error")
	}

	// Expired token rejected
	if _, err := VerifyIDTokenRS256(validTok, jwks, "whysignage-web", now.Add(30*time.Minute)); err == nil {
		t.Fatalf("expected expired token error")
	}

	// Tampered signature rejected
	tampered := validTok[:len(validTok)-4] + "AAAA"
	if _, err := VerifyIDTokenRS256(tampered, jwks, "whysignage-web", now); err == nil {
		t.Fatalf("expected signature verification failure on tampered token")
	}
}
