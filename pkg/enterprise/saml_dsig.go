package enterprise

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"
)

type samlSignedDoc struct {
	XMLName   xml.Name `xml:"Response"`
	Assertion struct {
		RawXML     string `xml:",innerxml"`
		Subject    struct {
			NameID string `xml:"NameID"`
		} `xml:"Subject"`
		Conditions struct {
			NotOnOrAfter string `xml:"NotOnOrAfter,attr"`
		} `xml:"Conditions"`
		Signature *struct {
			SignedInfo struct {
				CanonicalXML string `xml:",innerxml"`
				Reference    struct {
					DigestValue string `xml:"DigestValue"`
				} `xml:"Reference"`
			} `xml:"SignedInfo"`
			SignatureValue string `xml:"SignatureValue"`
		} `xml:"Signature"`
	} `xml:"Assertion"`
}

// VerifySAMLResponseWithCert verifies RSA-SHA256 XML-DSig on a SAML 2.0 Assertion against certPEM.
func VerifySAMLResponseWithCert(rawOrB64 []byte, certPEM []byte, now time.Time) (SSOIdentity, error) {
	id, _, _, err := VerifySAMLResponseStrict(rawOrB64, certPEM, "", true, now)
	return id, err
}

// VerifySAMLResponseStrict enforces XML-DSig unless allowUnsigned is explicitly set, validates Audience/NotBefore/NotOnOrAfter,
// and returns the parsed identity plus Assertion ID and NotOnOrAfter for anti-replay tracking.
func VerifySAMLResponseStrict(rawOrB64, certPEM []byte, expectedAudience string, allowUnsigned bool, now time.Time) (SSOIdentity, string, string, error) {
	if len(strings.TrimSpace(string(certPEM))) == 0 {
		if !allowUnsigned {
			return SSOIdentity{}, "", "", errors.New("SAML IdP certificate (idp_cert_pem) required")
		}
		return ParseSAMLResponseDetailed(rawOrB64, expectedAudience, now)
	}

	trimmed := strings.TrimSpace(string(rawOrB64))
	if trimmed == "" {
		return SSOIdentity{}, "", "", errors.New("empty SAMLResponse")
	}
	xmlBytes := []byte(trimmed)
	if !strings.HasPrefix(trimmed, "<") {
		decoded, err := base64.StdEncoding.DecodeString(trimmed)
		if err != nil {
			return SSOIdentity{}, "", "", fmt.Errorf("invalid base64 SAMLResponse: %w", err)
		}
		xmlBytes = decoded
	}

	cert, err := parsePEMCert(certPEM)
	if err != nil {
		return SSOIdentity{}, "", "", err
	}
	rsaPub, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return SSOIdentity{}, "", "", errors.New("IdP certificate is not RSA")
	}

	var doc samlSignedDoc
	if err := xml.Unmarshal(xmlBytes, &doc); err != nil {
		return SSOIdentity{}, "", "", fmt.Errorf("invalid SAML XML: %w", err)
	}
	if doc.Assertion.Signature == nil {
		return SSOIdentity{}, "", "", errors.New("missing XML-DSig <Signature> inside SAML Assertion")
	}

	sigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(doc.Assertion.Signature.SignatureValue))
	if err != nil {
		return SSOIdentity{}, "", "", fmt.Errorf("invalid SAML SignatureValue encoding: %w", err)
	}

	// Extract canonical <SignedInfo>...</SignedInfo> span cleanly
	signedInfoXML, err := extractElement(string(xmlBytes), "SignedInfo")
	if err != nil {
		return SSOIdentity{}, "", "", err
	}
	sum := sha256.Sum256([]byte(signedInfoXML))
	if err := rsa.VerifyPKCS1v15(rsaPub, crypto.SHA256, sum[:], sigBytes); err != nil {
		return SSOIdentity{}, "", "", errors.New("SAML XML-DSig RSA-SHA256 signature verification failed")
	}

	// Verify Reference DigestValue if present against canonical assertion without Signature
	if digestB64 := strings.TrimSpace(doc.Assertion.Signature.SignedInfo.Reference.DigestValue); digestB64 != "" {
		sigBlock, _ := extractElement(string(xmlBytes), "Signature")
		assertionWithoutSig, _ := extractElement(strings.Replace(string(xmlBytes), sigBlock, "", 1), "Assertion")
		aSum := sha256.Sum256([]byte(strings.TrimSpace(assertionWithoutSig)))
		if base64.StdEncoding.EncodeToString(aSum[:]) != digestB64 {
			return SSOIdentity{}, "", "", errors.New("SAML Assertion digest mismatch (XML tampered)")
		}
	}

	return ParseSAMLResponseDetailed(xmlBytes, expectedAudience, now)
}

// SignSAMLAssertionForTest wraps an <Assertion> body inside a signed <Response> using RSA-SHA256.
func SignSAMLAssertionForTest(assertionInnerXML string, priv *rsa.PrivateKey) string {
	assertionCanonical := "<Assertion>" + strings.TrimSpace(assertionInnerXML) + "</Assertion>"
	aDigest := sha256.Sum256([]byte(assertionCanonical))
	digestB64 := base64.StdEncoding.EncodeToString(aDigest[:])

	signedInfo := fmt.Sprintf(
		`<SignedInfo><CanonicalizationMethod Algorithm="http://www.w3.org/2001/10/xml-exc-c14n#"/><SignatureMethod Algorithm="http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"/><Reference URI=""><DigestMethod Algorithm="http://www.w3.org/2001/04/xmlenc#sha256"/><DigestValue>%s</DigestValue></Reference></SignedInfo>`,
		digestB64,
	)
	siSum := sha256.Sum256([]byte(signedInfo))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, siSum[:])
	sigB64 := base64.StdEncoding.EncodeToString(sig)

	return fmt.Sprintf(
		`<Response><Assertion>%s<Signature>%s<SignatureValue>%s</SignatureValue></Signature></Assertion></Response>`,
		strings.TrimSpace(assertionInnerXML), signedInfo, sigB64,
	)
}

func parsePEMCert(pemData []byte) (*x509.Certificate, error) {
	// Support either full PEM block or raw base64 DER
	trimmed := strings.TrimSpace(string(pemData))
	if strings.Contains(trimmed, "BEGIN CERTIFICATE") {
		start := strings.Index(trimmed, "-----BEGIN CERTIFICATE-----")
		end := strings.Index(trimmed, "-----END CERTIFICATE-----")
		if start < 0 || end <= start {
			return nil, errors.New("malformed PEM certificate")
		}
		b64 := strings.ReplaceAll(trimmed[start+len("-----BEGIN CERTIFICATE-----"):end], "\n", "")
		b64 = strings.ReplaceAll(b64, "\r", "")
		trimmed = strings.TrimSpace(b64)
	}
	der, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid certificate base64: %w", err)
	}
	return x509.ParseCertificate(der)
}

func extractElement(xmlStr, localName string) (string, error) {
	openTag := "<" + localName
	closeTag := "</" + localName + ">"
	sIdx := strings.Index(xmlStr, openTag)
	if sIdx < 0 {
		openTag = "<ds:" + localName
		closeTag = "</ds:" + localName + ">"
		sIdx = strings.Index(xmlStr, openTag)
	}
	if sIdx < 0 {
		return "", fmt.Errorf("element <%s> not found", localName)
	}
	eIdx := strings.Index(xmlStr[sIdx:], closeTag)
	if eIdx < 0 {
		return "", fmt.Errorf("closing </%s> not found", localName)
	}
	return xmlStr[sIdx : sIdx+eIdx+len(closeTag)], nil
}
