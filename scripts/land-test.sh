#!/usr/bin/env bash
# Tests scripts/land.sh in a throwaway repo (never the real checkout).
# Usage: scripts/land-test.sh [path-to-land.sh]
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
land="${1:-$here/land.sh}"
hook="$here/git-hooks/commit-msg"
D="$(mktemp -d /tmp/land-test.XXXXXX)"
trap 'rm -rf "$D"' EXIT
fail=0
ok() { echo "ok   - $1"; }
bad() { echo "FAIL - $1"; fail=1; }

mkrepo() { # $1 = dir; main with one commit, branch 'feat-long' with one commit
  git init -q -b main "$1" && cd "$1" || exit 1
  git config user.email t@example.invalid; git config user.name t
  git config core.hooksPath "$D/hooks"
  echo a > a; git add a; git commit -q -m "chore: base"
  git checkout -q -b "$2"; echo b > b; git add b; git commit -q -m "feat: work"
  git checkout -q main
}
mkdir -p "$D/hooks" "$D/windows"; cp "$hook" "$D/hooks/commit-msg"

# 1. An over-long Merge subject must fail loudly or be fixed, never leave a mid-merge.
long='agent/claude-7-a-very-long-branch-name-that-pushes-the-subject-over-seventy-two-characters'
mkrepo "$D/r1" "$long"
printf 'Merge: %s\n\nbody line\n' "$long" > "$D/m1"
LAND_REPO="$D/r1" LAND_WINDOW_DIR="$D/windows" "$land" "$long" "$D/m1" >"$D/o1" 2>&1; rc=$?
cd "$D/r1"
[ ! -f .git/MERGE_HEAD ] && ok "no MERGE_HEAD left after over-long subject" || bad "checkout left mid-merge"
s="$(git log -1 --format=%s)"
if [ "$rc" = 0 ]; then
  [[ "$s" == chore\(merge\):* ]] && [ "${#s}" -le 72 ] && ok "generated subject within 72: $s" || bad "subject not Conventional/<=72: '$s'"
  [ "$(git log -1 --format=%P | wc -w | tr -d ' ')" = 2 ] && ok "is a merge commit" || bad "not a merge commit"
else
  bad "land.sh failed on a fixable over-long subject (rc=$rc): $(cat "$D/o1")"
fi

# 2. A hook refusal must exit nonzero, say so, and abort the merge cleanly.
mkrepo "$D/r2" side
cat > "$D/hooks/commit-msg" <<'H'
#!/bin/sh
echo "commit-msg REFUSED: test" >&2
exit 1
H
chmod +x "$D/hooks/commit-msg"
head="$(git -C "$D/r2" rev-parse HEAD)"
LAND_REPO="$D/r2" LAND_WINDOW_DIR="$D/windows" "$land" side >"$D/o2" 2>&1; rc=$?
cd "$D/r2"
[ "$rc" != 0 ] && ok "nonzero exit on hook refusal (rc=$rc)" || bad "exit 0 despite hook refusal"
[ ! -f .git/MERGE_HEAD ] && ok "merge aborted (no MERGE_HEAD)" || bad "left mid-merge after refusal"
[ "$(git rev-parse HEAD)" = "$head" ] && [ -z "$(git status --porcelain)" ] && ok "main unchanged and clean" || bad "main moved or dirty"
grep -q "REFUSED" "$D/o2" && ok "refusal is reported on output" || bad "refusal swallowed"

# 3. A held write window still refuses.
cp "$hook" "$D/hooks/commit-msg"
mkrepo "$D/r3" side3
exp="$(python3 -c 'import datetime;print((datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(hours=1)).strftime("%Y-%m-%dT%H:%M:%SZ"))')"
printf '{"project":"Commandem","state":"held","expires_at":"%s","reason":"t"}' "$exp" > "$D/windows/w.json"
LAND_REPO="$D/r3" LAND_WINDOW_DIR="$D/windows" "$land" side3 >"$D/o3" 2>&1; rc=$?
[ "$rc" != 0 ] && grep -q "write window held" "$D/o3" && ok "held write window refuses" || bad "write window not honored"
rm -f "$D/windows/w.json"

# 4. Happy path: a short Conventional message is kept verbatim.
printf 'chore(merge): land side3\n' > "$D/m4"
LAND_REPO="$D/r3" LAND_WINDOW_DIR="$D/windows" "$land" side3 "$D/m4" >"$D/o4" 2>&1; rc=$?
[ "$rc" = 0 ] && [ "$(git -C "$D/r3" log -1 --format=%s)" = "chore(merge): land side3" ] && ok "happy path keeps a valid subject" || bad "happy path failed: $(cat "$D/o4")"

exit $fail
