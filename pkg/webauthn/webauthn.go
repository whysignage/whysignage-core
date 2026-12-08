package webauthn

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

const (
	// COSE algorithm identifiers supported by Passkeys / FIDO2 authenticators.
	AlgES256 int = -7   // ECDSA w/ SHA-256 on P-256
	AlgEdDSA int = -8   // Ed25519
	AlgRS256 int = -257 // RSASSA-PKCS1-v1_5 w/ SHA-256

	flagUP byte = 0x01 // User Present
	flagUV byte = 0x04 // User Verified
	flagBE byte = 0x08 // Backup Eligibility (multi-device synced passkey)
	flagBS byte = 0x10 // Backup State
	flagAT byte = 0x40 // Attested Credential Data included
)

var (
	ErrClonedCredential = errors.New("webauthn: authenticator sign count regression (possible cloned key)")
	ErrInvalidChallenge = errors.New("webauthn: challenge mismatch")
	ErrInvalidOrigin    = errors.New("webauthn: origin mismatch")
	ErrInvalidRPID      = errors.New("webauthn: rpIdHash mismatch")
	ErrUserNotPresent   = errors.New("webauthn: user presence (UP) flag missing")
	ErrUserNotVerified  = errors.New("webauthn: user verification (UV) flag required")
	ErrInvalidSignature = errors.New("webauthn: assertion signature verification failed")
)

// EncodeBase64URL encodes raw bytes as unpadded base64url (WebAuthn JSON convention).
func EncodeBase64URL(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeBase64URL decodes unpadded/padded base64url or standard base64 strings.
func DecodeBase64URL(s string) ([]byte, error) {
	clean := strings.TrimSpace(s)
	clean = strings.TrimRight(clean, "=")
	clean = strings.ReplaceAll(clean, "+", "-")
	clean = strings.ReplaceAll(clean, "/", "_")
	if clean == "" {
		return nil, errors.New("webauthn: empty base64url value")
	}
	return base64.RawURLEncoding.DecodeString(clean)
}

// RegistrationResponse mirrors the W3C PublicKeyCredential JSON sent after navigator.credentials.create().
type RegistrationResponse struct {
	ID       string `json:"id"`
	RawID    string `json:"rawId"`
	Type     string `json:"type"`
	Response struct {
		ClientDataJSON    string   `json:"clientDataJSON"`
		AttestationObject string   `json:"attestationObject"`
		Transports        []string `json:"transports,omitempty"`
	} `json:"response"`
}

// AssertionResponse mirrors the W3C PublicKeyCredential JSON sent after navigator.credentials.get().
type AssertionResponse struct {
	ID       string `json:"id"`
	RawID    string `json:"rawId"`
	Type     string `json:"type"`
	Response struct {
		ClientDataJSON    string `json:"clientDataJSON"`
		AuthenticatorData string `json:"authenticatorData"`
		Signature         string `json:"signature"`
		UserHandle        string `json:"userHandle,omitempty"`
	} `json:"response"`
}

// VerifiedCredential contains the verified credential metadata and SPKI public key ready for persistence.
type VerifiedCredential struct {
	CredentialID   string
	PublicKeyB64   string
	COSEAlg        int
	SignCount      uint32
	AAGUID         string
	BackupEligible bool
	BackupState    bool
	UserVerified   bool
}

// StoredCredential represents a previously registered Passkey / FIDO2 credential loaded from storage.
type StoredCredential struct {
	CredentialID   string
	PublicKeyB64   string
	COSEAlg        int
	SignCount      uint32
	BackupEligible bool
}

type collectedClientData struct {
	Type        string `json:"type"`
	Challenge   string `json:"challenge"`
	Origin      string `json:"origin"`
	CrossOrigin bool   `json:"crossOrigin,omitempty"`
}

func verifyClientData(rawB64, expectedType, expectedChallengeB64, expectedOrigin string) ([]byte, error) {
	raw, err := DecodeBase64URL(rawB64)
	if err != nil {
		return nil, fmt.Errorf("webauthn: invalid clientDataJSON encoding: %w", err)
	}
	var cd collectedClientData
	if err := json.Unmarshal(raw, &cd); err != nil {
		return nil, fmt.Errorf("webauthn: invalid clientDataJSON: %w", err)
	}
	if cd.Type != expectedType {
		return nil, fmt.Errorf("webauthn: unexpected clientData type %q", cd.Type)
	}
	if cd.CrossOrigin {
		return nil, ErrInvalidOrigin
	}
	gotChal, err := DecodeBase64URL(cd.Challenge)
	if err != nil {
		return nil, ErrInvalidChallenge
	}
	wantChal, err := DecodeBase64URL(expectedChallengeB64)
	if err != nil {
		return nil, ErrInvalidChallenge
	}
	if subtle.ConstantTimeCompare(gotChal, wantChal) != 1 {
		return nil, ErrInvalidChallenge
	}
	if strings.TrimRight(strings.TrimSpace(cd.Origin), "/") != strings.TrimRight(strings.TrimSpace(expectedOrigin), "/") {
		return nil, fmt.Errorf("%w: got %q want %q", ErrInvalidOrigin, cd.Origin, expectedOrigin)
	}
	return raw, nil
}

// ParseCOSEPublicKey decodes a COSE_Key CBOR byte slice into a canonical PKIX/SPKI base64url public key and COSE algorithm ID.
func ParseCOSEPublicKey(cborBytes []byte) (spkiB64 string, alg int, err error) {
	val, _, err := DecodeFirst(cborBytes)
	if err != nil {
		return "", 0, fmt.Errorf("webauthn: decode COSE key: %w", err)
	}
	m, ok := val.(*Map)
	if !ok {
		return "", 0, errors.New("webauthn: COSE key is not a CBOR map")
	}
	ktyVal, ok := m.GetInt(1)
	if !ok {
		return "", 0, errors.New("webauthn: COSE key missing kty (1)")
	}
	kty, ok := asInt64(ktyVal)
	if !ok {
		return "", 0, errors.New("webauthn: invalid COSE kty")
	}
	algVal, ok := m.GetInt(3)
	if !ok {
		return "", 0, errors.New("webauthn: COSE key missing alg (3)")
	}
	alg64, ok := asInt64(algVal)
	if !ok {
		return "", 0, errors.New("webauthn: invalid COSE alg")
	}

	var pub crypto.PublicKey
	switch int(alg64) {
	case AlgES256:
		if kty != 2 {
			return "", 0, errors.New("webauthn: ES256 requires COSE kty=2 (EC2)")
		}
		crvVal, ok := m.GetInt(-1)
		if !ok {
			return "", 0, errors.New("webauthn: ES256 missing curve (-1)")
		}
		if crv, ok := asInt64(crvVal); !ok || crv != 1 {
			return "", 0, errors.New("webauthn: ES256 requires P-256 curve (crv=1)")
		}
		xRaw, _ := m.GetInt(-2)
		yRaw, _ := m.GetInt(-3)
		xb, xOk := xRaw.([]byte)
		yb, yOk := yRaw.([]byte)
		if !xOk || !yOk || len(xb) != 32 || len(yb) != 32 {
			return "", 0, errors.New("webauthn: ES256 requires 32-byte x and y coordinates")
		}
		x := new(big.Int).SetBytes(xb)
		y := new(big.Int).SetBytes(yb)
		curve := elliptic.P256()
		if !curve.IsOnCurve(x, y) {
			return "", 0, errors.New("webauthn: ES256 public key point is not on P-256 curve")
		}
		pub = &ecdsa.PublicKey{Curve: curve, X: x, Y: y}

	case AlgEdDSA:
		if kty != 1 {
			return "", 0, errors.New("webauthn: EdDSA requires COSE kty=1 (OKP)")
		}
		crvVal, ok := m.GetInt(-1)
		if !ok {
			return "", 0, errors.New("webauthn: EdDSA missing curve (-1)")
		}
		if crv, ok := asInt64(crvVal); !ok || crv != 6 {
			return "", 0, errors.New("webauthn: EdDSA requires Ed25519 curve (crv=6)")
		}
		xRaw, _ := m.GetInt(-2)
		xb, xOk := xRaw.([]byte)
		if !xOk || len(xb) != ed25519.PublicKeySize {
			return "", 0, errors.New("webauthn: EdDSA requires 32-byte Ed25519 public key")
		}
		pub = ed25519.PublicKey(append([]byte(nil), xb...))

	case AlgRS256:
		if kty != 3 {
			return "", 0, errors.New("webauthn: RS256 requires COSE kty=3 (RSA)")
		}
		nRaw, _ := m.GetInt(-1)
		eRaw, _ := m.GetInt(-2)
		nb, nOk := nRaw.([]byte)
		eb, eOk := eRaw.([]byte)
		if !nOk || !eOk || len(nb) < 256 || len(eb) == 0 || len(eb) > 8 {
			return "", 0, errors.New("webauthn: RS256 requires >=2048-bit modulus and valid exponent")
		}
		n := new(big.Int).SetBytes(nb)
		eBig := new(big.Int).SetBytes(eb)
		if !eBig.IsInt64() || eBig.Int64() < 3 || eBig.Int64() > 1<<31-1 {
			return "", 0, errors.New("webauthn: invalid RS256 public exponent")
		}
		pub = &rsa.PublicKey{N: n, E: int(eBig.Int64())}

	default:
		return "", 0, fmt.Errorf("webauthn: unsupported COSE algorithm %d", alg64)
	}

	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return "", 0, fmt.Errorf("webauthn: marshal SPKI public key: %w", err)
	}
	return EncodeBase64URL(der), int(alg64), nil
}

// VerifyRegistration validates a WebAuthn registration ceremony response (webauthn.create) per W3C Level 2/3.
func VerifyRegistration(resp RegistrationResponse, expectedChallengeB64, expectedRPID, expectedOrigin string, requireUV bool) (*VerifiedCredential, error) {
	if resp.Type != "" && resp.Type != "public-key" {
		return nil, fmt.Errorf("webauthn: unsupported credential type %q", resp.Type)
	}
	if _, err := verifyClientData(resp.Response.ClientDataJSON, "webauthn.create", expectedChallengeB64, expectedOrigin); err != nil {
		return nil, err
	}

	attObjBytes, err := DecodeBase64URL(resp.Response.AttestationObject)
	if err != nil {
		return nil, fmt.Errorf("webauthn: invalid attestationObject encoding: %w", err)
	}
	attVal, err := DecodeExact(attObjBytes)
	if err != nil {
		return nil, fmt.Errorf("webauthn: invalid attestationObject CBOR: %w", err)
	}
	attMap, ok := attVal.(*Map)
	if !ok {
		return nil, errors.New("webauthn: attestationObject is not a CBOR map")
	}
	authDataVal, ok := attMap.GetString("authData")
	if !ok {
		return nil, errors.New("webauthn: attestationObject missing authData")
	}
	authData, ok := authDataVal.([]byte)
	if !ok || len(authData) < 55 {
		return nil, errors.New("webauthn: invalid or truncated authData")
	}

	wantRPHash := sha256.Sum256([]byte(expectedRPID))
	if subtle.ConstantTimeCompare(authData[0:32], wantRPHash[:]) != 1 {
		return nil, ErrInvalidRPID
	}

	flags := authData[32]
	if flags&flagUP == 0 {
		return nil, ErrUserNotPresent
	}
	if requireUV && flags&flagUV == 0 {
		return nil, ErrUserNotVerified
	}
	if flags&flagAT == 0 {
		return nil, errors.New("webauthn: attested credential data (AT) flag missing")
	}

	signCount := binary.BigEndian.Uint32(authData[33:37])
	aaguid := hex.EncodeToString(authData[37:53])
	credIDLen := int(binary.BigEndian.Uint16(authData[53:55]))
	if credIDLen < 1 || credIDLen > 1024 || len(authData) <= 55+credIDLen {
		return nil, errors.New("webauthn: invalid credentialId length in authData")
	}
	credID := authData[55 : 55+credIDLen]

	if resp.RawID != "" {
		rawID, err := DecodeBase64URL(resp.RawID)
		if err != nil || subtle.ConstantTimeCompare(rawID, credID) != 1 {
			return nil, errors.New("webauthn: rawId does not match attested credentialId")
		}
	} else if resp.ID != "" {
		idBytes, err := DecodeBase64URL(resp.ID)
		if err != nil || subtle.ConstantTimeCompare(idBytes, credID) != 1 {
			return nil, errors.New("webauthn: id does not match attested credentialId")
		}
	}

	spkiB64, alg, err := ParseCOSEPublicKey(authData[55+credIDLen:])
	if err != nil {
		return nil, err
	}

	return &VerifiedCredential{
		CredentialID:   EncodeBase64URL(credID),
		PublicKeyB64:   spkiB64,
		COSEAlg:        alg,
		SignCount:      signCount,
		AAGUID:         aaguid,
		BackupEligible: flags&flagBE != 0,
		BackupState:    flags&flagBS != 0,
		UserVerified:   flags&flagUV != 0,
	}, nil
}

// VerifyAssertion validates a WebAuthn authentication ceremony response (webauthn.get) against a stored credential.
// Returns the new signCount and backupState flag.
func VerifyAssertion(resp AssertionResponse, cred StoredCredential, expectedChallengeB64, expectedRPID, expectedOrigin string, requireUV bool) (newSignCount uint32, backupState bool, err error) {
	if resp.Type != "" && resp.Type != "public-key" {
		return 0, false, fmt.Errorf("webauthn: unsupported credential type %q", resp.Type)
	}
	wantCredID, err := DecodeBase64URL(cred.CredentialID)
	if err != nil {
		return 0, false, errors.New("webauthn: invalid stored credentialId")
	}
	gotIDStr := resp.RawID
	if gotIDStr == "" {
		gotIDStr = resp.ID
	}
	gotCredID, err := DecodeBase64URL(gotIDStr)
	if err != nil || subtle.ConstantTimeCompare(gotCredID, wantCredID) != 1 {
		return 0, false, errors.New("webauthn: assertion credentialId mismatch")
	}

	clientDataRaw, err := verifyClientData(resp.Response.ClientDataJSON, "webauthn.get", expectedChallengeB64, expectedOrigin)
	if err != nil {
		return 0, false, err
	}

	authData, err := DecodeBase64URL(resp.Response.AuthenticatorData)
	if err != nil || len(authData) < 37 {
		return 0, false, errors.New("webauthn: invalid or truncated authenticatorData")
	}

	wantRPHash := sha256.Sum256([]byte(expectedRPID))
	if subtle.ConstantTimeCompare(authData[0:32], wantRPHash[:]) != 1 {
		return 0, false, ErrInvalidRPID
	}

	flags := authData[32]
	if flags&flagUP == 0 {
		return 0, false, ErrUserNotPresent
	}
	if requireUV && flags&flagUV == 0 {
		return 0, false, ErrUserNotVerified
	}

	sigBytes, err := DecodeBase64URL(resp.Response.Signature)
	if err != nil || len(sigBytes) == 0 {
		return 0, false, errors.New("webauthn: invalid assertion signature encoding")
	}

	spkiDER, err := DecodeBase64URL(cred.PublicKeyB64)
	if err != nil {
		return 0, false, errors.New("webauthn: invalid stored public key encoding")
	}
	pub, err := x509.ParsePKIXPublicKey(spkiDER)
	if err != nil {
		return 0, false, fmt.Errorf("webauthn: parse stored public key: %w", err)
	}

	clientDataHash := sha256.Sum256(clientDataRaw)
	signed := make([]byte, 0, len(authData)+len(clientDataHash))
	signed = append(signed, authData...)
	signed = append(signed, clientDataHash[:]...)

	switch cred.COSEAlg {
	case AlgES256:
		ecPub, ok := pub.(*ecdsa.PublicKey)
		if !ok {
			return 0, false, ErrInvalidSignature
		}
		digest := sha256.Sum256(signed)
		if !ecdsa.VerifyASN1(ecPub, digest[:], sigBytes) {
			return 0, false, ErrInvalidSignature
		}
	case AlgEdDSA:
		edPub, ok := pub.(ed25519.PublicKey)
		if !ok {
			return 0, false, ErrInvalidSignature
		}
		if !ed25519.Verify(edPub, signed, sigBytes) {
			return 0, false, ErrInvalidSignature
		}
	case AlgRS256:
		rsaPub, ok := pub.(*rsa.PublicKey)
		if !ok {
			return 0, false, ErrInvalidSignature
		}
		digest := sha256.Sum256(signed)
		if err := rsa.VerifyPKCS1v15(rsaPub, crypto.SHA256, digest[:], sigBytes); err != nil {
			return 0, false, ErrInvalidSignature
		}
	default:
		return 0, false, fmt.Errorf("webauthn: unsupported stored COSE algorithm %d", cred.COSEAlg)
	}

	newSignCount = binary.BigEndian.Uint32(authData[33:37])
	if cred.SignCount > 0 && newSignCount <= cred.SignCount && !cred.BackupEligible {
		return 0, false, ErrClonedCredential
	}
	return newSignCount, flags&flagBS != 0, nil
}
