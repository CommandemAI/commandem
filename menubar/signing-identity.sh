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

  # Prefer a real, persistent Developer ID Application certificate first: it
  # is a paid, business-issued identity meant for exactly this (signing an app
  # distributed outside the Mac App Store), it does not carry a person's name
  # the way an Apple Development cert's CN does (see the "Identity & privacy"
  # directive -- that identity ends up embedded in the shipped signature, not
  # just a commit), and -- unlike the ad-hoc fallback -- its designated
  # requirement does not change on every rebuild. The repository-local
  # self-signed certificate (created by setup-signing.sh for a machine with no
  # paid Apple Developer Program membership) is the next-best stable option.
  # Apple's personal development identities come after those: they are tied to
  # Xcode's device-provisioning workflow, not local-app distribution, and this
  # script never notarizes or publishes what it signs.
  for prefix in \
    'Developer ID Application:' \
    'Commandem Local Development' \
    'Apple Development:' \
    'Mac Developer:'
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
