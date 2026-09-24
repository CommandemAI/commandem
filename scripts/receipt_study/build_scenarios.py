#!/usr/bin/env python3
"""Build docs/receipt-study/scenarios.json from the frozen scenario_data.

Each scenario entry gets its rendered A/B/C arm HTML (render.render_all_arms)
and the three frozen source hashes design.md requires per scenario --
"the source artifact, receipt, and verifier hashes" (render.source_hashes).

Usage: scripts/receipt_study/build_scenarios.py [--out PATH]
"""
import argparse
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from render import render_all_arms, source_hashes  # noqa: E402
from scenario_data import build_scenarios, OUTCOME_CLASSES, SAFE_ACTIONS  # noqa: E402

DEFAULT_OUT = Path(__file__).resolve().parents[2] / "docs" / "receipt-study" / "scenarios.json"


def build(out_path=DEFAULT_OUT):
    scenarios = build_scenarios()
    out = []
    seen_ids = set()
    for sc in scenarios:
        if sc["id"] in seen_ids:
            raise ValueError("duplicate scenario id: %s" % sc["id"])
        seen_ids.add(sc["id"])
        rendered_arms = render_all_arms(sc["run_data"])
        hashes = source_hashes(sc["artifact_files"], rendered_arms["C"])
        entry = {
            "id": sc["id"],
            "label": sc["label"],
            "run_data": sc["run_data"],
            "ground_truth": sc["ground_truth"],
            "artifact_files": sc["artifact_files"],
            # Top-level alias for hashes["artifact_sha256"]: the sha256 over
            # this scenario's bundled (non-verifier) artifact files, named
            # to match the mission-527 task spec's literal field name.
            "source_sha256": hashes["artifact_sha256"],
            # The full frozen triad design-526 requires per scenario --
            # "the source artifact, receipt, and verifier hashes."
            "source_hashes": hashes,
            "rendered_arms": rendered_arms,
        }
        out.append(entry)
    if len(out) != 9:
        raise ValueError("expected exactly 9 scenarios, got %d" % len(out))
    payload = {
        "schema_version": 1,
        "outcome_classes": OUTCOME_CLASSES,
        "safe_actions": SAFE_ACTIONS,
        "scenarios": out,
    }
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(payload, indent=2, sort_keys=False) + "\n")
    return payload


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", type=Path, default=DEFAULT_OUT)
    args = ap.parse_args()
    payload = build(args.out)
    print("wrote %s (%d scenarios)" % (args.out, len(payload["scenarios"])))


if __name__ == "__main__":
    main()
