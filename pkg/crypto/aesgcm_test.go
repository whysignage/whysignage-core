package crypto

import (
	"bytes"
	"testing"
)

func TestAES256GCMVaultRoundtripAndTamper(t *testing.T) {
	key := bytes.Repeat([]byte{0x42}, 32)
	aad := []byte("ws-1:proxy-1")
	secret := []byte("Bearer super-secret-grafana-token")

	sealed, err := EncryptAES256GCM(key, secret, aad)
	if err != nil {
		t.Fatalf("EncryptAES256GCM failed: %v", err)
	}
	plain, err := DecryptAES256GCM(key, sealed, aad)
	if err != nil {
		t.Fatalf("DecryptAES256GCM failed: %v", err)
	}
	if !bytes.Equal(plain, secret) {
		t.Fatalf("roundtrip mismatch: got %q", plain)
	}

	if _, err := DecryptAES256GCM(key, sealed, []byte("ws-2:proxy-1")); err == nil {
		t.Fatalf("expected error on mismatched AAD")
	}

	tampered := append([]byte(nil), sealed...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := DecryptAES256GCM(key, tampered, aad); err == nil {
		t.Fatalf("expected error on tampered ciphertext")
	}
}
