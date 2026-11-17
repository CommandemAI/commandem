#!/usr/bin/env python3
"""Bounded owned-app retirement and read-only Harbor shutdown evidence.

An immediate census failed after a successful app exit while two exact
read-only activity helpers were still present. Only those recognized helpers
may drain within a finite budget. Presence, including a retired process, is
never absence. The separate retirement helper signals only its original
unreaped Popen child's positively checked own session. The census never signals.
"""
import math
import json
import os
import signal
from pathlib import Path
import subprocess
import time


PS_ARGUMENTS = ["/bin/ps", "-ww", "-axo", "pid=,ppid=,pgid=,stat=,lstart=,command="]


class _DeferredSignals:
    """Handlers record demand without unwinding spawn or exact retirement."""
    def __init__(self):
        self.count = 0
        self.last = None
        self.previous = {}

    def _record(self, number, _frame):
        self.count += 1
        self.last = int(number)

    def install(self):
        for number in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
            self.previous[number] = signal.getsignal(number)
            signal.signal(number, self._record)

    def check(self):
        if self.count:
            raise InterruptedError("cancel demanded during owned app launch/receive")

    def snapshot(self):
        return {"count": self.count, "last_signal": self.last}

    def restore_after_closure(self, *, app_closed, group_clear):
        # Keep nonthrowing handlers through the independent group census too.
        if not app_closed or not group_clear:
            return False
        for number, handler in self.previous.items():
            signal.signal(number, handler)
        self.previous.clear()
        return True


def _retire_owned_session(child):
    """Separate original-app wait evidence from later whole-group census.

    Only pass the original unreaped Popen started with start_new_session=True.
    A missing own-session proof refuses signals and closure stays unresolved.
    """
    signals, error = [], None
    for number in (signal.SIGTERM, signal.SIGKILL):
        if child.poll() is not None:
            break
        try:
            if child.pid <= 1 or os.getpgid(child.pid) != child.pid or os.getsid(child.pid) != child.pid:
                raise ValueError("owned app session identity unavailable; signal refused")
            os.killpg(child.pid, number)
            signals.append(int(number))
            child.wait(timeout=5)
        except subprocess.TimeoutExpired:
            continue
        except (OSError, ValueError) as failure:
            error = str(failure)
            break
    code = child.poll()
    if code is None and error is None:
        error = "owned app remains after TERM/KILL wait budget"
    return {"app_process_closed": code is not None, "app_exit": code,
            "signals": signals, "error": error, "group_closure": "independent_census_pending"}


def _run_owned_app(spawn, receive, cancellation=None):
    """Install demand-only handlers before Popen; retain them until census.

    Constructor failure has unknown process ownership, even when no PID was
    returned. Do not send guessed signals or falsely report app closure.
    """
    cancellation = cancellation or _DeferredSignals()
    child, attempted, error = None, False, None
    cancellation.install()
    try:
        cancellation.check()
        attempted = True
        child = spawn()
        if child is None:
            raise RuntimeError("app constructor returned no process")
        cancellation.check()  # includes demand delivered before assignment
        receive(child, cancellation)
        cancellation.check()  # nominal return cannot consume a handled cancel
    except BaseException as failure:
        error = type(failure).__name__ + ": " + str(failure)[:1000]
    finally:
        if child is not None:
            retirement = _retire_owned_session(child)
        else:
            retirement = {"app_process_closed": not attempted, "app_exit": None,
                "signals": [], "error": "constructor failed; child ownership unknown" if attempted else None,
                "group_closure": "independent_census_pending", "ownership": "unknown" if attempted else "not_spawned"}
        retirement["cancellation"] = cancellation.snapshot()
        if retirement["error"]:
            error = (error + "; " if error else "") + retirement["error"]
    return {"child": child, "retirement": retirement, "cancellation": cancellation, "error": error}


def _capture_focus(root):
    """Grade the existing per-stage metadata; no capture or app activation."""
    rows, errors = [], []
    for stage in ("plan-before-display", "plan", "build", "review"):
        try:
            row = json.loads((Path(root) / "coordination-captures" / (stage + "-geometry.json")).read_text())
            observed = {key: row.get(key) for key in ("app_active", "window_key", "window_main")}
            rows.append({"stage": stage, **observed})
            if observed["app_active"] is not False or observed["window_key"] is not False:
                errors.append("owned app stole focus or focus evidence is invalid: " + stage)
        except (OSError, ValueError) as failure:
            errors.append("focus evidence unavailable: " + stage + ": " + str(failure))
    return {"passed": not errors, "samples": rows, "errors": errors}


def process_census(*, timeout=5):
    return subprocess.check_output(PS_ARGUMENTS, text=True, timeout=timeout)


def parse_processes(text):
    """Parse macOS ps without losing spaces in lstart or the command."""
    rows, seen = [], set()
    for line in text.splitlines():
        if not line.strip():
            continue
        fields = line.split(None, 9)
        if len(fields) != 10:
            raise ValueError("process census row lacks pid/ppid/pgid/stat/lstart/command")
        pid, ppid, pgid = map(int, fields[:3])
        if min(pid, ppid, pgid) < 0:
            raise ValueError("process census contains an invalid process identity")
        if pid in seen:
            raise ValueError("process census contains a duplicate process identity")
        seen.add(pid)
        rows.append({"pid": pid, "ppid": ppid, "pgid": pgid,
                     "stat": fields[3], "lstart": " ".join(fields[4:9]),
                     "command": fields[9]})
    return rows


def observe_shutdown(root, app_pgid, *, read=None,
                     clock=time.monotonic, pause=time.sleep,
                     budget=5.0, interval=0.1):
    """Observe actual absence; wait only for the exact isolated activity read.

    Actual activity helpers can lead their own process groups. Bind their
    observed PID, lstart and PGID, then retain them if ps retires their argv.
    Parent PID can change naturally on orphaning and is recorded, not frozen.
    ps lstart has second resolution, so this is not a kernel birth-token proof.
    """
    started = clock()
    samples, remaining, recognized = [], [], {}
    groups = {app_pgid}
    expected = str(root) + "/bin/commandem-core activity Harbor Desk --news-json --limit 20"
    error = None
    if not (math.isfinite(budget) and math.isfinite(interval) and budget > 0 and interval > 0):
        error = "shutdown census requires a finite positive budget and interval"
    deadline = started + budget
    while error is None:
        try:
            text = read() if read is not None else process_census(timeout=min(5, max(0.001, deadline - clock())))
            census = parse_processes(text)
        except (ValueError, OSError, subprocess.SubprocessError) as failure:
            error = "shutdown census failed: " + str(failure)
            samples.append({"elapsed_seconds": clock() - started, "error": error,
                            "processes": remaining})
            break
        # Inspect every census before selecting so a PID's changed birth/group
        # cannot disappear from ownership merely because its argv changed.
        groups.update(row["pgid"] for row in census if row["command"] == expected
                      and row["pgid"] in (app_pgid, row["pid"]))
        remaining = [row for row in census if str(root) in row["command"]
                     or row["pgid"] in groups or row["pid"] in recognized]
        for row in remaining:
            previous = recognized.get(row["pid"])
            if previous is not None:
                if (row["lstart"], row["pgid"]) != (previous["lstart"], previous["pgid"]):
                    error = "recognized helper process identity changed during shutdown observation"
                    break
                retired = row["command"] in ("(commandem-core)", "<defunct>", "<exiting>")
                if row["command"] != expected and not retired:
                    error = "recognized helper changed to an unexpected command during shutdown"
                    break
                row["recognized_read_only_helper"] = True
                row["argv_retired"] = retired
            elif row["command"] == expected and row["pgid"] in (app_pgid, row["pid"]):
                recognized[row["pid"]] = {key: row[key] for key in ("pid", "lstart", "pgid")}
                groups.add(row["pgid"])
                row["recognized_read_only_helper"] = True
                row["argv_retired"] = False
            else:
                error = "unexpected owned process remains after app exit"
                break
        samples.append({"elapsed_seconds": clock() - started, "processes": remaining})
        if error is not None or not remaining:
            break
        left = deadline - clock()
        if left <= 0:
            error = "recognized read-only helpers remain after the shutdown wait budget"
            break
        pause(min(interval, left))
    return {"passed": error is None, "error": error, "app_pgid": app_pgid,
            "elapsed_seconds": clock() - started, "budget_seconds": budget,
            "identity_scope": "observed PID/lstart/PGID; ps lstart has second resolution",
            "recognized_helpers": list(recognized.values()), "samples": samples,
            "remaining": remaining, "signals_sent": []}


def probe_verdict(app_exit, simulation, shutdown, *, simulation_error=None, cancellation=None):
    """Project independent gates without mutating the actual app receipt."""
    errors = []
    if app_exit != 0:
        errors.append("app exited with status " + str(app_exit))
    if simulation_error:
        errors.append(simulation_error)
    elif not isinstance(simulation, dict):
        errors.append("actual simulation result is missing")
    elif simulation.get("passed") is not True:
        errors.append("actual simulation failed: " + str(simulation.get("error", "passed was not true")))
    if shutdown.get("passed") is not True:
        errors.append(shutdown.get("error") or "owned-process shutdown was not verified")
    # Caller invokes this only AFTER retirement, independent census and handler
    # restoration. A late recorded demand is a refusal even if all work closed.
    final_demand = cancellation.snapshot() if cancellation is not None else None
    if final_demand is not None and final_demand["count"] != 0:
        errors.append("probe cancellation requested; handled demands=" + str(final_demand["count"]))
    return {"schema_version": 1, "passed": not errors, "app_exit": app_exit,
            "cancellation": final_demand,
            "simulation_passed": isinstance(simulation, dict) and simulation.get("passed") is True,
            "shutdown": shutdown, "errors": errors, "error": "; ".join(errors) if errors else None}
