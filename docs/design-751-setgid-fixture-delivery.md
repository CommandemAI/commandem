---
mission_id: m-065a6f45
---
# Archive setup special-mode fixture delivery

Bounded task `t-e71a8541` investigates the inherited
`TestArchiveSetupUnsafeObjectsRemainUnchanged/parent_setgid` failure and its
parent test. These are two failed test nodes from one leaf, not two independent
defects. Existing archive setup task `t-0ad031de` remains done.

Private criteria version 3 was frozen before test authoring, SHA-256
`f088955372eab0cbbd7a26ab83fd8a9b85b0f3ee0f9b59f46ebae096c293abce`,
under `/private/var/tmp/cm-setgid-delivery-inventory-20261018/`.

Current `archiveSetupDirectory` creates a directory and requests its mode with
`Chmod` but does not verify the resulting special bit. The production parent
predicate separately rejects every special mode bit and group/world-write.
A successful syscall does not prove delivery of the requested fixture state.
This is a hypothesis about the instrument, not a convicted permission bypass.

The diagnostic is test-only. Private observational source overlays record the
original helper after successful Mkdir and Chmod, and the exact native FileInfo
at the unchanged predicate entry. Callbacks only append bounded observations or
errors; they never change control flow, modes, supplied metadata or decisions.
Removing observer calls restores both source preimages exactly. Two independent
owned helpers set their own explicit masks, 022 and 077, rather than changing
the test parent's process mask. Requested modes, Go/native mode bits, numeric
identity and every predicate entry are retained with actual before/after trees
and API receipts. No owner directory or permission is changed.

Observation-test PASS means capture only. Missing special-bit delivery remains
`INVALID_FIXTURE_DELIVERY` with no policy grade, including any actual created
leaf in its receipt. A disagreement between Go and native mode bits stops the
diagnosis as UNKNOWN. The unchanged historical test result remains separate.
Healthy, sticky and group-write arms and pure copied-FileInfo predicate controls
distinguish delivery from enforcement. A private omission of only the
special-bit predicate must reject the instrument through actual failed
setgid/sticky assertions while healthy and group-write remain healthy.

The V3/V4 diagnostic scope initially excluded fixture repair. The later V5
section records the separately approved fixture-only treatment. No skip of an
existing assertion, production predicate change, repository-wide suite claim,
ACL certificate or cross-platform runtime conclusion is part of this unit.

## Measured result on the validation host

The unchanged original leaf failed under both explicit masks. In the private
V3 capture, the requested setgid bit was absent after the original helper's
successful Chmod, immediately before the API, and at the real predicate entry.
Go FileMode and native Stat.Mode agreed. The actual API-created leaf is retained
as an effect of an undelivered fixture, not graded as a permission bypass.
Sticky and group-write opposites were delivered and refused; healthy creation
passed. The unmodified pure predicate passed all five test nodes; privately
omitting its special-bit check caused the setgid and sticky assertions plus
parent to fail, with healthy and group-write assertions still passing.

Approved amendment V4 (private SHA-256
`a2d031d822280d850f9dd731eb09d1eac900bd850ffe66b06d238ffa4cd265ea`)
made the diagnostic explicit opt-in with a separately supplied private report
directory. Ordinary runs skip diagnostic capture while keeping the pure
predicate controls active. Invalid report admission and missing observers were
seen fail. Children use bounded output/context/WaitDelay, exact Start/Wait and
immutable exclusive reports; only ESRCH is recorded as PID absence.

One further explicit-022 helper compared four fresh private arms. The two
inherited-group arms retained the group's identity; the setgid request again
lost its bit. Changing only each matching arm's newly owned base directory to
the process's current effective group (Chown with UID unchanged) preserved its
UID, device and inode, delivered that group to the original helper's parent,
and delivered the setgid bit after Chmod. Both mode representations agreed.
The unchanged production predicate then refused it with `storage_mode`, created
nothing and left the complete private tree unchanged. Both healthy arms still
created exactly one 0700 leaf. The capture helper and outer runner ended
naturally; Wait succeeded and the exact helper PID check returned ESRCH.

This discriminates a fixture group-delivery mechanism on this host. It does
not establish a universal kernel rule, a supplementary-group policy, an ACL
certificate, or a production defect. At the end of V4, the existing fixture and security predicate remained
byte-identical. Fixture repair required a separately reviewed scope and matching
controls, subsequently approved as V5 below. No production predicate change or
existing-test skip was made.
Raw V3/V4 receipts, the failed original tests and observational overlay
preimages remain under the private study directory named above.

## V5: fixture treatment and unskipped native qualification

After reviewing the actual V4 contrast, the root approved a separately bounded
fixture-only treatment. V5 criteria were frozen before editing, SHA-256
`45d72afd31cca1a2728839f6ab744bd463faf93466ffb5e1d319dbcbb8313a36`.
The sole existing-source change is inside the `parent_setgid` prepare closure:
change only its fresh private base to the current effective group, retain the
original directory helper, then require observed parent GID to match and the
actual setgid bit to be present. Preparation refusal or undelivered state FAILS;
there is no native-test skip. The original production predicate, refusal,
not-created receipt and unchanged-tree assertions remain unchanged. Reversing
only the 13 added lines recovers the original failed fixture bytes exactly.

Both exact native-leaf runs passed (leaf plus parent: two nodes each), under
explicit 022 and 077. Privately omitting only production special-bit rejection
made that now-delivered native leaf fail at the original policy assertion
(`storage_mode` expected, nil received), rather than in fixture preparation.
Restoration passed the entire original unsafe-object parent and its opposites
(14 nodes), plus the always-on copied-FileInfo predicate control (five nodes).
The new diagnostic additionally checks UNKNOWN before requiring all four arm
labels and checks every parent's post-Mkdir group against its prepared base.
Actual V4 data already satisfied these assertions.

Complete affected-package normal testing passed 686 test nodes, with three
explicit diagnostic/helper skips and no failure. Those skips are only the
opt-in capture, opt-in group contrast and owned helper; they do not skip the
original native permission test. The first complete race attempt was
NONACCEPTING/incomplete: its runner's 75-second package deadline expired in
`TestPortablePreviewExactPayloadBound` during secret-regexp scanning after 567
completed passing nodes and three diagnostic skips. No completed test-failure
node or data-race report appeared before that package timeout; that is not a
race pass. One unchanged-source race retry was approved with a 300-second suite
bound and 360-second outer bound. This adjusts the runner budget, not any test
assertion or individual product deadline; no load-cause claim is made.

Focused archive setup CLI tests passed 68 nodes; archive setup E2E plus the
numbered-design Mission-ID gate passed 62 nodes. Both had no skips or failures.
Scoped package vet and build exited zero. No repository-wide suite, real account/provider, native UI, install, push or
restart was exercised.

The unchanged complete race retry also timed out at its five-minute package
bound, again after 567 completed passing nodes and three diagnostic skips. The
same unrelated exact-payload preview test was active in secret-regexp scanning.
Both full-package race runs remain NONACCEPTING and the original full-package
race criterion was NOT met. No third full-package retry was made. The root then
approved narrower affected-source qualification for this fixture-only unit:
`-race -run ^TestArchiveSetup` passed 66 nodes with the same three explicit
diagnostic/helper skips, no failure and no race report, in 2.861 seconds. The
native permission test remained unskipped. This is an affected-setup race pass,
not a complete-package race pass, and no reason for the slow payload scan is
asserted. All outer commands were waited and their owned groups absent; neither
outer timeout nor emergency group signal was needed. The failed race package
self-timeouts and their raw stacks remain in the private evidence.
