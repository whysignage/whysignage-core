package ota

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func TestABUpdaterUpgradeAndAutomaticRollback(t *testing.T) {
	pub, priv, err := wscrypto.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}
	otherPub, _, _ := wscrypto.GenerateEd25519KeyPair()

	root := t.TempDir()
	updater, err := NewABUpdater(root, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}

	binV2 := []byte("#!/bin/sh\necho v2\n")
	shaV2 := wscrypto.SHA256Bytes(binV2)
	envV2, err := protocol.SignOTAManifest(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-2",
		Channel:      "stable",
		Version:      "0.2.0",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: shaV2,
		SizeBytes:    int64(len(binV2)),
	}, priv)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Forged server key must be rejected
	if _, err := updater.ApplyUpdate(context.Background(), envV2, otherPub, binV2, nil); err == nil {
		t.Fatal("expected forged key rejection")
	}

	// 2. Corrupted binary bytes must be rejected
	if _, err := updater.ApplyUpdate(context.Background(), envV2, pub, []byte("corrupted"), nil); err == nil {
		t.Fatal("expected sha256 mismatch rejection")
	}

	// 3. Valid update moves active slot from slot_a -> slot_b
	res, err := updater.ApplyUpdate(context.Background(), envV2, pub, binV2, func(ctx context.Context, binPath string) error {
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected apply error: %v", err)
	}
	if res.RolledBack || res.ActiveSlot != "slot_b" || res.ActiveVersion != "0.2.0" {
		t.Fatalf("unexpected apply result: %+v", res)
	}
	cur, err := updater.CurrentBinary()
	if err != nil || filepath.Base(filepath.Dir(cur)) != "slot_b" {
		t.Fatalf("expected symlink pointing to slot_b, got %q (err=%v)", cur, err)
	}

	// 4. Failing health check (v3) must automatically roll back from slot_a back to slot_b (v0.2.0)
	binV3 := []byte("#!/bin/sh\nexit 1\n")
	envV3, _ := protocol.SignOTAManifest(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-3",
		Channel:      "stable",
		Version:      "0.3.0",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(binV3),
		SizeBytes:    int64(len(binV3)),
	}, priv)

	rbRes, err := updater.ApplyUpdate(context.Background(), envV3, pub, binV3, func(ctx context.Context, binPath string) error {
		return errors.New("binary crashed within 30s boot window")
	})
	if err != nil {
		t.Fatalf("expected clean rollback result, got err: %v", err)
	}
	if !rbRes.RolledBack || rbRes.ActiveSlot != "slot_b" || rbRes.ActiveVersion != "0.2.0" {
		t.Fatalf("expected rollback to slot_b v0.2.0, got %+v", rbRes)
	}
	curAfter, _ := updater.CurrentBinary()
	if filepath.Base(filepath.Dir(curAfter)) != "slot_b" {
		t.Fatalf("expected symlink rolled back to slot_b, got %q", curAfter)
	}
}
