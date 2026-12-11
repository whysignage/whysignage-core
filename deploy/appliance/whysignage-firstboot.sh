#!/usr/bin/env bash
set -euo pipefail

# WhySignage OS First-Boot Provisioner
# Reads signed whysignage-init.json from /boot/firmware, /boot, or mounted USB drives,
# verifies Ed25519 signature via whysignage-helper -verify-init, configures Wi-Fi / Country /
# Timezone / NTP / Hostname / Read-Only OverlayFS, and persists /var/lib/whysignage/provisioning.json.

PERSIST_DIR="/var/lib/whysignage"
PROVISION_OUT="${PERSIST_DIR}/provisioning.json"
HELPER_BIN="${WHYSIGNAGE_HELPER_BIN:-/usr/local/bin/whysignage-helper}"

mkdir -p "${PERSIST_DIR}"

if [ ! -f "${PROVISION_OUT}" ]; then
  INIT_FILE=""
  for candidate in \
    "${WHYSIGNAGE_INIT_FILE:-}" \
    /boot/firmware/whysignage-init.json \
    /boot/whysignage-init.json \
    /media/*/whysignage-init.json \
    /run/media/*/*/whysignage-init.json; do
    if [ -n "${candidate}" ] && [ -f "${candidate}" ]; then
      INIT_FILE="${candidate}"
      break
    fi
  done

  if [ -z "${INIT_FILE}" ]; then
    echo "[whysignage-firstboot] No whysignage-init.json found; awaiting manual onboarding."
    exit 0
  fi

  if [ ! -x "${HELPER_BIN}" ]; then
    if command -v whysignage-helper >/dev/null 2>&1; then
      HELPER_BIN="$(command -v whysignage-helper)"
    else
      echo "[whysignage-firstboot] ERROR: whysignage-helper binary required to verify Ed25519 signature!" >&2
      exit 1
    fi
  fi

  echo "[whysignage-firstboot] Verifying Ed25519 signature on ${INIT_FILE}"
  if [ -f /etc/whysignage/provisioning.pub ]; then
    export WHYSIGNAGE_PROVISIONING_PUBKEY_B64="$(tr -d '\n\r ' </etc/whysignage/provisioning.pub)"
  fi
  VERIFIED_PAYLOAD_JSON="$("${HELPER_BIN}" -verify-init "${INIT_FILE}")"

  python3 - "${INIT_FILE}" "${PROVISION_OUT}" "${VERIFIED_PAYLOAD_JSON}" <<'PY'
import json, os, sys
init_path, out_path, payload_raw = sys.argv[1], sys.argv[2], sys.argv[3]
with open(init_path, "r", encoding="utf-8") as f:
    env = json.load(f)
payload = json.loads(payload_raw)
with open(out_path, "w", encoding="utf-8") as f:
    json.dump({"envelope": env, "payload": payload}, f, indent=2)
os.chmod(out_path, 0o600)
PY
fi

# Always re-apply volatile /etc settings (timezone, Wi-Fi, NTP, hostname, rotation, overlayroot) across OverlayFS reboots.
python3 - "${PROVISION_OUT}" <<'PY'
import json
import os
import subprocess
import sys

with open(sys.argv[1], "r", encoding="utf-8") as f:
    data = json.load(f)
payload = data.get("payload") or data

tz = (payload.get("timezone") or "").strip()
if tz:
    subprocess.run(["timedatectl", "set-timezone", tz], check=False)

country = (payload.get("wifi_country") or "").strip()
if country:
    subprocess.run(["iw", "reg", "set", country], check=False)

ssid = (payload.get("wifi_ssid") or "").strip()
psk = payload.get("wifi_psk") or ""
if ssid:
    subprocess.run(["nmcli", "device", "wifi", "connect", ssid, "password", psk], check=False)

ntp = (payload.get("ntp_server") or "").strip()
if ntp:
    os.makedirs("/etc/systemd/timesyncd.conf.d", exist_ok=True)
    with open("/etc/systemd/timesyncd.conf.d/whysignage.conf", "w", encoding="utf-8") as tf:
        tf.write(f"[Time]\nNTP={ntp}\n")
    subprocess.run(["systemctl", "restart", "systemd-timesyncd"], check=False)

prefix = (payload.get("hostname_prefix") or "").strip()
if prefix:
    suffix = os.uname().nodename.split("-")[-1][:6]
    subprocess.run(["hostnamectl", "set-hostname", f"{prefix}-{suffix}"], check=False)

rot = payload.get("display_rotation")
if isinstance(rot, int) and rot in (0, 90, 180, 270):
    os.makedirs("/etc/whysignage", exist_ok=True)
    with open("/etc/whysignage/display_rotation", "w", encoding="utf-8") as rf:
        rf.write(str(rot))
    if os.path.exists("/usr/bin/wlr-randr") and os.environ.get("WAYLAND_DISPLAY"):
        tf_val = {0: "normal", 90: "90", 180: "180", 270: "270"}[rot]
        subprocess.run(["wlr-randr", "--output", "HDMI-A-1", "--transform", tf_val], check=False)

if payload.get("read_only_rootfs"):
    if os.path.exists("/usr/bin/raspi-config"):
        subprocess.run(["raspi-config", "nonint", "enable_overlayfs"], check=False)
    elif os.path.exists("/etc/overlayroot.conf") or os.path.exists("/usr/sbin/overlayroot-chroot"):
        with open("/etc/overlayroot.local.conf", "w", encoding="utf-8") as oc:
            oc.write('overlayroot="tmpfs:swap=1,recurse=0"\n')

pub_url = (payload.get("public_base_url") or "").strip()
os.makedirs("/etc/whysignage", exist_ok=True)
env_path = "/etc/whysignage/server.env"
kek_path = "/var/lib/whysignage/kek.key"
if not os.path.exists(kek_path):
    with open(kek_path, "w", encoding="utf-8") as kf:
        kf.write(os.urandom(32).hex() + "\n")
    os.chmod(kek_path, 0o600)

lines = []
if os.path.exists(env_path):
    with open(env_path, "r", encoding="utf-8") as ef:
        lines = [
            ln for ln in ef.readlines()
            if not ln.startswith("WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE=")
            and (not pub_url or not ln.startswith("PUBLIC_BASE_URL="))
        ]
lines.append(f"WHYSIGNAGE_KEY_ENCRYPTION_KEY_FILE={kek_path}\n")
if pub_url and (pub_url.startswith("https://") or pub_url.startswith("http://")) and not any(c.isspace() for c in pub_url):
    lines.append(f"PUBLIC_BASE_URL={pub_url}\n")
with open(env_path, "w", encoding="utf-8") as ef:
    ef.writelines(lines)
os.chmod(env_path, 0o600)
PY

echo "[whysignage-firstboot] Verified provisioning saved to ${PROVISION_OUT}"
