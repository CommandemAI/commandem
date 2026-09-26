#!/usr/bin/env bash
# Shared code-signing identity selection for the local Commandem.app build.
#
# TCC stores Accessibility and Screen Recording grants against an app's code
# requirement. An ad-hoc signature includes the build's changing code hash, so
# every rebuild stops matching the stored grant. A certificate-backed signature
# has a stable designated requirement and survives ordinary rebuilds.

commandem_select_codesign_identity() {
  local identities selected prefix
  identities="$(cat)"

  # A repository-specific local certificate is the least surprising default.
  # Otherwise use Apple's development identities before distribution identities:
  # this script builds a local app and never notarizes or publishes it.
  for prefix in \
    'Commandem Local Development' \
    'Apple Development:' \
    'Mac Developer:' \
    'Developer ID Application:'
  do
    selected="$(printf '%s\n' "${identities}" | awk -v prefix="${prefix}" '
      index($0, "\"" prefix) > 0 { print $2; exit }
    ')"
    if [ -n "${selected}" ]; then
      printf '%s\n' "${selected}"
      return 0
    fi
  done

  return 1
}

commandem_codesign_identity() {
  if [ -n "${COMMANDEM_CODESIGN_IDENTITY:-}" ]; then
    printf '%s\n' "${COMMANDEM_CODESIGN_IDENTITY}"
    return 0
  fi

  /usr/bin/security find-identity -v -p codesigning 2>/dev/null \
    | commandem_select_codesign_identity
}
