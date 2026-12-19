#!/bin/sh
# Answer of the fake agents to `<agent> --list-models`. smoke_gentle_shell.sh and smoke_pi.sh run this file for that
# one argument; every other invocation of those wrappers is unchanged. The e2e flips the answer while the server runs by
# writing files under $HOME/fake-models (the server's HOME: the login shell keeps it):
#   mode    ok (default): prints the table; fail: exits 3 with an error on stderr; slow: sleeps, then prints the table
#   models  one "provider model" row per line (default: two anthropic models)
#   delay   seconds slept in slow mode (default 4; the server gives a listing 10 s)
# The table starts with the header the server's parser skips: provider model context max-out thinking images.
dir="${HOME:-/tmp}/fake-models"
mode=ok
if [ -f "$dir/mode" ]; then mode=$(cat "$dir/mode"); fi
case "$mode" in
  fail)
    printf 'fallo simulado al listar modelos' >&2
    exit 3
    ;;
  slow)
    delay=4
    if [ -f "$dir/delay" ]; then delay=$(cat "$dir/delay"); fi
    sleep "$delay"
    ;;
esac
echo "provider model context max-out thinking images"
if [ -f "$dir/models" ]; then
  cat "$dir/models"
else
  printf 'anthropic fake-alpha\nanthropic fake-beta\n'
fi
