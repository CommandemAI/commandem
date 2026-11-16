#!/usr/bin/env bash
# commandem go-vet-changed: vet only the packages that contain a changed
# .go file, plus every package in this module that (transitively) imports
# one of them -- instead of vetting the whole tree on every commit.
#
# Trigger/evidence (2026-10-20 audit, load ~40 so these absolute numbers
# are inflated -- see the commit introducing this file for a load-aware
# re-measure): `go vet ./...` over this module's 191 packages cost 16.9s
# cold / 6.5s warm, paid on EVERY commit touching any .go file, regardless
# of how many packages that commit actually touched.
#
# Mechanism: pre-commit passes the changed files matching the hook's
# `files:` pattern (.pre-commit-config.yaml) as $@. For each changed .go
# file we resolve its package import path (`go list -f '{{.ImportPath}}'
# <dir>`), building the CHANGED set. We then read every package's own
# transitive dependency list in one `go list -f '{{.ImportPath}}
# {{join .Deps " "}}' ./...` call (`.Deps` is documented by `go help list`
# as "all (recursively) imported dependencies") and add any package whose
# Deps intersects the CHANGED set -- its REVERSE DEPENDENTS, since a vet-
# relevant change (an exported signature, a struct field) can surface a
# problem in a caller's package, not only the edited one.
#
# Falls back to the full `go vet ./...` -- never a guess, always the safe
# superset -- whenever scoping could be wrong:
#   - go.mod or go.sum changed (a dependency bump can affect vet findings
#     anywhere, not just in the packages that changed alongside it).
#   - the change set is empty or unreadable (pre-commit always passes the
#     matched files for a `pass_filenames: true` hook; an empty $@ means
#     something upstream is unknown, not "nothing to do").
#   - any step of the computation itself fails (a `go list` error, an
#     unresolvable package, a missing `go`) -- never silently vet nothing.
#
# `.pre-commit-config.yaml`'s `files:` pattern deliberately matches go.mod
# and go.sum too (a conservative widening of the task's own `\.go$`
# baseline): without that, a go.mod/go.sum-only commit (a bare dependency
# bump, no .go edits) would never invoke this script at all, silently
# skipping vet entirely -- worse than the broad fallback below, which at
# least still runs `go vet ./...` whenever this script DOES get a chance
# to see the change.
#
# Mirrors the GIT_* scrub in scripts/git-hooks/swift-test-focused.sh /
# the go-test-all pre-push entry: `go vet`/`go list` can themselves shell
# out to `git` for VCS build-info stamping (Go's buildvcs), and a hook's
# absolute GIT_DIR would override that subprocess's own -C/cwd discovery
# -- the 2026-08-13 git-metadata corruption class (see scripts/git-hooks/
# pre-push for the full story).
set -uo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX

# Resolve the package budget before discovery or its full-tree fallback. An
# invalid setting must stop the hook rather than retry with unbounded Go work.
script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)" || exit $?
go_jobs="$(python3 "$script_dir/../go_package_jobs.py")" || exit $?

fallback_all() {
    echo "go-vet-changed: $1 -- falling back to go vet ./..." >&2
    exec go vet -p "$go_jobs" ./...
}

[ "$#" -gt 0 ] || fallback_all "no changed files reported (empty/unknown change set)"

go_files=()
for f in "$@"; do
    case "$(basename -- "$f")" in
        go.mod|go.sum) fallback_all "$f changed" ;;
    esac
    case "$f" in
        *.go) go_files+=("$f") ;;
    esac
done
[ "${#go_files[@]}" -gt 0 ] || fallback_all "no .go files in the change set"

changed_pkgs="$(mktemp "${TMPDIR:-/tmp}/commandem-vet-changed.XXXXXX")" || fallback_all "mktemp failed"
alldeps="$(mktemp "${TMPDIR:-/tmp}/commandem-vet-alldeps.XXXXXX")" || fallback_all "mktemp failed"
vet_pkgs="$(mktemp "${TMPDIR:-/tmp}/commandem-vet-pkgs.XXXXXX")" || fallback_all "mktemp failed"
trap 'rm -f "$changed_pkgs" "$alldeps" "$vet_pkgs"' EXIT

for f in "${go_files[@]}"; do
    dir="$(dirname -- "$f")"
    if [ ! -d "$dir" ]; then
        # The file's whole directory is gone (e.g. the last file in a
        # package was deleted in this commit). Nothing left to vet there;
        # this is an expected state, not a computation failure.
        continue
    fi
    pkg="$(go list -p "$go_jobs" -f '{{.ImportPath}}' "./$dir" 2>/dev/null)" || fallback_all "could not resolve a package for $f"
    [ -n "$pkg" ] && echo "$pkg" >> "$changed_pkgs"
done
sort -u -o "$changed_pkgs" "$changed_pkgs"
[ -s "$changed_pkgs" ] || fallback_all "no changed file resolved to a package (all were in deleted directories?)"

go list -p "$go_jobs" -f '{{.ImportPath}} {{join .Deps " "}}' ./... > "$alldeps" 2>/dev/null \
    || fallback_all "go list ./... failed"
[ -s "$alldeps" ] || fallback_all "go list ./... returned nothing"

cp "$changed_pkgs" "$vet_pkgs"
while IFS= read -r line; do
    pkg="${line%% *}"
    deps=" ${line#* } "
    while IFS= read -r cp; do
        case "$deps" in
            *" $cp "*) echo "$pkg" >> "$vet_pkgs"; break ;;
        esac
    done < "$changed_pkgs"
done < "$alldeps"
sort -u -o "$vet_pkgs" "$vet_pkgs"

n_vet=$(wc -l < "$vet_pkgs" | tr -d ' ')
n_all=$(wc -l < "$alldeps" | tr -d ' ')
echo "go-vet-changed: vetting $n_vet of $n_all package(s)" >&2
xargs go vet -p "$go_jobs" < "$vet_pkgs"
