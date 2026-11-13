# 16. Plan for agent work (spec; nothing built, nothing edited)

Read at main `f30ffea7f`. Replaces the DIRECTION of spec 13; section 6 lists what 13 keeps.
`M/` = menubar/Sources/CommandemMenuBar/, `C/` = cmd/commandem/, `I/` = internal/.
Grades: PROVEN = line read or command run today; DESIGN = proposal, unbuilt, unmeasured.
"Measured" = one read of this machine's support dir and repo today (n=1 machine, one day).

## 0. Three findings that shape the design (read first)

1. **The Mission->work links exist in code but are almost empty in data.** Measured: live
   receipts 3 (0 with `mission_ref`); today's archive 500 (4 with `mission_ref`, 14 with
   `check_outcome`, 1 `vacuous_verify`); live runs 19 (5 with `mission_ref`); run archive
   228 (0); `session_anchors.jsonl` does not exist; `operations/` is empty; no Operation has
   ever run here. A dossier built only on run links would be blank for ~99% of Missions.
2. **The richest existing link is unparsed: commit messages.** 3,956 commits in 60 days;
   1,222 message lines carry an `m-xxxxxxxx` id. Nothing reads them as Mission evidence.
   The Timeline's "never empty" promise rests on this, not on receipts.
3. **"Done" has no author and no proof on record.** `status = "done"` is a bare string
   (`I/registry/registry.go:259`); the standing directive tells AGENTS to set it. No
   status timestamp, no actor, no owner-review marker exists anywhere (grep: none). All 23
   gate files bound to a Mission read preflight `passed`; spec 13 measured 368 of 386 open
   Missions with no check. So today nearly every Done is "claimed", and the app cannot say by whom.

## 1. Inventory (what exists, PROVEN unless marked)

| Data | Where | In app payload today? |
|---|---|---|
| Mission: id, title, status, note, campaign, due, priority, estimate, planned dates, depends_on, issue, sync_hash/synced_at/baseline, comments[{text,at}], design link | `I/registry/registry.go:253-318` | yes (`roadmap <p> --json`; card subset on `--board`) |
| Task: id, title, done, state (ask/skip), note | `registry.go:415-435` | yes. NO actor, NO run, NO timestamp |
| Design doc + approval: front matter `status: approved` + `approved_hash` IN the doc; convention `docs/design-<N>-*.md` | `I/roadmap/design.go:39-161`; `design_status` none/draft/approved `:185-191` | `roadmap <p> --json` per Mission (`C/roadmap.go:647`); body via `--design N --json` (`:296-306`). NOT on board cards |
| Unapproved-design rule: `--status now` refused unless `--force`, which appends the comment "moved to now with an unapproved design (--force)"; approval refused inside an unattended run | `design.go:298-308`; `C/roadmap.go:315-319` | comment only |
| Check (gate): contract with `mission_ref`; readiness missing/draft/needs_review/preflighted/stale/failed | `I/gatecontract/types.go:133-154`, `validate.go:403-430` | `gate_id`, `gate_readiness` on cards (`I/roadmap/roadmap.go:333-334`) |
| Check binding: exact `mission_ref`, else gate id == Mission id, else a project gate named `default` with no ref | `roadmap.go:674-694` | yes. CAVEAT: the `default` fallback attaches one project gate to every Mission |
| Launch preview: goal, done_means, limits, who, policy, history (runs/passed/failed/unchecked/cost range), launchable, revision | `I/launch/launch.go:86-184`, `history.go:38` | yes (`M/MissionLaunchSheet.swift`) |
| Run -> Mission: `AgentRun.MissionRef`, set by `enqueue/autopilot/orchestrate/conduct --mission` and op lanes | `I/agents/runs.go:301-310`; `C/cobracmd.go:688,864,884,924` | `plan --json` `active_now[]`, `mission_last_run` (`C/plan.go:39-41`, `C/plan_active.go:23-36`) |
| Receipt: mission_ref, agent, role, account, model, actual_model, effort, turns, cost_usd, cumulative_usd, branch, diff_stat, gate result, check_kind/label/outcome, vacuous_verify, graded, posture, title | `I/agents/receipt.go:61-216` | Receipts view; not joined per Mission |
| Run verdict: verified (passed OUTCOME gate only) / unverified / failed / unknown | `I/debrief/verdict.go:19-60` | Overview tiles; `M/MissionDoneEvidence.swift` |
| Debrief per run: asked_for, who, result, gate, changes, cost, mission{changed_during_run, backed_by_gate}, next[] | `I/debrief/debrief.go:49-175` | yes (`M/DebriefView.swift`) |
| `evidence <run>`, `replay <run>` | `C/evidence.go`, `C/replay.go` | CLI only (CARRIED from CLAUDE.md; bodies not read) |
| Operation lane: mission_ref, agent, model, account, frozen gate; LaneVerdict base_failed/branch_passed/eligible/reason; `vacuous_gate` finding | `I/operation/operation.go:227-296`, `gate.go:42`, `I/operationintegrate/gates.go:32-73` | plan sheet only; zero records on disk |
| Chat session -> Mission: `sessiongraph.Anchor`, written only when a turn carries a roadmap ref | `I/sessiongraph/sessiongraph.go:46-54,142`; `I/agents/agentproxy.go:108,119,720` | used by `week`. File absent on disk |
| "Work in Chat": stages a draft with a done-means line; records NOTHING until a turn is sent | `M/MissionChatDraft.swift:6-40` | n/a |
| Inbox item: kind, project, title, ref (run id), action, swarm_id | `I/contract/types.go:138-167` | yes. NO Mission field |
| Activity event: id, kind, project, ts, title, detail, ok, url | `I/activity/activity.go:40-66` | yes. NO Mission field |
| Review findings: `structured_reviews/` (3 files), `audits.jsonl` (13 lines), keyed by HEAD/diff | support dir; `C/review_structured.go:42` | review card. NO Mission field |
| GitHub issue link + sync state | `registry.go:272-317` | yes |
| Soft limit on Now: `wipSoftLimit = 5`, Swift constant, text only | `M/RoadmapPulse.swift:42-45` | Swift-side policy (should be Go) |
| Done-evidence prompt: Swift decodes `agents.json`, `runs_archive.jsonl`, `receipts.jsonl` itself | `M/MissionDoneEvidence.swift:36-60` | business logic in the shell; S4 moves it to Go |

**Links that exist today:** run -> Mission; receipt -> Mission; receipt -> run; op lane ->
Mission; check -> Mission; chat session -> Mission (only once a turn is sent); Mission ->
GitHub issue; Mission -> design doc; Mission -> Mission (depends_on); debrief -> Mission.
**Links that do NOT exist:** task -> the run that did it; task/status change -> who and
when; "owner reviewed this"; inbox item -> Mission (only item -> run -> Mission, two hops);
activity event -> Mission; commit -> Mission (present in text, never parsed); review or
audit finding -> Mission; approval -> Mission; board note / a2a message -> Mission (no field;
free text only, NOT VERIFIED beyond a field grep); Mission status history.

## 2. Work stage: a pure Go function (DESIGN)

`I/roadmap/stage.go`: `func Stage(in StageInput) StageResult`, no I/O. Inputs: status,
design_status + design preference, note/tasks presence, unfinished dependencies and
dependency issues, the Mission's runs (phase), newest receipt verdict (`debrief.Verdict`),
owner-review marker (new, G3), anchored chat session age. First match wins:

| # | `stage` | Rule | `stage_reason` examples |
|---|---|---|---|
| 1 | `done_verified` | status done AND `done_basis` is `check` or `owner` | `check_passed`, `owner_reviewed` |
| 2 | `done_unverified` | status done otherwise | `claimed`, `no_check`, `vacuous_check`, `check_failed_after_done`, `unknown_actor` |
| 3 | `needs_review` | any Mission run awaiting approval or with a plan to approve; OR newest finished run is not reviewed and not superseded by a later run; OR a blocked run with a question; OR an `ask` task is next | `approval`, `plan`, `finished_run`, `question`, `check_failed` |
| 4 | `working` | a Mission run is queued/planning/executing, or an op lane is live; weak form: an anchored chat turn within the focus window | `run`, `lane`, `chat` |
| 5 | `blocked` | an unfinished dependency or a dependency issue | `dependency`, `dependency_issue` |
| 6 | `needs_spec` | no spec: design_status none AND (note empty OR no tasks); or preference `approve` and design not approved | `no_spec`, `design_draft` |
| 7 | `ready` | everything else | `ready`; plus `check: none/unreviewed/stale/ready` beside it |

`done_basis`: `check` (newest receipt verdict `verified`: a passed outcome gate bound to
THIS Mission by ref or id, never the `default` fallback) > `owner` (review marker newer
than the newest run) > `claim` (an agent run or agent-authored status change, no proof) >
`unknown` (no record; every Mission done before G3 lands).

Precedence rationale: live facts outrank planned facts (an agent working a blocked Mission
is `working`, with the dependency shown as an issue); the owner's queue outranks agent
motion (one run finished + one running = `needs_review`).

**Stage vs status.** Status stays, owner-set, unchanged on disk: it says WHEN (now / next /
later) or that the owner calls it done. Stage says WHERE IT IS and is never stored. Status
is an input to stage only through `done`. Disagreements are shown, not corrected:
`stage_drift` = `working_outside_now` (run live, status next/later), `now_without_spec`,
`done_with_live_run`, `open_but_verified` (check passed, status not done: offer "Mark done").
JSON, additive on `MissionCard` and `MissionView`: `stage`, `stage_reason`, `stage_drift`
(omitempty), `done_basis` (omitempty unless done). Closed vocab goes in `contract/vocab.json`.

## 3. The Mission page (dossier) (DESIGN)

One read: `commandem roadmap <project> --dossier <m-id> --json`, key `dossier` (mode flag on
the existing verb; no new verb). One document: a `DossierDoc` builder producing one
attributed string in one `NSTextView`, the `DebriefDoc`/`openDocText` pattern. Actions are
link runs. Editing splices ONE live editor in position for the tapped section (the roadmap
selected-row precedent); the rest stays text. The page replaces the 300pt panel when a
Mission is opened; the panel remains the quick peek on selection.

Header: title (editable), `Project · #39 · m-id`, stage word + reason, status (menu),
campaign, ONE primary action (section 5), secondary actions in a More menu.

| Section | Contents | Source | Empty state | Cap |
|---|---|---|---|---|
| Spec | design doc body; approval state + date; done-means (the check's claims, or "nothing will check this"); "Written by" | design.go; launch `done_means`; author NEW (G3) | "No spec. An agent would get only the title." + Write spec | body 48 KB line-boundary slice (`design_truncated` exists) |
| Tasks | state glyph, title, note; "by <agent> in run r-…" or "by you" or blank; verified/claimed word | registry + NEW task provenance (G3) | "No tasks." + Add task | 30 rows, then "N more" |
| Work | Now: agent, model, account, run or tab, where (local/Outpost), since. Past runs: outcome word, verdict, cost, turns, branch + diffstat, Debrief link. Chat sessions anchored | runs, receipts, anchors (G2) | "No agent has worked this." + Hand to an agent | 10 runs, 5 sessions |
| Issues | failed checks; vacuous-check runs; blocked runs + question; approvals waiting; `ask` tasks; unfinished dependencies; design draft under `approve`; GitHub issue sync conflict | G2 join (item -> run -> Mission) | "Nothing open." (one line, not hidden) | 10 |
| Evidence | check results over time (run, when, passed/failed/vacuous, by which check revision); receipts; totals: runs, turns, cost "$4.10 reported in 2 of 3 runs" | receipts, LaneVerdicts | "No check has ever run against this Mission." | 20 |
| Notes | note (fold 600), comments thread, GitHub issue link + last sync | registry | "No notes." | 10 comments |
| History | status changes, task ticks, approvals, commits naming the id | G3 + G5 | "No recorded history before <G3 ship date>." | 40 events |

Editable in place: title, status, note, tasks (add/tick/state/note), due/priority/size,
dependencies, comments. NOT editable: anything under Work, Issues, Evidence, History.
A task ticked from the page records actor `owner`.

Wireframe (a): spec, three tasks, two runs, one question.
```
Add stage word to roadmap JSON                              [ Review run r-8841 ]  More v
Commandem · #412 · m-3fa91c20 · Campaign: Plan for agent work
NEEDS YOUR REVIEW: a run finished and passed its check        Status: Now v

SPEC   approved 11 Nov by you · docs/design-412-stage-word.md · Open
  Trigger: the list cannot say where a Mission is ...                 (48 KB cap, "more")
  Done means: check "m-3fa91c20" · 2 claims · reviewed · last preflight 11 Nov
    1. roadmap --json carries stage for every Mission
    2. TestStagePrecedence passes

TASKS  2 of 3 done
  [x] Stage function with precedence table   by claude/sonnet in r-8841 · verified by check
  [x] Wire field into MissionCard            by claude/sonnet in r-8841 · claimed
  [?] Decide: stage on web payload too?      waiting on you (ask)

WORK   2 runs · 31 turns · $4.10 reported (2 of 2 runs)
  Now: nobody
  r-8841  12 Nov 14:02  claude sonnet · work acct · local · 19 turns · $2.85
          Finished · check PASSED (outcome check) · agent/…-8841 +212 -18 · Debrief · Diff
  r-8790  12 Nov 11:40  claude sonnet · work acct · local · 12 turns · $1.25
          Finished · check FAILED: claim 2 · Debrief

ISSUES 2 open
  Question from r-8841: "Should stage ship on the web payload too?"      Answer
  Task 2 is ticked but no check covers it                                Add to check

EVIDENCE
  12 Nov 14:20  check passed   r-8841  rev 9c1e   base failed / branch passed
  12 Nov 11:58  check failed   r-8790  rev 9c1e   claim 2
NOTES  1 comment · GitHub #2291 synced 12 Nov        HISTORY  7 events · Show
```
Wireframe (b): title only.
```
Tidy the sync menu                                          [ Write spec ]  More v
Commandem · #977 · m-77b0e2aa
NEEDS A SPEC: no description, no tasks, no check             Status: Later v

SPEC      No spec. An agent would get only the title.        Write spec · Draft with an agent
TASKS     No tasks.                                          Add task
WORK      No agent has worked this.
ISSUES    Nothing open.
EVIDENCE  No check is set. Nothing will verify this Mission. Add a check
NOTES     No notes.
```
Every section header always draws (six fixed lines) so an empty Mission reads as a
checklist of what is missing, not as a blank page.

## 4. The five views (DESIGN)

All read the same payload; stage and rollups come from Go. Fleet about 1,600; Commandem 1,005.

**List, by stage** (default). Question: what needs me, what can I hand off. Groups in
order: Needs your review, Blocked, Agent working, Ready to hand off, Needs a spec, Done
unverified (count line + Show), Done verified (count line + Show). Inside a group: status
Now > Next > Later, then last activity. Row: status word, tasks `2/3`, state words, agent
(when working), title. At 124 Now: the status counts row still filters; a group over 40
rows shows 40 + "84 more in Ready" (expand in place). Stays `PlanMissionsDocView`, one document.
```
3 Now · 4 Next · 14 Later · 45 Done      [search] Sort v  View v
Next: Review run r-8841 on "Add stage word to roadmap JSON"

NEEDS YOUR REVIEW  2
  Now   2/3  check passed · 1 question    Add stage word to roadmap JSON
  Now   0/4  plan waiting                 Split PlanMissionsDocument
BLOCKED  1
  Next       waiting on 1                 Timeline from receipts
AGENT WORKING  1
  Now   1/5  claude sonnet · 14 min       Banner: decode on non-zero exit
READY TO HAND OFF  38
  Now   0/2  No check                     Campaign card line layout
  ... 37 more
NEEDS A SPEC  171 · Show
DONE, UNVERIFIED  780 · Show      DONE, VERIFIED  7 · Show
```
**Board.** Question: where is work piling up. Columns = stages (5 open stages; the two
Done stages are counts under the board, never columns). Drag changes STATUS only where a
drop means one (into Done = "Mark done", with the grading prompt); stage columns are
otherwise not drop targets, since stage is derived. Each column: count, 30 cards, "N more
in list". Card: title, status word, agent, one state word. Column header shows a cap line
only for Needs your review ("12 waiting on you") and for Now if decision 1 sets a limit.

**Timeline.** Question: what actually happened. X-axis = real time, default last 14 days,
day columns; zoom 24 h / 14 d / 90 d (90 d buckets by week). Rows = Missions with at least
one event in the window, newest activity first, capped 60 + "N more". Marks: run (bar from
start to end, coloured by verdict), check result, commit naming the id, merge, status
change, approval. Dense cells collapse to a count ("9 commits") that opens a list. Events
with no Mission link (measured: most receipts) go in a bottom "Not linked to a Mission"
row per project, so the view is never empty and the gap is visible, not hidden. Planned
dates (11 Missions) draw as a faint outline behind actuals; they no longer define the view.
```
Timeline · last 14 days · Commandem                        24h | 14d | 90d
                         30  31   1   2   3 ... 10  11  12
Add stage word (#412)     .   .   .   .   .      c  ==x ==v  3c     r-8790 failed, r-8841 passed
Banner decode (#409)      .   .   .   .   .      .   .  ==>         running 14 min
Campaign cards (#398)     .   2c  .   .   5c     .   D  .           D = marked done (claimed)
Not linked to a Mission   14c 9c  22c 3r  ...    31c 18c 12c 2r
legend: == run  x failed  v check passed  > running  c commit  r run  D done
```
**Dependencies.** Question: what is stopping agents now. Not a graph of everything: only
chains that end in a `blocked` Mission or contain a dependency issue. Each chain is one
text line set, root cause first: `Blocked: Timeline from receipts <- waiting on: Activity
by Mission (agent working, claude) <- waiting on: Mission event store (ready, no check)`.
Sort: chains blocking the most Missions first. Measured 59 Missions with dependencies, so
this is short; the empty state says "Nothing is blocked by another Mission."

**Table.** Question: who did what, and is it proven. Columns: Mission, Stage, Agent (last),
Runs, Turns, Cost, Check (last result), Done basis, Last activity. Default: open Missions
plus Done in the last 14 days; sort Last activity. A blank cell is blank. One document with
tab stops (not composed rows); 200 rows then "Show more". Footer: totals for the scope and
"cost reported in N of M runs".

## 5. Accountability rules (DESIGN)

- Every Done, everywhere a Mission appears (list, board, table, Campaign card, Home, week,
  digest), carries one of: `Done · verified by check`, `Done · reviewed by you`,
  `Done · claimed by <agent>`, `Done · no record`. No bare "Done". Campaign progress reads
  "6 of 10 done (2 verified)".
- Tasks: `[x]` plus a trailing word. `verified by check` only when a passed outcome check
  names the task (claim text carries the task id); else `claimed` (agent ticked) or
  `by you`. Pre-G3 ticks show no word.
- Completion against a missing or vacuous check: the run row reads "Finished · NOT CHECKED
  (no check set)" or "Finished · check is vacuous: it passes on the unchanged project"; the
  Mission lands in Needs your review with reason `vacuous_check`, never in Done verified.
  Sources: `receipt.vacuous_verify`, `check_kind = none`, LaneVerdict `vacuous_gate`,
  debrief gate state `vacuous`. A passing plain verify command is "passed its command (not
  an outcome check)", per `verdict.go`.
- A check attached only through the project `default` fallback never grades a Mission.
- Cost and turns: sums over receipts with this `mission_ref`, always with coverage ("in 2
  of 3 runs"); subscription runs report no cost, so the total is a floor, labelled so.
- Who: agent, model (and `actual_model` when it differs), effort, account, role, persona
  where the run carried one, Outpost or local, posture. All already on the receipt except persona.
- Only the owner can set `reviewed by you` (same class as `--approve-design`: refused in
  an unattended run).

## 6. Starting work, and the loop (DESIGN)

| Stage | Primary action | What it does |
|---|---|---|
| Needs a spec | Write spec | scaffolds the design doc (`design.go:285`), opens it in the editor |
| Ready, no check | Add check | exports the unreviewed skeleton, opens review. "Hand to an agent" stays available, labelled "unchecked" |
| Ready | Hand to an agent | the existing launch preview; nothing runs until confirmed |
| Agent working | Open in Bridge | Bridge focused on the run |
| Needs your review | Review | Review focused on the newest run; Answer for a question; Approve for a plan |
| Done, unverified | Review or Add check | grade it; never silently promoted |
| Done, verified | Reopen | status back to Now, recorded in History |
| Blocked | Open what blocks it | the first unfinished dependency's page |

Loop: Plan (page) -> Hand to an agent -> Bridge shows the run with a "Mission" link back ->
on finish the Mission enters Needs your review -> Review shows verdict + diff with
"Mission" and "Spec" links -> Accept writes the owner-review marker and offers Mark done;
Send back queues a retry with the note. Each screen's header carries the other two as links.

## 7. Kept from spec 13

- **Banner fix:** decode stdout on a non-zero exit, use `source_errors` (`M/CommandemRoadmapBoard.swift:746-749`); loud banner only when neither read produced data. Slice 1.
- **Chrome budget:** one counts-and-controls row plus a one-line Next; first row at or above y=236. Pulse tiles and the second vocabulary go.
- **Plain labels:** Now/Next/Later/Done; "check", never "gate"; "Waiting on", never `Project@m-id`; a missing value is blank.
- **Small window:** scope rail to a menu under 1,000; panel slides over the list under 760; no horizontal scroller.
- **Campaign cards:** five-line document layout, no pill, no bare "x"; gains "(N verified)".
- **Superseded:** 13's section 5 (cutting modes), the status-grouped order, the 300pt panel as the only Mission surface.

## 8. Go work items

| # | Item | State | Tests (red first) |
|---|---|---|---|
| G1 | `Stage()` + `stage`, `stage_reason`, `stage_drift`, `done_basis` on cards and views | new; all inputs exist except review marker | table test, one row per rule AND per losing case; control: a passed plain verify must NOT yield `done_verified`; a `default`-fallback gate must not grade; vocab fixture test both sides |
| G2 | Per-Mission work rollup: runs, live run, last verdict, turns, cost + coverage, needs-you count, issue list (inbox item -> run -> Mission) | exists, not exposed (join done ad hoc in `week.go:204-247`, `plan_active.go`) | golden over a fixture store incl. archived receipts; legacy `#n` refs; a receipt with no ref lands in "not linked", never dropped |
| G3 | `mission_events.jsonl`: append at the roadmap write seam: status change, task tick, design approval, owner review; fields ts, project, mission id, task id, from, to, actor (owner / agent / unknown), run id, session | new. Needs a run-id env var for children (none exists; only `COMMANDEM_AGENT_RUN=1`) | write-seam test per verb path; unattended child cannot write `owner_reviewed`; torn-line tolerant; schema ceiling |
| G4 | `roadmap <p> --dossier <id> --json` assembling registry + design + check + G2 + G3 + anchors | new assembly of existing reads | golden for wireframes (a) and (b); every section reports ok/empty/unknown, never a fabricated empty |
| G5 | Mission id on activity events: receipt events from `mission_ref`; commit events by parsing `m-[0-9a-f]{8}` in the message; `activity --mission <id>` | new (field), data exists | precision test on a labelled sample of real commit messages before trusting it; unlinked events kept |
| G6 | Now limit as a Go preference replacing the Swift constant | exists in Swift only (`RoadmapPulse.swift:42`) | prefs round-trip; absent = no limit shown |
| G7 | Move done-evidence lookup out of Swift | exists in Swift (`MissionDoneEvidence.swift:36`) | Swift decodes G2 instead; old test ported |

Cost note: G1/G2 run inside `--board --json`, already 3.1 MB. Requirement: measure the
board read before and after; budget +10% time. Not measured.

## 9. Build slices (each landable alone)

| Slice | Change | Tests / captures / probes | Owner sees |
|---|---|---|---|
| S1 Banner | 13's S1 unchanged | unit: exit 1 + valid payload = data, no error; both nil = loud banner (must stay red) | banner gone on every project tab |
| S2 Stage in Go | G1 + G6, payload only | G1 tests; `roadmap --json` golden | nothing yet (`stage` in JSON) |
| S3 List by stage | group headers, state words, 40-row group cap, chrome budget | extend `PlanMissionsListTests`; `PlanMissionsScaleProbeTests` at 1,000 matched-scroll before/after; snapshot; live 15e; soak x3 | the list answers "what needs me" |
| S4 Mission page, read-only | G2, G4, G7; `DossierDoc` | builder tests for (a), (b), and a 48 KB spec + 200 tasks + 60 runs (caps hold); matched-scroll probe vs the current panel+sheet; snapshot both wireframes; live capture | open a Mission, see spec, runs, cost, issues |
| S5 Provenance | G3 + run-id env; task and Done words | G3 tests; snapshot of the three task words | "claimed" vs "verified" vs "by you" appears for new work |
| S6 Actions | primary action per stage; Bridge/Review links; Accept marker | action-per-stage table test; self-gate test; live capture per stage | one button per Mission that is always the right next step |
| S7 Table | accountability columns, one document | probe at 1,005 rows; snapshot | who/cost/proof at a glance |
| S8 Timeline | G5 + view | precision gate (G5); density test (cell > 3 marks collapses); snapshot at 24h/14d/90d; live on real data | what happened this fortnight |
| S9 Board, Dependencies | stage columns; blocking chains | cap tests; empty-state snapshots | pipeline and blockers |

S6's Bridge/Review links depend on spec 10's screens existing; until then they open the
run in the Agents window and the Debrief.

## 10. Owner decisions

1. A limit on Missions in Now.
   - Show a limit you set, never enforce (recommended): the Now header reads "124 of 10"; nothing is refused. Agents make capacity cheap; the limit is about your attention.
   - Enforce it: moving an eleventh Mission to Now is refused unless forced. Stops the 124 from recurring; agents following the roadmap directive will hit the wall.
   - No limit: Now stays a label; stage carries the real signal.
2. How much the Mission page shows by default.
   - All six headers, bodies capped (recommended): Spec first 12 lines, 5 tasks, 3 runs, all open issues; History closed. Empty sections stay as one line.
   - Stage-led: only the section the stage points at is open; the rest are one-line summaries. Shorter, more clicking.
   - Everything open: nothing behind disclosure except the caps. Longest page.
3. What counts as "has a spec".
   - A design doc, or a note plus at least one task (recommended): about what an agent needs. Most of today's open Missions will read "Needs a spec"; that is the true state.
   - A design doc only: stricter; almost everything reads "Needs a spec".
   - Any note: lenient; "Ready" will include one-line Missions.
4. Who may mark a Mission Done.
   - Agents may, shown as "claimed" until a check passes or you review (recommended): keeps the roadmap directive working; nothing looks proven that is not.
   - Agents may only propose: an agent's Done becomes "Needs your review". Cleanest; adds a review per Mission (780+ if applied to history; apply forward only).
   - No change: Done stays a bare word.

## 11. Not verified

- No build, test, snapshot, probe or soak was run. Every performance statement is a requirement; the 229x/40x figures are earlier project measurements, not re-run.
- Counts are one machine, one day. Receipts were archived today 12:19; whether every reader includes `receipts.jsonl.archive-*` was not traced (a glob exists at `receipt.go:317`).
- Why `session_anchors.jsonl` is absent, and whether desktop chat turns send a roadmap ref at all.
- 1,222 counts message LINES naming an id, not commits; precision of "names the id => belongs to the Mission" is unmeasured (G5 gates on it).
- `evidence`, `replay`, board notes, a2a, approvals: field grep only; "no Mission link" there is SUGGESTIVE.
- Actor attribution: whether chat children carry a usable marker (`chat.go:486`); the run-id env var is strippable, so it is best-effort like `COMMANDEM_AGENT_RUN`.
- Whether an unattended run can set `status done` via `roadmap --set` ungated (decision 4 assumes yes); whether persona is on the receipt.
- Spec 10's Bridge and Review are unbuilt on main; section 6's links assume them.
- Spec 13's line numbers re-checked only for the banner loader; the rest CARRIED.
- `M/RoadmapBoardView.swift`, `RoadmapView.swift`, `RoadmapLanes.swift`, `MissionDetailSheet.swift` and the existing Timeline/Dependencies view code were not read; re-pointing cost is unknown.
