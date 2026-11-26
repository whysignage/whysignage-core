package triggers

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrInvalidSignature is returned when HMAC-SHA256 verification fails.
	ErrInvalidSignature = errors.New("invalid hmac signature")
	// ErrExpiredTimestamp is returned when request timestamp skew exceeds allowed window.
	ErrExpiredTimestamp = errors.New("expired webhook timestamp")
	// ErrMissingNonce is returned when X-WhySignage-Nonce is missing.
	ErrMissingNonce = errors.New("missing replay protection nonce")
)

// SignPayload computes a hex-encoded HMAC-SHA256 signature over "<timestamp>.<nonce>.<body>".
func SignPayload(secret, timestampStr, nonce string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestampStr))
	mac.Write([]byte("."))
	mac.Write([]byte(nonce))
	mac.Write([]byte("."))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifySignedWebhook validates timestamp freshness, nonce presence, and constant-time HMAC-SHA256 signature.
func VerifySignedWebhook(secret, timestampStr, nonce, signatureHeader string, body []byte, now time.Time, maxSkew time.Duration) error {
	if strings.TrimSpace(secret) == "" {
		return ErrInvalidSignature
	}
	nonce = strings.TrimSpace(nonce)
	if nonce == "" {
		return ErrMissingNonce
	}
	if maxSkew <= 0 {
		maxSkew = 5 * time.Minute
	}

	tsSec, err := strconv.ParseInt(strings.TrimSpace(timestampStr), 10, 64)
	if err != nil {
		return ErrExpiredTimestamp
	}
	tsTime := time.Unix(tsSec, 0).UTC()
	diff := now.UTC().Sub(tsTime)
	if diff < 0 {
		diff = -diff
	}
	if diff > maxSkew {
		return ErrExpiredTimestamp
	}

	sigHex := strings.TrimSpace(signatureHeader)
	sigHex = strings.TrimPrefix(strings.ToLower(sigHex), "sha256=")
	gotBytes, err := hex.DecodeString(sigHex)
	if err != nil || len(gotBytes) != sha256.Size {
		return ErrInvalidSignature
	}

	expectedHex := SignPayload(secret, strings.TrimSpace(timestampStr), nonce, body)
	expectedBytes, _ := hex.DecodeString(expectedHex)
	if !hmac.Equal(gotBytes, expectedBytes) {
		return ErrInvalidSignature
	}
	return nil
}
