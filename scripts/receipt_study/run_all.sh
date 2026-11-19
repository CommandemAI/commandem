#!/bin/sh
# One command regenerates the whole receipt-comprehension study instrument:
# scenarios -> assignment (+ validation) -> the offline runner page -> a
# synthetic response fixture -> scored responses -> the aggregate report.
#
# design.md, "Data and reproducibility": "One command regenerates assignment
# checks, exclusions, arm/scenario counts, primary/secondary tables,
# intervals, and figures."
#
# Usage: scripts/receipt_study/run_all.sh
set -eu

HERE=$(cd "$(dirname "$0")" && pwd)
PY=python3

echo "== unit tests =="
"$PY" -m unittest discover -s "$HERE/tests" -v

echo "== build scenarios.json =="
"$PY" "$HERE/build_scenarios.py"

echo "== build assignment.json =="
"$PY" "$HERE/build_assignment.py"

echo "== validate assignment.json =="
"$PY" "$HERE/validate_assignment.py"

echo "== build runner.html =="
"$PY" "$HERE/build_runner.py"

echo "== generate synthetic response fixture (pipeline smoke test, NOT real data) =="
"$PY" "$HERE/generate_synthetic_responses.py"

echo "== score synthetic responses =="
"$PY" "$HERE/score.py" "$HERE/../../docs/receipt-study/sample-responses.json"

echo "== analyze =="
"$PY" "$HERE/analyze.py" "$HERE/../../docs/receipt-study/sample-responses.scored.json" --synthetic

echo "== done =="
echo "See docs/receipt-study/ for scenarios.json, assignment.json, runner.html,"
echo "and the sample aggregate_report.{json,md} produced from synthetic data."
