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

## Addendum: the per-project Missions tab (Project > Missions)

Trigger: owner screenshot 2026-11-12. Project > Missions (`RoadmapView`) still
showed the old composed layout: per-Mission progress dots, id, a control row
(edit, up/down, Comments, Work in Chat, Launch, Tracker, x), a raw multi-line
note and every task inline. The 2026-11-11 redesign had only reached the
cross-project Plan pane.

Mechanism: the project tab renders open Missions as one document but mounts a
live composed row for the SELECTED Mission (title field, note, task checklist,
history, a control row, chips), and its list lines are not the Plan's one-line
shape. It is a second implementation of the same list.

Change: no second implementation. `RoadmapBoardView` takes a `projectScope`.
In that scope it hides the fleet chrome (scope rail, Active now, capacity,
scenario, queue, Operation footer, the Table/Kanban/Timeline/Dependencies
toggle) and shows exactly the Missions document (`PlanMissionsDoc`) beside the
Plan details panel. The project tab keeps its header tiles, Next card, health
strip, the Missions title with the list/board toggle, search and sort. The
board toggle still selects the old Kanban lanes (`RoadmapLanes`) and its saved
value (`commandem.roadmapPhaseView`) is unchanged. The panel's project-only
sections (task checklist, roadmap history, campaign link, trust, design,
reorder) are the existing project-tab implementations, mounted once for the
selected Mission through a builder, so the checklist, history and design code
is not copied.

### Affordance ledger (project tab)

Source: `RoadmapView.missionRow` / `missionHeader` / `taskList` / `commentList`
and the document segments (`openDocText`).

| Affordance | Before (per Mission) | Now |
|---|---|---|
| Select a Mission | click a document line / `#N` | click a line; Up/Down/Page/Home/End; selection drives the panel |
| Status badge, click cycles | per row | section header (NOW/NEXT/LATER/DONE + count); status picker in the panel |
| `#N` address | per row | panel header (`Project#N`) |
| Progress dots / 3 of 5 | per row | line `3/5`; panel progress bar and "3 of 5 tasks complete" |
| Title (inline edit) | per row | line (capped at 160); panel Rename |
| Note (raw, multi-line) | per row | panel only, folded at 600 characters with Show more |
| Task checklist: cycle state, set state, add, remove | inline on every Mission | panel, the selected Mission only (all four unchanged: click cycles, right-click picks, Add task, x) |
| Roadmap history (legacy comments) list, add, remove | inline | panel, selected Mission only |
| Comments (native) with count | per row | panel button with count; right-click |
| Campaign link (C1/C2 chip, picker) | per row chip | panel "Supports campaign" |
| Trust glyph and its menu | per row chip | panel (hover text and landed-commit / replay menu kept) |
| Due chip and date popover | per row | panel planning editor (Due field, overdue in red) |
| Tracker sync label ("synced ...") | per row | panel, next to Tracker |
| Work in Chat | per row | panel primary; drafts, never sends |
| Launch | per row | panel primary; disabled with a reason without a durable id |
| Pin / Unpin | per row | line marker; panel Pin/Unpin |
| Move up / Move down | per row | NEW in panel (project scope): Earlier / Later in the roadmap file order; disabled at the ends and while busy |
| Remove | per row | panel Delete; confirms; resolves the manifest index from the durable id first |
| Tracker promote | per row | panel; confirms |
| Design section (approve, open) | selected row | panel, selected Mission only |
| Priority, Size, Step, planning fields | detail sheet only | panel planning editor |
| Week commit | not on the tab | panel (already there in Plan) |
| Operation preview toggle | not on the tab | not offered: the Operation footer is a fleet Plan surface |
| Sort menu, search, list/board toggle | tab header | tab header (unchanged); search filters the list |
| Edit done Missions / Show recent | Done section buttons | Show Done / Hide Done; Done Missions open in the same panel (everything above applies) |
| ROADMAP.md read-only companion | below the list | below the Board view only; in the list view open ROADMAP.md from the Files tab (disclosed loss of placement) |
| "Open Mission" | n/a | not offered: the panel IS the Mission |

Lost: per-row action glyphs and inline editing for every non-selected Mission
(the point of the change: one panel instead of N control rows); ROADMAP.md
companion placement in the list view. Changed: toggling a task on a
non-selected Mission is select, then toggle (already the case in document mode).

Content caps ported: title 160 and project 14 in the line (shared with Plan),
note 600 with Show more in the panel, task title 120 (the existing
`taskTitleRowDisplayText`), history entries capped as before.
