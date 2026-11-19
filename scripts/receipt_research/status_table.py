#!/usr/bin/env python3
"""Tally docs/receipt-research-matrix.csv by status and by surface.

The 330-cell index (30 faults x 11 surfaces) is shipped; this rebuilds the
status counts quoted in docs/receipt-research-status.md. No binary, no model.
Usage: status_table.py [matrix.csv]
"""
import csv
from collections import Counter
from pathlib import Path
import sys

DEFAULT = Path(__file__).resolve().parents[2] / "docs" / "receipt-research-matrix.csv"


def tally(path=DEFAULT):
    with open(path, newline="") as f:
        rows = list(csv.DictReader(f))
    return len(rows), Counter(r["status"] for r in rows)


def render(path=DEFAULT):
    total, counts = tally(path)
    out = ["| Status | Cells |", "|---|---:|"]
    for status, n in sorted(counts.items(), key=lambda kv: (-kv[1], kv[0])):
        out.append(f"| {status} | {n} |")
    out.append(f"| total | {total} |")
    return "\n".join(out) + "\n"


if __name__ == "__main__":
    sys.stdout.write(render(*sys.argv[1:2]))
