#!/bin/sh
set -eu

if [ "$(uname -s)" != Linux ] || [ "$(id -u)" -eq 0 ]; then
    echo "install.sh: run as your regular user on Linux" >&2
    exit 1
fi

src=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
bin=${HOME:?}/.local/bin
units=${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user
for file in commandem commandem-server commandem-server-user.service; do
    if [ ! -f "$src/$file" ]; then
        echo "install.sh: missing $src/$file (extract the full release tarball first)" >&2
        exit 1
    fi
done

mkdir -p "$bin" "$units"
stage=$(mktemp -d "$bin/.commandem.XXXXXX")
unit=
trap 'rm -rf "$stage"; [ -z "$unit" ] || rm -f "$unit"' EXIT
trap 'exit 1' HUP INT TERM
unit=$(mktemp "$units/.commandem-server.XXXXXX")
install -m 0755 "$src/commandem" "$src/commandem-server" "$stage/"
sed 's|^ExecStart=/usr/bin/commandem-server |ExecStart="%h/.local/bin/commandem-server" |' \
    "$src/commandem-server-user.service" > "$unit"
chmod 0644 "$unit"
mv -f "$stage/commandem" "$stage/commandem-server" "$bin/"
mv -f "$unit" "$units/commandem-server.service"
printf 'Installed Commandem to %s\n' "$bin"
printf 'See linux.md for configuration and startup.\n'
