#!/usr/bin/env bash
set -euo pipefail

BIN="${1:?backend binary path required}"
if [ ! -f "$BIN" ]; then
  echo "backend binary not found: $BIN" >&2
  exit 1
fi
if [ ! -x "$BIN" ]; then
  echo "backend binary not executable: $BIN" >&2
  exit 1
fi

DATA_DIR="$(mktemp -d)"
PORT=$((18000 + RANDOM % 1000))
MYMOMENTS_ADDR="127.0.0.1:${PORT}" \
MYMOMENTS_DATA_DIR="$DATA_DIR" \
MYMOMENTS_LOG_DIR="$DATA_DIR/logs" \
MYMOMENTS_VERSION="verify" \
"$BIN" >"$DATA_DIR/verify.log" 2>&1 &
PID=$!

READY=0
for _ in $(seq 1 60); do
  if curl -fsS --connect-timeout 2 --max-time 2 "http://127.0.0.1:${PORT}/readyz" >/dev/null 2>&1; then
    READY=1
    break
  fi
  if ! kill -0 "$PID" 2>/dev/null; then
    break
  fi
  sleep 0.5
done

if command -v taskkill >/dev/null 2>&1 && [ -r "/proc/$PID/winpid" ]; then
  WINPID="$(cat "/proc/$PID/winpid" 2>/dev/null || true)"
  if [ -n "$WINPID" ]; then
    taskkill //PID "$WINPID" //T //F >/dev/null 2>&1 || true
  fi
fi
kill -TERM "$PID" 2>/dev/null || true
for _ in $(seq 1 20); do
  kill -0 "$PID" 2>/dev/null || break
  sleep 0.25
done
kill -KILL "$PID" 2>/dev/null || true
wait "$PID" 2>/dev/null || true

if [ "$READY" != "1" ]; then
  echo "backend readiness check failed" >&2
  tail -20 "$DATA_DIR/verify.log" >&2 || true
  rm -rf "$DATA_DIR"
  exit 1
fi
rm -rf "$DATA_DIR"
echo "backend verified: $BIN"
