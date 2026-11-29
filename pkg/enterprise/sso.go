package enterprise

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// OIDCConfig configures an OpenID Connect PKCE enterprise IdP.
type OIDCConfig struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
	AuthorizeURL string `json:"authorize_url"`
	TokenURL     string `json:"token_url"`
	UserinfoURL  string `json:"userinfo_url,omitempty"`
	JWKSURL      string `json:"jwks_url,omitempty"`
	Issuer       string `json:"issuer,omitempty"`
	RedirectURI  string `json:"redirect_uri"`
	Scopes       string `json:"scopes"` // e.g. "openid profile email"
}

// SSOIdentity holds normalized authenticated user attributes from OIDC or SAML 2.0.
type SSOIdentity struct {
	Email  string   `json:"email"`
	Name   string   `json:"name"`
	Groups []string `json:"groups,omitempty"`
}

// BuildOIDCAuthorizeURL constructs the RFC 7636 PKCE S256 authorization URL.
func BuildOIDCAuthorizeURL(cfg OIDCConfig, state, codeVerifier string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(cfg.AuthorizeURL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("invalid OIDC authorize_url")
	}
	sum := sha256.Sum256([]byte(codeVerifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	scopes := strings.TrimSpace(cfg.Scopes)
	if scopes == "" {
		scopes = "openid profile email"
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", cfg.RedirectURI)
	q.Set("scope", scopes)
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// ExchangeOIDCCode exchanges an authorization code at TokenURL and resolves user email/name from UserinfoURL or id_token.
func ExchangeOIDCCode(ctx context.Context, client *http.Client, cfg OIDCConfig, code, codeVerifier string) (SSOIdentity, error) {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", cfg.RedirectURI)
	form.Set("client_id", cfg.ClientID)
	if cfg.ClientSecret != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}
	if codeVerifier != "" {
		form.Set("code_verifier", codeVerifier)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return SSOIdentity{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return SSOIdentity{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		return SSOIdentity{}, fmt.Errorf("oidc token exchange failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil {
		return SSOIdentity{}, err
	}

	if cfg.UserinfoURL != "" && tok.AccessToken != "" {
		uReq, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.UserinfoURL, nil)
		if err == nil {
			uReq.Header.Set("Authorization", "Bearer "+tok.AccessToken)
			if uResp, err := client.Do(uReq); err == nil {
				defer uResp.Body.Close()
				if uResp.StatusCode == http.StatusOK {
					var id SSOIdentity
					if err := json.NewDecoder(uResp.Body).Decode(&id); err == nil && id.Email != "" {
						if id.Name == "" {
							id.Name = strings.Split(id.Email, "@")[0]
						}
						return id, nil
					}
				}
			}
		}
	}

	if strings.TrimSpace(tok.IDToken) != "" {
		if strings.TrimSpace(cfg.JWKSURL) == "" {
			return SSOIdentity{}, errors.New("oidc jwks_url required to cryptographically verify id_token")
		}
		jReq, jReqErr := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(cfg.JWKSURL), nil)
		if jReqErr != nil {
			return SSOIdentity{}, jReqErr
		}
		jResp, jErr := client.Do(jReq)
		if jErr != nil {
			return SSOIdentity{}, fmt.Errorf("failed fetching OIDC JWKS: %w", jErr)
		}
		jwksRaw, _ := io.ReadAll(io.LimitReader(jResp.Body, 512<<10))
		jResp.Body.Close()
		if jResp.StatusCode != http.StatusOK {
			return SSOIdentity{}, fmt.Errorf("oidc jwks fetch returned %d", jResp.StatusCode)
		}
		return VerifyIDToken(tok.IDToken, jwksRaw, cfg.ClientID, cfg.Issuer, time.Now().UTC())
	}

	return SSOIdentity{}, errors.New("oidc userinfo or verified JWKS id_token required")
}

type samlResponseXML struct {
	XMLName    xml.Name           `xml:"Response"`
	Assertions []samlAssertionXML `xml:"Assertion"`
}

type samlAssertionXML struct {
	ID      string `xml:"ID,attr"`
	Subject struct {
		NameID string `xml:"NameID"`
	} `xml:"Subject"`
	Conditions struct {
		NotBefore           string `xml:"NotBefore,attr"`
		NotOnOrAfter        string `xml:"NotOnOrAfter,attr"`
		AudienceRestriction struct {
			Audiences []string `xml:"Audience"`
		} `xml:"AudienceRestriction"`
	} `xml:"Conditions"`
	AttributeStatement struct {
		Attributes []struct {
			Name   string   `xml:"Name,attr"`
			Values []string `xml:"AttributeValue"`
		} `xml:"Attribute"`
	} `xml:"AttributeStatement"`
}

// ParseSAMLResponse parses raw or base64-encoded SAML 2.0 XML responses and validates NotBefore / NotOnOrAfter.
func ParseSAMLResponse(rawOrB64 []byte, now time.Time) (SSOIdentity, error) {
	id, _, _, err := ParseSAMLResponseDetailed(rawOrB64, "", now)
	return id, err
}

// ParseSAMLResponseDetailed parses a SAML 2.0 Response, enforcing NotBefore, NotOnOrAfter, optional AudienceRestriction,
// and returning assertion ID + expiry timestamp for anti-replay protection.
func ParseSAMLResponseDetailed(rawOrB64 []byte, expectedAudience string, now time.Time) (SSOIdentity, string, string, error) {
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

	var doc samlResponseXML
	if err := xml.Unmarshal(xmlBytes, &doc); err != nil {
		return SSOIdentity{}, "", "", fmt.Errorf("invalid SAMLResponse XML: %w", err)
	}
	if len(doc.Assertions) != 1 {
		return SSOIdentity{}, "", "", fmt.Errorf("SAMLResponse must contain exactly 1 Assertion (got %d)", len(doc.Assertions))
	}
	assertion := doc.Assertions[0]
	if notBefore := strings.TrimSpace(assertion.Conditions.NotBefore); notBefore != "" {
		nb, err := time.Parse(time.RFC3339, notBefore)
		if err != nil {
			return SSOIdentity{}, "", "", fmt.Errorf("invalid SAML NotBefore: %w", err)
		}
		if now.UTC().Add(2 * time.Minute).Before(nb) {
			return SSOIdentity{}, "", "", errors.New("SAML assertion not yet valid")
		}
	}
	notAfterStr := strings.TrimSpace(assertion.Conditions.NotOnOrAfter)
	if notAfterStr != "" {
		exp, err := time.Parse(time.RFC3339, notAfterStr)
		if err != nil {
			return SSOIdentity{}, "", "", fmt.Errorf("invalid SAML NotOnOrAfter: %w", err)
		}
		if !now.UTC().Before(exp) {
			return SSOIdentity{}, "", "", errors.New("SAML assertion expired")
		}
	}
	if expAud := strings.TrimSpace(expectedAudience); expAud != "" && len(assertion.Conditions.AudienceRestriction.Audiences) > 0 {
		matched := false
		for _, aud := range assertion.Conditions.AudienceRestriction.Audiences {
			if strings.TrimSpace(aud) == expAud {
				matched = true
				break
			}
		}
		if !matched {
			return SSOIdentity{}, "", "", errors.New("SAML assertion audience mismatch")
		}
	}

	id := SSOIdentity{Email: strings.TrimSpace(assertion.Subject.NameID)}
	for _, attr := range assertion.AttributeStatement.Attributes {
		low := strings.ToLower(attr.Name)
		if len(attr.Values) == 0 {
			continue
		}
		switch {
		case strings.Contains(low, "email") || low == "mail":
			if id.Email == "" {
				id.Email = strings.TrimSpace(attr.Values[0])
			}
		case strings.Contains(low, "displayname") || strings.Contains(low, "name") || low == "cn":
			if id.Name == "" {
				id.Name = strings.TrimSpace(attr.Values[0])
			}
		case strings.Contains(low, "group") || strings.Contains(low, "role"):
			for _, g := range attr.Values {
				id.Groups = append(id.Groups, strings.TrimSpace(g))
			}
		}
	}
	if id.Email == "" {
		return SSOIdentity{}, "", "", errors.New("SAML assertion missing NameID/email")
	}
	if id.Name == "" {
		id.Name = strings.Split(id.Email, "@")[0]
	}
	return id, strings.TrimSpace(assertion.ID), notAfterStr, nil
}

// BuildSAMLAuthnRequestURL constructs a SAML 2.0 HTTP-Redirect AuthnRequest URL pointing to ssoURL.
func BuildSAMLAuthnRequestURL(ssoURL, issuerEntityID, acsURL, requestID string, now time.Time) (string, error) {
	u, err := url.Parse(strings.TrimSpace(ssoURL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("invalid SAML sso_url")
	}
	if requestID == "" {
		requestID = "id-ws-req"
	}
	reqXML := fmt.Sprintf(
		`<samlp:AuthnRequest xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="%s" Version="2.0" IssueInstant="%s" ProtocolBinding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" AssertionConsumerServiceURL="%s"><saml:Issuer>%s</saml:Issuer></samlp:AuthnRequest>`,
		requestID, now.UTC().Format(time.RFC3339), acsURL, issuerEntityID,
	)
	var compressed bytes.Buffer
	fw, err := flate.NewWriter(&compressed, flate.DefaultCompression)
	if err != nil {
		return "", err
	}
	_, _ = fw.Write([]byte(reqXML))
	_ = fw.Close()

	q := u.Query()
	q.Set("SAMLRequest", base64.StdEncoding.EncodeToString(compressed.Bytes()))
	u.RawQuery = q.Encode()
	return u.String(), nil
}

type samlEntityDescriptor struct {
	XMLName         xml.Name         `xml:"md:EntityDescriptor"`
	XmlnsMD         string           `xml:"xmlns:md,attr"`
	EntityID        string           `xml:"entityID,attr"`
	SPSSODescriptor samlSPSSODesc    `xml:"md:SPSSODescriptor"`
}

type samlSPSSODesc struct {
	AuthnRequestsSigned        string                `xml:"AuthnRequestsSigned,attr"`
	WantAssertionsSigned       string                `xml:"WantAssertionsSigned,attr"`
	ProtocolSupportEnumeration string                `xml:"protocolSupportEnumeration,attr"`
	NameIDFormat               string                `xml:"md:NameIDFormat"`
	AssertionConsumerService   samlAssertionConsumer `xml:"md:AssertionConsumerService"`
}

type samlAssertionConsumer struct {
	Binding   string `xml:"Binding,attr"`
	Location  string `xml:"Location,attr"`
	Index     string `xml:"index,attr"`
	IsDefault string `xml:"isDefault,attr"`
}

// BuildSAMLSPMetadataXML generates OASIS SAML 2.0 Service Provider EntityDescriptor XML.
func BuildSAMLSPMetadataXML(entityID, acsURL string) ([]byte, error) {
	entityID = strings.TrimSpace(entityID)
	acsURL = strings.TrimSpace(acsURL)
	if entityID == "" || acsURL == "" {
		return nil, errors.New("entityID and acsURL required for SAML metadata")
	}
	doc := samlEntityDescriptor{
		XmlnsMD:  "urn:oasis:names:tc:SAML:2.0:metadata",
		EntityID: entityID,
		SPSSODescriptor: samlSPSSODesc{
			AuthnRequestsSigned:        "false",
			WantAssertionsSigned:       "true",
			ProtocolSupportEnumeration: "urn:oasis:names:tc:SAML:2.0:protocol",
			NameIDFormat:               "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress",
			AssertionConsumerService: samlAssertionConsumer{
				Binding:   "urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST",
				Location:  acsURL,
				Index:     "1",
				IsDefault: "true",
			},
		},
	}
	body, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), body...), nil
}
