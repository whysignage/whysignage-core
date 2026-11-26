package enterprise

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
)

func TestLicenseSigningAndVerification(t *testing.T) {
	pub, priv, err := wscrypto.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatalf("GenerateEd25519Keypair: %v", err)
	}
	now := time.Date(2026, 11, 26, 15, 0, 0, 0, time.UTC)
	signed, err := SignLicense(LicenseClaims{
		LicenseID:    "lic-001",
		OrgName:      "Acme Corp",
		Tier:         "enterprise",
		Features:     []string{"multi_tenant", "sso", "white_label", "s3_cas"},
		MaxDevices:   5000,
		MaxTenants:   50,
		ExpiresAtUTC: now.Add(24 * time.Hour).Format(time.RFC3339),
	}, priv)
	if err != nil {
		t.Fatalf("SignLicense failed: %v", err)
	}
	got, err := VerifyLicense(signed, pub, now)
	if err != nil || got.OrgName != "Acme Corp" || got.MaxTenants != 50 {
		t.Fatalf("VerifyLicense unexpected: got=%+v err=%v", got, err)
	}
	if _, err := VerifyLicense(signed, pub, now.Add(48*time.Hour)); err == nil {
		t.Fatalf("expected expired license error")
	}
}

func TestOIDCPKCEAndSAMLResponseParser(t *testing.T) {
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"tok-123"}`))
		case "/userinfo":
			_, _ = w.Write([]byte(`{"email":"sso.user@acme.com","name":"SSO User","groups":["admins"]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer idp.Close()

	cfg := OIDCConfig{
		ClientID:     "whysignage-web",
		AuthorizeURL: idp.URL + "/authorize",
		TokenURL:     idp.URL + "/token",
		UserinfoURL:  idp.URL + "/userinfo",
		RedirectURI:  "https://signage.acme.com/sso/callback",
	}
	authURL, err := BuildOIDCAuthorizeURL(cfg, "state-1", "verifier-12345")
	if err != nil || !strings.Contains(authURL, "code_challenge_method=S256") {
		t.Fatalf("unexpected OIDC authorize URL: %q err=%v", authURL, err)
	}

	id, err := ExchangeOIDCCode(context.Background(), idp.Client(), cfg, "code-abc", "verifier-12345")
	if err != nil || id.Email != "sso.user@acme.com" || id.Name != "SSO User" {
		t.Fatalf("OIDC exchange unexpected: id=%+v err=%v", id, err)
	}

	now := time.Date(2026, 11, 26, 15, 0, 0, 0, time.UTC)
	samlXML := `<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion">
  <saml:Assertion>
    <saml:Subject><saml:NameID>saml.admin@acme.com</saml:NameID></saml:Subject>
    <saml:Conditions NotOnOrAfter="` + now.Add(15*time.Minute).Format(time.RFC3339) + `"/>
    <saml:AttributeStatement>
      <saml:Attribute Name="displayName"><saml:AttributeValue>SAML Admin</saml:AttributeValue></saml:Attribute>
      <saml:Attribute Name="role"><saml:AttributeValue>super_admin</saml:AttributeValue></saml:Attribute>
    </saml:AttributeStatement>
  </saml:Assertion>
</samlp:Response>`
	encoded := base64.StdEncoding.EncodeToString([]byte(samlXML))
	samlID, err := ParseSAMLResponse([]byte(encoded), now)
	if err != nil || samlID.Email != "saml.admin@acme.com" || samlID.Name != "SAML Admin" {
		t.Fatalf("ParseSAMLResponse unexpected: %+v err=%v", samlID, err)
	}
	if _, err := ParseSAMLResponse([]byte(encoded), now.Add(30*time.Minute)); err == nil {
		t.Fatalf("expected expired SAML assertion error")
	}
}
