#!/usr/bin/env bash
# commandem cli-surface-guard: run the deterministic CLI-contract tests AT
# COMMIT when the staged diff touches the CLI surface.
#
# Trigger/evidence: on 2026-11-25 four pushes (8, 11, 16, 19) were rejected
# 15 to 20 minutes into the pre-push suite by TestGoldenOutputs and the help
# goldens, TestSiteReferenceCLIContract (compares `man --json` to
# gallery/reference-cli.json as an ORDERED list) and TestFlagPlaceholderIsSane
# (a backtick span in flag usage). All four are deterministic and take seconds
# when run alone; lanes changed verbs and flags without running them.
#
# Mechanism: the pre-commit `files:` filter passes cmd/commandem/*.go,
# the help goldens, docs/verb-index.md and gallery/reference-cli.json. Of the
# Go files only those whose STAGED content registers a verb or flag (cobra
# Command literal, Flags()/PersistentFlags(), a verb registry) count; any other
# staged file here is a no-op. Otherwise this exits 0 in a few milliseconds.
# When triggered, one `go test` runs the four tests through go-test-capped.sh
# (private HOME/COMMANDEM_HOME), wrapped in `commandem slot run` when that
# binary exists. It never writes a file; failure prints the fix.
#
# Escape hatches, disclosed: COMMANDEM_SKIP_CLI_GUARD=1 skips;
# COMMANDEM_CLI_GUARD_NO_SLOT=1 skips the slot wrapper;
# COMMANDEM_CLI_GUARD_DRYRUN=1 prints "run" or "skip" and exits.
set -uo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX
script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)" || exit 2

if [ "${COMMANDEM_SKIP_CLI_GUARD:-}" = "1" ]; then
    echo "cli-surface-guard: SKIPPED (COMMANDEM_SKIP_CLI_GUARD=1)" >&2
    exit 0
fi

reason=""
for f in "$@"; do
    case "$f" in
        docs/verb-index.md|gallery/reference-cli.json|cmd/commandem/testdata/golden/*)
            reason="$f"; break ;;
        cmd/commandem/*_test.go) ;;
        cmd/commandem/*.go)
            if git show ":$f" 2>/dev/null | grep -E 'cobra\.|pflag|FlagSet|leafCobra|\.(Persistent)?Flags\(\)|verbGroupID' >/dev/null; then
                reason="$f"; break
            fi ;;
    esac
done

if [ -z "$reason" ]; then
    [ "${COMMANDEM_CLI_GUARD_DRYRUN:-}" = "1" ] && echo skip
    exit 0
fi
if [ "${COMMANDEM_CLI_GUARD_DRYRUN:-}" = "1" ]; then echo run; exit 0; fi

echo "cli-surface-guard: $reason touches the CLI surface -- running the CLI contract tests" >&2
cmd=("$script_dir/go-test-capped.sh" -count=1 -timeout 10m
    -run '^(TestGoldenOutputs|TestEveryVerbDocumented|TestFlagPlaceholderIsSane|TestSiteReferenceCLIContract)$'
    ./cmd/commandem ./test/e2e)
if [ "${COMMANDEM_CLI_GUARD_NO_SLOT:-}" != "1" ] && command -v commandem >/dev/null 2>&1 \
    && commandem slot --help >/dev/null 2>&1; then
    cmd=(commandem slot run --label cli-surface-guard -- "${cmd[@]}")
fi

log="$(mktemp "${TMPDIR:-/tmp}/cli-surface-guard.XXXXXX")" || exit 2
trap 'rm -f "$log"' EXIT
if "${cmd[@]}" >"$log" 2>&1; then
    echo "cli-surface-guard: CLI contract tests pass" >&2
    exit 0
fi
cat "$log" >&2
cat >&2 <<'EOF2'

cli-surface-guard: a CLI contract test failed. Fix, re-stage, commit again:
  - Golden / help text (TestGoldenOutputs): review the diff the test prints; if the new
    text is intended, regenerate with COMMANDEM_UPDATE_GOLDEN=1 go test
    -run TestGoldenOutputs ./cmd/commandem, then stage the goldens.
  - Undocumented verb (TestEveryVerbDocumented): add the verb to
    docs/verb-index.md.
  - Garbled flag placeholder (TestFlagPlaceholderIsSane): a backtick span in
    a flag's usage is read as the value name. Remove the backticks or move a
    short `<name>` to the FRONT of the usage text.
  - Site pin (TestSiteReferenceCLIContract): run
        make cli-pin-diff
    to see the by-name difference, update gallery/reference-cli.json IN
    `commandem man --json` ORDER (it is compared as an ordered list), review
    each summary and group, and re-run make cli-pin-diff until it prints
    "identical". Never silently regenerate the pin.
Skip (disclosed, not for routine use): COMMANDEM_SKIP_CLI_GUARD=1.
EOF2
exit 1
