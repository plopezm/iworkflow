#!/usr/bin/env python3
"""Stand-in for `codex app-server` (JSON-RPC lite over stdio) in the tests and the e2e suite.

It follows the protocol of codex-cli 0.180.0 (`codex app-server generate-json-schema`): initialize, thread/start,
thread/resume, thread/fork (a new thread, refused with "no rollout found" when the source thread is unknown), turn/start,
turn/interrupt, and the notifications and server requests a turn produces. It never calls a
model. The turn is scripted by the words of its prompt:

  eco <text>   the agent answers "eco: <text>" in two deltas (the last line of the prompt starts with eco)
  PIENSO       a reasoning delta comes before the answer
  APROBAR      asks item/commandExecution/requestApproval and runs the command when accepted
  RECHAZAR     the same approval, expected to be declined
  ARCHIVO      asks item/fileChange/requestApproval and writes when accepted
  EXTRA        asks an unknown server request (item/tool/requestUserInput); the answer is "rechazado" when it is refused
  FALLA        a turn that fails with "fallo simulado"
  HANG         a turn that waits until turn/interrupt, then ends as interrupted
  TURNO_RECHAZADO  turn/start is refused with "turno rechazado simulado"
  DESCENDIENTE a child process that leaves the group and keeps the stdio open (as an MCP server may) starts with the turn

Options: --state=DIR is the folder of the fake threads (default: $FAKE_CODEX_STATE, else $CODEX_HOME or ~/.codex, then
fake-app-server). --log=FILE appends every request the server receives, one JSON line each (default: $FAKE_CODEX_LOG).
"""

import json
import os
import subprocess
import sys
import threading
import uuid



def option(name, default):
    prefix = "--" + name + "="
    for arg in sys.argv[1:]:
        if arg.startswith(prefix):
            return arg[len(prefix):]
    return default


STATE = option("state", os.environ.get("FAKE_CODEX_STATE") or os.path.join(os.environ.get("CODEX_HOME") or os.path.join(os.path.expanduser("~"), ".codex"), "fake-app-server"))
LOG = option("log", os.environ.get("FAKE_CODEX_LOG"))
THREADS = os.path.join(STATE, "threads")
os.makedirs(THREADS, exist_ok=True)

write_lock = threading.Lock()
state_lock = threading.Lock()
replies = {}
reply_events = {}
interrupted = set()
turn_counter = [0]
server_request_counter = [1000]


def send(obj):
    line = json.dumps(obj, separators=(",", ":"))
    with write_lock:
        sys.stdout.write(line + "\n")
        sys.stdout.flush()


def result(request_id, value):
    send({"id": request_id, "result": value})


def notify(method, params):
    send({"method": method, "params": params})


def turn_obj(turn_id, status):
    return {"id": turn_id, "items": [], "status": status}


def ask_server(method, params):
    """Sends a server request and waits for the reply of the client. Returns the reply (result or error)."""
    with state_lock:
        server_request_counter[0] += 1
        request_id = server_request_counter[0]
        event = threading.Event()
        reply_events[request_id] = event
    send({"id": request_id, "method": method, "params": params})
    event.wait(20)
    with state_lock:
        return replies.pop(request_id, None)


def run_turn(thread_id, turn_id, text):
    if "DESCENDIENTE" in text:
        subprocess.Popen(["sleep", "25"], start_new_session=True)

    def item(item_id, kind, **fields):
        return dict({"type": kind, "id": item_id}, **fields)

    notify("turn/started", {"threadId": thread_id, "turn": turn_obj(turn_id, "inProgress")})
    if "PIENSO" in text:
        notify("item/reasoning/textDelta", {"delta": "pienso", "itemId": "r1", "contentIndex": 0, "threadId": thread_id, "turnId": turn_id})
    # A btw fork receives the side-conversation header before the question, so the question is the last line.
    question = text.strip().split("\n")[-1]
    if question.startswith("eco "):
        answer = "eco: " + question[4:]
        cut = max(1, len(answer) // 2)
        notify("item/agentMessage/delta", {"delta": answer[:cut], "itemId": "m1", "threadId": thread_id, "turnId": turn_id})
        notify("item/agentMessage/delta", {"delta": answer[cut:], "itemId": "m1", "threadId": thread_id, "turnId": turn_id})
        notify("item/completed", {"threadId": thread_id, "turnId": turn_id, "completedAtMs": 1, "item": item("m1", "agentMessage", text=answer)})
    if "APROBAR" in text or "RECHAZAR" in text:
        notify("item/started", {"threadId": thread_id, "turnId": turn_id, "startedAtMs": 1, "item": item("c1", "commandExecution", command="touch aprobado.txt", cwd=".", commandActions=[], status="inProgress")})
        reply = ask_server("item/commandExecution/requestApproval", {"threadId": thread_id, "turnId": turn_id, "itemId": "c1", "command": "touch aprobado.txt", "startedAtMs": 1})
        decision = (reply or {}).get("result", {}).get("decision", "missing")
        status = "completed" if decision == "accept" else "declined"
        notify("item/completed", {"threadId": thread_id, "turnId": turn_id, "completedAtMs": 2, "item": item("c1", "commandExecution", command="touch aprobado.txt", cwd=".", commandActions=[], status=status, aggregatedOutput="decision " + decision, exitCode=0 if status == "completed" else None)})
        notify("item/completed", {"threadId": thread_id, "turnId": turn_id, "completedAtMs": 3, "item": item("m2", "agentMessage", text="fin: " + decision)})
    if "ARCHIVO" in text:
        notify("item/started", {"threadId": thread_id, "turnId": turn_id, "startedAtMs": 1, "item": item("f1", "fileChange", changes=[{"path": "nuevo.txt", "kind": {"type": "add"}, "diff": "+hola\n"}], status="inProgress")})
        reply = ask_server("item/fileChange/requestApproval", {"threadId": thread_id, "turnId": turn_id, "itemId": "f1", "startedAtMs": 1})
        decision = (reply or {}).get("result", {}).get("decision", "missing")
        status = "completed" if decision == "accept" else "declined"
        notify("item/completed", {"threadId": thread_id, "turnId": turn_id, "completedAtMs": 2, "item": item("f1", "fileChange", changes=[{"path": "nuevo.txt", "kind": {"type": "add"}, "diff": "+hola\n"}], status=status)})
    if "EXTRA" in text:
        reply = ask_server("item/tool/requestUserInput", {"threadId": thread_id, "turnId": turn_id, "itemId": "u1"})
        refused = "error" in (reply or {})
        notify("item/completed", {"threadId": thread_id, "turnId": turn_id, "completedAtMs": 4, "item": item("m3", "agentMessage", text="rechazado" if refused else "sin respuesta")})
    if "HANG" in text:
        for _ in range(400):
            with state_lock:
                if turn_id in interrupted:
                    break
            threading.Event().wait(0.05)
        notify("turn/completed", {"threadId": thread_id, "turn": turn_obj(turn_id, "interrupted")})
        return
    if "FALLA" in text:
        notify("error", {"error": {"message": "fallo simulado"}, "threadId": thread_id, "turnId": turn_id, "willRetry": False})
        notify("turn/completed", {"threadId": thread_id, "turn": dict(turn_obj(turn_id, "failed"), error={"message": "fallo simulado"})})
        return
    notify("turn/completed", {"threadId": thread_id, "turn": turn_obj(turn_id, "completed")})


def open_thread(method, params):
    thread_id = params.get("threadId") or str(uuid.uuid4())
    path = os.path.join(THREADS, thread_id)
    if method == "thread/resume" and not os.path.exists(path):
        return None
    open(path, "w").close()
    cwd = params.get("cwd") or os.getcwd()
    return {
        "approvalPolicy": params.get("approvalPolicy", "on-request"),
        "approvalsReviewer": "user",
        "cwd": cwd,
        "model": params.get("model") or "gpt-fake",
        "modelProvider": "openai",
        "sandbox": {"type": "workspaceWrite", "networkAccess": False},
        "thread": {
            "id": thread_id, "sessionId": thread_id, "cliVersion": "0.180.0", "createdAt": 1, "updatedAt": 1,
            "cwd": cwd, "ephemeral": False, "modelProvider": "openai", "preview": "", "projectId": None,
            "source": "vscode", "status": {"type": "idle"}, "turns": [], "agentRole": None, "agentNickname": None,
        },
    }


def handle(message):
    if LOG:
        with open(LOG, "a", encoding="utf-8") as log:
            log.write(json.dumps(message) + "\n")
    method = message.get("method")
    request_id = message.get("id")
    if method is None and request_id is not None:
        with state_lock:
            replies[request_id] = message
            event = reply_events.pop(request_id, None)
        if event is not None:
            event.set()
        return
    if method == "initialize":
        result(request_id, {"userAgent": "fake-codex-app-server", "codexHome": STATE, "platformFamily": "unix", "platformOs": "linux"})
    elif method in ("thread/start", "thread/resume"):
        opened = open_thread(method, message.get("params", {}))
        if opened is None:
            send({"id": request_id, "error": {"code": -32600, "message": "no rollout found for thread id " + message["params"].get("threadId", "")}})
            return
        result(request_id, opened)
        notify("thread/started", {"thread": opened["thread"]})
    elif method == "thread/fork":
        params = message.get("params", {})
        source = params.get("threadId", "")
        if not os.path.exists(os.path.join(THREADS, source)):
            send({"id": request_id, "error": {"code": -32600, "message": "no rollout found for thread id " + source}})
            return
        opened = open_thread("thread/start", {"cwd": params.get("cwd")})
        result(request_id, opened)
        notify("thread/started", {"thread": opened["thread"]})
    elif method == "turn/start":
        params = message.get("params", {})
        with state_lock:
            turn_counter[0] += 1
            turn_id = "turn-%d" % turn_counter[0]
        text = " ".join(part.get("text", "") for part in params.get("input", []) if part.get("type") == "text")
        if "TURNO_RECHAZADO" in text:
            send({"id": request_id, "error": {"code": -32600, "message": "turno rechazado simulado"}})
            return
        result(request_id, {"turn": turn_obj(turn_id, "inProgress")})
        threading.Thread(target=run_turn, args=(params.get("threadId"), turn_id, text), daemon=True).start()
    elif method == "turn/interrupt":
        with state_lock:
            interrupted.add(message.get("params", {}).get("turnId"))
        result(request_id, {})
    elif method == "initialized" or method is None:
        return
    elif request_id is not None:
        send({"id": request_id, "error": {"code": -32601, "message": "method not found: " + str(method)}})


def main():
    for raw in sys.stdin:
        raw = raw.strip()
        if not raw:
            continue
        try:
            message = json.loads(raw)
        except ValueError:
            continue
        handle(message)


if __name__ == "__main__":
    main()
