package ota

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
)

// State tracks the current A/B slot, active version, rollback history, and PQC v2 anti-downgrade/anti-replay pins.
type State struct {
	ActiveSlot             string `json:"active_slot"` // "slot_a" or "slot_b"
	ActiveVersion          string `json:"active_version"`
	PreviousSlot           string `json:"previous_slot,omitempty"`
	LastUpdated            string `json:"last_updated_utc"`
	LastRollback           string `json:"last_rollback_reason,omitempty"`
	MinCryptoProfile       string `json:"min_crypto_profile,omitempty"`
	LastAcceptedOTASeq     uint64 `json:"last_accepted_ota_seq,omitempty"`
	PinnedServerKeyID      string `json:"pinned_server_key_id,omitempty"`
	PinnedServerEd25519B64 string `json:"pinned_server_ed25519_b64u,omitempty"`
	PinnedServerMLDSA65B64 string `json:"pinned_server_mldsa65_b64u,omitempty"`
}

func requirePQCHybridEnv() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("REQUIRE_PQC_HYBRID")))
	return v == "1" || v == "true" || v == "yes"
}

// ApplyResult reports the outcome of an A/B OTA update attempt.
type ApplyResult struct {
	ActiveSlot    string `json:"active_slot"`
	ActiveVersion string `json:"active_version"`
	RolledBack    bool   `json:"rolled_back"`
	Message       string `json:"message"`
}

// ABUpdater applies Ed25519-signed atomic A/B updates with 30s health-check automatic rollback.
type ABUpdater struct {
	root        string
	bootTimeout time.Duration
	mu          sync.Mutex
}

// NewABUpdater initializes an A/B OTA updater rooted at root.
func NewABUpdater(root string, bootTimeout time.Duration) (*ABUpdater, error) {
	if bootTimeout <= 0 {
		bootTimeout = 30 * time.Second
	}
	u := &ABUpdater{
		root:        root,
		bootTimeout: bootTimeout,
	}
	if err := os.MkdirAll(filepath.Join(root, "slots"), 0o755); err != nil {
		return nil, err
	}
	return u, nil
}

func (u *ABUpdater) statePath() string {
	return filepath.Join(u.root, "ota_state.json")
}

func (u *ABUpdater) currentLinkPath() string {
	return filepath.Join(u.root, "current")
}

func (u *ABUpdater) slotBinPath(slot string) string {
	name := "whysignage-player"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(u.root, "slots", slot, name)
}

// Status returns the persisted OTA A/B state (defaulting to slot_a if never updated).
func (u *ABUpdater) Status() State {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.readStateLocked()
}

func (u *ABUpdater) readStateLocked() State {
	raw, err := os.ReadFile(u.statePath())
	if err != nil {
		return State{ActiveSlot: "slot_a", ActiveVersion: "0.1.0"}
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil || (st.ActiveSlot != "slot_a" && st.ActiveSlot != "slot_b") {
		return State{ActiveSlot: "slot_a", ActiveVersion: "0.1.0"}
	}
	return st
}

func (u *ABUpdater) writeStateLocked(st State) error {
	st.LastUpdated = time.Now().UTC().Format(time.RFC3339)
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(u.statePath(), raw, 0o644)
}

func (u *ABUpdater) atomicSwapSymlink(targetSlot string) error {
	targetPath := u.slotBinPath(targetSlot)
	tmpLink := filepath.Join(u.root, fmt.Sprintf(".current.tmp.%d", time.Now().UnixNano()))
	_ = os.Remove(tmpLink)
	if runtime.GOOS != "windows" {
		if err := os.Symlink(targetPath, tmpLink); err == nil {
			if rErr := os.Rename(tmpLink, u.currentLinkPath()); rErr == nil {
				return nil
			}
		}
	}
	_ = os.Remove(tmpLink)
	src, err := os.Open(targetPath)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(tmpLink, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		_ = os.Remove(tmpLink)
		return err
	}
	_ = dst.Close()
	_ = os.Remove(u.currentLinkPath())
	return os.Rename(tmpLink, u.currentLinkPath())
}

// ApplyUpdate verifies signature & SHA-256, writes to the inactive slot, swaps atomically,
// and rolls back automatically if healthCheck fails or exceeds bootTimeout.
// Delegates to ApplyUpdateHybrid so any persisted PQC v2 pin or REQUIRE_PQC_HYBRID=true
// continues to block Ed25519-only downgrade attempts.
func (u *ABUpdater) ApplyUpdate(
	ctx context.Context,
	env protocol.SignedOTAEnvelope,
	pinnedServerPub ed25519.PublicKey,
	binaryBytes []byte,
	healthCheck func(ctx context.Context, binPath string) error,
) (ApplyResult, error) {
	bundle := pqc.PublicBundle{}
	if len(pinnedServerPub) == ed25519.PublicKeySize {
		bundle.Ed25519PubB64u = pqc.EncodeBase64URL(pinnedServerPub)
	}
	return u.ApplyUpdateHybrid(ctx, env, bundle, "", binaryBytes, healthCheck)
}

// ApplyUpdateHybrid verifies a PQC v2 hybrid (Ed25519 AND ML-DSA-65) or legacy Ed25519 OTA envelope
// with persistent anti-downgrade ratcheting, monotonic sequence anti-replay, and zero-downtime key rotation,
// then stages to the inactive A/B slot with automatic health-check rollback.
func (u *ABUpdater) ApplyUpdateHybrid(
	ctx context.Context,
	env protocol.SignedOTAEnvelope,
	pinnedBundle pqc.PublicBundle,
	minCryptoProfile string,
	binaryBytes []byte,
	healthCheck func(ctx context.Context, binPath string) error,
) (ApplyResult, error) {
	u.mu.Lock()
	defer u.mu.Unlock()

	st := u.readStateLocked()

	// Merge caller-supplied pinned bundle with persisted PQC v2 pins (preventing local downgrade omission).
	effectiveBundle := pinnedBundle
	if strings.TrimSpace(effectiveBundle.Ed25519PubB64u) == "" && st.PinnedServerEd25519B64 != "" {
		effectiveBundle.Ed25519PubB64u = st.PinnedServerEd25519B64
	}
	if strings.TrimSpace(effectiveBundle.MLDSA65PubB64u) == "" && st.PinnedServerMLDSA65B64 != "" {
		effectiveBundle.MLDSA65PubB64u = st.PinnedServerMLDSA65B64
	}
	if strings.TrimSpace(effectiveBundle.KeyID) == "" && st.PinnedServerKeyID != "" {
		effectiveBundle.KeyID = st.PinnedServerKeyID
	}

	effectiveMinProfile := strings.TrimSpace(minCryptoProfile)
	if pqc.ProfileRank(st.MinCryptoProfile) > pqc.ProfileRank(effectiveMinProfile) {
		effectiveMinProfile = st.MinCryptoProfile
	}
	if strings.TrimSpace(effectiveBundle.MLDSA65PubB64u) != "" || requirePQCHybridEnv() {
		effectiveMinProfile = pqc.ProfileHybridV2
	}
	if effectiveMinProfile == "" {
		effectiveMinProfile = pqc.ProfileEd25519V1
	}

	lastAcceptedSeq := st.LastAcceptedOTASeq
	if env.KeyRotationCert != nil && strings.TrimSpace(effectiveBundle.MLDSA65PubB64u) != "" {
		rotPayload, rotErr := pqc.VerifyKeyRotationCert(env.KeyRotationCert, effectiveBundle, pqc.VerifyOptions{
			MinCryptoProfile: pqc.ProfileHybridV2,
			SkipReplayCheck:  true,
		})
		if rotErr != nil {
			return ApplyResult{}, fmt.Errorf("ota key rotation cert rejected: %w", rotErr)
		}
		if rotPayload.NewPublicKey.KeyID != effectiveBundle.KeyID {
			lastAcceptedSeq = 0
		}
		effectiveBundle = rotPayload.NewPublicKey
	}

	var manifest *protocol.OTAReleaseManifest
	var err error
	verifiedHybridV2 := false
	if strings.TrimSpace(effectiveBundle.MLDSA65PubB64u) != "" ||
		pqc.ProfileRank(effectiveMinProfile) >= pqc.ProfileRank(pqc.ProfileHybridV2) {
		if strings.TrimSpace(effectiveBundle.MLDSA65PubB64u) == "" {
			return ApplyResult{}, fmt.Errorf("ota signature rejected: %w (missing pinned server ML-DSA-65 public key)", pqc.ErrDowngradeRejected)
		}
		manifest, err = protocol.VerifyOTAManifestHybrid(env, effectiveBundle, pqc.VerifyOptions{
			MinCryptoProfile: pqc.ProfileHybridV2,
			LastAcceptedSeq:  lastAcceptedSeq,
		})
		if err != nil {
			return ApplyResult{}, fmt.Errorf("ota hybrid pqc signature rejected: %w", err)
		}
		verifiedHybridV2 = env.EnvelopeV2 != nil
	} else {
		edRaw, decErr := pqc.DecodeStrictBase64URL(effectiveBundle.Ed25519PubB64u)
		if decErr != nil || len(edRaw) != ed25519.PublicKeySize {
			return ApplyResult{}, errors.New("ota signature rejected: invalid pinned server ed25519 public key")
		}
		manifest, err = protocol.VerifyOTAManifest(env, ed25519.PublicKey(edRaw))
		if err != nil {
			return ApplyResult{}, fmt.Errorf("ota signature rejected: %w", err)
		}
	}

	actualSHA := wscrypto.SHA256Bytes(binaryBytes)
	expectedSHA := strings.ToLower(strings.TrimSpace(manifest.BinarySHA256))
	if actualSHA != expectedSHA {
		return ApplyResult{}, fmt.Errorf("ota binary sha256 mismatch: got %s want %s", actualSHA, expectedSHA)
	}

	if verifiedHybridV2 {
		st.MinCryptoProfile = pqc.ProfileHybridV2
		st.LastAcceptedOTASeq = env.EnvelopeV2.SequenceNumber
		st.PinnedServerKeyID = effectiveBundle.KeyID
		if st.PinnedServerKeyID == "" {
			st.PinnedServerKeyID = env.EnvelopeV2.KeyID
		}
		st.PinnedServerEd25519B64 = effectiveBundle.Ed25519PubB64u
		st.PinnedServerMLDSA65B64 = effectiveBundle.MLDSA65PubB64u
	}

	prevSlot := st.ActiveSlot
	prevVersion := st.ActiveVersion
	nextSlot := "slot_b"
	if prevSlot == "slot_b" {
		nextSlot = "slot_a"
	}

	nextBin := u.slotBinPath(nextSlot)
	if err := os.MkdirAll(filepath.Dir(nextBin), 0o755); err != nil {
		return ApplyResult{}, err
	}
	if err := os.WriteFile(nextBin, binaryBytes, 0o755); err != nil {
		return ApplyResult{}, err
	}

	// Ensure previous slot exists as a safe fallback target if this is the very first OTA swap.
	prevBin := u.slotBinPath(prevSlot)
	if _, err := os.Stat(prevBin); os.IsNotExist(err) {
		_ = os.MkdirAll(filepath.Dir(prevBin), 0o755)
		var backedUp bool
		for _, srcPath := range []string{os.Getenv("WHYSIGNAGE_PLAYER_BIN"), func() string { p, _ := os.Readlink(u.currentLinkPath()); return p }()} {
			if strings.TrimSpace(srcPath) == "" {
				continue
			}
			if raw, rErr := os.ReadFile(srcPath); rErr == nil && len(raw) > 0 {
				if wErr := os.WriteFile(prevBin, raw, 0o755); wErr == nil {
					backedUp = true
					break
				}
			}
		}
		if !backedUp {
			_ = os.WriteFile(prevBin, []byte("initial-fallback"), 0o755)
		}
	}

	if err := u.atomicSwapSymlink(nextSlot); err != nil {
		return ApplyResult{}, err
	}

	if healthCheck != nil {
		hcCtx, cancel := context.WithTimeout(ctx, u.bootTimeout)
		err = healthCheck(hcCtx, nextBin)
		cancel()
		if err != nil {
			// Automatic A/B rollback to previous healthy slot
			if rbErr := u.atomicSwapSymlink(prevSlot); rbErr != nil {
				return ApplyResult{}, fmt.Errorf("health check failed (%v) AND rollback failed (%w)", err, rbErr)
			}
			st.ActiveSlot = prevSlot
			st.ActiveVersion = prevVersion
			st.LastRollback = err.Error()
			_ = u.writeStateLocked(st)
			return ApplyResult{
				ActiveSlot:    prevSlot,
				ActiveVersion: prevVersion,
				RolledBack:    true,
				Message:       "boot verification failed; rolled back to " + prevSlot,
			}, nil
		}
	}

	st.PreviousSlot = prevSlot
	st.ActiveSlot = nextSlot
	st.ActiveVersion = manifest.Version
	st.LastRollback = ""
	if err := u.writeStateLocked(st); err != nil {
		return ApplyResult{}, err
	}
	return ApplyResult{
		ActiveSlot:    nextSlot,
		ActiveVersion: manifest.Version,
		RolledBack:    false,
		Message:       "updated to " + manifest.Version + " on " + nextSlot,
	}, nil
}

// CurrentBinary returns the resolved symlink path of the active slot binary.
func (u *ABUpdater) CurrentBinary() (string, error) {
	target, err := os.Readlink(u.currentLinkPath())
	if err == nil {
		return target, nil
	}
	st := u.Status()
	slotPath := u.slotBinPath(st.ActiveSlot)
	if _, stErr := os.Stat(slotPath); stErr == nil {
		return slotPath, nil
	}
	return "", errors.New("active OTA symlink not initialized")
}
