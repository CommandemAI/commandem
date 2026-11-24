#!/usr/bin/env bash
# Build the signed Android release bundle (make android-release).
#
# The upload key belongs to the owner and never lives in this repository.
# This script only checks that a signing configuration is present, runs the
# Gradle release build (which reads the same configuration itself), and then
# refuses a bundle that is unsigned or signed with the Android debug key.
# It never prints, copies or creates key material, and never uploads.
#
# Configuration, either source:
#   environment   COMMANDEM_ANDROID_KEYSTORE            path to the upload keystore
#                 COMMANDEM_ANDROID_KEYSTORE_PASSWORD
#                 COMMANDEM_ANDROID_KEY_ALIAS
#                 COMMANDEM_ANDROID_KEY_PASSWORD
#   file          android/keystore.properties (gitignored) with
#                 storeFile, storePassword, keyAlias, keyPassword
#
# Usage: scripts/android-release.sh [--check]
#   --check   verify the configuration is present, then stop without building.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ANDROID_DIR="${COMMANDEM_ANDROID_DIR:-$ROOT/android}"
PROPS="$ANDROID_DIR/keystore.properties"
EXPECTED_ID="ai.commandem.android"
CHECK_ONLY=0

fail() {
	echo "commandem: android-release: $*" >&2
	exit 1
}

for arg in "$@"; do
	case "$arg" in
	--check) CHECK_ONLY=1 ;;
	*) fail "unknown argument $arg (usage: android-release.sh [--check])" ;;
	esac
done

# prop NAME: the value of NAME in keystore.properties, or empty.
prop() {
	[ -f "$PROPS" ] || return 0
	sed -n "s/^[[:space:]]*$1[[:space:]]*=[[:space:]]*//p" "$PROPS" | tail -n 1
}

env_names=(COMMANDEM_ANDROID_KEYSTORE COMMANDEM_ANDROID_KEYSTORE_PASSWORD COMMANDEM_ANDROID_KEY_ALIAS COMMANDEM_ANDROID_KEY_PASSWORD)
prop_names=(storeFile storePassword keyAlias keyPassword)

env_set=0
for name in "${env_names[@]}"; do
	[ -n "${!name:-}" ] && env_set=$((env_set + 1))
done

missing=()
keystore=""
if [ "$env_set" -gt 0 ]; then
	for name in "${env_names[@]}"; do
		[ -n "${!name:-}" ] || missing+=("$name")
	done
	keystore="${COMMANDEM_ANDROID_KEYSTORE:-}"
elif [ -f "$PROPS" ]; then
	for name in "${prop_names[@]}"; do
		[ -n "$(prop "$name")" ] || missing+=("$name")
	done
	keystore="$(prop storeFile)"
	case "$keystore" in
	/* | "") ;;
	*) keystore="$ANDROID_DIR/$keystore" ;;
	esac
else
	{
		echo "commandem: android-release: no upload key is configured, so no release bundle was built."
		echo "  Set all four environment variables:"
		printf '    %s\n' "${env_names[@]}"
		echo "  or create $PROPS (gitignored) with:"
		printf '    %s=...\n' "${prop_names[@]}"
		echo "  The upload key is held by the owner. Do not create a new one for an app already registered in Play."
	} >&2
	exit 1
fi

if [ "${#missing[@]}" -gt 0 ]; then
	fail "the signing configuration is incomplete: missing ${missing[*]}"
fi
[ -f "$keystore" ] || fail "keystore file not found at the configured path"

grep -q "applicationId = \"$EXPECTED_ID\"" "$ANDROID_DIR/app/build.gradle.kts" ||
	fail "app/build.gradle.kts does not set applicationId $EXPECTED_ID, the package registered in Play"

if [ "$CHECK_ONLY" = 1 ]; then
	echo "commandem: android-release: signing configuration is present"
	exit 0
fi

# Secrets reach Gradle through the environment or the properties file,
# never through the command line (which other processes can read).
(cd "$ANDROID_DIR" && nice -n 10 ./gradlew bundleRelease --no-daemon --max-workers=2 \
	-Pkotlin.compiler.execution.strategy=in-process)

BUNDLE="$ANDROID_DIR/app/build/outputs/bundle/release/app-release.aab"
[ -f "$BUNDLE" ] || fail "the build finished but $BUNDLE does not exist"

JARSIGNER="jarsigner"
[ -n "${JAVA_HOME:-}" ] && [ -x "$JAVA_HOME/bin/jarsigner" ] && JARSIGNER="$JAVA_HOME/bin/jarsigner"
report="$("$JARSIGNER" -verify -verbose -certs "$BUNDLE" 2>&1 || true)"
if ! grep -q "jar verified" <<<"$report"; then
	fail "the bundle is not signed (jarsigner did not verify it)"
fi
if grep -q "CN=Android Debug" <<<"$report"; then
	fail "the bundle is signed with the Android debug key, not the upload key"
fi

echo "commandem: android-release: signed bundle for $EXPECTED_ID at $BUNDLE"
echo "commandem: android-release: nothing was uploaded. Uploading to Play needs the owner's approval."
