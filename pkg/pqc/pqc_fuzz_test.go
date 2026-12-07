package pqc_test

import (
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/pqc"
)

func FuzzParseAndVerifyEnvelopeV2(f *testing.F) {
	kp, err := pqc.GenerateHybridKeyPair()
	if err != nil {
		f.Fatalf("keygen: %v", err)
	}
	pub := kp.Bundle("fuzz_key")
	env, err := pqc.SignEnvelopeV2(
		kp,
		"fuzz_key",
		pqc.DomainManifestV2,
		1,
		[]byte(`{"manifest_id":"m-1"}`),
		time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC),
	)
	if err != nil {
		f.Fatalf("sign: %v", err)
	}
	f.Add([]byte(`{"version":2,"crypto_profile":"hybrid-ed25519-mldsa65-v2"}`))
	f.Add([]byte(`{`))
	f.Add([]byte{})
	_ = env

	f.Fuzz(func(t *testing.T, data []byte) {
		_, _, _ = pqc.ParseAndVerifyEnvelopeV2(data, pub, pqc.VerifyOptions{
			ExpectedDomainCtx: pqc.DomainManifestV2,
			MinCryptoProfile:  pqc.ProfileHybridV2,
			LastAcceptedSeq:   0,
			NowUTC:            time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC),
		})
	})
}
