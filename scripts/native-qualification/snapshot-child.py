#!/usr/bin/env python3
"""Own renderer and same-group descendants after caller or renderer exit.

stdin is XCTest's lifetime pipe. A guardian child reserves the owned process
group id until ALL group signals are complete. It is NEVER polled/reaped early:
an unreaped child PID cannot be reused by a foreign group. The renderer is a
direct child of this watchdog, in the guardian's group, so it can be reaped
independently of the group's leader. No signal targets an unpinned group id.
"""
import argparse
import errno
import json
import os
from pathlib import Path
import selectors
import signal
import subprocess
import sys
import tempfile
import time


def close_owned_group(guardian, renderer, outcome, grace, *, send_signal=os.killpg,
                      census=None, now=time.monotonic, sleep=time.sleep, absence_timeout=2):
    """Retain signal failures while independently attempting every closure leg.

    The guardian is deliberately not polled/reaped until BOTH group signal
    attempts finish. After its wait, only read-only census is permitted.
    """
    facts = {"renderer_reaped": False, "guardian_reaped": False, "owned_group_absent": False,
             "renderer_returncode": None, "group_signals": [], "cleanup_errors": []}

    def error_fact(phase, error):
        return {"phase": phase, "error_type": type(error).__name__,
                "errno": getattr(error, "errno", None), "message": str(error)}

    def attempt_signal(kind, phase):
        row = {"phase": phase, "signal": kind, "guardian_pid": guardian.pid,
               "guardian_reaped": False, "sent": False}
        try:
            send_signal(guardian.pid, kind)
            row["sent"] = True
        except OSError as error:
            row.update(error_fact(phase, error))
            facts["cleanup_errors"].append(error_fact(phase, error))
        facts["group_signals"].append(row)

    if guardian is None:
        facts["cleanup_status"] = "closed_no_child_launched"
        return facts
    attempt_signal(signal.SIGTERM, "owned_group_term")
    if renderer is not None and outcome != "child_exit":
        try:
            renderer.wait(timeout=grace)
        except (OSError, ValueError, subprocess.SubprocessError) as error:
            # A graceful timeout is expected when KILL is needed. Preserve its
            # phase too; it never skips the final signal/direct waits.
            facts["cleanup_errors"].append(error_fact("renderer_grace_wait", error))
    attempt_signal(signal.SIGKILL, "owned_group_kill")
    if renderer is not None:
        try:
            facts["renderer_returncode"] = renderer.wait(timeout=5)
            facts["renderer_reaped"] = True
        except (OSError, ValueError, subprocess.SubprocessError) as error:
            facts["cleanup_errors"].append(error_fact("renderer_final_wait", error))
    try:
        guardian.wait(timeout=5)
        facts["guardian_reaped"] = True
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        facts["cleanup_errors"].append(error_fact("guardian_final_wait", error))
    try:
        if guardian.stdin is not None:
            guardian.stdin.close()
    except OSError as error:
        facts["cleanup_errors"].append(error_fact("guardian_pipe_close", error))

    def actual_census(group):
        try:
            os.killpg(group, 0)
        except ProcessLookupError:
            return True
        except PermissionError:
            return False
        return False

    read_absence = actual_census if census is None else census
    deadline = now() + absence_timeout
    census_timeout = None
    while now() < deadline:
        try:
            absent = read_absence(guardian.pid)
            census_timeout = None
            if absent:
                facts["owned_group_absent"] = True
                break
        except subprocess.TimeoutExpired as error:
            # A slow ps is not evidence either way: retry until the deadline.
            census_timeout = error
        except (OSError, ValueError, subprocess.SubprocessError) as error:
            facts["cleanup_errors"].append(error_fact("final_group_census", error))
            break
        sleep(0.05)
    if census_timeout is not None and not facts["owned_group_absent"]:
        facts["cleanup_errors"].append(error_fact("final_group_census", census_timeout))
    closed = (facts["guardian_reaped"] and facts["owned_group_absent"]
              and (renderer is None or facts["renderer_reaped"]))
    facts["cleanup_status"] = "closed" if closed else "unknown_child_wait_or_group_presence"
    unsent = [row for row in facts["group_signals"] if not row["sent"]]
    term_sent = any(row["sent"] and row["phase"] == "owned_group_term" for row in facts["group_signals"])
    # Guest log 2026-12-08: KILL on the owned group returned EPERM after TERM
    # was delivered. With every closure leg proven independently, that is a
    # recorded known case; with closure unproven it stays a signal error.
    known = []
    if closed and term_sent:
        for row in unsent:
            if row["phase"] == "owned_group_kill" and row.get("errno") == errno.EPERM:
                row["known_case"] = "kill_eperm_after_term_closed"
                known.append(row)
    facts["known_signal_cases"] = known
    facts["signal_errors"] = [row for row in unsent if row not in known]
    return facts


def own_child(command, seconds, lifetime_fd, receipt, *, grace=1.0, output=None):
    if not command or not 0.05 <= seconds <= 1800 or not 0.01 <= grace <= 5:
        raise ValueError("bounded child command and timeout required")
    interrupted = []
    previous_handlers = {}
    selector = None
    guardian = None
    renderer = None
    outcome = "child_exit"
    launch_error = None
    cleanup = {}
    started = time.monotonic()

    def cancel(signum, frame):
        interrupted.append(signum)  # Never raise between successful spawn and assignment.

    def caller_gone():
        if not selector.select(0):
            return False
        return os.read(lifetime_fd, 4096) == b""

    # Ownership handlers and cleanup scope precede EVERY possible child launch.
    try:
        for kind in (signal.SIGTERM, signal.SIGINT, signal.SIGHUP):
            previous_handlers[kind] = signal.signal(kind, cancel)
        if os.getpgrp() != os.getpid():
            os.setsid()
        selector = selectors.DefaultSelector()
        os.set_blocking(lifetime_fd, False)
        selector.register(lifetime_fd, selectors.EVENT_READ)
        if interrupted:
            outcome = "watchdog_cancelled"
        elif caller_gone():
            outcome = "caller_pipe_closed"
        else:
            # This session's guardian forms a separate group; its inherited
            # stdin is NOT XCTest's pipe. It stays owned/unreaped through cleanup.
            guardian = subprocess.Popen(["/bin/cat"], stdin=subprocess.PIPE,
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                close_fds=True, preexec_fn=os.setpgrp)
            if interrupted:
                outcome = "watchdog_cancelled"
            elif caller_gone():
                outcome = "caller_pipe_closed"
            else:
                owned_group = guardian.pid
                # The renderer's own words are kept when --output names a file,
                # so a run with no PNGs says why instead of going silent.
                sink = open(output, "ab") if output else subprocess.DEVNULL
                try:
                    renderer = subprocess.Popen(command, stdin=subprocess.DEVNULL,
                        stdout=sink, stderr=subprocess.STDOUT if output else subprocess.DEVNULL, close_fds=True,
                        preexec_fn=lambda: os.setpgid(0, owned_group))
                finally:
                    if output:
                        sink.close()
                while renderer.poll() is None:
                    left = seconds - (time.monotonic() - started)
                    if interrupted:
                        outcome = "watchdog_cancelled"
                        break
                    if left <= 0:
                        outcome = "renderer_timeout"
                        break
                    if selector.select(min(left, 0.1)) and os.read(lifetime_fd, 4096) == b"":
                        outcome = "caller_pipe_closed"
                        break
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        outcome = "launch_or_watch_failed"
        launch_error = type(error).__name__
    finally:
        try:
            cleanup = close_owned_group(guardian, renderer, outcome, grace)
        finally:
            if selector is not None:
                selector.close()
            for kind, handler in previous_handlers.items():
                signal.signal(kind, handler)

    result = {"schema_version": 2, "outcome": outcome,
              "renderer_launched": renderer is not None,
              "guardian_launched": guardian is not None,
              "renderer_pid": renderer.pid if renderer is not None else 0,
              "renderer_process_group": guardian.pid if guardian is not None else 0,
              "ownership": "guardian PID retained unreaped until final group signal; read-only observation afterward",
              "launch_error": launch_error, "received_signals": interrupted,
              "renderer_output": output,
              "timeout_seconds": seconds, "wall_seconds": time.monotonic() - started}
    result.update(cleanup)
    # Publish existence only after complete bytes are closed. A caller waiting
    # on the final name must never receive an empty/partial JSON prefix.
    destination = Path(receipt)
    temporary_fd, temporary_name = tempfile.mkstemp(prefix=destination.name + ".", suffix=".tmp", dir=destination.parent)
    try:
        with os.fdopen(temporary_fd, "w") as output:
            os.fchmod(output.fileno(), 0o600)
            json.dump(result, output, sort_keys=True)
            output.write("\n")
            output.flush()
            os.fsync(output.fileno())
        os.link(temporary_name, destination)  # Exclusive publication; never overwrite a prior receipt.
    finally:
        os.unlink(temporary_name)  # Exact temporary file created by this invocation only.
    if cleanup.get("known_signal_cases"):
        print("SNAPSHOT_CHILD_SIGNAL_KNOWN: " + json.dumps(cleanup["known_signal_cases"], sort_keys=True), file=sys.stderr)
    if cleanup.get("signal_errors"):
        print("SNAPSHOT_CHILD_SIGNAL_ERRORS: " + json.dumps(cleanup["signal_errors"], sort_keys=True), file=sys.stderr)
    if cleanup["cleanup_status"] not in ("closed", "closed_no_child_launched"):
        print("SNAPSHOT_CHILD_CLEANUP_UNKNOWN: " + cleanup["cleanup_status"], file=sys.stderr)
        return 126
    if outcome != "child_exit":
        print("SNAPSHOT_CHILD_FAILURE: " + outcome + "; owned group closed", file=sys.stderr)
        return 124 if outcome == "renderer_timeout" else 125
    renderer_code = cleanup["renderer_returncode"]
    return renderer_code if renderer_code is not None and renderer_code >= 0 else 128 - (renderer_code or 0)


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--timeout", required=True, type=float)
    parser.add_argument("--receipt", required=True)
    parser.add_argument("--output", default=None, help="file that keeps the renderer's stdout and stderr")
    parser.add_argument("command", nargs=argparse.REMAINDER)
    args = parser.parse_args()
    command = args.command[1:] if args.command[:1] == ["--"] else args.command
    return own_child(command, args.timeout, 0, args.receipt, output=args.output)


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except (ValueError, OSError, subprocess.SubprocessError) as error:
        print("SNAPSHOT_CHILD_INSTRUMENT_INVALID: " + str(error), file=sys.stderr)
        raise SystemExit(78)
