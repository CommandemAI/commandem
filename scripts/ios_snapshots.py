#!/usr/bin/env python3
"""`make ios-snapshots`: render the iOS app's main screens from demo data to PNGs.

Runs the CommandemSnapshotTests bundle (ios/SnapshotTests) in a HEADLESS
simulator: devices are booted with `simctl boot` only, Simulator.app is never
opened, and a frontmost-app guard polls `lsappinfo front` every 0.2 s for the
whole run. If Simulator, or any process descended from this run, comes to the
front, the run is killed and the target fails. The guard's sample count and
front-app tally are printed and saved to <out>/guard.json.

Output: ios/.snapshots/*.png plus manifest-<device>.json (per-PNG pixel floors,
checked inside the test) and guard.json. The target fails when a PNG is
missing, blank by the floors, or the guard tripped.

Environment:
  IOS_SNAPSHOT_OUT      output dir (default ios/.snapshots; no spaces)
  IOS_SNAPSHOT_RUNTIME  simulator runtime prefix (default "iOS 18.2")
  IOS_SNAPSHOT_PHONE    phone device name (default "iPhone 16 Pro")
  IOS_SNAPSHOT_PAD      iPad device name (default "iPad Pro 11-inch (M4)"); "none" skips it
  IOS_SNAPSHOT_BREAK    planted control: screen name to render empty (must fail)
"""
from __future__ import annotations

import json
import os
import re
import shutil
import signal
import subprocess
import sys
import threading
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
IOS = ROOT / "ios"
SCREENS = ["needs_you", "chats", "fleet", "bridge",
           "project", "project_plan", "project_queue", "project_review", "project_diff"]
SCHEMES = ["dark", "light"]
POLL = 0.2


def run(cmd, **kw):
    return subprocess.run(cmd, check=True, text=True, capture_output=True, **kw).stdout


def find_device(name: str, runtime: str) -> tuple[str, str]:
    data = json.loads(run(["xcrun", "simctl", "list", "-j", "devices", "available"]))
    for rt, devices in data["devices"].items():
        label = rt.rsplit(".", 1)[-1].replace("-", " ")  # "iOS 18-2" -> "iOS 18 2"
        if not label.replace(" ", "").startswith(runtime.replace(" ", "").replace(".", "")):
            continue
        for d in devices:
            if d["name"] == name:
                return d["udid"], d["state"]
    raise SystemExit(f"commandem: no available simulator '{name}' on runtime '{runtime}'")


def descendants(pid: int) -> set[int]:
    out = subprocess.run(["ps", "-A", "-o", "pid=,ppid="], capture_output=True, text=True).stdout
    kids: dict[int, list[int]] = {}
    for line in out.splitlines():
        a, b = line.split()
        kids.setdefault(int(b), []).append(int(a))
    seen, todo = set(), [pid]
    while todo:
        for k in kids.get(todo.pop(), []):
            if k not in seen:
                seen.add(k)
                todo.append(k)
    return seen


class Guard(threading.Thread):
    """Poll the frontmost app; kill the run if Simulator or a run descendant fronts."""

    def __init__(self, root_pid: int):
        super().__init__(daemon=True)
        self.root_pid = root_pid
        self.stop = threading.Event()
        self.samples = 0
        self.front: dict[str, int] = {}
        self.tripped: str | None = None

    def run(self):
        while not self.stop.is_set():
            asn = subprocess.run(["lsappinfo", "front"], capture_output=True, text=True).stdout.strip()
            info = subprocess.run(["lsappinfo", "info", "-only", "name", "-only", "pid", asn],
                                  capture_output=True, text=True).stdout if asn else ""
            name = (re.search(r'"LSDisplayName"="([^"]*)"', info) or re.search(r'"([^"]+)" ASN', info) or [None, "?"])[1]
            m = re.search(r'"pid"=(\d+)', info) or re.search(r"pid = (\d+)", info)
            pid = int(m.group(1)) if m else -1
            self.samples += 1
            self.front[name] = self.front.get(name, 0) + 1
            if name == "Simulator" or pid in descendants(self.root_pid):
                self.tripped = f"{name} (pid {pid}) came to the front"
                try:
                    os.killpg(self.root_pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
                return
            self.stop.wait(POLL)


def main() -> int:
    out = Path(os.environ.get("IOS_SNAPSHOT_OUT", IOS / ".snapshots")).resolve()
    if " " in str(out):
        print("commandem: IOS_SNAPSHOT_OUT must not contain spaces", file=sys.stderr)
        return 2
    shutil.rmtree(out, ignore_errors=True)
    out.mkdir(parents=True)
    runtime = os.environ.get("IOS_SNAPSHOT_RUNTIME", "iOS 18.2")
    pad = os.environ.get("IOS_SNAPSHOT_PAD", "iPad Pro 11-inch (M4)")
    devices = [("iphone", os.environ.get("IOS_SNAPSHOT_PHONE", "iPhone 16 Pro"))]
    if pad.lower() != "none":
        devices.append(("ipad", pad))
    broken = os.environ.get("IOS_SNAPSHOT_BREAK", "")

    subprocess.run([str(ROOT / "scripts/ios_device.py"), "generate"], check=True)

    booted: list[str] = []
    guard_total = {"samples": 0, "front": {}, "tripped": None}
    failed = False
    try:
        for kind, name in devices:
            udid, state = find_device(name, runtime)
            if state != "Booted":
                run(["xcrun", "simctl", "boot", udid])  # headless: never `open -a Simulator`
                booted.append(udid)
            run(["xcrun", "simctl", "bootstatus", udid, "-b"])
            env = dict(os.environ, TEST_RUNNER_COMMANDEM_IOS_SNAPSHOT_DIR=str(out),
                       TEST_RUNNER_COMMANDEM_IOS_SNAPSHOT_BREAK=broken)
            cmd = ["xcodebuild", "test", "-project", str(IOS / "Commandem.xcodeproj"),
                   "-scheme", "CommandemSnapshots", "-destination", f"id={udid}",
                   "-derivedDataPath", str(IOS / "build"), "-jobs", "2",
                   "-parallel-testing-enabled", "NO", "CODE_SIGNING_ALLOWED=NO"]
            log = out / f"xcodebuild-{kind}.log"
            with open(log, "w") as lf:
                proc = subprocess.Popen(cmd, stdout=lf, stderr=subprocess.STDOUT, env=env, start_new_session=True)
                guard = Guard(proc.pid)
                guard.start()
                rc = proc.wait()
                guard.stop.set()
                guard.join()
            guard_total["samples"] += guard.samples
            for k, v in guard.front.items():
                guard_total["front"][k] = guard_total["front"].get(k, 0) + v
            guard_total["tripped"] = guard_total["tripped"] or guard.tripped
            print(f"{kind} ({name}): xcodebuild exit {rc}; log {log}")
            if rc != 0:
                failed = True
                tail = [l for l in log.read_text(errors="replace").splitlines() if "error:" in l or "looks blank" in l]
                print("\n".join(tail[:20]))
    finally:
        for udid in booted:
            subprocess.run(["xcrun", "simctl", "shutdown", udid], capture_output=True)

    (out / "guard.json").write_text(json.dumps(guard_total, indent=2, sort_keys=True))
    sim_front = guard_total["front"].get("Simulator", 0)
    print(f"frontmost guard: {guard_total['samples']} samples, Simulator in front {sim_front} times, "
          f"tripped: {guard_total['tripped']}, front apps: {guard_total['front']}")
    if guard_total["tripped"]:
        failed = True

    expected = [f"{k}-{s}-{sc}.png" for k, _ in devices for s in SCHEMES for sc in SCREENS]
    missing = [e for e in expected if not (out / e).is_file()]
    bad = []
    for k, _ in devices:
        mf = out / f"manifest-{k}.json"
        if mf.is_file():
            bad += [e["file"] for e in json.loads(mf.read_text()) if not e["passed"]]
    if missing:
        failed = True
        print(f"commandem: missing PNGs: {missing}", file=sys.stderr)
    if bad:
        failed = True
        print(f"commandem: blank PNGs: {bad}", file=sys.stderr)
    if not failed:
        print(f"ios-snapshots OK: {len(expected)} PNGs in {out}")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
