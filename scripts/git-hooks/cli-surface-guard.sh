#!/usr/bin/env bash
# commandem cli-surface-guard: run deterministic checks on staged CLI changes.
#
# Public verb/flag code, help goldens, the verb index and the reviewed site
# pin retain the CLI contract checks that caught four late push failures on
# 2026-11-25. Output helpers and preference catalogs can regress without a
# verb registration changing: L4 missed the workbench output golden, and
# lane_live_minutes reached main without a knownPrefs entry on 2026-11-26.
#
# Staged non-test command and workbench Go source runs the command package's
# output goldens. The prefs catalog and Preferences definition also trigger
# the scalar completeness check. Verb registrations and reference paths
# check the site inventory. Startup and pre-push source paths select their
# ordering and lockstep tests. Added or deleted Go paths under cmd and internal
# check the privacy seam inventory. Tests use the capped runner's private state.
# The hook scans the index for deleted paths and for reference and pre-push
# paths that pre-commit's filename filter does not pass.
#
# Escape hatches, disclosed: COMMANDEM_SKIP_CLI_GUARD=1 skips;
# COMMANDEM_CLI_GUARD_NO_SLOT=1 skips the slot wrapper;
# COMMANDEM_CLI_GUARD_DRYRUN=1 prints "run" or "skip" and exits.
set -uo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX
# Commit checks compare goldens even in a shell used to regenerate them.
unset COMMANDEM_UPDATE_GOLDEN
script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)" || exit 2

if [ "${COMMANDEM_SKIP_CLI_GUARD:-}" = "1" ]; then
    echo "cli-surface-guard: SKIPPED (COMMANDEM_SKIP_CLI_GUARD=1)" >&2
    exit 0
fi

# Read all of the staged blob so pipefail cannot turn a grep -q SIGPIPE
# upstream into a false negative on a large file.
blob_matches() {
    git show "$1" 2>/dev/null | grep -E "$2" >/dev/null
}

output_reason=""
prefs_reason=""
public_reason=""
inventory_reason=""
startup_reason=""
lockstep_reason=""
seam_reason=""
classify_path() {
    local f="$1" blob="$2"
    case "$f" in
        docs/verb-index.md|gallery/reference-cli.json)
            public_reason="${public_reason:-$f}"
            inventory_reason="${inventory_reason:-$f}" ;;
        gallery/reference*)
            inventory_reason="${inventory_reason:-$f}" ;;
        cmd/commandem/testdata/golden/*)
            public_reason="${public_reason:-$f}" ;;
        scripts/git-hooks/pre-push|internal/health/prepush_hook.sh)
            lockstep_reason="${lockstep_reason:-$f}" ;;
        cmd/commandem/*_test.go|internal/workbench/*_test.go|internal/support/*_test.go) ;;
        cmd/commandem/*.go)
            output_reason="${output_reason:-$f}"
            if [ "$f" = "cmd/commandem/prefs.go" ]; then
                prefs_reason="${prefs_reason:-$f}"
            fi
            if [ "$f" = "cmd/commandem/main.go" ]; then
                startup_reason="$f"
            fi
            if [ -z "$public_reason" ] && blob_matches "$blob" 'cobra\.|pflag|FlagSet|leafCobra|\.(Persistent)?Flags\(\)|verbGroupID'; then
                public_reason="$f"
            fi
            if { [ -z "$inventory_reason" ] || [ -z "$public_reason" ]; } &&
                blob_matches "$blob" '(^|[^[:alnum:]_])leaf(Cobra)?[[:space:]]*\(|\.AddCommand[[:space:]]*\(|cobra\.Command[[:space:]]*\{'; then
                inventory_reason="${inventory_reason:-$f}"
                public_reason="${public_reason:-$f}"
            fi ;;
        internal/workbench/*.go)
            output_reason="${output_reason:-$f}" ;;
        internal/support/prefs.go)
            prefs_reason="${prefs_reason:-$f}" ;;
        internal/support/*.go)
            if [ -z "$prefs_reason" ] && blob_matches "$blob" '^[[:space:]]*type[[:space:]]+Preferences[[:space:]]+struct([[:space:]]|[{]|$)'; then
                prefs_reason="$f"
            fi ;;
    esac
}

scan_deletions=0
if [ "${1:-}" = "--staged-deletions" ]; then
    scan_deletions=1
    shift
fi
for f in "$@"; do
    classify_path "$f" ":$f"
done

if [ "$scan_deletions" -eq 1 ]; then
    # A final empty record proves the index scan succeeded. Disable rename
    # detection so a path moved outside the hook's scope counts as removed.
    scanned=0
    while IFS= read -r -d '' change; do
        if [ -z "$change" ]; then
            scanned=1
            break
        fi
        IFS= read -r -d '' f || break
        case "$change:$f" in
            A:cmd/*.go|A:internal/*.go|D:cmd/*.go|D:internal/*.go)
                seam_reason="${seam_reason:-$f}" ;;
        esac
        if [ "$change" = D ]; then
            classify_path "$f" "HEAD:$f"
        else
            case "$f" in
                gallery/reference*|scripts/git-hooks/pre-push|internal/health/prepush_hook.sh)
                    classify_path "$f" ":$f" ;;
            esac
        fi
    done < <(
        git diff --cached --name-status --no-ext-diff --no-renames -z -- \
            cmd internal docs/verb-index.md 'gallery/reference*' \
            scripts/git-hooks/pre-push internal/health/prepush_hook.sh &&
            printf '\0'
    )
    if [ "$scanned" -ne 1 ]; then
        echo "cli-surface-guard: could not inspect staged CLI paths" >&2
        exit 2
    fi
fi

if [ -z "$output_reason$prefs_reason$public_reason$inventory_reason$startup_reason$lockstep_reason$seam_reason" ]; then
    if [ "${COMMANDEM_CLI_GUARD_DRYRUN:-}" = "1" ]; then
        echo skip
    elif [ "$scan_deletions" -eq 1 ]; then
        echo "cli-surface-guard: no relevant staged changes" >&2
    fi
    exit 0
fi
if [ "${COMMANDEM_CLI_GUARD_DRYRUN:-}" = "1" ]; then echo run; exit 0; fi

selector=""
if [ -n "$output_reason" ]; then
    echo "cli-surface-guard: $output_reason triggers the command output goldens" >&2
    selector='Golden|OutputGolden'
fi
if [ -n "$prefs_reason" ]; then
    echo "cli-surface-guard: $prefs_reason triggers preference completeness" >&2
    selector="${selector:+$selector|}"'^TestKnownPrefsCoversEveryScalarField$'
fi
if [ -n "$public_reason" ]; then
    echo "cli-surface-guard: $public_reason triggers the public CLI contract checks" >&2
    selector="${selector:+$selector|}"'^(TestGoldenOutputs|TestEveryVerbDocumented|TestFlagPlaceholderIsSane)$'
fi
if [ -n "$startup_reason" ]; then
    echo "cli-surface-guard: $startup_reason triggers the privacy recovery startup ordering check" >&2
    selector="${selector:+$selector|}"'^TestPrivacyRecoveryReceiverPrecedesDefaultStartup$'
fi

runner=("$script_dir/go-test-capped.sh" -count=1 -timeout 10m)
if [ "${COMMANDEM_CLI_GUARD_NO_SLOT:-}" != "1" ] && command -v commandem >/dev/null 2>&1 \
    && commandem slot --help >/dev/null 2>&1; then
    runner=(commandem slot run --priority fast --label cli-surface-guard -- "${runner[@]}")
fi

log="$(mktemp "${TMPDIR:-/tmp}/cli-surface-guard.XXXXXX")" || exit 2
trap 'rm -f "$log"' EXIT
status=0
if [ -n "$selector" ]; then
    "${runner[@]}" -run "$selector" ./cmd/commandem >"$log" 2>&1 || status=1
fi
if [ -n "$lockstep_reason" ]; then
    echo "cli-surface-guard: $lockstep_reason triggers the pre-push hook lockstep check" >&2
    "${runner[@]}" -run '^TestPrePushHookLockstep$' ./internal/health >>"$log" 2>&1 || status=1
fi
if [ -n "$seam_reason" ]; then
    echo "cli-surface-guard: $seam_reason triggers the privacy seam inventory check" >&2
    "${runner[@]}" -run '^TestPrivacyGateSeamCoverage$' ./internal/privacygate >>"$log" 2>&1 || status=1
fi
site_selector=""
if [ -n "$public_reason" ]; then
    site_selector='^TestSiteReferenceCLIContract$'
fi
if [ -n "$inventory_reason" ]; then
    echo "cli-surface-guard: $inventory_reason triggers the reference identity inventory check" >&2
    site_selector="${site_selector:+$site_selector|}"'^TestSiteReferenceIdentityInventory$'
fi
if [ -n "$site_selector" ]; then
    "${runner[@]}" -run "$site_selector" ./test/e2e >>"$log" 2>&1 || status=1
fi
if [ "$status" -eq 0 ]; then
    echo "cli-surface-guard: CLI contract tests pass" >&2
    exit 0
fi
cat "$log" >&2
echo 'cli-surface-guard: a CLI contract test failed. Fix, re-stage, commit again:' >&2
if [ -n "$output_reason$public_reason" ]; then
    cat >&2 <<'EOF2'
  - Output golden: review the failing test and diff. For an intended change
    to TestGoldenOutputs, regenerate with:
      COMMANDEM_UPDATE_GOLDEN=1 scripts/git-hooks/go-test-capped.sh ./cmd/commandem -run '^TestGoldenOutputs$'
    Stage the reviewed goldens.
EOF2
fi
if [ -n "$prefs_reason" ]; then
    cat >&2 <<'EOF2'
  - Preference completeness (TestKnownPrefsCoversEveryScalarField): add the
    missing entry to knownPrefs or document its exclusion in the test.
EOF2
fi
if [ -n "$public_reason" ]; then
    cat >&2 <<'EOF2'
  - Undocumented verb (TestEveryVerbDocumented): add the verb to
    docs/verb-index.md.
  - Garbled flag placeholder (TestFlagPlaceholderIsSane): a backtick span in
    a flag's usage is read as the value name. Remove the backticks or move a
    short <name> to the FRONT of the usage text.
  - Site pin (TestSiteReferenceCLIContract): run make cli-pin-diff to review
    each summary and group. Keep gallery/reference-cli.json in the same
    ORDER as commandem man --json. Never silently regenerate the pin.
EOF2
fi
if [ -n "$inventory_reason" ]; then
    cat >&2 <<'EOF2'
  - Reference identity inventory (TestSiteReferenceIdentityInventory): review
    the reference entries and their targets before updating the inventory pin.
EOF2
fi
if [ -n "$startup_reason" ]; then
    cat >&2 <<'EOF2'
  - Startup ordering (TestPrivacyRecoveryReceiverPrecedesDefaultStartup):
    keep the privacy recovery receiver first in main.
EOF2
fi
if [ -n "$lockstep_reason" ]; then
    cat >&2 <<'EOF2'
  - Pre-push hook parity (TestPrePushHookLockstep): copy the reviewed canonical
    scripts/git-hooks/pre-push to internal/health/prepush_hook.sh and stage both.
EOF2
fi
if [ -n "$seam_reason" ]; then
    cat >&2 <<'EOF2'
  - Privacy seam inventory (TestPrivacyGateSeamCoverage): review the moved,
    added or removed provider spawn and its gate or explicit allowlist reason.
EOF2
fi
echo 'Skip (disclosed, not for routine use): COMMANDEM_SKIP_CLI_GUARD=1.' >&2
exit 1
