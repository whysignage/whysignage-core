package pqc_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/pqc"
)

type GoldenNegativeCase struct {
	Name               string               `json:"name"`
	ExpectedDomainCtx  string               `json:"expected_domain_ctx"`
	MinCryptoProfile   string               `json:"min_crypto_profile"`
	LastAcceptedSeq    uint64               `json:"last_accepted_seq"`
	MaxEnvelopeBytes   int                  `json:"max_envelope_bytes,omitempty"`
	RawEnvelopeJSON    string               `json:"raw_envelope_json,omitempty"`
	Envelope           *pqc.SignedEnvelopeV2 `json:"envelope,omitempty"`
	ExpectedReasonHint string               `json:"expected_reason_hint"`
}

type GoldenValidEnvelope struct {
	DomainCtx      string                `json:"domain_ctx"`
	PayloadUTF8    string                `json:"payload_utf8"`
	SigningInput   string                `json:"signing_input_utf8"`
	Envelope       *pqc.SignedEnvelopeV2 `json:"envelope"`
}

type GoldenVectorsDoc struct {
	Version             int                   `json:"version"`
	GeneratedAtUTC      string                `json:"generated_at_utc"`
	FixedNowUTC         string                `json:"fixed_now_utc"`
	ServerPublicBundle  pqc.PublicBundle      `json:"server_public_bundle"`
	ServerEdSeedB64u    string                `json:"server_ed25519_seed_b64u"`
	ServerMLSeedB64u    string                `json:"server_mldsa65_seed_b64u"`
	PlayerPairingVector struct {
		PlayerID          string `json:"player_id"`
		PlayerEdPubB64u   string `json:"player_ed25519_pub_b64u"`
		PlayerMLPubB64u   string `json:"player_mldsa65_pub_b64u"`
		NonceB64u         string `json:"nonce_b64u"`
		ExpectedCompactQR string `json:"expected_compact_qr"`
		ExpectedSASv2     string `json:"expected_sas_v2"`
	} `json:"player_pairing_vector"`
	ValidEnvelopes []GoldenValidEnvelope `json:"valid_envelopes"`
	NegativeCases  []GoldenNegativeCase  `json:"negative_cases"`
}

func deterministicTestHybridKeys(label string) *pqc.HybridKeyPair {
	edSeed := sha256.Sum256([]byte("whysignage-test-vector-ed25519:" + label))
	mlSeed := sha256.Sum256([]byte("whysignage-test-vector-mldsa65:" + label))
	return pqc.NewHybridKeyPairFromSeeds(edSeed, mlSeed)
}

func flipFirstByteB64u(b64u string) string {
	raw, err := pqc.DecodeStrictBase64URL(b64u)
	if err != nil || len(raw) == 0 {
		return b64u
	}
	raw[0] ^= 0x01
	return pqc.EncodeBase64URL(raw)
}

func buildGoldenVectorsDoc(t *testing.T) GoldenVectorsDoc {
	t.Helper()
	srvKP := deterministicTestHybridKeys("server-primary")
	plyKP := deterministicTestHybridKeys("player-unit-1")
	srvPub := srvKP.Bundle("srv_key_2026_12_a")
	nonce := []byte("0123456789abcdef") // 16 bytes
	issued := time.Date(2026, 12, 7, 11, 30, 0, 0, time.UTC)
	expires := time.Date(2026, 12, 14, 11, 30, 0, 0, time.UTC)

	qr, err := pqc.BuildCompactPairingQRv2("ply_01J9XYZ", plyKP.EdPub, plyKP.MLDSAPub.Bytes(), nonce)
	if err != nil {
		t.Fatalf("BuildCompactPairingQRv2: %v", err)
	}
	if len(qr) >= 180 {
		t.Fatalf("QR URI too long (%d >= 180): %s", len(qr), qr)
	}
	sas, err := pqc.ComputeSASv2(srvKP.EdPub, srvKP.MLDSAPub.Bytes(), plyKP.EdPub, plyKP.MLDSAPub.Bytes(), nonce)
	if err != nil {
		t.Fatalf("ComputeSASv2: %v", err)
	}

	var doc GoldenVectorsDoc
	doc.Version = 2
	doc.GeneratedAtUTC = "2026-12-07T11:30:00Z"
	doc.FixedNowUTC = "2026-12-07T12:00:00Z"
	doc.ServerPublicBundle = srvPub
	doc.ServerEdSeedB64u = pqc.EncodeBase64URL(srvKP.EdSeed[:])
	doc.ServerMLSeedB64u = pqc.EncodeBase64URL(srvKP.MLDSASeed[:])
	doc.PlayerPairingVector.PlayerID = "ply_01J9XYZ"
	doc.PlayerPairingVector.PlayerEdPubB64u = pqc.EncodeBase64URL(plyKP.EdPub)
	doc.PlayerPairingVector.PlayerMLPubB64u = pqc.EncodeBase64URL(plyKP.MLDSAPub.Bytes())
	doc.PlayerPairingVector.NonceB64u = pqc.EncodeBase64URL(nonce)
	doc.PlayerPairingVector.ExpectedCompactQR = qr
	doc.PlayerPairingVector.ExpectedSASv2 = sas

	domains := []struct {
		ctx     string
		seq     uint64
		payload string
	}{
		{pqc.DomainManifestV2, 1042, `{"version":1,"manifest_id":"man-v2-1042","device_mode":"hybrid"}`},
		{pqc.DomainPairingV2, 1, `{"player_id":"ply_01J9XYZ","crypto_profile":"hybrid-ed25519-mldsa65-v2"}`},
		{pqc.DomainPluginV2, 7, `{"plugin_id":"com.whysignage.radio-granellik","version":"2.28.0"}`},
		{pqc.DomainOTAV2, 19, `{"release_id":"ota-2.30.0","arch":"arm64","binary_sha256":"abcd"}`},
		{pqc.DomainKeyRotationV2, 2, `{"old_key_id":"srv_key_2026_12_a","new_key_id":"srv_key_2027_01"}`},
	}
	for _, d := range domains {
		env, err := pqc.SignEnvelopeV2(srvKP, srvPub.KeyID, d.ctx, d.seq, []byte(d.payload), issued, expires)
		if err != nil {
			t.Fatalf("SignEnvelopeV2(%s): %v", d.ctx, err)
		}
		sin, err := pqc.BuildSigningInput(env, []byte(d.payload))
		if err != nil {
			t.Fatalf("BuildSigningInput(%s): %v", d.ctx, err)
		}
		doc.ValidEnvelopes = append(doc.ValidEnvelopes, GoldenValidEnvelope{
			DomainCtx:    d.ctx,
			PayloadUTF8:  d.payload,
			SigningInput: string(sin),
			Envelope:     env,
		})
	}

	manifestValid := *doc.ValidEnvelopes[0].Envelope
	pairingValid := *doc.ValidEnvelopes[1].Envelope

	// 1. Corrupt Ed25519 signature by 1 bit (ML-DSA-65 remains valid)
	neg1 := manifestValid
	neg1.Signatures.Ed25519B64u = flipFirstByteB64u(neg1.Signatures.Ed25519B64u)
	// 2. Corrupt ML-DSA-65 signature by 1 bit (Ed25519 remains valid)
	neg2 := manifestValid
	neg2.Signatures.MLDSA65B64u = flipFirstByteB64u(neg2.Signatures.MLDSA65B64u)
	// 3. Domain context swapped (pairing passed to manifest verifier)
	neg3 := pairingValid
	// 4. Downgrade attempt (ed25519-v1 against min_crypto_profile=hybrid)
	neg4 := manifestValid
	neg4.CryptoProfile = pqc.ProfileEd25519V1
	// 5. Replay (seq 1042 when last_accepted_seq is 1042)
	neg5 := manifestValid
	// 6. Altered payload / trailing whitespace in payload_b64u
	neg6 := manifestValid
	neg6.PayloadB64u = neg6.PayloadB64u + " "
	// 7a. Truncated ML-DSA-65 signature
	neg7Trunc := manifestValid
	neg7Trunc.Signatures.MLDSA65B64u = neg7Trunc.Signatures.MLDSA65B64u[:len(neg7Trunc.Signatures.MLDSA65B64u)-4]
	// 7b. Oversized raw envelope JSON
	oversized := `{"version":2,"crypto_profile":"hybrid-ed25519-mldsa65-v2","pad":"` + strings.Repeat("A", 5000) + `"}`

	doc.NegativeCases = []GoldenNegativeCase{
		{
			Name:               "1_corrupt_ed25519_sig",
			ExpectedDomainCtx:  pqc.DomainManifestV2,
			MinCryptoProfile:   pqc.ProfileHybridV2,
			LastAcceptedSeq:    1041,
			Envelope:           &neg1,
			ExpectedReasonHint: "Ed25519 invalid",
		},
		{
			Name:               "2_corrupt_mldsa65_sig",
			ExpectedDomainCtx:  pqc.DomainManifestV2,
			MinCryptoProfile:   pqc.ProfileHybridV2,
			LastAcceptedSeq:    1041,
			Envelope:           &neg2,
			ExpectedReasonHint: "ML-DSA-65 invalid",
		},
		{
			Name:               "3_domain_ctx_mismatch",
			ExpectedDomainCtx:  pqc.DomainManifestV2,
			MinCryptoProfile:   pqc.ProfileHybridV2,
			LastAcceptedSeq:    0,
			Envelope:           &neg3,
			ExpectedReasonHint: "domain mismatch",
		},
		{
			Name:               "4_downgrade_ed25519_v1",
			ExpectedDomainCtx:  pqc.DomainManifestV2,
			MinCryptoProfile:   pqc.ProfileHybridV2,
			LastAcceptedSeq:    1041,
			Envelope:           &neg4,
			ExpectedReasonHint: "downgrade rejected",
		},
		{
			Name:               "5_replay_sequence_number",
			ExpectedDomainCtx:  pqc.DomainManifestV2,
			MinCryptoProfile:   pqc.ProfileHybridV2,
			LastAcceptedSeq:    1042,
			Envelope:           &neg5,
			ExpectedReasonHint: "replay sequence",
		},
		{
			Name:               "6_payload_whitespace_or_tamper",
			ExpectedDomainCtx:  pqc.DomainManifestV2,
			MinCryptoProfile:   pqc.ProfileHybridV2,
			LastAcceptedSeq:    1041,
			Envelope:           &neg6,
			ExpectedReasonHint: "strict base64url whitespace rejected",
		},
		{
			Name:               "7a_truncated_mldsa65_signature",
			ExpectedDomainCtx:  pqc.DomainManifestV2,
			MinCryptoProfile:   pqc.ProfileHybridV2,
			LastAcceptedSeq:    1041,
			Envelope:           &neg7Trunc,
			ExpectedReasonHint: "signature length mismatch before crypto",
		},
		{
			Name:               "7b_oversized_envelope_bytes",
			ExpectedDomainCtx:  pqc.DomainManifestV2,
			MinCryptoProfile:   pqc.ProfileHybridV2,
			LastAcceptedSeq:    0,
			MaxEnvelopeBytes:   4096,
			RawEnvelopeJSON:    oversized,
			ExpectedReasonHint: "envelope size exceeded before parsing",
		},
	}

	return doc
}

func TestGoldenVectorsAndAllNegativeCases(t *testing.T) {
	doc := buildGoldenVectorsDoc(t)
	vectorsPath := filepath.Join("testdata", "crypto-test-vectors-v2.json")
	if err := os.MkdirAll(filepath.Dir(vectorsPath), 0o755); err != nil {
		t.Fatalf("mkdir testdata: %v", err)
	}
	pretty, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("marshal vectors: %v", err)
	}
	if err := os.WriteFile(vectorsPath, append(pretty, '\n'), 0o644); err != nil {
		t.Fatalf("write vectors: %v", err)
	}

	nowUTC, _ := time.Parse(time.RFC3339, doc.FixedNowUTC)
	for _, v := range doc.ValidEnvelopes {
		rawEnv, err := json.Marshal(v.Envelope)
		if err != nil {
			t.Fatalf("marshal valid env: %v", err)
		}
		_, gotPayload, err := pqc.ParseAndVerifyEnvelopeV2(rawEnv, doc.ServerPublicBundle, pqc.VerifyOptions{
			ExpectedDomainCtx: v.DomainCtx,
			MinCryptoProfile:  pqc.ProfileHybridV2,
			LastAcceptedSeq:   v.Envelope.SequenceNumber - 1,
			NowUTC:            nowUTC,
		})
		if err != nil {
			t.Fatalf("valid envelope %s failed verification: %v", v.DomainCtx, err)
		}
		if string(gotPayload) != v.PayloadUTF8 {
			t.Fatalf("payload mismatch for %s: got %q want %q", v.DomainCtx, string(gotPayload), v.PayloadUTF8)
		}
	}

	for _, nc := range doc.NegativeCases {
		raw := []byte(nc.RawEnvelopeJSON)
		if len(raw) == 0 && nc.Envelope != nil {
			raw, _ = json.Marshal(nc.Envelope)
		}
		if _, _, err := pqc.ParseAndVerifyEnvelopeV2(raw, doc.ServerPublicBundle, pqc.VerifyOptions{
			ExpectedDomainCtx: nc.ExpectedDomainCtx,
			MinCryptoProfile:  nc.MinCryptoProfile,
			LastAcceptedSeq:   nc.LastAcceptedSeq,
			MaxEnvelopeBytes:  nc.MaxEnvelopeBytes,
			NowUTC:            nowUTC,
		}); err == nil {
			t.Fatalf("negative case %s unexpectedly succeeded", nc.Name)
		}
	}
}

func TestX25519MLKEM768TLSHandshakeAndStats(t *testing.T) {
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
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
	roots := x509.NewCertPool()
	leaf, _ := x509.ParseCertificate(der)
	roots.AddCert(leaf)

	stats := pqc.NewTLSStats()
	srv := httptest.NewUnstartedServer(pqc.HTTPMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), stats, nil))
	srv.TLS = pqc.ServerTLSConfig(false, cert)
	srv.StartTLS()
	defer srv.Close()

	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: pqc.M2MClientTLSConfig(roots),
		},
	}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("TLS GET failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.TLS == nil || resp.TLS.CurveID != tls.X25519MLKEM768 {
		t.Fatalf("expected CurveID X25519MLKEM768, got %+v", resp.TLS)
	}
	snap := stats.Snapshot()
	if snap.PQCConnections != 1 || snap.LastNegotiatedCurve != "X25519MLKEM768" {
		t.Fatalf("unexpected TLSStats snapshot: %+v", snap)
	}
}

func TestKeystoreAESGCMAndKeyRotationCert(t *testing.T) {
	kek := pqc.DeriveKEK([]byte("test-kek-material"))
	seed := []byte("0123456789abcdef0123456789abcdef")
	sealed, err := pqc.SealSecret(kek, seed)
	if err != nil {
		t.Fatalf("SealSecret: %v", err)
	}
	if !strings.HasPrefix(sealed, "enc:v1:") {
		t.Fatalf("expected enc:v1: prefix, got %q", sealed)
	}
	opened, err := pqc.OpenSecret(kek, sealed)
	if err != nil || string(opened) != string(seed) {
		t.Fatalf("OpenSecret mismatch: got=%q err=%v", opened, err)
	}

	oldKP, _ := pqc.GenerateHybridKeyPair()
	newKP, _ := pqc.GenerateHybridKeyPair()
	oldBundle := oldKP.Bundle("key_old")
	newBundle := newKP.Bundle("key_new")
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	certEnv, err := pqc.SignKeyRotationCert(oldKP, "key_old", newBundle, 10, now)
	if err != nil {
		t.Fatalf("SignKeyRotationCert: %v", err)
	}
	certPayload, err := pqc.VerifyKeyRotationCert(certEnv, oldBundle, pqc.VerifyOptions{
		LastAcceptedSeq: 9,
		NowUTC:          now,
	})
	if err != nil || certPayload.NewPublicKey.KeyID != "key_new" {
		t.Fatalf("VerifyKeyRotationCert failed: payload=%+v err=%v", certPayload, err)
	}

	// VerifyEnvelopeV2 must reject mismatched pinned KeyID.
	wrongIDBundle := oldBundle
	wrongIDBundle.KeyID = "different_key_id"
	if _, err := pqc.VerifyEnvelopeV2(certEnv, wrongIDBundle, pqc.VerifyOptions{
		ExpectedDomainCtx: pqc.DomainKeyRotationV2,
		LastAcceptedSeq:   9,
		NowUTC:            now,
	}); err != pqc.ErrKeyIDMismatch {
		t.Fatalf("expected ErrKeyIDMismatch on envelope key_id mismatch, got: %v", err)
	}

	// VerifyKeyRotationCert must reject mismatched OldKeyID inside payload even when signed by oldKP.
	forgedPayload := []byte(`{"old_key_id":"wrong_old_id","new_public_key":{"key_id":"key_new","ed25519_pub_b64u":"` +
		newBundle.Ed25519PubB64u + `","mldsa65_pub_b64u":"` + newBundle.MLDSA65PubB64u + `"},"rotated_at_utc":"2026-12-07T12:00:00Z"}`)
	forgedRotEnv, err := pqc.SignEnvelopeV2(oldKP, "key_old", pqc.DomainKeyRotationV2, 11, forgedPayload, now, now.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("SignEnvelopeV2 forged rot: %v", err)
	}
	if _, err := pqc.VerifyKeyRotationCert(forgedRotEnv, oldBundle, pqc.VerifyOptions{
		LastAcceptedSeq: 10,
		NowUTC:          now,
	}); err != pqc.ErrKeyIDMismatch {
		t.Fatalf("expected ErrKeyIDMismatch on rotation old_key_id mismatch, got: %v", err)
	}
}

func TestResolveServerKEKProductionEnforcementAndDevFallback(t *testing.T) {
	t.Setenv("WHYSIGNAGE_KEY_ENCRYPTION_KEY", "")
	t.Setenv("WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE", "")
	t.Setenv("WHYSIGNAGE_ENV", "")
	t.Setenv("APP_ENV", "")
	t.Setenv("GO_ENV", "")
	t.Setenv("REQUIRE_PQC_HYBRID", "")
	t.Setenv("TLS_CERT_FILE", "")
	t.Setenv("WORKSPACE_POLICY_URL", "")
	t.Setenv("PUBLIC_BASE_URL", "")
	t.Setenv("PUBLIC_ORIGIN", "")

	jwtSecret := []byte("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef") //gitleaks:allow

	if pqc.IsProductionEnv() {
		t.Fatal("expected IsProductionEnv=false in clean local dev env")
	}
	// Dev mode permits JWT_SECRET fallback.
	devKEK, src, err := pqc.ResolveServerKEK(jwtSecret, false)
	if err != nil || src != "dev_jwt_fallback" || devKEK == pqc.LegacyBootstrapKEK() {
		t.Fatalf("unexpected dev KEK result: src=%q err=%v", src, err)
	}

	// Production mode MUST refuse missing KEK.
	if _, _, err := pqc.ResolveServerKEK(jwtSecret, true); err == nil {
		t.Fatal("expected error when WHYSIGNAGE_KEY_ENCRYPTION_KEY is missing in production")
	}

	// Production mode detects WHYSIGNAGE_ENV=production or https PUBLIC_BASE_URL.
	t.Setenv("PUBLIC_BASE_URL", "https://signage.example.com")
	if !pqc.IsProductionEnv() {
		t.Fatal("expected IsProductionEnv=true for non-loopback https PUBLIC_BASE_URL")
	}
	t.Setenv("WHYSIGNAGE_ENV", "development")
	if pqc.IsProductionEnv() {
		t.Fatal("expected explicit WHYSIGNAGE_ENV=development to override production detection")
	}
	t.Setenv("WHYSIGNAGE_ENV", "production")
	if !pqc.IsProductionEnv() {
		t.Fatal("expected explicit WHYSIGNAGE_ENV=production to enable production mode")
	}

	// Reject short KEK, CHANGE_ME placeholder, or KEK identical to JWT_SECRET.
	t.Setenv("WHYSIGNAGE_KEY_ENCRYPTION_KEY", "too-short")
	if _, _, err := pqc.ResolveServerKEK(jwtSecret, true); err == nil {
		t.Fatal("expected error for short KEK")
	}
	t.Setenv("WHYSIGNAGE_KEY_ENCRYPTION_KEY", "CHANGE_ME_0123456789abcdef0123456789abcdef")
	if _, _, err := pqc.ResolveServerKEK(jwtSecret, true); err == nil {
		t.Fatal("expected error for CHANGE_ME placeholder KEK")
	}
	t.Setenv("WHYSIGNAGE_KEY_ENCRYPTION_KEY", string(jwtSecret))
	if _, _, err := pqc.ResolveServerKEK(jwtSecret, true); err == nil {
		t.Fatal("expected error when WHYSIGNAGE_KEY_ENCRYPTION_KEY equals JWT_SECRET")
	}

	// Valid dedicated 64-hex KEK succeeds and differs from JWT fallback.
	t.Setenv("WHYSIGNAGE_KEY_ENCRYPTION_KEY", "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210") //gitleaks:allow
	prodKEK, src, err := pqc.ResolveServerKEK(jwtSecret, true)
	if err != nil || src != "dedicated_kek" || prodKEK == devKEK {
		t.Fatalf("expected distinct dedicated KEK in production, src=%q err=%v", src, err)
	}
}

func BenchmarkHybridSignVerify(b *testing.B) {
	kp, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		b.Fatal(err)
	}
	bundle := kp.Bundle("bench_key")
	payload := []byte(strings.Repeat(`{"asset":"demo","sha256":"abcd"}`, 32))
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	exp := now.Add(7 * 24 * time.Hour)

	b.Run("SignEnvelopeV2", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := pqc.SignEnvelopeV2(kp, "bench_key", pqc.DomainManifestV2, uint64(i+1), payload, now, exp); err != nil {
				b.Fatal(err)
			}
		}
	})

	env, _ := pqc.SignEnvelopeV2(kp, "bench_key", pqc.DomainManifestV2, 1, payload, now, exp)
	raw, _ := json.Marshal(env)
	b.Run("ParseAndVerifyEnvelopeV2", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, _, err := pqc.ParseAndVerifyEnvelopeV2(raw, bundle, pqc.VerifyOptions{
				ExpectedDomainCtx: pqc.DomainManifestV2,
				MinCryptoProfile:  pqc.ProfileHybridV2,
				SkipReplayCheck:   true,
				NowUTC:            now,
			}); err != nil {
				b.Fatal(err)
			}
		}
	})
}
