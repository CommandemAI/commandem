#!/bin/sh
# Web dist guard: refuse a commit that stages web/src or web/package*.json
# without a matching web/dist.
# Trigger: e2f33d0bb2 changed web/src without regenerating web/dist; only the
# full suite (TestWebClientDistInSync) caught it, a day later.
# Mechanism: rebuild the bundle into a scratch dir with the same generator the
# test uses and byte-compare it to the STAGED web/dist blobs. pre-commit passes
# filenames only for matching paths, so a commit that does not touch web/src
# or web/package*.json never reaches this script (no args: exit at once).
# The generator reads the working tree; stage what you build.
# Escape hatch, disclosed: COMMANDEM_SKIP_WEB_DIST_CHECK=1 git commit ...
# COMMANDEM_WEB_DIST_GEN overrides the generator command (it gets the output
# directory as its last argument); the e2e test uses it with a fake.
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX
[ "${COMMANDEM_SKIP_WEB_DIST_CHECK:-}" = 1 ] && exit 0
[ "$#" -gt 0 ] || exit 0
root=$(git rev-parse --show-toplevel) || exit 0
cd "$root" || exit 0
if [ ! -d web/node_modules/react ]; then
    echo "web-dist-guard: web/node_modules is not installed, so web/dist cannot be checked." >&2
    echo "web-dist-guard: run npm install in web/ (a one-time step per checkout), then commit again." >&2
    exit 1
fi
scratch=$(mktemp -d "${TMPDIR:-/tmp}/web-dist-guard.XXXXXX") || exit 1
trap 'rm -rf "$scratch"' EXIT
gen=${COMMANDEM_WEB_DIST_GEN:-go run ./web/gen -out}
if ! sh -c "$gen \"\$1\"" sh "$scratch" >"$scratch.log" 2>&1; then
    echo "web-dist-guard: could not build the web client (npm install in web/ first?):" >&2
    sed 's/^/  /' "$scratch.log" >&2
    rm -f "$scratch.log"
    exit 1
fi
rm -f "$scratch.log"
bad=""
for f in app.js app.css app.js.gz app.css.gz; do
    if ! git show ":web/dist/$f" 2>/dev/null | cmp -s - "$scratch/$f"; then
        bad="$bad web/dist/$f"
    fi
done
if [ -n "$bad" ]; then
    echo "web-dist-guard: web/src or web/package*.json is staged but the staged web/dist is out of date:$bad" >&2
    echo "web-dist-guard: run go generate ./web/... and stage web/dist." >&2
    exit 1
fi
exit 0
