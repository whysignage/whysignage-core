package crypto

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// BuildDeviceRequestMessage builds the canonical payload signed by devices on authenticated HTTP/WS requests.
func BuildDeviceRequestMessage(method, path string, timestamp int64, body []byte) []byte {
	canonical := fmt.Sprintf("%s\n%s\n%d\n%s",
		strings.ToUpper(strings.TrimSpace(method)),
		path,
		timestamp,
		SHA256Bytes(body),
	)
	return []byte(canonical)
}

// SignDeviceRequest signs an HTTP/WS device request with its Ed25519 private key.
func SignDeviceRequest(priv ed25519.PrivateKey, method, path string, timestamp int64, body []byte) string {
	msg := BuildDeviceRequestMessage(method, path, timestamp, body)
	return EncodeBase64(SignEd25519(priv, msg))
}

// VerifyDeviceRequest verifies a device's Ed25519 request signature and replay timestamp window.
func VerifyDeviceRequest(pub ed25519.PublicKey, method, path string, timestamp int64, body []byte, sigB64 string, maxSkew time.Duration) error {
	now := time.Now().Unix()
	skew := int64(maxSkew.Seconds())
	if skew <= 0 {
		skew = 300
	}
	diff := now - timestamp
	if diff < -skew || diff > skew {
		return errors.New("request timestamp outside allowed clock skew")
	}
	sig, err := DecodeBase64(sigB64)
	if err != nil {
		return errors.New("invalid signature encoding")
	}
	msg := BuildDeviceRequestMessage(method, path, timestamp, body)
	if !VerifyEd25519(pub, msg, sig) {
		return errors.New("invalid ed25519 device request signature")
	}
	return nil
}

// ParseTimestampHeader parses a Unix seconds timestamp header.
func ParseTimestampHeader(raw string) (int64, error) {
	return strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
}
