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
Pathem primary already has four foreign dirty files, including a separate
53-Mission roadmap; none are imported, reset or overwritten by this work.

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
