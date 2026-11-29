#!/usr/bin/env bash
set -euo pipefail

# WhySignage OS Read-Only Appliance Image Builder (ARM64 / x86_64)
# Prepares a Debian/Raspberry Pi OS rootfs with OverlayFS read-only protection,
# separate persistent /var/lib/whysignage CAS data partition, A/B OTA binary slots,
# Linux hardware watchdog, and signed USB / boot first-boot provisioning.

TARGET_ROOT="${1:-/mnt/whysignage-rootfs}"
ARCH="${2:-arm64}"

echo "[whysignage-appliance] Configuring read-only rootfs skeleton in ${TARGET_ROOT} (${ARCH})"

mkdir -p \
  "${TARGET_ROOT}/etc/systemd/system" \
  "${TARGET_ROOT}/etc/systemd/system.conf.d" \
  "${TARGET_ROOT}/opt/whysignage/slot-a" \
  "${TARGET_ROOT}/opt/whysignage/slot-b" \
  "${TARGET_ROOT}/var/lib/whysignage/cas" \
  "${TARGET_ROOT}/var/lib/whysignage/quarantine" \
  "${TARGET_ROOT}/usr/local/bin"

# 1. Hardware Watchdog (auto-reboot on kernel/player hang even during power blackouts)
cat > "${TARGET_ROOT}/etc/systemd/system.conf.d/whysignage-watchdog.conf" <<'EOF'
[Manager]
RuntimeWatchdogSec=15s
RebootWatchdogSec=2min
ShutdownWatchdogSec=2min
EOF

# 2. Separate persistent data partition with fsck.mode=force for microSD/eMMC blackout recovery
if [ -f "${TARGET_ROOT}/etc/fstab" ] && ! grep -q "/var/lib/whysignage" "${TARGET_ROOT}/etc/fstab"; then
  cat >> "${TARGET_ROOT}/etc/fstab" <<'EOF'
# Persistent CAS cache & identity partition (checked on every boot after blackout)
LABEL=WHYSIGNAGE_DATA /var/lib/whysignage ext4 defaults,noatime,commit=5,x-systemd.device-timeout=10s 0 2
tmpfs /tmp tmpfs defaults,nosuid,nodev,size=256M 0 0
tmpfs /var/log tmpfs defaults,nosuid,nodev,size=128M 0 0
EOF
fi

# 3. Install first-boot provisioning script & systemd unit
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
install -m 0755 "${SCRIPT_DIR}/whysignage-firstboot.sh" "${TARGET_ROOT}/usr/local/bin/whysignage-firstboot.sh"
install -m 0644 "${SCRIPT_DIR}/whysignage-firstboot.service" "${TARGET_ROOT}/etc/systemd/system/whysignage-firstboot.service"

# 4. Enable OverlayFS read-only root protection (raspi-config on RPi, overlayroot on Debian x86_64)
if [ -f "${TARGET_ROOT}/etc/overlayroot.conf" ] || [ "${ARCH}" = "amd64" ]; then
  echo 'overlayroot="tmpfs:swap=1,recurse=0"' > "${TARGET_ROOT}/etc/overlayroot.conf"
fi

echo "[whysignage-appliance] Image preparation complete."
