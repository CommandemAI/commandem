#!/bin/sh
# release-public.sh -- stage the PUBLIC, FRESH-HISTORY copy of commandem.
#
# Why fresh history: the private repo's history predates the identity scrub
# (old blobs + rename-era commit messages carry strings the tree no longer
# does). Rather than rewrite 800+ commits, v1.0 publishes as a NEW repo whose
# history starts at one clean commit of the CURRENT tree -- the private repo
# stays the private archive. This script is the gate + the staging step; it
# NEVER pushes (creating the GitHub repo + pushing is the owner's move).
#
# Usage:
#   scripts/release-public.sh              # dry-run: run the gates, show the plan
#   scripts/release-public.sh --stage DIR  # gates, then stage the repo at DIR
#
# Gates (any hit refuses, listing the offenders):
#   1. identity/affiliation strings in the tracked tree
#   2. live-looking secret patterns in the tracked tree
#   3. tracked files that should never ship (.env, *.pem, *.key)
#   4. the archival pre-rewrite tag still existing
set -eu

cd "$(dirname "$0")/.."

MODE="dry-run"
DEST=""
if [ "${1:-}" = "--stage" ]; then
    MODE="stage"
    DEST="${2:?usage: release-public.sh --stage <dir>}"
fi

fail=0

echo "== gate 1: identity/affiliation strings in the tracked tree =="
# The patterns live OUTSIDE the repo (the scrub-replacements file's left-hand
# sides), never in this script: an embedded literal would itself put the
# scrubbed string back into the tree -- the original version of this gate made
# exactly that mistake and was then rewritten by the history scrub it fed.
REPL="$HOME/Library/Application Support/commandem/scrub-replacements.txt"
if [ ! -f "$REPL" ]; then
    echo "REFUSE: $REPL missing -- the identity gate has no patterns to check."
    echo "        (Recreate it: one 'literal==>replacement' rule per line.)"
    fail=1
elif sed 's/==>.*//' "$REPL" | grep -v '^ *$' >/tmp/relpats && \
     git grep -inF -f /tmp/relpats -- . >/tmp/relgate1 2>/dev/null; then
    echo "REFUSE: identity strings present:"; head -10 /tmp/relgate1; fail=1
else
    echo "   clean (patterns: $(wc -l < /tmp/relpats | tr -d ' ') rules from scrub-replacements.txt)"
fi

echo "== gate 2: secret patterns in the tracked tree (test fixtures excluded) =="
if git grep -nE "AIza[0-9A-Za-z_-]{35}|sk-(ant|proj|live)-?[A-Za-z0-9_-]{16,}|ghp_[A-Za-z0-9]{36}|AKIA[0-9A-Z]{16}|xox[abprs]-[A-Za-z0-9-]{10,}|-----BEGIN [A-Z ]*PRIVATE KEY" -- . \
        ':!*_test.go' ':!internal/secrets/*' ':!internal/ctxeval/*' ':!*SecretRedact*' >/tmp/relgate2 2>/dev/null; then
    echo "REFUSE: secret-looking strings outside sanctioned fixtures:"; head -10 /tmp/relgate2; fail=1
else
    echo "   clean"
fi

echo "== gate 3: never-ship files tracked =="
if git ls-files | grep -E "\.env$|\.pem$|\.key$" >/tmp/relgate3; then
    echo "REFUSE: tracked credential-shaped files:"; cat /tmp/relgate3; fail=1
else
    echo "   clean"
fi

echo "== gate 4: archival pre-rewrite tag =="
if git tag -l | grep -q "pre-scarcrux-rewrite"; then
    echo "REFUSE: the archival tag exists; delete it (git tag -d pre-scarcrux-rewrite) so it can never ride a push."; fail=1
else
    echo "   clean"
fi

[ "$fail" = 0 ] || { echo ""; echo "release-public: gates FAILED -- fix the offenders and re-run."; exit 1; }

if [ "$MODE" = "dry-run" ]; then
    echo ""
    echo "All gates pass. Dry-run only -- to stage the public repo:"
    echo "  scripts/release-public.sh --stage ../commandem-public"
    exit 0
fi

[ -e "$DEST" ] && { echo "release-public: $DEST already exists; refusing to overwrite."; exit 1; }

echo ""
echo "== staging fresh-history repo at $DEST =="
mkdir -p "$DEST"
# git archive exports exactly the TRACKED tree at HEAD -- no untracked files,
# no gitignored litter, no history.
git archive HEAD | (cd "$DEST" && tar -x)
git -C "$DEST" init -q -b master
git -C "$DEST" config user.name "Scarcrux"
git -C "$DEST" config user.email "Scarcrux@users.noreply.github.com"
git -C "$DEST" add -A
git -C "$DEST" commit -q -m "Commandem v1.0.0

Personal command center for coordinating coding work across many
projects and agents. First public release; development history predates
this repo."
echo "staged: $(git -C "$DEST" log --oneline | head -1)"
echo ""
echo "Owner's next moves (never automated):"
echo "  1. Create the public GitHub repo (e.g. Scarcrux/commandem-public or reuse a name)."
echo "  2. cd $DEST && git remote add origin <url> && git push -u origin master"
echo "  3. Tag there: git tag -a v1.0.0 -m 'v1.0.0' && git push origin v1.0.0"
