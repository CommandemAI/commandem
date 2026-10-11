---
mission_id: m-57de6f67
---

# Shared gestures across Commandem and Pathem

Mission 661 (`m-57de6f67`). Criteria written before implementation, 2026-10-10.

Trigger: the owner identified Pathem's existing gesture system and requested a
module used by both apps. Source inspection established duplicated dominant-axis
geometry, collapsed direction strings, binding overlays and recording canvases.
Pathem's tracker retains every point; Commandem's recognizer already bounds its
trail. This is consolidation, not a new action policy or gesture mapping.

Mechanism: a standalone system-framework-only Swift package owns stroke capture,
bounded trails, binding resolution and an optional AppKit recording/practice
canvas. App adapters retain action catalogs, input ownership, origin validation,
config formats, native fallback and styling. Commandem remains the canonical
package location; Pathem carries a byte-pinned local copy so either checkout can
build independently. A manifest verifier refuses changed package bytes. Updates
are explicit copies from the canonical package, never parallel edits.

## Criteria

- S1: existing Commandem gesture tests preserve all 160 canonical strokes,
  threshold/tie/anchor behavior, fifth-segment refusal, timeouts, origin checks,
  one terminal release, cancellation and bounded chronological trail.
- S2: Pathem adapter preserves default navigation/file-flick actions, flat JSON
  overrides, empty-string unbinding, 18/44 point thresholds and first-four
  overflow. Dense streaming capture is bounded and equals the saved reducer's
  output for valid samples. Ordinary click and menu fallback stay in app code.
- S3: both apps invoke the same core and recording canvas. No sibling checkout,
  network package, credential or executable is needed to build the package.
- S4: recording previews before release, emits at most one callback, invokes no
  app action, clears bounded capture, and Escape/deactivation/removal cancel.
  Native tests park windows at (-10000,-10000), with isolated callbacks/styles.
- S5: pinned manifest verification is GREEN for the exact package and RED after
  one source-byte change; both repository copies are byte-identical.
- S6: full local Commandem Swift hook plus CLI/e2e and Pathem Swift test/build,
  formatting and localization gates pass before normal commit/land. Record any
  unrelated failure or foreign-primary integration blocker without takeover.

Negative controls: Commandem must reject a fifth direction while Pathem returns
its four-direction prefix; subthreshold jitter must not recognize; Escape must
produce zero recording callbacks; mutated package must fail its pin check.

Confidence boundary: scripted core/native recording checks establish source
behavior, not physical mouse calibration or installed-app acceptance. Pathem
native navigation/flick ownership, menu fallback and app-level interruption
policy remain local. Mobile delivery is not newly enabled. No provider calls,
installation, restart, publication or push belongs to this unit.

## Observed integration results before full gates

The standalone package initially passed 6 checks. First Commandem affected gate:
recognition/binding/sequence/native controls passed, but the mounted Settings
probe failed because it searched for the retired DesktopGesturePadNSView. The
updated probe drove the actual shared canvas and exposed two adapter issues:
synthetic right-family NSEvents report buttonNumber 0, and the intrinsic
120-point AppKit canvas exceeded the existing 80-point SwiftUI allocation.
The boundary now derives left/right identity from explicit event family, with a
left-button refusal control for Commandem; sizeThatFits retains the host's
80-point surface. These failures are retained in the local gate receipts.
The final mounted probe also checks live action preview, inert recording,
explicit Apply, and Escape preserving the binding.

Pathem's roadmap CLI normalized all legacy phase/campaign records when adding
this unit. The bench restores the exact unrelated legacy bytes and appends only
its selected new phase/task with the generated stable IDs. Read-only roadmap
inspection resolves that unit correctly; no unrelated migration is bundled.
Pathem primary initially had four unrelated pending files, including a separate
53-Mission roadmap. Normal integration privately archived those exact bytes,
landed only the two owned commits, then restored the three guidance files exactly
and the entire pending roadmap with only the owned gesture Mission appended.
All 53 prior Mission records, IDs, comments and other fields are preserved; those
pending changes remain uncommitted.

## Runtime acceptance packet

S1 PASS: affected204 checks passed, including unchanged Commandem recognition,
context/sequence/binding/native action tests. After the final shared canvas drawing
change, three mounted/native recording checks passed and the off-screen Settings
capture shows bounded preview text within its allocated surface. Shared canvas
text now draws directly; AppKit label constraints cannot resize SwiftUI's host.
S2 is independently graded by Pathem's full compatibility/normal test gate.
S3 PASS by source wiring and byte-identical package comparison; no remote package
or sibling path appears in either manifest. S4 PASS by real native event callbacks,
left-button refusal, preview before release, inert Apply and Escape/lifecycle
controls. S5 PASS: exact copy verifies; one altered final source byte refuses.
Package manifest SHA256: 9fe9ab9357240c3ecc9617a294a43ceccad0e88dd3ffc3118818965f2e486282.

Full CLI PASS (38.725s package); first full e2e correctly refused the numbered
causal document's missing mission front matter. Added the exact stable ID, then
full e2e PASS (61.418s package). Mandatory full Swift/normal hook outcomes are
bound by the normal commit receipt and scoped board closeout, not inferred from
the focused suite. Pathem integration is separately tracked; a foreign dirty
primary checkout is an integration blocker, not a failed gesture test.

## Accepted Commandem source and handbook continuation

Commandem runtime source54867e97897b1fe30532ac3f7bab005d0cac93ac passed the
mandatory complete normal Swift hook, secret/roadmap/workbench/package-pin gates
and immediately landed normally; post-commit used DRYRUN (no installation).
The handbook checker now covers the accepted shared engine, binding table,
recording canvas, package wiring and manifest, so changing implementation behind
an unchanged adapter cannot evade review. The new coverage refused the old review
manifest, and a changed shared-engine byte produced the expected stale-contract
RED. Restored final bytes pass, with10 freshness and8 package controls green.
A new-workbench site-package check initially refused its missing build output;
its actual artifact verification is required after normal package generation.
Current review source pins bind accepted54867, not an uncommitted tree.

Pathem S2/S6 PASS: its complete normal Swift test, format, package-pin and
localization hooks accepted source94f53d0; explicit full build passed (3.66s).
The four adapter compatibility tests and six shared package checks run in the
normal suite. The hook originally inherited Git routing variables, then the
unconstrained SwiftTerm dependency resolved an incompatible newer API. Exact
controls convicted those causes; the hook clears Git routing variables and
SwiftTerm is pinned to compatible1.13.0. A subsequent stale-trait planner failure
was resolved by resetting only this workbench's SwiftPM build state. All failed
attempts remain in the private receipts; no global cache or app was changed.

Pathem's source and acceptance record landed normally at
4af77c069913f4925c1dfd43d8fa4dfb30a7a89e. A private reversible archive preserved
all unrelated primary guidance bytes and all53 pending roadmap records; only
owned Mission m-e1443252/task t-138b2e24 was added to that restored roadmap.
No pending foreign edits were included in either commit. Both packages retain
manifest9fe9ab93; no physical Pathem input calibration or installed-app claim is
inferred from these scripted gates.


## Handbook artifact verification

The initial site build refused an inherited external registry endpoint. The
local publication fixture explicitly selects the documented /api/registry
endpoint without changing global configuration or making network requests.
The next complete site gate caught a newly introduced metadata mismatch: the
reference coverage review still named the old source while the handbook named
the accepted shared-gesture source. Actual reference inventory remained equal;
updating only its source field and tracked checksum restored the gate.

The complete site gate passed: page/control/reference checks, ten freshness
fixtures, eight package fixtures, all 39 pages and exact tracked-input package
comparison. After preserving the existing JSON formatting, the generated
artifact and freshness checks passed again against final review bytes. The
review metadata names accepted runtime54867e97; it does not certify unrelated
physical input, provider experiments or deployment.


The first complete handbook e2e gate failed only its primary visible-source
notice contract: the hidden metadata was updated but the displayed revision
still named a49f0cf7. All reviewed pages now show accepted54867e97 in both
metadata and the visible notice, with matching review hashes; page body content
and exact reference evidence/targets are otherwise unchanged. This regression
is retained and the complete e2e gate must pass against the corrected bytes.


Final handbook S6 PASS: unfiltered CLI35.694s and corrected complete e2e67.442s
passed. The final complete site gate also passed against the corrected visible
source notices. Selected tasks t-0b34f752 and t-bfcc3ea5 are complete by stable ID;
the broader Mission's mobile, physical-input and installed-app acceptance remains
open. Normal hooks and actual documentation landing are recorded on the scoped
board, independently of the already accepted runtime source.


## Owner-authorized installation criteria

After the source closeout, the owner selected “Install both without restarting.”
That supersedes the earlier batch's installation restriction for this deployment.
It does not authorize stopping apps/helpers, opening apps, or running providers.
The installed Commandem CLI still reports source11e8d8b1, while the reviewed app
source is a5b850f5. Pathem's standard INSTALL path explicitly stops its app and
helpers, so this deployment builds pure packages and verifies them before an
atomic filesystem exchange. The source workbenches remain clean and frozen.

I1: release packages and the companion CLI build successfully from accepted
Commandem a5b850f5 and Pathem4af77c0, with no pending primary edits included.
I2: packages pass recursive signature verification and contain native arm64;
Commandem reuses the exact installed certificate/designated requirement, and
Pathem retains its existing ad-hoc signing style. No key or grant is created.
I3: staging is byte-identical to verified package inventories; unchanged prior
artifacts are checked before atomic exchange, with rollback copies retained.
I4: the observed app/helper/CLI process IDs and start times are preserved, with
no quit, kill, launch, or restart action. A missing process would be reported
explicitly rather than certified preserved. Updated code takes effect when the
owner later relaunches each app. This is not physical gesture acceptance.
I5: the delivered companion CLI matches the accepted version and includes both
arm64/x86_64 slices. All unrelated pending primary files remain preserved.

Verdicts follow the actual install receipt; the earlier source controls and
complete test results remain valid without another unrelated suite replay.


Installation input update before any app replacement: the concurrent steering
unit normally landed source945da091/acceptanceb1be5093 and refreshed the CLI to
945. Exact source comparison shows no runtime delta between945 and b1, and the
shared gesture package remains unchanged. Its normal no-kill app worker was
already compiling945. The prepared a5 app/CLI artifacts are retained but must
not replace this newer unit. I1/I5 now bind Commandem to accepted945 (whole-main
b1 runtime), with independent delivery/signature/architecture/process checks;
Pathem still binds4af77c0. This is a recorded input change, not a claim that the
stale preparation was installed. Both already-active compilations finish
naturally; Pathem packaging follows their actual closure. No older compiler
control or test suite is replayed.


Installation verdicts: I1 PASS for the revised accepted input set. Commandem
945/b1 and its universal CLI are delivered; private older a5 preparation was
not installed. Pathem4af release package built successfully. I2 PASS: both
installed packages pass strict recursive signature/native-architecture checks;
Commandem's persistent requirement is unchanged and Pathem remains ad-hoc.
I3 PASS: Commandem delivery is byte-identical to the peer's verified package;
Pathem staging and delivered inventories equal its release package, with the
previous bundle retained after atomic exchange. I4 PASS for both requested app
processes (original IDs/start times unchanged). The broader observer matched
7 of 8 processes; one earlier CLI process was absent, with no proven cause.
That observation cannot certify preservation of every CLI/helper process. No
stop, launch or restart action was issued by this installation path. I5 PASS:
installed CLI945 is universal and all pending primary files remain preserved.

The preliminary Commandem build and official packager produced two compilation
passes; this extra preparation was retained but superseded by the newer accepted
peer delivery. Pathem's private packager uses the canonical packaging recipe with
only its source root and job count fixed, avoiding that repeated build. Source
files are unchanged. Full source test gates were already accepted; these receipts
verify delivery without replaying those suites. Both apps continue running their
previous loaded code until the owner chooses to relaunch.
