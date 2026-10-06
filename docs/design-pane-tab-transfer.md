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
