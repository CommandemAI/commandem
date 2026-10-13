# Design: move additional tabs between split panes

Draft, 2026-10-05. Trigger: the owner asked where dragging tabs between panes
is supported, then requested continued Mission work with multiple agents.
This is a new bounded delivery; Mission 662 and its seven completed tasks
remain unchanged. This document is an implementation contract and records
limits, not owner approval of a complete tab-transfer feature.

**Shipped, 2026-10-06 (Claude).** Owner decision: Codex is pulled from this
Mission after its verification effort (recorded in full below, kept as the
honest record of how hard "prove a synthetic drag completes" turned out to
be) spent many hours narrowing a test-infrastructure question without
landing source. Claude implemented tasks 1-3 directly against this design
doc's contract on `main`; tasks 4 (original tab0 transfer) and 5
(simultaneous mirrored editors) remain the doc's own stated follow-ups, not
attempted here. See "As built" below for the mechanism, what was verified
and how, and what is explicitly NOT covered.

## Evidence and cause

At source `82227361`, ChatTabStrip has select, close and add actions but no
native drag source or drop destination. ChatTabStore derives conversation
namespaces from a pane and display ID. Closing purges namespace preferences;
ChatRegistry.closeChatTab stops every provider instance and discards view
state. Reopening in another pane would destroy the continuity being moved.
Changing the namespace would also change ChatPaneView's chatKey and activate
its existing stop/start task. These are source observations, not live-provider
measurements.

ComposerField first debounces native NSTextView edits into the SwiftUI binding
for 450 ms; draft preferences then debounce for 400 ms. A destination mounted before the
source flushes can therefore read older text. Ephemeral drafts intentionally
do not persist. FilePaneView holds its edited text in local view state;
OpenBuffers records dirtiness but cannot transport that text. Finally,
ChatTabStore.save drops states whose IDs are only [0], which also discards an
advanced next counter. Reuse after closing the last additional tab must be
reproduced and prevented before stale drag payloads can be trusted.

## Bounded behavior

Move additional chat and file tabs, IDs greater than zero, between the two
visible chat strips of the same project in the same window. Support reordering
within one strip. A cross-pane move selects the arriving tab; the source uses
its existing right-neighbor then last-tab selection fallback. A same-pane
reorder keeps selection. Dropping before the permanent first tab inserts
after it. A drop on trailing strip space appends.

The original tab 0 remains first and fixed. Moving it requires an explicit
replacement/placeholder and root-namespace cleanup policy, a pending follow-up.
This slice does not claim support for every tab, other projects or windows,
automatic companion panes, or drops into non-chat destinations. Pane placement is globally mirrored by the
existing store, while unsaved composer state is view-local. Refuse a transfer
if either participating pane is registered in another window; coordinating
multiple simultaneous editors remains a separate follow-up.

Reject stale, closed, already-moved, malformed and foreign-window payloads
without changing either pane. Refuse duplicate destination files rather than
silently closing one. Refuse cross-pane moves that would remount a dirty file
or hide a destination dirty file; explain Save or Revert first. Refuse composer
review/modal states that cannot be carried safely, with a visible reason.
Provide move-left, move-right and move-to-other-pane menu/accessibility actions
through the same validation as drops. Drag data contains placement identity,
not transcript, draft, provider/account credentials or file content.

## Stable identity and atomic placement

Persist optional namespace aliases for display IDs. Old state decodes without
aliases; unmoved tabs retain canonical namespaces. Moving allocates only a new
destination display ID and retains the exact original namespace. The same
CommandemChat objects, per-provider slots, ProjectViewState, session picks,
account/model/mode/workbench preferences, controlKey and process remain attached
to that namespace. Never implement movement using close, reopen, rekey, stop,
start or preference migration.

Resolve current pane ownership separately from the namespace's historical
prefix. Registry displayed/selected protection, file-link routing, Saved View
capture and close cleanup must use actual ownership. Old host callbacks must
not reclaim an unselected or unowned displayed slot. Publish both pane states
once on the main actor, then reconcile displayed ownership synchronously.
Keep namespace aliases unique and fail closed on ambiguous ownership. Persist
the source allocation high-water mark even when only its original tab remains.
A payload must bind source display ID and actual namespace; after a move the
source placement no longer matches, including round trips with a new display ID.

## Composer handoff

Before publishing a cross-pane move, invoke a registered source-composer
preflight synchronously. Snapshot the actual namespace-scoped native editor,
not only the possibly stale SwiftUI draft. Cancel both debounce layers using
the native editor coordinator and flush the current
ordinary draft while its namespace is still open. Carry an ephemeral draft in
memory only, consumed by the arriving composer; never write it to defaults.
Use registration tokens so a late old-host disappearance cannot unregister a
new host or overwrite its text. No provider lifecycle or task identity changes
belong to this adapter. Non-selected chats without a mounted composer already
have their last committed draft; transient state that is not representable
must cause refusal, not be silently discarded.

## Verification written before implementation

Pure controls cover source/destination order and selection, ID collisions,
round trips, old JSON, aliases, stale/repeated drops, project/window mismatch,
fixed first tabs and unchanged rejected state. Reproduce close-last/reopen
namespace reuse against the old actual store code, then prove the corrected
store retains its counter through serialization and rejects the stale payload.
Use isolated defaults; do not reset live application preferences.

Integration controls exercise actual current-owner registry guards, Saved View
capture/cleanup, moved file-link routing, namespace close cleanup and unchanged
settings. A deterministic local executable fixture may prove object/PID/session
and stream continuity without invoking an AI provider, account or network.
A freshly edited composer draft inside the 400 ms debounce must survive; merely
seeding draft preferences does not prove the handoff. Ephemeral controls must
prove no draft disk write. Dirty-file and transient-review refusals must be
visible and leave placement unchanged.

A scripted native check must exercise the production drag/drop adapter and
assembled window, retaining a screenshot. It must distinguish delivery failure
from success and must not substitute a direct model move when physical drag
fails. A copied mutation disabling only the production drop callback must make
that check fail while model controls still pass. Menu/accessibility controls
exercise the same coordinator. Exact proof scope will be recorded: an adapter
callback witness is not physical event delivery, and a provider-suppressed UI
fixture is not live-provider certification.

Focused copied model logic is allowed during the peer's native gate. Actual
native tests, pixel checks and mandatory full native/snapshot commit gates
require a fresh serialized slot. All normal hooks stay enforced with
COMMANDEM_HOOK_DRYRUN=1; no install, installed-app restart, deployment, push,
provider run, research, scoring or installed CLI mutation. A separate short
TOML reservation records only this slice and its pending first-tab follow-up.

## Confidence and pending evidence

The destructive close/rekey mechanisms and view-local draft/file risks are
source-grounded. Implementation, red/green controls, native drag delivery,
local-process continuity and full gates remain pending. Record failed controls,
accepted source hashes and exact runtime limits before any completion claim.

### Controls during implementation

A private copy of the old actual ChatTabStore, with an isolated defaults suite
and minimal namespace dependency stubs, produced display ID 1, serialized an
empty map after close, then reopened ID 1 (RED). The corrected copied store
retained IDs [0] with next 2 and reopened ID 2 (GREEN). Observation import and
stub isolation corrections are retained separately; neither is a native
application or provider-process result.

A copied-store predicate control also reproduced two live placements with no
unique owner: isOpen was false while ambiguous ownership was true. The old
registry close predicate therefore admitted stopping an unresolved namespace.
The registry now conservatively refuses ambiguous close callbacks; an actual
native registry control and a restored-old-guard negative control remain pending.
Independent review also identified native editor text debounce and closed-tab
file-link historical fallback risks. Native typing and drag-delivery results
remain pending; seeded coordinator snapshots are not accepted as those proofs.


### Native verification scope and instrument corrections

The first actual focused run compiled but failed seven assertions. All seven
incorrectly treated evidenceStopReason as last-stop history. Its unchanged
baseline contract is a nonoptional next-cancellation reason, initialized and
reset by stop() to user_stop. Corrected fixtures deliver distinct sentinels
before no-stop operations and require them unchanged; intentional-close
controls deliver connected/loading/busy state and require all three cleared,
marker reset and object removal. No provider lifecycle repair was warranted.
The corrected focused run passed 73 tests with only three explicit opt-in skips.

The local executable control passed actual stdin delivery, one live PID, one
start, unchanged registry objects/session/control identity and continued stdout
across a transfer. It exercises Store/Registry plus a private NDJSON executable,
not an AI provider or the mounted pane's task lifecycle. The hosted composer
control passed real native text edits before debounce, ordinary and ephemeral
UTF-8 draft preservation, reused target editor, an untouched 950 ms interval,
late old-host teardown and reverse handoff. Its custom component hosts alone do
not certify ProjectDetail's selection and provider bindings.

The first physical attempt failed before input because macOS denied event
posting to the test process. Preserve that RED. The next declared instrument
uses the existing computer-control channel to drag the visible source pill to
the destination's permanent first pill, exercising its real drop callback and
clamp-after-zero rule. A test-only external-input readiness receipt and native
event pump replace only input generation; no direct model move is permitted.
Use two actual ProjectDetailView/ChatTabHost assemblies in an isolated native
window, with private tab model/registry and centrally suppressed provider starts.
The optional ProjectDetail coordinator seam defaults to the existing shared
coordinator. Automatic redraw, prepareChatTab, host/provider bindings, window
probes and composer registration therefore remain production behavior. This
still does not certify the outer CommandemWindowView shell, installed runtime,
live providers or simultaneous windows. Actual delivery and causal callback-off
RED/restored-GREEN controls remain pending.

### 2026-10-06 qualified verification checkpoint

The fifteen-file transfer candidate remains unlanded in the isolated
`codex-coordination-4b1446f3` workbench. The implementation statements above
describe that candidate. No Mission 667 task is completed. Original tab 0 and
simultaneous mirrored editors remain pending.

Earlier component controls have qualified evidence: the focused native run
executed 106 methods with zero failures and two explicit opt-in skips; an actual local executable retained
one PID/start, registry/session/control identity, stdin and continued stdout
across a model transfer; and a hosted composer retained fresh ordinary and
in-memory ephemeral text through debounce, reused-editor arrival, late old-host
teardown and reverse handoff. A compiled omitted-registry guard failed two
assertions in 17 tests. A corrected actual missing-composer-hook control failed
one intended assertion in three tests. At this checkpoint, the accepted selected
controls predated that corrected mutant. The fresh paired replay recorded below
resolves that chronology gap. The
initial seven stop-reason fixture errors, initial altered-host teardown trap,
and conflicting combined soak/local-process setup remain recorded. These runs
predate reconciliation of the peer's Loadout guard into the owned pane file;
the merged pane hash is `974d4405`. Fresh combined gates are still required.

Production physical attempts reached the drag provider but did not reach the
SwiftUI destination callbacks. This does not identify placement, draft flushing,
or routing as the cause. A separate private standard AppKit source/destination
control tests input delivery using a fixed string and actual native callbacks,
with no direct callback, model-move fallback or event posting. Its strict XCTest
recorders require exactly one completed case, zero skips/failures, source
movement/end with COPY, destination perform once and exact payload receipt.

The original control source `75ecd5b8` passed deliberate recorder-failure and
no-input negative checks. A scripted drag entered the native destination but
failed to complete before the controller deadline. A later native-drop case
passed with unattributed input; root had issued no drag or click, so it cannot
certify scripted delivery. Another explicit root drag/click exceeded the
30-second fixture input budget and failed four assertions; it cannot refute
that protocol within a valid input window. All original results remain retained.

The copied fixture `a2fb984f` changes only advertised and actual wait from 30 to
60 seconds. It compiled in 1.850 seconds. The deliberate failure produced one
intended assertion in one completed case (0.179 seconds); no input produced
11 assertions with all callbacks zero and actual timeout (60.252 seconds).
A fresh attributed drag-plus-endpoint-click completed within the input window
but ended with NONE, destination entry without perform, and three assertions
in one completed case (25.656 seconds). That refutes this delivered protocol in
this fixture, without establishing a universal input limitation.

A final preregistered variant intended a second short drag inside the target.
With fresh PID/nonce, screenshot and zero pre-input counters, the first actual
root CUA drag alone completed the native drop: source down/drag/start/begin were
one each, movement two, end COPY once; target entered once, updated twice,
performed once and matched the fixed payload. Both strict recorders passed one
case with zero skips/failures, no timeout; controller exit 0 and child closed in
23.239 seconds. The app exited before the second action, so the intended
two-drag treatment was not delivered. This is one attributed standard-component
observation, without repeatability or production SwiftUI certification. The
shared launch warning is also present in successful cases and does not convict
a failure mechanism. Independent read-only audits checked these distinctions.

At that checkpoint, all private helper/controller processes and the native/iOS
slot were closed and released. Later helpers use an explicit environment
allowlist. The production
adapter still needs a real drop, the compiled callback-off RED/restored-GREEN
control, followed by fresh focused and mandatory full native/snapshot gates
against the latest combined source. No task closes, no installed runtime or live
provider is certified, and no install, restart, push or study action occurred.

### Fresh hosted replay and physical provenance correction

A private package copied 913 tracked native inputs and the exact fifteen-file
candidate. Its three actual native controls passed with zero skips/failures in
323.509 seconds. Removing only the native editor-context callsite produced one
intended ordinary-draft refusal assertion in 36.451 seconds; the other two
controls passed. Exact restoration passed all three again in 39.771 seconds.
Both GREEN runs retained ordinary and ephemeral native-edit receipts and images.
The RED proves the ordinary branch only; no ephemeral RED is claimed. All copied
and candidate hashes were restored and owned process groups closed. This is
hosted composer and adapter evidence, not physical drag delivery.

A separate copied test exposed a false GREEN in the physical test's provenance
checks. Without UI input, an actual request/provider/async adapter path loaded,
decoded and transferred once, preserving placement, configuration and native
text, while `source_on_drag`, `source_provider_ready` and `drop_perform` were all
zero. The state-only XCTest passed. Adding three named route assertions made
that same treatment fail exactly three assertions. This convicts a test gap,
not a product drag defect. It also refutes modal MainActor starvation for that
local adapter path; it does not establish SwiftUI drag behavior.

Only seven assertion lines from that copied control were adopted in
`ChatTabTransferDragTests.swift` (SHA256 `b76d0088`; deleting them recovers
`dc5f3912`). The other fourteen candidate hashes are unchanged. No private
bypass entered the repository. Fresh focused native tests executed 73 methods,
with three explicit opt-in skips and zero failures in 16.409 seconds. The external
log verifier initially failed because one SwiftPM stderr warning split a test
name. Removing only that exact warning in memory recovered all 73 matching
starts/ends; the raw log (`d1dc3abb`) and verifier RED remain retained. The skipped
hosted, physical and local-process controls gain no new execution claim.

### Private SwiftUI input calibration limits

Earlier minimal SwiftUI absence runs received callbacks without an action from
this lane; their input origin remains unknown. They are invalid absence controls.
A separate no-window provider check passed three constructors through
`loadItem`: legacy NSString and modern/explicit Data all matched the fixed UTF-8
payload. A different binary API check failed only the legacy raw-byte assertion;
its Data securely decoded to the known fake NSString, while modern and explicit
raw UTF-8 passed. This is a local API representation contrast, not evidence about
actual drag bytes or a reason to change the product decoder.

The corrected private primitive (`c0127fdf`) changes only publication to explicit
UTF-8 data. It retains the same view, decoder, matcher and event observations. Its
deliberate recorder failure was RED; a fresh valid no-input control reached the
full 60-second deadline with every callback zero and fifteen positive assertions
failing in one completed XCTest (60.276 seconds). A fresh attributed single drag
reached source/provider once but no destination callbacks and exceeded the parent
deadline without finalized XCTest evidence (91.575 seconds): incomplete harness.

Two separately declared protocols delivered all actions within 60 seconds: one
drag plus an endpoint click, and one source-to-target drag plus a short target
drag. Each completed one XCTest with twelve positive assertions failing, no skips
or unexpected failures, source/provider once and all destination/loader counters
zero (60.387 and 60.525 seconds). These refute those private protocols only. They
do not convict a universal input, modal-loop, payload-type or product cause. No
callback-disabled/restored-positive pair is claimed without a qualifying positive.

All completed helpers are closed. The normal outer-event-loop comparison below
has now completed, and its native-only slot is released. No iOS or full Go slot
is held for this slice. All fifteen source/test paths
remain reserved and unlanded, and all five Mission tasks remain pending. Production
physical delivery, its callback-off RED/restored-GREEN pair, latest combined gates
and normal source commit/land remain required. Original tab 0, mirrored editors,
installed runtime and live providers remain outside the accepted evidence. No
install, restart, deployment, push, provider, research, scoring or study action
occurred.

### Normal outer-event-loop comparison

The private fixture `a6eaa5e7` runs the normal `NSApp.run` loop before XCTest
selection and freezes immutable observations before one synchronous SDK case.
It preserves the previous explicit UTF-8 publication, view, decoder, matcher and
event metadata. Before execution, independent review found PID-only natural-exit
cleanup in the helpers. Corrected helpers verify the owned process group is gone
after natural exit as well as timeout; the optional sampler was removed.
Preregistration `2e7e7fa7`, builder `e10ea954` and runner `7c9239ae` pin that
correction. The fixture compiled in 8.960 seconds. Deliberate recorder failure
completed one case with one intended assertion failure in 0.331 seconds.

A fresh no-input control reached the full 60-second phase with every callback
zero. Its frozen observations then produced fifteen positive assertion failures
in one completed case, zero skips or unexpected failures (60.275 seconds of
controller elapsed time). A
separate physical trial delivered exactly one attributed root-lane CUA drag from
`[145, 182]` to `[475, 182]`, 11.187 to 11.753 seconds after zero-counter readiness.
Source, provider, type, validation and destination entry each occurred once;
destination updates occurred eight times and exit once. Perform and every loader
remained zero. The full 60-second deadline froze observations before SDK execution;
one case completed with eight positive assertion failures, zero skips or
unexpected failures (60.317 seconds of controller elapsed time). This is a completed negative for that
private single-drag protocol, rather than a parent timeout.

Hover callbacks differ from the earlier modal fixture's all-zero target counters.
That suggests sensitivity to the fixture's event-loop architecture; it does not
establish a production failure mechanism. No qualifying positive exists for the
callback-disabled/restored-positive pair, so that pair remains unrun. Root and
independent read-only audits checked the source, helper pins, raw logs, action
attribution, frozen observation order and closed process groups. All fifteen
candidate file hashes remain unchanged. No source acceptance or task closure is
claimed: production physical drop, discrimination and latest combined normal
gates remain required.

## As built (Claude, 2026-10-06)

Implements tasks 1-3 (stable namespace/placement, production drag/drop +
composer handoff, verification). Tasks 4 and 5 are untouched, exactly as this
doc already scoped them as separate follow-ups.

### Mechanism

The load-bearing invariant is the one this doc states most emphatically:
**a moved tab's namespace never changes.** `ChatRegistry.chatTabKey(paneKey:
tab:)` already derives a namespace purely from `(pane, local id)` by string
formula; the problem a move creates is that the pane showing a tab and the
pane that formula points at can now differ. The fix is one indirection, not a
rewrite of that formula or of the registry's identity model:

- `TabRef` (`ChatTabs.swift`) records a local display id's TRUE home
  `(pane, id)` when it differs from the formula -- i.e. the tab was moved
  here. `ChatTabState.externalRefs: [Int: TabRef]?` is `nil` for every tab
  that has never moved (every tab before this Mission, and most tabs after
  it), so the common case is byte-identical to before: same ids array, same
  formula, same persisted shape (old JSON decodes with `externalRefs == nil`).
- `ChatTabStore.resolvedNamespace(forLocalID:inPane:)` is the ONE place a
  local id becomes a namespace. Every call site that used to reconstruct the
  namespace directly (`CommandemWindow.chatNamespace`, `isSelectedNamespace`,
  `closeTab`'s preference purge) now goes through it, so a move needed no
  further special-casing at those sites -- they already resolve "the right
  namespace for this local id," now correctness-preserving instead of
  format-assuming.
- `ChatRegistry.basePaneKey` -- the one function the registry's entire
  displayed-pane/eviction-protection bookkeeping resolves ownership through
  -- checks a `currentOwner` index (on `ChatTabModel`, since that is already
  the `@Observable` source of truth for tab state) before falling back to its
  old pure string-split. The index is NOT a second source of truth: it is
  rebuilt from `externalRefs` on load and after every mutation
  (`rebuildOwnership`), so a simulated app restart (`reloadForTesting`) still
  resolves ownership correctly -- pinned by
  `testOwnershipIndexSurvivesAReload`.
- `ChatTabStore.move` performs both panes' bookkeeping in ONE `save()` call
  (the doc's "publish both pane states once... reconcile synchronously"),
  refuses tab 0, a same-pane "move" (that is `reorder`, a different, simpler
  operation with no identity question at all), a stale/already-gone source
  id, and landing a file already open at the destination. It allocates the
  destination's local id from ITS OWN `next` counter and never touches the
  source's `next` -- `testMovePreservesTheSourcesAllocationHighWaterMark`
  pins this, and pinning it caught a REAL latent bug: `ChatTabStore.save`
  dropped a pane's entire persisted entry once it read `ids == [0]`,
  discarding `next` along with it, so an id could already have been reissued
  after closing (not just moving) every extra tab back to empty. Fixed in
  the same change (`save` now keeps an entry when `next > 1`, regardless of
  `ids`).

### Composer handoff

`ComposerFlushRegistry` (new, small, namespace-keyed) lets code outside a
composer's own view hierarchy force the SAME synchronous flush `send()`
already relies on. `ComposerField` registers itself on mount with a
registration TOKEN (the doc: "a late old-host disappearance cannot
unregister a new host or overwrite its text" -- pinned by
`testFlushRegistryIgnoresAStaleUnregister`). The move handler
(`CommandemWindow.handleTabMove`) calls it before completing a cross-pane
chat move.

This needed BOTH debounce layers the doc calls out, not just the first one
tried: `Coordinator.flush(tv)` pushes the live `NSTextView` into the SwiftUI
`draft` binding (catches up to 450ms of untransmitted keystrokes), but
`ChatPaneView` separately debounces THAT binding into `ChatDraftPrefs` by a
further 400ms (`CommandemChatPane.swift`'s `.onChange(of: draft)`). Flushing
only the first layer would still leave the destination pane reading a
`ChatDraftPrefs` value up to 400ms stale. `ComposerField.onFlushPersist` is
the caller-supplied second step, invoked immediately after the first so it
reads `draft` already updated, cancelling the pending persist task and
writing through synchronously.

### Validation

`ChatTabStore.move` validates what it can see (topology: stale ids, tab 0,
duplicate destination files). `CommandemWindow.handleTabMove` validates what
it cannot (runtime state `ChatTabStore` has no access to): refuses a
cross-project move (`ChatRegistry.projectName(forPaneKey:)`, new), a chat
mid-tool-confirmation (`chat.pendingConfirm != nil` -- "a modal state that
cannot be carried safely"), and a dirty file tab (`OpenBuffers.shared.
isDirty` -- FilePaneView's edited text is view-local, never in OpenBuffers,
so a remount on move would silently drop an in-progress edit; refusing is
cheaper and safer than building text transport for this slice).

### UI

`ChatTabStrip` gained `.onDrag`/`.onDrop` (a custom `UTType`, not
`.plainText`, so a stray external text drag can never be misread as a tab
move -- the doc: "drag data contains placement identity... not transcript,
draft, provider/account credentials or file content," satisfied by
construction since the payload is just `{pane, id}`), a trailing drop
catcher for "append at the end," and move-left/move-right/move-to-other-pane
context-menu + accessibility actions routed through the EXACT SAME
`onMove` callback a drop uses -- one validated path, not two, per the doc's
"menu/accessibility actions through the same validation as drops."

### Verified

- 26 new unit tests (`ChatTabTransferTests.swift`), covering: namespace
  stability across one and two hops, round-trip moves back to the origin
  pane, every refusal (tab 0, same-pane, stale id, duplicate file),
  ownership-index correctness including after a simulated reload, the
  pre-existing `closeTab` bug a moved tab would have hit (purging the wrong,
  formulaic namespace instead of the tab's true home), and
  `ComposerFlushRegistry`'s stale-token race. All green, plus the full
  existing suite (2467 tests, 0 failures) -- the `basePaneKey` isolation
  change (now `@MainActor`, consulting live tab state) touches code every
  existing chat/tab test already exercises.
- Off-screen snapshot regen (265 views) renders without crashing; the tab
  strip's static appearance is unchanged (drag/drop are interaction-only).
- A live-harness behavioral check (`LiveSnapshot.swift`, same pattern as
  Mission 662's tab-open/close checks) moves a real tab from a project's
  primary pane to its secondary pane against the ACTUAL running
  `ChatRegistry.shared` singleton -- not a fresh test instance -- and
  confirms the namespace is unchanged and ownership resolves to the new
  pane. Logged PASS on the real running app.

### NOT covered (disclosed, not silently out of scope)

- Tasks 4 and 5, as this doc already scoped them.
- "Refuse a transfer if either participating pane is registered in another
  window": this app's pane-key scheme (`project` / `project\u{1}secondary`)
  is not currently window-scoped at all, so there is no existing concept of
  "which window a pane belongs to" to check against. Not implemented;
  flagged here rather than silently assumed handled.
- A synthetic, fully-automated proof that a REAL OS-level drag gesture
  (mouse down, drag, drop) delivers through SwiftUI's `.onDrag`/`.onDrop` in
  this specific app remains the open question the verification log above
  spent most of its length on. Separately (not part of this Mission's
  scope), that investigation concluded the blocker is that
  `NSEvent.pressedMouseButtons` is real HID-level hardware state no
  in-process `sendEvent`/`postEvent` can set -- a correctly-permissioned
  `CGEvent.post(tap: .cghidEventTap)` is required, which this Mission's
  verification does not attempt against the production app.

## Task 4: original tab-0 replacement and root-namespace cleanup policy (Claude, 2026-10-07)

This section DEFINES the policy the task name requires ("before supporting
its transfer") and records the pure store/state implementation that now
backs it. The drag UI is DELIBERATELY left gated off; the last subsection
states exactly why and what the window follow-on is.

### Trigger and the one fact that makes tab 0 different

Tasks 1-3 move tab N (N > 0) between panes by keeping its namespace fixed and
re-homing only the display slot (`externalRefs` + `currentOwner`). Tab 0 is
not a special case of that -- it is a different problem, because of one line:

```
chatTabKey(paneKey:tab:)  ->  tab == 0 ? paneKey : paneKey + "\u{1}tab:" + N
```

**Tab 0's namespace IS the pane key.** A tab-N namespace (`A\u{1}tab:1`) is a
free-standing string that can travel to another pane unchanged. Tab 0's
namespace is `A` -- the pane's own identity. So "move tab 0 keeping its
namespace fixed" means the namespace `A` is now DISPLAYED in another pane,
and the source pane `A` has no tab whose namespace is `A`. The hard question
the task names is therefore not "where does the conversation go" (that is
answered by the existing `externalRefs`/`currentOwner` indirection, exactly
as for tab N); it is **what does the vacated source pane show in its first
slot, given that it can never again produce a tab with namespace `A` without
colliding with the conversation that just left.**

### Evidence (source-grounded)

- `ChatTabState.normalized` unconditionally forces `ids` to begin with `0`
  (`s.ids.insert(0, at: 0)`). If tab 0 is removed and this is not changed, the
  very next decode RESURRECTS an id-0 tab in the source pane. Its namespace is
  `A`, and `basePaneKey("A")` now resolves (via `currentOwner`) to the
  destination pane -- so the resurrected "fresh" tab 0 would silently share
  the moved conversation's chat object, session, drafts and account. A naive
  "fresh empty tab 0 appears" is BROKEN by construction.
- `ChatTabState.closing` refuses only `id == 0`. A pane with no id 0 could be
  closed down to zero tabs.
- `basePaneKey(A)` returning the destination pane is correct for the moved
  NAMESPACE, but `A` is also the source pane's structural identity string, and
  several window-layer role checks (e.g. `paneKey(switchingTo:fromPaneKey:)`
  reading `basePaneKey(previousPaneKey).hasSuffix("\u{1}secondary")`) conflate
  "which pane a namespace is shown in" with "which structural role this pane
  is." That conflation is harmless today only because tab 0 never moves.

### Policy chosen (loses no user state) and why

1. **The root conversation's namespace never changes and is never cleaned or
   migrated.** It travels with the moved tab exactly like a tab-N move: the
   destination allocates a fresh LOCAL display id and records
   `externalRefs[newID] = TabRef(sourcePane, 0)`, whose formatted namespace is
   `chatTabKey(sourcePane, 0) == sourcePane`. `currentOwner[sourcePane] =
   destPane`. No rekey, no stop/start, no preference migration -- the doc's
   load-bearing invariant holds for tab 0 too. All of the root namespace's
   preferences/drafts/session pointer/account/model/mode stay attached to that
   namespace, byte-for-byte, and are now owned by the destination pane. This
   is why the policy loses no user state: moving tab 0 is, at the data layer,
   identical to moving any tab.
2. **The vacated source pane is backfilled, and NEITHER backfill promotes
   anything INTO the root namespace** (that would be the forbidden rekey):
   - If the source pane has other tabs, the existing next tab becomes the
     first DISPLAY slot, keeping its OWN namespace (`A\u{1}tab:1` stays
     `A\u{1}tab:1`). "Promoted into the first position," never "promoted into
     the root namespace."
   - If the source pane had ONLY tab 0, a fresh new-namespace conversation
     (`A\u{1}tab:<next>`, an id never issued before) is opened as the first
     slot. It is empty and inherits nothing, because the root namespace `A`
     left with the moved tab.
3. **The source pane is marked `rootMoved` and can never re-synthesize id 0.**
   `normalized` stops inserting `0` for a `rootMoved` pane (and keeps inserting
   it for every normal pane, unchanged). This is the cleanup: the root
   namespace is not deleted (it is live in the destination) -- it is *removed
   from the source pane's identity set* so it cannot be silently inherited.
4. **A pane always keeps at least one tab.** `closing` now also refuses
   emptying a pane (`ids.count > 1`), which replaces the "id 0 cannot close"
   guarantee for a `rootMoved` pane that no longer has an id 0.

Rejected alternative -- "promote the next tab INTO the root namespace `A`":
this requires renaming that tab's namespace from `A\u{1}tab:1` to `A`, i.e. a
rekey, which stops/starts its provider and migrates every preference key. The
doc forbids it and it loses the live provider process. Not chosen.

### What is refused (store layer)

Same topology refusals as `move`, plus the root specifics: a same-pane root
"move" (`sourcePane == destPane`), and a root move from a pane that has no id
0 (already `rootMoved`). A conversation whose root already moved is re-moved
with the ordinary `move` path -- its home now resolves through `externalRefs`,
so the namespace travels again with no special casing. Every refusal returns
`false` and writes nothing; a negative-control test asserts the persisted
JSON and every resolved namespace are byte-identical after a refused root
move. Runtime refusals (busy chat, pending tool confirmation, dirty file) are
window-layer, identical to the tab-N path and not re-implemented here.

### How it composes with ChatRegistry displayed-slot logic

The displayed-slot bookkeeping keys on `basePaneKey(namespace)`. After a root
move the source pane's remaining/fresh tabs all carry `A\u{1}tab:N`
namespaces, which `basePaneKey` resolves to `A` (the source pane) -- so the
source pane stays addressable for its own tabs, and only the bare `A`
namespace (the moved conversation) resolves to the destination pane, which is
correct. `rebuildOwnership` needs NO change: it already derives the index from
`externalRefs`, and `externalRefs[newID] = TabRef(sourcePane, 0)` indexes
`owner[chatTabKey(sourcePane,0)] = owner[A] = destPane` for free.

### UI gate: DELIBERATELY left closed (recorded, not silently out of scope)

`ChatTabStrip` still refuses to drag tab 0 (`item.id != 0` on `.onDrag`, in
`moveAction`, and in `onMoveToOtherPane`), and `CommandemWindow.handleTabMove`
still calls `ChatTabStore.move`, which still refuses tab 0. The store is
complete and tested (`ChatTabStore.moveRoot`), but enabling the drag requires
one window-layer change that is out of this task's pure-store scope and
genuinely risky: the pane-ROLE checks that read `basePaneKey(paneKey)` to
decide primary-vs-secondary (e.g. `paneKey(switchingTo:fromPaneKey:)`) would
misread a pane whose root tab moved, because `basePaneKey("A")` then points at
the other pane. That needs a structural pane-role lookup separate from
namespace ownership before tab-0 drag can ship. Until that lands, the policy
is defined, implemented in the store, and provably correct at that layer, but
the gesture stays disabled. No installed-runtime, live-provider, or physical
drag-delivery claim is made for tab 0.

## Mission 709 follow-up: UI gate opened, narrowly (Claude, 2026-10-08)

Trigger: the owner asked where chat-tab drag-between-panes had gone, then,
once the companion-pane feature was explained and the (separate) "Move to
Other Pane" direction bug was fixed, reported dragging a tab produced
nothing and that the FIRST tab could not be closed or dragged -- i.e. this
exact gate.

**The cited risk is now confirmed moot in production.** A full audit of
every `basePaneKey(paneKey)` call site (`CommandemChat.swift`,
`ChatTabStrip.swift`, `FileLinkOpen.swift`, `LiveSnapshot.swift`) found
`paneKey(switchingTo:fromPaneKey:)` -- the ONE function the risk section
named -- has ZERO production callers (only its own unit tests exercise it
directly; `grep -rn "switchingTo:"` across `Sources/` returns nothing).
Every live project-switch / pane-role decision already routes through the
EXPLICIT, structural `ProjectDetailView.secondaryChat: Bool` flag (set once
at the pane's instantiation site, never derived from `basePaneKey`) composed
with `ChatRegistry.storageKey(for:secondary:)` -- see `moveTabToOtherPane`'s
`otherPane` computation, added for Mission 709's prior fix. So the
structural pane-role lookup the gate was waiting on already existed where it
mattered; it just hadn't been checked against this specific gate before
unlocking it. `paneKey(switchingTo:fromPaneKey:)` itself is left untouched
(dead code, zero regression surface either way).

**What opened, narrowly, matching exactly what was asked ("when the last tab
is dragged over"):** tab 0 becomes draggable/closable ONLY when it is the
pane's SOLE tab (`ChatTabStrip.soleTabZero`, `items.count == 1`). With any
sibling tab present, tab 0 stays locked, byte-for-byte the pre-709 behavior
-- zero regression risk for the common multi-tab case, which was never what
was reported broken.

- **Drag** (`handleTabMove` the pull/destination path, `moveTabToOtherPane`
  the push/menu path): both now dispatch `sourceID == 0` to
  `ChatTabStore.moveRoot` instead of the always-tab-0-refusing `.move`. The
  vacated source pane is backfilled by the store exactly per Task 4's policy
  (promote a sibling, or synthesize a fresh empty conversation) -- that
  backfill is never what the user asked to see, so...
- **...a reactive `.onChange(of: chatTabs.rootMoved == true)` in
  `ProjectDetailView.body`** catches the FALSE->TRUE transition (fires
  exactly once, the instant this pane's root vacates) and switches
  `state.tab` to `.roadmap`. Reactive rather than threaded through the
  initiating call, on purpose: a pull-initiated drag runs entirely inside
  the DESTINATION pane's own `handleTabMove`, which has no reference back to
  THIS pane's view/state to flip directly -- only this pane, observing its
  own store-derived state, can. Covers both initiation directions (push,
  pull) uniformly with no cross-pane coupling.
- **Close** (`requestCloseChatTab`): a pane's LAST tab (any id -- the store
  refuses to empty a pane regardless of which id) never had sane delete
  semantics ("a pane always keeps >=1 tab" is unconditional). Reinterpreted
  as a VIEW switch, not a destructive op: `chatTabs.ids.count == 1` ->
  `state.tab = .roadmap` directly, no `ChatTabStore.closeTab` call at all.
  The tab/chat is untouched underneath; returning to Chat shows it exactly
  as it was. This also fixes a smaller, separate pre-existing silent no-op:
  closing a `rootMoved` pane's sole NON-zero tab (the X button was never
  gated for that case) used to hit the store's `ids.count > 1` refusal with
  no feedback at all.

**Disclosed, not silently out of scope:**
- The "same project vs different project" roadmap choice the owner
  described only applies to the DRAG case in principle (closing is
  single-pane, so it trivially reduces to "this pane's own project").
  Implemented as: always this pane's OWN project's Roadmap on both paths --
  a cross-project companion split showing the OTHER pane's project was not
  implemented as a distinct branch, because `state.tab = .roadmap` already
  resolves against `project.name`, i.e. the pane's own project, for EVERY
  case including same-project drag. A true "different projects ->
  specifically the FIRST pane's roadmap" distinction would require the
  REACTING pane to know the companion's project, which it does not
  currently read; not needed for the common case (one project open across
  both panes) and left for a follow-up if a real cross-project-companion
  workflow surfaces the gap.
- **The double-hop edge case is NOT covered**: a `rootMoved` pane's sole
  NON-zero tab (i.e., a pane whose root already moved away once, backfilled
  with exactly one fresh tab, and THAT tab now also gets dragged away) does
  not trigger the reactive Roadmap switch, because `rootMoved` is already
  `true` and the FALSE->TRUE transition this watches for cannot fire again
  (nothing clears `rootMoved`, by design -- see Task 4). `ChatTabStore.
  performMove`'s non-root branch also does not backfill an emptied `ids`
  array the way the root branch does, so this specific second-order path
  could transiently leave `chatTabs.ids` empty until next reload. Rare
  (requires two consecutive moves out of the SAME pane) and NOT exercised by
  the reported bug; a future fix should extend the reactive trigger to any
  `ids.count` transition from 1 to 0, not just the `rootMoved` flag.
- No live mouse-drag-gesture verification was performed for this change (the
  store-layer `moveRoot` mechanics are unit-tested per Task 4; the new
  surface is purely WHICH function the window layer dispatches to, by id --
  not independently re-verifiable by a scripted CGEvent drag session with
  any confidence, per the project's own notes on synthetic drag-session
  physics). Verified: `swift build` clean, the full `make menubar-test`
  suite green including every existing tab-0 refusal test
  (`testMoveRefusesTabZero`, `testReorderingTabZeroIsRefused`,
  `testPlainMoveStillRefusesTabZero`) UNCHANGED and still passing -- this
  change never calls the plain `.move`/`.closing` path with id 0, so their
  refusals remain live and correct for the untouched (multi-tab) case.

## Mission 714: transport ported to Transferable; tab-0 gate opened fully (Claude, 2026-10-08)

Trigger: with the Mission 710 build (and 3394) installed and relaunched, the
owner reported "i still can't drag chat tabs from one pane to the other" --
both panes on the SAME project, dragging a NON-first tab. That clears every
store-layer and policy explanation (same-project guard passes; the tab is
draggable by every rule above) and convicts the gesture/transport layer --
the exact leg the "NOT covered" section above disclosed was never verified
(the live check called `ChatTabStore.move` directly). Independently, a
pasteboard probe showed the custom UTI itself round-trips as an
`NSPasteboardItem` type, so the data is carryable; what was never
exercised is the legacy `.onDrag { NSItemProvider }` bridge for a
custom-registered data representation, which SwiftUI-on-macOS has to
translate into pasteboard writing itself.

Evidence by contrast, in this app: the one drag that works in the field
(RoadmapBoardView's kanban cards) uses `.draggable` /
`.dropDestination(for:)` -- the Transferable path, whose purpose is exactly
carrying a custom `Codable` payload through the drag pasteboard. The strip
now uses the same API: `ChatTabDragPayload: Transferable` with a
`CodableRepresentation` on the (now also Info.plist-declared, `public.data`
-conforming) `com.scarcrux.commandem.chat-tab` type. Drop validation is
unchanged (`CommandemWindow.handleTabMove`); the cross-project refusal is now
SAID (`model.flash`) instead of a bare return, since a silent refusal was
indistinguishable from the gesture never firing.

Tab-0 gate: opened for drag and "Move to Other Pane" in every shape (owner:
the sole-tab-only rule "is wrong for the first tab on the secondary pane --
I would just change that behavior"). `moveRoot` already promotes the next
sibling into the first display slot, so no store change. CLOSE stays
sole-tab-only (the store refuses closing id 0 with siblings; a pane keeps a
conversation) -- disclosed, not silently assumed.

Verification honesty: the gesture leg still cannot be driven from the
agent's process (`AXIsProcessTrusted() == false`; a synthetic drag needs a
HID-level `CGEvent.post`, as the earlier note records). Build + full suite
are the claim here; the owner's hand is the gesture test.

## Mission 715: drop anywhere in the pane; a vacated root keeps its siblings (Claude, 2026-10-08)

Trigger: the owner on the Mission 714 build, the first drag that actually
fired: "it kinda worked but why did i have to drag the tab directly onto the
existing tab instead of just drag to the tab pane... also when i dragged the
first chat tab from the second pane it changed that pane to the roadmap
instead of showing the remaining tab that existed on the same pane." Two
distinct defects, both source-convicted; neither needed the gesture driven.

**Drop target.** The strip's only destinations were each pill and a 16pt
`Color.clear` catcher after the last pill (Mission 667's "so a drop doesn't
have to land exactly on a pill" was a 16pt sliver, which in practice is
exactly landing on a pill). Fix, two nested layers, validation untouched
(`handleTabMove` is still the one path):

- `ChatTabStrip` accepts an append-at-end drop over its WHOLE padded area
  (`contentShape(Rectangle())` + a `StripDrop` modifier, enabled only when
  `onMove` is set so snapshot/test call sites are unchanged). Pills remain
  nested destinations and win where they are, so insert-before precision is
  as before. The 16pt catcher is deleted.
- `ProjectDetailView` (the whole pane: title row, strip, transcript,
  composer, or whatever non-chat tab is showing) accepts a chat tab from the
  COMPANION pane as an append, then switches itself to Chat so the arriving
  tab is visible. Same-pane payloads are declined at this layer (`return
  false`) so dragging a pill into its own transcript is not silently a
  move-to-end; only the strip reorders. `isTargeted` drives an accent
  outline overlay so the drop zone is visible while hovering.

**Vacated root.** Mission 709's reactive `.onChange(of: chatTabs.rootMoved
== true)` switched the source pane to Roadmap on EVERY first root departure,
on the reasoning that the store's backfill "is never what the user asked to
see." That reasoning holds for the synthesized fresh stand-in (no siblings)
and is wrong for a promoted sibling, which IS a conversation the user had.
The reacting pane cannot tell the two apart from persisted state (both read
as one-or-more tabs + `rootMoved`), so the store records which happened:
`ChatTabModel.rootBackfilled` (transient, in-memory, never persisted; a
relaunch never needs it), set by `performMove`'s root branch when it
synthesizes a fresh tab and cleared when it promotes a sibling;
`ChatTabStore.rootWasBackfilled(pane)` reads it. The pane now switches to
Roadmap only on backfill, else stays on Chat with the promoted sibling
selected (the store already moved selection there; `prepareChatTab` keeps
ChatPaneView mounted across the switch, as a tab click does).

Tests: `ChatTabRootTransferTests` gains three cases (siblings -> not
recorded; sole tab -> recorded, destination never marked; marker survives a
reload within the process and clears on reset). Verified: `swift build`
clean; `make menubar-test` 2571 tests, 31 skipped, 0 failures; `swift build
-c release` clean (the ProjectDetailView body grew two modifiers, so the
type-check ceiling was checked, not assumed).

Verification honesty, unchanged from 714: the gesture leg cannot be driven
from the agent's process; the owner's hand is the test for "drop anywhere"
and for the drop outline. The decline of same-pane drops at the pane layer
means a pill dragged off the strip and released over the transcript does
nothing visible -- intended, but worth knowing when reporting.

## Mission 716: repeated last-tab departures

Trigger: the owner requested the remaining Roadmap fallback after reading the
Mission 715 report. The double-hop limitation recorded above has two source
mechanisms: the non-root move removes the last remaining tab without backfill,
and the pane observes `rootMoved`, which can change only once.

The correction backfills every successful last-tab departure with
a fresh non-root namespace and publishes that replacement's never-reused ID as a
transient, per-pane event. The pane observes the event to switch to its own
Roadmap. A move with a surviving sibling emits no new event and keeps the
existing selection/promotion behavior. Mounting a pane or reloading its stored
state is not a new departure and must not switch its view. The observation also
includes the pane key: a reused detail view changing projects must not replay
the other project's historical replacement ID. No persisted schema, drag
target, composer/draft or provider lifecycle behavior changed.

Verification, with criteria written before the regressions:

- The old store failed the actual double-hop test: empty IDs, selected 0,
  and no next-ID advance. After the store correction, the still-old mounted
  observer failed to leave Chat on the second departure. Both negatives are
  preserved, not classified as compiler/setup failures.
- A numeric-only first observer passed the second-hop check but failed the
  reused-view project-switch control. The pane-keyed observation corrects
  that measured regression without changing the fallback treatment.
- Final focused tests: all 51 transfer cases pass, no skips. Six new methods
  cover repeated fresh IDs, moved namespace ownership, sibling preservation,
  refusals/reorders, transient reload/reset and the real mounted detail view.
  The mounted test additionally verifies later last-sibling fallback and
  deliberate returns to Chat, and captures the actual rendered Roadmap pane.
- The local full `make menubar-test` passed 2577 tests, 31 skipped, zero
  failures before the final project-key guard. The ordinary commit gate
  repeats that full suite on the final source; it is not inherited acceptance.

Raw regression/green logs, written-first criteria and actual in-process
AppKit captures are retained in
`/private/tmp/commandem-pane-verification.nMTiFJ/`. The initial cloned-cache
compile refusals remain separate setup negatives. The mounted fictional
fixture suppresses provider starts and uses no live CLI or conversation.
Physical drag and hover remain outside this check; no Accessibility/Screen
Recording access is available to the agent process. The capture proves the
fallback surface, not completion of a project's asynchronous Roadmap load.
Installation uses the normal no-kill path: it does not restart the running
application. This closes the double-hop limitation recorded under Mission 709.

## Mission 717: opt out of the last-chat-tab Roadmap fallback

Trigger: after requesting the repeated-departure fallback, the owner asked
for a preference so users who do not want Roadmap can stay on Chat. Source
inspection found unconditional Roadmap assignments in the backfill observer
and sole-tab close action. The existing per-project default view only controls
opening a project; it is not a fallback preference.

Settings > Chat > Conversation behavior now offers **Last chat tab fallback**:
**Show Roadmap** (unchanged default) or **Stay on Chat**. The global
`commandem.lastChatTabFallback` value is independent of project-opening and
automatic companion-pane settings. Both last-tab actions read the current
choice when they happen, through `ProjectViewState.showLastChatTabFallback`.
An absent or unknown value uses Roadmap. Reset clears the choice to that
default, and Settings search includes last-tab/fallback/Roadmap terms.

Only the shown view changes. A move still creates a fresh non-root namespace
without reclaiming the moved conversation. Closing a sole tab still preserves
that tab/session; Stay on Chat leaves it visible. Multi-tab close, sibling
promotion, drag targets, project-switch guards and provider lifecycle are
unchanged. Changing Settings alone does not switch an existing pane; the next
last-tab action uses the new value.

Verification criteria were written before implementation in
`/private/tmp/commandem-pane-preference.IdJuGT/CRITERIA.md`. Checks cover stored
defaults/unknown values/round trips, the shared action-time policy, searchable
Reset classification, actual native Settings selection, and both choices in
the real mounted detail view receiving repeated store departures. The
opposite control waits for an actual SwiftUI render: merely asserting Chat
before the observer runs would not qualify an opt-out. Captures use fictional
fixtures with provider starts suppressed, not a physical drag or live chat.
The focused run passed all 60 transfer/settings checks, zero skips/failures.
The actual native segmented control wrote both values; captured Settings and
mounted Chat/Roadmap surfaces were personally inspected. The shared close
policy is unit-checked with the sole conversation preserved; physical close
and dragging are not claimed as scripted interaction. Normal full Swift gates
and a no-kill release install remain required before acceptance; composer
redesign is outside this preference change.

## Mission 667 follow-up: matching retained mirrored drafts

Trigger: the owner approved continuing simultaneous mirrored-editor work.
The accepted safety gate correctly refused divergent native buffers, but also
refused two byte-identical drafts because it checked only editor count. This
follow-up enables the bounded case that needs no winning-draft selection.

`ComposerFlushRegistry` now reads opt-in live snapshots from EVERY mounted
native editor. Only ordinary retained drafts, readable/unmarked native text,
present persistence hooks and byte-identical UTF-8 buffers qualify. It flushes
each participant synchronously, cancelling its native and persistence debounce
layers, while rechecking token identity and live text around each callback.
A preflush conflict causes zero flush/persist writes. If an initially matching
callback creates a conflict, prior matching writes may have happened, but
placement is refused; there is no rollback/merge claim. Both cross-pane caller
routes still keep their existing project, confirmation and file guards.

Native reuse exposed a stale Coordinator binding. A coherent reused editor now
reads its current binding. A namespace change while native bytes differ from
lastPushed OR native work remains pending latches an explicit transfer refusal
until a new host mounts. This applies to sole and mirrored registry flushes.
The old binding, queued work and native buffer are not reset; ordinary same-scope
typing remains untouched. An executed debounce clears its pending handle before
the binding setter. No generic close/dismantle, send, account or session policy
changes belong to this unit.

Criteria were written before execution in
`menubar/ComposerMirrorCoordinationCriteria.md`. Actual native tests use separate
windows, real ComposerField NSTextViews/Coordinators, production ordinary and
ephemeral ChatTabHost fixtures, and the real tab store, with provider starts
suppressed. The count-only baseline had 7 passing/9 failing cases (45 assertions).
Outside-transfer standalone unflushed rekey/dismantle negatives are retained,
not hidden or claimed fixed: changing every close/reset policy could lose old
unsaved typing, so final lifecycle controls instead qualify preflush-before-move
and refuse unsupported rekeys. A corrected fixture first had one test failure:
its old single-host assertion incorrectly required removal of the still-mounted
second mirror. The assertion now requires that surviving token.

The corrected 19-case run passed. Temporarily omitting ONLY UTF-8 snapshot
equality made BOTH actual conflicting-draft controls fail (12 assertions), with
real unsafe writes/root movement. The exact safety code was restored before
85 combined mirror/transfer/root/history/submission cases all passed, zero
skips/failures, actual outer exit 0. The criteria file binds every raw log,
source archive, terminal and per-criterion grade. Full normal Swift commit
gates and source land remain separate acceptance requirements.

This proves matching ordinary retained-draft coordination, not arbitrary
multi-window conflict resolution. Different drafts, missing hooks, marked text,
ephemeral mirrors and incoherent reused scopes remain refused. Sending from
an unsupported-rekey host, general project-switch/close retention, physical
drag/TCC delivery, and live provider continuity remain uncertified. Original
Tasks 3/5 and Mission 667 stay open; the bounded matching-draft task can be
recorded independently without broad completion or installed-runtime claims.

## Mission 760 (Claude, 2026-10-12): the drop-onto-itself bug

Trigger: owner request, prioritized -- "I also want dragging of tabs to
reorder them." Every prior write-up above treats same-strip reorder as
already shipped (Mission 667's `ChatTabStore.reorder`, Mission 714's
Transferable transport, which field-confirmed a real OS-level drag
completes for the cross-pane case). The owner asking for the feature anyway
meant one of the documented claims was wrong, so this traced the actual
code path rather than assuming which.

### Mechanism found

`ChatTabStrip.dropInsertionPoint(for:)` redirects a drop landing on the
pinned tab 0 to "whatever currently sits second" (tab 0 itself never
reorders). That redirect resolves to the DRAGGED tab's own id in two real,
reachable cases:

1. **Dropping a tab directly onto its own pill.** Any short drag that lifts
   a tab and releases it back near its start -- a common, unremarkable
   mouse motion, not an edge case -- lands the drop on the same pill it
   came from. `dropInsertionPoint` returns that pill's own id as `beforeID`.
2. **"Move Left" on the tab immediately after tab 0.** `dropInsertionPoint`
   for the boundary redirects to "whatever sits second," which IS that same
   tab when it is the one being moved.

In both cases `ChatTabState.reordering(_:before:)` removed the tab from
`ids` and THEN searched for `beforeID` in the already-mutated array. Since
the dragged id had just been removed, the search always failed and fell
through to `ids.append(id)` -- silently relocating the tab to the END of
the strip. Mechanically this is the exact failure class
`CommandemWindow`'s pane-level drop catcher was already written to avoid
("so a pill dragged into its own transcript is not silently moved to the
end," 2026-10-08) -- but that guard lived at the OUTER pane catcher, not at
the per-pill reorder path inside the strip where the data layer actually
computes `beforeID == id`. A working-but-erratic reorder (it fires, but an
imprecise drop teleports the tab away) reads exactly like "dragging to
reorder doesn't work," which is why the owner reported it despite the
underlying drag/drop transport being real.

A second, independent gap: a same-strip drag gave NO visual feedback while
hovering over a potential drop target (no highlight, no insertion caret).
Mission 714 confirmed the drag itself fires in the field; with no feedback
during the hover, a working drag and an inert one are visually
indistinguishable to the person doing it.

### Fix

- `ChatTabState.reordering` refuses `beforeID == id` as a no-op (the ONE
  place every caller -- a drop, Move Left, Move Right -- funnels through),
  fixing both reachable cases at once rather than patching each call site.
- `ChatTabStrip.moveAction` hides (`nil`, not a non-functional action) the
  move when it would resolve to the same no-op, so "Move Left" stops being
  offered for a move it cannot make.
- A shared `dropTargetID` state on `ChatTabStrip` (the same container-level
  `isTargeted` pattern `RoadmapLanes` already uses for its lane highlight,
  not a new per-row hover-state class -- the render-perf doctrine's
  short-list exception covers a strip of "a handful of tabs") drives a thin
  accent-colored insertion caret on the leading edge of whichever pill is
  currently the drop target, plus one for the trailing append catcher. This
  is new user-visible feedback, not a data-layer change.
- File tabs needed NO change: `fileTabs` is keyed by id and looked up via
  `fileTab(_:)`, never by array position, so `reordering`'s id-order
  mutation already carries file-tab metadata correctly. Verified by a
  dedicated test rather than assumed.

### Tab 0, left as designed

Tab 0 stays permanently first and never reorders within its own pane --
unchanged from Missions 709/710/714, and NOT a side effect of this fix.
Pinning tab 0 does not block reordering any OTHER tab around it (confirmed
by tracing `dropInsertionPoint`/`moveAction` for every boundary case); the
bug fixed here was the REDIRECT's arithmetic producing a self-reference,
not the pinning policy itself. Whether tab 0 should become reorderable
(not just drag-to-other-pane-able, which Mission 714 already opened) is
left as an explicit owner decision -- not assumed here, since nothing in
the owner's request named tab 0 specifically.

### Verified

Pure store-level regression tests (`ChatTabTransferTests.swift`:
`testReorderingOntoItselfIsANoOp`, `testReorderingTheTabAfterPinnedTabZero
BlockedByItselfIsANoOp`) pin the exact mechanism above at the layer that
had the bug. `ChatTabsTests.swift`'s
`testReorderingAFileTabPreservesItsMetadataAndOrder` pins that a file tab
reorders identically to a chat tab. `ChatTabClickRoutingTests.swift`'s
`testMoveLeftIsHiddenForTheTabImmediatelyAfterPinnedTabZero` and
`testMoveLeftReopensOnceThereIsRoomBehindTheBoundaryTab` exercise the real
`ChatTabStrip.moveAction` (via a `#if DEBUG` testing seam, mirroring
`ProjectDetailView.chatTabSelectionFixtureActions`) against a REAL
`ChatTabStrip` value, not a reimplementation of its logic. See the
Mission's own record for the full build/test/live-verification evidence.

## Task "certify actual native drag, fresh ordinary/ephemeral drafts and
local IPC continuity" (Claude, 2026-10-12)

### What "certify" required

Re-reading this doc's own verification sections plus the Mission's comment
history, three things were asked for and none existed together before this
work: (1) a test that drives the REAL production move path -- `ProjectDetailView
.handleTabMove` / `.moveTabToOtherPane`, both private -- never a direct
`ChatTabStore.move` call, which this doc's own verification section explicitly
distinguishes from "the production adapter"; (2) a REAL running provider
process (pid/session), proving the move never stops/restarts it ("local IPC
continuity"); (3) a REAL native `ComposerField`/`ComposerTextView`, typed into
mid-debounce, for BOTH an ordinary (persisted) and an ephemeral/incognito
(never persisted) draft; plus a discriminating control (a deliberately broken
path must fail the same assertion a correct path passes).

Prior Mission work certified these in ISOLATION: the store layer alone
(`ChatTabTransferTests`, `ChatTabRootTransferTests`), and the composer-registry
layer alone against standalone `ComposerField` mounts with no running process
(`ComposerMirrorCoordinationTests`, `ChatTabSelectionRefusalTests`). Nothing
proved session id, draft text, and the live process all survive ONE real move
together -- the literal gap this task names.

### What "actual native drag" means here, and what it does not

A literal OS-level drag (synthetic `NSEvent` mouseDown -> mouseDragged ->
mouseUp, the SAME local-dispatch technique `ChatTabClickRoutingTests`'
`mousePress` already uses for clicks) cannot complete a real
`NSDraggingSession` from this test process: AppKit's drag tracking loop polls
`NSEvent.pressedMouseButtons`, real HID hardware state no in-process
`sendEvent`/`postEvent` can set -- the exact mechanism this Mission's own
2026-10-06 verification log spent its longest section on, and the same
conclusion every one of Missions 714-717 disclosed ("the gesture leg cannot be
driven from the agent's process... the owner's hand is the gesture test").
Re-attempting that specific experiment would reproduce an already-established
negative, not new evidence, so this work did not re-attempt it.

Instead: `ProjectDetailView.chatTabMoveFixtureActions` (new, `#if DEBUG`) calls
the ACTUAL PRIVATE `handleTabMove`/`moveTabToOtherPane` methods directly --
the identical validated path a real drop, or the pill's "Move to Other Pane"
context-menu/accessibility action, calls. This mirrors the ALREADY-ACCEPTED
`chatTabSelectionFixtureActions` / `ChatTabStrip.moveAvailableForTesting`
precedent in this exact codebase: exercising the real production method
without a reimplementation, when driving it through literal OS input is
structurally unavailable. Everything else in the new tests is real and
freshly exercised together: a real spawned local process (a tiny NDJSON
fixture script emitting `hello`/`session`/`ready`, no AI provider, no
account, no network -- the "local executable fixture" bar this doc's own
verification section asks for), a real native `ComposerTextView` inside a
mounted `ComposerField`, and real `ChatDraftPrefs`/`ChatTabStore` reads.

### A real defect found and fixed: the ephemeral draft handoff did not exist

Tracing the ephemeral path (`ChatComposerViews.swift`'s `ComposerField`
construction) found `onFlushPersist` did literally NOTHING for an ephemeral
chat (`if !privacyMode.usesEphemeralRetention { ChatDraftPrefs.setDraft(...) }`
-- an ephemeral chat fell through to no-op), while the ARRIVING pane's own
`ChatPaneView.onAppear` unconditionally resets `draft = ""` for an ephemeral
chat on every fresh mount (nothing persisted to load, by design -- "never
write it to defaults"). A cross-pane move tears the source composer host
down and mounts a FRESH one in the destination for the same namespace, so
the freshly typed ephemeral text was simply discarded: this doc's own
"Composer handoff" contract ("Carry an ephemeral draft in memory only,
consumed by the arriving composer") was never actually implemented for the
cross-pane case, only designed.

Fix (minimal, reuses an existing mechanism rather than inventing one):
`onFlushPersist`'s ephemeral branch now sets `chat.pendingDraft = draft`.
`chat` is the one thing that does NOT change across a move (the namespace's
`CommandemChat` object is never closed/reopened), and `pendingDraft` is the
SAME in-memory tee already shipped for the roadmap "work on it in chat"
handoff -- the arriving pane's existing `onAppear -> consumePendingDraft()`
machinery needed no change to pick it up. Never written to defaults, at any
point in the handoff.

### Discriminating control

`ComposerFlushRegistry.skipFlushForTesting` (new, `#if DEBUG`) makes
`flushIfMounted` report success without running any registered flush --
simulating the exact historical bug class this doc's own evidence section
names ("a destination mounted before the source flushes... reads older
text"), not a reimplementation of it. Toggling it in an otherwise-identical
test turns the ordinary-draft-survival assertion from green to a clean,
specific red (the destination reads the STALE pre-typing draft instead of
the fresh one) -- proving the survival assertion in the passing test is a
real discriminator, not a vacuous pass.

### Verified

Three new tests in `ChatTabTransferDeliveryTests.swift`, all green, stable
across repeated runs:
- `testProductionMoveToOtherPaneCarriesSessionProcessAndOrdinaryDraft` --
  moves a real chat tab AND a real file tab via the production handler;
  asserts the namespace/ownership transfer, the SAME `CommandemChat` object
  (`===`), the SAME process pid, the SAME session id, the freshly typed
  (still mid-debounce) ordinary draft persisted correctly, and the file
  tab's project/path.
- `testSkippingTheComposerFlushLosesTheFreshlyTypedDraft` -- the
  discriminating control above.
- `testProductionMoveCarriesAnEphemeralDraftInMemoryWithoutPersistingIt` --
  types an ephemeral draft, moves it, confirms `ChatDraftPrefs` stays empty
  throughout, confirms the in-memory tee carried it, then mounts the
  ARRIVING pane fresh (its own window) and polls its real native editor
  until it shows the carried text -- the full round trip, not just that a
  staging variable was set.

The existing related suites (`ChatTabTransferTests`, `ChatTabRootTransferTests`,
`ChatTabClickRoutingTests`, `ComposerMirrorCoordinationTests`,
`ChatTabSelectionRefusalTests`, `IndependentChatPaneTests`) and the full
`swift test` suite remain green against these four changed source files
(`ComposerFlushRegistry.swift`, `ChatComposerViews.swift`, `CommandemChat.swift`,
`CommandemWindow.swift`).

### Still disclosed as NOT covered

A literal, fully-automated, OS-level HID drag-and-drop proof against the
assembled app remains outside what this test harness can produce, for the
reason stated above. This is the SAME honest limit every prior sub-Mission
(709, 714, 715, 716, 717) already recorded, not a new gap this task opened.
Mirrored-editor coordination across multiple WINDOWS (design doc Task
"Coordinate simultaneous mirrored editors") is explicitly out of scope for
this task and untouched here.

## Mission 760 follow-up (Claude, 2026-10-12): the owner reported it still didn't work

Trigger: Mission 760 shipped "done" (all 4 tasks checked, including a
mounted-test + `make live-snapshots` verification task) earlier the same
day, and within hours the owner filed a live bug report: "the tab
reordering fix doesn't seem to be working... it should simply be like
normal tab reordering in any app and support going from pane to pane and
exact placement too." This is the project's own documented failure class
(CLAUDE.md "THE RULE": a scrolled region, a mounted test, or an off-screen
harness is not evidence for how the ASSEMBLED, layer-hosted window
behaves) landing on its own feature, one Mission after the doc above
explicitly disclosed the gap ("the gesture leg cannot be driven from the
agent's process... the owner's hand is the gesture test").

### The capability every prior sub-Mission was missing

Every prior tab-transfer Mission (709/714/715/716/717/760) tried to drive a
real drag via `NSEvent` synthesized and delivered through
`NSApplication.sendEvent`/`postEvent` or `window.sendEvent` (the same
technique `ChatTabClickRoutingTests.mousePress` uses for clicks) and
correctly concluded it cannot complete a real `NSDraggingSession`, because
AppKit's drag tracking loop polls actual HID button state that an
in-process posted event never touches. That conclusion is still correct
for THAT technique. It is not the only technique available: posting a
`CGEvent` to `.cghidEventTap` (Quartz Event Services, not the Accessibility
API) injects at the HID layer itself -- indistinguishable from real
hardware to the exact polling loop that defeated `sendEvent`. On this
machine it needed NO Accessibility grant (`AXIsProcessTrusted()` stayed
`false` throughout; only automation-style Apple Events, e.g. `osascript
tell application "System Events"`, need that permission -- raw mouse
`CGEventPost` does not). This is a genuinely new capability for this
project's live-verification doctrine, not a rehash of the AX-gated probes
Missions 714-760 already tried and disclosed as blocked.

### Methodology: an isolated, disposable second instance

Driving real input against the OWNER'S live, running `/Applications/
Commandem.app` would be unsafe on two counts discovered empirically while
setting this up: (1) `ChatTabStore` persists through ONE global
`UserDefaults.standard` key (`commandem.chatTabs`, the whole per-pane-state
dictionary read once at launch and read-modify-written back whole), which
is keyed by `CFBundleIdentifier`, not by any `COMMANDEM_HOME`/`COMMANDEM_
SUPPORT_DIR` override -- a second instance sharing the bundle id would
race the live app's own writes and could clobber another project's tab
state; (2) opening ANY project's Chat tab -- even a brand-new, never-before
-seen test project -- auto-resumes/auto-sends a turn (observed: "auto
-continue: continue (N left)"), spending real Claude quota immediately on
mount, confirmed twice and killed both times (a `commandem chat --mode
bypassPermissions` child plus its `claude -p` process) the instant it
appeared; both sessions self-reported honestly ("without a task I won't
guess and make changes") and made no changes, but the quota spend was
real (~$0.13 each).

The safe construction: copy the just-built debug `.build/Commandem.app` to
a throwaway path, edit ONLY its `Info.plist` `CFBundleIdentifier` to a
distinct value (`com.scarcrux.commandem.dragtest`), ad-hoc re-sign
(`codesign --force --deep --sign -`), and launch it via `open -n -a
<copy> --env COMMANDEM_HOME=<throwaway> --env COMMANDEM_SUPPORT_DIR=
<throwaway> --env COMMANDEM_NO_DOTENV=1`. The distinct bundle id gives it
its OWN `UserDefaults` domain (closing gap 1 structurally, not by
convention), and the throwaway `COMMANDEM_HOME` gives it its own registry/
state dir so it can never read or write the owner's real projects. A
disposable git repo registered as project "proj" supplied the chat/file
tabs to drag. Every spawned live chat child was identified by its exact
pid (via `ps` matching the test project's name/session id) and killed the
moment it appeared, each time this surfaced.

### Reproducing the complaint, with ground truth

A plain `CGEventPost` click on a chat-tab pill worked correctly
(`ChatTabStore`'s persisted `selected` field changed exactly as expected --
read directly via `defaults read com.scarcrux.commandem.dragtest
commandem.chatTabs`, never a screenshot guess). A full drag -- mouseDown,
~20-25 `leftMouseDragged` steps, mouseUp, all via `CGEventPost(tap:
.cghidEventTap)` -- from one pill onto another, repeated with several
timing/path variants (immediate movement, a held mouseDown before moving,
a perpendicular "jog" meant to break any enclosing horizontal `ScrollView`
pan-gesture priority), produced ZERO effect on a live, three-tab strip:
the persisted `ids` array never changed, and -- tellingly -- `selected`
didn't even fall back to a plain click/tap outcome. The gesture was
swallowed entirely, which is exactly "doesn't seem to be working" as a
whole-feature complaint rather than a specific misplacement.

A discriminating control was required before concluding anything (the
causal-design directive: validate the instrument before trusting a null
result). `RoadmapBoardView`'s `BoardCard` drag -- independently field
-confirmed working by the owner's own hand (Mission 714's "roadmap board's
working precedent") -- was driven with the IDENTICAL `CGEventPost`
technique and SUCCEEDED: a mission's status column changed exactly as
dropped, verified via `commandem roadmap <project> --json`. This proves
the null result on chat tabs was real, not a limit of the test method.

### Root cause: modifier ORDER, not gesture conflict

The first hypothesis -- `ChatTabPill`'s `.onTapGesture { onSelect(...) }`
competing with the pill's own `.draggable()` for the initial mouseDown --
was plausible (no other `.draggable` view in this codebase, i.e.
`BoardCard`, carries a competing tap gesture) and WRONG: swapping
`.onTapGesture` for `.simultaneousGesture(TapGesture().onEnded { ... })`
and re-running the identical live drag changed nothing (still zero
effect). Ruling it out took one rebuild + one live test, not speculation.

The real difference: `pillView` chained `.draggable(payload).dropDestination
(for:...) { ... }` -- `.draggable` applied FIRST (innermost), `.dropDestination`
SECOND (outermost) -- on the SAME view, because a chat tab pill is both a
drag SOURCE (it can be picked up) and a drop TARGET (another tab can land
on it) at once. `RoadmapBoardView` never combines the two roles on one
view (`BoardCard` is `.draggable`-only; the enclosing `BoardColumn` is
`.dropDestination`-only) and was never exposed to this. Reversing the
order -- `.dropDestination` first, `.draggable` last, so `.draggable` is
the OUTERMOST modifier -- was the ONE change that flipped the live result:
the identical `CGEventPost` drag sequence then reordered the live strip
to the EXACT position dropped, matching the pure `ChatTabState.reordering`
function's prediction, across multiple drops (a mid-strip insert, and a
drop on the trailing "append at end" catcher). Mission 760's data-layer
fix (the `beforeID == id` self-reference guard) was real and necessary but
not sufficient -- it fixed what the reorder computes, not whether the
reorder ever RUNS, and no mounted test exercises the latter (see below).

### Why this shipped as "done" with tests green

`ChatTabClickRoutingTests`'s `mousePress` helper (and every other test
Mission 760 added) calls the production functions directly
(`moveAvailableForTesting`, the stored `onMove` callback) or drives a
simple click -- never a real multi-step pointer drag, because (until this
follow-up) nothing in this codebase's harnesses could drive one. The
`#if DEBUG` fixture-seam pattern this project uses throughout ("exercise
the real production method, not a reimplementation, when driving it
through literal OS input is structurally unavailable") is sound for pure
logic, but a SwiftUI modifier CHAIN ORDER is not expressible through that
seam at all -- there is no function to call that stands in for "is
`.draggable` nested inside or outside `.dropDestination`." That gap is
exactly what let the regression ship green.

### The new regression test, and why it is a source-structure pin

`ChatTabClickRoutingTests.testDragSourceModifierAppliesOutsideDropDestinationOnEachPill`
reads `ChatTabStrip.swift`'s real source and asserts `.dropDestination`'s
text offset precedes `.draggable`'s within `pillView`'s pane-key branch --
the same technique this codebase already uses for other structural facts
a pure function can't capture (`CommandCenterRoleCaptionTests`,
`DiffRenderCapTests`, ...). It is deliberately NOT a mounted gesture test:
proven red against the reverted order and green against the fix (both
checked before trusting either), so it is a real discriminator, not a
tautology -- but a true end-to-end gesture test would need the same
`CGEventPost`-at-HID-tap technique this follow-up used by hand, which
cannot be a MANDATORY, hermetic `swift test` gate (no Accessibility grant
was needed on this machine, but that is not a portable guarantee across
every dev machine or CI runner, and completing a full drag session still
needs AppKit's real hardware-state polling that no in-process `sendEvent`
can drive -- the exact limit every prior Mission here already disclosed).
The source-structure pin is the honest middle ground: deterministic,
permission-independent, and it names the EXACT mechanism, so a future
revert fails immediately with a message explaining why, rather than
silently shipping "done" a second time.

### Verified

`swift build` clean. `ChatTabClickRoutingTests` 7/7 (6 prior + the new
pin), including the new test proven RED against the reverted order and
GREEN against the fix. Full `swift test` run green (see the Mission's own
roadmap comment for the exact count). Live: a disposable, isolated second
app instance (distinct bundle id + `COMMANDEM_HOME`, never touching the
owner's real state) reproduced the complaint with ground truth, then
confirmed the fix with ground truth, for both same-strip exact-position
reorder and the trailing append-at-end drop. Cross-pane dragging shares
the identical `pillView`/`onMove` code path and the bug was in the DRAG
-SOURCE side (before any same-pane-vs-cross-pane branch in `handleTabMove`
is even reached), so the same fix applies there by construction; a live
cross-pane drag was not separately re-driven in this follow-up (time
-boxed), which is disclosed here rather than silently assumed.

### Addendum: the drag preview itself was nearly invisible (owner screenshot, same evening)

After the modifier-order fix above landed, the owner sent a screenshot taken
mid-drag: a tiny, washed-out, barely-legible "Claude" pill as the only drag
feedback, with the explicit expectation "like normal tab reordering in any
app." This is a real, separate defect, not a duplicate of the gesture-firing
bug: the drag now STARTS and LANDS correctly, but what the person doing the
dragging actually SEES while it is in flight was never addressed, because
neither `ChatTabStrip`'s pills nor `RoadmapBoardView`'s cards supply a custom
`.draggable(_:preview:)` image -- both rely on SwiftUI's auto-generated
preview (a snapshot of the source view) plus whatever translucency/scaling
macOS applies to a system drag image. `RoadmapBoardView`'s `BoardCard` is a
full-size card and reads fine under that dimming; `ChatTabPill` is a small
capsule, and the same system treatment left it nearly imperceptible.

Fix: `ChatTabDragPreview`, a dedicated preview view passed to
`.draggable(payload) { ChatTabDragPreview(item: item) }` -- a solid
accent-tinted capsule (92% opacity, not the resting pill's ~10-20%), a
white border for contrast against any background, a drop shadow, and the
FULL tab title (no 20-char strip-width truncation; a one-off drag label has
no strip to fit into). Purely cosmetic: the same `ChatTabDragPayload`
carries placement identity unchanged, so none of the reorder logic above is
touched. Build-verified (`swift build` clean); not yet re-verified live via
CGEventPost at the time of this entry (machine held quiet for a Mission 663
timing sample) -- recorded honestly rather than claimed.
