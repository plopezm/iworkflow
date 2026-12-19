"""Agente falso que habla un subconjunto del protocolo stream-json de `claude -p`."""
import json
import os
import sys
import time


def emit(record):
    sys.stdout.write(json.dumps(record) + "\n")
    sys.stdout.flush()


def settle(**extra):
    emit({"type": "result", "subtype": "success", "is_error": False, **extra})


# The btw fork (`claude -p --continue --fork-session ... -- <prompt>`): one fixed answer, streamed in slow chunks, then the
# result with its usage. It reads no stdin and writes no file, so the main agent cannot see it.
FORK_FLAG = "--fork-session"
FORK_CHUNKS = ["Respuesta ", "btw ", "de ", "prueba ", "del ", "fork."]
FORK_PAUSE_SECONDS = 0.4

# Every fork and every message the main agent receives, one JSON line each, in $HOME/fake-claude-calls.log. The login
# shell of the server drops the variables it does not know, but keeps HOME, and the e2e suite reads the same file.
CALL_LOG_NAME = "fake-claude-calls.log"


def log_call(role, argv, message):
    home = os.environ.get("HOME")
    if not home:
        return
    record = {"role": role, "argv": argv or [], "message": message}
    try:
        with open(os.path.join(home, CALL_LOG_NAME), "a", encoding="utf-8") as log:
            log.write(json.dumps(record, ensure_ascii=False) + "\n")
    except OSError:
        pass


def run_fork(args):
    prompt = args[-1] if args else ""
    log_call("fork", args, prompt)
    emit({"type": "system", "subtype": "init", "session_id": "fork-e2e"})
    for chunk in FORK_CHUNKS:
        time.sleep(FORK_PAUSE_SECONDS)
        emit({"type": "stream_event", "parent_tool_use_id": None, "event": {
            "type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": chunk}}})
    answer = "".join(FORK_CHUNKS)
    emit({"type": "assistant", "parent_tool_use_id": None, "message": {
        "role": "assistant", "content": [{"type": "text", "text": answer}]}})
    emit({"type": "result", "subtype": "success", "is_error": False, "result": answer,
          "usage": {"input_tokens": 900, "output_tokens": 300}})


# Without -p (or --print) and without an output format, claude runs its interactive TUI. The terminal runtime
# launches it that way: the arguments come before `--`, the first prompt after it.
PROTOCOL_FLAGS = {"-p", "--print"}
PROTOCOL_PREFIXES = ("--output-format", "--input-format")


def is_tui(args):
    for arg in args:
        if arg == "--":
            return True
        if arg in PROTOCOL_FLAGS or arg.startswith(PROTOCOL_PREFIXES):
            return False
    return True


# The notice the TUI reports after its banner, as the Notification hook of Claude writes it to the events file.
TUI_NOTICE = {"type": "notice", "kind": "info", "title": "Aviso de prueba"}
NOTICE_DELAY_SECONDS = 3


def events_file(args):
    # The hooks of --settings run `side-channel claude --events <file>`: the file is the one they append to.
    if "--settings" not in args or args.index("--settings") + 1 >= len(args):
        return None
    with open(args[args.index("--settings") + 1], encoding="utf-8") as settings:
        hooks = json.load(settings).get("hooks", {})
    for groups in hooks.values():
        for group in groups:
            for hook in group.get("hooks", []):
                hook_args = hook.get("args", [])
                if "--events" in hook_args and hook_args.index("--events") + 1 < len(hook_args):
                    return hook_args[hook_args.index("--events") + 1]
    return None


def run_tui(args):
    # Like the fake pi TUI (fake_agent.py run_tui): a banner the e2e can read in the terminal, then stay alive until
    # the terminal closes. Its only lifecycle report is the notice after the banner, written where the hooks of
    # --settings append; the rest of --settings is not read: this fake reports no run.
    first = args[args.index("--") + 1] if "--" in args and args.index("--") + 1 < len(args) else ""
    sys.stdout.write("FAKE-TUI: " + first + "\n")
    sys.stdout.write("FAKE-TUI args=" + " ".join(args) + " cwd=" + os.getcwd() + "\n")
    # The first line of the prompt as the program received it, quoted so a leading blank is visible. It comes last:
    # the prompt may be long and scroll the banner away.
    sys.stdout.write("FAKE-TUI first=" + repr(first.split("\n")[0]) + "\n")
    sys.stdout.flush()
    events = events_file(args)
    if events:
        # Waits for the task page to open its live stream: a notice sent before it connects is not replayed.
        time.sleep(NOTICE_DELAY_SECONDS)
        with open(events, "a", encoding="utf-8") as channel:
            channel.write(json.dumps(TUI_NOTICE, ensure_ascii=False) + "\n")
    for _ in sys.stdin:
        pass


def flags_of(args):
    # The arguments before "--": the prompt after it is never read as a flag.
    return args[:args.index("--")] if "--" in args else args


if FORK_FLAG in flags_of(sys.argv[1:]):
    run_fork(sys.argv[1:])
    sys.exit(0)

if is_tui(sys.argv[1:]):
    run_tui(sys.argv[1:])
    sys.exit(0)

emit({"type": "system", "subtype": "init", "session_id": "s1"})
tool_id = "t1"

for raw in sys.stdin:
    message = json.loads(raw)
    kind = message.get("type")
    if kind == "user":
        text = message["message"]["content"]
        log_call("main", None, text)
        if text == "args":
            emit({"type": "assistant", "message": {"content": [{
                "type": "text",
                "text": "args=" + " ".join(sys.argv[1:]) + " cwd=" + os.getcwd()
                + " host=" + os.environ.get("GENTLE_SHELL_INTERACTIVE_HOST", "")}]}})
            settle()
        elif text == "tool":
            emit({"type": "assistant", "message": {"content": [{
                "type": "tool_use", "id": "t1", "name": "Bash", "input": {"command": "ls"}}]}})
            emit({"type": "control_request", "request_id": "r1", "request": {
                "subtype": "can_use_tool", "tool_name": "Bash", "display_name": "Bash",
                "description": "Lista", "input": {"command": "ls"}}})
            tool_id = "t1"
        elif text == "abandoned":
            # Pide permiso y cierra el turno sin esperar la respuesta (el usuario tardó).
            emit({"type": "control_request", "request_id": "r9", "request": {
                "subtype": "can_use_tool", "tool_name": "Bash", "display_name": "Bash",
                "description": "Lista", "input": {"command": "flutter pub get"}}})
            emit({"type": "assistant", "message": {"content": [{"type": "text", "text": "turno cerrado"}]}})
            settle()
        elif text == "ask":
            emit({"type": "assistant", "message": {"content": [{
                "type": "tool_use", "id": "t2", "name": "AskUserQuestion", "input": {}}]}})
            emit({"type": "control_request", "request_id": "q1", "request": {
                "subtype": "can_use_tool", "tool_name": "AskUserQuestion",
                "display_name": "AskUserQuestion", "input": {"questions": [
                    {"question": "¿Color?", "header": "Color", "multiSelect": False, "options": [
                        {"label": "Rojo", "description": "cálido"}, {"label": "Azul", "description": ""}]},
                    {"question": "¿Cuántos?", "header": "", "multiSelect": False, "options": [
                        {"label": "Uno", "description": ""}, {"label": "Dos", "description": ""}]}]}}})
            tool_id = "t2"
        elif text == "slow":
            emit({"type": "stream_event", "event": {"type": "content_block_delta",
                  "delta": {"type": "text_delta", "text": "pensando"}}})
        else:
            emit({"type": "stream_event", "event": {"type": "content_block_delta",
                  "delta": {"type": "text_delta", "text": "eco"}}})
            emit({"type": "assistant", "message": {"content": [{"type": "text", "text": "eco: " + text}]}})
            settle()
    elif kind == "control_response":
        decision = message["response"]["response"]
        emit({"type": "user", "message": {"content": [{
            "type": "tool_result", "tool_use_id": tool_id, "is_error": False,
            "content": decision["behavior"] + " " + json.dumps(decision.get("updatedInput"), sort_keys=True, ensure_ascii=False)}]}})
        settle()
    elif kind == "control_request" and message["request"]["subtype"] == "interrupt":
        emit({"type": "control_response", "response": {
            "subtype": "success", "request_id": message["request_id"], "response": {"still_queued": []}}})
        emit({"type": "result", "subtype": "error_during_execution", "is_error": True,
              "terminal_reason": "aborted_streaming"})
