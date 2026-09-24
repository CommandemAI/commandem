"""Balanced Latin-square participant schedule (design.md, "Participants and
assignment"): every scenario appears equally often in every arm, and every
arm appears equally often in each ordinal (presentation) position, across the
18-participant main study. No participant repeats a scenario.

Construction (closed form, proven balanced below and re-checked by `validate`):

Scenarios are 0-indexed s = 0..8. For participant p = 0..17:
  j     = p % 3          (arm-rotation offset, 0..2)
  shift = p % 9          (presentation-order cyclic shift, 0..8)
  order(p)[k]  = (k + shift) % 9                       for position k = 0..8
  arm_index(p, s) = (s % 3 + j) % 3                    mapped 0/1/2 -> A/B/C

Why it balances (see docs/receipt-study/README.md for the full proof sketch):
  - For fixed scenario s, arm_index depends only on j; as p ranges 0..17, j
    cycles 0,1,2 six times each, and arm_index is a bijection of j for fixed
    s, so each scenario lands in each arm exactly 6 times over 18 participants.
  - For fixed position k, the scenario shown is s=(k+shift)%9, so the arm
    shown is ((k+shift) % 3 + j) % 3 = (k + shift + j) % 3 (since 9 is a
    multiple of 3). shift=p%9 and j=p%3 satisfy shift%3 == j, so
    (shift+j) % 3 == (2*j) % 3, which is a bijection of j -- uniform over the
    18 participants (6 each) -- so arm-at-position is uniform too.
  - Each participant sees 3 distinct scenarios per arm: for fixed j, s%3
    cycles 0,1,2 three times over s=0..8, and arm_index is a bijection of
    s%3, so exactly 3 scenarios map to each arm.

The pilot schedule reuses the identical per-participant formula on three
participant indices outside the main 18 (100, 101, 102) so pilot sessions
exercise every question/arm/timer path; pilot balance across each other is
not required since pilot observations are excluded from the confirmatory
analysis (design.md, "Participants and assignment").
"""
from scenario_data import build_scenarios

ARM_LABELS = ("A", "B", "C")
NUM_SCENARIOS = 9
NUM_MAIN_PARTICIPANTS = 18
PILOT_PARTICIPANT_INDICES = (100, 101, 102)


def _participant_schedule(p, scenario_ids):
    if len(scenario_ids) != NUM_SCENARIOS:
        raise ValueError("expected %d scenario ids" % NUM_SCENARIOS)
    j = p % 3
    shift = p % 9
    order = [(k + shift) % NUM_SCENARIOS for k in range(NUM_SCENARIOS)]
    slots = []
    for position, scenario_index in enumerate(order):
        arm_index = (scenario_index % 3 + j) % 3
        slots.append(
            {
                "position": position,
                "scenario_id": scenario_ids[scenario_index],
                "arm": ARM_LABELS[arm_index],
            }
        )
    return slots


def build_assignment(scenario_ids=None):
    if scenario_ids is None:
        scenario_ids = [sc["id"] for sc in build_scenarios()]
    main = {
        "P%02d" % (p + 1): _participant_schedule(p, scenario_ids)
        for p in range(NUM_MAIN_PARTICIPANTS)
    }
    pilot = {
        "PILOT%d" % (i + 1): _participant_schedule(p, scenario_ids)
        for i, p in enumerate(PILOT_PARTICIPANT_INDICES)
    }
    return {
        "schema_version": 1,
        "scenario_ids": scenario_ids,
        "arms": list(ARM_LABELS),
        "main": main,
        "pilot": pilot,
    }


def validate(assignment):
    """Return (ok, report) checking the balance properties design.md requires
    for the MAIN schedule only (pilot is exempt by design)."""
    scenario_ids = assignment["scenario_ids"]
    main = assignment["main"]
    errors = []
    counts_scenario_arm = {sid: {a: 0 for a in ARM_LABELS} for sid in scenario_ids}
    counts_position_arm = {k: {a: 0 for a in ARM_LABELS} for k in range(NUM_SCENARIOS)}

    for pid, slots in main.items():
        seen = set()
        arm_count = {a: 0 for a in ARM_LABELS}
        if len(slots) != NUM_SCENARIOS:
            errors.append("%s: expected %d slots, got %d" % (pid, NUM_SCENARIOS, len(slots)))
            continue
        for slot in slots:
            sid = slot["scenario_id"]
            arm = slot["arm"]
            pos = slot["position"]
            if sid in seen:
                errors.append("%s: repeats scenario %s" % (pid, sid))
            seen.add(sid)
            counts_scenario_arm[sid][arm] += 1
            counts_position_arm[pos][arm] += 1
            arm_count[arm] += 1
        for a in ARM_LABELS:
            if arm_count[a] != NUM_SCENARIOS // 3:
                errors.append(
                    "%s: arm %s appears %d times, expected %d"
                    % (pid, a, arm_count[a], NUM_SCENARIOS // 3)
                )

    n_participants = len(main)
    expected_per_cell = n_participants // 3
    for sid, counts in counts_scenario_arm.items():
        for a, c in counts.items():
            if c != expected_per_cell:
                errors.append(
                    "scenario %s x arm %s: count %d, expected %d" % (sid, a, c, expected_per_cell)
                )
    for pos, counts in counts_position_arm.items():
        for a, c in counts.items():
            if c != expected_per_cell:
                errors.append(
                    "position %d x arm %s: count %d, expected %d" % (pos, a, c, expected_per_cell)
                )

    report = {
        "n_main_participants": n_participants,
        "expected_count_per_cell": expected_per_cell,
        "scenario_by_arm_counts": counts_scenario_arm,
        "position_by_arm_counts": counts_position_arm,
        "errors": errors,
    }
    return (len(errors) == 0, report)
