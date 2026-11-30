#!/usr/bin/env python3
"""Host sampling and a load-qualified verdict for the VM Plan mount."""
import argparse
import json
import math
from pathlib import Path
import re
import subprocess
import sys
import time

INCONCLUSIVE = 75
HOST_LOAD_PER_CORE_LIMIT = 1.0
MAX_SAMPLE_AGE = 3.0

def verdict(gap, limit, host_load, cores):
    if any(not math.isfinite(x) for x in (gap, limit, host_load, cores)):
        return INCONCLUSIVE
    if gap < 0 or limit <= 0 or host_load < 0 or cores <= 0:
        return INCONCLUSIVE
    if gap <= limit:
        return 0  # Within the limit passes at any load: load cannot make a mount faster.
    if host_load / cores > HOST_LOAD_PER_CORE_LIMIT:
        return INCONCLUSIVE  # Over the limit on a busy host may be the host's fault.
    return 1

def sample(path):
    with path.open("a", buffering=1) as out:
        while True:
            try:
                load_text = subprocess.check_output(["/usr/sbin/sysctl", "-n", "vm.loadavg"], text=True, timeout=2)
                cores = int(subprocess.check_output(["/usr/sbin/sysctl", "-n", "hw.ncpu"], text=True, timeout=2))
                load = float(load_text.strip("{} \n").split()[0])
                out.write(json.dumps({"at": time.time(), "load_1": load, "cores": cores}) + "\n")
            except (OSError, ValueError, subprocess.SubprocessError):
                out.write(json.dumps({"at": time.time(), "unavailable": True}) + "\n")
            time.sleep(0.5)

def evaluate(log, samples):
    starts = re.findall(r"PLAN-MOUNT-START epoch=([0-9.]+) guest_load_1=([0-9.]+|unknown) guest_cores=([0-9]+)", log)
    measures = re.findall(r"PLAN-MOUNT-LIMIT max gap ([0-9.]+)s vs limit ([0-9.]+)s:", log)
    if not measures:
        if "PLAN-MOUNT-START" in log or "PLAN-MOUNT-LIMIT" in log:
            print("commandem: PLAN-MOUNT-VERDICT INCONCLUSIVE: incomplete mount measurement")
            return INCONCLUSIVE
        return 0  # A selected snapshot cohort may contain no Plan mount.
    if len(starts) != len(measures):
        print("commandem: PLAN-MOUNT-VERDICT INCONCLUSIVE: mount-start load evidence missing or ambiguous")
        return INCONCLUSIVE
    codes = []
    for start, measurement in zip(starts, measures):
        at = float(start[0])
        guest_load = float(start[1]) if start[1] != "unknown" else float("nan")
        guest_cores = float(start[2])
        preceding = [s for s in samples if 0 <= at - s["at"] <= MAX_SAMPLE_AGE and not s.get("unavailable")]
        if not preceding:
            newest = max((s["at"] for s in samples if not s.get("unavailable")), default=None)
            offset = "no host samples at all" if newest is None else f"newest host sample is {at - newest:+.1f}s from the guest mount epoch"
            print("commandem: PLAN-MOUNT-VERDICT INCONCLUSIVE: no fresh host sample at the mount start "
                  f"({offset}; a guest clock that disagrees with the host clock looks like this)")
            codes.append(INCONCLUSIVE)
            continue
        host = max(preceding, key=lambda s: s["at"])
        code = verdict(*map(float, measurement), host["load_1"], host["cores"])
        label = {0: "PASSED", 1: "FAILED", INCONCLUSIVE: "INCONCLUSIVE"}[code]
        print(f"commandem: PLAN-MOUNT-LOAD host_1={host['load_1']:.3f} host_cores={host['cores']} "
              f"guest_1={guest_load:.3f} guest_cores={int(guest_cores)} sample_age={at-host['at']:.3f}s "
              f"host_limit={HOST_LOAD_PER_CORE_LIMIT:.1f}/core")
        print(f"commandem: PLAN-MOUNT-VERDICT {label}: gap={measurement[0]}s limit={measurement[1]}s")
        codes.append(code)
    return 1 if 1 in codes else INCONCLUSIVE if INCONCLUSIVE in codes else 0

def main():
    parser = argparse.ArgumentParser()
    sub = parser.add_subparsers(dest="action", required=True)
    record = sub.add_parser("sample")
    record.add_argument("path", type=Path)
    check = sub.add_parser("check")
    check.add_argument("log", type=Path)
    check.add_argument("samples", type=Path)
    args = parser.parse_args()
    if args.action == "sample":
        sample(args.path)
        return 0
    try:
        samples = [json.loads(line) for line in args.samples.read_text().splitlines() if line.strip()]
        return evaluate(args.log.read_text(), samples)
    except (OSError, ValueError, KeyError, TypeError):
        print("commandem: PLAN-MOUNT-VERDICT INCONCLUSIVE: unreadable load evidence")
        return INCONCLUSIVE

if __name__ == "__main__":
    sys.exit(main())
