# ADR 0003 — Sincronizzazione Deterministica Multi-Dispositivo su NTP/Epoch

- **Stato:** Accettato (Fase 1)
- **Data:** 2026-11-26

## Decisione
Per sincronizzare da 2 a 2.000 schermi senza traffico P2P tra i client:
- Tutti i dispositivi sincronizzano il clock UTC tramite SNTP/NTP (soglia di warning `50ms`).
- Ogni playlist sincronizzata definisce `epoch_anchor_ms` (`t0`) e somma delle durate `T`.
- In qualsiasi istante `t`, il client calcola autonomamente `cycle_pos = (t - t0) mod T`, l'indice elemento `k` e l'offset di seek `delta`.
- Micro-correzioni di playback rate (`[0.995, 1.005]`) vengono applicate quando il drift interno supera ±40ms.
- La logica è implementata in modo identico in `whysignage-core/pkg/protocol/sync.go` e `whysignage-player/lib/core/sync/deterministic_sync.dart` con vettori di test condivisi.
