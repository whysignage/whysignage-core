package pairing

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/hooks"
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

	sas := wscrypto.ComputeSAS(ws.ServerPubEd25519, req.DevicePubEd25519)
	status := "pending"
	if tokenAutoApprove {
		status = "approved"
	}

	name := strings.TrimSpace(req.Hostname)
	if name == "" {
		name = "WhySignage Display"
	}

	dev := &db.Device{
		WorkspaceID:    ws.ID,
		Name:           name,
		Hostname:       req.Hostname,
		OSType:         req.OSType,
		Resolution:     req.Resolution,
		AppVersion:     req.AppVersion,
		PairingStatus:  status,
		PubEd25519:     req.DevicePubEd25519,
		PubX25519:      req.DevicePubX25519,
		CodeCommitment: strings.ToLower(strings.TrimSpace(req.CodeCommitment)),
		CodeExpiresAt:  now.Add(10 * time.Minute).Format(time.RFC3339),
		SAS:            sas,
		GroupID:        targetGroupID,
		Status:         "offline",
	}

	if err := s.repo.UpsertPendingDevice(ctx, dev); err != nil {
		return decoy, nil, err
	}
	if tokenAutoApprove {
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
