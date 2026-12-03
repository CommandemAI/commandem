#!/usr/bin/env python3
"""Per-surface scored record for the UI audit (Mission m-10ee9e67, task t-734fa095).

Two verbs:

  ui_audit_scores.py migrate CSV OUT.md   turn the provisional CSV into scores.md
  ui_audit_scores.py validate [SCORES.md] [--against INVENTORY.csv]

`validate` defaults to the orchestration audit folder
(<support>/orchestration/ui-audit-2026-12-02/scores.md, where <support> is
COMMANDEM_SUPPORT_DIR or ~/Library/Application Support/commandem) and, when no
--against is given, to the surface-scores.csv beside it. It exits 0 only when
the file is well formed and covers every inventoried surface.

The file is a markdown table under a schema stamp. Each row has a status:

  scored       every field is real evidence: usefulness 1 to 5, a rationale of
               its own, concrete errors and polish findings, and a timing that
               is a harness record (value, unit, run_id, machine, source=harness).
  provisional  anything still waiting for evidence. Placeholder text is allowed
               ONLY here, so a placeholder can never read as scored.

Fail-closed: a newer schema, a missing or duplicate row, an unknown status, a
score outside 1 to 5, an empty or boilerplate rationale, a placeholder in a
scored row, or a malformed timing is an error. Tests:
  python3 -m unittest scripts.test_ui_audit_scores
"""
import csv
import os
import re
import sys
from pathlib import Path

SCHEMA = 1
STAMP = f"<!-- ui-audit-scores schema={SCHEMA} -->"
STAMP_RE = re.compile(r"^<!-- ui-audit-scores schema=(\d+) -->$")
COLUMNS = ["Platform", "Surface", "Status", "Usefulness", "Rationale", "Errors", "Polish", "Timing"]
STATUSES = ("scored", "provisional")
PLATFORMS = ("Mac", "iOS", "Android", "Web")

# Text that stands in for evidence. Fine in a provisional row, never in a scored one.
PLACEHOLDER_ERRORS = ("runtime validation pending",)
PLACEHOLDER_POLISH = ("check normal, empty and error states where applicable",)
BOILERPLATE_RATIONALES = frozenset(s.lower() for s in (
    "Supports a frequent navigation, diagnosis or project-management task",
    "Useful for setup, occasional inspection or customization",
    "Common navigation, supervision or project detail",
    "Common supervision, project detail or access control",
    "Frequent navigation, inspection or consolidated action",
    "Core paired workflow or first-use action",
    "Core paired workflow or recovery",
    "Primary workspace or action needed to unblock work",
    "Optional shortcut or diagnostic",
    "Convenience entry point",
))
EMPTYISH = {"", "-", "n/a", "na", "none", "tbd", "todo", "pending", "unknown", "?"}
# A timing counts ONLY when a harness run recorded it: value, unit, the run id and
# the machine, measured from start to the surface's readiness signal. A hand-typed
# value never counts. Mac offscreen snapshots on the host qualify; iOS, Android and
# web stay provisional until their own harness runs record timings.
MEASURED = re.compile(r"^(\d+(?:\.\d+)?) (ms|s) \{run_id=(\S+); machine=(\S+); source=harness\}$")
NONE_TIMING = re.compile(r"^none: \S.*$")
TIMING_SHAPE = "'N ms|s {run_id=ID; machine=NAME; source=harness}' or 'none: reason'"
MIN_RATIONALE = 20


class Row(dict):
    pass


def default_path():
    support = os.environ.get("COMMANDEM_SUPPORT_DIR") or str(Path.home() / "Library/Application Support/commandem")
    return Path(support) / "orchestration/ui-audit-2026-12-02/scores.md"


def esc(s):
    return s.replace("|", "\\|").replace("\n", " ").strip()


def split_row(line):
    cells, cur, i = [], [], 0
    body = line.strip()
    if body.startswith("|"):
        body = body[1:]
    if body.endswith("|") and not body.endswith("\\|"):
        body = body[:-1]
    while i < len(body):
        c = body[i]
        if c == "\\" and i + 1 < len(body) and body[i + 1] == "|":
            cur.append("|"); i += 2; continue
        if c == "|":
            cells.append("".join(cur).strip()); cur = []; i += 1; continue
        cur.append(c); i += 1
    cells.append("".join(cur).strip())
    return cells


def read_inventory(path):
    with open(path, newline="") as fh:
        return [(r["platform"].strip(), r["surface"].strip()) for r in csv.DictReader(fh)]


def timing_from_csv(text):
    t = text.strip()
    m = re.search(r"max main-thread gap (\d+(\.\d+)?) s", t)
    if m and t.lower().startswith("historical fixture"):
        # The 0.587 s value has no run id or machine on record, so it cannot count.
        return (f"none: historical value without run id (max main-thread gap {m.group(1)} s on a historical "
                "Tart VM fixture run with 1,522 fixture rows; inventory.md, Existing evidence)")
    if t.lower() in ("no surface timing verified", ""):
        return "none: no surface timing verified"
    return "none: " + t.lower()


def migrate(csv_path, out_path):
    """CSV to scores.md. Every row is provisional: the CSV holds source-based
    judgments and placeholders, not runtime evidence. Plan keeps its measured
    historical timing with its source, still under a provisional status."""
    with open(csv_path, newline="") as fh:
        rows = list(csv.DictReader(fh))
    lines = [STAMP, "", "# UI audit per-surface scored record", "",
             "Status `provisional` means the row still waits for runtime evidence; only `scored` rows",
             "are evidence-backed. Validate with `scripts/ui_audit_scores.py validate`.", "",
             "| " + " | ".join(COLUMNS) + " |", "|" + "|".join(["---"] * len(COLUMNS)) + "|"]
    for r in rows:
        cells = [r["platform"], r["surface"], "provisional", r["usefulness_1_to_5"], r["reason"],
                 r["errors"], r["polish_check"], timing_from_csv(r["timing"])]
        lines.append("| " + " | ".join(esc(c) for c in cells) + " |")
    text = "\n".join(lines) + "\n"
    out = Path(out_path)
    out.parent.mkdir(parents=True, exist_ok=True)
    tmp = out.with_suffix(out.suffix + ".tmp")
    tmp.write_text(text)
    os.replace(tmp, out)  # atomic: a reader never sees half a file
    return len(rows)


def parse(text):
    errors = []
    lines = text.splitlines()
    stamp = next((l for l in lines if l.startswith("<!--")), None)
    m = STAMP_RE.match(stamp or "")
    if not m:
        return [], ["missing or malformed schema stamp (want " + STAMP + ")"]
    if int(m.group(1)) > SCHEMA:
        return [], [f"schema {m.group(1)} is newer than this validator understands ({SCHEMA})"]
    if int(m.group(1)) != SCHEMA:
        return [], [f"unsupported schema {m.group(1)}"]
    header_at = next((i for i, l in enumerate(lines) if l.startswith("|") and "Platform" in l), None)
    if header_at is None:
        return [], ["no scores table found"]
    if split_row(lines[header_at]) != COLUMNS:
        return [], ["table columns differ from the schema: " + " | ".join(split_row(lines[header_at]))]
    rows = []
    for n, l in enumerate(lines[header_at + 2:], start=header_at + 3):
        if not l.startswith("|"):
            continue
        cells = split_row(l)
        if len(cells) != len(COLUMNS):
            errors.append(f"line {n}: expected {len(COLUMNS)} cells, found {len(cells)}")
            continue
        r = Row(zip(COLUMNS, cells)); r["_line"] = n
        rows.append(r)
    return rows, errors


def is_placeholder(text, markers):
    t = text.strip().lower()
    return t in EMPTYISH or any(t.startswith(p) for p in markers)


def check_row(r):
    where = f"line {r['_line']} ({r['Platform']} / {r['Surface']})"
    errs = []
    if r["Platform"] not in PLATFORMS:
        errs.append(f"{where}: unknown platform {r['Platform']!r}")
    if not r["Surface"].strip():
        errs.append(f"{where}: empty surface")
    status = r["Status"]
    if status not in STATUSES:
        errs.append(f"{where}: status must be scored or provisional, got {status!r}")
        return errs
    score = r["Usefulness"].strip()
    score_ok = score.isdigit() and 1 <= int(score) <= 5
    if score and not score_ok:
        errs.append(f"{where}: usefulness must be a whole number 1 to 5, got {score!r}")
    timing = r["Timing"].strip()
    harness = MEASURED.match(timing)
    if not (harness or NONE_TIMING.match(timing)):
        errs.append(f"{where}: timing must be {TIMING_SHAPE} (a hand-typed value never counts, and run_id, "
                    f"machine and source=harness are all required), got {timing!r}")
    elif harness and float(harness.group(1)) <= 0:
        errs.append(f"{where}: a harness timing must be greater than zero")
    if status == "scored":
        if not score_ok:
            errs.append(f"{where}: a scored row needs a usefulness score of 1 to 5")
        if not harness:
            errs.append(f"{where}: a scored row needs a harness-recorded timing ({TIMING_SHAPE.split(' or ')[0]})")
        rat = r["Rationale"].strip()
        if rat.lower() in EMPTYISH or len(rat) < MIN_RATIONALE:
            errs.append(f"{where}: a scored row needs its own rationale (at least {MIN_RATIONALE} characters)")
        elif rat.lower() in BOILERPLATE_RATIONALES:
            errs.append(f"{where}: rationale is boilerplate, not a reason specific to this surface")
        if is_placeholder(r["Errors"], PLACEHOLDER_ERRORS):
            errs.append(f"{where}: a scored row cannot carry placeholder errors text")
        if is_placeholder(r["Polish"], PLACEHOLDER_POLISH):
            errs.append(f"{where}: a scored row cannot carry placeholder polish text")
    return errs


def validate_text(text, inventory=None):
    rows, errors = parse(text)
    if errors and not rows:
        return errors, {"scored": 0, "provisional": 0}
    seen = {}
    for r in rows:
        errors.extend(check_row(r))
        key = (r["Platform"], r["Surface"])
        if key in seen:
            errors.append(f"line {r['_line']}: duplicate row for {key[0]} / {key[1]} (first at line {seen[key]})")
        seen.setdefault(key, r["_line"])
    if inventory is not None:
        want = set(inventory)
        for p, s in sorted(want - set(seen)):
            errors.append(f"missing row for inventoried surface {p} / {s}")
        for p, s in sorted(set(seen) - want):
            errors.append(f"row for a surface not in the inventory: {p} / {s}")
        if len(inventory) != len(want):
            errors.append("the inventory lists a surface twice")
    counts = {s: sum(1 for r in rows if r["Status"] == s) for s in STATUSES}
    return errors, counts


def validate_file(path, against=None):
    path = Path(path)
    text = path.read_text()
    inv_path = Path(against) if against else path.with_name("surface-scores.csv")
    inventory = read_inventory(inv_path) if inv_path.is_file() else None
    errors, counts = validate_text(text, inventory)
    if inventory is None:
        errors.append(f"no inventory to check coverage against ({inv_path}); pass --against")
    return errors, counts


def main(argv):
    if not argv or argv[0] in ("-h", "--help"):
        print(__doc__); return 0
    verb, rest = argv[0], argv[1:]
    if verb == "migrate":
        if len(rest) != 2:
            print("usage: ui_audit_scores.py migrate CSV OUT.md", file=sys.stderr); return 2
        n = migrate(rest[0], rest[1])
        print(f"ui-audit-scores: wrote {n} provisional rows to {rest[1]}")
        return 0
    if verb == "validate":
        against, args, i = None, [], 0
        while i < len(rest):
            if rest[i] == "--against" and i + 1 < len(rest):
                against = rest[i + 1]; i += 2
            else:
                args.append(rest[i]); i += 1
        path = args[0] if args else default_path()
        try:
            errors, counts = validate_file(path, against)
        except OSError as exc:
            print(f"ui-audit-scores: cannot read {path}: {exc}", file=sys.stderr); return 1
        for e in errors:
            print("ui-audit-scores: " + e, file=sys.stderr)
        print(f"ui-audit-scores: {counts['scored']} scored, {counts['provisional']} provisional, "
              f"{len(errors)} error(s) in {path}")
        return 1 if errors else 0
    print(f"ui-audit-scores: unknown verb {verb!r}", file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
