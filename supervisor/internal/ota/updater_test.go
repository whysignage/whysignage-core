package ota

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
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

func TestABUpdaterHybridPQCV2AntiDowngradeReplayAndRotation(t *testing.T) {
	kp1, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	bundle1 := kp1.Bundle("srv_ota_k1")

	updater, err := NewABUpdater(t.TempDir(), 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}

	binV2 := []byte("#!/bin/sh\necho hybrid-v2\n")
	envV2, err := protocol.SignOTAManifestHybrid(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-pqc-200",
		Channel:      "stable",
		Version:      "2.0.0",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(binV2),
		SizeBytes:    int64(len(binV2)),
	}, kp1, bundle1.KeyID, 10, nil)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Corrupt 1 bit of ML-DSA-65 signature while keeping Ed25519 signature valid -> MUST REJECT!
	badML := envV2
	envV2Copy := *envV2.EnvelopeV2
	rawMLSig, _ := pqc.DecodeStrictBase64URL(envV2Copy.Signatures.MLDSA65B64u)
	rawMLSig[0] ^= 0x01
	envV2Copy.Signatures.MLDSA65B64u = pqc.EncodeBase64URL(rawMLSig)
	badML.EnvelopeV2 = &envV2Copy
	if _, err := updater.ApplyUpdateHybrid(context.Background(), badML, bundle1, pqc.ProfileHybridV2, binV2, nil); err == nil {
		t.Fatal("SECURITY FAILURE: corrupted ML-DSA-65 OTA signature was accepted")
	}

	// 2. Valid hybrid OTA succeeds and ratchets persistent anti-downgrade pin.
	res, err := updater.ApplyUpdateHybrid(context.Background(), envV2, bundle1, pqc.ProfileHybridV2, binV2, nil)
	if err != nil {
		t.Fatalf("valid hybrid OTA failed: %v", err)
	}
	if res.RolledBack || res.ActiveVersion != "2.0.0" {
		t.Fatalf("unexpected hybrid OTA result: %+v", res)
	}
	st := updater.Status()
	if st.MinCryptoProfile != pqc.ProfileHybridV2 || st.LastAcceptedOTASeq != 10 {
		t.Fatalf("expected ratcheted state hybrid/seq=10, got %+v", st)
	}

	// 3. Replaying the same sequence_number=10 MUST be rejected.
	if _, err := updater.ApplyUpdateHybrid(context.Background(), envV2, bundle1, pqc.ProfileHybridV2, binV2, nil); err == nil {
		t.Fatal("SECURITY FAILURE: replayed OTA sequence_number was accepted")
	}

	// 4. Downgrade attempt with Ed25519-only envelope (even via legacy ApplyUpdate!) MUST be rejected.
	binLegacy := []byte("#!/bin/sh\necho downgrade\n")
	legacyEnv, err := protocol.SignOTAManifest(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-downgrade",
		Channel:      "stable",
		Version:      "2.0.1",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(binLegacy),
		SizeBytes:    int64(len(binLegacy)),
	}, kp1.EdPriv)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := updater.ApplyUpdate(context.Background(), legacyEnv, kp1.EdPub, binLegacy, nil); err == nil {
		t.Fatal("SECURITY FAILURE: Ed25519-only OTA downgrade was accepted after PQC ratchet")
	}

	// 5. Key rotation cert rotates trust to kp2 and applies v2.1.0 cleanly.
	kp2, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	bundle2 := kp2.Bundle("srv_ota_k2")
	rotCert, err := pqc.SignKeyRotationCert(kp1, bundle1.KeyID, bundle2, 11, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	binV21 := []byte("#!/bin/sh\necho hybrid-v2.1\n")
	envV21, err := protocol.SignOTAManifestHybrid(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-pqc-210",
		Channel:      "stable",
		Version:      "2.1.0",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(binV21),
		SizeBytes:    int64(len(binV21)),
	}, kp2, bundle2.KeyID, 1, rotCert)
	if err != nil {
		t.Fatal(err)
	}
	res2, err := updater.ApplyUpdateHybrid(context.Background(), envV21, bundle1, pqc.ProfileHybridV2, binV21, nil)
	if err != nil {
		t.Fatalf("hybrid OTA after key rotation failed: %v", err)
	}
	if res2.ActiveVersion != "2.1.0" || updater.Status().PinnedServerKeyID != "srv_ota_k2" {
		t.Fatalf("unexpected post-rotation state: res=%+v state=%+v", res2, updater.Status())
	}
}
