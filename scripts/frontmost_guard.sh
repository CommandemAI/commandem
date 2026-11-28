#!/bin/bash
# Frontmost guard for GUI harness runs (owner directive 2026-11-28, "Never take
# the owner's desktop for UI test runs"). Polls `lsappinfo front` about every
# 0.2 s while PID is alive; if PID ever becomes the frontmost app it kills it
# (SIGKILL) and exits 3 after writing FRONTMOST to the result file.
#
#   frontmost_guard.sh <pid> <result-file> [interval-seconds]
#
# The result file always ends with one line: "samples=N frontmost=M killed=0|1".
# Exit 0: app exited and was never frontmost. Exit 3: it became frontmost.
set -u
pid="${1:?pid}"; out="${2:?result file}"; interval="${3:-0.2}"
samples=0; front=0; killed=0
: > "$out"
while kill -0 "$pid" 2>/dev/null; do
  asn="$(lsappinfo front 2>/dev/null)"
  fpid=""
  [ -n "$asn" ] && fpid="$(lsappinfo info -only pid "$asn" 2>/dev/null | sed -En 's/.*pid"?[ ]*=[ ]*([0-9]+).*/\1/p' | head -1)"
  samples=$((samples + 1))
  if [ -n "$fpid" ] && [ "$fpid" = "$pid" ]; then
    front=$((front + 1)); killed=1
    kill -9 "$pid" 2>/dev/null
    echo "FRONTMOST: pid $pid became the frontmost app at sample $samples; killed" >> "$out"
    break
  fi
  sleep "$interval"
done
echo "samples=$samples frontmost=$front killed=$killed" >> "$out"
[ "$killed" = 0 ] || exit 3
