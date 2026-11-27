#!/bin/sh
# Generate the Kotlin contract classes from contract/schema/*.v1.json.
#
# Usage: generate-contract-kotlin.sh <schema-dir> <out-dir>
#
# Output is staged in a private directory inside <out-dir> and moved into
# place only after EVERY schema generated. On any failure the existing files
# in <out-dir> are left untouched (tracked files are never deleted), the
# failing schema is named on stderr, and the exit status is non-zero.
# Trigger: 2026-11-27, one schema failing used to leave tracked files deleted
# because the old recipe removed *.kt before generating.
set -u
schema_dir=${1:?usage: generate-contract-kotlin.sh <schema-dir> <out-dir>}
out_dir=${2:?usage: generate-contract-kotlin.sh <schema-dir> <out-dir>}
# Pinned: quicktype 23.0.170 crashes ("s.codePointAt is not a function") on a
# numeric "const" (org_board_view's schema_version); 24.0.0 fixes it and
# emits byte-identical output for every other schema.
QUICKTYPE=${COMMANDEM_QUICKTYPE_PKG:-quicktype@24.0.0}

mkdir -p "$out_dir" || exit 1
stage=$(mktemp -d "$out_dir/.stage.XXXXXX") || exit 1
trap 'rm -rf "$stage"' EXIT HUP INT TERM

n=0
for f in "$schema_dir"/*.v1.json; do
	[ -e "$f" ] || { echo "commandem: no schemas found in $schema_dir" >&2; exit 1; }
	name=$(basename "$f" .v1.json)
	echo "commandem: generating Kotlin for $name"
	npx --yes "$QUICKTYPE" "$f" \
		--src-lang schema --lang kotlin --framework kotlinx \
		--package "app.commandem.android.contract.$name" \
		--all-properties-optional \
		-o "$stage/$name.kt" </dev/null || {
		echo "commandem: quicktype failed for $name (npx/network unavailable? see docs/design-api-contract.md section 5); $out_dir left unchanged" >&2
		exit 1
	}
	[ -s "$stage/$name.kt" ] || { echo "commandem: quicktype wrote no output for $name; $out_dir left unchanged" >&2; exit 1; }
	n=$((n + 1))
done

# All schemas succeeded: drop outputs of schemas that no longer exist, then
# move each new file into place (same filesystem, atomic per file).
for old in "$out_dir"/*.kt; do
	[ -e "$old" ] || continue
	[ -e "$stage/$(basename "$old")" ] || rm -f "$old"
done
for new in "$stage"/*.kt; do
	mv -f "$new" "$out_dir/$(basename "$new")" || { echo "commandem: could not install $new" >&2; exit 1; }
done
echo "commandem: wrote $n files to $out_dir"
