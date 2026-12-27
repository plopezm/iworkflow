#!/bin/sh
# Stand-in for the codex CLI in the tests (Go tests and the e2e suite). It never runs the real CLI or touches its login.
# The state is the folder $CODEX_HOME (or $HOME/.codex). The file session there means signed in; no file means signed out.
#   login status  prints the answer of the real CLI: "Logged in using ChatGPT" (status 0) or "Not logged in" (status 1).
#   login         prints the link the real CLI prints and waits up to 30 s for the file approve, which signs in.
#   exec          reads the prompt from stdin and writes the answer to the --output-last-message file. A prompt with HANG
#                 never answers, a prompt with SLEEP answers after one second. It records its arguments, its folder and its
#                 environment in last-exec.txt, so a test can check the call.
state="${CODEX_HOME:-${HOME:-/tmp}/.codex}"
mkdir -p "$state"
case "$1" in
  login)
    if [ "$2" = status ]; then
      if [ -f "$state/session" ]; then printf 'Logged in using ChatGPT\n'; exit 0; fi
      printf 'Not logged in\n'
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
    case "$prompt" in
      *HANG*) sleep 30 ;;
      *SLEEP*) sleep 1 ;;
    esac
    printf 'fake codex reply\n' > "$out"
    printf 'fake codex reply\n'
    exit 0 ;;
esac
printf 'unknown command\n' >&2
exit 2
