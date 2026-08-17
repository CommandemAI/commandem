#!/bin/bash
# fieldsweep.sh -- INTERLEAVED A/B over the field gate (no accessibility walker).
#
# Design notes that are load-bearing for the result:
#   - Arms ALTERNATE conditions and the LEADING condition rotates each rep, so
#     ambient machine load hits both conditions equally. Load is recorded per
#     arm and treated as an OUTCOME, never a covariate -- this campaign has
#     already been burned by a block effect (p=0.00012) three orders of
#     magnitude stronger than the variable under test.
#   - Arms run STRICTLY SEQUENTIALLY. Two arms at once would contend and both
#     would be invalid.
#   - Every arm goes through fieldarm.sh, which owns the leak check, the
#     no-walker assertion, the per-pid path-scoped reap, and the refusal to
#     report an arm whose scroll knob did not move.
#
# USAGE: fieldsweep.sh <reps> <seconds> <second:diff|roadmap> <outdir>
set -uo pipefail
REPS="${1:-6}"; SECS="${2:-75}"; SECOND="${3:-roadmap}"; OUT="${4:?outdir}"
HERE="$(cd "$(dirname "$0")" && pwd)"
mkdir -p "$OUT"
RESULTS="$OUT/results.txt"; : > "$RESULTS"

for rep in $(seq 1 "$REPS"); do
  if [ $((rep % 2)) -eq 1 ]; then ORDER="1 0"; else ORDER="0 1"; fi
  for s in $ORDER; do
    LABEL="r${rep}_scroll${s}"
    echo "--- $LABEL ---"
    # A LOAD-ABORT (exit 7) is not a failed arm, it is "the machine is not in
    # the regime this gate measures". WAIT for quiet and retry rather than burn
    # the arm -- otherwise a busy hour silently converts into missing data, and
    # a saturated arm would measure the already-convicted contention class.
    tries=0
    while :; do
      "$HERE/fieldarm.sh" "$LABEL" "$s" "$SECS" "$SECOND" "$OUT" | tee -a "$RESULTS"
      rc=${PIPESTATUS[0]}
      { [ "$rc" -ne 7 ] && [ "$rc" -ne 8 ]; } && break
      tries=$((tries+1))
      [ "$tries" -ge 40 ] && { echo "$LABEL SKIPPED: machine never went quiet" | tee -a "$RESULTS"; break; }
      sleep 60
    done
    sleep 8   # let the machine settle between arms
  done
done

echo "===== SWEEP SUMMARY ====="
for s in 1 0; do
  tot=$(grep -c "scroll=$s " "$RESULTS" 2>/dev/null || echo 0)
  wed=$(grep "scroll=$s " "$RESULTS" 2>/dev/null | grep -c "wedged=1" || echo 0)
  echo "scroll=$s : $wed / $tot arms wedged"
done
