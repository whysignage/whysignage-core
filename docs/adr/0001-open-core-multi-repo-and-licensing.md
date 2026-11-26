# ADR 0001 — Strategia Open Core, Multi-Repo e Licenze

- **Stato:** Accettato (Fase 1)
- **Data:** 2026-11-26

## Contesto
WhySignage deve bilanciare adozione community, distribuzione Store-First (Apple App Store, Google Play, Microsoft Store, Flathub) e sostenibilità Open Core senza esporre il core a rivenditori white-label parassiti.

## Decisione
Organizzazione in 3 repository Git distinti sotto `github.com/whysignage`:
1. `whysignage-core` (**AGPLv3**): server Go, relay Go, supervisor Go, pacchetti `pkg/`, web dashboard React, deploy Docker/systemd.
2. `whysignage-player` (**AGPLv3**): app client Flutter Store-First (`com.whysignage.player`, Flatpak `com.whysignage.Player`).
3. `whysignage-sdk` (**MIT**): SDK client `whysignage-sdk.js`, schemi JSON e ABI WASM per favorire l'ecosistema di plugin di terze parti.
