#!/bin/sh
# Local validation/staging only. Never pushes, tags or changes visibility.
set -eu
cd "$(dirname "$0")/.."
exec python3 scripts/release_public.py "$@"
