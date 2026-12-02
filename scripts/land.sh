#!/usr/bin/env bash
# Coordinator landing: merge a ref into checked-out main, then push the merge
# commit to origin/main through the installed pre-push gate. A rejected push
# leaves the local merge available for retry.
#
# usage: land.sh <ref> [msgfile]
#   msgfile: optional commit message. Its first line is used as the subject only
#   when it is already a Conventional subject within 72 characters; otherwise a
#   `chore(merge): <ref>` subject is generated and the rest of the file is kept
#   as the body.
# env (tests): LAND_REPO (default: the primary checkout), LAND_WINDOW_DIR.
#
# Mission: m-03f8638e (land.sh never leaves main mid-merge),
#          m-21b3b660 (landing merges use Conventional Commit subjects).
# Trigger 2026-11-27: a 'Merge: ...' subject over 72 characters was refused by
# the commit-msg hook, the old script swallowed the refusal (grep ... || true)
# and left the checkout mid-merge with MERGE_HEAD set.
set -uo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX

ref="${1:-}"
msgfile="${2:-}"
[ -n "$ref" ] || { echo "usage: land.sh <ref> [msgfile]" >&2; exit 2; }
if [ -z "${LAND_REPO:-}" ]; then
  LAND_REPO=$(git -C "$(dirname -- "$0")" worktree list --porcelain | sed -n '1s/^worktree //p') || exit 1
  [ -n "$LAND_REPO" ] || { echo "REFUSED: cannot find the primary checkout" >&2; exit 1; }
fi
cd "$LAND_REPO" || exit 1
[ "$(git symbolic-ref -q HEAD)" = refs/heads/main ] || {
  echo "REFUSED: land.sh requires main to be checked out" >&2; exit 1;
}

held=$(LAND_WINDOW_DIR="${LAND_WINDOW_DIR:-$HOME/Library/Application Support/commandem/write-windows}" python3 -c '
import json,glob,os,datetime
d=os.environ["LAND_WINDOW_DIR"]
now=datetime.datetime.now(datetime.timezone.utc)
for f in glob.glob(d+"/*.json"):
  w=json.load(open(f))
  if w.get("project")=="Commandem" and w.get("state")=="held" and datetime.datetime.fromisoformat(w["expires_at"].replace("Z","+00:00"))>now:
    print(w.get("reason","held"), "until", w["expires_at"])') || exit 1
[ -n "$held" ] && { echo "REFUSED: write window held: $held" >&2; exit 1; }

base="$(git rev-parse --verify 'HEAD^{commit}')" || exit 1
side="$(git rev-parse --verify --end-of-options "$ref^{commit}")" || exit 1
if ! preview="$(git merge-tree --write-tree --name-only "$base" "$side")"; then
  printf 'REFUSED: merge preflight failed for %s\n%s\n' "$ref" "$preview" >&2
  exit 1
fi

push_hook="$(git rev-parse --git-path hooks/pre-push)" || exit 1
if [ ! -x "$push_hook" ] || ! command -v pre-commit >/dev/null; then
  echo "REFUSED: landing requires the installed pre-push hook and pre-commit" >&2
  exit 1
fi
if [ "${COMMANDEM_SKIP_ROADMAP_CHECK:-}" = 1 ] ||
   [ -n "${COMMANDEM_TRAILERS_ONLY:-}${SKIP:-}" ]; then
  echo "REFUSED: landing requires all pre-push gates to be enabled" >&2
  exit 1
fi

conv='^(feat|fix|docs|test|chore|refactor|perf|build|ci|style|revert)(\([a-z0-9._/-]+\))?!?: .+'
subject=""; rest=""
if [ -n "$msgfile" ] && [ -f "$msgfile" ]; then
  subject="$(awk 'NF { print; exit }' "$msgfile")"
  rest="$(awk 'f { print; next } NF { f=1 }' "$msgfile")"
fi
if ! [[ "$subject" =~ $conv ]] || [ "${#subject}" -gt 72 ]; then
  what="${subject:-$ref}"
  [[ "$what" == "Merge: "* ]] && what="${what#Merge: }"
  [[ "$what" =~ ^chore\(merge\):\  ]] && what="${what#chore(merge): }"
  subject="chore(merge): $what"
  if [ "${#subject}" -gt 72 ]; then
    subject="${subject:0:72}"
    subject="$(printf '%s' "$subject" | sed -E 's/[[:space:][:punct:]]+$//')"
  fi
fi

tmp="$(mktemp -d "${TMPDIR:-/tmp}/land.XXXXXX")" || exit 1
trap 'rm -rf "$tmp"' EXIT
{ printf '%s\n' "$subject"; [ -n "$rest" ] && printf '\n%s\n' "$rest"; } > "$tmp/msg"

if ! out="$(git merge --no-ff -q "$side" -F "$tmp/msg" 2>&1)"; then
  printf '%s\n' "$out" >&2
  if [ -f "$(git rev-parse --git-path MERGE_HEAD)" ]; then
    git merge --abort >&2 || { echo "land.sh: git merge --abort FAILED; checkout is mid-merge" >&2; exit 3; }
  fi
  echo "land.sh: merge of '$ref' failed; merge aborted, checkout restored" >&2
  exit 1
fi

landing="$(git rev-parse --verify 'HEAD^{commit}')" || exit 1
# An already merged ref can retry a rejected push. Otherwise require the
# commit we just merged, in case another writer moved main during the merge.
if [ "$landing" = "$base" ]; then
  git merge-base --is-ancestor "$side" "$base" || exit 1
elif [ "$(git show -s --format=%P "$landing")" != "$base $side" ]; then
  echo "REFUSED: main moved during the merge; retry landing" >&2
  exit 1
fi
if ! grep -q 'go-test-all' .pre-commit-config.yaml ||
   ! grep -q 'pre-push' .pre-commit-config.yaml ||
   [ ! -f scripts/git-hooks/tested-tree.sh ]; then
  echo "REFUSED: landing requires the exact-tree pre-push gate configuration" >&2
  exit 1
fi

# Git passes this immutable source to pre-push. The hook owns serialization,
# tests its exported tree on a memo miss, and blocks transport on failure.
# A moving local main cannot change what this push sends.
if ! git push --no-follow-tags origin "$landing:refs/heads/main"; then
  echo "land.sh: push of $landing failed; local merge remains available for retry" >&2
  exit 1
fi
git log --oneline -1 "$landing" | cat
