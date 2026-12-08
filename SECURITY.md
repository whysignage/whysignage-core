# Security Policy — WhySignage Core

Because WhySignage drives public displays, kiosks, and enterprise networks, cryptographic integrity and isolation are top priorities.

## Supported Versions

| Version | Supported |
| :--- | :--- |
| `v2.x` (`main`) | Yes |
| `< v2.0` | No |

## Reporting a Vulnerability

**Do NOT open a public GitHub issue for security vulnerabilities.**

Please report security issues privately using one of the following channels:

1. **GitHub Private Vulnerability Reporting** (preferred once public): Use the **Security → Advisories → Report a vulnerability** button on this repository.
2. **Encrypted / Direct Email:** Write to **[security@whysignage.com](mailto:security@whysignage.com)** with:
   - Affected component (`whysignage-server`, `whysignage-mcp`, `whysignage-relay`, `whysignage-helper`, `whysignage-edge-cache`, or `web`)
   - Step-by-step reproduction instructions or proof-of-concept
   - Affected version / commit SHA and potential impact

### Scope of Particular Interest

- Bypass of Zero-Trust Ed25519 pairing or SAS confirmation
- Bypass of portal Passkeys (WebAuthn / FIDO2), SMTP Email OTP 2FA, recovery codes, or intermediate MFA challenge token isolation
- Bypass of manifest Ed25519 signature verification or Pre-Playback Integrity Gate
- SSRF (`pkg/netguard`) or Authenticated Dashboard (`AuthWeb`) sandbox escapes
- Wazero WASM plugin sandbox escapes or host-import abuse
- Cross-tenant IDOR, RBAC elevation, or MCP/A2A agentic control plane authorization flaws
- E2E relay tunnel (`X25519` + `ChaCha20-Poly1305`) cryptographic weaknesses

### Response Timeline

- **Acknowledgment:** Within **48 hours**
- **Triage & Assessment:** Within **5 business days**
- **Coordinated Disclosure:** Up to **90 days** while a verified fix and release advisory are prepared
