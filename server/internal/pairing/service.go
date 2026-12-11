package pairing

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/hooks"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

var (
	ErrInvalidCode      = errors.New("invalid or expired confirmation code")
	ErrDeviceNotFound   = errors.New("device not found")
	ErrDeviceNotPending = errors.New("device is not pending approval")
	ErrRateLimited      = errors.New("rate limited")
)

// RateLimitError wraps ErrRateLimited with the remaining backoff duration for HTTP Retry-After headers.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string { return ErrRateLimited.Error() }
func (e *RateLimitError) Unwrap() error { return ErrRateLimited }

// Service orchestrates the 4-phase Zero-Trust Pairing state machine and anti-bruteforce defenses.
type Service struct {
	repo           *db.Repository
	limiter        *RateLimiter
	tenantResolver hooks.TenantResolver
	kek            [32]byte
	hasExplicitKEK bool
	activationMu   sync.Mutex
}

// NewService creates a pairing service backed by repo.
func NewService(repo *db.Repository) *Service {
	return &Service{
		repo:           repo,
		limiter:        NewRateLimiter(20, time.Minute),
		tenantResolver: hooks.CommunityTenantResolver{},
	}
}

// SetKEK configures the workspace Key Encryption Key used to unwrap PQC private seeds.
func (s *Service) SetKEK(kek [32]byte) {
	s.kek = kek
	s.hasExplicitKEK = true
}

func (s *Service) effectiveKEK() [32]byte {
	if s.hasExplicitKEK {
		return s.kek
	}
	if s.repo != nil {
		return s.repo.ActiveKEK()
	}
	return s.kek
}

// SetTenantResolver configures optional commercial billing and device-quota enforcement.
func (s *Service) SetTenantResolver(r hooks.TenantResolver) {
	if r == nil {
		r = hooks.CommunityTenantResolver{}
	}
	s.tenantResolver = r
}

// LockActivation keeps capacity checks and device activation serialized in this Core process.
func (s *Service) LockActivation() func() {
	s.activationMu.Lock()
	return s.activationMu.Unlock
}

func decoyDeviceID(pubKey string) string {
	sum := sha256.Sum256([]byte("whysignage-decoy:" + pubKey))
	return "dev-" + hex.EncodeToString(sum[:4])
}

func uniformQueuedResponse(deviceID string) protocol.PairResponse {
	return protocol.PairResponse{
		Status:           "queued",
		DeviceID:         deviceID,
		PollAfterSeconds: 5,
	}
}

// HandlePairRequest processes an unauthenticated device pairing request with Zero-Information Disclosure.
func (s *Service) HandlePairRequest(ctx context.Context, clientIP string, req protocol.PairRequest) (protocol.PairResponse, *db.Device, error) {
	now := time.Now().UTC()
	if ok, retryAfter := s.limiter.AllowWithRetryAfter(clientIP, now); !ok {
		return protocol.PairResponse{}, nil, &RateLimitError{RetryAfter: retryAfter}
	}

	pubBytes, err := wscrypto.DecodeBase64(req.DevicePubEd25519)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize || req.CodeCommitment == "" {
		// Still return uniform response shape when inputs are malformed? Return 400 only for structurally invalid JSON/keys.
		return protocol.PairResponse{}, nil, errors.New("invalid device public key or commitment")
	}

	decoy := uniformQueuedResponse(decoyDeviceID(req.DevicePubEd25519))

	ws, err := s.repo.GetWorkspaceByServerID(ctx, strings.TrimSpace(req.ServerID))
	if err != nil {
		return decoy, nil, nil
	}

	// Check optional mass-deploy enrollment token first.
	var tokenAutoApprove bool
	var targetGroupID string
	var matchedTokenID string
	if strings.TrimSpace(req.EnrollmentToken) != "" {
		tokenHash := wscrypto.HashToken(req.EnrollmentToken)
		etk, err := s.repo.GetEnrollmentTokenByHash(ctx, tokenHash)
		if err == nil && etk.WorkspaceID == ws.ID {
			exp, parseErr := time.Parse(time.RFC3339, etk.ExpiresAt)
			if parseErr == nil && now.Before(exp) && etk.UsedCount < etk.MaxUses {
				targetGroupID = etk.TargetGroupID
				tokenAutoApprove = !etk.RequireManualApproval
				matchedTokenID = etk.ID
			} else {
				return decoy, nil, nil
			}
		} else {
			return decoy, nil, nil
		}
	} else {
		// Pairing Lock Mode check: pairing window must be explicitly opened.
		if ws.PairingWindowUntil == "" {
			return decoy, nil, nil
		}
		until, err := time.Parse(time.RFC3339, ws.PairingWindowUntil)
		if err != nil || !now.Before(until) {
			return decoy, nil, nil
		}
	}

	// Enforce billing status & device quota when auto-approving via enrollment token.
	if tokenAutoApprove && s.tenantResolver != nil {
		defer s.LockActivation()()
		if err := s.tenantResolver.CheckBillingActive(ctx, ws.ID); err != nil {
			return decoy, nil, nil
		}
		approvedCount, err := s.repo.CountApprovedDevices(ctx, ws.ID)
		if err != nil {
			return decoy, nil, nil
		}
		if err := s.tenantResolver.CheckQuota(ctx, ws.ID, "devices", int64(approvedCount)); err != nil {
			return decoy, nil, nil
		}
	}

	// Enforce max pending queue cap to prevent dashboard flooding.
	pendingCount, err := s.repo.CountPendingDevices(ctx, ws.ID)
	if err == nil && pendingCount >= ws.MaxPendingDevices && !tokenAutoApprove {
		return decoy, nil, nil
	}
	if matchedTokenID != "" {
		_ = s.repo.IncrementEnrollmentTokenUse(ctx, matchedTokenID)
	}

	var pqcFFIAvailable, hasPQCFFIFlag bool
	if req.Capabilities != nil {
		pqcFFIAvailable, hasPQCFFIFlag = req.Capabilities["pqc_ffi_available"].(bool)
	}

	isPQC := strings.TrimSpace(req.DevicePubMLDSA65) != "" || req.CryptoProfile == pqc.ProfileHybridV2
	if capPQC, ok := req.Capabilities["pqc_hybrid_v2"].(bool); ok && capPQC && strings.TrimSpace(req.DevicePubMLDSA65) != "" {
		isPQC = true
	}
	if hasPQCFFIFlag && !pqcFFIAvailable && isPQC {
		return protocol.PairResponse{}, nil, errors.New("inconsistent pairing request: pqc_ffi_available=false cannot pair with hybrid-v2")
	}
	if db.RequirePQCHybridEnabled() && hasPQCFFIFlag && !pqcFFIAvailable {
		return protocol.PairResponse{}, nil, errors.New("REQUIRE_PQC_HYBRID=true rejects player with unavailable native PQC FFI library (pqc_ffi_available=false)")
	}
	if db.RequirePQCHybridEnabled() && !isPQC {
		return protocol.PairResponse{}, nil, errors.New("REQUIRE_PQC_HYBRID=true rejects legacy ed25519-v1 pairing")
	}

	var devEdB64u, pairingNonce string
	if isPQC {
		devBundle := pqc.PublicBundle{
			KeyID:          "player-pop",
			Ed25519PubB64u: pqc.EncodeBase64URL(pubBytes),
			MLDSA65PubB64u: strings.TrimSpace(req.DevicePubMLDSA65),
		}
		if _, _, kErr := devBundle.DecodePublicKeys(); kErr != nil {
			return protocol.PairResponse{}, nil, errors.New("invalid device_pub_mldsa65 public key")
		}
		devEdB64u = devBundle.Ed25519PubB64u
		if req.PopEnvelopeV2 != nil {
			if _, pErr := pqc.VerifyEnvelopeV2(req.PopEnvelopeV2, devBundle, pqc.VerifyOptions{
				ExpectedDomainCtx: pqc.DomainPairingV2,
				MinCryptoProfile:  pqc.ProfileHybridV2,
				SkipReplayCheck:   true,
			}); pErr != nil {
				return protocol.PairResponse{}, nil, fmt.Errorf("invalid pairing v2 proof-of-possession: %w", pErr)
			}
		}
		pairingNonce = strings.TrimSpace(req.PairingNonce)
		if pairingNonce == "" {
			var nb [16]byte
			_, _ = rand.Read(nb[:])
			pairingNonce = pqc.EncodeBase64URL(nb[:])
		}
	}

	sas := wscrypto.ComputeSAS(ws.ServerPubEd25519, req.DevicePubEd25519)
	cryptoProf := pqc.ProfileEd25519V1
	minProf := pqc.ProfileEd25519V1
	if isPQC {
		cryptoProf = pqc.ProfileHybridV2
		minProf = pqc.ProfileHybridV2
		if kp, _, kErr := s.repo.EnsureWorkspaceHybridKeys(ctx, ws, s.effectiveKEK()); kErr == nil {
			nonceBytes, nErr := pqc.DecodeStrictBase64URL(pairingNonce)
			if nErr != nil || len(nonceBytes) == 0 {
				nonceBytes = []byte(pairingNonce)
			}
			mlRaw, _ := pqc.DecodeStrictBase64URL(req.DevicePubMLDSA65)
			if sasV2, sErr := pqc.ComputeSASv2(kp.EdPub, kp.MLDSAPub.Bytes(), pubBytes, mlRaw, nonceBytes); sErr == nil {
				sas = sasV2
			}
		}
		_ = devEdB64u
	}
	status := "pending"
	if tokenAutoApprove {
		status = "approved"
	}

	name := strings.TrimSpace(req.Hostname)
	if name == "" {
		name = "WhySignage Display"
	}

	mode := db.NormalizeDeviceMode(req.DeviceMode)
	billingProf := db.DeriveBillingProfile(mode, "")

	dev := &db.Device{
		WorkspaceID:      ws.ID,
		Name:             name,
		Hostname:         req.Hostname,
		OSType:           req.OSType,
		Resolution:       req.Resolution,
		AppVersion:       req.AppVersion,
		PairingStatus:    status,
		PubEd25519:       req.DevicePubEd25519,
		PubX25519:        req.DevicePubX25519,
		PubMLDSA65:       strings.TrimSpace(req.DevicePubMLDSA65),
		CryptoProfile:    cryptoProf,
		MinCryptoProfile: minProf,
		PairingNonce:     pairingNonce,
		CodeCommitment:   strings.ToLower(strings.TrimSpace(req.CodeCommitment)),
		CodeExpiresAt:    now.Add(10 * time.Minute).Format(time.RFC3339),
		SAS:              sas,
		GroupID:          targetGroupID,
		DeviceMode:       mode,
		BillingProfile:   billingProf,
		Status:           "offline",
	}
	if req.DeviceCapabilities != nil {
		dev.Platform = strings.TrimSpace(req.DeviceCapabilities.Platform)
		dev.RuntimeEngine = strings.TrimSpace(req.DeviceCapabilities.RuntimeEngine)
		if specBytes, mErr := json.Marshal(req.DeviceCapabilities.Capabilities); mErr == nil {
			dev.CapabilitiesJSON = string(specBytes)
		}
	} else {
		defCaps := protocol.DefaultCapabilitiesForPlatform(req.OSType)
		dev.Platform = defCaps.Platform
		dev.RuntimeEngine = defCaps.RuntimeEngine
		if specBytes, mErr := json.Marshal(defCaps.Capabilities); mErr == nil {
			dev.CapabilitiesJSON = string(specBytes)
		}
	}
	if hasPQCFFIFlag {
		capsMap := map[string]any{}
		if strings.TrimSpace(dev.CapabilitiesJSON) != "" {
			_ = json.Unmarshal([]byte(dev.CapabilitiesJSON), &capsMap)
		}
		capsMap["pqc_ffi_available"] = pqcFFIAvailable
		if merged, mErr := json.Marshal(capsMap); mErr == nil {
			dev.CapabilitiesJSON = string(merged)
		}
	}

	if err := s.repo.UpsertPendingDevice(ctx, dev); err != nil {
		return decoy, nil, err
	}
	if tokenAutoApprove && dev.CryptoProfile == pqc.ProfileHybridV2 {
		s.issuePairingCertV2(ctx, ws, dev)
	}
	if tokenAutoApprove && mode != "audio_only" {
		if outs, oErr := s.repo.ListDisplayOutputs(ctx, dev.ID); oErr == nil && len(outs) == 0 {
			_ = s.repo.SaveDisplayOutput(ctx, &db.DisplayOutput{
				WorkspaceID: dev.WorkspaceID,
				DeviceID:    dev.ID,
				OutputPort:  "HDMI-1",
				Name:        "Primary HDMI-1",
				Resolution:  dev.Resolution,
				Orientation: "landscape",
				Mode:        "independent",
				Enabled:     true,
				Connected:   true,
			})
		}
	}

	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: ws.ID,
		ActorID:     dev.ID,
		Action:      fmt.Sprintf("DEVICE_PAIR_%s", strings.ToUpper(status)),
		TargetType:  "device",
		TargetID:    dev.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"hostname":%q,"os":%q,"sas":%q}`, dev.Hostname, dev.OSType, dev.SAS),
	})
	if hasPQCFFIFlag && !pqcFFIAvailable {
		_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
			WorkspaceID: ws.ID,
			ActorID:     dev.ID,
			Action:      "DEVICE_PQC_FFI_UNAVAILABLE",
			TargetType:  "device",
			TargetID:    dev.ID,
			Severity:    "warning",
			DetailsJSON: fmt.Sprintf(`{"hostname":%q,"os":%q,"app_version":%q,"crypto_profile":%q,"pqc_ffi_available":false}`, dev.Hostname, dev.OSType, dev.AppVersion, dev.CryptoProfile),
		})
	}

	return uniformQueuedResponse(dev.ID), dev, nil
}

// ApproveDevice verifies the physical screen's confirmation code and transitions the device to approved.
func (s *Service) ApproveDevice(ctx context.Context, actorID, deviceID string, req protocol.ApproveDeviceRequest) (*db.Device, error) {
	dev, err := s.repo.GetDevice(ctx, deviceID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrDeviceNotFound
		}
		return nil, err
	}
	if dev.PairingStatus != "pending" {
		return nil, ErrDeviceNotPending
	}
	if dev.CodeExpiresAt != "" {
		exp, err := time.Parse(time.RFC3339, dev.CodeExpiresAt)
		if err == nil && time.Now().UTC().After(exp) {
			return nil, ErrInvalidCode
		}
	}
	var verifyMethod string
	if strings.TrimSpace(req.ConfirmationCode) != "" && wscrypto.VerifyCodeCommitment(req.ConfirmationCode, dev.PubEd25519, dev.CodeCommitment) {
		verifyMethod = "code"
	} else if strings.TrimSpace(req.ConfirmedSAS) != "" && dev.SAS != "" {
		gotNorm := wscrypto.NormalizeVerificationCode(req.ConfirmedSAS)
		expNorm := wscrypto.NormalizeVerificationCode(dev.SAS)
		if len(gotNorm) > 0 && len(gotNorm) == len(expNorm) && subtle.ConstantTimeCompare([]byte(gotNorm), []byte(expNorm)) == 1 {
			verifyMethod = "sas"
		}
	}
	if verifyMethod == "" {
		return nil, ErrInvalidCode
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = dev.Name
	}
	if err := s.repo.ApproveDevice(ctx, dev.ID, name, req.GroupID, req.TemplateID); err != nil {
		return nil, err
	}
	if dev.CryptoProfile == pqc.ProfileHybridV2 {
		if ws, wErr := s.repo.GetWorkspaceByID(ctx, dev.WorkspaceID); wErr == nil {
			s.issuePairingCertV2(ctx, ws, dev)
		}
	}
	effectiveMode := db.NormalizeDeviceMode(dev.DeviceMode)
	if strings.TrimSpace(req.DeviceMode) != "" {
		effectiveMode = db.NormalizeDeviceMode(req.DeviceMode)
		_ = s.repo.UpdateDeviceAudioFields(ctx, dev.ID, effectiveMode, db.DeriveBillingProfile(effectiveMode, ""), dev.AudioProfileID)
	}
	if effectiveMode != "audio_only" {
		if outs, oErr := s.repo.ListDisplayOutputs(ctx, dev.ID); oErr == nil && len(outs) == 0 {
			_ = s.repo.SaveDisplayOutput(ctx, &db.DisplayOutput{
				WorkspaceID: dev.WorkspaceID,
				DeviceID:    dev.ID,
				OutputPort:  "HDMI-1",
				Name:        "Primary HDMI-1",
				TemplateID:  req.TemplateID,
				Resolution:  dev.Resolution,
				Orientation: "landscape",
				Mode:        "independent",
				Enabled:     true,
				Connected:   true,
			})
		}
	}
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: dev.WorkspaceID,
		ActorID:     actorID,
		Action:      "DEVICE_APPROVED",
		TargetType:  "device",
		TargetID:    dev.ID,
		Severity:    "info",
		DetailsJSON: fmt.Sprintf(`{"name":%q,"template_id":%q,"verification_method":%q}`, name, req.TemplateID, verifyMethod),
	})
	return s.repo.GetDevice(ctx, dev.ID)
}

// RevokeDevice immediately revokes a paired device and records a security audit event.
func (s *Service) RevokeDevice(ctx context.Context, actorID, deviceID string) error {
	dev, err := s.repo.GetDevice(ctx, deviceID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrDeviceNotFound
		}
		return err
	}
	if err := s.repo.RevokeDevice(ctx, dev.ID); err != nil {
		return err
	}
	_ = s.repo.AddAuditLog(ctx, &db.AuditLog{
		WorkspaceID: dev.WorkspaceID,
		ActorID:     actorID,
		Action:      "DEVICE_REVOKED",
		TargetType:  "device",
		TargetID:    dev.ID,
		Severity:    "warning",
		DetailsJSON: fmt.Sprintf(`{"name":%q}`, dev.Name),
	})
	return nil
}

func (s *Service) issuePairingCertV2(ctx context.Context, ws *db.Workspace, dev *db.Device) {
	if ws == nil || dev == nil {
		return
	}
	kp, keyID, err := s.repo.EnsureWorkspaceHybridKeys(ctx, ws, s.effectiveKEK())
	if err != nil {
		return
	}
	seq, err := s.repo.NextWorkspaceEnvelopeSeq(ctx, ws.ID)
	if err != nil {
		return
	}
	certPayload := map[string]any{
		"device_id":         dev.ID,
		"workspace_id":      ws.ID,
		"server_key_id":     keyID,
		"player_ed25519":    dev.PubEd25519,
		"player_mldsa65":    dev.PubMLDSA65,
		"crypto_profile":    pqc.ProfileHybridV2,
		"sas":               dev.SAS,
		"issued_at_utc":     time.Now().UTC().Format(time.RFC3339),
	}
	raw, err := json.Marshal(certPayload)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	env, err := pqc.SignEnvelopeV2(kp, keyID, pqc.DomainPairingV2, seq, raw, now, now.Add(3650*24*time.Hour))
	if err != nil {
		return
	}
	if b, err := json.Marshal(env); err == nil {
		_ = s.repo.SetDevicePairingCertV2(ctx, dev.ID, string(b))
	}
}
