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
  IOS_SNAPSHOT_BREAK    planted control: screen name to render empty (must fail);
                        "chat_format" renders the chat bubble as plain Text (must fail)
  IOS_SNAPSHOT_ONLY     "chat_format": run only the chat bubble formatting case

App Store mode (`--store`, `make ios-store-screenshots`): Midnight (dark) only,
five scenes, one folder per App Store Connect size class under <out>/<set>/NN-scene.png
(default out ios/.store-screenshots). Nothing is uploaded; the owner uploads by hand.
Sizes were checked offline against the simulator device list (see STORE_SETS):
  iphone-6.9  iPhone 16 Pro Max        1320x2868
  iphone-6.5  iPhone 11 Pro Max        1242x2688  (device created locally if absent)
  ipad-13     iPad Pro 13-inch (M4)    2064x2752
`--verify-only` skips the simulator and only checks an existing <out>.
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
           "bots", "project", "project_plan", "project_queue", "project_review", "project_diff"]
SCHEMES = ["dark", "light"]
POLL = 0.2
STORE_SCENES = ["needs_you", "chats", "fleet", "bridge", "project"]
STORE_SETS = [
    {"set": "iphone-6.9", "device": "iPhone 16 Pro Max", "size": (1320, 2868)},
    {"set": "iphone-6.5", "device": "iPhone 11 Pro Max", "size": (1242, 2688)},
    {"set": "ipad-13", "device": "iPad Pro 13-inch (M4)", "size": (2064, 2752)},
]


def png_size(path: Path) -> tuple[int, int] | None:
    head = path.read_bytes()[:24] if path.is_file() else b""
    if len(head) < 24 or head[:8] != b"\x89PNG\r\n\x1a\n":
        return None
    return int.from_bytes(head[16:20], "big"), int.from_bytes(head[20:24], "big")


def verify_store(out: Path, sets=None) -> list[str]:
    """Problems with a store output tree: a missing scene or a wrong pixel size."""
    out = Path(out)
    problems = []
    for st in (sets or STORE_SETS):
        for i, scene in enumerate(STORE_SCENES, 1):
            f = out / st["set"] / f"{i:02d}-{scene}.png"
            size = png_size(f)
            if size is None:
                problems.append(f"{st['set']}: missing scene {scene} ({f.name})")
            elif size != st["size"]:
                problems.append(f"{st['set']}: {scene} is {size[0]}x{size[1]}, need {st['size'][0]}x{st['size'][1]}")
    return problems


def ensure_device(name: str, runtime: str) -> None:
    """Create a simulator for `name` on `runtime` if none exists (headless, no UI)."""
    try:
        find_device(name, runtime)
        return
    except SystemExit:
        pass
    types = json.loads(run(["xcrun", "simctl", "list", "-j", "devicetypes"]))["devicetypes"]
    tid = next((t["identifier"] for t in types if t["name"] == name), None)
    rts = json.loads(run(["xcrun", "simctl", "list", "-j", "runtimes", "available"]))["runtimes"]
    rid = next((r["identifier"] for r in rts if r["name"].replace(" ", "") == runtime.replace(" ", "")), None)
    if not tid or not rid:
        raise SystemExit(f"commandem: cannot create simulator '{name}' on '{runtime}'")
    run(["xcrun", "simctl", "create", name, tid, rid])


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


MAX_LOAD = 100.0


def load_refusal(load: float | None = None) -> str | None:
    """Refuse to start a simulator run on a machine already over the load cap."""
    load = os.getloadavg()[0] if load is None else load
    cap = float(os.environ.get("IOS_SNAPSHOT_MAX_LOAD", MAX_LOAD))
    if load >= cap:
        return f"1-minute load {load:.0f} is at or above {cap:.0f}; not booting a simulator"
    return None


def shutdown(udid: str) -> None:
    subprocess.run(["xcrun", "simctl", "shutdown", udid], capture_output=True)


OURS: list[str] = []  # simulators this run booted, in order


def still_running(udids: list[str]) -> list[str]:
    data = json.loads(run(["xcrun", "simctl", "list", "-j", "devices"]))
    return [d["udid"] for ds in data["devices"].values() for d in ds
            if d["udid"] in udids and d["state"] in ("Booted", "Booting")]


class booted_device:
    """Boot `udid` if needed; always shut down what we booted, even on failure or kill."""

    def __init__(self, udid: str, state: str):
        self.udid, self.state, self.mine = udid, state, False

    def __enter__(self):
        refusal = load_refusal()  # re-checked before EVERY set, not only at start
        if refusal:
            raise SystemExit(f"commandem: {refusal}")
        left = still_running(OURS) if OURS else []
        if left:
            raise SystemExit(f"commandem: simulator(s) {left} booted earlier by this run are still running; "
                             "refusing to start another set")
        if self.state != "Booted":
            run(["xcrun", "simctl", "boot", self.udid])  # headless: never `open -a Simulator`
            self.mine = True
            OURS.append(self.udid)
        run(["xcrun", "simctl", "bootstatus", self.udid, "-b"])
        return self

    def __exit__(self, *exc):
        if self.mine:
            shutdown(self.udid)
        return False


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


def main(argv=None) -> int:
    argv = sys.argv[1:] if argv is None else argv
    store = "--store" in argv
    verify_only = "--verify-only" in argv
    out_arg = argv[argv.index("--out") + 1] if "--out" in argv else None
    default_out = IOS / (".store-screenshots" if store else ".snapshots")
    out = Path(out_arg or os.environ.get("IOS_SNAPSHOT_OUT", default_out)).resolve()
    if " " in str(out):
        print("commandem: IOS_SNAPSHOT_OUT must not contain spaces", file=sys.stderr)
        return 2
    if store and verify_only:
        problems = verify_store(out)
        for p in problems:
            print(f"commandem: {p}", file=sys.stderr)
        if not problems:
            print(f"ios store screenshots OK: {len(STORE_SETS) * len(STORE_SCENES)} PNGs in {out}")
        return 1 if problems else 0
    refusal = load_refusal()
    if refusal:
        print(f"commandem: {refusal}", file=sys.stderr)
        return 2
    # SIGTERM/SIGHUP become SystemExit so every `finally` (simulator shutdown) runs.
    for sig in (signal.SIGTERM, signal.SIGHUP):
        signal.signal(sig, lambda *_: sys.exit(143))
    shutil.rmtree(out, ignore_errors=True)
    out.mkdir(parents=True)
    runtime = os.environ.get("IOS_SNAPSHOT_RUNTIME", "iOS 18.2")
    pad = os.environ.get("IOS_SNAPSHOT_PAD", "iPad Pro 11-inch (M4)")
    devices = [("iphone", os.environ.get("IOS_SNAPSHOT_PHONE", "iPhone 16 Pro"))]
    if pad.lower() != "none":
        devices.append(("ipad", pad))
    broken = os.environ.get("IOS_SNAPSHOT_BREAK", "")
    sets = STORE_SETS
    if "--only" in argv:  # re-shoot one size set, e.g. --only ipad-13
        sets = [st for st in STORE_SETS if st["set"] == argv[argv.index("--only") + 1]]
        if not sets:
            print("commandem: --only needs one of " + ", ".join(st["set"] for st in STORE_SETS), file=sys.stderr)
            return 2
    if store:
        devices = [(st["set"], st["device"]) for st in sets]
        raw = out / "raw"
        raw.mkdir()
    only = os.environ.get("IOS_SNAPSHOT_ONLY", "")

    subprocess.run([str(ROOT / "scripts/ios_device.py"), "generate"], check=True)

    guard_total = {"samples": 0, "front": {}, "tripped": None}
    failed = False
    for kind, name in devices:  # strictly one device at a time
        if store:
            ensure_device(name, runtime)
        udid, state = find_device(name, runtime)
        with booted_device(udid, state):
            env = dict(os.environ, TEST_RUNNER_COMMANDEM_IOS_SNAPSHOT_DIR=str(out),
                       TEST_RUNNER_COMMANDEM_IOS_SNAPSHOT_BREAK=broken)
            if store:  # Midnight only, five scenes, files tagged by size set
                env.update(TEST_RUNNER_COMMANDEM_IOS_SNAPSHOT_DIR=str(raw),
                           TEST_RUNNER_COMMANDEM_IOS_SNAPSHOT_TAG=kind,
                           TEST_RUNNER_COMMANDEM_IOS_SNAPSHOT_SCHEMES="dark",
                           TEST_RUNNER_COMMANDEM_IOS_SNAPSHOT_SCREENS=",".join(STORE_SCENES))
            cmd = ["xcodebuild", "test", "-project", str(IOS / "Commandem.xcodeproj"),
                   "-scheme", "CommandemSnapshots", "-destination", f"id={udid}",
                   "-derivedDataPath", str(IOS / "build"), "-jobs", "2",
                   "-parallel-testing-enabled", "NO", "-maximum-concurrent-test-simulator-destinations", "1",
                   "CODE_SIGNING_ALLOWED=NO"]
            if only == "chat_format":
                cmd.append("-only-testing:CommandemSnapshotTests/IOSSnapshotTests/testChatBubbleRendersFixtureAsMarkdown")
            elif only:
                cmd.append(f"-only-testing:CommandemSnapshotTests/IOSSnapshotTests/{only}")
            log = out / f"xcodebuild-{kind}.log"
            with open(log, "w") as lf:
                proc = subprocess.Popen(cmd, stdout=lf, stderr=subprocess.STDOUT, env=env, start_new_session=True)
                guard = Guard(proc.pid)
                guard.start()
                try:
                    rc = proc.wait()
                finally:
                    if proc.poll() is None:
                        try:
                            os.killpg(proc.pid, signal.SIGKILL)
                        except ProcessLookupError:
                            pass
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

    (out / "guard.json").write_text(json.dumps(guard_total, indent=2, sort_keys=True))
    sim_front = guard_total["front"].get("Simulator", 0)
    print(f"frontmost guard: {guard_total['samples']} samples, Simulator in front {sim_front} times, "
          f"tripped: {guard_total['tripped']}, front apps: {guard_total['front']}")
    if guard_total["tripped"]:
        failed = True

    if store:
        for st in sets:
            (out / st["set"]).mkdir(exist_ok=True)
            for i, scene in enumerate(STORE_SCENES, 1):
                src = raw / f"{st['set']}-dark-{scene}.png"
                if src.is_file():
                    shutil.copyfile(src, out / st["set"] / f"{i:02d}-{scene}.png")
        problems = verify_store(out, sets)
        for p in problems:
            print(f"commandem: {p}", file=sys.stderr)
        bad = []
        for st in sets:
            mf = raw / f"manifest-{st['set']}.json"
            if mf.is_file():
                bad += [e["file"] for e in json.loads(mf.read_text()) if not e["passed"]]
        if bad:
            print(f"commandem: blank PNGs: {bad}", file=sys.stderr)
        if not (problems or bad or failed):
            print(f"ios store screenshots OK: {len(sets) * len(STORE_SCENES)} PNGs in {out}")
        return 1 if (problems or bad or failed) else 0

    screens = ["chat_format"] if only == "chat_format" else SCREENS
    expected = [f"{k}-{s}-{sc}.png" for k, _ in devices for s in SCHEMES for sc in screens]
    missing = [e for e in expected if not (out / e).is_file()]
    bad = []
    for k, _ in devices:
        mf = out / f"manifest-{k}.json"
        if mf.is_file() and not only:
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
