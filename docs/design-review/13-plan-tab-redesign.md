# 13. Plan tab redesign (spec; nothing built, nothing edited)

Paths are under `menubar/Sources/CommandemMenuBar/` unless stated. Read at main `f30ffea7f`.
Figures marked "measured" come from one live `commandem roadmap --board --json` read today.

## 0. Measured facts the design rests on

- Fleet: 1,600 Missions in 48 projects: 1,214 done, 196 now, 99 next, 91 later.
- This project (Commandem): 1,005 Missions: 787 done, 124 now, 38 next, 56 later.
- Field fill across 1,600: priority 123, size 166, planned start/end 11, due 33,
  dependencies 59, tasks 456, a check attached 22.
- Open Missions (386): check state is `missing` 368, `stale` 18. None is preflighted.
- All 218 open Commandem Missions have a durable id (so Launch is enabled on them).

## 1. Diagnosis per finding

| # | Finding | Verdict | Evidence |
|---|---|---|---|
| 1 | Half chrome, duplicate counts | REAL default | Real-data capture 15e. Stack is `RoadmapView.swift:1996-2031` (error label, pulse, Next, health, suggest) + `:2040-2056` (header, tracker sync) + `RoadmapBoardView.swift:393-410` (search/sort) + banners `:795-830` + the document's count strip. Two vocabularies: `RoadmapPulse.swift:199` (In flight/Queued/At risk/Shipped) vs the list's Now/Next/Later/Done |
| 2 | Orange banner | REAL, and mis-described rather than false | Section 3. Reproduced from the CLI |
| 6 | Breaks at minimum | REAL default (board/table captures are fixture, but the cause is layout, not data) | Window min 900 (`CommandemApp.swift:853`); Plan forces 940 of content into a horizontal scroller (`RoadmapBoardView.swift:1042-1048`), so the title column sits off screen by design. Title-bar icon overlap is window chrome, not traced |
| 7 | Table mostly dashes | REAL (fill rates above). "Done first" is PARTLY a capture artifact | Capture script forces scope `all` (`LiveSnapshot.swift:3296`); the product default is `active` (`RoadmapBoardView.swift:145`), which has no Done rows. Inside All, "Workflow" sort is authored file order, not status order (`RoadmapSortMenu.swift:88`) |
| 8 | Campaign cards collide | REAL (capture 15 is real data) | One decorated document, `RoadmapView.swift:2361-2372`, builder near `:2690-2760`: pill, id, title, count, three links and "×" share line 1; why is cut at 160 chars on one line |
| 9 | Detail panel terms | REAL copy (capture 16-default is fixture; the strings are in code) | `RoadmapBoardView.swift:2903-2912` (dates, dependency grammar), `CommandemGate.swift:282-284` (gate copy), `:1916-1985` (button stack). Batch 12 already put Work in Chat and Launch first (`:1843-1857`); the rest is unchanged |

Already on main and to be kept: the Missions document as default view (98f6158f4), the
project tab reusing it through `projectScope` (`RoadmapView.swift:2069-2086`), the content
caps (`PlanMissionsDocument.swift:20-21`), check wording that never says "passed" (`:25-30`).
No finding is fully fixed on main.

## 2. Chrome budget, project Plan tab

Today the first Mission row is at y=517 of 952. Target: **first Mission row at or above y=236**.

| Today (y) | Decision |
|---|---|
| Project toolbar (57) | keep |
| Check chips (82) | keep (project-wide, not Plan's) |
| Missions/Campaigns/Notes/Links (107) | keep; MERGE the "Roadmap" title row into it: Next steps, edit, sync, refresh move to the right end of this row |
| "Roadmap" title row (143) | GO (merged above) |
| Pulse strip, 4 tiles (185-245) | GO. Its counts become the one counts row; "At risk" appears there only when above zero |
| Next card (255-303) | SHRINK to one 22pt line: "Next: <title>" with Work in Chat as a text link; hidden when the Mission it names is the selected row |
| "Missions" heading + list/board toggle (321) | GO as a row. The toggle moves into the counts row |
| Search + sort row (351) | MERGE into the counts row |
| "Comment counts are updating" (386) | GO. A pending count shows nothing; only a failed refresh earns a line, in the footer |
| Orange banner (419) | GO from the top. See section 3 |
| Counts row (460) | KEEP as the single control row: `3 Now · 4 Next · 14 Later · 45 Done` (each a filter), search, sort, list/board, Show Done |
| Health strip, suggestion panel, tracker sync | Health: one line only when failing. Suggestions: behind "Next steps". Tracker sync: into the row-1 sync button's tooltip and menu |

Resulting stack: toolbar 57, check chips 82, tabs+actions 110, counts+controls 142,
Next line 170, section header 200, first row about 222.

One vocabulary everywhere: **Now, Next, Later, Done** (the stored statuses). "In flight",
"Queued", "Shipped" are removed from the UI. `RoadmapPulse.compute` stays as the data source
for the over-limit sentence and the at-risk count.

## 3. The banner

Trigger, traced and reproduced:
1. `refresh()` reads the board, then Plan (`RoadmapBoardView.swift:2390-2398`). If the
   board read returned nil and Plan did not, it sets the message (`:2428`).
2. The board read returns nil whenever the CLI exit code is non-zero
   (`CommandemRoadmapBoard.swift:746-749`, `guard r.ok`).
3. `commandem roadmap --board --json` exits 1 when ANY one project's manifest cannot be
   read (`internal/roadmap/roadmap.go:715`), while still printing the full, valid payload.
   Measured today: exit 1, 3.1 MB of valid JSON, 1,600 Missions, `source_errors` naming
   one unrelated project with an unparseable `commandem.toml`. `plan --json` exits 0 with
   the same error under `source_errors.roadmaps`.

So the data is fine, one project's file is broken, and the app throws away a good payload
and tells the owner something vaguer than what it knows. It shows on every project's tab.

Correct behaviour:
- Decode stdout even on a non-zero exit. If it decodes, use it and read `source_errors`.
- No top banner when the roadmap loaded. If `source_errors` is non-empty, one quiet line in
  the list footer: "1 project could not be read: scar-axr-mechanical (commandem.toml). Open
  file". In project scope, show it only when the broken project IS this project.
- Keep the loud banner only for the true failure (`:2407-2411`: neither read produced data),
  worded "Roadmap could not load. Retry".
- Go side (optional, separate): partial data should exit 0 with `source_errors`, as `plan` does.

## 4. Missions list (default view)

Stays ONE document (`PlanMissionsDocView`). No per-row buttons.

- Order: Now, Next, Later. Done is a single last line "Done 787 · Show". Pinned first
  inside a section, then by the chosen sort. Default sort inside Now: most recent activity
  (the data is already loaded as `missionLastRun`, `:2424`), so 124 Now rows are not in file order.
- Over-full Now: when Now exceeds the existing soft limit (`RoadmapPulse.wipSoftLimit`), the
  section header reads "NOW 124 · more than you can carry; move some to Next". Text only.
- Row at 1,000 scale, left to right: marker (selected / pinned), project (fleet scope only;
  dropped in project scope, where it repeats one word 60 times), tasks `6/8` or blank, state
  words, title. A missing value is BLANK, never a dash.
- State words, one slot, first match wins:
  1. `Blocked by 2` (an unfinished dependency or a dependency issue)
  2. `Check failed` / `Check out of date` (readiness failed / stale)
  3. `Check not reviewed` (draft, needs_review)
  4. `Ready` (unblocked and check preflighted)
  5. `No check` in tertiary colour (unblocked, nothing set)
- "Ready to start" = status now or next, no unfinished dependency, no dependency issue,
  has a durable id, check set and reviewed. Measured consequence: today zero Missions meet
  the check clause, so a strict Ready filter would be empty. Owner decision 1.
- Filters in the counts row: status counts, `Ready`, `Blocked`, `No check`. Search matches
  title, id, campaign, note. Filter and search compose; the counts row always shows totals
  for the current scope, with "(showing N)" when narrowed.
- Row actions, by right-click and keyboard only; the panel carries the same three:
  Start (opens the launch preview, never runs; Return on a selected row), Open in chat
  (drafts, never sends; Cmd-Return), Edit (focuses the panel). Double-click = Start preview.
- Port the caps: title 160, project 14, the state word is a closed set (no free text).

## 5. The other four modes

Replace the five-segment control with the list plus a "View" menu. This alone removes the
header wrap at minimum width.

| Mode | Recommendation | Reason |
|---|---|---|
| Table | CUT as a mode; fold into the list | It is a second list with composed rows (`:1625-1641`, `:2697-2760`), against the document rule at 1,600 rows. Six columns are under 11% filled. Fold: choosing sort Priority or Due adds that one column to the document; Step and Size live in the panel. Needs: multi-select for Operation preview in the document (Cmd-click), since the footer currently says "Select in Table or Kanban" (`:1310`) |
| Board (Kanban) | DEMOTE to the View menu, project scope first | Its one unique act is drag to change status. At fleet scale it is 189 Now cards and a 1,232-card Done column. Fix if kept: no Done column (a count with "Show in list"), 30 cards per column then "N more in list", column minimum 220pt, hide the mode under 1,000pt of content instead of drawing 80pt cards |
| Timeline | CUT | 11 of 1,600 Missions have planned dates; the capture reads "33 scheduled, 1,581 unscheduled". Due survives as a sort and a list column |
| Dependencies | CUT the mode, KEEP the data | 59 Missions have dependencies and they decide "ready". They belong in the row (`Blocked by 2`), the `Blocked` filter, and the panel ("Waiting on" / "Unblocks", by title). Cut only after those land |

If Table is kept instead: columns Status, Project (sized to the longest name in scope, max
160), Title (flexible, min 240), Check, Tasks, plus Due/Priority only when at least 10% of
rows in scope have one; drop `#`; default scope Active; default sort status then activity;
no horizontal scroller.

## 6. Campaign cards

Stay one document. Nothing shares a line with the title.

- Line 1: title, semibold, wraps to 2 lines.
- Line 2 (meta, plain text runs, no overlaid pill): `Now · C8 · 6 of 10 Missions done · Theater: products`.
  Status is a coloured word. The progress bar sits under this line, fixed width.
- Line 3: the why, up to 2 lines at 700pt and wider, 3 lines below; cap 240 characters, then "more".
- Line 4: the Now Missions (max 3, as today) then "3 more queued".
- Line 5 (links): `View Missions · Open in chat · Comments 2`. "Comments 0" is not drawn.
- The bare "×" goes. Remove lives in the right-click menu and `CampaignDetailSheet`, confirmed.
- Under 520pt: line 2 drops the theater, line 5 keeps View Missions only (rest in right-click).
- Order: Now, Next, Later; done Campaigns collapsed to a count.

## 7. Mission detail panel

Width 300 (today 278, `:1985`). Order and copy:

1. Header: title (wraps), then `Commandem · #39 · m-8ec6871c` small and selectable.
2. Progress: bar + "6 of 8 tasks done". Hidden when there are no tasks.
3. Note, folded at 600 (unchanged).
4. Actions: **Start…** (primary, prominent; opens the launch preview; help: "Shows what
   will run and what will check it. Nothing starts until you confirm."). Secondary: **Open
   in chat**. Today the prominent button is Work in Chat and Launch is secondary (`:1843-1857`).
5. **Check: <what proves it is done>** (replaces "Gate / MISSING / evidence contract"):
   - none: "Check: none set. Nothing will verify this Mission." Button "Add a check…"
   - draft / needs_review: "Check: <name>. Not reviewed yet." Button "Review check"
   - stale: "Check: <name>. Out of date; the project changed since it was last run." "Run again"
   - preflighted: "Check: <name>. Ready; last run <when>." Link "View"
   - failed: "Check: <name>. Failed <when>." "See why"
   "Passing" is not used for preflighted: a preflight shows the check can run, not that the
   Mission is done. "Passed" is only for a check run against finished work (Review's job).
6. Details (replaces STATUS and PLANNING), each a labelled row, label left, value right:
   - Status: Now / Next / Later / Done
   - Priority: "None", P0 to P5
   - Size: "None", XS to XL
   - Start date, End date, Due date: each its own full-width row with a compact date picker
     and a Clear button. No typed "YYYY-MM-DD" placeholder to clip.
   - Waiting on: one line per dependency, title first, `Project · m-id` small beneath; an
     unfinished one is marked "not done". "Add…" opens a title search over open Missions.
     The `Project@m-id` grammar is accepted on paste and never shown.
   - Unblocks: read-only list by title.
7. Project-only sections (checklist, history, campaign), unchanged.
8. More (one menu button, not six buttons): Comments (count), Rename, Pin, Add to this week,
   Add to Operation preview, Create tracker issue, Move earlier, Move later.
   "Open mission" is removed in project scope (the panel is the Mission).
9. A divider, then **Delete Mission…** alone, destructive style, bottom of the panel.
   Confirm dialog (exists, `:552`): "Delete "<title>"? This removes it from commandem.toml.
   Its 8 tasks and comments go with it." Buttons: Delete, Cancel.

## 8. Minimum size

Main window minimum is 900 wide; the Plan pane then has about 640.

| Pane content width | Behaviour |
|---|---|
| 1,000 and up | scope rail (168) + list + panel (300) |
| 760 to 999 | scope rail collapses to a "Scope" menu in the counts row |
| under 760 | panel leaves the row: selecting a Mission slides the panel over the list with a Back control; the list keeps full width |
| under 620, fleet scope | project column drops from rows (shown in the panel header) |

- No horizontal scroller for the list (`planPaneMinContentWidth` applies only to Board, if kept).
- Counts row uses the existing `ViewThatFits` pattern (`:429`): search collapses to an icon first, then the status counts shorten to `3·4·14`.
- Capacity strips (Resources/Accounts) fold to one "Capacity" disclosure under 1,000.
- Operation footer: one line; the instruction sentence becomes a tooltip.

## 9. Build plan (independently landable)

| Slice | Change | Tests and captures |
|---|---|---|
| S1 Loader + banner | Decode on non-zero exit; carry `source_errors`; quiet footer line; keep the hard error | Unit: payload + exit 1 gives data and no `loadError`; both reads nil still gives the loud banner (the control that must stay red); project scope hides another project's error. Live: 15e without the banner on real data |
| S2 Chrome budget | Merge rows per section 2; drop pulse tiles; one-line Next | Snapshot of the project tab; an assertion on the document's top offset (at or above 236 at 952 height). Live: 15e, 15c |
| S3 Row state + filters | State words, Ready/Blocked/No check filters, blank instead of dash, activity sort in Now | Extend `PlanMissionsListTests` with a table of (deps, readiness) to word, including each losing case; `PlanProjectMissionsTests`. Re-run `PlanMissionsScaleProbeTests` at 1,000 |
| S4 Panel | Copy, Details rows, date pickers, Waiting on by title, More menu, Delete separated | Snapshot per check state (5) and with 0/3 dependencies; test that the confirm names the task count; live 16-default |
| S5 Campaign document | New line layout, no "×" | Snapshot at 420, 700, 1,400 with a 59-character title and a 300-character why; live 15 |
| S6 Breakpoints | Section 8 | Live: 16-min-* at 900 wide; add a real-data min capture of the list |
| S7 Modes | After decision 2: View menu, cut or demote; multi-select in the document | Migration test: a saved `commandem.plan.view` of a removed mode falls back to Missions; Operation selection still reachable |

Must stay documents: the Missions list, the Campaign cards, the Done tail. The panel is short
and shallow and may stay SwiftUI, but its "Waiting on", checklist and history lists must be
capped (10 lines then "N more"). Probe before and after S3 and S5 with the matched-scroll
pattern in `RoadmapDocProbeTests`; validate the scroll-distance match before reading timings.
S7's multi-select must be a text attribute on the line, not a per-row checkbox view.
S2 and S6 change a live pane: run `make soak` three times on a quiet machine.

## 10. Owner decisions (at most three)

1. What "Ready" requires.
   - Unblocked only (recommended): Ready means nothing is in the way; "No check" is shown beside it. Today a check-required Ready would list zero Missions.
   - Unblocked and a reviewed check: stricter and matches Plan's job, but the filter is empty until checks are written.
2. The other view modes.
   - Cut Timeline and Table, demote Board, fold Dependencies into the list (recommended): one list implementation, no mostly-empty screens.
   - Keep all five, fix each: more code to keep correct; Timeline stays near empty.
   - Cut Timeline only: smallest change; Table remains a second list with composed rows.
3. The project tab's top area.
   - Counts row plus a one-line Next (recommended): first Mission near y=222.
   - Counts row only: first Mission near y=194; the suggested next step moves to Overview.
   - Keep the four tiles: no gain; the duplicate vocabulary stays.

## 11. Not verified

- Which commit the captures were taken from; I assumed current main.
- Why the title-bar icons overlap at 900pt (window toolbar code not read).
- The exact cause of the NOW pill overlapping the Campaign id (attachment metrics in the
  document builder); section 6 removes the pill rather than fixing it.
- Whether Home is affected by the same discarded payload (`HomeCommandCenter.swift:1763`
  uses the same loader); not traced.
- The y targets are arithmetic from the capture, not a rendered measurement.
- Kanban card width at minimum (the 80pt figure is from the review, not from code).
- `RoadmapLanes.swift`, `MissionDetailSheet.swift` and `MissionLaunchSheet.swift` were not
  read in full; the Start action assumes the launch sheet opens from the panel as it does today.
- "Step" reads as filled in 1,556 payload rows yet shows dashes in the capture; not reconciled.
- No build, test, snapshot or probe was run. Every performance statement here is a
  requirement to measure, not a result.
