#!/bin/sh
set -eu

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
INSTALL_DIR="${JEEX_INSTALL_DIR:-${VELIN_INSTALL_DIR:-$SCRIPT_DIR}}"

if [ ! -f "$INSTALL_DIR/compose.yaml" ] || [ ! -f "$INSTALL_DIR/.env" ]; then
  echo "未在 ${INSTALL_DIR} 找到 Jeex Terminal，请先运行 install.sh。" >&2
  exit 1
fi

if grep -q '^VELIN_IMAGE=' "$INSTALL_DIR/.env"; then
  sed -i 's/^VELIN_/JEEX_/' "$INSTALL_DIR/.env"
  sed -i 's#^JEEX_IMAGE=.*#JEEX_IMAGE=ghcr.io/ttyob/jeex-terminal:latest#' "$INSTALL_DIR/.env"
else
  sed -i 's/^VELIN_/JEEX_/' "$INSTALL_DIR/.env"
fi
if ! grep -q '^JEEX_INSTALL_DIR=' "$INSTALL_DIR/.env"; then
  printf '\nJEEX_INSTALL_DIR=%s\n' "$INSTALL_DIR" >> "$INSTALL_DIR/.env"
fi

if command -v curl >/dev/null 2>&1; then
  curl -fsSL "https://raw.githubusercontent.com/ttyob/jeex-terminal/main/compose.release.yaml" -o "$INSTALL_DIR/compose.yaml.tmp"
elif command -v wget >/dev/null 2>&1; then
  wget -qO "$INSTALL_DIR/compose.yaml.tmp" "https://raw.githubusercontent.com/ttyob/jeex-terminal/main/compose.release.yaml"
else
  echo "需要 curl 或 wget 下载更新配置。" >&2
  exit 1
fi
mv "$INSTALL_DIR/compose.yaml.tmp" "$INSTALL_DIR/compose.yaml"

DOCKER="docker"
if ! docker info >/dev/null 2>&1; then
  if command -v sudo >/dev/null 2>&1 && sudo -n docker info >/dev/null 2>&1; then
    DOCKER="sudo docker"
  else
    echo "当前用户无权访问 Docker。" >&2
    exit 1
  fi
fi

cd "$INSTALL_DIR"
$DOCKER compose pull
$DOCKER compose up -d --remove-orphans
echo "Jeex Terminal 已更新：$($DOCKER compose ps --format json | tr '\n' ' ')"
