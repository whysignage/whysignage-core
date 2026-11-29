package enterprise

import (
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
	ClientID         string `json:"client_id"`
	ClientSecret     string `json:"client_secret,omitempty"`
	AuthorizeURL     string `json:"authorize_url"`
	TokenURL         string `json:"token_url"`
	UserinfoURL      string `json:"userinfo_url,omitempty"`
	RedirectURI      string `json:"redirect_uri"`
	Scopes           string `json:"scopes"` // e.g. "openid profile email"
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

	// Fallback: inspect id_token JWT claims
	if parts := strings.Split(tok.IDToken, "."); len(parts) == 3 {
		payload, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err == nil {
			var claims SSOIdentity
			if err := json.Unmarshal(payload, &claims); err == nil && claims.Email != "" {
				if claims.Name == "" {
					claims.Name = strings.Split(claims.Email, "@")[0]
				}
				return claims, nil
			}
		}
	}
	return SSOIdentity{}, errors.New("oidc identity missing email claim")
}

type samlResponseXML struct {
	XMLName   xml.Name         `xml:"Response"`
	Assertion samlAssertionXML `xml:"Assertion"`
}

type samlAssertionXML struct {
	Subject struct {
		NameID string `xml:"NameID"`
	} `xml:"Subject"`
	Conditions struct {
		NotOnOrAfter string `xml:"NotOnOrAfter,attr"`
	} `xml:"Conditions"`
	AttributeStatement struct {
		Attributes []struct {
			Name   string   `xml:"Name,attr"`
			Values []string `xml:"AttributeValue"`
		} `xml:"Attribute"`
	} `xml:"AttributeStatement"`
}

// ParseSAMLResponse parses raw or base64-encoded SAML 2.0 XML responses and validates NotOnOrAfter condition.
func ParseSAMLResponse(rawOrB64 []byte, now time.Time) (SSOIdentity, error) {
	trimmed := strings.TrimSpace(string(rawOrB64))
	if trimmed == "" {
		return SSOIdentity{}, errors.New("empty SAMLResponse")
	}
	xmlBytes := []byte(trimmed)
	if !strings.HasPrefix(trimmed, "<") {
		decoded, err := base64.StdEncoding.DecodeString(trimmed)
		if err != nil {
			return SSOIdentity{}, fmt.Errorf("invalid base64 SAMLResponse: %w", err)
		}
		xmlBytes = decoded
	}

	var doc samlResponseXML
	if err := xml.Unmarshal(xmlBytes, &doc); err != nil {
		return SSOIdentity{}, fmt.Errorf("invalid SAMLResponse XML: %w", err)
	}
	if notAfter := strings.TrimSpace(doc.Assertion.Conditions.NotOnOrAfter); notAfter != "" {
		exp, err := time.Parse(time.RFC3339, notAfter)
		if err != nil {
			return SSOIdentity{}, fmt.Errorf("invalid SAML NotOnOrAfter: %w", err)
		}
		if !now.UTC().Before(exp) {
			return SSOIdentity{}, errors.New("SAML assertion expired")
		}
	}

	id := SSOIdentity{Email: strings.TrimSpace(doc.Assertion.Subject.NameID)}
	for _, attr := range doc.Assertion.AttributeStatement.Attributes {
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
		return SSOIdentity{}, errors.New("SAML assertion missing NameID/email")
	}
	if id.Name == "" {
		id.Name = strings.Split(id.Email, "@")[0]
	}
	return id, nil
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
