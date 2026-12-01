# ADR 0002 — Zero-Trust Pairing e Tunnel Ibrido 3-Tier

- **Stato:** Accettato (Fase 1)
- **Data:** 2026-11-26

## Decisione
1. Il **Server ID** (`srv-xxxx-xxxx-xxxx`, >=60 bit di entropia Crockford Base32) ha esclusivamente funzione di instradamento e non concede alcun accesso ai dati aziendali.
2. L'abbinamento avviene in 4 fasi: generazione chiavi Ed25519+X25519 sul client -> richiesta in stato `pending` con codice monouso (`XXXX-XXXX`, commitment SHA-256) e SAS -> conferma esplicita lato dashboard digitando il codice sullo schermo fisico -> pinning mutuo Ed25519.
3. **Zero-Information Disclosure**: per Server ID inesistenti o **Pairing Lock Mode** chiuso, il server restituisce una risposta HTTP 202 uniforme senza rivelare l'esistenza del server.
4. Il Relay (`whysignage-relay`) inoltra segnalazione P2P e frame E2E X25519+ChaCha20-Poly1305 senza poter decifrare i payload, applicando fair-use bandwidth throttling solo sul traffico media (Tier 1) o banda illimitata su nodi self-hosted (Tier 2).
