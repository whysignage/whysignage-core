# WhySignage PQC v2 Benchmarks & Wire Size Report

Measured locally on **macOS arm64 (Apple M3 Pro)** against the canonical cross-language PQC v2 hybrid implementation (**TLS 1.3 `X25519MLKEM768` + `Ed25519` + FIPS 204 `ML-DSA-65`**).

## 1. Hybrid Signature Latency (`Ed25519 + ML-DSA-65` Logical AND)

All runs execute full `SignedEnvelopeV2` canonical SHA-384 `signing_input` construction, context separation (`whysignage-*-v2`), Base64URL encoding/strict unpadded decoding, and logical-AND verification of both Ed25519 and ML-DSA-65.

| Runtime / Implementation | Sign latency (ms/op) | Verify latency (ms/op) | Notes |
| --- | ---: | ---: | --- |
| **Go (`whysignage-core`)** — `circl v1.6.5` (`go test -bench=BenchmarkHybridSignVerify`) | **0.263 ms** (`263,192 ns/op`) | **0.156 ms** (`155,690 ns/op`) | `14,255 B/op` sign (18 allocs); `55,476 B/op` parse+verify (21 allocs) |
| **Dart -> Rust FFI (`whysignage-player`)** — `fips204 v0.4.6` + `ed25519-dalek v2.2.0` (`release`) | **0.695 ms** (50 iters) | **0.425 ms** (50 iters) | Includes `dart:ffi` marshaling + zeroizing `ws_pqc_free` |
| **TypeScript / Node (`whysignage-web-player` / `whysignage-sdk`)** — `@noble/post-quantum v0.5.4` + `@noble/curves v1.9.7` | **13.468 ms** (50 iters) | **3.309 ms** (50 iters) | Pure JS/TS, zero WASM; offloaded via Web Worker in Smart TVs |

> Even on JS/TS, hybrid envelope verification completes in ~3.3 ms (well under a single 16.6 ms 60 fps display frame) and runs off the main thread via `PqcVerifierClient` Web Worker.

## 2. Cryptographic & Bundle Wire Sizes

| Artifact / Field | Size |
| --- | --- |
| Ed25519 public key / seed / signature | `32 B` / `32 B` / `64 B` |
| ML-DSA-65 (FIPS 204) public key / seed / signature | `1,952 B` / `32 B` / `3,309 B` |
| Combined C-ABI hybrid public key (`ed25519_pk \|\| mldsa65_pk`) | `1,984 B` |
| Combined C-ABI hybrid seed secret (`ed25519_seed \|\| mldsa65_seed`) | `64 B` |
| Combined C-ABI hybrid signature (`ed25519_sig \|\| mldsa65_sig`) | `3,373 B` |
| Rust FFI release library (`libwhysignage_pqc_ffi.dylib`, macOS arm64) | `675,520 B` (`~660 KiB`) |
| Web Player entry bundle (`whysignage-web-player.js`) | `51,766 B` (`18.26 kB` gzip) |
| Web Player lazy ML-DSA chunk (`dist/chunks/ml-dsa-*.js`) | `23,079 B` (`7.94 kB` gzip) |
| Web Player PQC worker (`dist/assets/pqc-worker-*.js`) | `53.97 kB` |
| Compact Pairing QR v2 URI (`whysignage://pair/v2?pid=...`) | `115 chars` (`< 180` char QR density cap) |

## 3. Transport KEM (`X25519MLKEM768` — FIPS 203) & Compatibility Matrix

- **Go TLS Server, Relay, Tunnel Connector, SSRF NetGuard:** Configured with `tls.Config.CurvePreferences = []tls.CurveID{tls.X25519MLKEM768, tls.X25519, tls.CurveP256}` and `MinVersion = tls.VersionTLS13` (`whysignage-core/pkg/pqc/tls.go`).
- **Nginx Reverse Proxy:** Configured via `whysignage-core/deploy/nginx-pqc.conf` (`ssl_protocols TLSv1.3; ssl_ecdh_curve X25519MLKEM768:X25519:prime256v1;`).
- **Asset Content Integrity (`PrePlaybackGate`):** Supports dual `SHA-256` CAS lookup + `SHA-384` post-quantum verification (`asset.sha384_hash` / `hash_alg = "sha384"`, 192-bit quantum collision target).
- **Zero-Downgrade Support:** Workspaces default `REQUIRE_PQC_HYBRID=false` during rollout so existing `ed25519-v1` devices continue operating while PQC v2 players ratchet `min_crypto_profile = "hybrid-ed25519-mldsa65-v2"`. Setting `REQUIRE_PQC_HYBRID=true` rejects legacy v1 pairing and manifest delivery server-side.
