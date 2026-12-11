#!/usr/bin/env bash
set -euo pipefail

# WhySignage OS Read-Only Appliance Image Builder (ARM64 Raspberry Pi / x86_64 Mini-PC)
# Configures A/B OTA rootfs slots, OverlayFS read-only root protection, separate persistent
# /var/lib/whysignage CAS partition with fsck.mode=force, watchdog, and signed USB firstboot.

TARGET_ROOT="${1:-/mnt/whysignage-rootfs}"
ARCH="${2:-arm64}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CORE_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"

echo "[whysignage-appliance] Configuring read-only appliance in ${TARGET_ROOT} (${ARCH})"

mkdir -p \
  "${TARGET_ROOT}/etc/systemd/system/multi-user.target.wants" \
  "${TARGET_ROOT}/etc/systemd/system.conf.d" \
  "${TARGET_ROOT}/etc/whysignage" \
  "${TARGET_ROOT}/var/lib/whysignage/slots/slot_a" \
  "${TARGET_ROOT}/var/lib/whysignage/slots/slot_b" \
  "${TARGET_ROOT}/var/lib/whysignage/cas" \
  "${TARGET_ROOT}/var/lib/whysignage/quarantine" \
  "${TARGET_ROOT}/usr/local/bin"

# 1. Install helper & player binaries if prebuilt
if [ -x "${CORE_ROOT}/bin/whysignage-helper" ]; then
  install -m 0755 "${CORE_ROOT}/bin/whysignage-helper" "${TARGET_ROOT}/usr/local/bin/whysignage-helper"
fi
if [ -x "${CORE_ROOT}/bin/whysignage-player" ]; then
  install -m 0755 "${CORE_ROOT}/bin/whysignage-player" "${TARGET_ROOT}/var/lib/whysignage/slots/slot_a/whysignage-player"
  ln -sf /var/lib/whysignage/slots/slot_a/whysignage-player "${TARGET_ROOT}/usr/local/bin/whysignage-player"
fi
if [ -f "${CORE_ROOT}/deploy/systemd/whysignage-helper.service" ]; then
  install -m 0644 "${SCRIPT_DIR}/../systemd/whysignage-helper.service" "${TARGET_ROOT}/etc/systemd/system/whysignage-helper.service"
  ln -sf /etc/systemd/system/whysignage-helper.service "${TARGET_ROOT}/etc/systemd/system/multi-user.target.wants/whysignage-helper.service"
fi

# 2. A/B GPT partition layout descriptor for automated image provisioning tools (sfdisk)
cat > "${TARGET_ROOT}/etc/whysignage/partitions-${ARCH}.sfdisk" <<'EOF'
label: gpt
# 1: EFI/Boot (FAT32, 512M) - holds kernel & optional whysignage-init.json
size=512M, type=C12A7328-F81F-11D2-BA4B-00A0C93EC93B, name="WHYSIGNAGE_BOOT"
# 2: Immutable RootFS Slot A (4G)
size=4096M, type=0FC63DAF-8483-4772-8E79-3D69D8477DE4, name="ROOTFS_A"
# 3: Immutable RootFS Slot B (4G, atomic OTA rollback)
size=4096M, type=0FC63DAF-8483-4772-8E79-3D69D8477DE4, name="ROOTFS_B"
# 4: Persistent Writable CAS & Identity Partition (remainder)
type=0FC63DAF-8483-4772-8E79-3D69D8477DE4, name="WHYSIGNAGE_DATA"
EOF

# 3. Hardware Watchdog (auto-reboot on kernel/player hang)
cat > "${TARGET_ROOT}/etc/systemd/system.conf.d/whysignage-watchdog.conf" <<'EOF'
[Manager]
RuntimeWatchdogSec=15s
RebootWatchdogSec=2min
ShutdownWatchdogSec=2min
EOF

# 4. Separate persistent data partition + RAM tmpfs mounts
touch "${TARGET_ROOT}/etc/fstab"
if ! grep -q "/var/lib/whysignage" "${TARGET_ROOT}/etc/fstab"; then
  cat >> "${TARGET_ROOT}/etc/fstab" <<'EOF'
LABEL=WHYSIGNAGE_DATA /var/lib/whysignage ext4 defaults,noatime,commit=5,x-systemd.device-timeout=10s 0 2
tmpfs /tmp tmpfs defaults,nosuid,nodev,size=256M 0 0
tmpfs /var/log tmpfs defaults,nosuid,nodev,size=128M 0 0
EOF
fi

# 5. Install and enable first-boot signed USB provisioner
install -m 0755 "${SCRIPT_DIR}/whysignage-firstboot.sh" "${TARGET_ROOT}/usr/local/bin/whysignage-firstboot.sh"
install -m 0644 "${SCRIPT_DIR}/whysignage-firstboot.service" "${TARGET_ROOT}/etc/systemd/system/whysignage-firstboot.service"
ln -sf /etc/systemd/system/whysignage-firstboot.service "${TARGET_ROOT}/etc/systemd/system/multi-user.target.wants/whysignage-firstboot.service"

# 5b. Seed default server.env with canonical PUBLIC_BASE_URL for all-in-one / local-server appliances
if [ ! -f "${TARGET_ROOT}/etc/whysignage/server.env" ]; then
  printf 'PUBLIC_BASE_URL=http://localhost:8080\n' > "${TARGET_ROOT}/etc/whysignage/server.env"
  chmod 0600 "${TARGET_ROOT}/etc/whysignage/server.env"
fi

# 6. Enable OverlayFS read-only root + fsck.mode=force for blackouts (ARM64 RPi & x86_64)
echo 'overlayroot="tmpfs:swap=1,recurse=0"' > "${TARGET_ROOT}/etc/overlayroot.conf"
if [ "${ARCH}" = "arm64" ]; then
  mkdir -p "${TARGET_ROOT}/boot/firmware"
  CMDLINE="${TARGET_ROOT}/boot/firmware/cmdline.txt"
  if [ -f "${CMDLINE}" ]; then
    for flag in "fsck.mode=force" "fsck.repair=yes" "overlaytmpfs"; do
      if ! grep -q "${flag}" "${CMDLINE}"; then
        sed -i.bak "s|$| ${flag}|" "${CMDLINE}" && rm -f "${CMDLINE}.bak"
      fi
    done
  else
    echo "console=serial0,115200 root=LABEL=ROOTFS_A rootfstype=ext4 ro rootwait fsck.mode=force fsck.repair=yes overlaytmpfs" > "${CMDLINE}"
  fi
fi

echo "[whysignage-appliance] Image preparation complete (${ARCH})."
