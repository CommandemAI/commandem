#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
for file in nfpm.yaml commandem-server.service commandem-server-user.service; do
    if [ ! -f "packaging/linux/$file" ]; then
        echo "Linux packaging fixture missing: packaging/linux/$file" >&2
        exit 1
    fi
done
exec ./scripts/go-toolchain.sh test ./packaging/linux
