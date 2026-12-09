#!/usr/bin/env python3
"""Weekly Raise-the-grade report (roadmap 1305.1).

Computes each measured target from the support dir's own records for one ISO
week and prints {"grade": {...}}. With --save it also writes
<support>/grade/<week>.json so weeks can be compared. A target whose source
does not exist yet says so in words instead of a number: the report never
guesses.

Sources:
  lookout   admiral/wakes.jsonl (at), admiral/wake_outcomes.jsonl (latest
            outcome per seq; `commandem admiral resolve`)
  slots     slots/runs.jsonl (finished_at, wait_seconds), slots/jobs/*.json
            (state gone, ended_at, stopped_by, launcher_alive)
  owner     owner_step_answers.json answers with answered_at
  push      no per-push duration record exists yet

Usage: grade_report.py [--support DIR] [--week YYYY-Www] [--save]
"""
import argparse
import datetime as dt
import json
import math
import os
from pathlib import Path
import sys


def default_support():
    env = os.environ.get("COMMANDEM_SUPPORT_DIR")
    if env:
        return Path(env)
    return Path.home() / "Library/Application Support/commandem"


def week_bounds(week):
    year, num = week.split("-W")
    start = dt.datetime.fromisocalendar(int(year), int(num), 1).replace(tzinfo=dt.timezone.utc)
    return start, start + dt.timedelta(days=7)


def parse_time(value):
    if not isinstance(value, str) or not value:
        return None
    try:
        t = dt.datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError:
        return None
    return t if t.tzinfo else t.replace(tzinfo=dt.timezone.utc)


def read_jsonl(path):
    rows = []
    try:
        lines = path.read_text(encoding="utf-8").splitlines()
    except OSError:
        return rows
    for line in lines:
        try:
            row = json.loads(line)
        except ValueError:
            continue
        if isinstance(row, dict):
            rows.append(row)
    return rows


def in_week(value, start, end):
    t = parse_time(value)
    return t is not None and start <= t < end


def p95(values):
    ordered = sorted(values)
    return ordered[max(0, math.ceil(0.95 * len(ordered)) - 1)]


def lookout(support, start, end):
    wakes = [w for w in read_jsonl(support / "admiral/wakes.jsonl") if in_week(w.get("at"), start, end)]
    seqs = {w.get("seq") for w in wakes}
    latest = {}
    for o in read_jsonl(support / "admiral/wake_outcomes.jsonl"):
        if o.get("seq") in seqs:
            latest[o["seq"]] = o.get("outcome")
    dismissed = sum(1 for v in latest.values() if v == "dismissed")
    return {
        "wakes": len(wakes),
        "resolved": len(latest),
        "dismissed": dismissed,
        "false_positive_rate": round(dismissed / len(latest), 3) if latest else "no resolved wakes",
        "target": "false-positive rate under 0.10",
    }


def slots(support, start, end):
    runs = [r for r in read_jsonl(support / "slots/runs.jsonl") if in_week(r.get("finished_at"), start, end)]
    waits = [r["wait_seconds"] for r in runs if isinstance(r.get("wait_seconds"), (int, float))]
    gone = []
    for path in sorted((support / "slots/jobs").glob("*.json")):
        try:
            job = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, ValueError):
            continue
        if job.get("state") == "gone" and in_week(job.get("ended_at"), start, end):
            gone.append(job)
    return {
        "runs": len(runs),
        "queue_wait_p95_seconds": round(p95(waits)) if waits else "no runs",
        "vanished_jobs": len(gone),
        "vanished_launcher_alive": sum(1 for j in gone if j.get("launcher_alive") is True),
        "vanished_stopped_by_unknown": sum(1 for j in gone if j.get("stopped_by") == "unknown"),
        "target": "queue p95 under 300 s; zero vanished jobs",
    }


def owner(support, start, end):
    try:
        answers = json.loads((support / "owner_step_answers.json").read_text(encoding="utf-8")).get("answers", {})
    except (OSError, ValueError, AttributeError):
        answers = {}
    rows = list(answers.values()) if isinstance(answers, dict) else []
    stamped = [a for a in rows if isinstance(a, dict) and a.get("answered_at")]
    week = [a for a in stamped if in_week(a.get("answered_at"), start, end)]
    return {
        "decisions": len(week),
        "decisions_per_day": round(len(week) / 7, 2),
        "records_total": len(rows),
        "records_with_answered_at": len(stamped),
        "note": "answered_at is recorded only on newer answers; older records are not counted",
        "target": "owner decisions per day halved from the baseline",
    }


def report(support, week):
    start, end = week_bounds(week)
    return {
        "week": week,
        "from": start.isoformat(),
        "to": end.isoformat(),
        "generated_at": dt.datetime.now(dt.timezone.utc).isoformat(),
        "lookout": lookout(support, start, end),
        "slots": slots(support, start, end),
        "owner": owner(support, start, end),
        "push": {"median_minutes": "no source: no per-push duration record exists yet",
                 "target": "push median under 10 min"},
    }


def main(argv):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--support", type=Path, default=default_support())
    today = dt.date.today().isocalendar()
    parser.add_argument("--week", default=f"{today[0]}-W{today[1]:02d}")
    parser.add_argument("--save", action="store_true")
    args = parser.parse_args(argv)
    try:
        grade = report(args.support, args.week)
    except ValueError as error:
        print(f"commandem: grade_report: bad --week {args.week!r}: {error}", file=sys.stderr)
        return 2
    if args.save:
        out = args.support / "grade" / f"{args.week}.json"
        out.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
        tmp = out.with_suffix(".json.tmp")
        tmp.write_text(json.dumps(grade, indent=2) + "\n", encoding="utf-8")
        os.replace(tmp, out)
    print(json.dumps({"grade": grade}, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
