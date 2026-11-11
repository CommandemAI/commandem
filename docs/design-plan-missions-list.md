# Plan: the Missions list (default view)

Mission m-8ec6871c. Owner decision 2026-11-11: the review proposal in
`docs/design-post-talk-review-prototypes.md` (renders in
`docs/redesign-renders/plan-*.png`) becomes the DEFAULT view of the Plan pane
(`RoadmapBoardView`). Kanban, Table, Timeline and Dependencies remain behind
the view toggle with their implementations unchanged.

## Shape

- A calm DOCUMENT list: Now, Next, Later sections; Done only behind "Show Done"
  (or when the Done scope is chosen). One line per Mission: project, tasks done,
  gate state, title. One `NSTextView` (`PlanMissionsDocView`), never a stack of
  composed rows (CLAUDE.md render-performance doctrine). The selected line is one
  card attribute plus a marker glyph.
- The Active now band, capacity strip, scope rail, search, sort and Operation
  footer are unchanged and sit where they did.
- The selected Mission opens in the existing right-hand details panel (the
  inspector), reordered so it reads: identity, progress, note, primary actions
  (Work in Chat, Launch), then every secondary action.
- Keyboard: Up/Down, Page Up/Down, Home/End move the selection through the same
  order the document paints; Return and double-click open the Mission; the
  selected line scrolls into view.

## Affordance ledger (nothing is lost)

Sources: the Table row (`PlanTableRow`), the Kanban card (`BoardCard`), the
per-project Roadmap row (`RoadmapView.missionRow`) and the existing inspector.

| Affordance | Before | Missions list |
|---|---|---|
| Select a Mission | click a row | click a line; Up/Down; selection drives the details panel |
| Status dot / "Now" text | per row | section header (NOW/NEXT/LATER/DONE) with count |
| Project | per-row column | per-line column (capped at 18 chars) |
| `#index` | per-row column | details panel header (`Project#N`) |
| Tasks done/total | per-row column | per-line `3/5`; details panel progress bar + "3 of 5 tasks complete" |
| Gate state | per-row `READY/DRAFT/...` | per-line words (Preflighted, Needs review, Draft/Stale/Failed check, No check); never worded as passed |
| Title | per-row | per-line (capped at 160 chars, truncates) |
| Pin glyph | per-row | `◆` marker on the line; Pin/Unpin in panel and right-click |
| Priority, Size, Step | per-row columns | details panel (planning editor, unchanged); Step also in Table |
| Due | per-row column | details panel (overdue in red); Table keeps the column |
| Note | board card / roadmap row | details panel only (not repeated per row) |
| Status move (Now/Next/Later/Done) | Kanban drag, inspector picker | inspector picker (unchanged) |
| Edit planning fields | inspector | inspector (unchanged) |
| Rename (edit title) | per-project Roadmap row | NEW in panel: Rename |
| Comments | per-row button, inspector | panel button with count; right-click |
| Work in Chat | per-project Roadmap row | NEW primary action in panel; drafts into the project's chat, never sends |
| Launch | per-project Roadmap row | NEW primary action in panel; opens the launch sheet (review, never auto-run); disabled with a reason when the Mission has no durable id |
| Tracker (promote to issue) | Kanban card | panel; confirms (creates a GitHub issue) |
| Delete | per-project Roadmap row | panel; confirms; resolves the manifest index from the durable id first; disabled with a reason without an id |
| Operation checkbox | per-row checkbox | panel toggle (selection set and footer unchanged) |
| Commit to Week | inspector | inspector (unchanged) |
| Open Mission | inspector | inspector (unchanged); Return / double-click |
| Move up / down within the manifest | per-project Roadmap row | unchanged there; not a Plan affordance before or after |
| Project filter | scope rail | scope rail (unchanged) |
| Theater grouping | Table only | Table only (unchanged); the Missions list uses the theater filter |

Lost: nothing. Changed: per-row columns for priority, size, step and due move to
the panel (Table still shows them). The "Missions" list intentionally shows no
progress dots, raw notes or action buttons per row.

## Limits kept honest

- Embedded Plan (no inspector) shows the list but not the panel; the existing
  "Open the full Plan workspace" control is the route to the panel there.
- The view toggle value is persisted as before (`commandem.plan.view`). An owner
  who explicitly chose Table keeps Table; an owner who never chose gets Missions.
- Scale measurements are in the Mission's report and in
  `PlanMissionsScaleProbeTests` (1,000 fixture Missions, Missions list vs Table).
