#!/usr/bin/env bash
# Tests scripts/land.sh in a throwaway repo (never the real checkout).
# Usage: scripts/land-test.sh [path-to-land.sh]
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
land="${1:-$here/land.sh}"
land="$(cd "$(dirname "$land")" && pwd)/$(basename "$land")"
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
  echo a > a
  mkdir -p scripts/git-hooks
  cp "$here/git-hooks/tested-tree.sh" scripts/git-hooks/
  printf '# fixture go-test-all pre-push\n' > .pre-commit-config.yaml
  git add a scripts .pre-commit-config.yaml
  git commit -q -m "chore: base"
  git update-ref refs/remotes/origin/main HEAD
  git checkout -q -b "$2"; echo b > b; git add b; git commit -q -m "feat: work"
  git checkout -q main
}
# Use the real push hook and memo helper with a synthetic pre-commit runner.
# The Git shim exercises the pre-push protocol without invoking git push.
export LAND_TEST_GIT="$(command -v git)" LAND_TEST_DIR="$D"
export HOME="$D/home" COMMANDEM_HOME="$D/support" COMMANDEM_SUPPORT_DIR="$D/support"
export XDG_CONFIG_HOME="$D/home/config" XDG_DATA_HOME="$D/home/data"
export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null
export COMMANDEM_TESTED_TREE_TOOLCHAIN=land-fixture
unset COMMANDEM_FORCE_TESTS COMMANDEM_SKIP_ROADMAP_CHECK COMMANDEM_TRAILERS_ONLY SKIP
mkdir -p "$D/hooks" "$D/windows" "$D/bin" "$HOME"
cp "$hook" "$D/hooks/commit-msg"
cp "$here/git-hooks/pre-push" "$D/hooks/pre-push"
chmod +x "$D/hooks/pre-push"
cat > "$D/bin/git" <<'H'
#!/usr/bin/env bash
set -eu
git="$LAND_TEST_GIT"
if [ "${1:-}" != push ]; then
  exec "$git" "$@"
fi
[ "$#" = 4 ] && [ "$2" = --no-follow-tags ] &&
  [ "$3" = origin ] && [ "${4#*:}" = refs/heads/main ]
source_ref="${4%%:*}"
sha="$("$git" rev-parse --verify "$source_ref^{commit}")"
[ "$source_ref" = "$sha" ] || { echo "fixture expected an immutable push source" >&2; exit 1; }
base="$("$git" rev-parse refs/remotes/origin/main)"
printf '%s %s refs/heads/main %s\n' "$source_ref" "$sha" "$base" |
  "$LAND_TEST_DIR/hooks/pre-push" origin fixture
printf '%s\n' "$sha" >> "$LAND_TEST_DIR/pushed"
H
cat > "$D/bin/pre-commit" <<'H'
#!/usr/bin/env bash
set -eu
[ "$*" = "run --hook-stage pre-push --all-files" ]
printf '%s %s %s\n' "$(git rev-parse HEAD)" "$(git rev-parse 'HEAD^{tree}')" "${SKIP:-run}" >> "$LAND_TEST_DIR/gated"
if [ -f "$LAND_TEST_DIR/reject" ]; then
  echo "fixture gate rejected merge result" >&2
  exit 1
fi
if [ -f "$LAND_TEST_DIR/move-head" ]; then
  read -r live next < "$LAND_TEST_DIR/move-head"
  git -C "$live" merge --ff-only -q "$next"
fi
H
cat > "$D/bin/commandem" <<'H'
#!/bin/sh
[ "$1" = --internal-write-window-preflight ] || exit 1
echo commandem-write-window-preflight-v1
H
# The hook is invoked by the fixture, outside a Git push process. Supply the
# parent classification explicitly so the probe works in sandboxes without ps.
cat > "$D/bin/ps" <<'H'
#!/bin/sh
[ "$#" = 4 ] && [ "$1 $2 $3" = "-o comm= -p" ] || exit 1
echo bash
H
chmod +x "$D/bin/"*
export PATH="$D/bin:$PATH"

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

# 5. A side-branch pass must miss when a --no-ff merge adds main's changes.
# The gate rejects that new tree on its first run, so transport must stop.
mkrepo "$D/r5" side
git checkout -q side
bash scripts/git-hooks/tested-tree.sh record go > "$D/memo" || exit 1
branch_tree="$(git rev-parse 'HEAD^{tree}')"
git checkout -q main
echo trunk > trunk
git add trunk
git commit -q -m "chore: advance main"
git update-ref refs/remotes/origin/main HEAD
: > "$D/gated"
: > "$D/pushed"
touch "$D/reject"
LAND_REPO="$D/r5" LAND_WINDOW_DIR="$D/windows" "$land" side >"$D/o5" 2>&1; rc=$?
merge="$(git rev-parse HEAD)"
merge_tree="$(git rev-parse 'HEAD^{tree}')"
[ "$merge_tree" != "$branch_tree" ] &&
  [ "$(git rev-parse HEAD^2)" = "$(git rev-parse side)" ] &&
  ok "--no-ff merged tree $merge_tree differs from previously gated branch tree $branch_tree" ||
  bad "fixture did not produce the expected divergent merge"
if [ "$rc" != 0 ] && grep -q "fixture gate rejected merge result" "$D/o5" &&
   [ "$(cat "$D/gated")" = "$merge $merge_tree run" ] && [ ! -s "$D/pushed" ] &&
   ! bash scripts/git-hooks/tested-tree.sh check-tree go "$merge_tree" >/dev/null; then
  ok "mismatched branch memo runs the gate on the merge and rejects transport"
else
  bad "mismatched branch memo did not gate and reject the merge (rc=$rc): $(cat "$D/o5")"
fi
rm -f "$D/reject"

# 6. Retrying the same landing reuses the merge commit after a gate refusal.
# Advance local main mid-gate and ensure transport still uses the gated SHA.
git branch next
git checkout -q next
echo next > next
git add next
git commit -q -m "chore: concurrent landing"
next="$(git rev-parse HEAD)"
git checkout -q main
printf '%s %s\n' "$D/r5" "$next" > "$D/move-head"
: > "$D/gated"
LAND_REPO="$D/r5" LAND_WINDOW_DIR="$D/windows" "$land" side >"$D/o6" 2>&1; rc=$?
if [ "$rc" = 0 ] && [ "$(git rev-parse HEAD)" = "$next" ] &&
   [ "$(cat "$D/gated")" = "$merge $merge_tree run" ] && [ "$(cat "$D/pushed")" = "$merge" ]; then
  ok "retry pushes the gated merge SHA while main advances"
else
  bad "retry did not push the exact gated merge (rc=$rc): $(cat "$D/o6")"
fi
rm -f "$D/move-head"

# 7. A pending merge with a matching tree memo still runs the other gates.
mkrepo "$D/r7" side
git checkout -q side
bash scripts/git-hooks/tested-tree.sh record go > "$D/memo" || exit 1
git checkout -q main
: > "$D/gated"
: > "$D/pushed"
LAND_REPO="$D/r7" LAND_WINDOW_DIR="$D/windows" "$land" side >"$D/o7" 2>&1; rc=$?
merge="$(git rev-parse HEAD)"
merge_tree="$(git rev-parse 'HEAD^{tree}')"
if [ "$rc" = 0 ] && [ "$(cat "$D/gated")" = "$merge $merge_tree go-test-all" ] &&
   [ "$(cat "$D/pushed")" = "$merge" ]; then
  ok "exact tree memo skips only Go and transports the gated merge"
else
  bad "matching tree memo was not reused (rc=$rc): $(cat "$D/o7")"
fi

exit $fail
