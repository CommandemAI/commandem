# Proposal 04: one home for runs, and one name per screen

Draft only; nothing in the repo was changed. Paths are under
`menubar/Sources/CommandemMenuBar/` unless stated. Inventory is from code at main bd9dc2c9a,
captures in /tmp/persona-live (read 2026-11-12), and three read-only CLI reads at ~15:10.
Grades: PROVEN (code line or CLI output read), SUGGESTIVE, UNVERIFIED.

## 1. Inventory: every surface that lists runs

| # | Surface (title on screen) | Code | Reached from | Reads | Actions | Shows that nothing else does |
|---|---|---|---|---|---|---|
| 1 | "Agent runs" work pane | AgentsView, AgentsDialog.swift:60-125; WorkPane.agents SuperPane.swift:85 | palette "Agent runs" CommandemWindow.swift:1118; toolbar "Agents" :3352; sidebar rail; key "agentRuns" KeyBindings.swift:180 | `queue --json` CommandemAgentRuns.swift:112 | Approve all awaiting, Kill all, Clear sentinel (AgentsDialog.swift:84-96); per-run approve x3, kill (:208-231) | context-decision approvals; pipeline strip |
| 2 | "Runner control" work pane | RunnerPanelView, RunnerDialog.swift:5 | palette :1119; toolbar "Runner" :3353; key "runner" | `queue --json` RunnerDialog.swift:274 (raw JSON printed) | Start Runner, Kill All, Approve All, Install launchd (:245-252) | runner flags: auto-execute, workers, budgets |
| 3 | "Run Reports" work pane (called "Run receipts" in palette/toolbar) | ReceiptsView.swift:9; title SuperPane.swift:95; labels CommandemWindow.swift:1156, :3358 | palette, toolbar, key "receipts", `commandem://debrief/` | `queue --receipts --json [--period]` ReceiptsView.swift:289-293 | period picker (:100), Replay hand-off (:272), Debrief | cost/turns, per-agent grouping, Debrief |
| 4 | Fleet window, Overview + Swarms tabs | FleetAreaView FleetArea.swift:93-97; own NSWindow :23 | Tools menu CommandemApp.swift:2371; palette :1137; Home buttons; "fleet", "fleet:swarms" CommandemWindow.swift:4456-4457 | `fleet --json` FleetArea.swift:347; `swarm ls/show/report --json` SwarmsModel.swift:244-258 | per-swarm "Stop all" SwarmLiveView.swift:113; steer/budget/add/kill worker SwarmsModel.swift:273-312 | nodes and surfaces; swarm grouping and verdict report |
| 5 | Monitor > Runs scope | MonitorDialog.swift:392; filter :444 (`source == "runs"`) | toolbar "Agent runs" CommandemWindow.swift:3357; palette "Agent runs (Monitor)" :1130; "monitor:runs", "runMonitor" :4452, :4475 | `observe --json` CommandemMonitor.swift:555 | retry with account MonitorDialog.swift:894 | cause/freshness inspector; retry on another account |
| 6 | Sidebar rail "Agents" panel, headed "Agent runs" | SidebarAgentRunsPanel SidebarActivity.swift:183-206 | rail icon; opens #1 (CommandemWindow.swift:3650) | `queue --json` (shared ListState, SidebarActivity.swift:187) | open #1 | nothing unique |
| 7 | Home "Working now" card | HomeWorkingNowCard HomeVitals.swift:514-550 | Home | queue runs + live chats | "Fleet...", "Stop all" (:547-550) | the only list mixing runs with working chats |
| 8 | Home classic "Fleet" section | HomeCommandCenter.swift:1382-1406 | Home | `queue --json` :1638, `queue --receipts --json` :1817 | "Fleet...", "Stop all" (:1406), per-run kill (:1823) | UNVERIFIED whether it renders beside #7 in the current Home layout |
| 9 | "Agent Runs" RunMonitorView | RunMonitorDialog.swift:8-38 | NOWHERE: no `RunMonitorView(` call in Sources or Tests (grep); "runMonitor" now opens Monitor (:4475) | `queue --json`, `queue --timeline --json` (:127-140) | Stop all (:38), per-run kill | the receipt-joined timeline document. Dead code. |
| 10 | Usage "Runs" tile | UsageTokens.swift:608-623 | Usage pane | receipts in the Usage period | none | none |
| 11 | "Review & Merge" | BranchReviewView BranchReviewDialog.swift:10 | palette :1129, toolbar :3356 | `queue --receipts --json` :313 + git | Review, Diff, Merge, Discard | the only place a run's branch is merged |

Eleven surfaces, not five. Seven of them shell `queue --json` or `queue --receipts --json` independently.

### Why the counts disagree (reproduced, read-only)
- `queue --json`: 19 runs, all finished (11 failed, 6 done, 2 killed), dated 11-04 to 11-12. This is the "19" in Agent runs and Monitor. Its only bound is a 200-run cap (internal/agents/runs.go:697), not a time window. PROVEN.
- `queue --receipts --period 7d --json`: 14. This is Usage's "14" (and Run Reports' default period, ReceiptsView.swift:32). PROVEN.
- `queue --receipts --json` with no period: 20, the 20 most recent (ReceiptsView.swift:434). Used by Home and Agent branches. PROVEN.
- `inbox --next --json --no-prs`: 10 rows (8 stalled, 2 check), ZERO run rows, while Monitor's header shows "10 Failed" and the queue holds 11 failed. The inbox default lookback is 48h (cmd/commandem/inbox.go:583-589). SUGGESTIVE that the cutoff explains it; I did not trace gatherInbox per kind.
- Monitor "10 Failed" (capture, 12:42) vs 11 failed in the queue (15:10): UNVERIFIED whether that is drift over the afternoon or a different rule.
- Net: three true numbers (19 kept, 14 in 7 days, 20 newest), none labelled, and "needs you" uses a fourth window (48h).

### Kill controls (PROVEN, all run `kill --all` except the swarm one)
"Kill all" AgentsDialog.swift:88-90; "Kill All" RunnerDialog.swift:246, :313; "Stop all" HomeVitals.swift:550, HomeCommandCenter.swift:1406, RunMonitorDialog.swift:38 (dead); "Stop all" SwarmLiveView.swift:113 is a DIFFERENT action (`swarm stop <ref>`, SwarmsModel.swift:273) under the same words. "Approve all" also exists twice (AgentsDialog.swift:84, RunnerDialog.swift:249).

## 2. Inventory: colliding names

| Word | Where it appears | Cite |
|---|---|---|
| Activity | work pane "Activity timeline" (palette "Activity log", toolbar "All activity", Tools menu "Activity") | SuperPane.swift:84; CommandemWindow.swift:1153, :3350; CommandemApp.swift:2372; reads `activity --json` CommandemActivity.swift:60 |
| | work pane titled "Activity" (enum `insights`; palette/toolbar "Activity chart"; Tools menu "Insights...") | SuperPane.swift:94; CommandemWindow.swift:1152, :3345; CommandemApp.swift:2377; reads `time --json` Insights.swift:22 |
| | Home section "Activity" (same feed as the log) | OverviewDialog.swift:125 |
| | project tab raw value "Activity", displayed "Checks" | CommandemWindow.swift:6159, :6187 |
| | sidebar icon rail type `SidebarActivityDestination` (not user-visible) | SidebarActivity.swift:6 |
| Review | project bar button holding News, History, Stats, Matrix | ProjectNavStrip.swift:50, :59 |
| | "Peer review" (PRs awaiting review) | SuperPane.swift:87 |
| | "Review & Merge" (agent branches) | SuperPane.swift:92 |
| | Inbox middle tab "Review" (owner decision 2026-10-29) | NeedsYouView.swift:52-57 |
| | needs-you item kind "Review"; many "Review" buttons | HomeNeedsYou.swift:124 |
| Monitor | global workspace | ProductLanguage.swift:23 |
| | project bar button holding Control, Messages, Checks, Log, Config | ProjectNavStrip.swift:49, :58 |
| Matrix | global workspace (`sessions --graph --all`) | ProductLanguage.swift:22; AllSessionsGraphView.swift:17 |
| | project tab raw "Graph", displayed "Matrix" (`sessions --graph <project>`) | CommandemWindow.swift:6182; SessionGraphView.swift:261 |
| Agent runs | palette entry opens pane #1; toolbar entry with the SAME label opens Monitor > Runs | CommandemWindow.swift:1118 vs :3357 |
| Run Reports / Run receipts | one pane, two names | SuperPane.swift:95 vs CommandemWindow.swift:1156, :3358 |

The project "Review" button's first entry is `.roadmap(.news)` (ProjectNavStrip.swift:59), a sub-tab of the Roadmap tab, which is why it opens on a page headed "Roadmap" (capture live-15g). Section buttons open the LAST entry used (ProjectTabBar.swift:113-114), which is how "Monitor" keeps reopening an unconfigured Log.

## 3. Target structure

### One home: the "Runs" pane
Keep `WorkPane.agents` and its command string "agents"; retitle it "Runs". Three segments inside the pane (state lives in the pane view, so nothing is added to CommandemWindow.body, per the type-check ceiling note at SuperPane.swift:9-13).

1. **Now** (default). Header line: runner state in words ("Runner: not started from this app" / "Running, 1 of 3 workers busy") with a "Runner settings" button. Sections, in order:
   - Waiting on you (N): awaiting approval, awaiting context decision, plus failed/blocked runs inside the needs-you window. N is taken from the same Go list the sidebar and Inbox use (`inbox --next --json` run kinds), so it agrees by construction rather than by a second Swift filter.
   - Running (N), Queued (N).
   - Empty state when all three are zero: one muted line, no brake shown.
2. **Finished**. The existing ReceiptsView content, with its period picker (24h, 7 days default, 30 days, all kept). The heading states the window: "14 finished in the last 7 days (11 failed)". Retries of one task collapse to one row with an outcome trail. Row click: Debrief; Replay and Context stay drill-downs.
3. **Swarms**. The swarm list and live page moved from the Fleet window. Label keeps the CLI's own word (`commandem swarm`).

One brake: "Stop all runs" (`kill --all`), in the Runs header and on Home's Working now card only, same label, shown only when something is running, queued, or the runner is up. "Clear sentinel" becomes "Allow runs again" and appears only while a stop is in force. The per-swarm button becomes "Stop this swarm".

How the others relate:
- Runner control: demoted to a sheet opened from Runs > Now ("Runner settings": auto-execute switch, workers, budgets, Start, Start at login). Its Kill All, Approve All and JSON dump are cut.
- Run Reports: becomes Runs > Finished. Command "receipts" and `commandem://debrief/` open Runs on that segment.
- Fleet window: keeps one job, machines ("Nodes & surfaces"). See decision 2.
- Monitor > Runs: stays a signal filter (cause, freshness, retry on another account) but each run row gets "Open in Runs", and its count is labelled "19 kept".
- Sidebar rail panel and Home Working now: stay as summaries of Runs > Now; both link to it.
- Agent branches (#11): separate job (merging), kept as its own pane, linked from a finished run that left a branch.
- Usage "Runs" tile: keeps its number, gains the window in the label ("Runs, 7 days") and links to Runs > Finished with the same period.

### Rename table
| Now | Proposed | Why |
|---|---|---|
| Agent runs / Agents (pane, toolbar, rail, palette) | Runs | one word for one place; "agent" is implied everywhere in this app |
| toolbar "Agent runs" that opens Monitor (CommandemWindow.swift:3357) | remove; palette entry becomes "Run signals (Monitor)" | same label must not open two screens |
| Runner control | Runner settings (sheet in Runs) | it configures; it should not also brake and approve |
| Run Reports / Run receipts | Finished runs (Runs > Finished) | "receipt" and "report" are our internals; "finished" is what the owner looks for |
| Recent (terminal) | Finished | "terminal" reads as the Terminal tab |
| Kill all / Kill All / Stop all | Stop all runs | one action, one label |
| Clear sentinel | Allow runs again | says what happens |
| swarm "Stop all" | Stop this swarm | different action, so different words |
| Install launchd | Start at login | plain |
| Activity timeline / Activity log / All activity / Activity | Activity log (every entry point) | already the palette's name; matches Home's "Activity" section, which is the same feed |
| "Activity" (insights) / Activity chart / Insights... | Commits and hours | it charts commits and estimated hours per project (capture live-09d-pane-insights); nothing else |
| project bar "Review" | History | it holds sessions, stats and news; none is a review |
| project bar "Monitor" | Status | global Monitor keeps the name; "Health" is taken by "Health in Monitor" and "Checks" by a sub-tab |
| project sub-tab "History" (inside History) | Sessions | avoids History > History; the review notes already call it a session list |
| project sub-tab "Matrix" | Related sessions | global Matrix keeps the branded name; the project one is the same graph for one project |
| Peer review | Pull requests | that is what it lists |
| Review & Merge | Agent branches | names the object; Merge is a button inside |
| Inbox tab "Review" | keep | recent owner decision; once the three above move it is the only "Review" noun left |
| Monitor, Matrix, Fleet (global) | keep | defined once in ProductLanguage.swift |

### Project bar: keep seven buttons; what each opens on
Chat (last chat tab) | Overview | Plan: Missions | Status: Control | History: Sessions | Code: Files | Terminal.
Change: Status and History open on a fixed first entry instead of the last one used (decision 4). News stays as the last entry under History and loses its "Roadmap" summary strip.

### Merged, cut, demoted
- Merged: #1 + #3 + Fleet's Swarms tab into Runs. #6 and #7 read the Runs pane's one loader instead of their own.
- Demoted to detail: Runner control (sheet); Replay, Context, Debrief (already drill-downs); Monitor > Runs (signals view with a link out).
- Cut: RunMonitorView (#9). Lost: the receipt-joined timeline document, which no user can reach today; port it into Finished later if wanted.
- Cut: Runner's raw JSON block. Lost: nothing a user can act on.
- Cut: Runner's Kill All and Approve All. Lost: one click saved when already in Runner; both remain in Runs.
- Cut: the Roadmap strip on project News. Lost: in-flight/queued/at-risk/shipped counts on that page; they remain on Plan.
- Cut: Home classic Fleet section's own "Stop all" if it renders beside Working now (UNVERIFIED, check first).
- Not cut: Commits and hours. Folding it into Usage is tempting but unmeasured; rename only.

## 4. Migration plan (each step lands alone; rename-only first)

Invariants for every step: `WorkPane.command` strings (SuperPane.swift:128-152), `ProjectDetailView.Tab` raw values (CommandemWindow.swift:6157-6168), KeyBindings action ids (KeyBindings.swift:177-200), `commandem://debrief|replay|swarm` links, and "fleet", "fleet:swarms", "runMonitor", "monitor:runs", "receipts", "runner", "agents" must keep working. Extend WorkPaneRoutingTests in each step. Run the focused Swift hook, `make snapshots`, and `make live-snapshots` (the live-09d, live-10c, live-11/12, live-15f/g states).

0. **Guard first.** Add a test that fails when two palette/toolbar/menu entries share a title but open different destinations, or one destination has two titles. Confirm it is RED on today's tree (CommandemWindow.swift:1118 vs :3357; SuperPane.swift:95 vs :1156) before fixing anything.
1. **Work-pane titles and entry labels** (strings only): rows 1-11 of the rename table except the project bar. Snapshot every pane header. Check AgentCopyGuardTests.
2. **Project bar renames.** RISK: saved bar order is stored BY TITLE (`commandem.tabGroupOrder`, ProjectTabBar.swift:16-18), and `retiredTitles` expands one level only (:42-45, :49-58). Add "Review": ["History"], "Monitor": ["Status"], AND repoint the existing old-title rows that currently map to "Monitor"/"Review". Test: a saved order containing "Monitor", "Activity" and "Insights" survives. `tab<RawValue>` shortcuts are untouched because raw values do not change.
3. **Landing rule** for Status and History (after decision 4). Test per section; live-snapshot an unconfigured project to show it no longer lands on the Log error.
4. **One brake.** Shared label and one helper; remove from Runner; hide when nothing to stop; rename the swarm button. Test that every `kill --all` call site goes through the helper (source scan, like RenderStormGuardTests).
5. **Windows on counts** (labels only): "19 kept", "N in 7 days", Monitor's Failed tile gets its window. No data change.
6. **Needs-you agreement** (after decision 5): Runs > Now "Waiting on you" reads the Go list. Test with a fixture where queue and inbox disagree; assert the pane shows the inbox number.
7. **Finished segment.** Host ReceiptsView inside Runs; "receipts" and debrief links open that segment; keep ReplayReturn back-navigation (SuperPane.swift WorkPaneHandoff.replayFrom). Measure idle render rate with RenderWatch (SuperPane.swift recipe step 8) and run `make soak` 3 times on a quiet machine before landing.
8. **Runner settings sheet.** "runner" command opens Runs + the sheet.
9. **Swarms segment** (after decision 2). "fleet:swarms" and `commandem://swarm/` route to it; Fleet window drops the tab.
10. **Deletes:** RunMonitorView, the News roadmap strip, duplicate loaders in #6/#7/#8.

Steps 1-5 change no behaviour and can ship in one build. Steps 6-9 each need their own live capture.

## 5. What this proposal does not establish
- No probe was run; "Runs hosting three segments stays cheap" is a HYPOTHESIS until step 7's RenderWatch and soak numbers exist.
- The 48h explanation for zero run rows in needs-you is suggestive, not traced.
- Fleet, Swarms, Run Reports, Replay and Context were captured only empty, failed, or with fixture data, so their success layouts are unreviewed.
- Whether Home shows both run lists (#7 and #8) at once is unverified.
- The web and iOS clients have their own "Fleet" and "Needs You" screens; their names were not inventoried.

## 6. Owner decisions

1. Where runs live.
```options
One "Runs" pane with Now, Finished, Swarms (recommended: one loader, one count)
Put runs inside Monitor as its Runs scope
Keep the separate panes; rename and cross-link only
```
2. The Fleet window once Swarms moves.
```options
Keep Fleet as a small machines window (recommended: nodes are capacity, not runs)
Leave Fleet as it is; Runs only links to Swarms
Fold nodes into Monitor > Fleet nodes and remove the window
```
3. Project bar names.
```options
Review becomes History, Monitor becomes Status (recommended)
Review becomes History only; project Monitor keeps its name
Keep both names
```
4. What Status and History open on.
```options
Always the first entry: Control, Sessions (recommended: never lands on an empty Log)
Last entry used, as today
Last entry used, unless it has nothing to show
```
5. How long a failed run counts as "waiting on you".
```options
48 hours, and the screen says so (recommended: matches the existing inbox rule, no new state)
Until I open or dismiss it
7 days, same as the Finished default
```
6. Where "Stop all runs" appears.
```options
Runs and Home only (recommended)
Runs only
Everywhere it is today, with one label
```
