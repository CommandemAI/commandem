---
mission_id: m-7dcaa1ec
status: shipped
---

# Mission 585 — Route in-chat Mission links to the visible Roadmap

## Trigger

With a Commandem chat in the left pane and the same project's Roadmap open in
the right pane, selecting `commandem-roadmap://mission/584` replaced the left
chat with another Roadmap and did not reveal Mission 584.

## Evidence and mechanism

The transcript action always writes `ChatRegistry.viewState(for: project)`,
which is the primary pane's state. It has no pane identity and never checks the
secondary pane or the automatic Roadmap companion. The second pane therefore
cannot receive the navigation intent even when it already shows the target.

The focus mailbox is deliberately shared through the primary project state, so
every same-project `RoadmapView` can consume one intent. That part can remain.
The window must choose which visible pane owns the destination before any tab
changes, then place the reference in the shared mailbox.

Completed Missions expose a separate failure. They render as one bounded
document rather than one SwiftUI row each, but `focus(_:)` sets `selectedOpen`
and scrolls to a per-row anchor. No such anchor exists in the completed
document. The safe fix is to mount one selected completed-Mission row with an
anchor ahead of the compact document. It reveals the exact target without
mounting hundreds of completed rows.

## Change

- Pass a Roadmap-reference action from the window through `ProjectDetailView`
  and `ChatPaneView` to the transcript.
- Resolve the destination with a pure pane-routing function. Prefer an already
  visible same-project Roadmap in either explicit pane or the full companion;
  otherwise switch only the pane where the link was selected.
- Keep the reference in the shared project mailbox consumed by `RoadmapView`.
- For a completed target, render one anchored live Mission row and remove that
  Mission from the adjacent compact document to avoid duplicate content.
- Defer the scroll one main-loop turn so the newly mounted anchor exists.

## Verification

- Unit-test the pane routing matrix, including left Chat/right Roadmap and the
  reverse direction.
- Unit-test completed-target selection and completed-document exclusion.
- Run the focused Swift test classes, then the repository's normal commit gate.
- Render and inspect the Roadmap snapshot with a completed Mission selected.

## Confidence boundary

The tests can prove route choice, reference parsing, and bounded completed-row
materialization. A snapshot can prove that the selected completed Mission is
visible without expanding the full archive. It cannot prove AppKit click
delivery by itself, so the existing document-link integration remains part of
the evidence chain.

## Result

Landed in `76da90ec`. Nineteen focused tests and the complete Swift commit gate
passed. Snapshot `21l-roadmap-done-focus` shows the selected completed Mission
as one live card followed by the compact archive, with no duplicate line.
