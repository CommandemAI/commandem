#!/usr/bin/env bash
# Archive the iOS app and upload it to App Store Connect for TestFlight.
#
#   scripts/ios_testflight.sh            # archive + upload
#   scripts/ios_testflight.sh --archive  # archive only (no upload)
#
# Credentials never live in the repository. They come from a local env file
# (default ~/.appstoreconnect/commandem.env, mode 0600) or the environment:
#   ASC_KEY_PATH       path to the App Store Connect API key (.p8)
#   ASC_KEY_ID         its Key ID
#   ASC_ISSUER_ID      the account's Issuer ID
#   IOS_DEVELOPMENT_TEAM  the organization Team ID that owns the app
# The API key lets xcodebuild create the distribution profile and upload
# without an Xcode account sign-in or an Apple ID password.
#
# Automatic signing archives with a DEVELOPMENT profile and re-signs for the
# App Store on export, so the team needs at least one registered device
# ("Your team has no devices", 2026-10-13 first run). Forcing the Apple
# Distribution identity instead conflicts with automatic signing (second
# run), so register a device once (Xcode does it when a phone is connected,
# or the App Store Connect API) and keep automatic signing.
#
# Export signs MANUALLY with the local Apple Distribution certificate and
# the "Commandem App Store" profile: automatic export uses Apple's cloud-
# managed signing, which an App Manager API key may not use ("Cloud signing
# permission error", 2026-10-13). The profile was created once through the
# App Store Connect API for that certificate; recreate it the same way if it
# expires or the certificate is renewed.
#
# The build number is a UTC timestamp (YYYYMMDDHHMM), so every upload is
# strictly greater than the last without a committed counter. The marketing
# version stays MARKETING_VERSION in ios/project.yml.
set -euo pipefail
cd "$(dirname "$0")/.."

env_file="${ASC_ENV_FILE:-$HOME/.appstoreconnect/commandem.env}"
if [ -f "$env_file" ]; then
    perms="$(stat -f '%Lp' "$env_file" 2>/dev/null || stat -c '%a' "$env_file")"
    case "$perms" in
        600|400) ;;
        *) echo "ios_testflight: $env_file must be mode 0600 (is $perms)" >&2; exit 1 ;;
    esac
    # shellcheck disable=SC1090
    . "$env_file"
fi

archive_only=0
[ "${1:-}" = "--archive" ] && archive_only=1

missing=""
for v in ASC_KEY_PATH ASC_KEY_ID ASC_ISSUER_ID IOS_DEVELOPMENT_TEAM; do
    [ -n "${!v:-}" ] || missing="$missing $v"
done
if [ -n "$missing" ]; then
    echo "ios_testflight: missing$missing (set them in $env_file)" >&2
    exit 1
fi
ASC_KEY_PATH="${ASC_KEY_PATH/#\~/$HOME}"
[ -f "$ASC_KEY_PATH" ] || { echo "ios_testflight: key file not found: $ASC_KEY_PATH" >&2; exit 1; }

build_number="$(date -u +%Y%m%d%H%M)"
out="ios/build-testflight"
archive="$out/Commandem.xcarchive"
rm -rf "$out"
mkdir -p "$out"

auth=(-allowProvisioningUpdates
      -authenticationKeyPath "$ASC_KEY_PATH"
      -authenticationKeyID "$ASC_KEY_ID"
      -authenticationKeyIssuerID "$ASC_ISSUER_ID")

echo "ios_testflight: generating the project"
IOS_DEVELOPMENT_TEAM="$IOS_DEVELOPMENT_TEAM" scripts/ios_device.py generate >/dev/null

echo "ios_testflight: archiving build $build_number"
xcodebuild -project ios/Commandem.xcodeproj -scheme Commandem \
    -configuration Release -destination 'generic/platform=iOS' \
    -archivePath "$archive" archive "${auth[@]}" \
    DEVELOPMENT_TEAM="$IOS_DEVELOPMENT_TEAM" CODE_SIGN_STYLE=Automatic \
    CURRENT_PROJECT_VERSION="$build_number" \
    > "$out/archive.log" 2>&1 || {
        echo "ios_testflight: archive failed; last lines of $out/archive.log:" >&2
        grep -E 'error:|\*\* ARCHIVE' "$out/archive.log" | tail -20 >&2
        exit 1
    }

if [ "$archive_only" = 1 ]; then
    echo "ios_testflight: archived $archive (build $build_number); upload skipped"
    exit 0
fi

plist="$out/ExportOptions.plist"
cat > "$plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>method</key><string>app-store-connect</string>
    <key>destination</key><string>upload</string>
    <key>teamID</key><string>$IOS_DEVELOPMENT_TEAM</string>
    <key>signingStyle</key><string>manual</string>
    <key>signingCertificate</key><string>Apple Distribution</string>
    <key>provisioningProfiles</key>
    <dict><key>app.commandem.ios</key><string>Commandem App Store</string></dict>
    <key>uploadSymbols</key><true/>
    <key>manageAppVersionAndBuildNumber</key><false/>
</dict>
</plist>
PLIST

echo "ios_testflight: uploading build $build_number to App Store Connect"
xcodebuild -exportArchive -archivePath "$archive" \
    -exportOptionsPlist "$plist" -exportPath "$out/export" \
    -authenticationKeyPath "$ASC_KEY_PATH" -authenticationKeyID "$ASC_KEY_ID" \
    -authenticationKeyIssuerID "$ASC_ISSUER_ID" \
    > "$out/upload.log" 2>&1 || {
        echo "ios_testflight: upload failed; last lines of $out/upload.log:" >&2
        grep -E 'error|Error|\*\* EXPORT' "$out/upload.log" | tail -20 >&2
        exit 1
    }
echo "ios_testflight: uploaded build $build_number. Apple processes it (usually 5-30 minutes) before it appears in TestFlight."
