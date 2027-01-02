#!/usr/bin/env bash
# E2E suite against the Go server with fake agents (no model use).
# Builds cmd/iworkflow, starts it on a free port with an isolated HOME and database in a temporary
# directory (never the user's ~/.iworkflow), starts the Jira and GitLab mocks, and runs the runner
# in Go mode (IWF_E2E_TARGET=go). See end2end/go/README.md for the full usage.
#
# The suite runs in shards in parallel: each shard is its own server, database, HOME, mocks and ports, and runs the modules
# end2end/go/shards.cjs gave it (balanced by the recorded durations in shard_timings.json). The binaries are built once.
# IWF_E2E_SHARDS sets the number of shards (default 3); IWF_E2E_SHARDS=1 runs the whole suite in one server, as before.
# Every shard keeps its logs in its own directory of the run directory; one merged summary ends the run, and the exit
# status is nonzero when a shard or a test fails. Ctrl-C, TERM or HUP stops every shard. No test is retried.
#
# Usage:
#   end2end/go/run_go.sh                       # whole Go suite (end2end/go/*.e2e.cjs), in 3 shards
#   IWF_E2E_SHARDS=3 end2end/go/run_go.sh      # the same suite in 3 shards
#   IWF_E2E_SHARDS=1 end2end/go/run_go.sh      # the same suite in one server (sequential)
#   end2end/go/run_go.sh workspaces            # only modules whose name contains "workspaces" (one shard per module set)
#   IWF_E2E_SCRIPTS="end2end/dock_smoke.cjs end2end/tab_state_smoke.cjs" end2end/go/run_go.sh
#                                              # standalone smoke scripts, one after another (always one server)
#   IWF_E2E_UNIT=1 end2end/go/run_go.sh        # also run the Node unit steps first (no server needed)
#   end2end/go/run_go.sh usage_limits          # usage bar e2e: fake Claude OAuth usage API + fake Codex rollout;
#                                              # screenshots land in the run directory (SMOKE_SCREENSHOT_DIR)
#
# The standalone scripts load end2end/go/lang_shim.cjs, which sets the language cookie they do not set.
# Every run keeps its server log, mock logs and runner output under RUN_DIR (printed at the end).
# Requires go, node, python3 and a Playwright install:
#   PLAYWRIGHT_MODULE=/path/to/node_modules/playwright   (defaults to the local cache)
#   PLAYWRIGHT_BROWSERS_PATH=/path/to/browsers           (defaults to ~/.cache/ms-playwright)
#   SMOKE_CHROMIUM_PATH=/path/to/chrome                  (optional)
#   IWF_E2E_RUN_DIR=/path/to/run-dir                     (optional; default /tmp/iwf-e2e-go-runs/<stamp>-<pid>)
#   IWF_E2E_SHARDS=<n>                                   (optional; shards in parallel, default 3)
#   IWF_E2E_PI_BIN=/path/to/agent                        (optional; the pi binary the server runs; default
#                                                        end2end/go/fake_pi.py, which runs tests/fixtures/smoke_pi.sh
#                                                        and answers the btw fork. scripts/docs/record_gifs.sh sets it
#                                                        to the demo agent, scripts/docs/demo_agent.sh)
#   IWF_E2E_GENTLE_SHELL_BIN=/path/to/shell              (optional; the gentle-shell binary the server runs; default
#                                                        tests/fixtures/smoke_gentle_shell.sh; same use as above)
#   SMOKE_SCREENSHOT_DIR                                 (set by the runner to $RUN_DIR/screenshots)
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
# Shards in parallel. Set by the parent run (IWF_E2E_PREBUILT_DIR) when it starts a shard: the shard then runs one server with
# the binaries the parent built and the module list it was given (IWF_E2E_ONLY_MODULES).
# Unset or empty: the count follows the load now (3 on a quiet machine, fewer when the load is high; end2end/go/shards.cjs).
if [ -z "${IWF_E2E_SHARDS:-}" ]; then
  SHARDS="$(node "$ROOT/end2end/go/shards.cjs" default-shards)" || SHARDS=3
else
  SHARDS="$IWF_E2E_SHARDS"
fi
if ! [[ "$SHARDS" =~ ^[1-9][0-9]*$ ]]; then
  echo "IWF_E2E_SHARDS must be a positive integer, not '$SHARDS'" >&2
  exit 2
fi
RUN_DIR="${IWF_E2E_RUN_DIR:-/tmp/iwf-e2e-go-runs/$(date +%Y%m%d-%H%M%S)-$$}"
mkdir -p "$RUN_DIR"

# Stops the servers, keeps the logs of this run in RUN_DIR, then removes the scratch dir. Logs are
# copied before the removal so a failing run still leaves its evidence behind.
finish() {
  local status=$?
  kill "${SERVER_PID:-}" "${MOCK_PID:-}" "${GITLAB_PID:-}" "${USAGE_PID:-}" "${MODEL_PID:-}" "${MCP_PID:-}" 2>/dev/null || true
  wait "${SERVER_PID:-}" "${MOCK_PID:-}" "${GITLAB_PID:-}" "${USAGE_PID:-}" "${MODEL_PID:-}" "${MCP_PID:-}" 2>/dev/null || true
  mkdir -p "$RUN_DIR"
  cp "$WORK"/*.log "$RUN_DIR"/ 2>/dev/null || true
  rm -rf "$WORK"
  echo "▶ run logs kept in: $RUN_DIR" >&2
  exit "$status"
}

# The browsers live in the real home; the test processes run with the isolated HOME (see below).
export PLAYWRIGHT_BROWSERS_PATH="${PLAYWRIGHT_BROWSERS_PATH:-$HOME/.cache/ms-playwright}"
export PLAYWRIGHT_MODULE="${PLAYWRIGHT_MODULE:-$HOME/.cache/playwright-shared/node_modules/playwright}"

free_port() { python3 -I -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }

make_repo() {
  mkdir -p "$1"
  git -C "$1" init -q -b main
  echo hola > "$1/README.md"
  git -C "$1" add .
  git -C "$1" -c user.name=smoke -c user.email=smoke@localhost commit -qm init
}

cd "$ROOT"

# web/static/app.css is a build artifact (git-ignored). Without it no Tailwind class applies: hidden panels
# stay visible and the browser tests fail in ways that look like app bugs. A stale one fails the same way (a class added
# to a scanned file is missing), so it is rebuilt when it is missing or older than any file Tailwind scans.
# css_stale OUT INPUT: true when OUT is missing, INPUT is newer, or a file matched by one of the @source globs of INPUT is
# newer. A glob is resolved from the directory of INPUT: its literal prefix is the directory searched, its last segment the
# file name pattern ("../internal/**/*.templ" searches internal/ for *.templ).
css_stale() {
  local out="$1" input="$2" src base name dir
  [ -f "$out" ] || return 0
  [ "$input" -nt "$out" ] && return 0
  dir="$(dirname "$input")"
  while IFS= read -r src; do
    base="${src%%\**}"
    base="${base%/}"
    name="${src##*/}"
    [ -d "$dir/$base" ] || continue
    [ -n "$(find "$dir/$base" -type f -name "$name" -newer "$out" -print -quit)" ] && return 0
  done < <(sed -n 's/^@source "\(.*\)";$/\1/p' "$input")
  return 1
}

build_css() {
  if css_stale "$ROOT/web/static/app.css" "$ROOT/web/tailwind.css"; then
    command -v tailwindcss >/dev/null 2>&1 || { echo "web/static/app.css is missing or stale and tailwindcss is not installed: run 'make tools css'" >&2; exit 1; }
    echo "▶ build: web/static/app.css (missing or older than its sources in web/tailwind.css)"
    tailwindcss -i "$ROOT/web/tailwind.css" -o "$ROOT/web/static/app.css" --minify
  fi
}

# The sherpa tag enables the cgo speech recognizer used by the transcription e2e. The irelay node binary: the relay nodes suite
# starts real node processes with it (relay_nodes.e2e.cjs).
build_binaries() {
  go build -p 2 -tags sherpa -o "$1/iworkflow" ./cmd/iworkflow
  go build -p 2 -o "$1/irelay" ./cmd/irelay
}

# Optional unit step. It needs no server, so it runs first and stops the script on failure.
# web/static/js holds the browser helpers of the Go module, including follow_bottom_test.mjs.
if [ "${IWF_E2E_UNIT:-0}" = "1" ]; then
  echo "▶ unit: web/static/js (browser helpers under plain Node)"
  node --test web/static/js/
fi

# Parallel run: this script builds once, plans the shards and starts one child run of itself per shard, each in its own
# process group (so Ctrl-C can stop the whole group), then merges their results. The children are not parallel runs.
run_parallel() {
  local plan index modules dir status merge_status i
  local -a pids=() indexes=()
  # Whether a shard's subshell still runs: a zombie (ended, not reaped) or a gone process does not.
  shard_running() {
    local st
    st="$(ps -o stat= -p "$1" 2>/dev/null | tr -d ' ')" || true
    [ -n "$st" ] && [ "${st#Z}" = "$st" ]
  }

  # Stops the shards: TERM to each group, a KILL after 30 s for one that does not end. The children clean up their servers.
  # With no shard started (an interrupt during the build) there is nothing to stop and nothing to wait for: returning here
  # matters, because a bare `wait` would block on the watchdog for its whole 30 s.
  stop_shards() {
    [ "${#pids[@]}" -gt 0 ] || return 0
    for i in "${!pids[@]}"; do kill -TERM -- "-${pids[$i]}" 2>/dev/null || true; done
    # The watchdog stops its own sleep when it is killed, so no orphan sleep keeps the caller's output open.
    ( sleep 30 & sleeper=$!; trap 'kill "$sleeper" 2>/dev/null; exit 0' TERM; wait "$sleeper"; for i in "${!pids[@]}"; do kill -KILL -- "-${pids[$i]}" 2>/dev/null || true; done ) &
    watchdog=$!
    wait "${pids[@]}" 2>/dev/null || true
    kill "$watchdog" 2>/dev/null || true
  }
  # One handler per signal, each with its exit status (130 INT, 143 TERM, 129 HUP), like the single-server run.
  on_signal() {
    trap - INT TERM HUP
    echo "▶ interrupted: stopping the shards" >&2
    stop_shards
    exit "$1"
  }
  # The plan comes first: a filter that matches no module stops the run before anything is built (shards.cjs says why).
  plan="$(node "$ROOT/end2end/go/shards.cjs" plan "$SHARDS" "$@")" || exit 1
  # The binaries of the run: built here, removed when the parent exits (the shards run them while they live).
  PARALLEL_BUILD_DIR="$(mktemp -d)"
  trap 'rm -rf "$PARALLEL_BUILD_DIR"' EXIT
  trap 'on_signal 130' INT
  trap 'on_signal 143' TERM
  trap 'on_signal 129' HUP

  build_css
  build_binaries "$PARALLEL_BUILD_DIR"

  # A reused run directory keeps the shard directories of an earlier run: clear them before this run's shards start, so the merge
  # reads only this run's results (and a shard that does not start shows no old result).
  find "$RUN_DIR" -mindepth 1 -maxdepth 1 -type d -name 'shard-*' -exec rm -rf -- {} +
  # Each shard is a child run of this script in its own process group (set -m gives every background job its own group).
  set -m
  while IFS=$'\t' read -r index modules; do
    dir="$RUN_DIR/shard-$index"
    mkdir -p "$dir"
    echo "▶ shard $index: ${modules// /, } → $dir"
    # The subshell writes the exit status of its own shard into its own directory (exit), so each status belongs to its shard.
    # Its TERM trap does nothing: a stop waits for the shard's own cleanup (the run ends its server) before the subshell ends.
    (
      trap ':' TERM
      status=0
      env IWF_E2E_PREBUILT_DIR="$PARALLEL_BUILD_DIR" IWF_E2E_ONLY_MODULES="$modules" IWF_E2E_UNIT=0 \
        IWF_E2E_RUN_DIR="$dir" IWF_E2E_RESULTS_OUT="$dir/results.json" \
        "$ROOT/end2end/go/run_go.sh" || status=$?
      echo "$status" > "$dir/exit.tmp" && mv -f "$dir/exit.tmp" "$dir/exit"
    ) > "$dir/stdout.log" 2>&1 &
    pids+=("$!")
    indexes+=("$index")
  done <<< "$plan"
  set +m

  # Each shard is reported as soon as it ends, in the order they end (not the index order). A shard has ended when its exit file
  # exists (its own subshell wrote it, so its status is its own); a shard with no file whose process is gone was killed, and its
  # wait status is its status. Polling with a short sleep keeps this bash 3.2 compatible (no wait -n).
  local left=${#pids[@]} reported=() i exit_file wst
  while [ "$left" -gt 0 ]; do
    for i in "${!pids[@]}"; do
      [ -z "${reported[$i]:-}" ] || continue
      exit_file="$RUN_DIR/shard-${indexes[$i]}/exit"
      if [ ! -f "$exit_file" ] && shard_running "${pids[$i]}"; then continue; fi
      wst=0
      wait "${pids[$i]}" 2>/dev/null || wst=$?
      if [ -f "$exit_file" ]; then
        status="$(cat "$exit_file")"
      else
        status=$wst
        echo "$status" > "$exit_file"
      fi
      reported[$i]=1
      left=$((left - 1))
      echo "▶ shard ${indexes[$i]} finished with exit $status"
    done
    [ "$left" -eq 0 ] || sleep 0.5
  done
  trap - INT TERM HUP
  merge_status=0
  node "$ROOT/end2end/go/shards.cjs" merge "$RUN_DIR" || merge_status=$?
  echo "▶ run logs kept in: $RUN_DIR (one directory per shard)"
  exit "$merge_status"
}

if [ -z "${IWF_E2E_PREBUILT_DIR:-}" ] && [ "$SHARDS" -gt 1 ]; then
  if [ -n "${IWF_E2E_SCRIPTS:-}" ]; then
    echo "▶ IWF_E2E_SCRIPTS runs in one server: SHARDS=$SHARDS is not used for the standalone scripts" >&2
  else
    run_parallel "$@"
  fi
fi

# One server: the whole suite (IWF_E2E_SHARDS=1), one shard of the parallel run (IWF_E2E_PREBUILT_DIR set), or the scripts.
WORK="$(mktemp -d)"
IWF_HOME_DIR="$WORK/iwf"
WORKTREES_DIR="$IWF_HOME_DIR/worktrees"
trap finish EXIT
# A stopped shard (TERM from the parent) or an interrupt ends the run through finish, so no server is left behind.
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

if [ -n "${IWF_E2E_PREBUILT_DIR:-}" ]; then
  BIN_DIR="$IWF_E2E_PREBUILT_DIR"
else
  build_css
  BIN_DIR="$WORK"
  build_binaries "$BIN_DIR"
fi

# The Qwen3-ASR model lives in the real home (`make model`); the server runs with an isolated HOME, so it is passed by path.
ASR_MODEL_DIR="${IWF_ASR_MODEL_DIR:-${IWF_HOME:-$HOME/.iworkflow}/models/sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25}"
[ -f "$ASR_MODEL_DIR/decoder.int8.onnx" ] || ASR_MODEL_DIR=""
# The server finds the model under IWF_HOME/models; link the real one there.
mkdir -p "$IWF_HOME_DIR/models"
[ -z "$ASR_MODEL_DIR" ] || ln -s "$ASR_MODEL_DIR" "$IWF_HOME_DIR/models/sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25"

# Isolated home: gentle-pi config, pi agents and the database live under $WORK.
mkdir -p "$WORK/home/.config/gentle-pi" "$WORK/tmp"
# The bot providers of the claude kind look `claude` up on the PATH (docs/bots.md). The server gets a stand-in in front of it, so
# no sign-in reaches the real CLI: the stand-in is signed in by default (no session file under $HOME/.fake-claude) and the login
# suite signs it out and back in itself. tests/fixtures/fake_claude_login.sh explains its states.
mkdir -p "$WORK/cli-bin"
ln -sf "$ROOT/tests/fixtures/fake_claude_login.sh" "$WORK/cli-bin/claude"
# The codex kind looks `codex` up the same way; tests/fixtures/fake_codex.sh stands in for the login and the exec of the CLI.
ln -sf "$ROOT/tests/fixtures/fake_codex.sh" "$WORK/cli-bin/codex"
# Fake subscription logins for the usage bar: a Claude OAuth credentials file (read by the usage mock, which accepts
# any token) and one Codex rollout whose rate_limits give the bar its warn (75 %) and critical (95 %) levels.
python3 -I - "$WORK/home" <<'PY'
import datetime
import json
import os
import pathlib
import sys

home = pathlib.Path(sys.argv[1])
creds_dir = home / ".claude"
creds_dir.mkdir(parents=True, exist_ok=True)
creds = creds_dir / ".credentials.json"
creds.write_text(json.dumps({"claudeAiOauth": {"accessToken": "e2e-fake-token"}}), encoding="utf-8")
os.chmod(creds, 0o600)

sessions = home / ".codex" / "sessions" / "2026" / "11" / "15"
sessions.mkdir(parents=True, exist_ok=True)
now = datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z")
event = {
    "timestamp": now,
    "type": "event_msg",
    "payload": {
        "type": "token_count",
        "info": None,
        # Usage is judged against the pace of its window: 75 % with 30 minutes left of 5 hours is not ahead of pace and
        # would show as normal, so the windows are almost full (5 h and 7 days left) for warn and critical to show.
        "rate_limits": {
            "primary": {"used_percent": 75.0, "window_minutes": 300, "resets_in_seconds": 18000},
            "secondary": {"used_percent": 95.0, "window_minutes": 10080, "resets_in_seconds": 604800},
        },
    },
}
# Compact separators: the Codex facade looks for the literal '"rate_limits":{', as Codex writes it.
(sessions / "rollout-e2e.jsonl").write_text(json.dumps(event, separators=(",", ":")) + "\n", encoding="utf-8")
PY
# Seed one active profile and the global routing from the fixture, so the profile screens have data.
python3 -I - "$ROOT/tests/fixtures/gentle_pi_profile.export.json" "$WORK/home/.config/gentle-pi" <<'PY'
import json
import pathlib
import sys

fixture = json.load(open(sys.argv[1], encoding="utf-8"))
out = pathlib.Path(sys.argv[2])
config = fixture["config"]
store = {"kind": "gentle-pi.agent_model_profiles", "active": "Claude", "profiles": {"Claude": config}}
(out / "profiles.json").write_text(json.dumps(store, indent=2), encoding="utf-8")
(out / "models.json").write_text(json.dumps(config, indent=2), encoding="utf-8")
PY

REPO="$WORK/repo"
make_repo "$REPO"
REPO_GIT_CHANGES="$WORK/git-changes/project";   make_repo "$REPO_GIT_CHANGES"
REPO_TAB_STATE="$WORK/tab-state/project";       make_repo "$REPO_TAB_STATE"
REPO_DIFF_TAB_STATE="$WORK/diff-tab-state/project"; make_repo "$REPO_DIFF_TAB_STATE"
REPO_TASK_TABS="$WORK/task-tabs/project"; make_repo "$REPO_TASK_TABS"
REPO_BG_JOBS="$WORK/bg-jobs/project";           make_repo "$REPO_BG_JOBS"
REPO_TERMINAL="$WORK/terminal/project";         make_repo "$REPO_TERMINAL"
# One repo per standalone smoke that registers a workspace: the server refuses a second workspace on the same root.
REPO_UI="$WORK/ui/project";                     make_repo "$REPO_UI"
REPO_STALE_DIALOG="$WORK/stale-dialog/project"; make_repo "$REPO_STALE_DIALOG"
REPO_TERMINAL_KEYS="$WORK/terminal-keys/project"; make_repo "$REPO_TERMINAL_KEYS"
REPO_TERMINAL_RECONNECT="$WORK/terminal-reconnect/project"; make_repo "$REPO_TERMINAL_RECONNECT"
REPO_WORKSPACE_COLORS="$WORK/workspace-colors/project"; make_repo "$REPO_WORKSPACE_COLORS"
# The task file search suite: its running task's project and one related project (the server refuses one root twice).
REPO_TASK_FILE_SEARCH="$WORK/task-file-search/project"; make_repo "$REPO_TASK_FILE_SEARCH"
REPO_TASK_FILE_SEARCH_RELATED="$WORK/task-file-search/related"; make_repo "$REPO_TASK_FILE_SEARCH_RELATED"

# The login shell the agent probes run through (the server gets it as SHELL). While the flag exists, every probe waits
# 4 s first, so a test can see a form before its agents are known (workspace_register_load.e2e.cjs creates and removes the
# flag). Without the flag it runs /bin/sh, the same shell an unset SHELL falls back to. The flag lives in the scratch dir.
SLOW_PROBE_FLAG="$WORK/slow-probes.flag"
SLOW_SHELL="$WORK/slow-login-shell"
printf '#!/bin/sh\n[ -f "%s" ] && sleep 4\nexec /bin/sh "$@"\n' "$SLOW_PROBE_FLAG" > "$SLOW_SHELL"
chmod +x "$SLOW_SHELL"

PORT="$(free_port)"
# Secret of the fake Engram daemon's /_stop, so no other local process can stop it.
FAKE_ENGRAM_TOKEN="$(head -c 16 /dev/urandom | od -An -tx1 | tr -d ' \n')"
export IWF_E2E_FAKE_ENGRAM_TOKEN="$FAKE_ENGRAM_TOKEN"
JIRA_MOCK_PORT="$(free_port)"
GITLAB_MOCK_PORT="$(free_port)"
# Fake Engram API: the server reads it through IWF_ENGRAM_URL (env -i drops every other variable). The engram
# suite starts the fake on this port; the other suites see it as unavailable, as they would see the default.
ENGRAM_PORT="$(free_port)"
# Fake Claude usage API (usage_mock.cjs) for the usage bar; the server reads it through IWF_CLAUDE_USAGE_URL.
USAGE_MOCK_PORT="$(free_port)"
# Fake OpenAI-compatible chat model (fake_model.cjs) for the bots chat suite: the bots answer from it, never from a real provider.
FAKE_MODEL_PORT="$(free_port)"
# Fake remote MCP server (fake_mcp.cjs) for the bots MCP suites: the servers tab and the chat reach it over HTTP. A local one
# is the same script run with --stdio, so it needs no port.
FAKE_MCP_PORT="$(free_port)"

# IWF_SEARXNG=off: no test downloads, installs or starts the managed SearXNG (the bots' local web search).
# Server: started from the scratch dir, since the fake agents write to their cwd. exec makes the
# server the background process itself, so the trap stops it. stdout and stderr both go to server.log.
(
  cd "$WORK"
  exec env -i PATH="$WORK/cli-bin:$ROOT/end2end/go/fake_engram:$PATH" IWF_E2E_FAKE_ENGRAM_LOG="$WORK/fake-engram-launches.log" IWF_E2E_FAKE_ENGRAM_TOKEN="$FAKE_ENGRAM_TOKEN" HOME="$WORK/home" TMPDIR="$WORK/tmp" \
    GIT_AUTHOR_NAME=smoke GIT_AUTHOR_EMAIL=smoke@localhost \
    GIT_COMMITTER_NAME=smoke GIT_COMMITTER_EMAIL=smoke@localhost \
    IWF_HOME="$IWF_HOME_DIR" \
    IWF_TLS=off \
    SHELL="$SLOW_SHELL" \
    IWF_SEARXNG=off \
    IWF_ENGRAM_URL="http://127.0.0.1:$ENGRAM_PORT" \
    IWF_CLAUDE_CREDENTIALS="$WORK/home/.claude/.credentials.json" \
    IWF_CLAUDE_USAGE_URL="http://127.0.0.1:$USAGE_MOCK_PORT/api/oauth/usage" \
    IWF_CODEX_SESSIONS_DIR="$WORK/home/.codex/sessions" \
    IWF_GENTLE_PI_CONFIG_HOME="$WORK/home/.config/gentle-pi" \
    IWF_GENTLE_SHELL_BIN="${IWF_E2E_GENTLE_SHELL_BIN:-$ROOT/tests/fixtures/smoke_gentle_shell.sh}" \
    IWF_LOG_LEVEL=debug \
    IWF_PI_BIN="${IWF_E2E_PI_BIN:-$ROOT/end2end/go/fake_pi.py}" \
    IWF_CURSOR_BIN="$ROOT/tests/fixtures/smoke_cursor.sh" \
    IWF_CLAUDE_BIN="$ROOT/tests/fixtures/smoke_claude.sh" \
    IWF_CODEX_BIN="$ROOT/tests/fixtures/fake_codex.sh" \
    "$BIN_DIR/iworkflow" --addr "127.0.0.1:$PORT" --site-root "$ROOT/web/static" > "$WORK/server.log" 2>&1
) &
SERVER_PID=$!

for _ in $(seq 1 50); do
  curl -fs "http://127.0.0.1:$PORT/healthz" > /dev/null && break
  sleep 0.2
done

# The first-run agent prompt is asked while SQLite holds no agent, and the agent mode prompt waits for it. Store
# gentle-shell (the agent the suites launched with before there was no default) and Chat once, so the suites never see
# either dialog. agent_prompt.e2e.cjs and agent_mode_prompt.e2e.cjs clear the rows to test the first run and put them back.
curl -fsS -X POST -d 'runtime=gentle-shell' "http://127.0.0.1:$PORT/agent-settings/prompt" > /dev/null
# The prompt answers 200 even when it refuses the choice (it shows the reason in the dialog): check the store, not the status.
curl -fsS "http://127.0.0.1:$PORT/api/agent-settings" | grep -q '"runtime":"gentle-shell"' || { echo "the agent was not stored: see $WORK/server.log" >&2; exit 1; }
curl -fsS -X POST -d 'mode=chat' "http://127.0.0.1:$PORT/preferences/agent-mode/prompt" > /dev/null

# Mocks for the jira and code_hosting (GitLab) modules.
JIRA_MOCK_PORT="$JIRA_MOCK_PORT" node end2end/jira_mock.cjs > "$WORK/jira_mock.log" 2>&1 &
MOCK_PID=$!
GITLAB_MOCK_PORT="$GITLAB_MOCK_PORT" node end2end/gitlab_mock.cjs > "$WORK/gitlab_mock.log" 2>&1 &
GITLAB_PID=$!
USAGE_MOCK_PORT="$USAGE_MOCK_PORT" node end2end/usage_mock.cjs > "$WORK/usage_mock.log" 2>&1 &
USAGE_PID=$!
FAKE_MODEL_PORT="$FAKE_MODEL_PORT" node end2end/fake_model.cjs > "$WORK/fake_model.log" 2>&1 &
MODEL_PID=$!
FAKE_MCP_PORT="$FAKE_MCP_PORT" node end2end/fake_mcp.cjs > "$WORK/fake_mcp.log" 2>&1 &
MCP_PID=$!
for _ in $(seq 1 25); do
  curl -fs "http://127.0.0.1:$JIRA_MOCK_PORT/_health" > /dev/null && \
    curl -fs "http://127.0.0.1:$GITLAB_MOCK_PORT/_health" > /dev/null && \
    curl -fs "http://127.0.0.1:$USAGE_MOCK_PORT/_health" > /dev/null && \
    curl -fs "http://127.0.0.1:$FAKE_MODEL_PORT/_health" > /dev/null && curl -fs "http://127.0.0.1:$FAKE_MCP_PORT/_health" > /dev/null && break
  sleep 0.1
done

export SMOKE_BASE_URL="http://127.0.0.1:$PORT"
export WORK_TMP_DIR="$WORK/tmp" SMOKE_TMP_DIR="$WORK/tmp" PROOF_REPO="$REPO"
# Same directory the server writes task worktrees to (IWF_HOME/worktrees).
export SMOKE_WORKTREES="$WORKTREES_DIR"
export JIRA_MOCK_URL="http://127.0.0.1:$JIRA_MOCK_PORT" JIRA_MOCK_PORT
export GITLAB_MOCK_URL="http://127.0.0.1:$GITLAB_MOCK_PORT" GITLAB_MOCK_PORT
export REPO_GIT_CHANGES REPO_TASK_TABS REPO_TAB_STATE REPO_DIFF_TAB_STATE REPO_BG_JOBS REPO_TERMINAL REPO_UI REPO_STALE_DIALOG REPO_TERMINAL_KEYS REPO_TERMINAL_RECONNECT REPO_WORKSPACE_COLORS REPO_TASK_FILE_SEARCH REPO_TASK_FILE_SEARCH_RELATED
export IWF_E2E_TARGET=go IWF_ASR_MODEL_DIR="$ASR_MODEL_DIR"
# The SQLite file of the server (IWF_HOME/workspaces.db): suites that reset a stored preference read it from here.
export IWF_E2E_DB_PATH="$IWF_HOME_DIR/workspaces.db"
# The relay suite reads the master certificate of the server from IWF_HOME/relay and starts the irelay binary.
export IWF_E2E_IWF_HOME="$IWF_HOME_DIR"
export IWF_E2E_IRELAY_BIN="$BIN_DIR/irelay"
# The codex TUI of the terminal tests (agent_codex_terminal.e2e.cjs) records its arguments in the CODEX_HOME of the server.
export IWF_E2E_CODEX_STATE="$WORK/home/.codex"
# The chat of codex (agent_codex_chat.e2e.cjs) reads the requests the fake app-server received from this log.
export IWF_E2E_CODEX_APP_SERVER_LOG="$WORK/home/.codex/app-server-requests.log"
# Screenshots of the suites that take them (usage_limits): kept with the run logs.
export SMOKE_SCREENSHOT_DIR="$RUN_DIR/screenshots"
mkdir -p "$SMOKE_SCREENSHOT_DIR"
export IWF_E2E_ENGRAM_URL="http://127.0.0.1:$ENGRAM_PORT"
# The fake chat model the bots suite points its providers at (the server reaches it on the loopback address).
export IWF_E2E_MODEL_URL="http://127.0.0.1:$FAKE_MODEL_PORT/v1" IWF_E2E_MODEL_CONTROL_URL="http://127.0.0.1:$FAKE_MODEL_PORT"
# The fake MCP server: its remote address and its control address (the count of tool calls it served).
export IWF_E2E_MCP_URL="http://127.0.0.1:$FAKE_MCP_PORT/mcp" IWF_E2E_MCP_CONTROL_URL="http://127.0.0.1:$FAKE_MCP_PORT"
# Launches of the fake `engram run -d` (end2end/go/fake_engram), one line each: the Engram settings suite reads it.
export IWF_E2E_ENGRAM_LAUNCH_LOG="$WORK/fake-engram-launches.log"
# The flag that makes the agent probes slow (see SLOW_SHELL above): the register form suite creates it while it checks the delayed selector.
export IWF_E2E_SLOW_PROBE_FLAG="$SLOW_PROBE_FLAG"

# The test processes see the isolated HOME: workspaces.e2e.cjs browses under the process HOME, which
# must be the server's home_dir.
run_node() { env HOME="$WORK/home" node "$@"; }

# The repo each standalone smoke registers as its workspace (SMOKE_REPO).
repo_for_script() {
  case "$1" in
    *git_changes*)     echo "$REPO_GIT_CHANGES" ;;
    *diff_tab_state*)  echo "$REPO_DIFF_TAB_STATE" ;;
    *tab_state*)       echo "$REPO_TAB_STATE" ;;
    *background_jobs*) echo "$REPO_BG_JOBS" ;;
    *ui_smoke*)        echo "$REPO_UI" ;;
    *stale_dialog*)    echo "$REPO_STALE_DIALOG" ;;
    *terminal_keys*)   echo "$REPO_TERMINAL_KEYS" ;;
    *terminal_reconnect*) echo "$REPO_TERMINAL_RECONNECT" ;;
    *workspace_colors*) echo "$REPO_WORKSPACE_COLORS" ;;
    *)                 echo "$REPO_TERMINAL" ;;
  esac
}

# Runs the suite (or the standalone scripts) and returns the first failing status.
run_tests() {
  echo "▶ Go e2e suite base=$SMOKE_BASE_URL ${IWF_E2E_SCRIPTS:+scripts=$IWF_E2E_SCRIPTS} ${1:+filter=$1}${IWF_E2E_ONLY_MODULES:+shard=$IWF_E2E_ONLY_MODULES}"
  if [ -n "${IWF_E2E_SCRIPTS:-}" ]; then
    local status=0 script
    for script in $IWF_E2E_SCRIPTS; do
      echo "── $script"
      SMOKE_REPO="$(repo_for_script "$script")" run_node -r "$ROOT/end2end/go/lang_shim.cjs" "$script" || status=1
    done
    return "$status"
  fi
  run_node end2end/run.e2e.cjs "$@"
}

set +e
run_tests "$@" 2>&1 | tee "$RUN_DIR/runner.log"
STATUS=${PIPESTATUS[0]}
set -e
exit "$STATUS"
