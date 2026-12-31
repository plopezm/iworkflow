"""Agente falso que habla un subconjunto del protocolo RPC de pi (JSONL)."""
import json
import os
import sys
import threading

EMIT_LOCK = threading.Lock()
# Prompt que deja un job en background corriendo y lo libera pasados `JOB_SECONDS`.
JOB_PROMPT = "jobs-wait"
JOB_STATUS_KEY = "gentle-jobs"
JOB_SECONDS = float(os.environ.get("FAKE_AGENT_JOB_SECONDS", "6"))


def emit(record):
    with EMIT_LOCK:
        sys.stdout.write(json.dumps(record) + "\n")
        sys.stdout.flush()


# Prompt that makes the fake agent ask for a free text instead of a confirmation.
TEXT_PROMPT = "ask-text"
# Prompt that makes the fake agent publish the gentle-agents widget with a team of two subagents: one running, one failed.
SUBAGENTS_PROMPT = "subagents-team"


def subagents_widget():
    long_output = "\n".join("linea %d del resultado" % n for n in range(1, 40))
    running = {
        "summary": {"id": "sub-run", "agent": "gentle-ai-explore", "label": "map chest-reading integration points",
                    "prompt": "Explora el codigo y mapea los puntos de integracion.", "status": "running",
                    "lastStep": "read", "turns": 2, "toolCalls": 3},
        "thread": {"items": [
            {"kind": "note", "text": "gentle-agents: requested tools missing in child: codegraph"},
            {"kind": "thinking", "text": "Busco donde se tocan los pedestales."},
            {"kind": "tool", "name": "grep", "args": "{\"pattern\":\"pedestal_touched\"}", "output": long_output},
            {"kind": "text", "text": "Encontre tres puntos de integracion."},
            {"kind": "tool", "name": "read", "args": "{\"path\":\"src/app/main.gd\"}", "running": True},
        ]},
    }
    failed = {
        "summary": {"id": "sub-fail", "agent": "gentle-ai-verify", "status": "failed", "turns": 1, "toolCalls": 1,
                    "error": "permission denied"},
        "thread": {"items": [{"kind": "tool", "name": "read", "args": "{\"path\":\"auth.rs\"}",
                              "isError": True, "output": "permission denied"}]},
    }
    payload = {"schema": "gentle-agents.activity/1", "tasks": [running, failed]}
    emit({"type": "extension_ui_request", "id": "agents", "method": "setWidget", "widgetKey": "gentle-agents",
          "widgetLines": [json.dumps(payload)]})


def set_jobs_status(text):
    emit({"type": "extension_ui_request", "id": "jobs", "method": "setStatus",
          "statusKey": JOB_STATUS_KEY, "statusText": text})


# Options of the pi CLI that take a value; the first other argument is the initial message.
VALUE_FLAGS = {"--provider", "--model", "--thinking", "--mode", "-e"}


def is_rpc(args):
    return any(a == "--mode" and i + 1 < len(args) and args[i + 1] == "rpc" for i, a in enumerate(args))


def initial_message(args):
    """The first positional argument, as pi reads it: after `--` every argument is a message."""
    skip_value = False
    after_end = False
    for arg in args:
        if after_end:
            return arg
        if skip_value:
            skip_value = False
            continue
        if arg == "--":
            after_end = True
        elif arg in VALUE_FLAGS:
            skip_value = True
        elif not arg.startswith("-"):
            return arg
    return ""


def prompt_after_end(args):
    """The prompt the terminal launch passes after `--`, or None when the launch has none."""
    if "--" in args and args.index("--") + 1 < len(args):
        return args[args.index("--") + 1]
    return None


def report_side_channel(path, record):
    # The side channel of the terminal runtime: one JSON line per lifecycle event of the agent.
    with open(path, "a", encoding="utf-8") as channel:
        channel.write(json.dumps(record) + "\n")


def run_tui(args):
    # Interactive mode: a banner the e2e can see in the terminal, then stay alive until the terminal closes or SIGTERM.
    sys.stdout.write("FAKE-TUI: " + initial_message(args) + "\n")
    sys.stdout.write("FAKE-TUI args=" + " ".join(args) + " cwd=" + os.getcwd() + "\n")
    sys.stdout.flush()
    # With IWF_SIDE_CHANNEL set (the terminal runtime), report the first prompt as a run that starts and settles,
    # as the real pi extension does through pi_side_channel.mjs.
    channel = os.environ.get("IWF_SIDE_CHANNEL")
    if channel and prompt_after_end(args) is not None:
        report_side_channel(channel, {"type": "agent_start"})
        report_side_channel(channel, {"type": "agent_settled"})
    for _ in sys.stdin:
        pass


# The smoke wrappers set FAKE_AGENT_TUI=1 when the server launches the terminal UI (no `--mode rpc`). Without it,
# every caller, the RPC integration tests included, gets the RPC protocol as before.
if os.environ.get("FAKE_AGENT_TUI") == "1" and not is_rpc(sys.argv[1:]):
    run_tui(sys.argv[1:])
    sys.exit(0)

emit({"type": "extension_ui_request", "id": "boot", "method": "notify",
      "message": "args=" + " ".join(sys.argv[1:]) + " cwd=" + os.getcwd()
      + " host=" + os.environ.get("GENTLE_SHELL_INTERACTIVE_HOST", "")})

ECHO_USER_MARKER = "[usuario]"
SUMMARY_ENTRY_PROMPT = "You write one entry of a work summary."
OVERVIEW_REPLY = ("**Qué cambió:** el agente dejó una nota en `CAMBIO.md`.\n\n"
                  "- Documentación\n  - `CAMBIO.md`: nueva nota del agente\n\n"
                  "**Por qué:** para dejar constancia del trabajo realizado.")
FILE_REPLY = ('{"summary":"Añade una nota para dejar constancia del trabajo.",'
              '"hunks":[{"hunk":1,"note":"Aquí el agente escribe su nota, para que quien revise sepa qué se hizo."}]}')


def explanation_reply(message):
    """Canned answers for the prompts of the diff report (OVERVIEW. / FILE.); None for any other prompt."""
    if message.startswith("OVERVIEW."):
        return OVERVIEW_REPLY
    if message.startswith("FILE."):
        return FILE_REPLY
    if message.startswith(SUMMARY_ENTRY_PROMPT):
        # The summary of the work: the answer carries the launch arguments, so the e2e can see which agent settings ran.
        return "REQUEST: Petición resumida por el agente falso.\nSOLUTION: SUMMARY-AGENT args=" + " ".join(sys.argv[1:])
    return None


for raw in sys.stdin:
    command = json.loads(raw)
    kind = command.get("type")
    if kind == "prompt":
        emit({"id": command.get("id"), "type": "response", "command": "prompt", "success": True})
        emit({"type": "agent_start"})
        # pi also reports the message of the user; only this marker asks for it, so the other suites do not change.
        if ECHO_USER_MARKER in command["message"]:
            emit({"type": "message_end", "message": {"role": "user",
                  "content": [{"type": "text", "text": command["message"]}]}})
        emit({"type": "message_update", "assistantMessageEvent": {"type": "text_delta", "delta": "eco"}})
        emit({"type": "message_end", "message": {"role": "assistant", "stopReason": "stop",
              "content": [{"type": "text", "text": explanation_reply(command["message"]) or "eco: " + command["message"]}]}})
        if explanation_reply(command["message"]) is not None:
            emit({"type": "agent_settled"})  # an unattended run: no dialog to answer
            continue
        if command["message"].startswith(SUBAGENTS_PROMPT):
            subagents_widget()
        if command["message"] == JOB_PROMPT:
            set_jobs_status("\u29d7 1 job")
            emit({"type": "agent_settled"})
            threading.Timer(JOB_SECONDS, set_jobs_status, args=[None]).start()
            continue
        if command["message"].startswith(TEXT_PROMPT):
            emit({"type": "extension_ui_request", "id": "dlg", "method": "input", "title": "¿Nombre?"})
        else:
            emit({"type": "extension_ui_request", "id": "dlg", "method": "confirm", "title": "¿Seguir?"})
        emit({"type": "agent_settled"})
    elif kind == "extension_ui_response":
        emit({"type": "extension_ui_request", "id": "ack", "method": "notify",
              "message": "respuesta " + json.dumps(command, sort_keys=True)})
    elif kind == "steer":
        emit({"id": command.get("id"), "type": "response", "command": "steer",
              "success": False, "error": "not streaming"})
