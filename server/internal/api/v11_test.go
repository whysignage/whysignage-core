package api_test

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/enterprise"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

func TestV11PoPPDFPluginZipAndSAMLXMLDSig(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	// 1. Proof-of-Play PDF export returns valid %PDF-1.4 document
	pdfRec := doJSON(t, h, http.MethodGet, "/api/v1/analytics/proof-of-play?format=pdf", token, nil)
	if pdfRec.Code != http.StatusOK || !strings.HasPrefix(pdfRec.Body.String(), "%PDF-1.4") {
		t.Fatalf("expected valid PDF report, got code=%d len=%d", pdfRec.Code, pdfRec.Body.Len())
	}

	// 2. Upload real .ZIP plugin package with real Wazero .wasm module from whysignage-sdk
	wasmPath := filepath.Join("..", "..", "..", "..", "whysignage-sdk", "plugins", "n8n", "backend", "n8n_trigger.wasm")
	wasmBytes, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Fatalf("read n8n wasm from sdk: %v", err)
	}
	sum := sha256.Sum256(wasmBytes)
	wasmHex := hex.EncodeToString(sum[:])

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f1, _ := zw.Create("plugin.json")
	_, _ = f1.Write([]byte(`{
		"id":"com.community.custom-wasm",
		"name":"Custom Community WASM",
		"version":"1.0.0",
		"description":"Plugin caricato via ZIP",
		"author":"Community",
		"license":"MIT",
		"min_core_version":"1.0.0",
		"categories":["utilities"],
		"permissions":["events.emit"],
		"layers":{"backend_wasm":{"entrypoint":"backend/mod.wasm","sha256":"` + wasmHex + `","memory_limit_mb":16}}
	}`))
	f2, _ := zw.Create("backend/mod.wasm")
	_, _ = f2.Write(wasmBytes)
	_ = zw.Close()

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "custom-wasm.zip")
	_, _ = fw.Write(zipBuf.Bytes())
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/upload-zip", &mp)
	upReq.Header.Set("Authorization", "Bearer "+token)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated || !strings.Contains(upRec.Body.String(), wasmHex) {
		t.Fatalf("plugin zip upload failed: %d %s", upRec.Code, upRec.Body.String())
	}

	// 3. SAML 2.0 XML-DSig with X.509 cert verification + tamper rejection
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "idp.whysignage.local"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))

	provRec := doJSON(t, h, http.MethodPost, "/api/v1/enterprise/sso/providers", token, map[string]any{
		"kind":   "saml",
		"name":   "Signed SAML IdP",
		"config": map[string]any{"idp_cert_pem": certPEM},
	})
	var prov db.SSOProviderRecord
	_ = json.Unmarshal(provRec.Body.Bytes(), &prov)

	signedXML := enterprise.SignSAMLAssertionForTest(
		`<Subject><NameID>verified.saml@acme.com</NameID></Subject><Conditions NotOnOrAfter="`+time.Now().UTC().Add(20*time.Minute).Format(time.RFC3339)+`"/>`,
		priv,
	)
	acsOk := doJSON(t, h, http.MethodPost, "/api/v1/auth/sso/saml/"+prov.ID+"/acs", "", map[string]string{
		"saml_response": base64.StdEncoding.EncodeToString([]byte(signedXML)),
	})
	if acsOk.Code != http.StatusOK || !strings.Contains(acsOk.Body.String(), "verified.saml@acme.com") {
		t.Fatalf("signed SAML ACS login failed: %d %s", acsOk.Code, acsOk.Body.String())
	}

	tampered := strings.Replace(signedXML, "verified.saml@acme.com", "hacker@evil.com", 1)
	acsBad := doJSON(t, h, http.MethodPost, "/api/v1/auth/sso/saml/"+prov.ID+"/acs", "", map[string]string{
		"saml_response": tampered,
	})
	if acsBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on tampered SAML XML, got %d", acsBad.Code)
	}
}
