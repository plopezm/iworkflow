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
    kernel32.GetProcessTimes.argtypes = [wintypes.HANDLE] + [ctypes.POINTER(wintypes.FILETIME)] * 4
    kernel32.GetProcessTimes.restype = wintypes.BOOL
    return kernel32, ProcessEntry


SYNCHRONIZE = 0x00100000
PROCESS_TERMINATE = 0x0001
PROCESS_QUERY_LIMITED_INFORMATION = 0x1000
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


def descendants_of(processes, root):
    """The pids below root, root excluded. processes maps each pid to its parent pid and its creation time.

    A process is a descendant only when its parent is root or a descendant of root, and it was not created before that
    parent. Windows does not reparent orphans, so a dead creator's pid can be reused by a newer process; the orphans it left
    would then look like its children, but they are older than it. A root that is not in the map has no descendants, since
    nothing can be checked against it. A cycle in the map cannot loop: each pid is visited once.
    """
    if root not in processes:
        return []
    children = {}
    for pid, (parent, _) in processes.items():
        children.setdefault(parent, []).append(pid)
    accepted = {root: processes[root][1]}
    queue = [root]
    found = []
    while queue:
        pid = queue.pop(0)
        for child in children.get(pid, []):
            if child in accepted:
                continue
            created = processes[child][1]
            if created < accepted[pid]:
                continue
            accepted[child] = created
            found.append(child)
            queue.append(child)
    return found


def creation_time(kernel32, handle):
    """The creation time of the process behind handle, in 100-nanosecond ticks, or None when it cannot be read."""
    import ctypes
    from ctypes import wintypes

    created = wintypes.FILETIME()
    exited = wintypes.FILETIME()
    kernel = wintypes.FILETIME()
    user = wintypes.FILETIME()
    times = [ctypes.byref(created), ctypes.byref(exited), ctypes.byref(kernel), ctypes.byref(user)]
    if not kernel32.GetProcessTimes(handle, *times):
        return None
    return (created.dwHighDateTime << 32) | created.dwLowDateTime


def process_table():
    """Maps each process to its parent pid and creation time, from one snapshot of the process table.

    A process that cannot be opened has no creation time to check, so it is left out: it is never taken for a descendant.
    """
    import ctypes

    kernel32, entry_type = windows_api()
    snapshot = kernel32.CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0)
    if snapshot in (None, 0, ctypes.c_void_p(-1).value):
        raise OSError("the process table cannot be read")
    entries = []
    try:
        entry = entry_type()
        entry.dwSize = ctypes.sizeof(entry_type)
        more = kernel32.Process32FirstW(snapshot, ctypes.byref(entry))
        while more:
            entries.append((entry.th32ProcessID, entry.th32ParentProcessID))
            more = kernel32.Process32NextW(snapshot, ctypes.byref(entry))
    finally:
        kernel32.CloseHandle(snapshot)
    processes = {}
    for pid, parent in entries:
        handle = kernel32.OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, False, pid)
        if not handle:
            continue
        try:
            created = creation_time(kernel32, handle)
        finally:
            kernel32.CloseHandle(handle)
        if created is not None:
            processes[pid] = (parent, created)
    return processes


def kill_descendants():
    """Terminates every process below this one. This process itself is left alone: it decides its own exit code.

    A pid is terminated only when the process that holds it now was created at the time the table recorded: a pid reused
    since the snapshot is another process, and it is left alone.
    """
    try:
        processes = process_table()
    except OSError:
        return
    kernel32, _ = windows_api()
    for pid in descendants_of(processes, os.getpid()):
        handle = kernel32.OpenProcess(PROCESS_TERMINATE | PROCESS_QUERY_LIMITED_INFORMATION, False, pid)
        if not handle:
            continue
        try:
            if creation_time(kernel32, handle) == processes[pid][1]:
                kernel32.TerminateProcess(handle, 1)
        finally:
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
