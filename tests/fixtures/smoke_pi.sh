#!/bin/sh
# Sustituto de `pi` para pruebas: igual que smoke_gentle_shell.sh pero deja una marca
# distinta, para comprobar qué binario lanzó el runtime elegido en la UI.
# `--list-models` answers the model table of fake_models.sh (the e2e controls it); every other call runs as before.
if [ "${1-}" = "--list-models" ]; then exec sh "$(dirname "$0")/fake_models.sh"; fi
echo "cambio del agente pi" > CAMBIO.md
# Without `--mode rpc` the server launches the terminal UI: fake_agent.py prints its banner and waits for stdin.
rpc=0
previous=""
for arg in "$@"; do
  if [ "$previous" = "--mode" ] && [ "$arg" = "rpc" ]; then rpc=1; fi
  previous="$arg"
done
if [ "$rpc" = 0 ]; then FAKE_AGENT_TUI=1; export FAKE_AGENT_TUI; fi
exec python3 -u "$(dirname "$0")/fake_agent.py" "$@"
