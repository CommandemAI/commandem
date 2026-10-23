---
mission_id: m-79d32556
---

# Reusable native resizable sections

## Trigger, evidence and scope

Owner request, 2026-10-22: “why can't sections like project news be resized
in panes or other sections in general”; the owner selected “Make it a general
resizable-section component used across panes”. The coordinator approved
proposal `0429e211`, after composer strip v2 landed as `aa5d63a0`.

Source review found two fixed-height allocation seams, in full Roadmap and
its Glance companion. Both use `ProjectNewsAllocation.height`; news owns
half the available region at 420pt and above, a 48pt compact strip from
288 to under 420pt, and no space below 288pt. `ProjectNewsRegion.height`
also controls its fixed frame and bounded document row count. Feeding each
drag tick into that property would rebuild the document at row boundaries
and reset its scroll position. A zero-height native frame alone does not
retire its reader: the visibility probe checks hidden ancestors, attachment
and window state.

Runner Control is the second adopter. Its bounded 16KiB status text and
configuration/actions/output formerly shared one scroll, so a large status
dump occupied the space before its controls. Two stable scrollable sections
address that source-supported competition. No measured usability improvement
is claimed before native acceptance. Sidebar and inbox remain outside scope.

## Causal limits from the earlier hang

The July 25 incident combined nested split proposal amplification and an
oversized SwiftUI preview. GeometryReader amplified layout; the recorded fix
was a preview render cap. An AppKit splitter removes this outer SwiftUI sizing
feedback, but resizing an `NSHostingView` still lays out SwiftUI content.
Neither zero measurement nor bounded body evaluation follows from choosing
NSSplitView. Existing documents and render caps remain. A discriminating
mounted drag probe and Roadmap soak must measure the new behavior.

## Component and geometry contract

`ResizableSections` hosts stable section containers in a vertically stacked
AppKit `NSSplitView`. It has no GeometryReader, fitting-size measurement or
SwiftUI size-state round trip in its sizing path. Content receives a committed
height, collapse state and tier. Native frame changes during a drag do not
republish that content budget; content updates at completed interactions,
tier changes or genuine parent inputs. Stable hosting views retain their
identity across changes.

One pure solver budgets every section and every divider, supports two or more
sections, validates fractions, enforces feasible minima and temporarily fits
impossible minima without rewriting saved intent. Header-strip collapse keeps
an explicit collapsed height and remembered expanded share. At least one
section remains expanded. A hidden expanded host cannot expose clipped
controls to accessibility or keep an invisible news reader alive. Restore
retains the expanded allocation. A window shrink or short news tier never
silently overwrites saved expanded intent.

With active minima, a manual divider move rebases expanded weights to the
target frames so unrelated sections keep their actual heights. This does not
promise unchanged abstract fractions for every other section. A clamped move
with no visible effect retains the original state.

Double-click resets the adjacent pair to its declared default ratio. Native
keyboard and accessibility divider actions use the same solver and commit
path. No animated resizing is introduced. AppKit's deprecated double-click
collapse delegate is not used: its SDK declaration says it is never called.
Resize notifications are not treated as drag-end signals. Native autosave is
disabled to avoid a second persistence system.

## Persistence and reset

`ResizableSectionsStore` owns one versioned JSON preference,
`commandem.resizableSections`. Records use component and exact project
identity, then stable section IDs; Runner uses a distinct global scope.
Reads, decoding, encoding and writes run off the rendering path. In-memory
state and geometry change during tracking; only a completed, changed
interaction queues persistence. Completed updates in one actor turn coalesce
into one JSON transaction. A no-op, programmatic layout or ordinary window
resize writes nothing. Keyboard and AX actions count as completed interactions.

A late read cannot override a newer interaction. Reset invalidates pending
loads/writes and cached fractions, serializes durable removal after any
already-running write, and notifies mounted splitters. The key is classified
in Settings reset; clearing the on-disk key alone would leave cached geometry
active. No new AppStorage subscription is introduced.

## Adoption boundaries

Full Roadmap and Glance replace only their news/content sizing seams. Their
headers, existing scrolled documents, capture/edit state, watchers and load
fences remain. News gains a flexible-viewport option with a separate committed
row-budget height. The existing hidden/compact/expanded policy is shared
with the native host. Expanded user fractions replace the fixed half; default
fractions remain 0.5. Full and Glance have separate component identities and
project-isolated persistence.

The news document budget changes after a completed interaction, rather than
at each pointer tick. If that changes the rendered text, the existing document
replacement can reset its scroll position at completion. This unit does not
claim new text-change scroll anchoring.

Runner retains parent state, all existing actions and its status/output caps.
Status and controls/output get independent stable sections. It does not gain
new command authority or automatically execute a runner action.

Snapshot cases compose the actual full Roadmap and Glance at 700pt and
1100pt with a private store and scripted news reader, plus Runner Control.
The existing standalone news compositions remain and are not relabeled as
splitter adoption evidence.

## Criteria written before host execution

The author lane constructs source and instruments only. The host first runs
three frozen old-API adopter tests on unpatched `aa5d63a0`. Actual mission/news
or Runner content is a healthy observer precondition; then absence of the
identified native splitter is the expected RED. A missing content witness or
compile failure is INSTRUMENT_INVALID, never product RED. The same three
methods run unchanged after treatment.

Treatment acceptance requires:

- Two/three-section geometry, finite values, feasible and impossible minima,
  collapse/restore, adjacent reset and retained intent under window shrink.
- Real native frames change under delivered divider actions. No durable write
  occurs during tracking, one occurs after a changed completed interaction,
  and no-op/window/programmatic changes write zero. Independent projects,
  reconstruction, late loads and reset retain their contract.
- Double-click, keyboard and actual public AX increment/decrement reach the
  native solver. Mere presence of an action or a pure helper is insufficient.
- The actual news reader, one lease and displayed snapshot survive a native
  adopter resize. Collapse must retire hidden expanded ownership, and teardown
  leaves no lease, pending receiver or poll owned by the fixture.
- A finite drag-storm probe witnesses actual frame changes, stable host identity,
  root-content assignments and body evaluations after native layout settles.
  A deliberately invalidating control must make the observer detect work.
  Failed bounds are retained and investigated, never reclassified as success.
- Existing RenderStormGuard, AgentCopyGuard, ResetCompleteness and affected
  Roadmap/news/Runner suites pass; original 700/1100 adopter PNGs are inspected.
- The host runs `make soak` on the Roadmap pane with news and observes no
  STALL/HANG. An offscreen body counter alone does not certify this.

## Confidence and remaining work

Native execution, RED/GREEN, images and soak are UNRUN in the author lane.
Syntax checks or isolated component typechecks, if recorded in the external
packet, are not full application compilation or performance certification.
The new Mission remains now with qualification/delivery tasks pending. No
provider call, installed app update, restart, push or publication is authorized
or performed by this source-preparation unit.


## R7 measured test-assumption corrections (2026-10-23)

The R6 host retained two failures. The initial frame allocation produced
37.49999999999999 instead of 37.5 through ordinary binary fraction arithmetic.
Only that assertion now uses the same 0.0001 elementwise frame tolerance as the
neighboring checks, with a count guard; exact no-op state equality and the
production solver are unchanged. Its focused host correction passed.

The one-method restore diagnostic preserved the failing assertion and separated
its Boolean from actual action delivery. Six captured phases show restored state
from collapsed to expanded, a header height change from 48 to 295 points and a private backend write, while
accessibilityPerformPress returned false. A separate enabled native button also
dispatched its counter once while returningfalse. This convicts the test's
Boolean-as-delivery assumption in this host configuration, not a broken restore.
The final test uses the same single real AX press and observes restored shares,
frames and reloaded private-backend state. Product behavior, action routing and
readiness bounds stay unchanged. Final matching and broader host acceptance
remain pending until their actual result is recorded. Historical failures and
the earlier busy-machine soak refusal remain retained.
