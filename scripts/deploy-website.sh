#!/bin/sh
# Run only after completing the website release checklist and securing approval.
set -eu

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"

python3 scripts/verify-site.py
python3 scripts/verify_site_package.py
exec wrangler pages deploy dist --project-name polaris-gallery --branch main
