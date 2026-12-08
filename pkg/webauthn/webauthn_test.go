package webauthn

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math/big"
	"testing"
)

func cborHead(major byte, n uint64) []byte {
	switch {
	case n < 24:
		return []byte{(major << 5) | byte(n)}
	case n <= 0xff:
		return []byte{(major << 5) | 24, byte(n)}
	case n <= 0xffff:
		out := []byte{(major << 5) | 25, 0, 0}
		binary.BigEndian.PutUint16(out[1:], uint16(n))
		return out
	default:
		out := []byte{(major << 5) | 26, 0, 0, 0, 0}
		binary.BigEndian.PutUint32(out[1:], uint32(n))
		return out
	}
}

func cborInt(v int64) []byte {
	if v >= 0 {
		return cborHead(0, uint64(v))
	}
	return cborHead(1, uint64(-1-v))
}

func cborBytes(b []byte) []byte {
	return append(cborHead(2, uint64(len(b))), b...)
}

func cborText(s string) []byte {
	return append(cborHead(3, uint64(len(s))), []byte(s)...)
}

func pad32(n *big.Int) []byte {
	b := n.Bytes()
	if len(b) >= 32 {
		return b[len(b)-32:]
	}
	out := make([]byte, 32)
	copy(out[32-len(b):], b)
	return out
}

func buildAttestationObject(rpID string, flags byte, signCount uint32, credID, coseKey, trailingExt []byte) []byte {
	rpHash := sha256.Sum256([]byte(rpID))
	var authData bytes.Buffer
	authData.Write(rpHash[:])
	authData.WriteByte(flags)
	_ = binary.Write(&authData, binary.BigEndian, signCount)
	authData.Write(make([]byte, 16)) // AAGUID
	_ = binary.Write(&authData, binary.BigEndian, uint16(len(credID)))
	authData.Write(credID)
	authData.Write(coseKey)
	authData.Write(trailingExt)

	var att bytes.Buffer
	att.Write(cborHead(5, 3))
	att.Write(cborText("fmt"))
	att.Write(cborText("none"))
	att.Write(cborText("attStmt"))
	att.Write(cborHead(5, 0))
	att.Write(cborText("authData"))
	att.Write(cborBytes(authData.Bytes()))
	return att.Bytes()
}

func buildAssertionAuthData(rpID string, flags byte, signCount uint32) []byte {
	rpHash := sha256.Sum256([]byte(rpID))
	var out bytes.Buffer
	out.Write(rpHash[:])
	out.WriteByte(flags)
	_ = binary.Write(&out, binary.BigEndian, signCount)
	return out.Bytes()
}

func makeClientData(typ, challengeB64, origin string, crossOrigin bool) []byte {
	raw, _ := json.Marshal(map[string]any{
		"type":        typ,
		"challenge":   challengeB64,
		"origin":      origin,
		"crossOrigin": crossOrigin,
	})
	return raw
}

func TestWebAuthnES256EdDSARS256RoundTripAndSecurityChecks(t *testing.T) {
	const (
		rpID   = "signage.example.com"
		origin = "https://signage.example.com"
	)
	chal := make([]byte, 32)
	_, _ = rand.Read(chal)
	chalB64 := EncodeBase64URL(chal)

	// 1. ES256 (P-256) with trailing CBOR extension bytes (ED flag 0x80) and synced backup flags
	ecPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("gen ec key: %v", err)
	}
	var ecCOSE bytes.Buffer
	ecCOSE.Write(cborHead(5, 5))
	ecCOSE.Write(cborInt(1))
	ecCOSE.Write(cborInt(2))
	ecCOSE.Write(cborInt(3))
	ecCOSE.Write(cborInt(int64(AlgES256)))
	ecCOSE.Write(cborInt(-1))
	ecCOSE.Write(cborInt(1))
	ecCOSE.Write(cborInt(-2))
	ecCOSE.Write(cborBytes(pad32(ecPriv.X)))
	ecCOSE.Write(cborInt(-3))
	ecCOSE.Write(cborBytes(pad32(ecPriv.Y)))

	var ext bytes.Buffer
	ext.Write(cborHead(5, 1))
	ext.Write(cborText("credProps"))
	ext.Write(cborHead(5, 1))
	ext.Write(cborText("rk"))
	ext.WriteByte(0xf5) // true

	ecCredID := []byte("cred-es256-resident-1")
	ecReg := RegistrationResponse{
		ID:    EncodeBase64URL(ecCredID),
		RawID: EncodeBase64URL(ecCredID),
		Type:  "public-key",
	}
	ecReg.Response.ClientDataJSON = EncodeBase64URL(makeClientData("webauthn.create", chalB64, origin, false))
	ecReg.Response.AttestationObject = EncodeBase64URL(buildAttestationObject(rpID, flagUP|flagUV|flagBE|flagBS|flagAT|0x80, 0, ecCredID, ecCOSE.Bytes(), ext.Bytes()))

	vc, err := VerifyRegistration(ecReg, chalB64, rpID, origin, true)
	if err != nil {
		t.Fatalf("ES256 VerifyRegistration failed: %v", err)
	}
	if vc.COSEAlg != AlgES256 || !vc.BackupEligible || !vc.BackupState || !vc.UserVerified {
		t.Fatalf("unexpected ES256 verified credential: %+v", vc)
	}

	// Synced passkey assertion with signCount=0 must pass
	authData := buildAssertionAuthData(rpID, flagUP|flagUV|flagBE|flagBS, 0)
	cdJSON := makeClientData("webauthn.get", chalB64, origin, false)
	cdHash := sha256.Sum256(cdJSON)
	signed := append(append([]byte(nil), authData...), cdHash[:]...)
	digest := sha256.Sum256(signed)
	sig, err := ecdsa.SignASN1(rand.Reader, ecPriv, digest[:])
	if err != nil {
		t.Fatalf("sign ec: %v", err)
	}
	ecAssert := AssertionResponse{
		ID:    vc.CredentialID,
		RawID: vc.CredentialID,
		Type:  "public-key",
	}
	ecAssert.Response.ClientDataJSON = EncodeBase64URL(cdJSON)
	ecAssert.Response.AuthenticatorData = EncodeBase64URL(authData)
	ecAssert.Response.Signature = EncodeBase64URL(sig)

	storedEC := StoredCredential{
		CredentialID:   vc.CredentialID,
		PublicKeyB64:   vc.PublicKeyB64,
		COSEAlg:        vc.COSEAlg,
		SignCount:      0,
		BackupEligible: vc.BackupEligible,
	}
	if _, bs, err := VerifyAssertion(ecAssert, storedEC, chalB64, rpID, origin, true); err != nil || !bs {
		t.Fatalf("ES256 VerifyAssertion failed: err=%v bs=%v", err, bs)
	}

	// Negative checks on ES256 assertion
	if _, _, err := VerifyAssertion(ecAssert, storedEC, EncodeBase64URL([]byte("wrong-challenge")), rpID, origin, true); !errors.Is(err, ErrInvalidChallenge) {
		t.Fatalf("expected ErrInvalidChallenge, got %v", err)
	}
	if _, _, err := VerifyAssertion(ecAssert, storedEC, chalB64, "evil.example.com", origin, true); !errors.Is(err, ErrInvalidRPID) {
		t.Fatalf("expected ErrInvalidRPID, got %v", err)
	}
	if _, _, err := VerifyAssertion(ecAssert, storedEC, chalB64, rpID, "https://evil.example.com", true); !errors.Is(err, ErrInvalidOrigin) {
		t.Fatalf("expected ErrInvalidOrigin, got %v", err)
	}
	badSig := ecAssert
	badSig.Response.Signature = EncodeBase64URL(append([]byte(nil), sig[:len(sig)-1]...))
	if _, _, err := VerifyAssertion(badSig, storedEC, chalB64, rpID, origin, true); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature, got %v", err)
	}

	// CrossOrigin=true must fail
	crossOriginAssert := ecAssert
	crossOriginAssert.Response.ClientDataJSON = EncodeBase64URL(makeClientData("webauthn.get", chalB64, origin, true))
	if _, _, err := VerifyAssertion(crossOriginAssert, storedEC, chalB64, rpID, origin, true); !errors.Is(err, ErrInvalidOrigin) {
		t.Fatalf("expected ErrInvalidOrigin for crossOrigin=true, got %v", err)
	}

	// 2. EdDSA (Ed25519) hardware key with signCount clone detection
	edPub, edPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("gen ed25519: %v", err)
	}
	var edCOSE bytes.Buffer
	edCOSE.Write(cborHead(5, 4))
	edCOSE.Write(cborInt(1))
	edCOSE.Write(cborInt(1))
	edCOSE.Write(cborInt(3))
	edCOSE.Write(cborInt(int64(AlgEdDSA)))
	edCOSE.Write(cborInt(-1))
	edCOSE.Write(cborInt(6))
	edCOSE.Write(cborInt(-2))
	edCOSE.Write(cborBytes(edPub))

	edCredID := []byte("cred-ed25519-hw-1")
	edReg := RegistrationResponse{ID: EncodeBase64URL(edCredID), Type: "public-key"}
	edReg.Response.ClientDataJSON = EncodeBase64URL(makeClientData("webauthn.create", chalB64, origin, false))
	edReg.Response.AttestationObject = EncodeBase64URL(buildAttestationObject(rpID, flagUP|flagAT, 10, edCredID, edCOSE.Bytes(), nil))
	edVC, err := VerifyRegistration(edReg, chalB64, rpID, origin, false)
	if err != nil || edVC.COSEAlg != AlgEdDSA || edVC.SignCount != 10 {
		t.Fatalf("EdDSA VerifyRegistration failed: vc=%+v err=%v", edVC, err)
	}

	edStored := StoredCredential{
		CredentialID:   edVC.CredentialID,
		PublicKeyB64:   edVC.PublicKeyB64,
		COSEAlg:        edVC.COSEAlg,
		SignCount:      10,
		BackupEligible: false,
	}
	signEdAssert := func(flags byte, count uint32) AssertionResponse {
		ad := buildAssertionAuthData(rpID, flags, count)
		cd := makeClientData("webauthn.get", chalB64, origin, false)
		h := sha256.Sum256(cd)
		msg := append(append([]byte(nil), ad...), h[:]...)
		a := AssertionResponse{ID: edVC.CredentialID, Type: "public-key"}
		a.Response.ClientDataJSON = EncodeBase64URL(cd)
		a.Response.AuthenticatorData = EncodeBase64URL(ad)
		a.Response.Signature = EncodeBase64URL(ed25519.Sign(edPriv, msg))
		return a
	}

	// Missing UV fails when requireUV=true, passes when requireUV=false
	if _, _, err := VerifyAssertion(signEdAssert(flagUP, 11), edStored, chalB64, rpID, origin, true); !errors.Is(err, ErrUserNotVerified) {
		t.Fatalf("expected ErrUserNotVerified, got %v", err)
	}
	if cnt, _, err := VerifyAssertion(signEdAssert(flagUP, 11), edStored, chalB64, rpID, origin, false); err != nil || cnt != 11 {
		t.Fatalf("expected EdDSA assertion pass with count 11, got cnt=%d err=%v", cnt, err)
	}
	// Missing UP always fails
	if _, _, err := VerifyAssertion(signEdAssert(0, 12), edStored, chalB64, rpID, origin, false); !errors.Is(err, ErrUserNotPresent) {
		t.Fatalf("expected ErrUserNotPresent, got %v", err)
	}
	// Cloned hardware authenticator (signCount <= stored) fails with ErrClonedCredential
	if _, _, err := VerifyAssertion(signEdAssert(flagUP|flagUV, 10), edStored, chalB64, rpID, origin, true); !errors.Is(err, ErrClonedCredential) {
		t.Fatalf("expected ErrClonedCredential, got %v", err)
	}

	// 3. RS256 (2048-bit RSA) round-trip
	rsaPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("gen rsa: %v", err)
	}
	var rsaCOSE bytes.Buffer
	rsaCOSE.Write(cborHead(5, 4))
	rsaCOSE.Write(cborInt(1))
	rsaCOSE.Write(cborInt(3))
	rsaCOSE.Write(cborInt(3))
	rsaCOSE.Write(cborInt(int64(AlgRS256)))
	rsaCOSE.Write(cborInt(-1))
	rsaCOSE.Write(cborBytes(rsaPriv.N.Bytes()))
	rsaCOSE.Write(cborInt(-2))
	rsaCOSE.Write(cborBytes(big.NewInt(int64(rsaPriv.E)).Bytes()))

	rsaCredID := []byte("cred-rs256-tpm-1")
	rsaReg := RegistrationResponse{ID: EncodeBase64URL(rsaCredID), Type: "public-key"}
	rsaReg.Response.ClientDataJSON = EncodeBase64URL(makeClientData("webauthn.create", chalB64, origin, false))
	rsaReg.Response.AttestationObject = EncodeBase64URL(buildAttestationObject(rpID, flagUP|flagUV|flagAT, 1, rsaCredID, rsaCOSE.Bytes(), nil))
	rsaVC, err := VerifyRegistration(rsaReg, chalB64, rpID, origin, true)
	if err != nil || rsaVC.COSEAlg != AlgRS256 {
		t.Fatalf("RS256 VerifyRegistration failed: vc=%+v err=%v", rsaVC, err)
	}
	rsaAD := buildAssertionAuthData(rpID, flagUP|flagUV, 2)
	rsaCD := makeClientData("webauthn.get", chalB64, origin, false)
	rsaCDHash := sha256.Sum256(rsaCD)
	rsaSigned := append(append([]byte(nil), rsaAD...), rsaCDHash[:]...)
	rsaDigest := sha256.Sum256(rsaSigned)
	rsaSig, err := rsa.SignPKCS1v15(rand.Reader, rsaPriv, crypto.SHA256, rsaDigest[:])
	if err != nil {
		t.Fatalf("sign rsa: %v", err)
	}
	rsaAssert := AssertionResponse{ID: rsaVC.CredentialID, Type: "public-key"}
	rsaAssert.Response.ClientDataJSON = EncodeBase64URL(rsaCD)
	rsaAssert.Response.AuthenticatorData = EncodeBase64URL(rsaAD)
	rsaAssert.Response.Signature = EncodeBase64URL(rsaSig)
	rsaStored := StoredCredential{CredentialID: rsaVC.CredentialID, PublicKeyB64: rsaVC.PublicKeyB64, COSEAlg: rsaVC.COSEAlg, SignCount: 1}
	if cnt, _, err := VerifyAssertion(rsaAssert, rsaStored, chalB64, rpID, origin, true); err != nil || cnt != 2 {
		t.Fatalf("RS256 VerifyAssertion failed: cnt=%d err=%v", cnt, err)
	}
}

func FuzzDecodeCBOR(f *testing.F) {
	f.Add([]byte{0xa0})
	f.Add([]byte{0xa1, 0x01, 0x02})
	f.Add([]byte{0x83, 0x01, 0x20, 0x62, 'o', 'k'})
	f.Add([]byte{0xbf, 0xff})
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _, _ = DecodeFirst(data)
	})
}
