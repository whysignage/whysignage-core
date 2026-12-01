package storage

import (
	"bytes"
	"context"
	"os"
	"testing"
)

func TestLocalCASPutDeduplicateVerifyAndQuarantine(t *testing.T) {
	ctx := context.Background()
	cas, err := NewLocalCAS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	payload := []byte("whysignage-sample-video-bytes")
	meta1, err := cas.Put(ctx, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	meta2, err := cas.Put(ctx, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	if meta1.SHA256 != meta2.SHA256 || meta1.Path != meta2.Path {
		t.Fatalf("expected deduplication, got %+v vs %+v", meta1, meta2)
	}

	ok, err := cas.Verify(ctx, meta1.SHA256)
	if err != nil || !ok {
		t.Fatalf("expected clean verification, got ok=%v err=%v", ok, err)
	}

	// Simulate physical disk tampering on the player/server
	if err := os.Chmod(meta1.Path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(meta1.Path, []byte("evil-tampered-media"), 0o600); err != nil {
		t.Fatal(err)
	}

	ok, err = cas.Verify(ctx, meta1.SHA256)
	if err != nil || ok {
		t.Fatalf("expected tamper detection false, got ok=%v err=%v", ok, err)
	}

	qPath, err := cas.Quarantine(ctx, meta1.SHA256, "tamper_detected")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(qPath); err != nil {
		t.Fatalf("expected quarantined file at %s: %v", qPath, err)
	}
	if _, err := cas.Stat(ctx, meta1.SHA256); err != ErrBlobNotFound {
		t.Fatalf("expected ErrBlobNotFound after quarantine, got %v", err)
	}
}
