package enterprise

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

func generateTestRSACert(t *testing.T) (*rsa.PrivateKey, []byte) {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test-idp.whysignage.local"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return priv, pemBytes
}

func TestSAMLXMLDSigVerification(t *testing.T) {
	priv, certPEM := generateTestRSACert(t)
	now := time.Date(2026, 11, 26, 15, 25, 0, 0, time.UTC)
	inner := `<Subject><NameID>sec.officer@acme.com</NameID></Subject><Conditions NotOnOrAfter="` + now.Add(30*time.Minute).Format(time.RFC3339) + `"/>`
	signedXML := SignSAMLAssertionForTest(inner, priv)

	id, err := VerifySAMLResponseWithCert([]byte(signedXML), certPEM, now)
	if err != nil || id.Email != "sec.officer@acme.com" {
		t.Fatalf("expected verified SAML assertion, got id=%+v err=%v", id, err)
	}

	// Tampering Subject after signing must be rejected
	tampered := strings.Replace(signedXML, "sec.officer@acme.com", "attacker@evil.com", 1)
	if _, err := VerifySAMLResponseWithCert([]byte(tampered), certPEM, now); err == nil {
		t.Fatalf("expected SAML XML-DSig tamper rejection")
	}

	// Wrong certificate must reject
	_, otherCert := generateTestRSACert(t)
	if _, err := VerifySAMLResponseWithCert([]byte(signedXML), otherCert, now); err == nil {
		t.Fatalf("expected SAML rejection with wrong IdP cert")
	}
}

func TestAuthenticateLDAPMockServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock ldap: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				buf := make([]byte, 512)
				n, err := conn.Read(buf)
				if err != nil || n == 0 {
					return
				}
				payload := buf[:n]
				var resultCode byte = 49 // invalidCredentials
				if bytes.Contains(payload, []byte("uid=mario,dc=acme,dc=it")) && bytes.Contains(payload, []byte("SecretPass!")) {
					resultCode = 0 // success
				}
				// Minimal LDAPv3 BindResponse: SEQUENCE { messageID=1, APPLICATION 1 { ENUMERATED resultCode, matchedDN="", diagnostic="" } }
				bindResp := wrapBERTLV(0x61, []byte{0x0a, 0x01, resultCode, 0x04, 0x00, 0x04, 0x00})
				msg := append(wrapBERTLV(0x02, []byte{0x01}), bindResp...)
				_, _ = conn.Write(wrapBERTLV(0x30, msg))
			}(c)
		}
	}()

	cfg := LDAPConfig{
		Address:        ln.Addr().String(),
		BaseDN:         "dc=acme,dc=it",
		UserDNTemplate: "uid=%s,dc=acme,dc=it",
		EmailDomain:    "acme.it",
	}
	id, err := AuthenticateLDAP(context.Background(), cfg, "mario", "SecretPass!")
	if err != nil || id.Email != "mario@acme.it" {
		t.Fatalf("expected LDAP success, got id=%+v err=%v", id, err)
	}

	if _, err := AuthenticateLDAP(context.Background(), cfg, "mario", "WrongPass"); err == nil {
		t.Fatalf("expected LDAP error on wrong password")
	}
}
