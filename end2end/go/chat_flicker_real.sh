#!/usr/bin/env bash
# Real-agent e2e of the chat flicker scenarios (end2end/go/chat_flicker.e2e.cjs). Unlike run_go.sh, which runs every
# agent as a fake fixture, this starts the Go server with the real pi binary, so it spends model usage. The prompts
# ask for one word, so the scenarios stay cheap. Isolation: IWF_HOME and the worktrees live under a mktemp -d; pi keeps
# the real HOME because that is where its login and settings are (it only reads them).
#
# Usage:
#   end2end/go/chat_flicker_real.sh
#   IWF_REAL_PI_BIN=/path/to/pi end2end/go/chat_flicker_real.sh
#   IWF_E2E_RUN_DIR=/path/to/run-dir end2end/go/chat_flicker_real.sh   # where the logs are kept
# Requires go, node, python3, git, curl, tailwindcss and the Playwright install that run_go.sh needs; set
# PLAYWRIGHT_MODULE (path to node_modules/playwright) when it is not under ~/.cache/playwright-shared. Linux only: the
# cleanup finds leftover agents through /proc.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
WORK="$(mktemp -d)"
RUN_DIR="${IWF_E2E_RUN_DIR:-/tmp/iwf-e2e-real-runs/$(date +%Y%m%d-%H%M%S)-$$}"
PI_BIN="${IWF_REAL_PI_BIN:-$(command -v pi || true)}"
IWF_HOME_DIR="$WORK/iwf"
mkdir -p "$RUN_DIR"

# Stops the server (its shutdown stops the agents it started), keeps the logs in RUN_DIR, then removes the scratch dir.
# Any agent process still running with its cwd under the scratch dir is ours, so it is stopped too; processes outside
# the scratch dir are never touched.
finish() {
  local status=$?
  kill "${SERVER_PID:-}" 2>/dev/null || true
  wait "${SERVER_PID:-}" 2>/dev/null || true
  local proc cwd
  for proc in /proc/[0-9]*; do
    cwd="$(readlink "$proc/cwd" 2>/dev/null || true)"
    case "$cwd" in
      "$WORK"/*) echo "▶ stopping leftover agent ${proc#/proc/} in $cwd" >&2; kill "${proc#/proc/}" 2>/dev/null || true ;;
    esac
  done
  mkdir -p "$RUN_DIR"
  cp "$WORK"/*.log "$RUN_DIR"/ 2>/dev/null || true
  cp "$IWF_HOME_DIR"/workspaces.db* "$RUN_DIR"/ 2>/dev/null || true
  rm -rf "$WORK"
  echo "▶ run logs kept in: $RUN_DIR" >&2
  exit "$status"
}
trap finish EXIT

export PLAYWRIGHT_BROWSERS_PATH="${PLAYWRIGHT_BROWSERS_PATH:-$HOME/.cache/ms-playwright}"
export PLAYWRIGHT_MODULE="${PLAYWRIGHT_MODULE:-/home/pablolm/.cache/playwright-shared/node_modules/playwright}"

free_port() { python3 -I -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }

[ -n "$PI_BIN" ] && [ -x "$PI_BIN" ] || { echo "pi binary not found or not executable: ${PI_BIN:-<none>}" >&2; exit 1; }
command -v tailwindcss >/dev/null 2>&1 || { echo "tailwindcss is not installed: run 'make tools' (the CSS is built into the scratch dir)" >&2; exit 1; }

cd "$ROOT"
go build -tags sherpa -o "$WORK/iworkflow" ./cmd/iworkflow

# The site root is a scratch copy, so the worktree never gets the git-ignored app.css. Tailwind scans the templates
# from the repository root (cwd).
cp -r "$ROOT/web/static" "$WORK/site"
tailwindcss -i "$ROOT/web/tailwind.css" -o "$WORK/site/app.css" --minify > "$WORK/tailwind.log" 2>&1

mkdir -p "$WORK/tmp"

PORT="$(free_port)"

# Server: started from the scratch dir, as in run_go.sh. The real pi binary is the only agent; claude and cursor stay
# on their fixtures because this suite does not use them.
(
  cd "$WORK"
  exec env -i PATH="$PATH" HOME="$HOME" TMPDIR="$WORK/tmp" \
    GIT_AUTHOR_NAME=smoke GIT_AUTHOR_EMAIL=smoke@localhost \
    GIT_COMMITTER_NAME=smoke GIT_COMMITTER_EMAIL=smoke@localhost \
    IWF_HOME="$IWF_HOME_DIR" \
    IWF_TLS=off \
    IWF_SEARXNG=off \
    IWF_GENTLE_SHELL_BIN="$PI_BIN" \
    IWF_LOG_LEVEL=debug \
    IWF_PI_BIN="$PI_BIN" \
    IWF_CURSOR_BIN="$ROOT/tests/fixtures/smoke_cursor.sh" \
    IWF_CLAUDE_BIN="$ROOT/tests/fixtures/smoke_claude.sh" \
    "$WORK/iworkflow" --addr "127.0.0.1:$PORT" --site-root "$WORK/site" > "$WORK/server.log" 2>&1
) &
SERVER_PID=$!

for _ in $(seq 1 50); do
  curl -fs "http://127.0.0.1:$PORT/healthz" > /dev/null && break
  sleep 0.2
done
curl -fs "http://127.0.0.1:$PORT/healthz" > /dev/null || { echo "the server did not start: see $WORK/server.log" >&2; exit 1; }

# The first-run prompts (agent, then agent mode) would cover the page: answer them as run_go.sh does, with gentle-shell and
# Chat. The prompt answers 200 even when it refuses the choice, so the store is checked too.
curl -fsS -X POST -d 'runtime=gentle-shell' "http://127.0.0.1:$PORT/agent-settings/prompt" > /dev/null
curl -fsS "http://127.0.0.1:$PORT/api/agent-settings" | grep -q '"runtime":"gentle-shell"' || { echo "the agent was not stored: see $WORK/server.log" >&2; exit 1; }
curl -fsS -X POST -d 'mode=chat' "http://127.0.0.1:$PORT/preferences/agent-mode/prompt" > /dev/null

export SMOKE_BASE_URL="http://127.0.0.1:$PORT"
export SMOKE_TMP_DIR="$WORK/tmp" WORK_TMP_DIR="$WORK/tmp"
export IWF_E2E_SERVER_LOG="$WORK/server.log" IWF_E2E_RUN_DIR="$RUN_DIR"

set +e
env HOME="$HOME" IWF_E2E_TARGET=go IWF_E2E_REAL_AGENT=1 node end2end/run.e2e.cjs chat_flicker 2>&1 | tee "$RUN_DIR/runner.log"
STATUS=${PIPESTATUS[0]}
set -e
exit "$STATUS"
