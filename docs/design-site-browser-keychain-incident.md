---
mission_id: m-607916b1
---

# macOS keychain treatment for the site interaction checker

An owner-reported Chrome keychain popup stopped browser work. The site
interaction caller at `0df0aae` did not request `--use-mock-keychain`, while
the docs checker already did. This leaves mock-keychain unrequested by this
caller; it does not identify the installed encryption-provider branch, the
popup's requester, or a missing or damaged keychain.

Current Chromium's [macOS encryption provider][provider] checks this switch
and chooses a fake keychain instead of the real system implementation for
its encryption-key retrieval. Its [test launcher][launcher] uses the mock
switch on macOS and documents that `--password-store=basic` is a Linux
backend choice, not a Mac substitute. A separate user-data directory alone
does not eliminate the Mac encryption provider's keychain dependency.

The correction adds only the Darwin-conditional mock switch to the existing
fresh-profile site launch. The executable, other arguments, literal profile,
pipe transport, page matrix, assertions and timeouts are unchanged. The
portable source test executes the real launch statements with fake spawn and
mkdtemp only. The unchanged site must fail the named missing-switch control,
while the docs checker and non-Mac cases remain healthy; the amended site must
pass those controls and the exact one-flag difference check.

This unit does not add navigation guards, error observers, delivery probes,
a launch helper, extension flags, or product markup. It changes test storage
selection for the dedicated QA profile, not browser authority or global
Security.framework behavior. Fake source controls cannot prove which branch
the installed Chrome takes, suppress every possible keychain caller, or
certify a browser run. No browser launch is part of this unit's qualification;
further live checks remain pending a separate bounded execution decision.

[provider]: https://chromium.googlesource.com/chromium/src/+/refs/heads/main/components/os_crypt/async/browser/keychain_key_provider.mm
[launcher]: https://chromium.googlesource.com/chromium/src/+/refs/heads/main/chrome/test/base/test_launcher_utils.cc
