#!/usr/bin/env python3
"""Write docs/receipt-study/assignment.json (main 18-participant schedule +
3-person pilot). See assignment.py for the balanced Latin-square construction.

Usage: scripts/receipt_study/build_assignment.py [--scenarios PATH] [--out PATH]
"""
import argparse
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from assignment import build_assignment  # noqa: E402

ROOT = Path(__file__).resolve().parents[2] / "docs" / "receipt-study"
DEFAULT_SCENARIOS = ROOT / "scenarios.json"
DEFAULT_OUT = ROOT / "assignment.json"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--scenarios", type=Path, default=DEFAULT_SCENARIOS)
    ap.add_argument("--out", type=Path, default=DEFAULT_OUT)
    args = ap.parse_args()

    scenarios_payload = json.loads(args.scenarios.read_text())
    scenario_ids = [sc["id"] for sc in scenarios_payload["scenarios"]]
    assignment = build_assignment(scenario_ids)
    args.out.parent.mkdir(parents=True, exist_ok=True)
    args.out.write_text(json.dumps(assignment, indent=2) + "\n")
    print(
        "wrote %s (%d main participants, %d pilot)"
        % (args.out, len(assignment["main"]), len(assignment["pilot"]))
    )


if __name__ == "__main__":
    main()
