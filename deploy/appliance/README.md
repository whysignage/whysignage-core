# WhySignage OS — Read-Only Appliance (OverlayFS + A/B OTA + USB Provisioning)

Questa directory contiene i template e gli script per generare immagini **WhySignage OS** resistenti ai blackout elettrici per nodi **Raspberry Pi 4/5 (ARM64)** e mini-PC **x86_64**:

- **Rootfs in sola lettura (OverlayFS / overlayroot):** nessuna scrittura persistente su `/usr`, `/etc` o `/` dopo il primo provisioning.
- **Partizione Dati Separata (`/var/lib/whysignage`):** ospita la cache CAS SHA-256, i certificati e `provisioning.json` su ext4 con controllo fsck automatico al boot.
- **Slot A/B Atomici (`/opt/whysignage/slot-a`, `slot-b`):** gestiti nativamente da `whysignage-helper` con rollback automatico se l'OTA health check fallisce.
- **Hardware Watchdog (`/etc/systemd/system.conf.d/whysignage-watchdog.conf`):** riavvio forzato automatico su freeze kernel/sistema entro 15s–2m.
- **Zero-Touch USB Provisioning:** generare dalla dashboard il file firmato `whysignage-init.json` (`POST /api/v1/appliance/init-bundle`) e copiarlo su `/boot/firmware/whysignage-init.json` o su chiavetta USB formattata FAT32.
- **URL canonico server (`PUBLIC_BASE_URL`) e KEK dedicata:** sulle appliance all-in-one che eseguono anche `whysignage-server`, `whysignage-firstboot.sh` genera automaticamente una chiave dedicata `WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE=/var/lib/whysignage/kek.key` (`0600`) sulla partizione persistente e configura `PUBLIC_BASE_URL` in `/etc/whysignage/server.env` (o da `public_base_url` nel bundle firmato `whysignage-init.json`).
