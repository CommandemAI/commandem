#!/usr/bin/env python3
"""Prove the frozen assignment schedule is balanced (design.md's "assignment
validator proves equal arm/scenario/position counts" acceptance evidence).

Exits 0 and prints the counts on success; exits 1 and lists every violation
on failure. Run after any change to assignment.py or scenarios.json.

Usage: scripts/receipt_study/validate_assignment.py [--assignment PATH]
"""
import argparse
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from assignment import validate  # noqa: E402

DEFAULT_ASSIGNMENT = Path(__file__).resolve().parents[2] / "docs" / "receipt-study" / "assignment.json"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--assignment", type=Path, default=DEFAULT_ASSIGNMENT)
    args = ap.parse_args()

    assignment = json.loads(args.assignment.read_text())
    ok, report = validate(assignment)

    print("main participants: %d" % report["n_main_participants"])
    print("expected count per (scenario, arm) and (position, arm) cell: %d"
          % report["expected_count_per_cell"])
    print()
    print("scenario x arm counts:")
    for sid, counts in report["scenario_by_arm_counts"].items():
        print("  %-24s %s" % (sid, counts))
    print("position x arm counts:")
    for pos, counts in report["position_by_arm_counts"].items():
        print("  position %d       %s" % (pos, counts))

    if ok:
        print("\nOK: assignment is balanced.")
        return 0
    print("\nFAILED: %d violation(s):" % len(report["errors"]))
    for e in report["errors"]:
        print("  - %s" % e)
    return 1


if __name__ == "__main__":
    sys.exit(main())
