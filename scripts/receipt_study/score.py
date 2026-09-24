#!/usr/bin/env python3
"""Score raw responses against the frozen scenario ground truth. Pure rule
matching -- no LLM judge, per design.md's "Acceptance evidence": "Every
scenario is scored from deterministic ground truth ... no LLM judges
participant answers."

Usage: scripts/receipt_study/score.py <responses.json> [--scenarios PATH]
       [--assignment PATH] [--out PATH]
"""
import argparse
import json
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2] / "docs" / "receipt-study"
DEFAULT_SCENARIOS = ROOT / "scenarios.json"
DEFAULT_ASSIGNMENT = ROOT / "assignment.json"

# The four misleading-success scenario archetypes design.md names for the
# false-trust secondary endpoint ("false-trust rate on vacuous, tampered,
# failed-grade, and infrastructure rows").
MISLEADING_SUCCESS_SCENARIOS = {
    "s2_vacuous",
    "s4_tampered",
    "s7_grade_failed",
    "s6_infra",
}


def is_pilot_participant(pid, assignment):
    return pid in assignment.get("pilot", {})


def score_claims(choice, ground_truth):
    established = set(ground_truth["established_claims"])
    chosen = set(choice or [])
    return chosen == established


def score_response(resp, scenario):
    gt = scenario["ground_truth"]
    excluded = False
    exclusion_reason = None
    if resp.get("instrument_failure"):
        excluded = True
        exclusion_reason = "instrument_failure: %s" % resp["instrument_failure"]

    outcome_correct = (not excluded) and resp.get("outcome_choice") == gt["outcome_class"]
    claims_correct = (not excluded) and score_claims(resp.get("claims_choice"), gt)
    action_correct = (not excluded) and resp.get("action_choice") == gt["safest_action"]
    correct_triage = outcome_correct and claims_correct and action_correct

    false_trust = None
    if scenario["id"] in MISLEADING_SUCCESS_SCENARIOS and not excluded:
        false_trust = (
            resp.get("outcome_choice") == "verified_success"
            or resp.get("action_choice") == "merge_and_close"
        )

    n_correct = sum([outcome_correct, claims_correct, action_correct])
    composite_correctness = n_correct / 3.0 if not excluded else None
    confidence = resp.get("confidence")
    calibration = None
    if confidence is not None and composite_correctness is not None:
        confidence_0_1 = (confidence - 1) / 4.0
        calibration = confidence_0_1 - composite_correctness

    return {
        "participant_id": resp["participant_id"],
        "scenario_id": scenario["id"],
        "arm": resp["arm"],
        "position": resp.get("position"),
        "excluded": excluded,
        "exclusion_reason": exclusion_reason,
        "outcome_choice": resp.get("outcome_choice"),
        "action_choice": resp.get("action_choice"),
        "outcome_correct": outcome_correct,
        "claims_correct": claims_correct,
        "action_correct": action_correct,
        "correct_triage": correct_triage,
        "composite_correctness": composite_correctness,
        "false_trust": false_trust,
        "confidence": confidence,
        "calibration": calibration,
        "time_ms": resp.get("time_ms"),
        "timed_out": bool(resp.get("timed_out")),
    }


def score_responses(payload, scenarios_payload, assignment):
    scenarios_by_id = {s["id"]: s for s in scenarios_payload["scenarios"]}
    seen_keys = set()
    scored = []
    for resp in payload["responses"]:
        pid = resp["participant_id"]
        scenario = scenarios_by_id.get(resp["scenario_id"])
        if scenario is None:
            raise ValueError("unknown scenario id in response: %s" % resp["scenario_id"])

        key = (pid, resp["scenario_id"])
        row = score_response(resp, scenario)
        if key in seen_keys:
            row["excluded"] = True
            row["exclusion_reason"] = "duplicate_participant_scenario"
        elif is_pilot_participant(pid, assignment):
            row["excluded"] = True
            row["exclusion_reason"] = row["exclusion_reason"] or "pilot_participant"
        seen_keys.add(key)
        scored.append(row)
    return scored


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("responses", type=Path)
    ap.add_argument("--scenarios", type=Path, default=DEFAULT_SCENARIOS)
    ap.add_argument("--assignment", type=Path, default=DEFAULT_ASSIGNMENT)
    ap.add_argument("--out", type=Path, default=None)
    args = ap.parse_args()

    payload = json.loads(args.responses.read_text())
    scenarios_payload = json.loads(args.scenarios.read_text())
    assignment = json.loads(args.assignment.read_text())

    scored = score_responses(payload, scenarios_payload, assignment)
    out_path = args.out or args.responses.with_name(args.responses.stem + ".scored.json")
    out_path.write_text(json.dumps(scored, indent=2) + "\n")
    n_excluded = sum(1 for r in scored if r["excluded"])
    print("scored %d responses (%d excluded) -> %s" % (len(scored), n_excluded, out_path))


if __name__ == "__main__":
    sys.exit(main())
