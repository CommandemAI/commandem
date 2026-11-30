#!/bin/bash
# fieldarm.sh -- ONE measured arm of the FIELD gate (no accessibility walker).
#
# WHY THIS EXISTS, separate from `make soak-ax`.
# The soak-ax gate reproduces wedges by attaching an aggressive accessibility
# walker (~812 AX requests per 75s arm). The owner's FIELD wedges, captured
# 2026-08-16 on a debug build, carry 17-102 AX requests TOTAL, zero clients
# blocked in an AX call, and an idle machine (0.20-0.21 load/core). Those are
# plausibly TWO DIFFERENT PHENOMENA, and every lever "refuted" during the AX era
# was measured against the AX gate. This arm measures the OTHER one.
#
# WHAT IT ASSERTS (each item was learned the hard way in this campaign):
#   1. PRE-ARM LEAK CHECK -- refuses to run (LEAK-ABORT) if a previous harness
#      app is still alive. Orphans from earlier sweeps competed for CPU and
#      inflated every absolute rate measured before the leak was found.
#   2. NO WALKER ASSERTION -- the INVERSE of the AX gate's assertion. If an
#      axwalk process is alive, this arm is not measuring the field phenomenon
#      and must fail rather than mislabel itself. (The AX gate silently stopped
#      gating once because a precondition was logged but never asserted.)
#   3. PER-PID, PATH-SCOPED REAP ONLY. We launch the app as a DIRECT CHILD, so
#      we know its pid exactly and never guess. There is NO bare pkill anywhere
#      in this script -- the owner's /Applications app has been killed twice by
#      ad-hoc cleanup and that must never happen again.
#   4. AUTO-RESTART DISABLED (COMMANDEM_HANG_RECOVER_SECONDS=0). The app's own
#      31s freeze-recovery spawns a DETACHED relauncher and hard-exits; that
#      relauncher was the orphan mechanism behind the 68-minute leak.
#   5. NO EARLY KILL. The app self-exits at the end of its own window. An arm
#      whose app was killed early reports a FALSE clean (an app that dies early
#      cannot wedge), so we wait generously and mark a timeout as INVALID.
#
# USAGE: fieldarm.sh <label> <scroll:0|1> <seconds> <second:diff|roadmap> <outdir>
set -uo pipefail

LABEL="${1:?label}"; SCROLL="${2:?scroll 0|1}"; SECS="${3:?seconds}"
SECOND="${4:-roadmap}"; OUTDIR="${5:?outdir}"
# ARM_ENV carries the LEVER under test as "K=V K=V" (e.g.
# ARM_ENV="COMMANDEM_LAYOUT_BUDGET=1300"). Recorded in the verdict so an arm
# always says which condition it measured -- a condition that lives only in the
# caller's shell is a condition nobody can audit later.
ARM_ENV="${ARM_ENV:-}"

REPO="$(cd "$(dirname "$0")/.." && pwd)"
APP="$REPO/menubar/.build/debug/CommandemMenuBar"
ARMDIR="$OUTDIR/$LABEL"
SUPPORT="$ARMDIR/support"

[ -x "$APP" ] || { echo "$LABEL FAIL: no debug build at $APP"; exit 2; }
mkdir -p "$SUPPORT"

# --- 1. PRE-ARM LEAK CHECK ------------------------------------------------
# Path-scoped to OUR debug binary. The owner's app is a different path AND a
# different executable name (Commandem vs CommandemMenuBar), so this pattern
# cannot match it.
LEAKED="$(pgrep -f "$APP" | tr '\n' ' ' | sed 's/ *$//')"
if [ -n "$LEAKED" ]; then
  echo "$LABEL LEAK-ABORT: harness app(s) still alive: $LEAKED"
  echo "$LABEL LEAK-ABORT" > "$ARMDIR/verdict.txt"
  exit 4
fi

# --- 2. NO-WALKER ASSERTION (inverse of the AX gate's) ---------------------
WALKER="$(pgrep -f 'axwalk' | tr '\n' ' ' | sed 's/ *$//')"
if [ -n "$WALKER" ]; then
  echo "$LABEL AX-ABORT: an accessibility walker is attached ($WALKER); this arm measures the NO-WALKER phenomenon"
  echo "$LABEL AX-ABORT" > "$ARMDIR/verdict.txt"
  exit 5
fi

# --- 2b. QUIET-MACHINE PRECONDITION ---------------------------------------
# The field wedges this gate targets happen at 3.1-3.4/16c == 0.20/core, on an
# IDLE machine. Saturation is a SEPARATE and already-CONVICTED amplifier
# (roadmap phase 163: default-priority contention, loaded arm 1/3 vs idle 0/3).
# An arm run at 12-42 load is measuring that other class, so it must not be
# banked as a field-gate arm. 0.6/core is the same threshold the app itself
# uses to mark a wedge SATURATED, so the gate and the app cannot disagree.
CORES="$(/usr/sbin/sysctl -n hw.ncpu)"
LOAD_PRE="$(/usr/sbin/sysctl -n vm.loadavg | awk '{print $2}')"
PERCORE="$(echo "$LOAD_PRE $CORES" | awk '{printf "%.3f", $1/$2}')"
if awk "BEGIN{exit !($PERCORE > 0.6)}"; then
  echo "$LABEL LOAD-ABORT: machine at $LOAD_PRE/${CORES}c = $PERCORE/core (> 0.6). The field phenomenon is measured on a QUIET machine; saturation is a different, already-convicted class."
  echo "$LABEL LOAD-ABORT load=$PERCORE" > "$ARMDIR/verdict.txt"
  exit 7
fi

# --- 3. RUN THE ARM -------------------------------------------------------
COMMANDEM_SOAK=1 \
COMMANDEM_SOAK_SECONDS="$SECS" \
COMMANDEM_SOAK_SCROLL="$SCROLL" \
COMMANDEM_SOAK_SECOND="$SECOND" \
COMMANDEM_SOAK_SESSIONS="${SOAKSESSIONS:-40}" \
COMMANDEM_SUPPORT_DIR="$SUPPORT" \
COMMANDEM_RENDER_NO_NOTIFY=1 \
COMMANDEM_HANG_RECOVER_SECONDS=0 \
env $ARM_ENV "$APP" > "$ARMDIR/soak.log" 2>&1 &
PID=$!

# Wait generously; the app self-exits. A timeout is INVALID, never a clean.
DEADLINE=$(( SECS + 90 ))
WAITED=0
TIMEOUT=0
while kill -0 "$PID" 2>/dev/null; do
  sleep 1; WAITED=$((WAITED+1))
  if [ "$WAITED" -gt "$DEADLINE" ]; then TIMEOUT=1; break; fi
done

if [ "$TIMEOUT" -eq 1 ]; then
  # Reap ONLY our own child pid. Never a pattern, never a name.
  kill -TERM "$PID" 2>/dev/null
  sleep 3
  kill -0 "$PID" 2>/dev/null && kill -KILL "$PID" 2>/dev/null
  ST="timeout"
else
  wait "$PID"; ST=$?
fi

# --- 4. WINDOW-BASED REAP VERIFICATION ------------------------------------
# Require the harness pid set to stay EMPTY for 5 consecutive seconds before
# declaring the arm finished, so a late relauncher cannot leak into the next.
EMPTY=0
for _ in $(seq 1 20); do
  if [ -z "$(pgrep -f "$APP" | tr -d '\n')" ]; then
    EMPTY=$((EMPTY+1)); [ "$EMPTY" -ge 5 ] && break
  else
    EMPTY=0
  fi
  sleep 1
done
if [ "$EMPTY" -lt 5 ]; then
  echo "$LABEL REAP-FAIL: harness app still alive after the arm"
  echo "$LABEL REAP-FAIL" > "$ARMDIR/verdict.txt"
  exit 6
fi

LOAD_POST="$(/usr/sbin/sysctl -n vm.loadavg | awk '{print $2}')"
LOG="$SUPPORT/render_storms.log"
HANGS=$(grep -c "HANG main" "$LOG" 2>/dev/null || true); HANGS=${HANGS:-0}
STALLS=$(grep -c "STALL detected" "$LOG" 2>/dev/null || true); STALLS=${STALLS:-0}
SAMPLES=$(ls -1 "$SUPPORT/hang_samples" 2>/dev/null | wc -l | tr -d ' ')
AXTOTAL=$(grep -o "ax requests over [0-9]*s: [0-9]*" "$ARMDIR/soak.log" 2>/dev/null | awk '{print $NF}' | tail -1)
AXTOTAL=${AXTOTAL:-NA}
SCROLLLINE=$(grep -o "scroll: [0-9]* events, [0-9]*px[^\"]*" "$ARMDIR/soak.log" 2>/dev/null | tail -1)
PANES=$(grep -ho "pane=[a-zA-Z:]*" "$LOG" 2>/dev/null | sort | uniq -c | tr '\n' ' ')

# --- 5. MID-FLIGHT SATURATION INVALIDATION --------------------------------
# The pre-arm load gate is necessary but NOT sufficient: a machine that was
# quiet at launch can saturate 30s in (a build kicking off, a Spotlight sweep),
# and any wedge from that point measures the already-convicted contention class
# rather than the field one. The app stamps SATURATED on its own wedge lines
# using the same 0.6/core threshold, so the arm can detect this rather than
# infer it. Such an arm is INVALID -- it is not a clean and it is not a field
# wedge, and banking it either way would corrupt the rate.
SATWEDGE=$(grep -E "STALL detected|HANG main" "$LOG" 2>/dev/null | grep -c "SATURATED" || true)
SATWEDGE=${SATWEDGE:-0}
LOADPOST_PC="$(echo "$LOAD_POST $CORES" | awk '{printf "%.3f", $1/$2}')"

WEDGED=0
[ "$HANGS" -gt 0 ] && WEDGED=1
# Any main-thread trouble, which is what the soak itself fails on. Reported
# alongside WEDGED because the field episodes present as a STALL followed by a
# HANG, so a HANG-only criterion under-counts the class.
TROUBLE=0
{ [ "$HANGS" -gt 0 ] || [ "$STALLS" -gt 0 ]; } && TROUBLE=1

if [ "$SATWEDGE" -gt 0 ]; then
  SHAPE=$(grep -o "shape@[0-9]*s: .*" "$ARMDIR/soak.log" 2>/dev/null | tail -1)
VERDICT="$LABEL scroll=$SCROLL second=$SECOND env=[$ARM_ENV] percore=$PERCORE INVALID=saturated-mid-arm (load $LOAD_PRE->$LOAD_POST = $LOADPOST_PC/core; $SATWEDGE wedge line(s) stamped SATURATED) hangs=$HANGS stalls=$STALLS panes=[$PANES]"
  echo "$VERDICT"; echo "$VERDICT" > "$ARMDIR/verdict.txt"
  exit 8
fi

SHAPE=$(grep -o "shape@[0-9]*s: .*" "$ARMDIR/soak.log" 2>/dev/null | tail -1)
VERDICT="$LABEL scroll=$SCROLL second=$SECOND env=[$ARM_ENV] percore=$PERCORE exit=$ST wedged=$WEDGED trouble=$TROUBLE hangs=$HANGS stalls=$STALLS samples=$SAMPLES ax=$AXTOTAL load=$LOAD_PRE->$LOAD_POST panes=[$PANES] shape={$SHAPE} {$SCROLLLINE}"
echo "$VERDICT"
echo "$VERDICT" > "$ARMDIR/verdict.txt"
exit 0
