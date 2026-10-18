# Sidebar hover card

## Trigger and measured defects

The owner asked for project context on sidebar hover, especially in the
condensed rail, where an avatar does not identify the project. Existing
quick actions already use a 0.4-second delay and an overlay that preserves
row geometry; those behaviors remain unchanged.

The initial native baseline delivered actual expanded-row hover and its
quick-action response, while the condensed row produced no card. Subsequent
candidate controls found two distinct defects: an acquired compact card
survived removal of its row (A12), and an unwired expanded row displayed an
empty card (A13). These observations motivated owner-scoped cleanup and an
optional callback whose default disables the card.

## Data and display contract

The rich condensed card shows project name/avatar, attention bucket and
reason, git state, group/tags, approvals, unread board count, running work,
recorded chat metadata and last activity. The expanded row uses a lighter
card that omits the redundant header. Dirty state is a boolean, not an
invented file count.

Project fields come from the already decoded status model. Only after the
0.6-second dwell does a detached utility task read the chat ledger, bounded
to 1 MiB plus one byte for oversize detection. Unavailable or invalid data
is distinct from a valid empty snapshot. The accessor changes no ledger
writer, process-birth validation, reconciliation or recovery behavior.

Chat rows say “Recorded chat tabs” and “last observed.” Stored busy, idle
or awaiting-approval metadata does not prove that a proxy remains alive or
that a tab remains open. Nil or unknown states remain unknown. Preview,
prompt, address and session text never enter the display model. A stale or
dead synthetic ledger entry retains its recorded label rather than becoming
a liveness assertion.

## Why an AppKit panel

One controller owns a click-through NSPanel with a hosted SwiftUI card.
The panel ignores mouse events and contains no actions. This keeps the
card outside the existing sidebar List and avoids adding expression
complexity to CommandemWindow.body. Layout and timers remain local to the
equatable row views; callback closures are excluded from row equality.

Each mounted row has a stable owner UUID and a weak anchor view. Before
requesting and again after awaiting the model, the row requires current
hover, a visible attached window, actual pointer containment, and the
same window/generation receipt. Cancellation is checked after both awaits.
The default callback is nil, so a reused row without project data cannot
present an empty card.

Showing, delayed hiding and disappearance use project plus owner identity.
The 0.15-second exit grace and asynchronous fade completion cannot remove
a replacement owner's presentation, including a replacement with the same
project key. Card placement is mouse-anchored with an offset; it is not a
promise of exact row-edge placement on every window size.

## Accessibility / Reduce Motion

The row gains cheap synchronous accessibility text for group/tags,
approvals, running work and last activity from its existing decoded model.
It does not read the ledger during rendering. The richer recorded chat
information remains available in the card's own summary; no claim is made
that every hover-only field is eagerly present on the row. Fade animation
respects the existing Reduce Motion setting.

## Qualified feature evidence

Durable local receipts and exact source pins are retained under the
orchestration evidence directory `codex-sidebar-hover-20261017`; independent
verdicts are in `codex-ui-independent-review-20261017`.

- A16 delivered compact acquisition followed by actual row removal and
  qualified the matching no-stale-card result. A18 separately delivered
  short dwell, unwired expanded no-card, and expanded acquisition/removal.
  Its later grouped pending arm failed admission and is not a passed test.
- A19 passed 34 model/read controls and 11 existing row-reflow controls.
  A20 passed five controller controls, including the actual scheduled-hide
  positive, exact owner/project refusal, hosted-view replacement, and an
  old fade completion refusing to remove a same-key replacement.
- A21B produced two actual native component images: populated recorded
  metadata and unavailable observations. Root and independent reviewers
  viewed them. A26 produced and reviewed actual old-A/new-B rendered card
  images: the stale A completion was refused and B remained visible.
  A26 tests the renderer/controller; it is not mounted-row A-to-B proof.
- The final A30 pair uses the actual compact row, production onHover/task,
  0.6-second dwell and a nonce-bound suspended model producer. Healthy
  resume returned uncancelled and presented the exact current owner/key.
  In a separate same-binary child, actual root dismantle detached the
  anchor, removed its receipt and changed generation; the same task
  returned cancelled, and all 28 observations over the fixed 350 ms bound
  showed no card. Both children exited naturally and qualified window,
  content, continuation, panel, front-app and owned-group cleanup.

The retained two-case app-local fixture is explicitly opt-in, because it
needs a bounded quiet pointer interval and actual mounted-row admission.
Its default skips are disclosed, not substituted for the recorded native
pair. The broad experimental physical-pointer/CGWarp interaction fixture
and exploratory capture/admission probes are preserved as private evidence,
not shipped as default regression tests. Normal focused hooks and the
complete integration suite remain separate final integration gates.

## Failed instruments and confidence limits

A19's offscreen accessibility-marker observer failed both old and new
fixtures; it did not qualify rendered text. A23/A24 failed visible-window
admission. A25 contrasted public event servicing with RunLoop-only
servicing, but cross-arm load/front differences prevent a sole-cause or
performance claim. These failures remain recorded.

A27 rejected small pointer motion despite a valid current anchor before
it dispatched its move. A28 instead stopped at an overly strict queued
object/time identity conjunction. Its missing button/window-reference
observations prevent retrospective certification of the complete tuple.
A29 introduced an observer bug by reading mouse-only properties on an
AppKit-defined event; its missing raw window/front cleanup is unverified.
A30 guards those reads by event type and uses the previously calibrated
semantic tuple with a preregistered 10 ns timestamp tolerance. Both queue,
local monitor and own-window delivery are independently observed. No
failed predecessor is regraded as success.

The final pair performs no pointer operation, global event posting,
tracking-owner call, direct hover/state mutation or direct controller
show. Window presentation had already delivered hover entry before the
queued move, so the move is not claimed as its sole cause. Cancellation,
hover and generation guards overlap; the negative does not identify the
single rejecting disjunct. Physical pointer-route coverage, mounted-row
A-to-B replacement, a composed full-window card gallery and installed-app
validation remain unmeasured. Static Snapshot07f/07g cases are not claimed
as viewed evidence. No installation, restart or provider call formed part
of these controls.

### Integration gate follow-up

The first normal hook failed three controller methods (four alpha/hide
assertions). A31 added guarded own-panel AppKit event servicing to the test
helper without changing product code, assertions or deadlines; its five-test
sample still failed the same predicates despite delivering two owned events.
Queue servicing alone is therefore insufficient in that context. A20 had
passed at the same far-offscreen geometry, but did not record effective
animation/accessibility state. A32's same-binary placement contrast then
failed both offscreen and onscreen: placement alone did not restore alpha
or completion, despite valid actual onscreen geometry and ownership.

A33 held the actual onscreen controller/model/backdrop and selected recorded
context fixed, adding only normal own-content layoutSubtreeIfNeeded plus
own-panel displayIfNeeded calls. The zero-call arm reproduced alpha0 and
missing completion; the serviced arm recorded 52 calls of each kind,
alpha1/strict native admission and one applicable hide completion within
the original deadline. Each child preserved its foreground application,
but that application differed between arms. The result supports bundled
normal servicing sufficiency under those observed contexts, not exclusive
causation, which individual call matters, compositor internals, A20's old
success conditions or a product defect. It does not itself pass the original
five offscreen controller tests; their matching sample and the normal/full
integration gates remain separate requirements. No animation behavior,
timeout or assertion has been changed. All failed and matched diagnostic
runs are preserved in `codex-high-impact-20261017/hover-integration` and the
sidebar evidence root.

The root integration then ran all five offscreen controller regressions with
only the own-panel layout/display calls added to the guarded event helper.
All five passed (21.028 seconds including build), with every assertion,
animation and deadline unchanged. This qualifies the harness correction in
that run; it does not retroactively change any earlier failed result.
Normal hooks and the complete integration suite remain required gates.

The first full integration completed all 3,688 expected method identities,
with 3,631 passes, 51 skips and six failed methods. Five failures came from
the new controller helper refusing unresolved positive-window-number events
in the application's shared queue; two also missed alpha after the helper
returned early. The sixth was an existing transcript first-paint assertion.
Its renderer and test matched the previously accepted baseline; its cause
remains unknown, and the full run is retained as failed.

The controller tests call show/hide directly and do not claim input-route
coverage. The correction removes their generic queue drain, preserving own
layout/display servicing, all five method bodies, offscreen geometry and
original deadlines. The exact five then passed in 30.191 seconds including
build. No foreign event dispatch or product change was introduced. The
complete integration gate must still be repeated on this corrected source.

### Final integration result

The corrected candidate completed the second unfiltered Swift suite on
2026-10-18: all 3,688 exact method identities, 3,637 passes, 51 expected
skips and no failures, missing methods, duplicates or changed statuses.
All 3,640 baseline results and the explicit 48 additions were retained.
The run exited naturally in 599.105 seconds with frozen source unchanged
and its owned process group closed. Independent review qualified the raw
result. The previous failed full run remains recorded; the unchanged
transcript first-paint test passed this time, without establishing the
cause of its earlier failure.

The batch also includes seven nil-default gesture lifecycle observation
tests. That instrument does not enable held-right global gestures. The
hover feature's opt-in pending pair and inspected native component images
remain separate evidence; no installed-app, physical-pointer or complete
full-window-gallery claim is added by this integration.


## Native project-help coexistence

Trigger: the owner observed both a rich hover card and a native project tooltip.
Source evidence found independent `.help` on expanded/compact project rows
and passive terminal/unread information inside the expanded row. Each could
remain registered while the row's dwell-driven card was available.

The capability-based SidebarProjectTooltip modifier omits this project help
when `cardModel` is present and retains the exact legacy help on reused rows
without a card. Action-specific help, accessibility labels, row actions and
card dwell behavior remain separate and unchanged. The choice does not depend
on the palette or a transient hover phase.

The mounted synthetic native-provider check requires a real legacy AXHelp
positive, no registered help on the card-capable arm, equal labels/enabled
state and one actually delivered native press in both arms. The initial empty
provider attempt was INVALID, retained, and repaired with a public
accessibility-publication environment in the fixture. The repaired fixture
passed; root requalifies the independent extraction and full native suite
before integration. This proves the modifier's registration behavior, not
a capture of an owner's live sidebar. Existing 07-series sidebar snapshots
cover the unchanged visual rows. No theme-picker source is needed by this fix.
