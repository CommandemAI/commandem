---
mission_id: m-5acdfaac
---

# Spike: can a swallowed right-click be replayed into real content safely?

## Trigger, evidence and mechanism

Companion to Mission 744. The owner wants right-click gestures to eventually
reach the full pane and sidebar too, same as middle-click, so trackpad users
(no middle button) are not permanently second-class. Unlike middle-click,
right-click already means something real in this app: sidebar rows carry
`.contextMenu { rowMenu(p) }`, and roughly a dozen panes (Files, Diff, chat
messages, search results, fleet rows, ...) have their own `.contextMenu`
handlers (grepped: 14 files). Widening right-click gesture capture to cover
that content needs a click-vs-drag disambiguation that REPLAYS a plain click
(no drag) so the native menu still opens -- and whether that replay actually
reopens a SwiftUI `.contextMenu`, or disturbs a `List`'s own selection, is
UNVERIFIED. The existing strip-confined pad has never been tested against
real content because nothing else has ever shared its hit region.

This is explicitly a SPIKE, not a feature, per the project's own standing
directive ("Validate an experiment on a sample before the full run" --
CLAUDE.md): the design under test (capture-then-replay over real controls)
could be unsound, and finding that out in an afternoon is the point, not a
full build that discovers it the hard way. No production behavior changes
as a result of this Mission landing. A follow-up Mission (contingent on the
verdict here, not written yet) does the real build.

## What "safe" means, precisely

Three independent things must each survive a RIGHT-click's full
capture-then-release cycle landing on real content,
checked with actual synthesized `NSEvent`s against REAL views (not
assertions about what AppKit "should" do):

1. A plain right-click (down, up, no meaningful drag) on a pane row that owns
   a SwiftUI `.contextMenu` still opens that menu.
2. The same, on a sidebar row (`.contextMenu { rowMenu(p) }` over a real
   `List(selection:)`), AND the `List`'s own left-click-to-select behavior is
   unaffected by a right-click-capturing monitor being active nearby.
3. A right-click-DRAG (an actual gesture) on the SAME row does NOT also open
   that row's context menu -- the two must stay mutually exclusive from the
   user's point of view.

## Validation criteria (per the standing experiment directive)

| ID | Required | Failure that voids the spike |
| --- | --- | --- |
| V1 | Criteria (this table) are written BEFORE any fixture runs, into this document, including what a failing result looks like. | Writing criteria after seeing results. |
| V2 | The test fixture mounts REAL production views -- an actual `.contextMenu`-bearing pane row (reuse an existing one, e.g. a Files row or a sidebar `projectRow`) in a real `NSWindow`/`NSHostingView`, off-screen at `(-10000, -10000)` per this repo's own test convention -- not a hand-rolled stand-in menu. | A synthetic/simplified menu fixture that could pass or fail independent of the real `.contextMenu` machinery. |
| V3 | A direct unmonitored native right-click on the same real row must open and close the expected menu under this harness. A destroyed/unmounted original target must refuse replay, and a recognized drag must produce zero replay/menu tracking. | A blind direct positive makes the instrument INCONCLUSIVE, not a replay FAIL. Existing strip callback counts do not prove that a real menu reopened. |
| V4 | Menu-open evidence is the actual expected NSMenu beginning and ending tracking, retaining the exact same object and production item signature. `.contextMenu` builder calls, forwarding counts, geometry and screenshots alone are not accepted oracles. | Treating eager menu construction or "nothing crashed" as presentation. |
| V5 | A verdict is recorded per claim (1/2/3 above): PASS, FAIL, or genuinely INCONCLUSIVE (and why), with the actual evidence (log excerpt, assertion diff) -- not "seems to work." | A verdict with no attached evidence; smoothing an inconclusive result into a claimed pass. |
| V6 | No cloud quota, installed-app action, install/restart or permission/signing changes. Native execution is limited to an isolated test process and owned fixture windows; normal hooks and workbench land record the verdict. | Calling an actual AppKit experiment "source-only," or claiming physical-keyboard/mouse verification. |

## What happens next, depending on the verdict

- **All three PASS:** a follow-up Mission (not written here) extends Mission
  744's coverage model to right-click too, reusing the SAME `PaneMarker`
  infrastructure, gated on this evidence.
- **Any FAIL or INCONCLUSIVE:** do not retry the same approach hoping for a
  different result. Report exactly which claim failed and why (the specific
  AppKit/SwiftUI mechanism that didn't cooperate), so the next attempt -- if
  any -- starts from a diagnosed cause, not another guess. Middle-click
  (Mission 744) remains the sole full-pane/sidebar gesture path for
  trackpad users until this is resolved; that is an honest, named limit, not
  a silently dropped promise. Middle-button support does not supply a button
  a trackpad lacks; the existing right-button strip remains the trackpad path.

## Preregistered first sample (before native execution, 2026-10-11)

Inventory found two false-positive risks in the initial design. The existing
`DesktopGestureNativeTests` nativeClick counter proves forwarding, not real
menu tracking. `MenuLazinessProbeTests` demonstrates that a SwiftUI contextMenu
builder can run while the menu is closed. V3/V4 above therefore use actual
tracking of the production menu, not either proxy.

The first sample is deliberately smaller than the three-claim final scope:
mount the real `ChatTabStrip`/private `ChatTabPill` with one item and an inert
`onMoveToOtherPane`. No chat objects, providers or installed owner window.
Require its actual “Move to Other Pane” menu signature. A test-only monitor
may capture/replay; no production right-click path changes. Only after this
instrument discriminates may the same approach be assessed on actual Files
and sidebar controls. Those claims stay UNKNOWN until sampled.

| Sample criterion | Required actual result |
| --- | --- |
| S1 Native positive | Exact queued right-down/up reaches the real mounted pill; one expected NSMenu begins and ends tracking on the same object. A missing native positive is INCONCLUSIVE and stops dependent claims. |
| S2 Replay treatment | Original down/up were consumed by the installed test monitor, a single replay pair was delivered through its one-use bypass, and the same production menu tracks once. Count each stage separately. |
| S3 Dead-target negative | The captured original row is removed before release; the adapter records explicit refusal, zero replay and zero expected menu tracking. No substitute target/window. |
| S4 Drag exclusion | Actual delivered down/drag/up yields a recognized gesture, zero click replay and zero expected menu tracking. A mere callback invocation or unmeasured classification is not a gesture verdict. |
| S5 Isolation and bounds | Only offscreen, non-key/non-main fixture windows. Remove owned monitors/observers/timers and close owned windows. Each test child has a 15-second outer deadline; actual menu cancellation is owned and bounded. No owner-app action, TCC, signing, provider or study generation. |

AppKit's installed `NSMenu.h` explicitly permits offscreen contextual menus to
move onscreen. A brief test-owned popup is possible; invisibility is not
promised. Its exact menu object is canceled by a timer in native event-tracking
and default run-loop modes, and matching end tracking must be observed. An
outer timeout is an instrument/resource failure, never a replay verdict.
Synthetic events must bind exact type/button/window number/point and queue
identity. `event.window == nil` with a valid number is recorded, not treated
as native delivery proof. No native child or compiler has run for this sample
at preregistration; peer 742 owns the next compiler/native phase after 744.
The AX locator uses the production pill's button role plus exact label/title,
uniqueness and measured frame, following `ChatTabClickRoutingTests`. Its
contained Text child is not an alternative click target. This source-supported
ambiguity was corrected during preparation, before any native sample.
The private child controller `run_rightclick_sample.py` (SHA256
`ce9aeb1e9d4029f779333b93fee05c0cc9c288b00d47ea8344d9f0436133ec59`)
is retained under `/private/tmp/commandem-744-middle.q3t6il/`. It runs exactly
one named XCTest case per fresh log/receipt, enforces the 15-second child
deadline and records actual child terminal, signals and owned group closure.
The native cases are opt-in (`COMMANDEM_RIGHTCLICK_SPIKE=1`); ordinary full
hooks do not launch a popup probe. Explicit sample results, including any
skip/INCONCLUSIVE or timeout, are required separately and cannot be certified
by the ordinary hook's success.
The dead-target case unmounts the entire captured hosting view (and therefore
the pill). It does not certify removal/replacement of one row while its host
stays mounted. Drag exclusion observes one second after release, not an
unlimited future guarantee. Menu ownership is qualified by the sole-input
isolated child plus expected production signature and exact tracking object;
the logged fixture window number is not independently read from the menu.

## Results

### First native sample: INCONCLUSIVE; dependent sampling stopped

At 2026-10-11 15:20:33–15:20:35 UTC, the isolated child ran exactly one case:
`testDirectUnmonitoredProductionPillBeginsAndEndsNativeMenuTracking`.
The production pill's accessibility locator returned zero candidates. XCTest
skipped the case after 2.182 seconds with this exact diagnostic:

```text
INCONCLUSIVE: production pill could not be located uniquely; candidates=0
Executed 1 test, with 1 test skipped and 0 failures (0 unexpected)
```

The exception occurred in `fixture()` before `directPositive()`, event creation
or dispatch. No expected menu begin/end tracking witness was recorded. Consequently, treatment
was **not delivered**, the native positive and menu oracle did not calibrate,
and no discriminating replay/removal/drag control was reached. XCTest's
“passed” suite label and both successful process terminals certify termination,
not a native-menu PASS. A separate saved-evidence reader confirmed this boundary.

| Criterion | Actual verdict and evidence |
| --- | --- |
| S1 Native positive | INCONCLUSIVE: the real pill was not located; no event/menu tracking witness. The missing locator's underlying mechanism is UNKNOWN. |
| S2 Replay | NOT RUN: the preregistered direct-positive stop prevents a replay verdict. |
| S3 Dead target | NOT RUN: no removal/refusal discrimination was attempted. |
| S4 Drag exclusion | NOT RUN: no gesture or menu-exclusion discrimination was attempted. |
| S5 Bounds and closure | Child PID/PGID 23337 terminated naturally with code 0 in 2.497825541 seconds, below the 15-second deadline; no timeout or signals; owned group absent. A separate fresh PID/PPID/PGID scan also found no owned rows. No whole-machine quiet claim. |

For the original three scope claims, pane replay and sidebar replay/selection
are **UNTESTED**, and right-drag menu exclusion is **UNTESTED**. The smaller
calibration sample itself is **INCONCLUSIVE**. V1/V2 are supported by the
preregistered source/design and production `ChatTabStrip` construction, not by
proof that a real pill was located. V3/V4 remain unsatisfied; V5 records the
negative honestly. The run stayed inside V6's isolated-process scope.

Source cleanup follows `fixture()`'s catch/disposal path, and the child/group
closed. There is no independent window-count cleanup telemetry in this run;
exact window-cleanup certification is therefore not claimed. Menu-oracle and
capture-monitor creation were never reached. The replay, removed-target and
drag output paths remained absent. The native/compiler slot was explicitly
released in board receipt `1791732143395502000-1`.

### Saved-source locator audit: no convicted cause

The preparation paragraph above analogized the locator to
`ChatTabClickRoutingTests`. A follow-up saved-source audit narrows that claim:
the working test locates only **New chat tab** by accessibility and clicks pills
using scroll-document coordinates. Its PASS therefore does not validate this
spike's pill `.button`/exact-label/positive-frame conjunction. Its helper also
accepts `accessibilityValue`; this spike accepts label/title. There is no saved
runtime evidence of value-only exposure, so adding it is not an established fix.

The actual fixture's title/agent/busy inputs do produce the expected production
“Codex” label, and production declares the button trait. Neither source fact
proves the runtime AX role or accessible-tree presence. No deterministic input
or label mismatch was convicted, and the existing locator is unchanged.
The smallest future diagnostic would retain that exact predicate while saving
one bounded fixture-tree snapshot: traversal count/cap, roles, label/title/value
matches, frame eligibility, and same-tree New-chat-button presence. That would
discriminate missing tree, role/text mismatch and invalid geometry without
silently widening the target. This is a proposal only; no tree query, instrument
edit or native retry was performed by the follow-up audit.

### Reconstructable evidence and preparation negatives

The actual sample parent was whole accepted
`0d6c88b058334c2475763d3276dff91ae59ccbf6`. Compiled fixture input SHA256 was
`a81832916fc3329802baa314b21cd6eb2f908b803d94033a13d2883d3444d360`;
the later header-only clarification does not change its runtime code. The
private controller was the preregistered `ce9aeb1e…` body above, invoked once.
Its actual terminal receipt records child 0; the outer tool also returned 0
(`c37ca5`, session 46633), without timeout, exception or cleanup signals.

Saved evidence under `/private/tmp/commandem-744-middle.q3t6il/`:

- `745-direct-1.log`, SHA256
  `f2fbe7fc5465915c49cb305477e4c93befad22be344b8af90f5042de31ed916a`.
- `745-direct-1.json`, SHA256
  `74a70cd96775d497ff0c304b063973aa5d6dafaa8beab01db7ec2cf92ffae0a2`.
- `745-compile-1.log`: build-tests terminal 0, 253.27 seconds, on `bffb21bc`.
- `745-compile-2.log`: build-tests terminal 0, 44.32 seconds, on the actual
  sample parent above. Existing compiler warnings are retained; this is not
  a warning-free-build claim.

An earlier orchestration error is retained separately: the workbench
fast-forward refused a transient own `index.lock`, but a semicolon diagnostic
chain returned 0 and the first compiler announcement incorrectly claimed the
latest parent. That was the controller's error, not product evidence. The lock
disappeared naturally without deletion; after the first compiler terminated,
a checked fast-forward succeeded and the incoming source was compiled again.
No native sample launched before that correction. Board correction
`1791731199682554000-1` retains the original false-parent claim and its limit.

### Decision and next step

**NO-GO for expanding production right-click capture.** This sample neither
proves replay safe nor refutes replay: the missing production AX target stopped
the instrument before that boundary. Do not infer a TCC, offscreen-host or
SwiftUI cause, relax the locator, or automatically retry dependent cases.
The next bounded investigation must discriminate why the production locator
returns no candidates; any revised instrument needs new written criteria and
successful native calibration before replay claims.

Mission 745 remains open. Mission 744's middle-button path and the existing
right-button strip are unchanged. No installed owner-app action, global input,
permission/signing change, provider call, install, restart or push was performed.
Normal full-suite acceptance of this test/report unit is separate from this
inconclusive native result and must not reclassify it.

### Actual engine lifecycle observation prerequisite (2026-10-18)

The held-right adapter needs the existing engine's actual lifecycle, while the
existing recognizer, profile and action dispatch remain the single authority.
A13's diagnostic AppKit receiver demonstrated empty restoration, recognized
release and cancellation after framework recognition. In the cancellation arm,
the pass-through event witness saw the original UP but the cancelled framework
wrapper did not receive it. A future adapter must therefore retire the retained
engine latch using the existing pass-through release observation, bound to the
exact captured cycle/window/button identity. This is cleanup only: no replay,
second classification, duplicate dispatch or current-hover retargeting.

The A15 pre-began-cancellation baseline returned the desired no-native-action
result before this observation instrument was applied. The framework remained
possible through the observation and reset after window closure. That result
neither convicted unsafe native fallback nor proved true discard versus retained
buffering, later-stream recovery or supported global hierarchy. The earlier
A13/A15 fixtures also recorded an unsupported NSHostingView subview warning.
Those limitations remain; the observation seam is not a fix for an observed
unsafe-fallback defect and does not activate held-right input.

`DesktopGesturePadNSView.cycleObserver` is nil by default. Its transient typed
accepted-start/context/cycle and actual first terminal result are not encoded,
logged or exported. Clock and move can emit a terminal before their cleanup
`cancel` returns nil, so the instrument retains that actual result and reason.
Release latches its first result before native/action callbacks can reenter
cancellation, then notifies only after its existing cleanup returns. Observers
never dispatch actions. Each cycle captures its observer and prevents duplicate
notification before invoking it; consumers must weakly capture UI owners and
reject late old-cycle observations. The legacy unconditional cleanup's behavior
for a synchronously reentrant new DOWN is not changed or claimed fixed.

Focused actual-engine tests use plain NSView/window fixtures and inert callbacks
to check all four terminal emission sites, context/reason retention, release
cleanup ordering, captured cycle identity, reentrant once-only delivery and
unchanged nil-default effects. Global right-button routing, all six region
admissions, child arbitration, real sidebar/native-text context preservation and
supported production hierarchy remain separate acceptance work.


## 2026-10-28 resumption: sidebar prerequisite measured, replay still open

The finish-up review compared the archived workbench with current source
`5650fe154`. The old private SwiftUI pill is superseded: `ChatTabStrip` now
renders `ChatTabBarHost`, whose actual AppKit chip supplies `menu(for:)`.
The integrated nil-default gesture lifecycle observer and its tests already
match the old workbench; they were not imported a second time. The old
workbench's toolbar commit is also already delivered as `18d02bb09`: all
fourteen non-roadmap blobs match. None of those facts accepts broader replay.

The latest saved real-sidebar baseline had stopped before input with only
“receiver/semantic row did not mount.” Its readiness-only successor had
compiled on October 18 but never executed. The resumption ran one stripped
successor on unchanged production: the real DEBUG sidebar fixture, an inert
synthetic model with manifest preference synchronization disabled, injected
private stores, a disabled transient gesture profile, and a nonkey/nonmain
offscreen window under an ordinary NSView container. Admission precedes
NSApplication/model construction. No mouse/keyboard event, AX action,
explicit menu tracking, capture monitor, adapter or provider was invoked.
Real SwiftUI rows can eagerly build menu descriptors; that is not a native
menu-opening witness.

Criteria were written first. Twelve external runner controls rejected missing
discovery, zero/skipped tests, missing observations/predicates/terminals and
failed cleanup/frontmost facts; a valid admission refusal remained a distinct
accepted instrument result. Three additional shell controls proved that a
failed controls child or an invalid zero-exit receipt cannot start the passive
observation. Independent authors reviewed the frozen source, runner and both
actual native phases. The FIFO runtime turn ran controls first and observation
only after their strict gate passed; each child kept its own environment,
logs, receipt and thirty-second outer bound. The original sidebar admission
loop remained two seconds.

| Actual stage | Result and limits |
| --- | --- |
| Build/discovery | Natural exit 0 in 553.983 seconds; both exact methods discovered, no test method executed during discovery. |
| Predicate controls | One selected method passed, no failures/skips; natural exit 0 in 0.485 seconds. Healthy and seven opposed predicate cases were exercised. |
| Passive sidebar observation | One selected method passed, no failures/skips; natural exit 0 in 2.654 seconds. This is observation completion, **not receiver admission or menu success**. |
| Existing prerequisites | All 46 samples saw one native table with three rows and the correctly attached gesture marker/region/window. |
| Missing prerequisite | The exact expected semantic project identifier was absent in all 46 samples (`semantic_count = 0`). No target point could be derived. `semantic_unique`, `semantic_contains`, `marker_contains` and `table_row_hit` stayed false; admission ended at its original deadline. |
| Cleanup/binding | Owned window detached/closed, private defaults removed, frontmost application equal before/after, source/binary unchanged, both children naturally joined and their groups absent. |

The four retained SwiftUI warnings concern SceneStorage, State and StateObject
access outside an installed view/lifecycle in the extracted fixture. Their
relationship to the absent semantic identifier is **unknown**. This sample
names the failed prerequisite; it does not convict a product defect or justify
changing AX traversal, row identity, timeout, routing or user preferences.

Evidence is retained in orchestration under
`evidence/codex-replay-resume-20261028/`: preregistration, exact temporary test,
source/config freezes, separate raw logs, receipts and final grade. The test
was removed from the warm workbench only after the final grade and byte proof;
this report introduces no production or shipped-test change.

- Temporary test SHA256: `f19f8f74980946dc7d8743c7ae09d421973350047c2062a7fd27a88eab1d9968`.
- Compiled test executable SHA256: `67798dce2a4bc88b84d87f0ee187ab5d29705da8072729242e9cac59f5fc2aeb`.
- Grade: **qualified receiver-admission refusal; underlying cause unknown**.

Earlier A12 direct native-bar and A13 framework-restoration results retain
their own limited lifecycle/action evidence. A13's unsupported NSHostingView
insertion warning remains; A9 manual replay proved only menu BEGIN, and A16
is an uncompiled private proposal. They do not combine into a qualified
production pane/sidebar replay matrix. All earlier failures and negative
results remain retained.

The bounded readiness task is complete. The broad Mission stays open:
production capture remains strip-confined, and menu replay, sidebar selection
and drag exclusion remain unaccepted. Any successor must first qualify the
real installed target and its direct native-menu positive; no automatic retry
or production widening follows this result.


The archived `codex-chat-adoption` workbench was subsequently retired through
normal removal. Its five tracked deltas and two untracked tests were verified
byte-for-byte against the archive, its unique commit remains on the archive
ref, and the two remaining cached binaries were preserved separately. Only
that verified owned delta was cleared; the clean branch moved to a recorded
main commit with `reset --keep` before removal. No force operation, foreign
workbench edit, primary source edit or installer was involved. The separate
clean, fully landed browser-harness workbench was also removed normally after
its ignored outputs were archived and verified. Recovery reviews are tracked
under Mission `m-83bde91e`; transferred recovery workbenches remain untouched.
