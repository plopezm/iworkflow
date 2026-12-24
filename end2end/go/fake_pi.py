#!/usr/bin/env python3
"""Fake pi for the Go e2e suite: the smoke agent of the RPC mode, plus the two things btw needs from pi.

- `pi --mode rpc ...`: answers `get_state` with a session file that exists, as pi reports it at start (btw forks that
  file). Every other line goes to the smoke agent (tests/fixtures/smoke_pi.sh), so the other suites see the same agent.
- `pi --fork <file> ... --mode json -p` (a btw fork, the question on stdin): streams a fixed answer in pi's JSON records,
  slowly, with the usage of the answer, then exits.
- Any other launch (the terminal UI, `--list-models`) runs the smoke agent unchanged.

Every fork and every prompt the main agent receives is logged, one JSON line each, in $HOME/fake-pi-calls.log. The btw
suite reads that log to prove that the question reaches the fork and never the main agent.
"""
import json
import os
import pathlib
import subprocess
import sys
import threading
import time

SMOKE = pathlib.Path(__file__).resolve().parent.parent.parent / "tests" / "fixtures" / "smoke_pi.sh"
# Fixed answer, streamed in chunks so it is seen while it streams; the usage gives the footer "1,2k tokens aparte".
FORK_CHUNKS = ["Respuesta ", "btw ", "de ", "prueba ", "del ", "fork."]
FORK_INPUT_TOKENS = 900
FORK_OUTPUT_TOKENS = 300
CHUNK_SECONDS = 0.4
HOME = pathlib.Path(os.environ.get("HOME", "."))
CALLS_LOG = HOME / "fake-pi-calls.log"
# The session the fake reports for the main agent. It is written when the agent starts, so the file exists.
SESSION_FILE = HOME / ".pi" / "agent" / "sessions" / f"e2e-{os.getpid()}.jsonl"


def log_call(role, args, message):
    with open(CALLS_LOG, "a", encoding="utf-8") as calls:
        calls.write(json.dumps({"role": role, "args": args, "message": message}) + "\n")


def emit(record):
    sys.stdout.write(json.dumps(record) + "\n")
    sys.stdout.flush()


def is_rpc(args):
    return any(a == "--mode" and i + 1 < len(args) and args[i + 1] == "rpc" for i, a in enumerate(args))


def exec_smoke(args):
    os.execv("/bin/sh", ["sh", str(SMOKE), *args])


def run_fork(args):
    question = sys.stdin.read()
    log_call("fork", args, question)
    usage = {"input": FORK_INPUT_TOKENS, "output": FORK_OUTPUT_TOKENS}
    emit({"type": "session", "version": 3, "id": "fork-e2e", "cwd": os.getcwd()})
    emit({"type": "agent_start"})
    for chunk in FORK_CHUNKS:
        emit({"type": "message_update", "usage": usage,
              "assistantMessageEvent": {"type": "text_delta", "contentIndex": 0, "delta": chunk}})
        time.sleep(CHUNK_SECONDS)
    emit({"type": "message_end", "message": {"role": "assistant", "stopReason": "stop", "usage": usage}})
    emit({"type": "agent_settled", "aborted": False})


def session_file():
    if not SESSION_FILE.exists():
        SESSION_FILE.parent.mkdir(parents=True, exist_ok=True)
        header = {"type": "session", "version": 3, "id": "e2e", "cwd": os.getcwd()}
        model = {"type": "model_change", "id": "m1", "provider": "anthropic", "modelId": "claude-haiku-5-5"}
        SESSION_FILE.write_text(json.dumps(header) + "\n" + json.dumps(model) + "\n", encoding="utf-8")
    return str(SESSION_FILE)


def run_rpc(args):
    child = subprocess.Popen(["sh", str(SMOKE), *args], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                             text=True, bufsize=1)
    out_lock = threading.Lock()

    def write_out(line):
        with out_lock:
            sys.stdout.write(line + "\n")
            sys.stdout.flush()

    def pump():
        for line in child.stdout:
            write_out(line.rstrip("\n"))

    pump_thread = threading.Thread(target=pump, daemon=True)
    pump_thread.start()
    for raw in sys.stdin:
        line = raw.strip()
        if not line:
            continue
        try:
            command = json.loads(line)
        except ValueError:
            command = {}
        if command.get("type") == "get_state":
            data = {"sessionId": "e2e", "sessionFile": session_file(), "isStreaming": False}
            write_out(json.dumps({"id": command.get("id"), "type": "response", "command": "get_state",
                                  "success": True, "data": data}))
            continue
        if command.get("type") == "prompt":
            log_call("main", args, command.get("message", ""))
        child.stdin.write(line + "\n")
        child.stdin.flush()
    child.stdin.close()
    child.wait()
    pump_thread.join(timeout=5)
    return child.returncode


def main():
    args = sys.argv[1:]
    if "--fork" in args:
        run_fork(args)
        return 0
    if is_rpc(args):
        return run_rpc(args)
    exec_smoke(args)
    return 0


if __name__ == "__main__":
    sys.exit(main())
