"""Runs one module of the managed SearXNG install and ends together with the app that started it.

Usage: python watchdog.py [--parent PID] MODULE [ARGS...]

The app outlives this process only if it is alive, so this process ends when the app ends, for any reason, a kill
included, and takes its own children with it:

- Unix: the app keeps the write end of this process's stdin open. When the app dies the pipe reaches end of file, and this
  process ends with its process group. The pipe is read by a daemon thread, which is safe on Unix.
- Windows: stdin is not read (a thread blocked on a pipe is a known CPython hang). This process waits on the app's process
  handle instead (PID, passed with --parent), and ends with its process tree. If the handle cannot be opened, it ends.
  Windows does not reparent the children of a process that exits, so a grandchild whose parent is gone is not in the tree
  any more: this process puts itself in a job object that ends every process started from it when the job closes, which
  is when this process exits, however it exits.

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
JOB_OBJECT_EXTENDED_LIMIT_INFORMATION = 9
JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE = 0x00002000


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


def contain_in_job():
    """Puts this process in a job object that ends every process in it when the job's last handle closes. Children started
    from now on join the job, so a grandchild keeps its place when its parent exits first. The caller keeps the returned
    handle open for the whole run; the job ends when this process exits, however it exits.

    Raises OSError when the job cannot be set up, and then the process tree is all that is left to end.
    """
    import ctypes
    from ctypes import wintypes

    class IoCounters(ctypes.Structure):
        _fields_ = [(name, ctypes.c_ulonglong) for name in (
            "ReadOperationCount", "WriteOperationCount", "OtherOperationCount",
            "ReadTransferCount", "WriteTransferCount", "OtherTransferCount")]

    class BasicLimits(ctypes.Structure):
        _fields_ = [
            ("PerProcessUserTimeLimit", ctypes.c_longlong),
            ("PerJobUserTimeLimit", ctypes.c_longlong),
            ("LimitFlags", wintypes.DWORD),
            ("MinimumWorkingSetSize", ctypes.c_size_t),
            ("MaximumWorkingSetSize", ctypes.c_size_t),
            ("ActiveProcessLimit", wintypes.DWORD),
            ("Affinity", ctypes.c_size_t),
            ("PriorityClass", wintypes.DWORD),
            ("SchedulingClass", wintypes.DWORD),
        ]

    class ExtendedLimits(ctypes.Structure):
        _fields_ = [
            ("BasicLimitInformation", BasicLimits),
            ("IoInfo", IoCounters),
            ("ProcessMemoryLimit", ctypes.c_size_t),
            ("JobMemoryLimit", ctypes.c_size_t),
            ("PeakProcessMemoryUsed", ctypes.c_size_t),
            ("PeakJobMemoryUsed", ctypes.c_size_t),
        ]

    kernel32 = ctypes.WinDLL("kernel32", use_last_error=True)
    kernel32.CreateJobObjectW.argtypes = [ctypes.c_void_p, wintypes.LPCWSTR]
    kernel32.CreateJobObjectW.restype = wintypes.HANDLE
    kernel32.SetInformationJobObject.argtypes = [wintypes.HANDLE, ctypes.c_int, ctypes.c_void_p, wintypes.DWORD]
    kernel32.SetInformationJobObject.restype = wintypes.BOOL
    kernel32.AssignProcessToJobObject.argtypes = [wintypes.HANDLE, wintypes.HANDLE]
    kernel32.AssignProcessToJobObject.restype = wintypes.BOOL
    kernel32.GetCurrentProcess.restype = wintypes.HANDLE
    kernel32.CloseHandle.argtypes = [wintypes.HANDLE]
    kernel32.CloseHandle.restype = wintypes.BOOL

    job = kernel32.CreateJobObjectW(None, None)
    if not job:
        raise ctypes.WinError(ctypes.get_last_error())
    limits = ExtendedLimits()
    limits.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
    joined = kernel32.SetInformationJobObject(
        job, JOB_OBJECT_EXTENDED_LIMIT_INFORMATION, ctypes.byref(limits), ctypes.sizeof(limits))
    if joined:
        joined = kernel32.AssignProcessToJobObject(job, kernel32.GetCurrentProcess())
    if not joined:
        error = ctypes.WinError(ctypes.get_last_error())
        kernel32.CloseHandle(job)
        raise error
    return job


def contain_or_warn():
    """contain_in_job, or else a warning on stderr: the process tree still ends what it can find."""
    try:
        return contain_in_job()
    except OSError as error:
        sys.stderr.write(f"watchdog: no job object, so only the process tree is ended: {error}\n")
        return None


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
        # The job is kept in this frame: it ends with this process, and so does everything it holds.
        job = contain_or_warn()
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
