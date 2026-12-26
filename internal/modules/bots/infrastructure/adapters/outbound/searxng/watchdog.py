"""Runs one module of the managed SearXNG install and ends together with the app that started it.

Usage: python watchdog.py [--parent PID] MODULE [ARGS...]

The app outlives this process only if it is alive, so this process ends when the app ends, for any reason, a kill
included, and takes its own children with it:

- Unix: the app keeps the write end of this process's stdin open. When the app dies the pipe reaches end of file, and this
  process ends with its process group. The pipe is read by a daemon thread, which is safe on Unix.
- Windows: stdin is not read (a thread blocked on a pipe is a known CPython hang). This process waits on the app's process
  handle instead (PID, passed with --parent), and ends with its process tree. If the handle cannot be opened, it ends.

Written by iWorkflow into the install folder on every launch.
"""

import atexit
import getpass
import os
import runpy
import signal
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
    """Ends this process and what it started: its group on Unix, its descendants on Windows."""
    if os.name == "nt":
        kill_descendants()
    elif os.getpgid(0) == os.getpid():
        # Only a group this process leads: never the group of whatever started it.
        os.killpg(os.getpid(), signal.SIGKILL)
    os._exit(1)


def end_with_pipe():
    """Unix: the app's pipe closed, so the app is gone."""
    try:
        while os.read(0, 4096):
            pass
    except OSError:
        pass
    end_now()


def windows_api():
    """The kernel32 calls the watchdog needs, with their types set: handles are pointer-sized, so they are not int."""
    import ctypes
    from ctypes import wintypes

    class ProcessEntry(ctypes.Structure):
        _fields_ = [
            ("dwSize", wintypes.DWORD),
            ("cntUsage", wintypes.DWORD),
            ("th32ProcessID", wintypes.DWORD),
            ("th32DefaultHeapID", ctypes.c_size_t),
            ("th32ModuleID", wintypes.DWORD),
            ("cntThreads", wintypes.DWORD),
            ("th32ParentProcessID", wintypes.DWORD),
            ("pcPriClassBase", wintypes.LONG),
            ("dwFlags", wintypes.DWORD),
            ("szExeFile", wintypes.WCHAR * 260),
        ]

    kernel32 = ctypes.WinDLL("kernel32", use_last_error=True)
    kernel32.OpenProcess.argtypes = [wintypes.DWORD, wintypes.BOOL, wintypes.DWORD]
    kernel32.OpenProcess.restype = wintypes.HANDLE
    kernel32.WaitForSingleObject.argtypes = [wintypes.HANDLE, wintypes.DWORD]
    kernel32.WaitForSingleObject.restype = wintypes.DWORD
    kernel32.TerminateProcess.argtypes = [wintypes.HANDLE, wintypes.UINT]
    kernel32.TerminateProcess.restype = wintypes.BOOL
    kernel32.CloseHandle.argtypes = [wintypes.HANDLE]
    kernel32.CloseHandle.restype = wintypes.BOOL
    kernel32.CreateToolhelp32Snapshot.argtypes = [wintypes.DWORD, wintypes.DWORD]
    kernel32.CreateToolhelp32Snapshot.restype = wintypes.HANDLE
    kernel32.Process32FirstW.argtypes = [wintypes.HANDLE, ctypes.POINTER(ProcessEntry)]
    kernel32.Process32FirstW.restype = wintypes.BOOL
    kernel32.Process32NextW.argtypes = [wintypes.HANDLE, ctypes.POINTER(ProcessEntry)]
    kernel32.Process32NextW.restype = wintypes.BOOL
    return kernel32, ProcessEntry


SYNCHRONIZE = 0x00100000
PROCESS_TERMINATE = 0x0001
INFINITE = 0xFFFFFFFF
TH32CS_SNAPPROCESS = 0x00000002


def wait_for_parent(pid):
    """Returns once the process pid has exited. A process that cannot be opened has already gone, so it returns at once."""
    kernel32, _ = windows_api()
    handle = kernel32.OpenProcess(SYNCHRONIZE, False, pid)
    if not handle:
        return
    kernel32.WaitForSingleObject(handle, INFINITE)
    kernel32.CloseHandle(handle)


def descendants_of(parents, root):
    """The pids below root in the parent map, root excluded. A cycle in the map cannot loop: each pid is visited once."""
    children = {}
    for pid, parent in parents.items():
        children.setdefault(parent, []).append(pid)
    seen = {root}
    queue = [root]
    found = []
    while queue:
        pid = queue.pop(0)
        for child in children.get(pid, []):
            if child not in seen:
                seen.add(child)
                found.append(child)
                queue.append(child)
    return found


def process_parents():
    """Maps every process to its parent, from one snapshot of the process table."""
    import ctypes

    kernel32, entry_type = windows_api()
    snapshot = kernel32.CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0)
    if snapshot in (None, 0, ctypes.c_void_p(-1).value):
        raise OSError("the process table cannot be read")
    parents = {}
    try:
        entry = entry_type()
        entry.dwSize = ctypes.sizeof(entry_type)
        more = kernel32.Process32FirstW(snapshot, ctypes.byref(entry))
        while more:
            parents[entry.th32ProcessID] = entry.th32ParentProcessID
            more = kernel32.Process32NextW(snapshot, ctypes.byref(entry))
    finally:
        kernel32.CloseHandle(snapshot)
    return parents


def kill_descendants():
    """Terminates every process below this one. This process itself is left alone: it decides its own exit code."""
    try:
        parents = process_parents()
    except OSError:
        return
    kernel32, _ = windows_api()
    for pid in descendants_of(parents, os.getpid()):
        handle = kernel32.OpenProcess(PROCESS_TERMINATE, False, pid)
        if handle:
            kernel32.TerminateProcess(handle, 1)
            kernel32.CloseHandle(handle)


def watch_parent_windows(pid):
    wait_for_parent(pid)
    end_now()


def main():
    args = sys.argv[1:]
    parent = None
    if len(args) >= 2 and args[0] == "--parent":
        parent = args[1]
        args = args[2:]
    if not args:
        sys.exit("watchdog: no module to run")
    stub_pwd()
    if os.name == "nt":
        if parent is None or not parent.isdigit():
            sys.exit("watchdog: the app's pid is needed on Windows")
        threading.Thread(target=watch_parent_windows, args=(int(parent),), daemon=True).start()
        # When the module finishes, what it left behind goes too; this process still exits with its own code.
        atexit.register(kill_descendants)
    else:
        threading.Thread(target=end_with_pipe, daemon=True).start()
    sys.argv = args
    # Same as python -m: the module is found from the working directory, not from this file's folder.
    sys.path[0] = os.getcwd()
    runpy.run_module(sys.argv[0], run_name="__main__", alter_sys=True)


if __name__ == "__main__":
    main()
