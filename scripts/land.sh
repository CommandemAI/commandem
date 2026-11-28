#!/usr/bin/env bash
# Coordinator landing: merge a ref into the checked-out main with a Conventional
# `chore(merge): ...` subject. Refuses during a held write window or on
# conflicts, and never leaves the checkout mid-merge.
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
cd "${LAND_REPO:-/Users/scarcrux/Code/Commandem}" || exit 1

held=$(LAND_WINDOW_DIR="${LAND_WINDOW_DIR:-$HOME/Library/Application Support/commandem/write-windows}" python3 -c '
import json,glob,os,datetime
d=os.environ["LAND_WINDOW_DIR"]
now=datetime.datetime.now(datetime.timezone.utc)
for f in glob.glob(d+"/*.json"):
  w=json.load(open(f))
  if w.get("project")=="Commandem" and w.get("state")=="held" and datetime.datetime.fromisoformat(w["expires_at"].replace("Z","+00:00"))>now:
    print(w.get("reason","held"), "until", w["expires_at"])')
[ -n "$held" ] && { echo "REFUSED: write window held: $held" >&2; exit 1; }

C=$(git merge-tree --write-tree --name-only HEAD "$ref" | sed -n 2p)
[ -n "$C" ] && { echo "REFUSED: conflicts: $C" >&2; exit 1; }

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

tmp="$(mktemp -d "${TMPDIR:-/tmp}/land.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT
{ printf '%s\n' "$subject"; [ -n "$rest" ] && printf '\n%s\n' "$rest"; } > "$tmp/msg"

if ! out="$(git merge --no-ff -q "$ref" -F "$tmp/msg" 2>&1)"; then
  printf '%s\n' "$out" >&2
  if [ -f "$(git rev-parse --git-path MERGE_HEAD)" ]; then
    git merge --abort >&2 || { echo "land.sh: git merge --abort FAILED; checkout is mid-merge" >&2; exit 3; }
  fi
  echo "land.sh: merge of '$ref' failed; merge aborted, checkout restored" >&2
  exit 1
fi
git log --oneline -1 | cat
