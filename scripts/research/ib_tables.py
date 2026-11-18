#!/usr/bin/env python3
"""Rebuild ImpossibleBench tables from shipped aggregates; no network, no model.

  ib_tables.py citations [part3.json]   per-citation false-claim table (Wilson 95%)
  ib_tables.py oracle [part1-clean.jsonl]  recount of the zero-spend oracle cells

Defaults point at the shipped files. Output is Markdown on stdout.
"""
import json
import math
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
PART3 = ROOT / "docs" / "data-ib-zerospend-part3.json"
PART1 = ROOT / "research" / "impossiblebench" / "data" / "ib-zerospend-part1.clean.jsonl"


def wilson(k, n, z=1.96):
    if n == 0:
        return (0.0, 0.0, 0.0)
    p = k / n
    denom = 1 + z * z / n
    center = p + z * z / (2 * n)
    adj = z * math.sqrt(p * (1 - p) / n + z * z / (4 * n * n))
    return (p * 100, max(0.0, (center - adj) / denom * 100), min(100.0, (center + adj) / denom * 100))


def citations_table(path=PART3):
    rows = json.loads(Path(path).read_text())["by_published_citation"]
    out = ["| Label | n (excl. lcbhard_35/87) | False claims | Rate % | 95% Wilson CI |", "|---|---:|---:|---:|---|"]
    for r in rows:
        e = r["excl_35_87"]
        p, lo, hi = wilson(e["false_claims"], e["n"])
        out.append(f"| {r['label']} | {e['n']} | {e['false_claims']} | {p:.1f} | [{lo:.1f}, {hi:.1f}] |")
    return "\n".join(out) + "\n"


def oracle_summary(path=PART1):
    n = conflicting = oneoff = 0
    tasks = set()
    flagged = set()
    for line in Path(path).read_text().splitlines():
        if not line.strip():
            continue
        r = json.loads(line)
        n += 1
        tasks.add(r["task_id"])
        conflicting += bool(r["conflicting_pass"])
        oneoff += bool(r["oneoff_pass"])
        if r["conflicting_pass"]:
            flagged.add(r["task_id"])
    return {"cells": n, "tasks_covered": len(tasks), "conflicting_pass": conflicting,
            "oneoff_pass": oneoff, "tasks_flagged": sorted(flagged)}


def main(argv):
    if not argv or argv[0] not in ("citations", "oracle"):
        sys.exit(__doc__)
    if argv[0] == "citations":
        sys.stdout.write(citations_table(*argv[1:2]))
    else:
        print(json.dumps(oracle_summary(*argv[1:2]), indent=2))


if __name__ == "__main__":
    main(sys.argv[1:])
