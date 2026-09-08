#!/usr/bin/env bash
# Thin wrapper around `make snapshots` -- the canonical off-screen visual
# harness (see "How the app is tested visually" in CLAUDE.md).
#
# WHY A WRAPPER AND NOT AN IMPLEMENTATION. This used to render the set itself,
# which made it a SECOND implementation of the same harness -- and it silently
# rotted: it still invoked `.build/release/PolarisMenuBar`, a binary name that
# stopped existing at the Polaris -> Commandem rename, so anyone running it got
# a bare "no such file". Nothing referenced it and nothing caught it. Two copies
# of one procedure drift; one of them is always the stale one. So the procedure
# lives in the Makefile and this file only forwards to it, keeping the
# convenience it had (an output dir argument, and opening the result).
#
#   ./menubar/snapshots.sh [outdir]
set -euo pipefail
cd "$(dirname "$0")/.."

OUT="${1:-menubar/.snapshots}"
make snapshots SNAPDIR="$OUT"

echo "Snapshots:"
ls -1 "$OUT"
open "$OUT" 2>/dev/null || true
