// SPDX-License-Identifier: AGPL-3.0-or-later

package workers

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
)

func deriveVaultKey(secret []byte) []byte {
	h := sha256.Sum256(secret)
	return h[:]
}

// EncryptVaultSecret seals credentials using authenticated encryption bound to workspaceID and sourceID.
func EncryptVaultSecret(secret []byte, workspaceID, sourceID, plaintext string) (string, error) {
	if strings.TrimSpace(plaintext) == "" {
		return "", nil
	}
	if len(secret) == 0 {
		return "", errors.New("vault encryption key unavailable")
	}
	aad := []byte(workspaceID + ":" + sourceID)
	sealed, err := wscrypto.EncryptEnvelope(deriveVaultKey(secret), []byte(plaintext), aad)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptVaultSecret unseals credentials stored by EncryptVaultSecret.
func DecryptVaultSecret(secret []byte, workspaceID, sourceID, encoded string) (string, error) {
	if strings.TrimSpace(encoded) == "" {
		return "", nil
	}
	if len(secret) == 0 {
		return "", errors.New("vault decryption key unavailable")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	aad := []byte(workspaceID + ":" + sourceID)
	plain, err := wscrypto.DecryptEnvelope(deriveVaultKey(secret), raw, aad)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// EncryptAESVaultSecret seals sensitive tokens using AES-256-GCM bound to workspaceID and resourceID.
func EncryptAESVaultSecret(secret []byte, workspaceID, resourceID, plaintext string) (string, error) {
	if strings.TrimSpace(plaintext) == "" {
		return "", nil
	}
	if len(secret) == 0 {
		return "", errors.New("aes vault encryption key unavailable")
	}
	aad := []byte(workspaceID + ":" + resourceID)
	sealed, err := wscrypto.EncryptAES256GCM(deriveVaultKey(secret), []byte(plaintext), aad)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptAESVaultSecret unseals credentials stored by EncryptAESVaultSecret.
func DecryptAESVaultSecret(secret []byte, workspaceID, resourceID, encoded string) (string, error) {
	if strings.TrimSpace(encoded) == "" {
		return "", nil
	}
	if len(secret) == 0 {
		return "", errors.New("aes vault decryption key unavailable")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	aad := []byte(workspaceID + ":" + resourceID)
	plain, err := wscrypto.DecryptAES256GCM(deriveVaultKey(secret), raw, aad)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
