#!/usr/bin/env bash
# polaris_check.sh - periodic health checks for the polaris repo itself.
#
# The polaris daemon invokes this on the interval set in the project
# registry (default 15 min). Output schema: a JSON array of
# {"name": str, "ok": bool, "msg": str}, exit 0 iff every check passed.
#
# All checks run from the polaris repo root (one level up from this
# script) regardless of the daemon's cwd. PATH is normalized so go +
# homebrew binaries resolve under launchd's minimal environment.
#
# Checks run in parallel (background jobs) to cut wall-clock from ~20s
# to ~10s. Each job writes its JSON result to a temp file; the main
# process collects them after all jobs finish.

set -uo pipefail

cd "$(dirname "$0")/.."

export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:${PATH:-}"

tmpdir=$(mktemp -d)
trap 'rm -rf "$tmpdir"' EXIT

run_check() {
    local name="$1" idx="$2"; shift 2
    local out
    if out=$("$@" 2>&1); then
        printf '{"name":"%s","ok":true,"msg":""}' "$name" > "$tmpdir/$idx"
        return
    fi
    local trimmed
    trimmed=$(printf '%s' "$out" | tail -c 200 | tr -d '\r')
    trimmed=${trimmed//\\/\\\\}
    trimmed=${trimmed//\"/\\\"}
    trimmed=${trimmed//$'\n'/\\n}
    trimmed=${trimmed//$'\t'/\\t}
    printf '{"name":"%s","ok":false,"msg":"%s"}' "$name" "$trimmed" > "$tmpdir/$idx"
}

run_check "go_build"   0 go build ./... &
run_check "go_vet"     1 go vet ./... &
run_check "go_test"    2 go test ./... &
run_check "gofmt"      3 sh -c '[ -z "$(gofmt -l cmd/ internal/)" ] || (echo "needs gofmt:"; gofmt -l cmd/ internal/; exit 1)' &
if command -v swift >/dev/null 2>&1; then
    run_check "swift_test" 4 sh -c 'cd menubar && swift test 2>&1' &
fi

wait

# Collect results in order, build JSON array.
fail=0
first=1
printf '['
for f in "$tmpdir"/*; do
    [ -f "$f" ] || continue
    content=$(cat "$f")
    if [ $first -eq 1 ]; then first=0; else printf ','; fi
    printf '%s' "$content"
    case "$content" in *'"ok":false'*) fail=1 ;; esac
done
printf ']\n'

exit "$fail"
