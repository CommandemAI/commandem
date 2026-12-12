#!/bin/sh
# On Apple Silicon inspect the toolchain before launching it. Asking Intel
# Go for GOHOSTARCH would already invoke Rosetta.
set -eu

if [ "$(/usr/bin/uname -s)" != Darwin ] || [ "$(/usr/sbin/sysctl -n hw.optional.arm64 2>/dev/null || true)" != 1 ]; then
    exec go "$@"
fi

go_bin=/opt/homebrew/bin/go
if [ ! -x "$go_bin" ]; then
    go_bin=$(command -v go) || {
        echo 'commandem: no native Go toolchain found; install Apple Silicon Go.' >&2
        exit 1
    }
fi
arches=$(/usr/bin/lipo -archs "$go_bin" 2>/dev/null) || arches=
case " $arches " in
    *" arm64 "*) ;;
    *)
        printf 'commandem: selected Go has no arm64 slice: %s. Install Apple Silicon Go.\n' "$go_bin" >&2
        exit 1
        ;;
esac

# Keep native builds on arm64 while honoring an explicit cross-build target.
if [ "${GOOS:-darwin}" = darwin ]; then
    export GOARCH=arm64
fi
export GOTOOLCHAIN=local
exec /usr/bin/arch -arm64 "$go_bin" "$@"
