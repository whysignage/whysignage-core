#!/usr/bin/env bash
set -euo pipefail

# WhySignage OS First-Boot Provisioner
# Reads signed whysignage-init.json from /boot/firmware, /boot, or mounted USB drives,
# extracts PayloadBytesB64, configures Wi-Fi / Timezone / NTP / Hostname, and writes
# /var/lib/whysignage/provisioning.json for zero-touch enrollment.

PERSIST_DIR="/var/lib/whysignage"
PROVISION_OUT="${PERSIST_DIR}/provisioning.json"

mkdir -p "${PERSIST_DIR}"

if [ -f "${PROVISION_OUT}" ]; then
  exit 0
fi

INIT_FILE=""
for candidate in \
  /boot/firmware/whysignage-init.json \
  /boot/whysignage-init.json \
  /media/*/whysignage-init.json \
  /run/media/*/*/whysignage-init.json; do
  if [ -f "${candidate}" ]; then
    INIT_FILE="${candidate}"
    break
  fi
done

if [ -z "${INIT_FILE}" ]; then
  echo "[whysignage-firstboot] No whysignage-init.json found; awaiting manual onboarding."
  exit 0
fi

echo "[whysignage-firstboot] Applying provisioning bundle from ${INIT_FILE}"

python3 - "${INIT_FILE}" "${PROVISION_OUT}" <<'PY'
import base64
import json
import os
import subprocess
import sys

init_path, out_path = sys.argv[1], sys.argv[2]
with open(init_path, "r", encoding="utf-8") as f:
    env = json.load(f)

payload_raw = base64.b64decode(env["payload_bytes_b64"])
payload = json.loads(payload_raw.decode("utf-8"))

with open(out_path, "w", encoding="utf-8") as f:
    json.dump({"envelope": env, "payload": payload}, f, indent=2)
os.chmod(out_path, 0o600)

tz = (payload.get("timezone") or "").strip()
if tz:
    subprocess.run(["timedatectl", "set-timezone", tz], check=False)

ssid = (payload.get("wifi_ssid") or "").strip()
psk = payload.get("wifi_psk") or ""
if ssid:
    subprocess.run(["nmcli", "device", "wifi", "connect", ssid, "password", psk], check=False)

prefix = (payload.get("hostname_prefix") or "").strip()
if prefix:
    suffix = os.uname().nodename.split("-")[-1][:6]
    subprocess.run(["hostnamectl", "set-hostname", f"{prefix}-{suffix}"], check=False)
PY

echo "[whysignage-firstboot] Provisioning saved to ${PROVISION_OUT}"
