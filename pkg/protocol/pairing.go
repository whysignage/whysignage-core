package protocol

import "github.com/whysignage/whysignage-core/pkg/pqc"

// PairRequest is submitted by a client device entering Zero-Trust quarantine.
type PairRequest struct {
	ServerID         string                `json:"server_id"`
	DevicePubEd25519 string                `json:"device_pub_ed25519"`
	DevicePubX25519  string                `json:"device_pub_x25519"`
	DevicePubMLDSA65 string                `json:"device_pub_mldsa65,omitempty"`
	PairingNonce     string                `json:"pairing_nonce,omitempty"`
	CryptoProfile    string                `json:"crypto_profile,omitempty"`
	Capabilities       map[string]any              `json:"capabilities,omitempty"`
	DeviceCapabilities *DeviceCapabilitiesEnvelope `json:"device_capabilities,omitempty"`
	PopEnvelopeV2      *pqc.SignedEnvelopeV2       `json:"pop_envelope_v2,omitempty"`
	CodeCommitment   string                `json:"code_commitment"`
	Hostname         string                `json:"hostname"`
	OSType           string                `json:"os_type"`
	Resolution       string                `json:"resolution"`
	AppVersion       string                `json:"app_version"`
	EnrollmentToken  string                `json:"enrollment_token,omitempty"`
	DeviceMode       string                `json:"device_mode,omitempty"`
}

// PairResponse is intentionally uniform to enforce Zero-Information Disclosure.
type PairResponse struct {
	Status           string `json:"status"`
	DeviceID         string `json:"device_id"`
	PollAfterSeconds int    `json:"poll_after_seconds"`
}

// PairStatusResponse is returned to an authenticated device polling its pairing state.
type PairStatusResponse struct {
	Status           string                `json:"status"`
	DeviceID         string                `json:"device_id"`
	ServerPublicKey  string                `json:"server_public_key_b64,omitempty"`
	ServerPubMLDSA65 string                `json:"server_pub_mldsa65_b64u,omitempty"`
	ServerKeyID      string                `json:"server_key_id,omitempty"`
	ServerX25519Key  string                `json:"server_x25519_key_b64,omitempty"`
	CryptoProfile    string                `json:"crypto_profile,omitempty"`
	PairingNonce     string                `json:"pairing_nonce,omitempty"`
	PairingCertV2    *pqc.SignedEnvelopeV2 `json:"pairing_cert_v2,omitempty"`
	KeyRotationCert  *pqc.SignedEnvelopeV2 `json:"key_rotation_cert,omitempty"`
	SAS              string                `json:"sas,omitempty"`
	WorkspaceID      string                `json:"workspace_id,omitempty"`
	TemplateID       string                `json:"template_id,omitempty"`
}

// ApproveDeviceRequest is submitted by an administrator with the physical screen's confirmation code or SAS fingerprint.
type ApproveDeviceRequest struct {
	ConfirmationCode string `json:"confirmation_code,omitempty"`
	ConfirmedSAS     string `json:"confirmed_sas,omitempty"`
	Name             string `json:"name"`
	GroupID          string `json:"group_id,omitempty"`
	TemplateID       string `json:"template_id,omitempty"`
	DeviceMode       string `json:"device_mode,omitempty"`
}

// EnrollmentTokenInfo describes a created mass-deployment QR enrollment token.
type EnrollmentTokenInfo struct {
	ID                    string `json:"id"`
	TargetGroupID         string `json:"target_group_id,omitempty"`
	MaxUses               int    `json:"max_uses"`
	UsedCount             int    `json:"used_count"`
	ExpiresAt             string `json:"expires_at"`
	RequireManualApproval bool   `json:"require_manual_approval"`
	CreatedAt             string `json:"created_at"`
}
