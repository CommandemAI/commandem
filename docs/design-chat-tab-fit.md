# Chat tabs that fit the pane

Mission: `m-29ef607a`. Code qualification and delivery record: 2026-11-01.
The code at `756d93b3ea6f2400d236b6caefba3e2bc7739014` qualified and landed,
and one ordinary hook install delivered that exact App producer. The original
API failure and canonical verification failure remain explicit below; separate
authorized artifact/endpoint proof established delivery. This lane did not
relaunch the App. The first push refused before Git PUSH or tests; the second
ordinary push has now closed with literal Git 0 and the exact tested/pushed
remote code head. Final independent preservation review passed, and root's
actual code-delivery FINAL records all own delivery leases released. This
document records those completed code-unit outcomes and their evidence.
Earlier sections preserve the chronological experiments, including failed and
invalid instruments; their pending claims describe those earlier checkpoints.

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

The initial mounted fixture was then hardened before a behavior correction:
nine methods used a non-key, non-main off-screen window, the correct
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

At that failed checkpoint, root stopped broader full qualification and landing
pending a fix and matching checks. Full Go, full Swift, Release, snapshots/live
capture,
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
first-selected fixture's trailing-only fade expectation. At that checkpoint,
matching guard GREEN and the next ordinary commit were still **PENDING**;
their later accepted records are included below. This is a new
fixture-copy correction, not a reason to replay the failed hook unchanged or
claim a successful commit, full qualification or delivery.

Later candidate scope: the [chat-tab redesign](design-chat-tab-redesign.md)
intentionally replaces the ordinary visible model caption with an explicit
custom name or short agent label, while retaining full model/version evidence
in hover and accessibility detail. The suffix-preservation account above is
historical evidence for this tabfit unit; it is not a promise that the new
candidate continues to show the model in every tab label. The later candidate's design records the original failed samples, independently
accepted matching of the same 101 development methods, and a later safe
no-focus RED followed by seven passing fake/pure matching methods. Those bounded
results establish no full clean-source qualification, assembled capture or release.
Its first ordinary source-commit hook later rejected one literal selected-agent
label: 719 of 738 focused Swift methods passed, 18 skipped, and one guard failed.
Seven other ordinary hooks passed; no commit object was created. The proposed
correction uses the existing pure canonical label formatter for six known icon
identities. The original rejection is retained and no subsequent hook pass is
claimed here.

The owner-deferred systemic follow-up is Mission `m-7d0a5ec5`, task
`t-cb45fe99`, status `next`, after tabfit. It must first convict WHY the Git shim
selects CLT, then design safe Swift-hook handling of an inherited CLT/active-Xcode
mismatch with useful stderr disclosure and its own RED/GREEN evidence. It must
not weaken or override a legitimate caller-supplied SDK, including an explicit
empty value, without separate causal evidence. This batch adds only that
follow-up metadata; no systemic implementation is included.

## Actual code qualification and delivery

The frozen code head is `756d93b3ea6f2400d236b6caefba3e2bc7739014`, tree
`c7aaac967d1817da6558b8038af51bb07edccf78`, on exact base
`4e446848080fb4c474ae9f832e23eb3180c3d382`. The unchanged hosted five-tab
regression reproduced clipping on that exact base and passed in the candidate.
The following actual gates qualify the code unit; this document records their
receipts and limitations:

| Gate | Literal outcome and limits |
| --- | --- |
| Full Swift | Native 0 after 703.968 seconds; 5,475 methods: 5,341 passed, 134 explicit skips, zero failures or unexpected failures. Ordinary full-zero admission; no comparison or quarantine. |
| Full Go successor | Native 0 after 612.858 seconds; 196 packages OK, 54 cached, 12 without tests. Ordinary nonverbose output does not provide a per-test skip count. |
| Release | Ordinary build-only `menubar/build.sh release`, jobs 2, native 0 after 319.081 seconds; no install argument. |
| Debug and snapshots | Approved direct equivalent of `make snapshots`: explicit jobs-2 Debug producer 0, then the real unfiltered snapshot entrypoint 0 after 226.932 seconds; 412 PNGs generated and hashed. Root viewed six required 59f–k images, not all 412. |
| Documentation | Freshness and site-package checks passed. Aggregate/site/reference inventory remain failed under the explicitly accepted named residual; this is **not site PASS**. |

The first full-Go run remains literal exit 1: only the slow-decision and web
approval tests failed to bind their 113-byte Unix socket paths. A preregistered
same-Q control rejected both long paths and bound both equivalent 85-byte paths;
the exact two unchanged tests passed with short TMP. Only the runner's temporary
prefix changed for the single full-Go successor. No test, assertion or hook was
changed to make that gate pass.

The six viewed images preserve the two selected overflow endpoints with a
visible count and add control, and glass/underline in dark/light. Quantitative
fade direction, hidden-ID/menu parity, resize/manual-scroll preservation and
legacy interactions come from the mounted/source controls, not static pixels.
The approved live capture is an **old installed Settings baseline**, with no
candidate tab bar visible. It proves no running-owner candidate behavior.

Documentation's retained residual is the handbook source-metadata mismatch and
secondary Python 3.14 unittest failure formatting: aggregate exit 2, exact-base
control 1, reference inventory 1 and standalone site 1. Coordinator acceptance
and independent review are bound in the qualification receipt. Source metadata
alignment and formatter repairs are separate units; no residual is relabeled
as a successful site gate here.

The normal land's canonical child exited 0 and main reached the full code head.
The wrapper invocation exited **1**, preserving this verbatim error:

```text
Refusal:worker_closed_without_exact_exit_observation
```

The exact worker exit is **NOT_OBSERVED**. Endpoint disappearance does not
replace a kernel exit event, and no `NOTE_EXIT` or worker OS status was fabricated.
The coordinator separately approved endpoint recovery, conditional on concrete
artifact and preservation evidence. That proof passed: installed and private
hook-producer bundle maps match, both full target plists and producer HEAD match
the code head, deep/strict codesign passes with the same persistent requirement,
and all six inspected installed Mach-O components support ARM64. The original
API1 receipt remains unchanged; the recovered receipt and exact owned lease
release are separate records. This lane performed one ordinary App install,
with no installer replay, and did not relaunch the App.

Canonical `make verify-install` remains literal exit **2**. Its diagnostic is
retained verbatim:

```text
verify-install: installed app differs from the packaged build (stale install?)
make: *** [verify-install] Error 1
```

That comparator reads stale primary `menubar/.build/Commandem.app` (the older
d060 package), whereas the ordinary installer produced the exact code head in
its private hook build-tree. Installed bytes match that actual producer.
**Actual-producer proof PASS is separate from canonical verification FAIL**;
no cache was copied/reset and no reinstall was used to hide the mismatch.

The first push invocation refused early because `ordinary pre-commit executable
is unavailable`. It stopped before Git PUSH or tests, with null Git status and
null tested/pushed SHA; read-only Git admission queries had run. That retained
refusal is not a failed full-Go cohort or a successful push.
The second ordinary push completed with literal Git **0** after **559.408
seconds**; the outer helper also closed 0 after 560.987 seconds. Its one
transport tested and pushed the exact full code head, with the ordinary full-Go
passed marker, fresh remote postimage equal to that head and the original
process group naturally joined/ESRCH. The push receipt reports no retained push
lock. Receipt SHA256 is
`9c8b1e05d10502e5de05a95c927069ae17b484ff7df99da773f77efd93764e53`.

Final artifact and preservation proofs establish the 131-entry App map,
retained CLI, guides/index, owner endpoints and worker logs unchanged. The
endpoint proof delegates artifact validation to those separate artifact checks;
endpoint absence alone establishes neither identity nor signature. Final
independent review passed with
verdict `ACTUAL_TABFIT_ENDPOINT_RECOVERY_AND_ORDINARY_PUSH_VERIFIED`.
Root's actual `FINAL.json` state is
`TABFIT_CODE_DELIVERY_AND_ORDINARY_PUSH_FINAL`; its SHA256 is
`f5ee170bdbfffc24fdbe8241d17ed494683e5ba560d3ad3312a6d8c01340388a`.
All own delivery leases are released. Task `t-a8dd4c35` is complete from that
actual code push; this document records the result rather than supplying its
qualification or delivery proof.

All four code-unit tasks and Mission `m-29ef607a` are complete with those
limits. The systemic Git-shim SDK follow-up `m-7d0a5ec5` / `t-cb45fe99` stays `next` / pending, unchanged.
Transcript/lifecycle/send and provider policy are outside this tab-fit
presentation change.

## Traced installer observer cutover

The fourth missed worker-exit observation triggered adoption of the prepared
traced observer after tabfit's successful code push. The separate file-only
cutover completed once with literal exit 0 after 0.242 seconds. Live
`land_lane.py` now has SHA256
`52505967319ae16711ee994211e1657e5981f6f77afc88147c87493055feb251`, mode 0755;
seven other runtime files remained unchanged. The same independent reviewer
verified the actual adoption and the coordinated admission pause was released.
This cutover ran no installer, native build, land, push or App relaunch.

The reviewed fifteen-control cohort contains three harmless real-kqueue child
positives for a queued exit, endpoints closing before process exit, and the
ordinary event wait. Expected negative schedules and synthetic registration,
trace-I/O and receipt/lease fault controls remain distinct from a real installer
run. The first failed trace sample is retained. These controls establish the
sampled event-order and trace mechanisms; the historical missed-exit cause
remains **NOT_PROVEN**.

The observer drains available matching PROC/NOTE_EXIT events when endpoints
first close, then continues its existing bounded wait if exact exit is absent.
The content-free `commandem-installer-observer-trace-v1` sidecar is derived with
`receipt.with_suffix('.observer.events.jsonl')`, created exclusively mode 0600,
and binds contiguous records, fsynced bytes and a digest to the receipt,
qualification and lease. Its contract is the preserved sibling evidence file
`codex-installer-exit-diagnosis-20261031/trace-r3b/TRACE_CONTRACT.md`, SHA256
`b23955a0a2da696eb60e4f4eb9d15f5b75f008375ab074316a3f3b407325f193`.
Opaque kernel data is never parsed as a worker OS exit code; producer footer
status remains separate. Missing registration, NOTE_EXIT or trace integrity
still refuses acceptance or retains an unknown outcome.

Mission `m-88578371` records the completed controls, atomic cutover and first
real native-land trace inspection. Task `t-4a416bb4` is complete from the
independently qualified ordinary land at
`423cc4114e3a51557b023d9aa5df5fae669fdf8a`. Its receipt is
`LANDED_INSTALL_CLOSED`, with canonical exit 0 and 127 trace records. Identity
check at sequence 8 and registration at 10 precede first closed endpoints at
120, when an exit notification had not yet been observed. The closed-endpoint
nonblocking drain at 122 contains the matching registered PID 70401 PROC/NOTE_EXIT
event, followed by notification at 123, marker/footer success at 125 and
terminal completion at 126. The receipt and trace bind the exact source head,
qualification and lease; the existing independent delivery review accepted the
actual land and producer evidence with its separately retained limitations.

The trace's SHA256 is
`06fd9d908f44b6c3c5f3c9f8b214b329204e99cd30d15a990ac04c63b8550d83`;
the land receipt is
`13c740ed834f77bd544b8a0f3faaac5ff16b8838e673bf01d7f9acffe0b7bfe3`,
and the actual paging FINAL is
`b0588adf0b7024d379016712256f9fa6a7feb19f61b600b80acb360739550d6f`.
Worker OS exit status remains **unobserved/null**: NOTE_EXITSTATUS was not
requested, raw kernel data is opaque, and the producer footer 0 is a separate
build result. This read-only inspection ran no new native work or installer
and used no endpoint fallback. It establishes this actual observer path's
success, not the cause of older misses, a guarantee against future failures,
or any additional paging UI or wheel qualification. Historical **NOT_PROVEN**
and all prior negative results remain unchanged.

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
  Later normal checkpoint and final gate records remain separate below.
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

Current completion records additionally include:

- `delivery-r1/QUALIFICATION.json` and
  `independent-source-review-r1/FINAL_ACTUAL_GATE_REVIEW.json`: exact code gate
  receipts, literal failures and named documentation acceptance.
- `full-swift-r1/`, `full-go-r1/`, `tmp-socket-controls-r1/`, `full-go-r2/`,
  `release-r1/`, `debug-r1/` and `render-r1/`: raw process/source evidence;
  `render-r1/ROOT_UI_GRADE.json` records the six inspected images and limits.
- `delivery-r1/LAND.json`: original canonical0 / API1, never rewritten.
- `delivery-r1/artifact-root/` and `delivery-r1/artifact-signing/`: actual
  producer equality, persistent signing, ARM64 and full code target proof.
- `delivery-r1/canonical-verify-install/`: canonical literal2 and stale-primary
  reference classification, retained alongside actual-producer proof.
- `delivery-r1/RECOVERED_RECEIPT.json`, `delivery-r1/LEASE_RELEASE.json` and
  `independent-source-review-r1/DELIVERY_RECOVERY_REVIEW.json`: separately
  authorized endpoint recovery, exact own lease release and independent grade.
- `push-r1/PUSH.log.receipt.json`: retained zero-spawn refusal.
- `push-r2/PUSH.log.receipt.json`: actual ordinary Git 0, full-Go marker,
  exact tested/pushed/remote code head and absent original group.
- `push-r2/INDEPENDENT_FINAL_REVIEW.json`: actual final preservation/push
  review, SHA256
  `09d63d313debc621f622cb2545f85c7b0a0c5c64ae81c6a0b2125c51ef9927a1`.
- `FINAL.json`: actual completed code delivery and push with released own
  leases. It records no fabricated exact worker exit or owner relaunch.

Installed-artifact proof remains distinct from running-owner behavior. The
live baseline capture does not show a running candidate tab bar.

The separate observer cutover's sibling evidence root also retains:

- `codex-installer-exit-diagnosis-20261031/trace-r3b/`: the original fifteen
  controls, their independent source review and trace contract; the earlier
  `trace-r3/` failed sample remains unchanged.
- `codex-installer-exit-diagnosis-20261031/adoption-actual-20261101-r1/FINAL.json`:
  actual file-only adoption, SHA256
  `730ac6e38f29ea68580c7323f08c91adcf534be7b97a57d50905cedf6c43fde1`.
- That packet's `INDEPENDENT_ACTUAL_REVIEW.json` and `RELEASE.json`: actual
  adoption review and coordinated pause release, SHA256
  `9d212d4f86a5428457f1718f360e0235bb5f76c140762326abeec88f580c535d`
  and `6fd727107d1ef374af90aea2bd237e1d691ce8a01dfd6af854def75956b60731`.

The first real native trace is retained under the sibling
`codex-real-thinking-20261031/` evidence root:

- `paging-final-qualification-r1/LAND.json` and
  `LAND.observer.events.jsonl`: actual receipt and 127-record bound trace.
- `paging-delivery-actual-r1/FINAL.json` and its independent delivery review:
  accepted current delivery outcome, with prior misses and other product
  qualification limits kept separate.
- The observer evidence root's
  `first-real-native-trace-inspection-20261101-r1/FACTS.json` records the later
  read-only inspection (SHA256
  `1885380c8d68510bcb6cd143428459ca0b4f0ac3d2cad44d4cb3c426f0da6654`).
