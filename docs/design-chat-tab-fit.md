# Chat tabs that fit the pane

Mission: `m-29ef607a`. Design checkpoint: 2026-11-01, private source in progress.
Pure allocator GREEN and the one-flag frame-management sample are confirmed.
Earlier focused and opposed failures remain retained. The current broad focused
cohort passes 249 methods; broader qualification and landing remain pending.
No installation or owner-visible delivery is claimed.
This document records the owner requirement, inherited defects and proposed
mechanism; it does not claim installed behavior.

## Trigger and required behavior

The owner's request is: “tabs must shrink to fit”; “+ always visible”; graceful
overflow with an “edge fade + ⌄ N menu”; “never a hard-clipped bar.” The reported
five-tab shape put the trailing add control partly outside the visible strip.

The tab bar should use natural widths when they fit, compress readable titles
when necessary, and scroll only when readable minimums cannot fit. The selected
tab keeps a larger readable floor. The add button stays outside the scrolled
chip viewport. In overflow, the edge fades communicate remaining content and
`⌄ N` exposes the tabs hidden at the current scroll position. Menu entries and
the displayed count must derive from the same hidden-tab IDs. This changes
presentation, not session ownership or tab-store routing.

## Evidence and confidence

The inherited SwiftUI representable returned its AppKit content's fitting width
inside a horizontal scroll view. That measures the intrinsic row, rather than
allocating the parent's width among chips and reserving an independent add
control. Source inspection therefore identifies the missing width-budget
boundary. The first baseline-compatible hosted test passed for the owner's
five-tab shape; that narrow result is separate from the pure arithmetic sample
and does not prove every overflow width.

The inherited private rewrite also referenced `addButtonReservedWidth` without
providing that member; only a private `addButtonWidth = 28` existed. This is a
source-level compile blocker in the inherited handoff. The narrow correction
exposes one consistently named reservation rather than copying the constant at
the call site. The subsequent normal target build completed in 331.06 seconds
before the first eight mounted methods executed.

The actual standalone SwiftPM allocator sample executed 14 tests with three
failures and zero unexpected failures. Its unchanged assertions discriminate
these counterexamples:

| Input | Required contract | Inherited result |
| --- | --- | --- |
| Natural widths `[180, 180]`, selected first, available 174, spacing 6 | Floors `[96, 72]` plus spacing exactly fit; no overflow controls | Reported overflow |
| Natural widths `[50, 60]`, selected first, available 300 | Readable targets `[96, 72]` | Returned `[50, 60]` |
| Natural widths `[50, 220]`, no selection, available 200 | Both widths at least 72 and total including spacing exactly 200 | Short width remained 50 |

The other 11 tests were healthy controls, including ordinary natural fit, zero
width, empty input and genuine minimum-width overflow. An earlier direct
`swiftc` probe could not import XCTest; that failed instrument is retained and
is not counted as layout RED. The same 14 pure methods then passed with native
exit zero, no assertions and no unexpected failures. Exact test bytes were
unchanged across arms: SHA256
`dcadcdb67cd7ec71b5c8f2bc4916306346b90f0bc9e1032fd5e83383ad030db9`.
This convicts the exact-floor and short-title minimum contracts only. No width
sum overrun was shown: the inherited mixed-width total was already 200; its
short chip alone violated the 72-point floor. Neither the pure result nor
source inspection proves installed delivery.

The first normal AppKit run executed eight methods with two failures and zero
unexpected failures. The 20-point viewport failed containment of the add
control, and the visible overflow-count control returned its default title
instead of the delivered five-tab count. The hosted five-tab add-button test
and the unchanged-selection wide-to-narrow resize test both passed. Therefore
the source-review resize concern is **not convicted**; it does not authorize a
production selected-reveal change.

The initial mounted fixture is being hardened before a behavior correction:
nine methods now use a non-key, non-main off-screen window, the correct
34-point glass height, explicit five-ID delivery and fade assertions. That
hardened RED is retained separately in `APPKIT_RED_HARDENED.log` and
`APPKIT_RED_ACTUAL.json`; it is not overwritten by a later attempted GREEN.
Preserve the first eight-method failure and its fixture limits as well.
Source-review concerns about document extent, layout stabilization and deferred
style changes remain bounded by actual mounted evidence; unmeasured mount risks
remain hypotheses.

## Failed broader focused GREEN attempt

`appkit-green-r1` is a **FAILED** attempt, not a qualification gate. Its literal
process exit was 1 after 53.657 seconds; it terminated naturally, was joined,
and the original process-group query returned ESRCH. No signal or timeout was
used, and the retained result reports unchanged source during the run.

The run executed 246 methods with 16 assertion failures across four methods and
zero unexpected failures. Tiny-width add containment, displayed overflow count
and fade checks passed in this run. These individual controls do not make the
cohort GREEN. The failed methods were:

- `ChatTabBarOverflowTests.testResizingToOverflowRevealsTheAlreadySelectedLastTab`:
  one assertion. This is a newer failure after the initial and hardened resize
  controls passed; neither result is erased or called a proven mechanism.
- `ChatTabClickRoutingTests.testIdenticalPillAfterPaneSwitchUsesCurrentCallback`.
- `ChatTabClickRoutingTests.testRootPillPressDeliversSelection`.
- `ChatTabClickRoutingTests.testRootPillPressWithoutDropWrapper`.

The three legacy click-routing methods account for the other 15 assertions:
the expected selections were absent and the first press path observed two close
callbacks instead. The cause is **UNKNOWN** while source/fixture triage proceeds.
Do not call this a load flake, a convicted production regression, or a baseline
failure without the corresponding discriminator evidence.

Root has explicitly stopped broader full qualification and landing pending a
fix and matching checks. Full Go, full Swift, Release, snapshots/live capture,
qualification admission, normal install and push have no PASS or delivery claim
from this attempt. All previous raw failures and healthy controls remain intact.

## Instrument arm A: calibration failed, opposed arm not run

The current `interaction-opposed-arm-a` sample closed with literal exit 1 after
16.154 seconds, naturally joined with the original group absent (ESRCH), no
signal/timeout and unchanged source. It ran 18 methods with 22 assertion
failures and zero unexpected failures. Its new close-button healthy control was
not independent of the broken mounted production path: that preregistered
criterion **FAILED**. The planned old remove-synchronous-layout arm B was
**NOT RUN**. This is not a valid successful calibration or an opposed causal
conviction.

Content-free geometry from the settled resize instrument is specific:

| Container bounds | Scroll frame | Document viewport size | Document frame y |
| --- | --- | --- | --- |
| 1200 × 34 | 0 × 0 | 0 × 0 | -34 |
| 320 × 34 | 0 × 0 | 0 × 0 | -34 |

Direct chip hit-testing identified the intended leading region and close
button, while the mounted host hit the container for both points. Callback
delivery was stranded along the mounted path. The original fixture's add
button, outside the clipped viewport, passed its limited calibration. That
healthy observation does not rescue the failed new close-control criterion or
establish why the viewport collapsed.

This original failed instrument remains distinct from the subsequently amended
A2/B sample below. Its confounded close-control criterion is not retroactively
made healthy. In particular, its old remove-synchronous-layout arm B remains
**NOT RUN**; the later opposed control changes a different, single flag.

## Calibrated A2/B frame-management sample

The amended preregistration first requires an independent add control outside
the clipped chip viewport. Its AX press and local native mouse delivery must
produce exactly two add callbacks, no selection/close/move callbacks, and an
actual mounted hit on the add button. Both independent calibration instances
passed in each arm. This demonstrates treatment delivery on a healthy sibling
path before interpreting the collapsed chip path.

A2 (`interaction-valid-arm-a-r2`) and B (`interaction-mask-arm-b-r1`) execute the
same 18 methods with identical test bytes. Their 6,359-entry content maps differ
only in `ChatTabBarAppKit.swift`, at one line:

```swift
scrollView.translatesAutoresizingMaskIntoConstraints = true // A2: false
```

A2 closed naturally with literal exit 1 after 14.659 seconds: 18 methods,
32 assertion failures, zero unexpected failures. The probe viewport remained
0 × 0 and document y remained -34. Direct chip hit-testing identified the
leading region and close control, while mounted host hits stopped at the
container. Neither intended callback arrived.

B closed naturally with literal exit 1 after 30.784 seconds: 18 methods,
one assertion failure, zero unexpected failures. Its viewport became 440 × 34,
document y became 0, mounted hits reached the intended chip and close control,
and selection/close callbacks arrived with no incidental callback. All eight
legacy click-routing methods and both interaction probes passed. Both original
process groups joined and ended ESRCH without signals, errors or timeout. B's
source stayed unchanged during the run; the full content map was restored to
A2 exactly afterward.

The one-flag opposed control convicts the **frame-management mechanism for
this sample**: a manually framed, unconstrained scroll view was excluded from
autoresizing-mask translation, collapsing its viewport and stranding native
hit routing. It does not establish an overall unit PASS. One malformed
intermediate probe JSON record per raw log, caused by output interleaving,
is retained and disclosed; required calibration and before/after endpoint
records are intact. The independent review is `PASS_FRAME_MANAGEMENT_SAMPLE_ONLY`.

## Separately convicted selected reveal after resize

The frame-management B sample still failed selected reveal at line 216, with
narrow viewport width 263 and selected chip x = 318, width 96. Fixing collapsed
geometry did not itself satisfy that contract. Earlier initial/hardened resize
PASS and later broader failures remain retained. The strengthened instrument
drains queued work before shrinking to isolate resize from a late initial reveal.

`resize-opposed-red-r1` never started a native child. Its retained observer
error is `RuntimeError`; the literal error message was not recorded. Reviewed
pre-spawn recovery identifies an owned log-parent mode of 0755 where the pinned
observer required 0700. This is **INVALID_PRESPAWN**, not layout RED. Only the
owned parked controller was terminated; the FIFO shell returned normally.
Keep both original error and recovery receipt; no test result is inferred.

The corrected `resize-opposed-red-r2` ran nine overflow methods with literal
exit 1 after 32.603 seconds: one assertion, only selected reveal after resize.
Its opposed manual-scroll control passed. It first delivered initial selected
visibility, drained queued work, then deliberately scrolled to origin 0 and
forced same-width reflow without changing selection. This distinguishes a
geometry-triggered reveal from unconditional selection snap-back.

The candidate records applied viewport/document size, selected ID and mount
generation after layout. When these change, it coalesces a main-queue reveal
using the current selected chip after layout. Clip origin is excluded from the
trigger: manual scrolling must not re-arm reveal or synthesize callbacks.

`appkit-green-r2` ran the broader literal filter
`ChatTab|ToolbarChromeStyleTests|ToolbarComposerRedesignTests`: **249 tests,
zero failures, zero unexpected failures**, native exit 0 after 52.079 seconds.
This corrects earlier commentary of 247; the raw footer is 249. Resize and
manual-scroll test bytes are unchanged from the nine-method RED. The complete
6,359-entry maps differ only in `ChatTabBarAppKit.swift`; each run's before/after
maps match exactly. Both original groups closed naturally, joined and ended
ESRCH, with no errors, signals or timeout.

Narrow resize now starts the viewport at x = 151, width 263, fully containing
the selected chip at x = 318, width 96. The manual-scroll control records initial
origin 151, delivered origin 0 and preserved origin 0 after unchanged-width
layout, selected ID 4 and callback count 0 throughout. This supports the missing
post-layout geometry-triggered reveal as the cause of the demonstrated resize
failure, while the opposed no-snap-back behavior remains healthy.

This is a **focused cohort PASS**, not full Swift, full Go, Release, snapshot,
qualification admission, installation or delivery PASS. Existing click,
style/pressed-chip, hover and drop controls in the filter passed. Full
both-style behavioral/visual breadth and current-source full gates remain pending.

## Proposed mechanism

`ChatTabWidthPlan` receives chip-only available width. The container reserves
the add control, and the overflow control when needed, before passing that
budget. For each chip, use the greater of its measured natural width and its
readable floor as the target. Compare the total floors including spacing with
the budget using strict greater-than for overflow, so exact equality remains
a fit. Between floor and target totals, shrink each chip proportionally to
its available slack. This keeps short labels' floors in the same accounting
as longer labels and avoids spending the add button's reservation on a chip.

`ChatTabBarContainerView` owns the chip scroll view and sibling add/overflow
controls. Its document extent must match actual allocated chip frames, spacing
and chrome insets; it must not grow the proposed outer width to the intrinsic
row width. Recompute hidden IDs after layout and reserve the overflow label's
measured width. A newly selected tab and the same selection after a geometry
change should remain reachable, while ordinary manual scrolling must not snap
back. The matched nine-method RED and unchanged-test 249-method focused GREEN
now support the geometry-triggered reveal above; contradictory earlier results
remain recorded. Fades should cover the clipping edge, remain
click-through and disappear at their
corresponding scroll endpoint.

Retain tab identity, existing callbacks, hover cancellation and drag/drop
routing. Reflow should alter existing chip widths rather than replace a pressed
chip. Both underline and glass styles need their real content height; a fixed
28-point test container cannot establish that 34-point glass chrome is unclipped.

## Normal checkpoint launcher failure and cancelled SDK source unit

The first normal checkpoint, `checkpoint-commit-r1`, failed before a commit was
created: literal exit 1 after 105.753 seconds, unchanged source/index and known
natural/joined/ESRCH closure. The genuine focused hook's `build --build-tests`
step reported vendor `PreviewsMacros.SwiftUIView` and
`SwiftUIMacros.StateMacro` unavailable. Preserve that raw nested-hook failure;
it is not repaired or hidden by the 249-method focused result.

A separate four-call SDK macro sample showed import-only compilation healthy
under either SDK, while the same SwiftUI State/Preview source failed with the
CLT SDK and passed with the Xcode SDK. That supports the bounded SDK discovery
mechanism. It did not identify which parent selected the original SDK and did
not authorize a product wrapper change.

The subsequent same-environment, same-cwd, command-scoped alias control started
with SDKROOT absent and measured three known-closed literal-zero child results:

| Launcher | Child SDKROOT classification |
| --- | --- |
| `/usr/bin/git` shim | CLT |
| Full Xcode Git executable directly | UNSET |
| `/usr/bin/xcrun --sdk macosx git` | XCODE |

Full Xcode was selected by `xcode-select`. The installed pre-commit script/system
route inherits its parent's environment; source audit found no SDK injection on
that route. This convicts the demonstrated launcher-dependent child environment,
not WHY the shim chose CLT. The complete historical parent environment was not
captured and stays UNKNOWN. The fresh direct warm3 genuine hook closed with
exit 0 after 267.711 seconds on unchanged source, with genuine vendor compile
healthy and 35 smoke tests passing. Its original group joined/ended ESRCH and
source stayed exact. The clean warm3 slot was then released normally. This
hook did not deliver the CLT treatment, so it is not a valid RED/GREEN for an
SDK source correction.

Coordinator cancelled the proposed SDK-wrapper dependency. Its strict caller-
preserving R3 candidate would retain an inherited CLT SDKROOT and therefore could
not repair the demonstrated launcher path. No SwiftPM wrapper or test change
was adopted, and no SDK dependency Mission was created. Existing Metal routing,
SDKs, global Xcode selection and cache state remain unchanged. Tiny-sample timings
and cache warmth do not establish historical cache causation or performance.

The approved tabfit submission correction uses a normal Git commit launched via
`xcrun --sdk macosx git`, with ordinary hooks intact. Its actual
`checkpoint-commit-r2` now closed with literal exit **1** after **317.312
seconds**, unchanged source, natural join and original-group ESRCH, no errors,
signals or timeout. No checkpoint commit was created.

The SDK/macro boundary is now healthy in this genuine nested-hook context:
157 `Compiling CodeEditSourceEditor` lines are present, with zero occurrences
of the original external-macro/plugin-unavailable diagnostic family. This is
positive vendor compile evidence for the submission-context correction, not
a passing hook cohort.

The hook ran **117 methods with one failure and zero unexpected failures**.
The only failed method is the unchanged
`AgentCopyGuardTests.testNoHardcodedAgentCopy`, which rejects the inherited new
Snapshot fixture's literal `Claude Opus 5.5` caption at Snapshot.swift:6821.
The other 116 methods passed; the aggregate remains FAILED. The guard and its
assertions were not weakened.

The source correction routes the Claude portion through
`ChatAgentPrefs.label("claude")` and retains the ` Opus 5.5` suffix, preserving
the intended caption. A contradictory fade comment is corrected to match the
first-selected fixture's trailing-only fade expectation. The matching guard
GREEN and next ordinary checkpoint outcome remain **PENDING**. This is a new
fixture-copy correction, not a reason to replay the failed hook unchanged or
claim a successful commit, full qualification or delivery.

The owner-deferred systemic follow-up is Mission `m-7d0a5ec5`, task
`t-cb45fe99`, status `next`, after tabfit. It must first convict WHY the Git shim
selects CLT, then design safe Swift-hook handling of an inherited CLT/active-Xcode
mismatch with useful stderr disclosure and its own RED/GREEN evidence. It must
not weaken or override a legitimate caller-supplied SDK, including an explicit
empty value, without separate causal evidence. This batch adds only that
follow-up metadata; no systemic implementation is included.

## Qualification and delivery still pending

The pure/mounted RED/GREEN task is complete at focused-source scope. The other
three tasks remain pending until their own evidence closes:

1. Completed: retain the pure 14-method RED/GREEN, original/hardened mounted
   REDs, failed broader candidate and confounded instrument. The calibrated
   frame-management sample and matched resize/manual-scroll RED-to-focused-249-
   GREEN chain close the demonstrated source defects; negatives remain intact.
2. Check fit/compression/overflow, exact floor equality, narrow-to-wide recovery,
   document extent, selected reveal on resize, manual scroll, hidden-count/menu
   parity, fade endpoints and both chrome heights. Existing hover, pressed-chip
   and cross-pane drop controls must retain their behavior.
3. Qualify the frozen current union with focused and full Swift, full Go,
   Release and docs gates. Render `make snapshots`, inspect the actual tab-fit
   and overflow PNGs, and capture the running window through the approved
   diagnostics route. A capture of the older installed app must be labelled
   as baseline evidence rather than candidate proof.
4. Land only through the ordinary qualification API, observe the one normal
   post-merge install, verify its actual artifacts and push the captured SHA.
   Do not manually reinstall or relaunch the owner's app. No delivery or
   qualification PASS is inferred from a queued process.

Root will bind final source metadata and handbook freshness after the candidate
source freezes. Default transcript rendering, lifecycle/send ownership and
provider policy are outside this tab-fit presentation change.

## Durable evidence

Evidence is external to the repository under
`orchestration/evidence/codex-tabfit-20261101/` in Commandem's support directory:

- `PREREGISTRATION.json`: sample criteria and healthy/opposed controls.
- `pure-plan-red-swiftpm/RAW.log`: actual 14-test, three-failure allocator RED.
- `PURE_PLAN_ACTUAL.json`: literal pure RED/GREEN counts, exits and identical
  test-byte SHA256.
- `APPKIT_RED.log`: first normal 331.06-second build and eight mounted methods,
  with two failures and passing hosted/resize controls.
- `APPKIT_RED_HARDENED.log` and `APPKIT_RED_ACTUAL.json`: separately retained
  hardened nine-method RED and prior passing resize controls.
- `appkit-green-r1/{RAW.log,PROCESS.json,RESULT.json}`: literal failed focused
  attempt, natural/joined process closure, source-preservation observation and
  246-method/16-assertion outcome; no qualification.
- `interaction-opposed-arm-a/{RAW.log,PROCESS.json,RESULT.json}`: failed
  18-method/22-assertion sample, collapsed viewport geometry and failed close
  calibration. The old remove-sync opposed arm B was not run.
- `interaction-valid-arm-a-r2/{PREREGISTRATION.json,RAW.log,PROCESS.json,RESULT.json}`:
  amended independent ADD calibration and literal A2 exit 1 / 18 methods /
  32 assertion failures, with unchanged source.
- `interaction-mask-arm-b-r1/{RAW.log,PROCESS.json,RESULT.json}`: identical-test
  one-flag B exit 1 / 18 methods / one remaining resize assertion; known closure
  and exact restoration of A2.
- `appkit-opposed-scroll-mask-r1/INDEPENDENT_ACTUAL_REVIEW_SESSION_CACHE_PREP.json`:
  source maps, raw/process hashes, callbacks and bounded sample PASS; no overall
  unit qualification. Original failed instrument and old remove-sync B UNRUN
  remain explicit.
- `resize-opposed-red-r1/{UNKNOWN_OBSERVER.json,RECOVERY_PRESPAWN.json}`:
  retained invalid pre-spawn 0755/0700 log-parent instrumentation failure;
  no native child or test result.
- `resize-opposed-red-r2/{RAW.log,PROCESS.json,RESULT.json,BEFORE.json,AFTER.json}`:
  nine-method/one-assertion resize RED; opposed manual-scroll control PASS.
- `appkit-green-r2/{RAW.log,PROCESS.json,RESULT.json,BEFORE.json,AFTER.json}`:
  literal native 0 / 249 focused tests / zero failures, stable source and known
  original-group closure; no full qualification or delivery claim.
- `checkpoint-commit-r1/`: original failed ordinary nested hook and unchanged
  source/index proof.
- `checkpoint-commit-r2/`: corrected explicit-SDK Git submission, literal exit 1,
  157 real vendor compile lines and zero original macro errors; failed
  117-method/one-assertion cohort from the unchanged agent-copy guard.
  Canonical-caption source correction remains pending matching GREEN.
- Sibling `codex-swift-sdk-selection-20261101/git-sdk-shim-control-r1/`: three
  actual child SDK classifications, raw process logs and preregistration.
- Sibling `codex-swift-sdk-selection-20261101/precommit-env-source-r1/`: bounded
  source audit and explicit historical-parent limits.
- Sibling `codex-swift-sdk-selection-20261101/vendor-shell-hook-arm-a-r1/`:
  direct original-wrapper hook process 0 without the CLT treatment; SDK source
  unit cancelled, no product adoption.
- `pure-plan-red/RAW.log`: retained invalid XCTest import instrument.
- `INDEPENDENT_APPKIT_SOURCE_REVIEW.json`: inherited compile blocker, required
  overflow/fade/selection corrections and explicitly unverified mount risks.
- `docs-roadmap-r1/`: scoped Mission creation, raw CLI output and proof that
  all 941 foreign Mission regions remain byte-identical to workbench HEAD.

No future pass count, installation or owner-visible success is asserted here.
