#!/usr/bin/env bash
set -euo pipefail

MODE="server"
INSTALL_DIR="/opt/whysignage"
VERSION="v2.54.4"
DOMAIN="signage.local"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --mode)
      MODE="${2:-server}"
      shift 2
      ;;
    --dir)
      INSTALL_DIR="${2:-/opt/whysignage}"
      shift 2
      ;;
    --version)
      VERSION="${2:-v2.54.4}"
      shift 2
      ;;
    --domain)
      DOMAIN="${2:-signage.local}"
      shift 2
      ;;
    *)
      echo "Usage: $0 [--mode server|helper] [--dir /opt/whysignage] [--version v2.54.4] [--domain signage.example.com]"
      exit 1
      ;;
  esac
done

echo "=== WhySignage Auto-Installer (mode=${MODE}, version=${VERSION}) ==="

if [[ "${MODE}" == "server" ]]; then
  command -v docker >/dev/null 2>&1 || {
    echo "Docker non trovato. Installazione Docker..."
    curl -fsSL https://get.docker.com | sh
  }
  mkdir -p "${INSTALL_DIR}"
  cd "${INSTALL_DIR}"
  if [[ ! -f docker-compose.yml ]]; then
    curl -fsSL "https://raw.githubusercontent.com/whysignage/whysignage-core/${VERSION}/deploy/docker-compose.prod.yml" -o docker-compose.yml
  fi
  if [[ ! -f Caddyfile ]]; then
    curl -fsSL "https://raw.githubusercontent.com/whysignage/whysignage-core/${VERSION}/deploy/Caddyfile" -o Caddyfile
  fi
  if [[ ! -f .env ]]; then
    JWT_SECRET="$(openssl rand -hex 32 2>/dev/null || head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')"
    KEY_ENCRYPTION_KEY="$(openssl rand -hex 32 2>/dev/null || head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')"
    POSTGRES_PASSWORD="$(openssl rand -hex 24 2>/dev/null || head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')"
    S3_ACCESS_KEY="wsadmin_$(openssl rand -hex 4 2>/dev/null || echo 01)"
    S3_SECRET_KEY="$(openssl rand -hex 24 2>/dev/null || head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')"
    cat > .env <<EOF
WHYSIGNAGE_VERSION=${VERSION}
WHYSIGNAGE_ENV=production
DOMAIN=${DOMAIN}
PUBLIC_BASE_URL=https://${DOMAIN}
PORT=8080
POSTGRES_PASSWORD=${POSTGRES_PASSWORD}
S3_ACCESS_KEY=${S3_ACCESS_KEY}
S3_SECRET_KEY=${S3_SECRET_KEY}
JWT_SECRET=${JWT_SECRET}
WHYSIGNAGE_KEY_ENCRYPTION_KEY=${KEY_ENCRYPTION_KEY}
STORAGE_DRIVER=s3
CORS_ALLOWED_ORIGINS=https://${DOMAIN}
TRUST_PROXY_HEADERS=false
WHYSIGNAGE_ENFORCE_LICENSE=false
RELAY_URL=wss://relay.whysignage.com
GOTENBERG_URL=
EDGECACHE_AUTH_TOKEN=
EOF
  fi
  docker compose pull
  docker compose up -d
  echo "WhySignage Server avviato su porta 8080 (directory: ${INSTALL_DIR})."
elif [[ "${MODE}" == "helper" ]]; then
  ARCH="$(uname -m)"
  case "${ARCH}" in
    x86_64|amd64) GOARCH="amd64" ;;
    aarch64|arm64) GOARCH="arm64" ;;
    *) echo "Architettura non supportata: ${ARCH}"; exit 1 ;;
  esac
  BIN_PATH="/usr/local/bin/whysignage-helper"
  curl -fsSL "https://github.com/whysignage/whysignage-core/releases/download/${VERSION}/whysignage-helper-linux-${GOARCH}" -o "${BIN_PATH}"
  chmod +x "${BIN_PATH}"
  curl -fsSL "https://raw.githubusercontent.com/whysignage/whysignage-core/${VERSION}/deploy/systemd/whysignage-helper.service" -o /etc/systemd/system/whysignage-helper.service
  systemctl daemon-reload
  systemctl enable --now whysignage-helper.service
  echo "WhySignage Helper Supervisor installato e avviato come servizio systemd."
else
  echo "Modalità non valida: ${MODE} (atteso: server | helper)"
  exit 1
fi
