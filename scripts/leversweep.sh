#!/bin/bash
# leversweep.sh -- interleaved A/B of ONE LEVER against the SCROLL REPRODUCER.
#
# Why this is a different script from fieldsweep.sh: that one varies SCROLL to
# establish whether scroll is the trigger. This one holds scroll ON (it IS the
# reproducer) and varies a LEVER, so the control arms double as the gate's base
# rate. Every previously-"refuted" lever in this campaign was measured against
# the AX gate, which reproduces a DIFFERENT phenomenon (detail:Diff, ~812 AX
# requests) than the field bug (detail:Chat, ~4) -- so those refutations are
# unsafe and are being re-derived here.
#
# Conditions are given as ARM_ENV strings. "" is the shipped control.
#
# USAGE: leversweep.sh <reps> <seconds> <outdir> "<envA>" "<envB>" [labelA] [labelB]
set -uo pipefail
REPS="${1:-6}"; SECS="${2:-75}"; OUT="${3:?outdir}"
ENVA="${4:-}"; ENVB="${5:?envB}"
LA="${6:-control}"; LB="${7:-lever}"
HERE="$(cd "$(dirname "$0")" && pwd)"
mkdir -p "$OUT"; RESULTS="$OUT/results.txt"; : > "$RESULTS"

run_arm() {  # label env
  local label="$1" e="$2" tries=0
  while :; do
    ARM_ENV="$e" "$HERE/fieldarm.sh" "$label" 1 "$SECS" roadmap "$OUT" | tee -a "$RESULTS"
    local rc=${PIPESTATUS[0]}
    # 7 = machine saturated at launch, 8 = saturated MID-arm. Neither is a
    # result; both mean "not the regime this gate measures". Retry rather than
    # bank -- a busy hour must not silently become missing data.
    { [ "$rc" -ne 7 ] && [ "$rc" -ne 8 ]; } && break
    tries=$((tries+1))
    [ "$tries" -ge 40 ] && { echo "$label SKIPPED: machine never went quiet" | tee -a "$RESULTS"; break; }
    sleep 60
  done
  sleep 8
}

for rep in $(seq 1 "$REPS"); do
  # Rotate which condition LEADS, so ambient drift hits both equally.
  if [ $((rep % 2)) -eq 1 ]; then
    run_arm "r${rep}_${LA}" "$ENVA"; run_arm "r${rep}_${LB}" "$ENVB"
  else
    run_arm "r${rep}_${LB}" "$ENVB"; run_arm "r${rep}_${LA}" "$ENVA"
  fi
done

echo "===== SWEEP SUMMARY ====="
for l in "$LA" "$LB"; do
  tot=$(grep -c "^r[0-9]*_${l} " "$RESULTS" 2>/dev/null || echo 0)
  hang=$(grep "^r[0-9]*_${l} " "$RESULTS" 2>/dev/null | grep -c "wedged=1" || echo 0)
  trbl=$(grep "^r[0-9]*_${l} " "$RESULTS" 2>/dev/null | grep -c "trouble=1" || echo 0)
  echo "$l: HANG $hang/$tot   any-trouble $trbl/$tot"
done
echo "--- knob validation (painted=/windowCost= per condition) ---"
grep -o "^r[0-9]*_[a-z0-9]* .*shape={[^}]*}" "$RESULTS" 2>/dev/null \
  | sed 's/ scroll=.*shape={/  ->  /' | sed 's/}$//' || true
