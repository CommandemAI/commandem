#!/usr/bin/env python3
"""By-name diff of `commandem man --json` against gallery/reference-cli.json.

TestSiteReferenceCLIContract compares the two as ORDERED lists, so a single
inserted verb reads as a wall of mismatches. This prints what actually
differs: verbs added, removed, changed per field, and whether the order alone
differs. It never writes a file. Fix a pin by regenerating in `man --json`
order, then confirm with this script (expect "identical") and review each
summary and group by hand; do not silently regenerate.

Usage: scripts/cli-pin-diff.py [path-to-commandem-binary]
Without an argument it runs `go run ./cmd/commandem` from the repo root.
"""
import json
import os
import subprocess
import sys

root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
pin_path = os.path.join(root, "gallery", "reference-cli.json")
cmd = [sys.argv[1]] if len(sys.argv) > 1 else ["go", "run", "./cmd/commandem"]
env = dict(os.environ)
home = os.path.join(os.environ.get("TMPDIR", "/tmp"), "cli-pin-diff-home")
os.makedirs(home, exist_ok=True)
env["HOME"] = env["COMMANDEM_HOME"] = home
run = subprocess.run(cmd + ["man", "--json"], cwd=root, env=env, capture_output=True, text=True)
if run.returncode != 0:
    sys.exit("cli-pin-diff: man --json failed: " + run.stderr.strip())
live, pin = json.loads(run.stdout), json.load(open(pin_path))

def by_name(doc):
    return {v["name"]: v for v in doc.get("verbs", [])}

lv, pv = by_name(live), by_name(pin)
problems = 0
for name in sorted(set(lv) - set(pv)):
    print(f"ADDED   {name}: {lv[name].get('short', '')}")
    problems += 1
for name in sorted(set(pv) - set(lv)):
    print(f"REMOVED {name}")
    problems += 1
for name in sorted(set(lv) & set(pv)):
    for key in sorted(set(lv[name]) | set(pv[name])):
        if lv[name].get(key) != pv[name].get(key):
            print(f"CHANGED {name}.{key}:\n  pin:  {pv[name].get(key)!r}\n  live: {lv[name].get(key)!r}")
            problems += 1
for key in sorted((set(live) | set(pin)) - {"verbs"}):
    if live.get(key) != pin.get(key):
        print(f"CHANGED top-level {key}: pin {pin.get(key)!r} live {live.get(key)!r}")
        problems += 1
if problems == 0 and list(lv) != list(pv):
    print("ORDER differs only: regenerate in `man --json` order")
    problems += 1
if problems == 0:
    print("identical")
sys.exit(1 if problems else 0)
