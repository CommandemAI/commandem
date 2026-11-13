#!/usr/bin/env bash
# harness_prefs_selfcheck.sh -- KILL TEST for the preference isolation.
#
# Runs the off-screen snapshot harness for the chat-style cases (the ones that
# once left the owner on vsCode + Green), SIGKILLs it right after the Green
# write, then proves two things:
#   1. the real CommandemMenuBar / installed-app domains are UNCHANGED
#      (scripts/prefs_guard.py), and
#   2. the writes really happened, in the throwaway CommandemMenuBar-harness
#      domain (so "unchanged" is not just "nothing ran").
# Needs a debug build: cd menubar && swift build -c debug. Not part of
# `swift test`: it launches the real app binary as a child process.
set -uo pipefail
cd "$(dirname "$0")/.."
BIN=menubar/.build/debug/CommandemMenuBar
[ -x "$BIN" ] || { echo "selfcheck: build first (cd menubar && swift build -c debug)"; exit 2; }
guard="$(mktemp -d /tmp/commandem-selfcheck.XXXXXX)"
out="$guard/png"; mkdir -p "$out"
python3 scripts/prefs_guard.py begin "$guard/prefs" || exit 2
COMMANDEM_SNAPSHOT="$out" COMMANDEM_SNAPSHOT_ONLY=34-style "$BIN" >"$guard/run.log" 2>&1 &
pid=$!
# Kill as soon as the last preset case has rendered: every preset has been
# applied to the preference store, and the old `defer` restore (which would
# have run at the END of the block) has not. Fine-grained polling, since the
# remaining cases take well under a second.
for i in $(seq 1 6000); do
  [ -e "$out/34-style-vsCode-light.png" ] && break
  kill -0 $pid 2>/dev/null || break
  sleep 0.02
done
killed=0
if kill -0 $pid 2>/dev/null; then kill -9 $pid 2>/dev/null; killed=1; fi
wait $pid 2>/dev/null
echo "selfcheck: harness SIGKILLed=$killed after $(ls "$out" | wc -l | tr -d ' ') png(s)"
fail=0
python3 scripts/prefs_guard.py verify "$guard/prefs" || fail=1
chatkeys="$(defaults read CommandemMenuBar-harness 2>/dev/null | grep -ci 'commandem.chat')"
echo "selfcheck: throwaway domain CommandemMenuBar-harness holds $chatkeys chat-style key(s) after the kill"
[ "${killed}" = 1 ] || { echo "selfcheck: FAIL -- harness finished before the kill; the test did not exercise a mid-run kill"; fail=1; }
[ "$chatkeys" -gt 0 ] || { echo "selfcheck: FAIL -- the preset writes did not land in the throwaway domain (nothing proven)"; fail=1; }
[ $fail = 0 ] && echo "selfcheck: PASS (kill mid-run left the real domains untouched)" || echo "selfcheck: FAIL"
exit $fail
