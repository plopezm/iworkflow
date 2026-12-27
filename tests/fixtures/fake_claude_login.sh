#!/bin/sh
# Stand-in for the claude CLI in the sign-in tests (Go tests and the e2e suite). It never runs the real CLI or touches its login.
# `auth status` prints the JSON of the login state; `auth login --claudeai` prints the link, asks for a code and reads it from
# stdin, as the real one does. The state is the file $HOME/.fake-claude/session: the word "out" means signed out, and no
# file means signed in, so a fresh HOME starts signed in. The code "fake-code" signs in; any other code fails.
state="${HOME:-/tmp}/.fake-claude"
mkdir -p "$state"
case "$1 $2" in
  "auth status")
    if [ -f "$state/session" ] && grep -qx out "$state/session"; then
      printf '{"loggedIn": false, "authMethod": "none", "apiProvider": "firstParty"}\n'
      exit 1
    fi
    printf '{"loggedIn": true, "authMethod": "claude.ai", "subscriptionType": "pro", "email": "fake-user@example.test"}\n'
    exit 0 ;;
  "auth login")
    printf 'Opening browser to sign in...\nIf the browser didn'"'"'t open, visit:\nhttps://claude.ai/oauth/authorize?state=fake\n'
    printf 'Paste code here if prompted > '
    IFS= read -r code || exit 1
    if [ "$code" = "fake-code" ]; then
      printf in > "$state/session"
      printf 'Login successful.\n'
      exit 0
    fi
    printf 'Invalid code.\n' >&2
    exit 1 ;;
esac
printf 'unknown command\n' >&2
exit 2
