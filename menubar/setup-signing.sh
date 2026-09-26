#!/usr/bin/env bash
# Create a generic, local-only certificate for stable Commandem.app signing.
# Run this only when build.sh reports that no persistent identity is available.
set -euo pipefail

cd "$(dirname "$0")"
source ./signing-identity.sh

if commandem_codesign_identity >/dev/null 2>&1; then
  echo "A persistent code-signing identity is already available; no changes made."
  exit 0
fi

KEYCHAIN="$(/usr/bin/security default-keychain -d user | tr -d '"')"
if [ -z "${KEYCHAIN}" ]; then
  echo "setup-signing: no default user keychain is configured." >&2
  exit 1
fi

umask 077
TEMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/commandem-signing.XXXXXX")"
cleanup() {
  find "${TEMP_DIR}" -type f -delete 2>/dev/null || true
  rmdir "${TEMP_DIR}" 2>/dev/null || true
}
trap cleanup EXIT

KEY_FILE="${TEMP_DIR}/key.pem"
CERT_FILE="${TEMP_DIR}/cert.pem"
LABEL="Commandem Local Development"

/usr/bin/openssl req -x509 -newkey rsa:3072 -nodes -sha256 -days 3650 \
  -subj "/CN=${LABEL}/O=Commandem Local Development/OU=Local" \
  -addext 'basicConstraints=critical,CA:true' \
  -addext 'keyUsage=critical,digitalSignature,keyCertSign' \
  -addext 'extendedKeyUsage=codeSigning' \
  -keyout "${KEY_FILE}" -out "${CERT_FILE}" >/dev/null 2>&1

# Limit private-key access to Apple's signing tool. The certificate and key stay
# in the user's login keychain; no private material is written into the repo.
/usr/bin/security import "${KEY_FILE}" -k "${KEYCHAIN}" \
  -T /usr/bin/codesign >/dev/null
/usr/bin/security import "${CERT_FILE}" -k "${KEYCHAIN}" >/dev/null
/usr/bin/security add-trusted-cert -r trustRoot -p codeSign \
  -k "${KEYCHAIN}" "${CERT_FILE}" >/dev/null

if ! /usr/bin/security find-identity -v -p codesigning "${KEYCHAIN}" 2>/dev/null \
  | commandem_select_codesign_identity >/dev/null; then
  echo "setup-signing: the imported identity is not valid for code signing." >&2
  exit 1
fi

echo "Created the local-only 'Commandem Local Development' signing identity."
echo "Future Commandem.app rebuilds will keep the same TCC code requirement."
