#!/bin/sh
# Fails when a Commandem self-license claim says MIT. Commandem is Apache-2.0
# (owner 2026-12-09). Third-party notices, vendored code and dated history are
# not scanned. Usage: check_self_license.sh [root]
root="${1:-.}"
cd "$root" || exit 2
files="README.md NOTICE CONTRIBUTING.md TRADEMARK.md packaging/npm/package.json packaging/pypi/pyproject.toml web/package.json extensions/raycast/package.json"
bad=0
for f in $files; do
  [ -f "$f" ] || continue
  if grep -nE -i '\bMIT\b' "$f" | grep -v -i -E 'third-party|THIRD_PARTY|components under MIT|MIT, BSD'; then
    echo "FAIL: $f claims MIT for Commandem itself" >&2
    bad=1
  fi
done
head -3 LICENSE | grep -q 'Apache License' || { echo "FAIL: LICENSE is not Apache 2.0" >&2; bad=1; }
grep -q 'Apache-2.0' web/package.json || { echo "FAIL: web/package.json license is not Apache-2.0" >&2; bad=1; }
[ "$bad" = 0 ] && echo "ok: self-license claims say Apache-2.0"
exit "$bad"
