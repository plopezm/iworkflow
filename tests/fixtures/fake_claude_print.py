#!/usr/bin/env python3
"""Fake `claude` for the print-mode adapter tests. It never calls the network and never reads a real login.

A test copies this file into its own temporary folder as `claude` and writes config.json beside it:
  replies: the stdout of each call in order; the last one repeats once the list is used up.
  exit:    the exit status (default 0).
  stderr:  text written to stderr.
  sleep:   seconds to wait before answering.
  events:  a file where "start" and "end" lines mark the span of each call (concurrency tests).

Every call appends one JSON line to calls.jsonl beside this file: argv, stdin, env and cwd.
"""
import json
import os
import sys
import time

HERE = os.path.dirname(os.path.abspath(__file__))


def read_config():
    try:
        with open(os.path.join(HERE, "config.json"), encoding="utf-8") as handle:
            return json.load(handle)
    except (OSError, ValueError):
        return {}


def append(path, text):
    with open(path, "a", encoding="utf-8") as handle:
        handle.write(text)


config = read_config()
stdin = sys.stdin.buffer.read().decode("utf-8")
calls_path = os.path.join(HERE, "calls.jsonl")
previous = 0
if os.path.exists(calls_path):
    with open(calls_path, encoding="utf-8") as handle:
        previous = sum(1 for _ in handle)
append(calls_path, json.dumps({
    "argv": sys.argv[1:],
    "stdin": stdin,
    "env": dict(os.environ),
    "cwd": os.getcwd(),
}, ensure_ascii=False) + "\n")

events = config.get("events")
if events:
    append(events, "start\n")
time.sleep(float(config.get("sleep", 0)))
if events:
    append(events, "end\n")

replies = config.get("replies", [])
if replies:
    sys.stdout.buffer.write(replies[min(previous, len(replies) - 1)].encode("utf-8"))
sys.stdout.flush()
sys.stderr.write(config.get("stderr", ""))
sys.stderr.flush()
sys.exit(int(config.get("exit", 0)))
