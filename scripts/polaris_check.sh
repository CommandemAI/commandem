#!/usr/bin/env bash
# polaris_check.sh - periodic health checks for the polaris repo itself.
#
# beacon invokes this on the interval set in beacon/projects/polaris.toml
# (default 15 min). Output schema matches beacon's expectation:
# a JSON array of {"name": str, "ok": bool, "msg": str}, with exit 0
# iff every check passed.
#
# All checks run from the polaris repo root (one level up from this
# script) regardless of beacon's cwd. PATH is normalized so go +
# homebrew binaries resolve under launchd's minimal environment.

set -uo pipefail

cd "$(dirname "$0")/.."

export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:${PATH:-}"

declare -a results
fail=0

run_check() {
    local name="$1"; shift
    local out
    if out=$("$@" 2>&1); then
        results+=("{\"name\":\"${name}\",\"ok\":true,\"msg\":\"\"}")
        return
    fi
    # Trim + JSON-escape the tail of stderr so a multi-line error
    # doesn't break the array. Limit to 200 chars so the menubar
    # tooltip stays readable.
    local trimmed
    trimmed=$(printf '%s' "$out" | tail -c 200 | tr -d '\r')
    # Minimal JSON escape: backslash, double-quote, newline, tab.
    trimmed=${trimmed//\\/\\\\}
    trimmed=${trimmed//\"/\\\"}
    trimmed=${trimmed//$'\n'/\\n}
    trimmed=${trimmed//$'\t'/\\t}
    results+=("{\"name\":\"${name}\",\"ok\":false,\"msg\":\"${trimmed}\"}")
    fail=1
}

run_check "go_build" go build ./...
run_check "go_vet"   go vet ./...
run_check "go_test"  go test ./...
run_check "gofmt"    sh -c '[ -z "$(gofmt -l cmd/ internal/)" ] || (echo "needs gofmt:"; gofmt -l cmd/ internal/; exit 1)'
# The menubar (Swift) ships its own xctest suite; only run it if
# `swift` is on PATH so a Go-only contributor without Xcode tools
# isn't held back. ~14s on a clean cache; 90 tests today.
if command -v swift >/dev/null 2>&1; then
    run_check "swift_test" sh -c 'cd menubar && swift test 2>&1'
fi

# Emit as a single JSON array.
printf '['
IFS=,; printf '%s' "${results[*]}"
printf ']\n'

exit "$fail"
