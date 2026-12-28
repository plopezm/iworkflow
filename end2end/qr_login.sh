#!/usr/bin/env bash
# QR login e2e: starts the real server over HTTPS on this machine's LAN address (token required, nothing else faked)
# and runs end2end/qr_login.e2e.cjs against it. Screenshots land in $QR_SCREENSHOT_DIR (default: the run dir).
# Usage: end2end/qr_login.sh        Requires go, node, python3 and a Playwright install (see end2end/go/run_go.sh).
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORK="$(mktemp -d)"
RUN_DIR="${IWF_E2E_RUN_DIR:-/tmp/iwf-qr-login-$(date +%Y%m%d-%H%M%S)}"
mkdir -p "$RUN_DIR"
finish() {
  local status=$?
  kill "${SERVER_PID:-}" 2>/dev/null || true
  wait "${SERVER_PID:-}" 2>/dev/null || true
  cp "$WORK/server.log" "$RUN_DIR/" 2>/dev/null || true
  rm -rf "$WORK"
  echo "▶ run output kept in: $RUN_DIR" >&2
  exit "$status"
}
trap finish EXIT

# The LAN address of this machine (the one with the default route); QR_LAN_IP overrides it.
detect_lan_ip() {
  python3 -I -c 'import socket; s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM); s.connect(("192.0.2.1", 9)); print(s.getsockname()[0])' 2>/dev/null
}
LAN_IP="${QR_LAN_IP:-$(detect_lan_ip)}" ||
  { echo "cannot detect the LAN address (no default route?); set QR_LAN_IP=<address of this machine>" >&2; exit 1; }
PORT="$(python3 -I -c 'import socket; s = socket.socket(); s.bind(("0.0.0.0", 0)); print(s.getsockname()[1])')"
cd "$ROOT"
[ -f web/static/app.css ] || tailwindcss -i web/tailwind.css -o web/static/app.css --minify
go build -p 2 -o "$WORK/iworkflow" ./cmd/iworkflow
mkdir -p "$WORK/home" "$WORK/tmp"
(
  cd "$WORK"
  exec env -i PATH="$PATH" HOME="$WORK/home" TMPDIR="$WORK/tmp" IWF_HOME="$WORK/iwf" IWF_SEARXNG=off IWF_LOG_LEVEL=info \
    "$WORK/iworkflow" --addr "$LAN_IP:$PORT" --site-root "$ROOT/web/static" > "$WORK/server.log" 2>&1
) &
SERVER_PID=$!
READY=0
for _ in $(seq 1 100); do
  kill -0 "$SERVER_PID" 2>/dev/null || break
  if curl -fsk "https://$LAN_IP:$PORT/healthz" > /dev/null 2>&1; then READY=1; break; fi
  sleep 0.2
done
if [ "$READY" != 1 ]; then
  echo "the server did not become ready on https://$LAN_IP:$PORT (it exited or timed out); last log lines:" >&2
  tail -10 "$WORK/server.log" >&2
  exit 1
fi
TOKEN="$(sed -n 's/.*access token.*token=\([0-9a-fA-F]\{64\}\).*/\1/p' "$WORK/server.log" | head -1)"
[ -n "$TOKEN" ] || { echo "no access token in the server log:" >&2; tail -5 "$WORK/server.log" >&2; exit 1; }
QR_BASE_URL="https://$LAN_IP:$PORT" QR_TOKEN="$TOKEN" QR_SCREENSHOT_DIR="${QR_SCREENSHOT_DIR:-$RUN_DIR}" \
  node "$ROOT/end2end/qr_login.e2e.cjs"
