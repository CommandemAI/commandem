#!/usr/bin/env bash
# Render every major UI view to PNGs for a development UI audit.
# Deterministic (fixture model, no subprocesses) and reproducible.
#   ./menubar/snapshots.sh [outdir]
#
# Per-pane shots (overview/detail/palette/add/usage) are accurate.
# Known limit: in 02-window the NavigationSplitView SIDEBAR renders
# white — its material isn't captured by off-screen cacheDisplay.
# Audit the sidebar in the live app; the per-pane shots cover the rest.
set -euo pipefail
cd "$(dirname "$0")"

OUT="${1:-$HOME/Pictures/polaris-snapshots}"
rm -rf "$OUT"; mkdir -p "$OUT"

swift build -c release >/dev/null
POLARIS_SNAPSHOT="$OUT" ".build/release/PolarisMenuBar" 2>&1 | tail -1

echo "Snapshots:"
ls -1 "$OUT"
open "$OUT" 2>/dev/null || true
