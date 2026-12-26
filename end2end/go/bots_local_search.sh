#!/usr/bin/env bash
# Browser check of the managed SearXNG's first-run dialog and its toggle on the Bots > Web search tab (S6).
# The server runs with the managed search ON (IWF_SEARXNG is not set) and with no bot, so nothing is downloaded, installed
# or started: the supervisor only installs once a bot with the web toolset exists. Everything lives in a fresh mktemp
# directory, removed at the end. Run it with: end2end/go/bots_local_search.sh
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
WORK="$(mktemp -d)"
SERVER_PID=""
finish() {
  local status=$?
  if [ -n "$SERVER_PID" ]; then kill "$SERVER_PID" 2>/dev/null || true; wait "$SERVER_PID" 2>/dev/null || true; fi
  if [ "$status" -ne 0 ]; then echo "server log kept: $WORK/server.log" >&2; else rm -rf "$WORK"; fi
  exit "$status"
}
trap finish EXIT

export PLAYWRIGHT_BROWSERS_PATH="${PLAYWRIGHT_BROWSERS_PATH:-$HOME/.cache/ms-playwright}"
export PLAYWRIGHT_MODULE="${PLAYWRIGHT_MODULE:-/home/pablolm/.cache/playwright-shared/node_modules/playwright}"

free_port() { python3 -I -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }

(cd "$ROOT" && go build -o "$WORK/iworkflow" ./cmd/iworkflow)
PORT="$(free_port)"
mkdir -p "$WORK/home" "$WORK/tmp" "$WORK/iwf"

(
  cd "$WORK"
  exec env -i PATH="$PATH" HOME="$WORK/home" TMPDIR="$WORK/tmp" \
    IWF_HOME="$WORK/iwf" IWF_TLS=off IWF_LOG_LEVEL=info \
    IWF_GENTLE_SHELL_BIN="$ROOT/tests/fixtures/smoke_gentle_shell.sh" \
    "$WORK/iworkflow" --addr "127.0.0.1:$PORT" --site-root "$ROOT/web/static" > "$WORK/server.log" 2>&1
) &
SERVER_PID=$!

for _ in $(seq 1 50); do
  curl -fs "http://127.0.0.1:$PORT/healthz" > /dev/null && break
  sleep 0.2
done

# The first-run questions before the search dialog: an agent, then the mode. The language is the cookie the browser sends.
curl -fsS -X POST -d 'runtime=gentle-shell' "http://127.0.0.1:$PORT/agent-settings/prompt" > /dev/null
curl -fsS -X POST -d 'mode=chat' "http://127.0.0.1:$PORT/preferences/agent-mode/prompt" > /dev/null

BASE_URL="http://127.0.0.1:$PORT" IWF_HOME="$WORK/iwf" SERVER_LOG="$WORK/server.log" node "$ROOT/end2end/go/bots_local_search.cjs"
