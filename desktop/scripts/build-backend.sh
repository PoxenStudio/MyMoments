#!/usr/bin/env bash
set -euo pipefail

TARGET="${1:-}"
if [ -z "$TARGET" ]; then
  case "$(uname -s)-$(uname -m)" in
    Darwin-arm64) TARGET="aarch64-apple-darwin" ;;
    Darwin-x86_64) TARGET="x86_64-apple-darwin" ;;
    Linux-x86_64) TARGET="x86_64-unknown-linux-gnu" ;;
    Linux-aarch64) TARGET="aarch64-unknown-linux-gnu" ;;
    MINGW*|MSYS*|CYGWIN*) TARGET="x86_64-pc-windows-msvc" ;;
    *) echo "无法识别当前平台，请显式传入 target triple" >&2; exit 1 ;;
  esac
fi

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"

case "$TARGET" in
  aarch64-apple-darwin) GOOS="darwin"; GOARCH="arm64"; EXT="" ;;
  x86_64-apple-darwin) GOOS="darwin"; GOARCH="amd64"; EXT="" ;;
  x86_64-unknown-linux-gnu) GOOS="linux"; GOARCH="amd64"; EXT="" ;;
  aarch64-unknown-linux-gnu) GOOS="linux"; GOARCH="arm64"; EXT="" ;;
  x86_64-pc-windows-msvc) GOOS="windows"; GOARCH="amd64"; EXT=".exe" ;;
  *) echo "不支持的 target：$TARGET" >&2; exit 1 ;;
esac

if [ "${SKIP_WEB_BUILD:-0}" != "1" ]; then
  (cd web && npm ci --no-audit --no-fund && DESKTOP_BUILD=1 npm run build)
  rm -rf internal/webui/static
  mkdir -p internal/webui/static
  cp -R web/dist/. internal/webui/static/
fi

mkdir -p desktop/src-tauri/binaries
CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" go build -trimpath -ldflags="-s -w" \
  -o "desktop/src-tauri/binaries/mymoments-backend-${TARGET}${EXT}" ./cmd/server
echo "[desktop] backend built: desktop/src-tauri/binaries/mymoments-backend-${TARGET}${EXT}"
