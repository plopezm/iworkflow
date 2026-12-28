#!/bin/sh
# Stand-in for the codex CLI in the tests (Go tests and the e2e suite). It never runs the real CLI or touches its login.
# The state is the folder $CODEX_HOME (or $HOME/.codex). The file session there means signed in; no file means signed out.
#   login status  answers on STDERR, as the real CLI does (stdout stays empty). A session file holding "apikey" is an API key
#                 login: "API key configured - ..." (status 0). Any other session is a ChatGPT login: "Logged in using ChatGPT"
#                 (status 0; the line order follows the CLI's strings, the ChatGPT form is not observed). No file: "Not logged
#                 in" (status 1).
#   login         prints the link the real CLI prints and waits up to 30 s for the file approve, which signs in.
#   debug models  prints the catalog fixture (tests/fixtures/codex_debug_models.json) as JSON.
#   TUI           with no subcommand (or resume) it is the terminal UI: it records its arguments in last-tui.txt, prints a
#                 line and stays on the terminal, echoing the input. Its status hooks: as an approved codex, it runs the hook
#                 commands of the iworkflow block in config.toml, with the environment of the launch: UserPromptSubmit when
#                 a first prompt (after --) is given, and Stop a second later. Nothing runs outside an iworkflow launch
#                 (no IWF_SIDE_CHANNEL). The fake does not model the trust review: the real codex runs a hook only once the
#                 user approves it.
#   app-server    the chat: JSON-RPC over stdio, served by fake_codex_app_server.py (the protocol of codex-cli 0.180.0). Its
#                 state is $state/app-server and every request it receives is logged in $state/app-server-requests.log.
#   exec          reads the prompt from stdin and writes the answer to the --output-last-message file. A prompt with HANG
#                 never answers, a prompt with SLEEP answers after one second. It records its arguments, its folder and its
#                 environment in last-exec.txt, and its prompt in last-prompt.txt, so a test can check the call.
#                 Failures (exit 1, an error line on stderr that repeats the prompt, as a real failed call may): FAILRATE (rate
#                 limit), FAILQUOTA (quota), FAILMODEL (unknown model), FAILFLAG (a rejected flag).
#                 Emulated tool calls (the answer is the tool-call object): EMIT-TOOL-CALLS one call, EMIT-EIGHT eight calls,
#                 EMIT-TOO-MANY nine calls. A prompt carrying a tool_result answers with text.
state="${CODEX_HOME:-${HOME:-/tmp}/.codex}"
mkdir -p "$state"
# tool_calls prints the tool-call object of an emulated reply with $1 calls, each one a call to the lookup tool.
one='{"name":"lookup","arguments":{"q":"x"}}'
tool_calls() {
  list=""; n=0
  while [ "$n" -lt "$1" ]; do list="${list:+$list,}$one"; n=$((n + 1)); done
  printf '{"tool_calls":[%s]}' "$list"
}
# codex_hook runs the hook command of one event from the iworkflow block of config.toml, as an approved codex would.
codex_hook() {
  [ -n "${IWF_SIDE_CHANNEL:-}" ] || return 0
  command=$(sed -n "s/^command = \"\(.*side-channel codex --event $1\)\"\$/\1/p" "$state/config.toml" 2>/dev/null | head -1)
  [ -n "$command" ] || return 0
  sh -c "$command" </dev/null >/dev/null 2>&1
}
# The model catalog of `codex debug models` (codex-cli 0.180.0, trimmed) sits next to this script in the repository.
fixtures="$(dirname "$(readlink -f "$0")")"
case "$1" in
  debug)
    # debug models renders the catalog as JSON; no other debug command is stood in.
    if [ "$2" = models ]; then cat "$fixtures/codex_debug_models.json"; exit 0; fi
    printf 'unknown debug command\n' >&2
    exit 2 ;;
  app-server)
    # The chat (terminal-free): codex app-server speaks JSON-RPC over stdio. The fake answers the protocol; it never calls a model.
    exec python3 -u "$fixtures/fake_codex_app_server.py" "--state=$state/app-server" "--log=$state/app-server-requests.log" ;;
  ""|--*|-*|resume)
    # The TUI (terminal mode): codex with no subcommand, or resume. It records its arguments in last-tui.txt, prints a line
    # and stays on its terminal until the session is closed, as the TUI does; what is typed is echoed back.
    {
      printf 'args:'
      for arg in "$@"; do printf ' [%s]' "$arg"; done
      printf '\n'
    } >> "$state/last-tui.txt"
    printf 'fake codex tui ready\n'
    for arg in "$@"; do
      if [ "$arg" = "--" ]; then
        codex_hook UserPromptSubmit
        ( sleep 1; codex_hook Stop ) &
        break
      fi
    done
    exec cat ;;
  login)
    if [ "$2" = status ]; then
      if [ -f "$state/session" ] && grep -qx apikey "$state/session"; then
        printf 'API key configured - sk-...f3a9\nAuthentication is checked when you send a request.\n' >&2
        exit 0
      fi
      if [ -f "$state/session" ]; then
        printf 'Authentication is checked when you send a request.\nLogged in using ChatGPT\n' >&2
        exit 0
      fi
      printf 'Not logged in\n' >&2
      exit 1
    fi
    printf 'Starting local login server on http://localhost:1455.\nIf your browser did not open, visit:\nhttps://auth.openai.com/oauth/authorize?state=fake\n'
    i=0
    while [ "$i" -lt 150 ]; do
      if [ -f "$state/approve" ]; then
        rm -f "$state/approve"
        printf in > "$state/session"
        printf 'Successfully logged in\n'
        exit 0
      fi
      sleep 0.2
      i=$((i + 1))
    done
    exit 1 ;;
  exec)
    out=""
    for arg in "$@"; do
      case "$arg" in
        --output-last-message=*) out="${arg#--output-last-message=}" ;;
      esac
    done
    prompt="$(cat)"
    {
      printf 'args:'
      for arg in "$@"; do printf ' [%s]' "$arg"; done
      printf '\ncwd: %s\n' "$(pwd)"
      env
    } > "$state/last-exec.txt"
    if [ ! -f "$state/session" ]; then
      printf 'Not logged in. Run `codex login` or set CODEX_API_KEY.\n' >&2
      exit 1
    fi
    printf '%s' "$prompt" > "$state/last-prompt.txt"
    case "$prompt" in
      *ECHOFAIL*)
        # The real CLI echoes the conversation on stderr: a failed call may carry the words of the sign-in message in it.
        printf 'user: %s\n' "$prompt" >&2
        exit 1 ;;
      *FAILRATE*)
        printf 'ERROR: Rate limit reached for the model. Try again later. While answering: %s\n' "$prompt" >&2
        exit 1 ;;
      *FAILQUOTA*)
        printf 'ERROR: You exceeded your current quota, check your plan and billing details. While answering: %s\n' "$prompt" >&2
        exit 1 ;;
      *FAILMODEL*)
        printf "ERROR: The model 'gpt-9' does not exist or you do not have access to it. While answering: %s\n" "$prompt" >&2
        exit 1 ;;
      *FAILFLAG*)
        printf "error: unexpected argument '--effort' found. While answering: %s\n" "$prompt" >&2
        exit 1 ;;
      *'"role":"tool_result"'*) ;;
      *EMIT-TOOL-CALLS*) tool_calls 1 > "$out"; tool_calls 1; exit 0 ;;
      *EMIT-EIGHT*) tool_calls 8 > "$out"; tool_calls 8; exit 0 ;;
      *EMIT-TOO-MANY*) tool_calls 9 > "$out"; tool_calls 9; exit 0 ;;
      *HANG*) sleep 30 ;;
      *SLEEP*) sleep 1 ;;
    esac
    printf 'fake codex reply\n' > "$out"
    printf 'fake codex reply\n'
    exit 0 ;;
esac
printf 'unknown command\n' >&2
exit 2
