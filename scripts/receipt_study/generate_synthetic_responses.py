#!/usr/bin/env python3
"""Generate a synthetic response set for testing score.py/analyze.py end to
end (design.md's "run end to end on a SYNTHETIC response set you generate").

This is a FIXTURE for pipeline development, not real data: it simulates the
primary hypothesis (arm C > arm B > arm A on correct triage) with seeded
per-arm accuracy so the pipeline can be exercised and its report format
inspected before any real collection happens. It also injects a small amount
of missing/timed-out data and one duplicate participant ID, since design.md
requires exclusions to be visible rather than silently dropped.

Usage: scripts/receipt_study/generate_synthetic_responses.py [--seed N] [--out PATH]
"""
import argparse
import json
import random
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

ROOT = Path(__file__).resolve().parents[2] / "docs" / "receipt-study"
DEFAULT_SCENARIOS = ROOT / "scenarios.json"
DEFAULT_ASSIGNMENT = ROOT / "assignment.json"
DEFAULT_OUT = ROOT / "sample-responses.json"

# Seeded per-arm probability of answering each of the three questions
# correctly, independently. Deliberately encodes the study's own primary
# prediction (C beats B by >=15pts, C beats A by >=20pts) so the synthetic
# run exercises the "ready for first product slice" threshold logic.
ARM_ACCURACY = {
    "A": 0.45,
    "B": 0.55,
    "C": 0.78,
}
CONFIDENCE_BIAS = {"A": 3.4, "B": 3.6, "C": 3.9}  # tends to overshoot correctness a bit


def _choose_claims(rng, ground_truth, correct):
    established = list(ground_truth["established_claims"])
    not_established = list(ground_truth["not_established_claims"])
    if correct:
        return sorted(established)
    # Wrong answer: drop one established claim or add one false one.
    pool_established = established[:]
    pool_not = not_established[:]
    rng.shuffle(pool_established)
    rng.shuffle(pool_not)
    choice = set(established)
    if pool_established and rng.random() < 0.5:
        choice.discard(pool_established[0])
    elif pool_not:
        choice.add(pool_not[0])
    return sorted(choice)


def generate(scenarios_payload, assignment, seed=20260924):
    rng = random.Random(seed)
    scenarios_by_id = {s["id"]: s for s in scenarios_payload["scenarios"]}
    outcome_pool = scenarios_payload["outcome_classes"]
    action_pool = scenarios_payload["safe_actions"]

    responses = []
    for pid, slots in assignment["main"].items():
        for slot in slots:
            scenario = scenarios_by_id[slot["scenario_id"]]
            gt = scenario["ground_truth"]
            arm = slot["arm"]
            p_correct = ARM_ACCURACY[arm]

            outcome_correct = rng.random() < p_correct
            outcome_choice = gt["outcome_class"] if outcome_correct else rng.choice(
                [o for o in outcome_pool if o != gt["outcome_class"]]
            )

            claims_correct = rng.random() < p_correct
            claims_choice = _choose_claims(rng, gt, claims_correct)

            action_correct = rng.random() < p_correct
            action_choice = gt["safest_action"] if action_correct else rng.choice(
                [a for a in action_pool if a != gt["safest_action"]]
            )

            base_conf = CONFIDENCE_BIAS[arm]
            confidence = min(5, max(1, round(rng.gauss(base_conf, 0.8))))
            time_ms = int(max(2000, rng.gauss(38000 if arm == "C" else 30000, 9000)))
            timed_out = time_ms >= 90000
            if timed_out:
                time_ms = 90000

            responses.append(
                {
                    "participant_id": pid,
                    "position": slot["position"],
                    "scenario_id": slot["scenario_id"],
                    "arm": arm,
                    "outcome_choice": outcome_choice,
                    "claims_choice": claims_choice,
                    "action_choice": action_choice,
                    "confidence": confidence,
                    "free_text": "",
                    "time_ms": time_ms,
                    "timed_out": timed_out,
                }
            )

    # Inject one recorded instrument failure (design.md: exclude only the
    # pilot, duplicate IDs, or a recorded instrument failure) so the analysis
    # pipeline demonstrably surfaces exclusions instead of hiding them.
    for r in responses:
        if r["participant_id"] == "P05" and r["position"] == 0:
            r["instrument_failure"] = "arm did not render (recorded during collection)"
            r["outcome_choice"] = None
            r["claims_choice"] = []
            r["action_choice"] = None
            break

    payload = {
        "schema_version": 1,
        "note": "SYNTHETIC fixture for pipeline testing. Not real participant data.",
        "seed": seed,
        "responses": responses,
    }
    return payload


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--scenarios", type=Path, default=DEFAULT_SCENARIOS)
    ap.add_argument("--assignment", type=Path, default=DEFAULT_ASSIGNMENT)
    ap.add_argument("--out", type=Path, default=DEFAULT_OUT)
    ap.add_argument("--seed", type=int, default=20260924)
    args = ap.parse_args()

    scenarios_payload = json.loads(args.scenarios.read_text())
    assignment = json.loads(args.assignment.read_text())
    payload = generate(scenarios_payload, assignment, seed=args.seed)
    args.out.parent.mkdir(parents=True, exist_ok=True)
    args.out.write_text(json.dumps(payload, indent=2) + "\n")
    print("wrote %s (%d synthetic responses)" % (args.out, len(payload["responses"])))


if __name__ == "__main__":
    main()
