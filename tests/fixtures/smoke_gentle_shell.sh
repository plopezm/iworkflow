#!/bin/sh
# Sustituto de gentle-shell para pruebas: escribe un cambio en el worktree (cwd)
# y habla el protocolo RPC mediante fake_agent.py.
# `--list-models` answers the model table of fake_models.sh (the e2e controls it); every other call runs as before.
if [ "${1-}" = "--list-models" ]; then exec sh "$(dirname "$0")/fake_models.sh"; fi
echo "cambio del agente" > CAMBIO.md
# Without `--mode rpc` the server launches the terminal UI: fake_agent.py prints its banner and waits for stdin.
rpc=0
previous=""
for arg in "$@"; do
  if [ "$previous" = "--mode" ] && [ "$arg" = "rpc" ]; then rpc=1; fi
  previous="$arg"
done
if [ "$rpc" = 0 ]; then FAKE_AGENT_TUI=1; export FAKE_AGENT_TUI; fi
exec python3 -u "$(dirname "$0")/fake_agent.py" "$@"
