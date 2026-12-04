#!/usr/bin/env python3
"""Flaky-test ledger over per-test `go test -json` results (Mission m-e0a9666c).

usage: flaky-ledger.py [options] <dir-or-file.test.jsonl>...

Reads the *.test.jsonl files the nightly keeps (COMMANDEM_GO_TEST_JSON_OUT).
The commit is the file name's first dot-separated part (<sha>.<rand>.test.jsonl).
Per (commit, package, test) it classifies:

  flaky             both failed and passed on the same commit
  failed            failed and never passed on that commit (a real failure)
  passed-on-retry   with --rerun: a failure that passed when re-run once at -p 1
  quarantined       failed, listed in the quarantine file, entry not expired
  quarantine-expired  failed, quarantine entry past its expiry (counts as red)

None of these is green. Output is one line per test, `state package test
sha=<9>`, then a summary line. Server results ride in the same files; there is
no separate server line yet (owner decision 2026-12-03).

Exit: 0 nothing to report, 1 any failed or quarantine-expired, 2 bad input
(including a quarantine entry without a valid expiry date), 3 only flaky,
passed-on-retry or quarantined states.

Options: --quarantine FILE   {"entries":[{"package","test","expires":"YYYY-MM-DD","reason"}]}
         --today YYYY-MM-DD  clock override (tests)
         --sha PREFIX        only this commit
         --rerun --repo DIR  re-run each failed test once (COMMANDEM_FLAKY_GO or go)
         --max-rerun N       cap on re-runs (default 20); the rest stay failed
         --json              emit {"ledger": [...], "summary": {...}}
"""
import argparse
import datetime
import json
import os
import subprocess
import sys


def load_quarantine(path, today):
    if not path:
        return {}
    try:
        with open(path) as f:
            data = json.load(f)
        entries = data["entries"]
    except (OSError, ValueError, KeyError, TypeError) as e:
        print("flaky-ledger: cannot read quarantine file %s: %s" % (path, e), file=sys.stderr)
        raise SystemExit(2)
    out = {}
    for e in entries:
        try:
            expires = datetime.date.fromisoformat(e["expires"])
            out[(e["package"], e["test"])] = expires
        except (KeyError, ValueError, TypeError):
            print("flaky-ledger: quarantine entry needs package, test and an expires date (YYYY-MM-DD): %r" % (e,),
                  file=sys.stderr)
            raise SystemExit(2)
    return out


def collect(paths, sha_prefix):
    files = []
    for p in paths:
        if os.path.isdir(p):
            files += sorted(os.path.join(p, n) for n in os.listdir(p) if n.endswith(".test.jsonl"))
        else:
            files.append(p)
    seen = {}  # (sha, package, test) -> {"pass": n, "fail": n}
    for path in files:
        sha = os.path.basename(path).split(".")[0]
        if sha_prefix and not sha.startswith(sha_prefix):
            continue
        try:
            stream = open(path, encoding="utf-8", errors="replace")
        except OSError:
            continue
        with stream:
            for raw in stream:
                try:
                    ev = json.loads(raw)
                except ValueError:
                    continue
                test, action = ev.get("Test"), ev.get("Action")
                if not test or action not in ("pass", "fail"):
                    continue
                c = seen.setdefault((sha, ev.get("Package", ""), test), {"pass": 0, "fail": 0})
                c[action] += 1
    return seen


def retry(go, repo, package, test):
    top = test.split("/")[0]
    try:
        r = subprocess.run([go, "test", "-p", "1", "-count=1", "-run", "^%s$" % top, package],
                           cwd=repo, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=1800)
    except (OSError, subprocess.TimeoutExpired):
        return False
    return r.returncode == 0


def main(argv):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("paths", nargs="+")
    ap.add_argument("--quarantine")
    ap.add_argument("--today")
    ap.add_argument("--sha")
    ap.add_argument("--rerun", action="store_true")
    ap.add_argument("--repo", default=".")
    ap.add_argument("--max-rerun", type=int, default=20)
    ap.add_argument("--json", action="store_true")
    a = ap.parse_args(argv)
    today = datetime.date.fromisoformat(a.today) if a.today else datetime.date.today()
    quarantine = load_quarantine(a.quarantine, today)
    seen = collect(a.paths, a.sha)
    go = os.environ.get("COMMANDEM_FLAKY_GO", "go")
    rows, reruns = [], 0
    for (sha, package, test), c in sorted(seen.items()):
        if c["fail"] == 0:
            continue
        if c["pass"] > 0:
            state = "flaky"
        else:
            state = "failed"
            q = quarantine.get((package, test))
            if q is not None:
                state = "quarantined" if today <= q else "quarantine-expired"
            elif a.rerun and reruns < a.max_rerun:
                reruns += 1
                if retry(go, a.repo, package, test):
                    state = "passed-on-retry"
        rows.append({"state": state, "package": package, "test": test, "sha": sha,
                     "pass": c["pass"], "fail": c["fail"]})
    counts = {}
    for r in rows:
        counts[r["state"]] = counts.get(r["state"], 0) + 1
    red = counts.get("failed", 0) + counts.get("quarantine-expired", 0)
    if a.json:
        print(json.dumps({"ledger": rows, "summary": counts}))
    else:
        for r in rows:
            print("flaky-ledger: %s %s %s sha=%s pass=%d fail=%d" %
                  (r["state"], r["package"], r["test"], r["sha"][:9], r["pass"], r["fail"]))
        print("flaky-ledger: summary %s" % (", ".join("%s=%d" % kv for kv in sorted(counts.items())) or "clean"))
    if red:
        return 1
    return 3 if rows else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
