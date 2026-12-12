#!/bin/sh
set -eu

out=$1
version=$2
nfpm=${NFPM:-nfpm}
if ! command -v "$nfpm" >/dev/null 2>&1; then
    echo "linux-packages: nFPM is required (https://nfpm.goreleaser.com/docs/install/)" >&2
    exit 1
fi
if ! printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
    echo "linux-packages: LINUX_VERSION must be a numeric MAJOR.MINOR.PATCH" >&2
    exit 1
fi

stage=$(mktemp -d "$out/.packages.XXXXXX")
trap 'rm -rf "$stage"' EXIT
trap 'exit 1' HUP INT TERM
mkdir "$stage/tar"
install -m 0755 packaging/linux/install.sh "$stage/tar/install.sh"
install -m 0644 packaging/linux/commandem-server-user.service "$stage/tar/commandem-server-user.service"
install -m 0644 LICENSE "$stage/tar/LICENSE"
install -m 0644 THIRD_PARTY_LICENSES.md "$stage/tar/THIRD_PARTY_LICENSES.md"
install -m 0644 docs/linux.md "$stage/tar/linux.md"

for arch in amd64 arm64; do
    base=commandem-${version}-linux-${arch}
    for format in deb rpm; do
        GOARCH=$arch LINUX_VERSION=$version LINUX_BIN_DIR="$out/$arch" \
            "$nfpm" package --config packaging/linux/nfpm.yaml \
            --packager "$format" --target "$stage/$base.$format"
    done
    install -m 0755 "$out/$arch/commandem" "$out/$arch/commandem-server" "$stage/tar/"
    tar -czf "$stage/$base.tar.gz" -C "$stage/tar" .
done
for artifact in "$stage"/*.deb "$stage"/*.rpm "$stage"/*.tar.gz; do
    mv -f "$artifact" "$out/"
done
