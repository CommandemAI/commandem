#!/usr/bin/env python3
"""Actual normal-seeded harness startup and bundle nonmutation control.

Preparation alone never launches. Root invokes this explicitly after its W0
mounted work. Only the fresh prepared Demo and its owned process group run.
"""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import selectors
import signal
import stat
import subprocess
import sys
import time


def bundle_state(bundle):
    rows = {}
    for path in [bundle, *sorted(bundle.rglob("*"))]:
        info = path.lstat()
        row = {"mode": stat.S_IMODE(info.st_mode), "type": stat.S_IFMT(info.st_mode)}
        if path.is_symlink():
            row["target"] = os.readlink(path)
        elif path.is_file():
            with path.open("rb") as source:
                row["sha256"] = hashlib.file_digest(source, "sha256").hexdigest()
        rows[str(path.relative_to(bundle))] = row
    return rows


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", required=True, type=Path)
    parser.add_argument("--root", required=True)
    parser.add_argument("--timeout", type=float, default=45)
    args = parser.parse_args()
    if not 10 <= args.timeout <= 90:
        parser.error("startup observation must be 10–90 seconds")
    os.umask(0o077)
    sys.dont_write_bytecode = True
    repo = args.repo.resolve(strict=True)
    spec = importlib.util.spec_from_file_location("startup_existing_launcher", repo / "scripts/demo_workspace_launch.py")
    launcher = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(launcher)
    root = launcher.admitted_root(args.root)
    binding = json.loads((root / "DEMO_LAUNCH.json").read_text())
    bundle = root / "application/Commandem Demo.app"
    executable = bundle / "Contents/MacOS/CommandemDemo"
    if launcher.digest(executable, launcher.APP_MAX_BYTES) != binding["app_sha256"]:
        parser.error("prepared app changed")
    output = root / "harness-startup-control"
    output.mkdir(mode=0o700)  # Exclusive: never reuse a run or its verdict.
    captures = root / "captures"  # Seeded admission requires this exact directory.
    captures.mkdir(mode=0o700)
    before = bundle_state(bundle)
    environment = launcher.environment(root, binding)
    environment.update({"COMMANDEM_LIVE_SNAPSHOT": str(captures), "COMMANDEM_SEEDED_DEMO_CAPTURE": "1",
        "COMMANDEM_SEEDED_DEMO_CAPTURE_THEME": "light", "COMMANDEM_SEEDED_DEMO_CAPTURE_PROBE": "1"})
    result = {"passed": False, "native_exit": None, "native_window_ready": False,
              "tree_refusal": False, "bundle_unchanged": False, "errors": []}
    child = None
    observed_eof = False
    cancelled = []
    previous = {kind: signal.signal(kind, lambda number, _: cancelled.append(number))
                for kind in (signal.SIGTERM, signal.SIGINT, signal.SIGHUP)}
    started = time.monotonic()
    try:
        child = subprocess.Popen([str(executable), "-commandem.appearanceMode", "light"], cwd=root,
            env=environment, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT, start_new_session=True, bufsize=0)
        with selectors.DefaultSelector() as selector, (output / "native.log").open("xb") as log:
            selector.register(child.stdout, selectors.EVENT_READ)
            observed = b""
            while time.monotonic() - started < args.timeout:
                if cancelled:
                    raise RuntimeError("startup control cancelled")
                left = max(0, args.timeout - (time.monotonic() - started))
                if not selector.select(min(.2, left)):
                    continue
                block = os.read(child.stdout.fileno(), 65536)
                if not block:
                    observed_eof = True
                    break
                log.write(block); log.flush(); observed += block
                if len(observed) > 5 * 1024 * 1024:
                    raise RuntimeError("startup output exceeded finite budget")
                result["tree_refusal"] = b"seeded demo tree ownership or symlink refused" in observed
                if result["tree_refusal"]:
                    continue  # Drain EOF so the refusal's natural exit78 is retained.
                if b"external ready state=" in observed and b"onscreen=true" in observed:
                    result["native_window_ready"] = True
                    break
            else:
                result["errors"].append("actual startup/readiness deadline expired")
    except (OSError, RuntimeError, subprocess.SubprocessError) as error:
        result["errors"].append(str(error))
    finally:
        if child is not None:
            # EOF may be the actual admission refusal's natural exit. Wait it
            # first; never signal a process group after its child was reaped.
            if observed_eof:
                try:
                    result["native_exit"] = child.wait(timeout=3)
                except subprocess.TimeoutExpired:
                    result["errors"].append("startup EOF without direct-child exit")
            if result["native_exit"] is None:
                # The still-unreaped child reserves its owned group while the
                # readiness-only control ends this explicitly launched app.
                for kind in (signal.SIGTERM, signal.SIGKILL):
                    try:
                        os.killpg(child.pid, kind)
                    except ProcessLookupError:
                        pass
                    except OSError as error:
                        result["errors"].append(f"owned startup signal {kind}: errno={error.errno} {error}")
                try:
                    result["native_exit"] = child.wait(timeout=3)
                except subprocess.TimeoutExpired:
                    result["errors"].append("owned app closure unverified")
            if child.stdout is not None:
                child.stdout.close()
        for kind, handler in previous.items():
            signal.signal(kind, handler)
        after = bundle_state(bundle)
        result["bundle_unchanged"] = before == after
        result["changed_bundle_entries"] = [key for key in sorted(set(before) | set(after)) if before.get(key) != after.get(key)]
        if not result["bundle_unchanged"]:
            result["errors"].append("prepared bundle changed during harness startup")
        if result["tree_refusal"]:
            result["errors"].append("actual seeded tree admission rejected the harness alias")
        if not result["native_window_ready"]:
            result["errors"].append("actual readiness-only native window was not reached")
        result["passed"] = not result["errors"]
        result["wall_seconds"] = time.monotonic() - started
        for name, value in [("bundle-before.json", before), ("bundle-after.json", after), ("RESULT.json", result)]:
            with (output / name).open("x") as stream:
                os.chmod(stream.name, 0o600)
                json.dump(value, stream, indent=2); stream.write("\n")
    print(json.dumps(result), flush=True)
    return 0 if result["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
