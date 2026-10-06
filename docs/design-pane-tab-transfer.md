# Design: move additional tabs between split panes

Draft, 2026-10-05. Trigger: the owner asked where dragging tabs between panes
is supported, then requested continued Mission work with multiple agents.
This is a new bounded delivery; Mission 662 and its seven completed tasks
remain unchanged. This document is an implementation contract and records
limits, not owner approval of a complete tab-transfer feature.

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
