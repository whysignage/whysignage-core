package crypto

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
)

// HashKioskPassword returns a salted SHA-256 hash formatted as "sha256$<saltHex>$<digestHex>".
func HashKioskPassword(password string) (string, error) {
	if password == "" {
		return "", errors.New("kiosk password cannot be empty")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	saltHex := hex.EncodeToString(salt)
	sum := sha256.Sum256([]byte(saltHex + ":" + password))
	return "sha256$" + saltHex + "$" + hex.EncodeToString(sum[:]), nil
}

// VerifyKioskPassword verifies a plaintext password against a stored "sha256$<saltHex>$<digestHex>" hash.
func VerifyKioskPassword(password, storedHash string) bool {
	parts := strings.Split(strings.TrimSpace(storedHash), "$")
	if len(parts) != 3 || parts[0] != "sha256" || len(parts[1]) < 16 || len(parts[2]) != 64 {
		return false
	}
	sum := sha256.Sum256([]byte(parts[1] + ":" + password))
	expectedHex := hex.EncodeToString(sum[:])
	actualHex := strings.ToLower(parts[2])
	return subtle.ConstantTimeCompare([]byte(expectedHex), []byte(actualHex)) == 1
}
