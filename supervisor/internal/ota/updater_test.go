package ota

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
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

	// 4b. Local attacker supplies their own Ed25519 + ML-DSA-65 keys & self-signed hybrid envelope -> MUST REJECT!
	kpEvil, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	bundleEvil := kpEvil.Bundle("evil_k1")
	binEvil := []byte("#!/bin/sh\necho pwned\n")
	envEvil, err := protocol.SignOTAManifestHybrid(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-evil-1",
		Channel:      "stable",
		Version:      "9.9.9",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(binEvil),
		SizeBytes:    int64(len(binEvil)),
	}, kpEvil, bundleEvil.KeyID, 99, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := updater.ApplyUpdateHybrid(context.Background(), envEvil, bundleEvil, pqc.ProfileHybridV2, binEvil, nil); !errors.Is(err, ErrPinnedKeyMismatch) {
		t.Fatalf("SECURITY FAILURE: expected ErrPinnedKeyMismatch on attacker-supplied keys, got %v", err)
	}

	// 4c. Local attacker also attaches a self-signed KeyRotationCert (NOT signed by persisted kp1) -> MUST REJECT!
	kpEvil2, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	bundleEvil2 := kpEvil2.Bundle("evil_k2")
	evilRotCert, err := pqc.SignKeyRotationCert(kpEvil, bundleEvil.KeyID, bundleEvil2, 100, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	envEvil2, err := protocol.SignOTAManifestHybrid(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-evil-2",
		Channel:      "stable",
		Version:      "9.9.10",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(binEvil),
		SizeBytes:    int64(len(binEvil)),
	}, kpEvil2, bundleEvil2.KeyID, 1, evilRotCert)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := updater.ApplyUpdateHybrid(context.Background(), envEvil2, bundleEvil, pqc.ProfileHybridV2, binEvil, nil); err == nil {
		t.Fatal("SECURITY FAILURE: self-signed attacker KeyRotationCert bypassed Supervisor pin")
	}

	// 5. Key rotation cert (Case A: caller passes pre-rotation bundle1) rotates trust to kp2 and applies v2.1.0 cleanly.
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
		t.Fatalf("hybrid OTA after key rotation (Case A) failed: %v", err)
	}
	if res2.ActiveVersion != "2.1.0" || updater.Status().PinnedServerKeyID != "srv_ota_k2" {
		t.Fatalf("unexpected post-rotation state: res=%+v state=%+v", res2, updater.Status())
	}

	// 6. Key rotation cert (Case B: player already rotated its identity to bundle3 and passes bundle3 + rotCert signed by kp2) -> MUST SUCCEED!
	kp3, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	bundle3 := kp3.Bundle("srv_ota_k3")
	rotCert23, err := pqc.SignKeyRotationCert(kp2, bundle2.KeyID, bundle3, 2, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	binV22 := []byte("#!/bin/sh\necho hybrid-v2.2\n")
	envV22, err := protocol.SignOTAManifestHybrid(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-pqc-220",
		Channel:      "stable",
		Version:      "2.2.0",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(binV22),
		SizeBytes:    int64(len(binV22)),
	}, kp3, bundle3.KeyID, 1, rotCert23)
	if err != nil {
		t.Fatal(err)
	}
	res3, err := updater.ApplyUpdateHybrid(context.Background(), envV22, bundle3, pqc.ProfileHybridV2, binV22, nil)
	if err != nil {
		t.Fatalf("hybrid OTA after key rotation (Case B) failed: %v", err)
	}
	if res3.ActiveVersion != "2.2.0" || updater.Status().PinnedServerKeyID != "srv_ota_k3" {
		t.Fatalf("unexpected post-rotation Case B state: res=%+v state=%+v", res3, updater.Status())
	}
}

func TestABUpdaterV2545Ed25519ToHybridUpgradeRequiresServerSignedKeyBinding(t *testing.T) {
	kp1, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	bundle1 := kp1.Bundle("srv_v2545_k1")

	updater, err := NewABUpdater(t.TempDir(), 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	// Seed Supervisor with a legacy Ed25519-only pin (simulating prior v1 OTA or legacy v1 provisioning).
	if err := updater.PinServerIdentity(pqc.PublicBundle{Ed25519PubB64u: bundle1.Ed25519PubB64u}); err != nil {
		t.Fatalf("PinServerIdentity: %v", err)
	}

	binV2 := []byte("#!/bin/sh\necho hybrid-v2545\n")
	envV2, err := protocol.SignOTAManifestHybrid(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-v2545-1",
		Channel:      "stable",
		Version:      "2.54.5",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(binV2),
		SizeBytes:    int64(len(binV2)),
	}, kp1, bundle1.KeyID, 1, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Attack 1: Stripped HybridKeyBindingCert -> MUST REJECT even with matching Ed25519 & genuine ML-DSA key!
	envStripped := envV2
	envStripped.HybridKeyBindingCert = nil
	if _, err := updater.ApplyUpdateHybrid(context.Background(), envStripped, bundle1, pqc.ProfileHybridV2, binV2, nil); !errors.Is(err, ErrPinnedKeyMismatch) {
		t.Fatalf("SECURITY FAILURE: expected ErrPinnedKeyMismatch when HybridKeyBindingCert is missing, got %v", err)
	}
	if updater.Status().PinnedServerMLDSA65B64 != "" {
		t.Fatalf("SECURITY FAILURE: ML-DSA pin mutated on rejected unattested upgrade: %+v", updater.Status())
	}

	// Attack 2: Local attacker captures genuine server EnvelopeV2 (valid kp1 Ed25519 signature!),
	// swaps ONLY the ML-DSA-65 signature with attacker's own ML-DSA-65 private key over the identical
	// canonical transcript, and supplies attacker's ML-DSA-65 public key -> MUST REJECT (prevents DoS pin poisoning)!
	kpAttacker, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	swappedEnv := envV2
	envV2Copy := *envV2.EnvelopeV2
	rawPayload, err := pqc.DecodeStrictBase64URL(envV2Copy.PayloadB64u)
	if err != nil {
		t.Fatal(err)
	}
	signingInput, err := pqc.BuildSigningInput(&envV2Copy, rawPayload)
	if err != nil {
		t.Fatal(err)
	}
	var evilMLSig [pqc.MLDSA65SigSize]byte
	if err := mldsa65.SignTo(kpAttacker.MLDSAPriv, signingInput, []byte(pqc.DomainOTAV2), false, evilMLSig[:]); err != nil {
		t.Fatal(err)
	}
	envV2Copy.Signatures.MLDSA65B64u = pqc.EncodeBase64URL(evilMLSig[:])
	swappedEnv.EnvelopeV2 = &envV2Copy
	// Even with a forged binding cert signed by attacker's key, Ed25519 pin mismatch rejects it.
	forgedBind, _ := pqc.SignHybridKeyBindingCert(kpAttacker, bundle1.KeyID, 1, time.Now().UTC())
	swappedEnv.HybridKeyBindingCert = forgedBind
	attackerHybridBundle := pqc.PublicBundle{
		KeyID:          bundle1.KeyID,
		Ed25519PubB64u: bundle1.Ed25519PubB64u,
		MLDSA65PubB64u: pqc.EncodeBase64URL(kpAttacker.MLDSAPub.Bytes()),
	}
	if _, err := updater.ApplyUpdateHybrid(context.Background(), swappedEnv, attackerHybridBundle, pqc.ProfileHybridV2, binV2, nil); !errors.Is(err, ErrPinnedKeyMismatch) {
		t.Fatalf("SECURITY FAILURE: expected ErrPinnedKeyMismatch on ML-DSA signature swap attack, got %v", err)
	}
	if updater.Status().PinnedServerMLDSA65B64 != "" {
		t.Fatalf("SECURITY FAILURE: attacker ML-DSA key was pinned: %+v", updater.Status())
	}

	// Legitimate upgrade: genuine server-signed HybridKeyBindingCert upgrades Ed25519-only pin to full Hybrid v2!
	res, err := updater.ApplyUpdateHybrid(context.Background(), envV2, bundle1, pqc.ProfileHybridV2, binV2, nil)
	if err != nil {
		t.Fatalf("legitimate attested Ed25519->Hybrid upgrade failed: %v", err)
	}
	if res.ActiveVersion != "2.54.5" || updater.Status().PinnedServerMLDSA65B64 != bundle1.MLDSA65PubB64u || updater.Status().PinnedServerKeyID != bundle1.KeyID {
		t.Fatalf("unexpected upgraded pin state: res=%+v state=%+v", res, updater.Status())
	}

	// Legitimate direct rotation from Ed25519-only pin (kp1 -> kp2 via KeyRotationCert carrying OldPublicKey).
	updater2, err := NewABUpdater(t.TempDir(), 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if err := updater2.PinServerIdentity(pqc.PublicBundle{Ed25519PubB64u: bundle1.Ed25519PubB64u}); err != nil {
		t.Fatal(err)
	}
	kp2, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	bundle2 := kp2.Bundle("srv_v2545_k2")
	rotCert, err := pqc.SignKeyRotationCert(kp1, bundle1.KeyID, bundle2, 2, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	envRot, err := protocol.SignOTAManifestHybrid(protocol.OTAReleaseManifest{
		ReleaseID:    "rel-v2545-rot",
		Channel:      "stable",
		Version:      "2.54.6",
		OSType:       "linux",
		Arch:         "amd64",
		BinarySHA256: wscrypto.SHA256Bytes(binV2),
		SizeBytes:    int64(len(binV2)),
	}, kp2, bundle2.KeyID, 1, rotCert)
	if err != nil {
		t.Fatal(err)
	}
	resRot, err := updater2.ApplyUpdateHybrid(context.Background(), envRot, bundle2, pqc.ProfileHybridV2, binV2, nil)
	if err != nil {
		t.Fatalf("direct Ed25519-only -> rotated Hybrid v2 upgrade failed: %v", err)
	}
	if resRot.ActiveVersion != "2.54.6" || updater2.Status().PinnedServerKeyID != bundle2.KeyID || updater2.Status().PinnedServerMLDSA65B64 != bundle2.MLDSA65PubB64u {
		t.Fatalf("unexpected direct rotation state: res=%+v state=%+v", resRot, updater2.Status())
	}
}
