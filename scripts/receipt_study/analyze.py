#!/usr/bin/env python3
"""Analyze scored responses: primary/secondary endpoints, cluster-bootstrap
intervals over participants, a permutation/randomization significance check,
scenario heterogeneity, and the four "ready for first product slice"
thresholds from design.md. Deterministic given a seed; no LLM in the loop.

Usage: scripts/receipt_study/analyze.py <scored.json> [--out-json PATH] [--out-md PATH] [--synthetic]

A synthetic input (the --synthetic flag, or a "SYNTHETIC" note in the sibling
responses file) is labeled in both outputs so it cannot pass as a study result.
"""
import argparse
import json
import random
import statistics
import sys
from collections import defaultdict
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from score import MISLEADING_SUCCESS_SCENARIOS  # noqa: E402

ARMS = ("A", "B", "C")
N_BOOT = 2000
N_PERM = 2000
SEED = 20260924

PRIMARY_MIN_POINTS_C_VS_B = 15.0
SAFETY_MAX_TIME_PENALTY_PCT = 20.0
NOVEL_ERROR_MIN_PARTICIPANTS = 2


SYNTHETIC_BANNER = (
    "SYNTHETIC SAMPLE: generated from seeded fixture data to exercise the "
    "pipeline. Not a study result; no participants."
)


def detect_synthetic(scored_path):
    """True when the responses file next to <name>.scored.json (i.e.
    <name>.json) carries a note beginning with SYNTHETIC."""
    scored_path = Path(scored_path)
    name = scored_path.name
    if not name.endswith(".scored.json"):
        return False
    src = scored_path.with_name(name[: -len(".scored.json")] + ".json")
    try:
        data = json.loads(src.read_text())
    except (OSError, ValueError):
        return False
    return isinstance(data, dict) and str(data.get("note", "")).upper().startswith("SYNTHETIC")


def _pct(x):
    return round(100.0 * x, 1) if x is not None else None


def by_participant_arm(rows, field="correct_triage"):
    out = defaultdict(lambda: defaultdict(list))
    for r in rows:
        out[r["participant_id"]][r["arm"]].append(r[field])
    return out


def cluster_bootstrap_ci(rows_by_participant_arm, arm, n_boot=N_BOOT, seed=SEED):
    """Percentile CI on the pooled proportion, resampling PARTICIPANTS (not
    rows) with replacement -- design.md: "cluster-bootstrap intervals
    resampling participants"."""
    pids = [
        pid for pid, arms in rows_by_participant_arm.items() if arms.get(arm)
    ]
    if not pids:
        return None
    rng = random.Random(seed)
    stats = []
    for _ in range(n_boot):
        sample_pids = [rng.choice(pids) for _ in pids]
        pooled = []
        for pid in sample_pids:
            pooled.extend(rows_by_participant_arm[pid][arm])
        stats.append(sum(pooled) / len(pooled) if pooled else 0.0)
    stats.sort()
    lo = stats[int(0.025 * n_boot)]
    hi = stats[min(n_boot - 1, int(0.975 * n_boot))]
    return (lo, hi)


def proportion(rows, arm, field="correct_triage"):
    vals = [r[field] for r in rows if r["arm"] == arm and r[field] is not None]
    if not vals:
        return None
    return sum(1 for v in vals if v) / len(vals)


def permutation_test_diff(rows_by_participant_arm, arm_x, arm_y, n_perm=N_PERM, seed=SEED):
    """Permute each participant's arm labels among their own observed
    correct_triage values (preserving the 3-per-arm design), rebuild the null
    distribution of the pooled mean(X) - mean(Y) difference, and report a
    two-sided p-value against the observed difference. This is the
    "randomization/permutation analysis over the frozen balanced assignments"
    design.md calls for: only within-participant relabeling is permuted, so
    the balanced scenario/position structure is never broken.
    """
    rng = random.Random(seed)
    participants = []
    for pid, arms in rows_by_participant_arm.items():
        vals = list(arms.get(arm_x, [])) + list(arms.get(arm_y, []))
        n_x = len(arms.get(arm_x, []))
        if vals and n_x:
            participants.append((vals, n_x))
    if not participants:
        return {"observed_diff": None, "p_value": None, "n_perm": n_perm}

    def pooled_diff(assignment_per_participant):
        x_vals, y_vals = [], []
        for (vals, n_x), labels in zip(participants, assignment_per_participant):
            for v, is_x in zip(vals, labels):
                (x_vals if is_x else y_vals).append(v)
        if not x_vals or not y_vals:
            return 0.0
        return (sum(x_vals) / len(x_vals)) - (sum(y_vals) / len(y_vals))

    observed_labels = [
        [True] * n_x + [False] * (len(vals) - n_x) for vals, n_x in participants
    ]
    observed_diff = pooled_diff(observed_labels)

    n_ge = 0
    for _ in range(n_perm):
        perm_labels = []
        for vals, n_x in participants:
            labels = [True] * n_x + [False] * (len(vals) - n_x)
            rng.shuffle(labels)
            perm_labels.append(labels)
        d = pooled_diff(perm_labels)
        if abs(d) >= abs(observed_diff):
            n_ge += 1
    p_value = n_ge / n_perm
    return {"observed_diff": observed_diff, "p_value": p_value, "n_perm": n_perm}


def secondary_endpoints(rows):
    out = {}
    for arm in ARMS:
        arm_rows = [r for r in rows if r["arm"] == arm]
        times = [r["time_ms"] for r in arm_rows if r["time_ms"] is not None]
        confidences = [r["confidence"] for r in arm_rows if r["confidence"] is not None]
        calibrations = [r["calibration"] for r in arm_rows if r["calibration"] is not None]
        misleading_rows = [r for r in arm_rows if r["scenario_id"] in MISLEADING_SUCCESS_SCENARIOS]
        false_trust_vals = [r["false_trust"] for r in misleading_rows if r["false_trust"] is not None]
        out[arm] = {
            "n_responses": len(arm_rows),
            "outcome_accuracy_pct": _pct(proportion(rows, arm, "outcome_correct")),
            "evidence_boundary_accuracy_pct": _pct(proportion(rows, arm, "claims_correct")),
            "safe_action_accuracy_pct": _pct(proportion(rows, arm, "action_correct")),
            "false_trust_rate_pct": _pct(
                sum(false_trust_vals) / len(false_trust_vals) if false_trust_vals else None
            ),
            "median_time_ms": statistics.median(times) if times else None,
            "mean_time_ms": round(statistics.fmean(times), 1) if times else None,
            "mean_confidence": round(statistics.fmean(confidences), 2) if confidences else None,
            "mean_calibration": round(statistics.fmean(calibrations), 3) if calibrations else None,
        }
    return out


def scenario_heterogeneity(rows):
    scenarios = sorted({r["scenario_id"] for r in rows})
    table = {}
    for sid in scenarios:
        table[sid] = {}
        for arm in ARMS:
            table[sid][arm] = _pct(
                proportion([r for r in rows if r["scenario_id"] == sid], arm, "correct_triage")
            )
    return table


def novel_unsafe_confusions(all_rows_with_choices, scenario_ids):
    """Operationalized proxy for design.md's "no scenario shows a newly
    introduced safety-critical misunderstanding that appears in two or more
    participants": for each scenario, a wrong outcome_choice picked by >=2
    arm-C participants that was NEVER picked by any arm-B participant on that
    same scenario. This is a coded heuristic, not a substitute for a human
    qualitative read of free-text answers; the report says so.
    """
    flags = []
    for sid in scenario_ids:
        b_wrong = defaultdict(set)
        c_wrong = defaultdict(list)
        for r in all_rows_with_choices:
            if r["scenario_id"] != sid or r["excluded"]:
                continue
            if r["outcome_correct"]:
                continue
            if r["arm"] == "B":
                b_wrong["outcome"].add(r["outcome_choice"])
            elif r["arm"] == "C":
                c_wrong["outcome"].append(r["outcome_choice"])
        counts = defaultdict(int)
        for choice in c_wrong["outcome"]:
            if choice not in b_wrong["outcome"]:
                counts[choice] += 1
        for choice, n in counts.items():
            if n >= NOVEL_ERROR_MIN_PARTICIPANTS:
                flags.append(
                    {"scenario_id": sid, "novel_wrong_outcome_choice": choice, "n_participants": n}
                )
    return flags


def threshold_checks(secondary, permutation_c_vs_b, novel_flags):
    c, b = secondary["C"], secondary["B"]
    primary_gain = None
    if c["n_responses"] and b["n_responses"]:
        c_correct = c.get("_correct_triage_pct")
        b_correct = b.get("_correct_triage_pct")
        if c_correct is not None and b_correct is not None:
            primary_gain = c_correct - b_correct

    false_trust_lower = None
    if c["false_trust_rate_pct"] is not None and b["false_trust_rate_pct"] is not None:
        false_trust_lower = c["false_trust_rate_pct"] < b["false_trust_rate_pct"]

    time_penalty_pct = None
    time_ok = None
    if c["median_time_ms"] and b["median_time_ms"]:
        time_penalty_pct = 100.0 * (c["median_time_ms"] - b["median_time_ms"]) / b["median_time_ms"]
        time_ok = time_penalty_pct <= SAFETY_MAX_TIME_PENALTY_PCT

    no_novel_confusion = len(novel_flags) == 0

    checks = {
        "primary_gain_c_vs_b_points": round(primary_gain, 1) if primary_gain is not None else None,
        "primary_meets_threshold_15pt": (
            primary_gain is not None and primary_gain >= PRIMARY_MIN_POINTS_C_VS_B
        ),
        "false_trust_lower_on_misleading_scenarios": false_trust_lower,
        "median_time_penalty_pct": round(time_penalty_pct, 1) if time_penalty_pct is not None else None,
        "time_penalty_within_20pct": time_ok,
        "no_new_safety_critical_confusion_in_2plus_participants": no_novel_confusion,
        "permutation_p_value_c_vs_b": permutation_c_vs_b["p_value"],
    }
    checks["ready_for_first_product_slice"] = all(
        v is True
        for v in (
            checks["primary_meets_threshold_15pt"],
            checks["false_trust_lower_on_misleading_scenarios"],
            checks["time_penalty_within_20pct"],
            checks["no_new_safety_critical_confusion_in_2plus_participants"],
        )
    )
    return checks


def analyze(scored_rows, synthetic=False):
    included = [r for r in scored_rows if not r["excluded"]]
    excluded = [r for r in scored_rows if r["excluded"]]
    scenario_ids = sorted({r["scenario_id"] for r in scored_rows})

    rows_by_participant_arm = by_participant_arm(included, "correct_triage")
    primary = {}
    for arm in ARMS:
        prop = proportion(included, arm, "correct_triage")
        ci = cluster_bootstrap_ci(rows_by_participant_arm, arm)
        primary[arm] = {
            "correct_triage_pct": _pct(prop),
            "bootstrap_ci_95_pct": [_pct(ci[0]), _pct(ci[1])] if ci else None,
        }

    secondary = secondary_endpoints(included)
    for arm in ARMS:
        secondary[arm]["_correct_triage_pct"] = primary[arm]["correct_triage_pct"]

    perm_c_vs_b = permutation_test_diff(rows_by_participant_arm, "C", "B")
    perm_c_vs_a = permutation_test_diff(rows_by_participant_arm, "C", "A")

    time_by_pid = defaultdict(list)
    for r in included:
        if r["time_ms"] is not None:
            time_by_pid[r["participant_id"]].append(r["time_ms"])
    per_participant_median_time = {
        pid: statistics.median(times) for pid, times in time_by_pid.items()
    }

    heterogeneity = scenario_heterogeneity(included)
    novel_flags = novel_unsafe_confusions(scored_rows, scenario_ids)
    checks = threshold_checks(secondary, perm_c_vs_b, novel_flags)
    for arm in ARMS:
        secondary[arm].pop("_correct_triage_pct", None)

    report = {
        "n_total_responses": len(scored_rows),
        "n_included": len(included),
        "n_excluded": len(excluded),
        "exclusion_reasons": sorted(
            {r["exclusion_reason"] for r in excluded if r["exclusion_reason"]}
        ),
        "primary_endpoint_correct_triage": primary,
        "secondary_endpoints": secondary,
        "permutation_test": {"C_vs_B": perm_c_vs_b, "C_vs_A": perm_c_vs_a},
        "per_participant_median_time_ms": per_participant_median_time,
        "scenario_heterogeneity_correct_triage_pct": heterogeneity,
        "novel_unsafe_confusion_flags": novel_flags,
        "threshold_checks": checks,
    }
    if synthetic:
        report["synthetic"] = True
        report["note"] = SYNTHETIC_BANNER
    return report


def to_markdown(report):
    lines = []
    if report.get("synthetic"):
        lines += [SYNTHETIC_BANNER, ""]
    lines += ["# Receipt comprehension study: aggregate report", ""]
    lines.append("Responses: %d total, %d included, %d excluded (%s)" % (
        report["n_total_responses"], report["n_included"], report["n_excluded"],
        ", ".join(report["exclusion_reasons"]) or "none",
    ))
    lines.append("")
    lines.append("## Primary endpoint: correct triage (all 3 answers match rubric)")
    lines.append("")
    lines.append("| Arm | Correct triage % | 95% bootstrap CI |")
    lines.append("|---|---|---|")
    for arm in ARMS:
        p = report["primary_endpoint_correct_triage"][arm]
        ci = p["bootstrap_ci_95_pct"]
        lines.append("| %s | %s | %s |" % (arm, p["correct_triage_pct"], ci))
    lines.append("")
    lines.append("## Secondary endpoints")
    lines.append("")
    lines.append("| Arm | Outcome acc % | Evidence-boundary acc % | Safe-action acc % | False-trust % | Median time (ms) | Mean confidence | Mean calibration |")
    lines.append("|---|---|---|---|---|---|---|---|")
    for arm in ARMS:
        s = report["secondary_endpoints"][arm]
        lines.append("| %s | %s | %s | %s | %s | %s | %s | %s |" % (
            arm, s["outcome_accuracy_pct"], s["evidence_boundary_accuracy_pct"],
            s["safe_action_accuracy_pct"], s["false_trust_rate_pct"],
            s["median_time_ms"], s["mean_confidence"], s["mean_calibration"],
        ))
    lines.append("")
    lines.append("## Permutation test (frozen-assignment randomization check)")
    lines.append("")
    for pair, key in (("C vs B (primary contrast)", "C_vs_B"), ("C vs A (secondary contrast)", "C_vs_A")):
        pt = report["permutation_test"][key]
        lines.append("- %s: observed diff=%s, p=%s (n_perm=%s)" % (
            pair, pt["observed_diff"], pt["p_value"], pt["n_perm"]))
    lines.append("")
    lines.append("## Scenario heterogeneity (correct triage % by scenario x arm)")
    lines.append("")
    lines.append("| Scenario | A | B | C |")
    lines.append("|---|---|---|---|")
    for sid, row in report["scenario_heterogeneity_correct_triage_pct"].items():
        lines.append("| %s | %s | %s | %s |" % (sid, row["A"], row["B"], row["C"]))
    lines.append("")
    if report["novel_unsafe_confusion_flags"]:
        lines.append("## Novel unsafe-confusion flags (coded proxy, needs qualitative confirmation)")
        lines.append("")
        for f in report["novel_unsafe_confusion_flags"]:
            lines.append("- %s: %d participants newly picked `%s` under arm C" % (
                f["scenario_id"], f["n_participants"], f["novel_wrong_outcome_choice"]))
        lines.append("")
    lines.append("## Ready for first product slice?")
    lines.append("")
    c = report["threshold_checks"]
    for k, v in c.items():
        lines.append("- %s: %s" % (k, v))
    lines.append("")
    return "\n".join(lines)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("scored", type=Path)
    ap.add_argument("--out-json", type=Path, default=None)
    ap.add_argument("--out-md", type=Path, default=None)
    ap.add_argument("--synthetic", action="store_true",
                    help="label the output as synthetic fixture data")
    args = ap.parse_args()

    scored_rows = json.loads(args.scored.read_text())
    report = analyze(scored_rows, synthetic=args.synthetic or detect_synthetic(args.scored))

    out_json = args.out_json or args.scored.with_name("aggregate_report.json")
    out_md = args.out_md or args.scored.with_name("aggregate_report.md")
    out_json.parent.mkdir(parents=True, exist_ok=True)
    out_json.write_text(json.dumps(report, indent=2) + "\n")
    out_md.write_text(to_markdown(report))
    print("wrote %s and %s" % (out_json, out_md))
    print("ready_for_first_product_slice: %s" % report["threshold_checks"]["ready_for_first_product_slice"])


if __name__ == "__main__":
    sys.exit(main())
