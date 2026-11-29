package enterprise

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"
)

type samlSigRefXML struct {
	URI         string `xml:"URI,attr"`
	DigestValue string `xml:"DigestValue"`
}

type samlSignatureXML struct {
	SignedInfo struct {
		Reference samlSigRefXML `xml:"Reference"`
	} `xml:"SignedInfo"`
	SignatureValue string `xml:"SignatureValue"`
}

type samlAssertionDoc struct {
	ID         string `xml:"ID,attr"`
	RawXML     string `xml:",innerxml"`
	Subject    struct {
		NameID string `xml:"NameID"`
	} `xml:"Subject"`
	Conditions struct {
		NotOnOrAfter string `xml:"NotOnOrAfter,attr"`
	} `xml:"Conditions"`
	Signature *samlSignatureXML `xml:"Signature"`
}

type samlSignedDoc struct {
	XMLName    xml.Name           `xml:"Response"`
	ID         string             `xml:"ID,attr"`
	Signature  *samlSignatureXML  `xml:"Signature"`
	Assertions []samlAssertionDoc `xml:"Assertion"`
}

var interTagWSRe = regexp.MustCompile(`>\s+<`)

func canonicalizeXMLFragment(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = interTagWSRe.ReplaceAllString(s, "><")
	return s
}

// canonicalizeExclusiveXML performs normalized Exclusive XML Canonicalization (sorted attributes, stripped enveloped <Signature>, expanded empty tags).
func canonicalizeExclusiveXML(raw string) string {
	dec := xml.NewDecoder(strings.NewReader(strings.TrimSpace(raw)))
	var buf bytes.Buffer
	sigDepth := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return canonicalizeXMLFragment(raw)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "Signature" && sigDepth == 0 {
				sigDepth = 1
				continue
			}
			if sigDepth > 0 {
				sigDepth++
				continue
			}
			name := t.Name.Local
			if t.Name.Space != "" {
				// Preserve prefixed element name if present
				name = t.Name.Local
			}
			buf.WriteByte('<')
			buf.WriteString(name)
			attrs := make([]xml.Attr, len(t.Attr))
			copy(attrs, t.Attr)
			sort.Slice(attrs, func(i, j int) bool {
				ai, aj := attrs[i], attrs[j]
				iNS := ai.Name.Local == "xmlns" || ai.Name.Space == "xmlns"
				jNS := aj.Name.Local == "xmlns" || aj.Name.Space == "xmlns"
				if iNS != jNS {
					return iNS
				}
				if ai.Name.Space != aj.Name.Space {
					return ai.Name.Space < aj.Name.Space
				}
				return ai.Name.Local < aj.Name.Local
			})
			for _, a := range attrs {
				attrName := a.Name.Local
				if a.Name.Space != "" && a.Name.Space != "xmlns" {
					attrName = a.Name.Space + ":" + a.Name.Local
				} else if a.Name.Space == "xmlns" {
					attrName = "xmlns:" + a.Name.Local
				}
				buf.WriteByte(' ')
				buf.WriteString(attrName)
				buf.WriteString(`="`)
				_ = xml.EscapeText(&buf, []byte(a.Value))
				buf.WriteByte('"')
			}
			buf.WriteByte('>')
		case xml.EndElement:
			if sigDepth > 0 {
				sigDepth--
				continue
			}
			buf.WriteString("</")
			buf.WriteString(t.Name.Local)
			buf.WriteByte('>')
		case xml.CharData:
			if sigDepth > 0 {
				continue
			}
			s := strings.TrimSpace(string(t))
			if s != "" {
				_ = xml.EscapeText(&buf, []byte(s))
			}
		}
	}
	return buf.String()
}

func extractElementLocal(xmlStr, localName string) (string, error) {
	// Match <localName...> or <prefix:localName...> through its matching closing tag.
	openPrefix := -1
	var matchedPrefix string
	for i := 0; i < len(xmlStr); i++ {
		if xmlStr[i] != '<' || i+1 >= len(xmlStr) {
			continue
		}
		if xmlStr[i+1] == '/' || xmlStr[i+1] == '?' || xmlStr[i+1] == '!' {
			continue
		}
		end := strings.IndexAny(xmlStr[i+1:], " \t\r\n/>")
		if end < 0 {
			continue
		}
		tagName := xmlStr[i+1 : i+1+end]
		if tagName == localName {
			openPrefix = i
			matchedPrefix = ""
			break
		}
		if colon := strings.IndexByte(tagName, ':'); colon > 0 && tagName[colon+1:] == localName {
			openPrefix = i
			matchedPrefix = tagName[:colon+1]
			break
		}
	}
	if openPrefix < 0 {
		return "", fmt.Errorf("element <%s> not found", localName)
	}
	closeTag := "</" + matchedPrefix + localName + ">"
	eIdx := strings.Index(xmlStr[openPrefix:], closeTag)
	if eIdx < 0 {
		return "", fmt.Errorf("closing %s not found", closeTag)
	}
	return xmlStr[openPrefix : openPrefix+eIdx+len(closeTag)], nil
}

// VerifySAMLResponseWithCert verifies RSA-SHA256 XML-DSig on a SAML 2.0 Assertion against certPEM.
func VerifySAMLResponseWithCert(rawOrB64 []byte, certPEM []byte, now time.Time) (SSOIdentity, error) {
	id, _, _, err := VerifySAMLResponseStrict(rawOrB64, certPEM, "", true, now)
	return id, err
}

// VerifySAMLResponseStrict enforces XML-DSig unless allowUnsigned is explicitly set, validates Audience/NotBefore/NotOnOrAfter,
// binds Reference URI targets against XSW attacks, and returns Assertion ID and NotOnOrAfter for anti-replay tracking.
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
	if len(doc.Assertions) != 1 {
		return SSOIdentity{}, "", "", fmt.Errorf("SAML Response must contain exactly 1 Assertion (got %d)", len(doc.Assertions))
	}
	assertion := doc.Assertions[0]
	sigObj := assertion.Signature
	sigScope := "Assertion"
	if sigObj == nil && doc.Signature != nil {
		sigObj = doc.Signature
		sigScope = "Response"
	}
	if sigObj == nil {
		return SSOIdentity{}, "", "", errors.New("missing XML-DSig <Signature> inside SAML Response/Assertion")
	}

	sigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigObj.SignatureValue))
	if err != nil {
		return SSOIdentity{}, "", "", fmt.Errorf("invalid SAML SignatureValue encoding: %w", err)
	}

	signedInfoXML, err := extractElementLocal(string(xmlBytes), "SignedInfo")
	if err != nil {
		return SSOIdentity{}, "", "", err
	}
	verified := false
	for _, candidate := range []string{signedInfoXML, canonicalizeXMLFragment(signedInfoXML), canonicalizeExclusiveXML(signedInfoXML)} {
		sum := sha256.Sum256([]byte(candidate))
		if rsa.VerifyPKCS1v15(rsaPub, crypto.SHA256, sum[:], sigBytes) == nil {
			verified = true
			break
		}
	}
	if !verified {
		return SSOIdentity{}, "", "", errors.New("SAML XML-DSig RSA-SHA256 signature verification failed")
	}

	digestB64 := strings.TrimSpace(sigObj.SignedInfo.Reference.DigestValue)
	if digestB64 == "" {
		return SSOIdentity{}, "", "", errors.New("SAML XML-DSig Reference DigestValue is required")
	}
	refURI := strings.TrimSpace(sigObj.SignedInfo.Reference.URI)
	if strings.HasPrefix(refURI, "#") {
		targetID := strings.TrimPrefix(refURI, "#")
		if sigScope == "Assertion" && assertion.ID != "" && assertion.ID != targetID {
			return SSOIdentity{}, "", "", errors.New("SAML Reference URI does not match Assertion ID (XSW protection)")
		}
		if sigScope == "Response" && doc.ID != "" && doc.ID != targetID {
			return SSOIdentity{}, "", "", errors.New("SAML Reference URI does not match Response ID (XSW protection)")
		}
	}

	sigBlock, _ := extractElementLocal(string(xmlBytes), "Signature")
	strippedXML := strings.Replace(string(xmlBytes), sigBlock, "", 1)
	targetElem, err := extractElementLocal(strippedXML, sigScope)
	if err != nil {
		return SSOIdentity{}, "", "", err
	}
	digestMatched := false
	for _, candidate := range []string{strings.TrimSpace(targetElem), canonicalizeXMLFragment(targetElem), canonicalizeExclusiveXML(targetElem)} {
		aSum := sha256.Sum256([]byte(candidate))
		if base64.StdEncoding.EncodeToString(aSum[:]) == digestB64 {
			digestMatched = true
			break
		}
	}
	if !digestMatched {
		return SSOIdentity{}, "", "", errors.New("SAML Assertion digest mismatch (XML tampered)")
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
