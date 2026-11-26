# ADR 0004 — PoC Linux Desktop Multivideo + WebView Multizona

- **Stato:** Accettato (Fase 1)
- **Data:** 2026-11-26

## Decisione
Su Linux Desktop (X11/Wayland, Flatpak `com.whysignage.Player`) il client Flutter combina:
- `media_kit` (`libmpv` con accelerazione hardware VA-API/VDPAU/NVDEC) per zone video simultanee con controllo audio/volume indipendente.
- Strategia esplicita di compositing WebView (`webview_cef` / WebKitGTK offscreen texture) documentata e validata tramite schermata dedicata `LinuxMultizonePocScreen` in `whysignage-player` con benchmark z-ordering, trasparenza alpha, FPS e drift sync.
- Il supporto Linux headless DRM/KMS (Raspberry Pi `flutter-pi`) è posticipato oltre la Fase 1.
