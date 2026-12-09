#!/usr/bin/env python3
"""Render split-suite Go output and append package and failure observations."""
import json
import os
from pathlib import Path
import sys
import tempfile


# Slow-test budget (roadmap 1305.49, owner-approved 2026-12-04): a top-level
# Go test over the budget is flagged in the gate output and appended to
# go-test-slow.jsonl for the weekly list. A waiver line
# "<package> <TestName> # reason" in scripts/slow-test-waivers.txt marks a
# known slow test. Flags never fail the gate.
SLOW_DEFAULT_SECONDS = 5.0


def slow_budget():
    try:
        value = float(os.environ.get("COMMANDEM_SLOW_TEST_SECONDS", ""))
        return value if value > 0 else SLOW_DEFAULT_SECONDS
    except ValueError:
        return SLOW_DEFAULT_SECONDS


def slow_waivers():
    default = Path(__file__).resolve().parent.parent / "slow-test-waivers.txt"
    path = Path(os.environ.get("COMMANDEM_SLOW_TEST_WAIVERS") or default)
    waivers = {}
    try:
        lines = path.read_text(encoding="utf-8").splitlines()
    except OSError:
        return waivers
    for line in lines:
        body, _, reason = line.partition("#")
        fields = body.split()
        if len(fields) == 2:
            waivers[(fields[0], fields[1])] = reason.strip()
    return waivers


def main(step, log_dir, run):
    os.umask(0o077)
    budget, waivers, slow = slow_budget(), slow_waivers(), []
    summaries = {}
    buffers = {}
    reported_error = False

    def append(name, **fields):
        nonlocal reported_error
        if not log_dir or reported_error:
            return
        try:
            Path(log_dir).mkdir(parents=True, exist_ok=True)
            with (Path(log_dir) / name).open("a", encoding="utf-8") as stream:
                stream.write(json.dumps({"run": run, "step": step, **fields}) + "\n")
        except OSError as error:
            print(f"go-test-capped: could not append Go test observations: {error}", file=sys.stderr)
            reported_error = True

    for line in sys.stdin:
        try:
            event = json.loads(line)
        except ValueError:
            print(line, end="", flush=True)
            continue
        package = event.get("Package") or event.get("ImportPath")
        action = event.get("Action")
        output = event.get("Output", "")
        if output:
            if action == "output" and package:
                fields = output.rstrip("\n").split("\t")
                if len(fields) >= 2 and fields[0].strip() in {"ok", "?", "FAIL"} and fields[1] == package:
                    summaries[package] = output
                if package not in buffers:
                    buffers[package] = tempfile.SpooledTemporaryFile(
                        max_size=256 * 1024, mode="w+t", encoding="utf-8")
                buffers[package].write(output)
            else:
                print(output, end="", flush=True)
        if not package:
            continue
        test = event.get("Test")
        elapsed = event.get("Elapsed")
        if test and "/" not in test and action in {"pass", "fail"} and isinstance(elapsed, (int, float)) and elapsed > budget:
            reason = waivers.get((package, test))
            slow.append((package, test, elapsed, reason))
            append("go-test-slow.jsonl", package=package, test=test, seconds=elapsed,
                   budget=budget, waived=reason is not None, time=event.get("Time"))
        if action == "fail" and test:
            append("go-test-failures.jsonl", package=package, test=test, time=event.get("Time"))
        if not test and action in {"pass", "fail", "skip", "build-fail"}:
            summary = summaries.pop(package, "")
            buffer = buffers.pop(package, None)
            if buffer is not None:
                with buffer:
                    if action == "fail":
                        buffer.seek(0)
                        for output in buffer:
                            print(output, end="")
            if action != "fail" and summary:
                print(summary, end="")
            sys.stdout.flush()
            is_cached = summary.rstrip("\n").endswith("\t(cached)")
            append("go-test-timing.jsonl", kind="package", package=package, action=action,
                   seconds=None if is_cached else event.get("Elapsed"), cached=is_cached,
                   time=event.get("Time"))
    for package, test, elapsed, reason in slow:
        budget_text = f"{budget:g}s"
        if reason is None:
            print(f"go-test-capped: SLOW (over {budget_text} budget): {package} {test} {elapsed:.1f}s "
                  f"(add a waiver line to scripts/slow-test-waivers.txt if it must stay slow)", file=sys.stderr)
        else:
            print(f"go-test-capped: waived: {package} {test} {elapsed:.1f}s ({reason})", file=sys.stderr)
    # An interrupted test may never emit a package result. Keep its diagnostics.
    for buffer in buffers.values():
        with buffer:
            buffer.seek(0)
            for output in buffer:
                print(output, end="")


if __name__ == "__main__":
    main(*sys.argv[1:])
