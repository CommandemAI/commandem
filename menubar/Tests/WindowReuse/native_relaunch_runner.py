#!/usr/bin/env python3
"""Mission 711's remaining open task: does external URL/Dock/Shortcuts
delivery reuse the intended assembled main window after a RELAUNCH, not
just within one already-running process?

native_url_runner.py (the Oct 9 qualification) only ever launches the
fixture directly (subprocess.Popen of the executable), waits for it to be
"ready", and only THEN sends commandem://open/... URLs to the already-
running, already-registered process. That proves reuse while the app is
continuously running. It never exercises the actual field trigger: Dock
menu / Shortcuts / a clicked or typed commandem:// link when the app is
NOT running, which is exactly how the demo-capstone demo's two overlapping
windows happened per prior comment, and the posture the owner specifically
flagged as unverified "after a relaunch".

This script reuses native_url_runner.py's isolation helpers and invariants
(same private bundle/nonce contract, same owner-process/bundle/handler
preservation, same bounded timeouts; still never builds, signs, or
installs) to drive TWO arms, both via the actual external-event path
(`/usr/bin/open -g -a <bundle> ... <url>`, the same NSWorkspace.shared.open
call DockMenu.swift / CommandemIntents.swift use):

  --expect fresh    : the bundle has never run. The URL launch IS the first
                      launch (no prior window, no prior quit).
  --expect relaunch : the bundle is launched plainly once, its one window
                      registers, then it is quit NATURALLY (the fixture's
                      own NSApp.terminate(nil) command, not SIGKILL -- a
                      forced kill cannot exercise whatever restoration path
                      a normal quit does). The SAME bundle (same path, same
                      CFBundleIdentifier, so any OS-level window-state
                      restoration keyed on bundle id is eligible) is then
                      cold-launched again via a URL, exactly like clicking
                      a commandem:// link while the app isn't running.

Both arms report the native main-window census at "ready" (whatever the
ordinary launch bootstrap produced, before the URL callback fires) and
at "url-after" (once the external event's onOpenURL callback completed).
A census of 1 throughout is correct; 2 at url-after means the external
event created an unwanted second window instead of reusing the one the
bootstrap already made -- the bug under investigation. This is an
INSTRUMENT: it reports what happened, under the preregistration discipline
(docs: NATIVE-URL-PREREGISTRATION.md), and does not pre-assume the verdict.
"""
import json
import os
from pathlib import Path
import plistlib
import signal
import subprocess
import sys
import tempfile
import time
import uuid

sys.path.insert(0, str(Path(__file__).resolve().parent))
import native_url_runner as base  # noqa: E402  (reuse isolation helpers)


def saved_state_dir(bundle_id):
    return Path.home() / "Library" / "Saved Application State" / (bundle_id + ".savedState")


def launch_plain(executable, environment):
    return subprocess.Popen(["/usr/bin/nice", "-n", "15", str(executable)], env=environment)


def launch_via_url(bundle, url, environment):
    argv = ["/usr/bin/open", "-g", "-a", str(bundle)]
    for key in ["COMMANDEM_WINDOW_REUSE_PROBE", "COMMANDEM_WINDOW_REUSE_NONCE",
                "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "COMMANDEM_SOAK"]:
        argv.extend(["--env", key + "=" + environment[key]])
    argv.append(url)
    operation = subprocess.run(argv, env=environment, capture_output=True, timeout=10)
    base.require(operation.returncode == 0, "native URL sender refused")


def find_new_pid(executable, known_pids, deadline_s=10):
    deadline = time.monotonic() + deadline_s
    while time.monotonic() < deadline:
        for pid, row in base.processes().items():
            if row["comm"] == str(executable) and pid not in known_pids:
                return pid
        time.sleep(0.05)
    return None


def main():
    import argparse
    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--expect", choices=["fresh", "relaunch"], required=True)
    options = parser.parse_args()
    binary = options.binary.resolve(strict=True)
    base.require(binary.is_file() and os.access(binary, os.X_OK), "missing reviewed debug binary")

    root = Path(tempfile.mkdtemp(prefix="commandem-window-relaunch-", dir="/private/tmp"))
    root.chmod(0o700)
    nonce = uuid.uuid4().hex
    bundle_id = "org.commandem.fixture.windowreuse." + nonce
    bundle = root / "WindowReuseFixture.app"
    executable = bundle / "Contents/MacOS/WindowReuseFixture"
    executable.parent.mkdir(parents=True, mode=0o700)
    support = root / "support"
    support.mkdir(mode=0o700)
    with binary.open("rb") as source, executable.open("xb") as target:
        for block in iter(lambda: source.read(1024 * 1024), b""):
            target.write(block)
    executable.chmod(0o700)
    base.require(base.digest(executable) == base.digest(binary), "fixture executable copy mismatch")
    info = {"CFBundleExecutable": "WindowReuseFixture", "CFBundleIdentifier": bundle_id,
            "CFBundleName": "WindowReuseFixture", "CFBundlePackageType": "APPL",
            "CFBundleVersion": "1", "WindowReuseFixtureNonce": nonce, "LSUIElement": True}
    base.write_private(bundle / "Contents/Info.plist", plistlib.dumps(info, sort_keys=True))

    owner_bundle = Path("/Applications/Commandem.app")
    owner_executable = str(owner_bundle / "Contents/MacOS/Commandem")
    before_processes = base.processes()
    owner_before = {pid: row for pid, row in before_processes.items() if row["comm"] == owner_executable}
    before_handler = base.default_handler()
    saved_state = saved_state_dir(bundle_id)
    base.require(not saved_state.exists(), "fixture bundle id must start with no residual saved state")

    environment = os.environ.copy()
    for key in list(environment):
        if key.startswith(("COMMANDEM_", "POLARIS_")):
            del environment[key]
    environment.update({"COMMANDEM_WINDOW_REUSE_PROBE": str(root),
                        "COMMANDEM_WINDOW_REUSE_NONCE": nonce,
                        "COMMANDEM_HOME": str(support), "COMMANDEM_SUPPORT_DIR": str(support),
                        "COMMANDEM_SOAK": "1"})

    result = {"expect": options.expect, "root": str(root), "eligible": False, "bundle_id": bundle_id}
    receipt = root / "events.jsonl"
    process = None
    pid = None
    try:
        if options.expect == "relaunch":
            # Phase 1: plain launch (no URL) -- the ordinary bootstrap opens
            # and registers exactly one window via LaunchWindowOpener.
            process = launch_plain(executable, environment)
            pid = process.pid
            ready = base.wait_phase(receipt, nonce, pid, "ready")
            windows = base.census(ready, 1)
            result["phase1_ready"] = ready
            base.require(len(windows) == 1, "plain launch did not register exactly one window")
            # Quit NATURALLY -- NSApp.terminate(nil) via the probe's own
            # command file, mirroring the fixture's existing quit path. A
            # forced kill would never exercise whatever restoration (if
            # any) a normal quit makes eligible.
            base.command_file(root, "quit " + nonce + "\n")
            native_exit = process.wait(timeout=10)
            base.require(native_exit == 0, "fixture did not terminate naturally before relaunch")
            result["phase1_native_exit"] = native_exit
            # Reset the receipt so the SECOND process's sequence/pid checks
            # start clean; the OS-level bundle identity (what any real
            # restoration keys on) is untouched -- same root, same bundle.
            receipt.rename(root / "events-phase1.jsonl")
            # Also clear the command file: phase 1's own "quit" command is
            # still sitting in it, and the SECOND process's run() loop polls
            # command.txt on its very first tick after "ready" -- without
            # this it reads that STALE quit and terminates immediately,
            # before this script ever gets to send "new-window" (observed:
            # the receipt showed ready then an immediate quit with no
            # chance to act). Preserved alongside events-phase1.jsonl for
            # audit rather than silently overwritten later.
            (root / "command.txt").rename(root / "command-phase1.txt")
            process = None

        known_pids = set(base.processes().keys())
        # The probe's beforeURL only accepts "first-<nonce>" / "second-<nonce>"
        # tokens (WindowReuseNativeProbe.swift); each arm here sends exactly
        # one URL per launch, so "first-" is always the valid choice.
        token = "first-" + nonce
        url = "commandem://open/" + token
        launch_via_url(bundle, url, environment)
        pid = find_new_pid(executable, known_pids)
        result["pid"] = pid
        base.require(pid is not None, "URL-triggered launch did not start the fixture executable")

        ready = base.wait_phase(receipt, nonce, pid, "ready")
        result["ready"] = ready
        ready_windows = ready["windows"]
        result["ready_window_count"] = len(ready_windows)

        after = base.wait_phase(receipt, nonce, pid, "url-after", 1)
        result["after"] = after
        base.require(after["token"] == "/" + token and after["navigation"] == token,
                     "actual production URL/navigation treatment missing")
        after_windows = after["windows"]
        result["after_window_count"] = len(after_windows)

        # after_window_count above is OBSERVATIONAL only: the production fix
        # (CommandemApp.collapseToNewestWindow, scheduled on a short async
        # delay -- coldLaunchWindowRaceGrace) may not have run yet at
        # url-after's fixed 400ms mark. The AUTHORITATIVE check sends a
        # genuine "New Window" request (the exact openWindow(id:) call the
        # UI's own New Window button makes) well after any reasonable fix
        # delay has elapsed, then reads the final census: fixed -> exactly
        # 2 (the race's one surviving window + this deliberate one);
        # still broken -> 3.
        base.command_file(root, "new-window " + nonce + "\n")
        settled = base.wait_phase(receipt, nonce, pid, "new-window-after")
        result["settled"] = settled
        settled_window_count = len(settled["windows"])
        result["settled_window_count"] = settled_window_count
        result["duplicate_after_relaunch"] = settled_window_count > 2

        base.command_file(root, "quit " + nonce + "\n")
        process_pid = pid
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline and process_pid in base.processes():
            time.sleep(0.1)
        result["final_native_exit"] = 0 if process_pid not in base.processes() else None
        result["eligible"] = True
    except BaseException as error:
        result["error"] = str(error)
    finally:
        try:
            own = {p: row for p, row in base.processes().items() if row["comm"] == str(executable)}
            result["cleanup"] = []
            for p, identity in own.items():
                os.kill(p, signal.SIGTERM)
                result["cleanup"].append({"pid": p, "signal": "SIGTERM"})
            deadline = time.monotonic() + 10
            while time.monotonic() < deadline:
                remaining = {p: row for p, row in base.processes().items() if row["comm"] == str(executable)}
                if not remaining:
                    break
                time.sleep(0.1)
            for p in list(remaining.keys()) if 'remaining' in dir() else []:
                os.kill(p, signal.SIGKILL)
            after_processes = base.processes()
            owner_after = {p: row for p, row in after_processes.items() if row["comm"] == owner_executable}
            result["owner_preserved"] = owner_before == owner_after
            result["handler_preserved"] = before_handler == base.default_handler()
            # Best-effort residue cleanup: our fixture bundle id is unique
            # per run (nonce-bound), so any saved-state directory it left
            # behind is ours alone to remove.
            if saved_state.exists():
                import shutil
                shutil.rmtree(saved_state, ignore_errors=True)
        except BaseException as error:
            result["release_error"] = str(error)
        base.write_private(root / "result.json", json.dumps(result, sort_keys=True, indent=2).encode())
        print(json.dumps({"root": str(root), "expect": options.expect,
                         "eligible": result["eligible"],
                         "ready_window_count": result.get("ready_window_count"),
                         "after_window_count": result.get("after_window_count"),
                         "settled_window_count": result.get("settled_window_count"),
                         "duplicate_after_relaunch": result.get("duplicate_after_relaunch"),
                         "error": result.get("error")}))
    return 0 if result["eligible"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
