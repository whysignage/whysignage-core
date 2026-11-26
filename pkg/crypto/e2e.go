package crypto

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

// DeriveSessionKey derives a 32-byte ChaCha20-Poly1305 key from X25519 ECDH shared secret and HKDF-SHA256.
func DeriveSessionKey(localPriv *ecdh.PrivateKey, remotePub *ecdh.PublicKey, salt []byte, info string) ([]byte, error) {
	if localPriv == nil || remotePub == nil {
		return nil, errors.New("x25519 keys must be non-nil")
	}
	shared, err := localPriv.ECDH(remotePub)
	if err != nil {
		return nil, err
	}
	r := hkdf.New(sha256.New, shared, salt, []byte(info))
	key := make([]byte, chacha20poly1305.KeySize)
	if _, err := io.ReadFull(r, key); err != nil {
		return nil, err
	}
	return key, nil
}

// EncryptEnvelope encrypts plaintext with ChaCha20-Poly1305 and prepends a random 12-byte nonce.
func EncryptEnvelope(key, plaintext, aad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.New(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	sealed := aead.Seal(nonce, nonce, plaintext, aad)
	return sealed, nil
}

// DecryptEnvelope decrypts a ChaCha20-Poly1305 envelope created by EncryptEnvelope.
func DecryptEnvelope(key, ciphertext, aad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.New(key)
	if err != nil {
		return nil, err
	}
	ns := aead.NonceSize()
	if len(ciphertext) < ns+aead.Overhead() {
		return nil, errors.New("ciphertext too short")
	}
	nonce := ciphertext[:ns]
	body := ciphertext[ns:]
	return aead.Open(nil, nonce, body, aad)
}
