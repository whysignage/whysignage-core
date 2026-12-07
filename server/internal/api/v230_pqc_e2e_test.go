package api_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
	"github.com/whysignage/whysignage-core/pkg/pqc"
	"github.com/whysignage/whysignage-core/pkg/protocol"
)

func TestV230PQCE2ELifecycleTLSKemPairingManifestRotationAndTamper(t *testing.T) {
	srv, _, wsModel := newTestServerInstance(t)
	h := pqc.HTTPMiddleware(srv.Handler(), srv.TLSStats(), nil)
	adminToken := setupAdminToken(t, h)

	// Configure real TLS 1.3 server with X25519MLKEM768 preference
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("ecdsa keygen: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
	roots := x509.NewCertPool()
	leaf, _ := x509.ParseCertificate(der)
	roots.AddCert(leaf)

	tlsSrv := httptest.NewUnstartedServer(h)
	tlsSrv.TLS = pqc.ServerTLSConfig(false, cert)
	tlsSrv.StartTLS()
	defer tlsSrv.Close()

	tlsClient := &http.Client{
		Transport: &http.Transport{TLSClientConfig: pqc.M2MClientTLSConfig(roots)},
	}

	// Open pairing window
	doJSON(t, h, http.MethodPost, "/api/v1/workspace/pairing-window", adminToken, map[string]int{"open_minutes": 15})

	// 1. Player generates hybrid Ed25519 + ML-DSA-65 identity & compact QR < 180 chars
	plyKP, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		t.Fatalf("GenerateHybridKeyPair: %v", err)
	}
	_, xPub, _ := wscrypto.GenerateX25519KeyPair()
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	qr, err := pqc.BuildCompactPairingQRv2("ply_pqc_01", plyKP.EdPub, plyKP.MLDSAPub.Bytes(), nonce)
	if err != nil || len(qr) >= 180 {
		t.Fatalf("compact QR v2 invalid (%d chars): %v", len(qr), err)
	}
	pubB64 := wscrypto.EncodeBase64(plyKP.EdPub)
	code := "PQC2-WXYZ"
	popPayload, _ := json.Marshal(map[string]string{
		"server_id": wsModel.ServerID,
		"nonce":     pqc.EncodeBase64URL(nonce),
	})
	popEnv, err := pqc.SignEnvelopeV2(plyKP, "player-pop", pqc.DomainPairingV2, 1, popPayload, time.Now().UTC(), time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("SignEnvelopeV2 PoP: %v", err)
	}

	pairBody, _ := json.Marshal(protocol.PairRequest{
		ServerID:         wsModel.ServerID,
		DevicePubEd25519: pubB64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
		DevicePubMLDSA65: pqc.EncodeBase64URL(plyKP.MLDSAPub.Bytes()),
		PairingNonce:     pqc.EncodeBase64URL(nonce),
		CryptoProfile:    pqc.ProfileHybridV2,
		Capabilities:     map[string]any{"pqc_hybrid_v2": true},
		PopEnvelopeV2:    popEnv,
		CodeCommitment:   wscrypto.ComputeCodeCommitment(code, pubB64),
		Hostname:         "pqc-player-1",
		OSType:           "linux",
		Resolution:       "1920x1080",
	})
	pairResp, err := tlsClient.Post(tlsSrv.URL+"/api/v1/pair/request", "application/json", bytes.NewReader(pairBody))
	if err != nil {
		t.Fatalf("TLS PairRequest failed: %v", err)
	}
	if pairResp.TLS == nil || pairResp.TLS.CurveID != tls.X25519MLKEM768 {
		t.Fatalf("expected X25519MLKEM768 over TLS, got %+v", pairResp.TLS)
	}
	var pResp protocol.PairResponse
	rawPair, _ := io.ReadAll(pairResp.Body)
	_ = pairResp.Body.Close()
	_ = json.Unmarshal(rawPair, &pResp)

	// Approve device
	ap := doJSON(t, h, http.MethodPost, "/api/v1/devices/"+pResp.DeviceID+"/approve", adminToken, protocol.ApproveDeviceRequest{
		ConfirmationCode: code,
		Name:             "PQC Display #1",
	})
	if ap.Code != http.StatusOK {
		t.Fatalf("approve failed: %d %s", ap.Code, ap.Body.String())
	}

	// Poll status as device and verify SAS v2 + Server ML-DSA-65 + PairingCertV2
	stRec := doDeviceSigned(t, h, http.MethodGet, "/api/v1/pair/status/"+pResp.DeviceID, pResp.DeviceID, plyKP.EdPriv, nil)
	if stRec.Code != http.StatusOK {
		t.Fatalf("pair status failed: %d %s", stRec.Code, stRec.Body.String())
	}
	var statusResp protocol.PairStatusResponse
	_ = json.Unmarshal(stRec.Body.Bytes(), &statusResp)
	if statusResp.ServerPubMLDSA65 == "" || statusResp.PairingCertV2 == nil || statusResp.CryptoProfile != pqc.ProfileHybridV2 {
		t.Fatalf("expected PQC v2 keys and PairingCertV2 in pair status, got %+v", statusResp)
	}
	srvEdRaw, _ := wscrypto.DecodeBase64(statusResp.ServerPublicKey)
	srvMLRaw, _ := pqc.DecodeStrictBase64URL(statusResp.ServerPubMLDSA65)
	expectedSAS, err := pqc.ComputeSASv2(srvEdRaw, srvMLRaw, plyKP.EdPub, plyKP.MLDSAPub.Bytes(), nonce)
	if err != nil || statusResp.SAS != expectedSAS {
		t.Fatalf("SAS v2 mismatch: got=%q want=%q err=%v", statusResp.SAS, expectedSAS, err)
	}

	pinnedBundle := pqc.PublicBundle{
		KeyID:          statusResp.ServerKeyID,
		Ed25519PubB64u: pqc.EncodeBase64URL(srvEdRaw),
		MLDSA65PubB64u: statusResp.ServerPubMLDSA65,
	}
	if _, err := pqc.VerifyEnvelopeV2(statusResp.PairingCertV2, pinnedBundle, pqc.VerifyOptions{
		ExpectedDomainCtx: pqc.DomainPairingV2,
		MinCryptoProfile:  pqc.ProfileHybridV2,
		LastAcceptedSeq:   0,
	}); err != nil {
		t.Fatalf("PairingCertV2 verification failed: %v", err)
	}

	// 2. Fetch signed manifest over TLS X25519MLKEM768 & verify Hybrid EnvelopeV2
	ts := time.Now().UTC().Unix()
	manPath := "/api/v1/device/manifest"
	sigHdr := wscrypto.SignDeviceRequest(plyKP.EdPriv, http.MethodGet, manPath, ts, nil)
	mReq, _ := http.NewRequest(http.MethodGet, tlsSrv.URL+manPath, nil)
	mReq.Header.Set("X-Device-ID", pResp.DeviceID)
	mReq.Header.Set("X-Device-Timestamp", strconv.FormatInt(ts, 10))
	mReq.Header.Set("X-Device-Signature", sigHdr)
	mResp, err := tlsClient.Do(mReq)
	if err != nil {
		t.Fatalf("TLS manifest request failed: %v", err)
	}
	if mResp.TLS == nil || mResp.TLS.CurveID != tls.X25519MLKEM768 {
		t.Fatalf("expected manifest fetch over X25519MLKEM768, got %+v", mResp.TLS)
	}
	mRaw, _ := io.ReadAll(mResp.Body)
	_ = mResp.Body.Close()
	if mResp.StatusCode != http.StatusOK {
		t.Fatalf("manifest failed: %d %s", mResp.StatusCode, string(mRaw))
	}
	var manEnv protocol.SignedManifestEnvelope
	_ = json.Unmarshal(mRaw, &manEnv)
	if manEnv.EnvelopeV2 == nil {
		t.Fatal("expected EnvelopeV2 in signed manifest for hybrid-ed25519-mldsa65-v2 device")
	}
	man, err := protocol.VerifyManifestHybrid(manEnv, pinnedBundle, pqc.VerifyOptions{
		MinCryptoProfile: pqc.ProfileHybridV2,
		LastAcceptedSeq:  0,
	})
	if err != nil || man.DeviceID != pResp.DeviceID {
		t.Fatalf("VerifyManifestHybrid failed: %v", err)
	}

	// Simulated downgrade attempt -> rejected + client reports TAMPER_DETECTED alert
	downgradedEnv := manEnv
	downgradedEnv.EnvelopeV2 = nil
	if _, err := protocol.VerifyManifestHybrid(downgradedEnv, pinnedBundle, pqc.VerifyOptions{
		MinCryptoProfile: pqc.ProfileHybridV2,
	}); err == nil {
		t.Fatal("expected downgrade to ed25519-v1 to be rejected when min_crypto_profile=hybrid")
	}
	tamperBody, _ := json.Marshal(map[string]any{
		"asset_id":         "manifest:downgrade",
		"expected_sha256":  strings.Repeat("a", 64),
		"actual_sha256":    strings.Repeat("b", 64),
		"quarantined_path": "pqc_downgrade_rejected",
		"detected_at_utc":  time.Now().UTC().Format(time.RFC3339),
	})
	tRec := doDeviceSigned(t, h, http.MethodPost, "/api/v1/device/tamper-alert", pResp.DeviceID, plyKP.EdPriv, tamperBody)
	if tRec.Code != http.StatusAccepted {
		t.Fatalf("tamper alert failed: %d %s", tRec.Code, tRec.Body.String())
	}
	auditRec := doJSON(t, h, http.MethodGet, "/api/v1/audit-logs", adminToken, nil)
	if auditRec.Code != http.StatusOK || !strings.Contains(auditRec.Body.String(), "TAMPER_DETECTED") {
		t.Fatalf("expected TAMPER_DETECTED in audit logs: %s", auditRec.Body.String())
	}

	// 3. Check PQC status endpoint & TLS stats
	pqcStat := doJSON(t, h, http.MethodGet, "/api/v1/system/pqc-status", adminToken, nil)
	if pqcStat.Code != http.StatusOK || !strings.Contains(pqcStat.Body.String(), "X25519MLKEM768") {
		t.Fatalf("unexpected pqc-status: %d %s", pqcStat.Code, pqcStat.Body.String())
	}

	// 4. Zero-downtime key rotation + verification via old public bundle
	rotRec := doJSON(t, h, http.MethodPost, "/api/v1/workspace/rotate-keys", adminToken, nil)
	if rotRec.Code != http.StatusOK {
		t.Fatalf("rotate-keys failed: %d %s", rotRec.Code, rotRec.Body.String())
	}
	var rotResp struct {
		ServerKeyID     string                `json:"server_key_id"`
		ServerPubEd     string                `json:"server_pub_ed25519"`
		ServerPubMLDSA  string                `json:"server_pub_mldsa65"`
		KeyRotationCert *pqc.SignedEnvelopeV2 `json:"key_rotation_cert"`
	}
	_ = json.Unmarshal(rotRec.Body.Bytes(), &rotResp)
	certPayload, err := pqc.VerifyKeyRotationCert(rotResp.KeyRotationCert, pinnedBundle, pqc.VerifyOptions{
		LastAcceptedSeq: 0,
	})
	if err != nil || certPayload.NewPublicKey.KeyID != rotResp.ServerKeyID {
		t.Fatalf("VerifyKeyRotationCert failed: payload=%+v err=%v", certPayload, err)
	}

	// 5. REQUIRE_PQC_HYBRID=true blocks legacy v1 pairing
	t.Setenv("REQUIRE_PQC_HYBRID", "true")
	legPub, _, _ := wscrypto.GenerateEd25519KeyPair()
	legB64 := wscrypto.EncodeBase64(legPub)
	legPr := doJSON(t, h, http.MethodPost, "/api/v1/pair/request", "", protocol.PairRequest{
		ServerID:         wsModel.ServerID,
		DevicePubEd25519: legB64,
		DevicePubX25519:  wscrypto.EncodeBase64(xPub.Bytes()),
		CodeCommitment:   wscrypto.ComputeCodeCommitment("LEG1-2345", legB64),
		Hostname:         "legacy-v1",
		OSType:           "linux",
	})
	if legPr.Code != http.StatusBadRequest {
		t.Fatalf("expected legacy v1 pairing rejection under REQUIRE_PQC_HYBRID=true, got %d %s", legPr.Code, legPr.Body.String())
	}
	_ = sha256.Sum256
}
