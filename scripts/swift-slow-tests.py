#!/usr/bin/env python3
"""Flag Swift tests over the slow-test budget (roadmap 1305.49, Swift half).

Reads one or more `swift test` logs, finds each
`Test Case '-[Module.Class method]' passed|failed (N seconds)` line, and prints
every test over the budget (10 s; COMMANDEM_SLOW_SWIFT_TEST_SECONDS overrides)
to stderr. With --log-dir it appends each one to swift-test-slow.jsonl for the
weekly list. Waivers share scripts/slow-test-waivers.txt
("<Module.Class> <testMethod> # reason"). It never fails: exit 0 always,
so it can run after a suite without changing the suite's result.

Usage: swift-slow-tests.py [--log-dir DIR] LOG...
"""
import argparse
import datetime as dt
import json
import os
from pathlib import Path
import re
import sys

DEFAULT_SECONDS = 10.0
CASE = re.compile(r"Test Case '-\[(\S+) (\S+)\]' (passed|failed) \((\d+(?:\.\d+)?) seconds\)")


def budget():
    try:
        value = float(os.environ.get("COMMANDEM_SLOW_SWIFT_TEST_SECONDS", ""))
        return value if value > 0 else DEFAULT_SECONDS
    except ValueError:
        return DEFAULT_SECONDS


def waivers():
    default = Path(__file__).resolve().parent / "slow-test-waivers.txt"
    path = Path(os.environ.get("COMMANDEM_SLOW_TEST_WAIVERS") or default)
    out = {}
    try:
        lines = path.read_text(encoding="utf-8").splitlines()
    except OSError:
        return out
    for line in lines:
        body, _, reason = line.partition("#")
        fields = body.split()
        if len(fields) == 2:
            out[(fields[0], fields[1])] = reason.strip()
    return out


def main(argv):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--log-dir")
    parser.add_argument("logs", nargs="+")
    args = parser.parse_args(argv)
    limit, waived = budget(), waivers()
    found = []
    for name in args.logs:
        try:
            text = Path(name).read_text(encoding="utf-8", errors="replace")
        except OSError as error:
            print(f"swift-slow-tests: cannot read {name}: {error}", file=sys.stderr)
            continue
        for m in CASE.finditer(text):
            seconds = float(m.group(4))
            if seconds > limit:
                found.append((m.group(1), m.group(2), m.group(3), seconds))
    stamp = dt.datetime.now(dt.timezone.utc).isoformat()
    for cls, method, outcome, seconds in found:
        reason = waived.get((cls, method))
        if reason is None:
            print(f"swift-test: SLOW (over {limit:g}s budget): {cls} {method} {seconds:.1f}s "
                  "(add a waiver line to scripts/slow-test-waivers.txt if it must stay slow)", file=sys.stderr)
        else:
            print(f"swift-test: waived: {cls} {method} {seconds:.1f}s ({reason})", file=sys.stderr)
        if args.log_dir:
            try:
                Path(args.log_dir).mkdir(parents=True, exist_ok=True)
                with (Path(args.log_dir) / "swift-test-slow.jsonl").open("a", encoding="utf-8") as stream:
                    stream.write(json.dumps({"class": cls, "test": method, "outcome": outcome, "seconds": seconds,
                                             "budget": limit, "waived": reason is not None, "time": stamp}) + "\n")
            except OSError as error:
                print(f"swift-slow-tests: could not append the slow list: {error}", file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
