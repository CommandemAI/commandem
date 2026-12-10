#!/usr/bin/env bash
# Fail unless a built Commandem.app ships the license and notice files
# (Apache-2.0 4(a)/4(d) plus third-party notices). Usage: check-bundle-notices.sh APP
set -u
APP="${1:?usage: check-bundle-notices.sh path/to/Commandem.app}"
rc=0
for f in LICENSE NOTICE THIRD_PARTY_NOTICES.md THIRD_PARTY_LICENSES.md TRADEMARK.md SPARKLE_LICENSE; do
  if [ -s "${APP}/Contents/Resources/${f}" ]; then echo "ok    ${f}"; else echo "MISSING ${f} in ${APP}/Contents/Resources" >&2; rc=1; fi
done
exit "${rc}"
