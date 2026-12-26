"""Runs one module of the managed SearXNG install and ends together with the app that started it.

Usage: python watchdog.py MODULE [ARGS...]

The app keeps the write end of this process's stdin open while it runs. When the app exits for any reason, a kill
included, the pipe reaches end of file and this process ends with its group on Unix or with its process tree on Windows,
so no SearXNG or pip process outlives the app. iWorkflow writes this file into the install folder on every launch.
"""

import getpass
import os
import runpy
import signal
import subprocess
import sys
import threading
import types


def stub_pwd():
    """searx/valkeydb.py imports pwd, which only Unix has, and reads the user name from it when valkey is down. Without
    pwd the stub answers with the login name; os.getuid, which Windows also lacks, is provided as 0 for the same line."""
    try:
        import pwd  # noqa: F401
        return
    except ImportError:
        pass
    if not hasattr(os, "getuid"):
        os.getuid = lambda: 0

    def getpwuid(uid):
        try:
            name = getpass.getuser()
        except Exception:  # no login name in the environment; the log line still needs one
            name = "searxng"
        return types.SimpleNamespace(pw_name=name, pw_uid=uid)

    stub = types.ModuleType("pwd")
    stub.getpwuid = getpwuid
    sys.modules["pwd"] = stub


def end_now():
    if os.name == "nt":
        taskkill = os.path.join(os.environ.get("SystemRoot", r"C:\Windows"), "System32", "taskkill.exe")
        subprocess.run(
            [taskkill, "/T", "/F", "/PID", str(os.getpid())],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            check=False,
        )
    elif os.getpgid(0) == os.getpid():
        # Only a group this process leads: never the group of whatever started it.
        os.killpg(os.getpid(), signal.SIGKILL)
    os._exit(1)


def end_with_parent():
    try:
        while os.read(0, 4096):
            pass
    except OSError:
        pass
    end_now()


def main():
    stub_pwd()
    threading.Thread(target=end_with_parent, daemon=True).start()
    if len(sys.argv) < 2:
        sys.exit("watchdog: no module to run")
    sys.argv = sys.argv[1:]
    # Same as python -m: the module is found from the working directory, not from this file's folder.
    sys.path[0] = os.getcwd()
    runpy.run_module(sys.argv[0], run_name="__main__", alter_sys=True)


if __name__ == "__main__":
    main()
