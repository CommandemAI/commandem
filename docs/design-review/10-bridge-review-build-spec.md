# Spec 10: Bridge and Review (build-ready)

Draft; the repo was not edited. Merges 04/05/06 under the owner's 2026-11-12 decisions. Read at main
f30ffea7f. Paths: `M/` = menubar/Sources/CommandemMenuBar/, `C/` = cmd/commandem/. Grades: PROVEN = I
read the line at f30ffea7f; CARRIED = cited by 04-06, not re-read; HYPOTHESIS = unmeasured.
No build, test, probe, soak or CLI command was run for this spec.

## 0. Findings that change the plan (read first)
1. **The groundwork is not on a branch. It is uncommitted.** `agent/codex-idle-tab-delivery` tip
   859d7ddef contains docs and LiveSnapshot changes only (`git diff --stat main...`: 9 files, none in
   observe/agents). The regrade, `origin_signal` and `needs_action` are 22 modified + 3 untracked files in
   the worktree `$HOME/Code/worktrees/commandem-codex-idle-tab-delivery` (PROVEN, `git status`).
   One `git clean` or a workbench prune loses them. Slice 1 is "commit it".
2. **No `team` CLI verb exists** (grep of C/cobracmd.go; only Linear's `team` JSON key). "CLI verbs keep
   working" is vacuous for `team`. The only "Team" UI strings on main are two Agent Builder labels.
3. **Tiering is attention policy and must be Go**, not the Swift `plan()` 06 proposed. CLAUDE.md: no
   attention policy Swift-side. Go emits `tier`; Swift only orders sections. Web and iOS get it free.
4. **Merging a run's branch is raw `git` in Swift today** (M/BranchReviewDialog.swift:364, :380, :403).
   `workbench land` does not apply: it lands `agent/<name>` workbenches (C/workbench.go:74), not a run's
   worktree branch. Review needs a Go verb or it inherits Swift-owned merge logic.
5. **"Log" collides.** Project tab `log = "Log"` (M/CommandemWindow.swift:6175) is the run_command tail.
   Renaming the activity feed to "Log" makes two Logs. Owner question 5.
6. **Renaming a screen before its content exists is a lie on screen.** "Renames first" is applied to
   vocabulary (Squadron, Outpost, Crew, Log, brake labels). The titles "Bridge" and "Review" land WITH
   their screens (slices 5, 6, 8), not before.
7. Web and iOS call the run QUEUE "Fleet" (web/src/components/NavTabs.tsx:13, ios/Sources/CommandemApp.swift:382).
   Under "Fleet = everything you command" those are wrong and become "Bridge".

## 1. Rename map
Where names are defined once: M/ProductLanguage.swift:6-54 (`ProductWorkspace`); work-pane titles
M/SuperPane.swift:79-102; project sections M/ProjectNavStrip.swift:43-58; palette
M/CommandemWindow.swift:1110-1154; toolbar menu :3359-3372; key titles M/KeyBindings.swift:175-204; Tools
menu M/CommandemApp.swift:2368-2379. Add `ProductWorkspace.bridge` ("Bridge", "What is waiting, broken,
running and queued") and `.review` ("Review", "Finished work to merge, reject or debrief"); change
`.monitor` title; delete `.fleet` in slice 9. Every row is PROVEN at the cited line.

| R | Old | New | Where | Slice |
|---|---|---|---|---|
| R01 | Monitor (workspace title) | All signals | ProductLanguage.swift:23 (feeds SuperPane.swift:82, :245; KeyBindings.swift:190; CommandemApp.swift:2369) | 5 |
| R02 | "Health, activity, and recovery" | "Every signal, unfiltered" | ProductLanguage.swift:35 | 5 |
| R03 | Fleet (workspace) + explanation | removed | ProductLanguage.swift:27, :39 | 9 |
| R04 | Agent runs | Bridge | SuperPane.swift:85 | 5 |
| R05 | Runner control | Runner settings (sheet) | SuperPane.swift:89 | 10 |
| R06 | Run Reports | Review | SuperPane.swift:96, :244 | 6 |
| R07 | Review & Merge | Review | SuperPane.swift:91 | 6 |
| R08 | Peer review | Review | SuperPane.swift:86 | 6 |
| R09 | Activity timeline | Log | SuperPane.swift:84 | 2 |
| R10 | Peer review workspace | Review: pull requests | CommandemWindow.swift:1110; KeyBindings.swift:177 | 6 |
| R11 | Agent runs (palette) | Bridge | CommandemWindow.swift:1116; KeyBindings.swift:180 | 5 |
| R12 | Runner control (palette) | Runner settings | CommandemWindow.swift:1117; KeyBindings.swift:181 | 10 |
| R13 | Agent runs (Monitor) | Run signals | CommandemWindow.swift:1128 | 5 |
| R14 | Fleet (nodes, swarms) | Outposts (Settings) | CommandemWindow.swift:1135; KeyBindings.swift:193 | 9 |
| R15 | Activity log | Log | CommandemWindow.swift:1151; KeyBindings.swift:197 | 2 |
| R16 | Run receipts | Review: decided | CommandemWindow.swift:1154; KeyBindings.swift:200 | 6 |
| R17 | All activity | Log | CommandemWindow.swift:3364 | 2 |
| R18 | Agents (toolbar) | Bridge | CommandemWindow.swift:3366 | 5 |
| R19 | Runner (toolbar) | removed (sheet from Bridge) | CommandemWindow.swift:3367 | 10 |
| R20 | Review & merge (toolbar) | Review | CommandemWindow.swift:3370 | 6 |
| R21 | Agent runs (toolbar, opens Monitor) | removed | CommandemWindow.swift:3371 | 5 |
| R22 | Run receipts (toolbar) | removed | CommandemWindow.swift:3372 | 6 |
| R23 | "...watch the Fleet live" | "...watch the Bridge" | CommandemWindow.swift:3479 | 5 |
| R24 | Review & merge agent branches | Review | KeyBindings.swift:185 | 6 |
| R25 | Agent runs (live monitor) | Run signals | KeyBindings.swift:186 | 5 |
| R26 | Engineering health | Project hygiene | KeyBindings.swift:189 | 5 |
| R27 | Health in Monitor | Project hygiene | CommandemApp.swift:2368 | 5 |
| R28 | Fleet... (Tools menu) | Bridge... | CommandemApp.swift:2372 | 5 |
| R29 | Activity (Tools menu) | Log | CommandemApp.swift:2373 | 2 |
| R30 | Monitor (project bar section) | Bridge | ProjectNavStrip.swift:49 | 8 |
| R31 | Fleet nodes (signal scope) | Outposts | MonitorDialog.swift:408 | 2 |
| R32 | Fleet nodes (Home chips) | Outposts | HomeFleetNodes.swift:63 | 2 |
| R33 | Fleet (Home classic section) | Bridge | HomeCommandCenter.swift:1386 | 5 |
| R34 | Fleet (Home widget title; id "fleet" stays) | Bridge | HomeWidget.swift:37 | 5 |
| R35 | Fleet... (Working now) | Bridge... | HomeVitals.swift:547 | 5 |
| R36 | +N more in Fleet | +N more on Bridge | HomeVitals.swift:563 | 5 |
| R37 | Stop all | Stop all runs | HomeVitals.swift:550 | 2 |
| R38 | Stop all | Stop all runs | HomeCommandCenter.swift:1406 | 2 |
| R39 | Kill all | Stop all runs | AgentsDialog.swift:90 | 2 |
| R40 | Clear sentinel | Allow runs again | AgentsDialog.swift:96 | 2 |
| R41 | Kill All | removed | RunnerDialog.swift:246 | 2 |
| R42 | Approve All | removed | RunnerDialog.swift:249 | 2 |
| R43 | Install launchd | Start at login | RunnerDialog.swift:252 | 2 |
| R44 | Stop all (one swarm) | Stop this squadron | SwarmLiveView.swift:113 | 2 |
| R45 | Swarm stop requested | Squadron stop requested | SwarmLiveView.swift:181 | 2 |
| R46-49 | "swarm" in four help/caption strings | squadron | SwarmLiveView.swift:115, :135, :142, :371 | 2 |
| R50 | Swarms (tab) | Squadrons | FleetArea.swift:95 | 2 |
| R51 | Active swarms | Squadrons under way | FleetArea.swift:207 | 2 |
| R52 | "No swarm has a worker executing..." | "No squadron is running." | FleetArea.swift:211 | 2 |
| R53 | Nodes & surfaces | Outposts | FleetArea.swift:241 | 2 |
| R54 | "No fleet nodes or Managed Agents surfaces registered..." | "No Outposts. Runs execute on This Mac." | FleetArea.swift:245-246 | 2 |
| R55-56 | Fleet unavailable: ... | Outposts unavailable: ... | FleetArea.swift:352, :354 | 2 |
| R57 | Dispatch N fleet worker(s)? | Launch a squadron of N? | HomeCommandCenter.swift:220 | 2 |
| R58-59 | Dispatch fleet (N) | Launch squadron (N) | HomeCommandCenter.swift:222, :343 | 2 |
| R60 | Plan fleet | Plan squadron | HomeCommandCenter.swift:311 | 2 |
| R61 | fleet in flight | squadron under way | HomeCommandCenter.swift:341 | 2 |
| R62-63 | Fleet dispatched... watch the fleet feed | Squadron launched... watch the Bridge | HomeCommandCenter.swift:543, :546 | 2 |
| R64 | "...to dispatch a fleet." | "...to launch a squadron." | HomeCommandCenter.swift:1412 | 2 |
| R65 | N fleet run(s) in flight | N run(s) under way | ProgressWatch.swift:128 | 2 |
| R66 | Fleet runs (notification pref) | Outpost runs | NotificationPreferences.swift:224 | 2 |
| R67 | FLEET (notification tag) | OUTPOST | NotificationCenterView.swift:1388 | 2 |
| R68 | Agents (sidebar rail) | Bridge | SidebarActivity.swift:17 | 5 |
| R69 | Agent runs (rail panel heading) | Bridge | SidebarActivity.swift:206 | 5 |
| R70 | Team personas | Crew personas | AgentBuilderGallery.swift:35 | 2 |
| R71 | Team role: none | Crew role: none | AgentBuilderEditorView.swift:72 | 2 |
| R72 | Activity (Home section) | Log | OverviewDialog.swift:125 | 2 |
| W01 | Fleet (nav tab) | Bridge | web/src/components/NavTabs.tsx:13 | 5 |
| W02 | Fleet (h1) | Bridge | web/src/screens/QueueScreen.tsx:83 | 5 |
| W03-04 | "Review it in Fleet", "start it from Fleet" | "...on Bridge" | web/src/screens/ShareScreen.tsx:55, :69 | 5 |
| W05 | Back to Fleet | Back to Bridge | web/src/screens/SwarmsScreen.tsx:65 | 5 |
| W06 | Swarms (h1) | Squadrons | web/src/screens/SwarmsScreen.tsx:72 | 2 |
| W07 | Back to Swarms | Back to Squadrons | web/src/screens/SwarmDetailScreen.tsx:123 | 2 |
| I01 | Fleet (navigation title) | Bridge | ios/Sources/FleetView.swift:41 | 5 |
| I02 | Fleet dispatched (N worker(s)) | Squadron launched (N) | ios/Sources/FleetView.swift:85 | 2 |
| I03-04 | Fleet (tab title, tab item) | Bridge | ios/Sources/CommandemApp.swift:211, :382 | 5 |
| I05-07 | Fleet (shortcut pad label, hint, gesture text) | Bridge | ios/Sources/MobileGestureShortcutPad.swift:204, :210, :650 | 5 |
| I08 | "Fleet diff review" (demo data) | "Review" | ios/Sources/DemoData.swift:124 | 5 |

Count: **87 numbered labels change** (72 macOS, 7 web, 8 iOS; 6 are removals), at about 95 string sites because nine labels appear twice (palette + key title, or title + explanation). web/dist must be
rebuilt and committed with W01-07 (CLAUDE.md, web/dist exception).

**Deliberately unchanged** (PROVEN): "Fleet terminal" SuperPane.swift:100 and palette :1114 (all
projects = Fleet, the one meaning); "What should the fleet do?" HomeCommandCenter.swift:302; "fleet
orchestrator" MentionSuggestions.swift:45; "fleet-wide kill sentinel" MonitorActions.swift:97; "Fleet"
fallback RemindersWidget.swift:25; iOS "Fleet progress" RoadmapView.swift:21; iOS "Outpost"
ApprovalsView.swift:264; Inbox tab "Review" NeedsYouView.swift:57; "Review inbox" CommandemWindow.swift:1153,
KeyBindings.swift:199; "Review queue" HomeWidget.swift:63; Matrix; Plan; Usage; "Approve all awaiting"
AgentsDialog.swift:84. Project sub-tab display names (CommandemWindow.swift:6198-6204) are untouched by
renames; they move in slice 8.

**Frozen identifiers** (never renamed): `WorkPane.command` strings SuperPane.swift:132-156; window
commands "monitor", "monitor:runs", "monitor:services", "monitor:projects", "health", "fleet",
"fleet:swarms", "runMonitor" CommandemWindow.swift:4465-4473, :4491; KeyBindings action ids :176-204;
`ProjectDetailView.Tab` raw values CommandemWindow.swift:6174-6187; Home widget id "fleet";
prefs `commandem.monitor.scope`, `commandem.sidebarActivity`, `commandem.home.activityOpen`,
`commandem.tabGroupOrder`/`tabHidden` (ProjectTabBar.swift:20-21); deep links `commandem://debrief`
(CommandemApp.swift:1279), `://replay` (:1262), `://usage` (:1272), `://swarm` (SwarmListDoc.swift,
CARRIED); JSON keys; CLI verbs `swarm`, `fleet`, `monitor`, `observe`. No `commandem://fleet` or
`://monitor` link exists (host scan), so none breaks.

**Saved project-bar order (the migration risk).** Order is stored BY TITLE under
`commandem.tabGroupOrder` (ProjectTabBar.swift:16-21). `orderList` expands a retired title ONE level and
never translates a title a current group uses (:52-62). So slice 8 must, in `retiredTitles` (:41-45):
add `"Monitor": ["Bridge"]`; repoint every existing value "Monitor" to "Bridge" (Board, Comms, Messages,
Activity, Actions, More, Manage) and `"Project": ["Overview","Plan","Bridge","Review"]`. "Review" stays a
current title. Test red first: a saved `Chat\nMonitor\nReview\nPlan` and a saved `Project\nActivity`
both keep their relative order with Bridge in Monitor's slot.

## 2. Bridge
One view, `BridgeView(scope: .all | .project(String))`. Global: work pane `.agents` (command "agents"
kept). Project: the bar's middle button (section `.monitor` renamed, ProjectNavStrip.swift:43-58).

### 2.1 Data (all existing reads; nothing new is polled)
| Need | Source | Cite |
|---|---|---|
| signals, tiers, fix links | `observe --json`, already stream-pushed as `model.monitorSnapshot` | CommandemMonitor.swift:559; C/observe.go:212-223 |
| waiting-on-you rows and THE count | `NeedsYouStore` over `inbox --next --json --no-prs` | NeedsYouStore.swift:1-17; NextWaiting.swift:202 |
| run detail (task, live line, node) | `queue --json` via the shared loader | CommandemAgentRuns.swift:112 |
| finished-count line | `queue --receipts --json --period` | ReceiptsView.swift:289 |
| Outposts | `fleet --json` | FleetArea.swift:347; C/fleet.go:194-212 |
Bridge counts nothing itself: "Waiting on you (N)" is `NeedsYouSummary` filtered to run kinds
(`NeedsYouSingleSourceTests` must stay green). `AgentRunJSON` must decode `node` and `origin_signal`
(RunMonitorDialog.swift:232-253 decodes neither; Go has `node` at internal/agents/runs.go:293).

### 2.2 Sections and the ordering function
Go assigns each signal a tier (section 6, G2). Swift is pure presentation:
`BridgePlan.plan(input: BridgeInput, scope: Scope) -> [SectionPlan]`, no clock, no I/O.

`BridgeInput`: needsYou [NeedsYouItem], signals [Signal + tier + fix], runs [AgentRunJSON], finished
(count, failed, withBranch, since), outposts [Outpost], stopInForce Bool, runnerUp Bool.

| # | Section | Rows come from | Form when populated | Absent when |
|---|---|---|---|---|
| 1 | Waiting on you | needs-you items of kind approval, plan, blocked, and failed run inside the window | open | 0 items |
| 2 | Trouble | signals with tier 1 (failing check, site down 3 in a row, quota >=85% or limited, Outpost stale) | open | 0 signals |
| 3 | Running | runs in planning/executing | open | 0 |
| 4 | Queued | runs queued | open | 0 |
| 5 | Squadrons | swarms with a live worker (`fleet --json` `active_swarms`) | open | 0 |
| 6 | To review | one line: "N finished since <t>, F failed, B left a branch" + link to Review | one line | never |
| 7 | Quota | one line per provider with a known window | one line | no known window |
| 8 | Sites | "U of T up, checked <age>" | one line | 0 services |
| 9 | Checks (project scope only) | this project's check results + "Process" line | one line unless failing (then it is in Trouble) | global scope; no check_command |
| 10 | Project hygiene | "P projects have findings" + link to All signals | one line | 0 findings; project scope shows own count |

Ordering: sections are emitted in the table's order, always. Tiers decide FORM and membership, not
position: Waiting (T0) and Trouble (T1) are first by construction, so a down site can never sit under
twenty run rows. (This replaces 06's sort-by-tier, which made position depend on state and is what forced
a no-jump rule in the first place; with a fixed order only row membership changes.) Hygiene is never T0
or T1 and cannot enter Trouble; unknown quota is never coloured.
Within a section: Waiting by inbox urgency desc, then age desc, then id. Trouble by kind rank (site,
check, quota, Outpost), then `observed_at` asc (oldest first), then id. Running by `started_at` asc.
Queued in queue order. Caps: 8 rows per open section, then "N more" (expands in place, state held in the
view, never a pref); task text 120 characters; evidence 200.
Scope `.project(p)`: keep rows whose project == p; drop Quota, Sites of others, Squadrons not touching p,
"Running on"; add Checks. A test asserts no other project's row can appear.

### 2.3 Row models (all `Equatable` over values; closures excluded)
| Row | Fields | Actions (free) | Actions (confirm or spend) |
|---|---|---|---|
| Waiting: plan | id, project, task, age, origin signal summary? | Open, Debrief | **Approve** = `approve --run <id>` (the one spend decision; the click is the confirmation, MonitorActions.swift:86); Stop = `kill --run <id>` (MonitorActions.swift:96) |
| Waiting: context review | same | | `approve --run <id> --context task_only|reviewed_matrix|cancel` (C/cobracmd.go:658) |
| Waiting: tool approval | id, project, tool, pattern | | Allow / Deny = `approve-tool <id> --allow|--deny` (C/cobracmd.go:665-672) |
| Waiting: failed run (48h) | id, project, task, reason, age | Debrief = `debrief <id> --json` (DebriefView.swift:244) | Retry = `retry --run <id> --json` (stages only, MonitorActions.swift:101); Retry on another account = `... --account` (MonitorDialog.swift:907) |
| Trouble: check | signal id, project, check, since, fix | Run check again = `check <p>` (C/cobracmd.go:511); Open in chat (pendingDraft) | Fix with an agent (2.4) |
| Trouble: site | signal id, project, url, since, fix | Check now = `monitor --json <p>` (MonitorActions.swift:107); Open log | Fix with an agent |
| Trouble: quota | provider, account, window, pct, resets | What is using it (Usage pane) | Stop all runs (confirm). "Pause new runs" needs G5 |
| Trouble: Outpost | name, last error, failures | Show last error; Try again needs G6 | |
| Running / Queued | id, project, phase, task, age, node?, "for: <signal>"? | Open | Stop = `kill --run <id>`; remote `kill --run <node>:<id>` (HomeFleetNodes.swift:127-133, CARRIED) |
| Stalled session (if in needs-you) | project, session, idle | Open chat | Nudge = `nudge <p> --yes` (StalledWidget.swift:19), confirm in row, spends one turn |
Header (outside the document, fixed height): title, "Runner: <state in words>" + Runner settings,
**Stop all runs** (`kill --all`) shown only when something runs, is queued, or the runner is up;
"Allow runs again" (`kill --clear`, C/cobracmd.go:1029) only while a stop is in force. Stop all runs
exists on Bridge and Home's Working now card (HomeVitals.swift:550) and nowhere else in the window:
remove AgentsDialog.swift:88, RunnerDialog.swift:313, HomeCommandCenter.swift:1406/:1833 (if it renders
beside Working now, unverified) and RunMonitorDialog.swift:161 (dead). All go through one helper.
VoiceCommand.swift:42 and CommandemIntents.swift:210 are not screens and stay.

### 2.4 Fix with an agent, and the signal-to-run link
Click runs `enqueue <project> "<task + failing output, redacted, <=2 KB>" --verify "<the failing check>"
--origin-signal <signal id>` (`--verify` C/cobracmd.go:685; `--origin-signal` is in the uncommitted
groundwork). It stages only; the run appears under Waiting on you; Approve there is the only spend. No
verify command available (a site with no check) means the button is disabled with the reason, never an
ungated enqueue (fan-out policy: a gate must fail when the work is absent).
Link state is computed in Go (G2) and read off the signal's `fix` object:
| `fix.state` | Trouble row reads | Row actions |
|---|---|---|
| none | (plain) | Fix with an agent |
| staged | "fix staged, waiting on you" | Go to it (scrolls to the Waiting row) |
| running | "being fixed by run <id>, <age>" | Stop |
| failed | "fix attempt failed <time>" | Debrief, Try again (= `retry --run`, keeps origin) |
| resolved | row leaves Trouble; the run is in Review | |
The run's own row shows "for: <signal summary>". A signal that ages out keeps its id on the run
(origin_signal.go comment: ids are opaque, retained across retries).

### 2.5 No-jump rule (PENDING OWNER, question 3)
With fixed section order (2.2) the only movement is rows entering or leaving. Proposed default:
`BridgeSettle.settle(shown, planned, pointerInside, selection, now) -> (shown, notice)`, pure.
- Counts-only or in-row text changes apply at once (no row moves).
- Row insertions/removals apply at once when the pointer is outside the document and nothing is selected.
- Otherwise the document is frozen and a fixed-height line above it says what changed ("1 approval
  waiting. Show"). A click on it, or 2 s with the pointer away, applies the plan.
Pointer state comes from one `NSTrackingArea` on the document's scroll view, held in `@State` (no pref).

### 2.6 States
Idle: "Nothing running or waiting." then To review, Quota, Sites, hygiene lines (4-5 lines, no brake).
Busy / Trouble: per 06's wireframes with the new words. Loading (first read only): one muted line.
A failed source is named in place ("Sites: could not read monitor.json"), never rendered as empty
(`observe` already reports per-source errors). Stale CLI (no `tier` field): Bridge shows runs and
needs-you only plus "Update the commandem CLI to see health here"; it does not regrade in Swift.
The failed-run window is stated on screen: `NeedsYouSummary.windowNote` (NeedsYouStore.swift:52).

### 2.7 "Running on" strip (global scope only)
Absent when `fleet --json` returns zero nodes (the tested default: zero views, zero reads after the
first). With >=1 Outpost: one line, "Running on: This Mac 3 | studio 2 | cloud-agents, not reachable |
Manage". Chips filter Running/Queued; Manage opens Settings > Outposts. `fleet --json` is read on open
and every 30 s only while Outposts exist (today: every 3 s unconditionally, FleetArea.swift:320-347,
CARRIED). An Outpost with `stale` (fleet.StaleFailureFloor = 3, internal/fleet/health.go:42) is a
Trouble row and, PENDING OWNER (question 4), a needs-you item (G4).
Settings > Outposts: new `SettingsSection` case beside `mobile` (SettingsWindow.swift:86-97). Rows:
This Mac (`slot status --json`), each Outpost with kind, reachable, stale, slots, budget (fields the
window discards today, C/fleet.go:194-212), Remove; "Add an Outpost" composes and copies the
`commandem fleet add` command (no token field in v1). The Fleet window (FleetArea.swift:23-67) is deleted
in slice 9; "fleet" opens Settings > Outposts, "fleet:swarms" opens Bridge.

## 3. Review
`ReviewView(scope:)`. Fixed order, never reorders. A section with no rows is absent.
| Section | Rows | Row fields | Actions |
|---|---|---|---|
| To decide | receipts with a branch whose `branch_state` is open (G3) | project, task, Debrief verdict line ("done, check passed" / "done, not verified"; gate none reads "not verified", never success), diffstat, age, "for: <signal>" | Diff (free); Merge (confirm, G7; v1 = today's Swift path BranchReviewDialog.swift:380 with its confirm :453-456); Reject = discard branch (confirm, :403); Debrief; Retry |
| Failed or stopped | receipts failed/killed, no usable branch, inside the 48 h window | project, task, reason, age | Debrief; Retry; Retry on another account |
| Pull requests | `reviews --json` (CommandemReviews.swift:59) | project, number, title, waiting | Diff = `pr <p> --number N --diff` (:77); Approve / Request changes / Merge = `pr <p> --number N --approve|--request-changes|--merge --yes` after an in-app confirm (:102; C/cobracmd.go:2067-2070); Open on GitHub |
| Decided | one line: "N in <period>: M merged, R rejected, $X at list price" + Show | | Show expands today's receipts document (ReceiptsView) under it; period picker in the header |
Nothing to review: "Nothing to review. Last decided: <project>, <merged|rejected> <when>." plus the
Decided line. No last decision known: the first sentence only.
What happens to the three panes: Run Reports -> Decided (commands "receipts" and `commandem://debrief/`
open Review with Decided expanded and the run focused; `ReplayReturn` back-navigation kept,
SuperPane.swift:200-212). Review & Merge -> To decide ("reviewMerge" opens Review). Peer review -> Pull
requests ("reviews" opens Review scrolled there; `openReviews(focus:)` CommandemWindow.swift:4411 keeps
its focus argument). `WorkPane.receipts/.branchReview/.reviews` cases stay as routes until slice 11.
The Inbox tab "Review" is this screen's needs-you subset; its rows open Review on that run.

## 4. All signals, and Usage
All signals = today's `MonitorView` (MonitorDialog.swift:7) unchanged in layout, retitled, with: no
toolbar slot, no badge, no count on any other surface; reached from the palette, the Tools menu, Bridge's
hygiene line, and "monitor*" commands. "Needs action" there uses Go's `needs_action` (groundwork) and is
labelled "Signals needing action" so it is not read as the needs-you count. Hygiene `fail` is warning,
`skip` info, never critical (groundwork diff, C/observe.go:758-760 on main still says critical). Scope
"Fleet nodes" -> "Outposts", hidden at zero. Receipt and notification signals stay listed here only.
Usage keeps: tokens, cost, per-project table, per-model and per-session breakdowns, period picker
(UsageDashboard.swift, CARRIED). It is the only home of history. Bridge's Quota line and Home's header
link to it; All signals > Providers stays as raw rows. The Usage "Runs" tile gains its window in the
label and links to Review with the same period.

## 5. Render plan
- Scrolled region = ONE document per screen. New builders, same shape as `SignalsDoc`
  (M/SignalsDoc.swift:8) and `DiffDoc` (M/DiffDoc.swift:22): `BridgeDoc.build(plan:, width:) ->
  Document` and `ReviewDoc.build(sections:, expanded:) -> Document`; rows are attributed runs, actions
  are link runs (`commandem-bridge://<action>/<id>`, handled by the text view delegate, not `openURL`).
  The Decided expansion appends the existing receipts document rather than nesting a second scroll view.
- Header, the no-jump notice line and the "Running on" strip are fixed-height views OUTSIDE the document;
  each is an Equatable struct (`BridgeHeader`, `BridgeNotice`, `RunningOnStrip`). No GeometryReader, no
  split, no Picker or Menu inside the pane body (sheets for Debrief, Diff, Runner settings).
- Content caps live in the builder (2.2). A read cap is not a render cap.
- Rebuild only when `(plan, row values, width bucket)` changes; loaders in `.task`; assign `@State` only
  on change. No `@AppStorage` in either pane body; the two rollback prefs are read once by the router.
  No pref write on any refresh path.
- No new modifier on `CommandemWindow.body` (type-check ceiling, SuperPane.swift:9-13): both screens are
  arms of the existing `workPaneBody`/project tab switch.
- Tests, red first: `BridgePlanTests` (state table, determinism, absent sections, project scope leak),
  `BridgeSettleTests`, `BridgeDocProbeTests` and `ReviewDocProbeTests` (matched-scroll against today's
  AgentsView and BranchReviewView, knob validated before timing is read; pattern: ReceiptsDocProbeTests,
  LogDocProbeTests), `BridgeDocCapTests` (a 50 KB task string stays capped), a `PaneRowBoundaryTests`
  case per header struct, `RenderStormGuardTests` extended to forbid `chat.streaming` reads here, and a
  count assertion for any index-matched key. RenderWatch tick sites "BridgeView", "ReviewView".
- `make soak` 3 times on a quiet machine with the soak script opening Bridge beside the typing pane
  (new step in LiveSoak) before slices 5 and 6 flip default. Until then every render claim is HYPOTHESIS.

## 6. Go work items (all JSON additive; none exists on main)
| G | Item | Shape | Tests |
|---|---|---|---|
| G1 | Commit the groundwork | `origin_signal` on AgentRun/Receipt, `--origin-signal` on enqueue/launch/autopilot, carried by retry and approve; hygiene regrade; `needs_action` per signal and snapshot | existing: observe_groundwork_test.go, agentretry_test.go, MonitorActionProjectionTests; add a contract-schema test (queue.v1.json changed) and golden help diffs |
| G2 | Tier and fix link in `observe` | per signal: `"tier": 0|1|2|3`, `"fix": {"state":"none|staged|running|failed|resolved","run_id":"","at":""}`; snapshot: `"bridge_schema": 1` | table test per kind; hygiene can never be tier <2; unknown quota tier 3; fix states from a fixture store (staged, running, failed, resolved, reopened); precision fixture like TestAttentionPrecision |
| G3 | Branch state on receipts | `"branch_state": "open|merged|rejected|gone"`, `"diffstat"` if absent (Branch exists at internal/agents/receipt.go:129) | temp-repo test for each state |
| G4 | Outpost needs-you row (pending owner) | inbox kind `"outpost"`, ref = name, after StaleFailureFloor | fixture with 2 vs 3 consecutive failures; nextitem tier test |
| G5 | Runner pause | `runner --pause` / `--resume`: a sentinel the runner honours by starting nothing new and killing nothing; `queue --json` adds `"runner": {"state":"up|paused|stopped|absent"}` | unit: paused runner starts no run; `kill` still wins; e2e case |
| G6 | Outpost retry | `fleet check <name> --json`: one pull, updates health, returns the node row (fleet has only add/rm/ls today, C/fleet.go:44-46) | httptest node: ok resets failures; fail increments |
| G7 | Merge or reject a run's branch | `commandem branch --run <id> --merge|--reject [--yes] --json`: refuses dirty tree, non-ff conflict aborts, never forces, records the decision so G3 reads it | temp-repo tests incl. conflict abort; self-gate refusal under COMMANDEM_AGENT_RUN |
| G8 | Local plan rejection | `approve --run <id> --deny [--reason]` for a LOCAL awaiting run (today Managed only, C/cobracmd.go:661): moves it to a terminal "rejected" outcome distinct from killed | phase test; ErrTerminalRun race test; contract/vocab.json + WireVocabTests |
| G9 | Later: collectors for links, vulns, codescan, stalled | new `observe` sources | per-collector fixture; not needed for slices 1-11 |
Each new verb needs an e2e case, a Verb index line (TestEveryVerbDocumented), and golden help.

## 7. Migration slices (each lands alone; rollback is a pref until slice 11)
Rollback prefs: `commandem.bridge.enabled`, `commandem.review.enabled` (Bool; classified in
ResetCompletenessTests; read once in the router). Off = today's panes.
| S | Change | Files | Red-first tests | Snapshots | Owner sees | Risk | Rollback |
|---|---|---|---|---|---|---|---|
| 1 | Commit G1 from the worktree; rebase on main | C/observe.go, agentq.go, agentretry.go, launch.go, runner.go, origin_signal.go, internal/agents, contract/, CommandemMonitor.swift | groundwork tests; `go test ./cmd/commandem ./internal/agents` | re-capture 60-62 monitor | All signals "needs action" drops; hygiene no longer red | queue schema v1 file changed: regenerate TS/C# clients | revert commit |
| 2 | Vocabulary renames + one brake helper | rows marked slice 2; web/dist rebuilt | `ScreenNameGuardTests` (new: two entries with one title must share a destination; one destination has one title) RED on :1116 vs :3371; `FleetWordGuardTests` (every "Fleet" string listed with its meaning); brake source scan | 65-67 fleet-swarms; live-11 | Squadron, Outpost, Crew, Log, Stop all runs | AgentCopyGuardTests; "Log" collision (question 5) | revert strings |
| 3 | G2, G3 (Go only) | C/observe.go, C/agentq.go, internal/agents | section 6 | none | nothing | tier policy wrong: precision fixture gates it | fields are additive |
| 4 | BridgePlan, BridgeSettle, BridgeDoc, ReviewDoc, probes; no entry point | new Swift files + tests | section 5 | off-screen: bridge-idle, bridge-busy, bridge-trouble, review, review-empty | nothing | none | delete files |
| 5 | Global Bridge behind the pref; R01, R04, R11, R13, R18, R21, R23, R25-28, R33-36, R68-69, W01-05, I01, I03-08 | SuperPane.swift, CommandemWindow.swift (routes only), SidebarActivity.swift, Home files, web, ios | WorkPaneRoutingTests: "agents", "runMonitor", "monitor:runs" land as specified with pref on and off; NeedsYouSingleSourceTests | live: bridge idle/busy/trouble via `previewSnapshot` (MonitorDialog.swift:9), 900x560 | Bridge replaces Agent runs; Monitor becomes All signals | render (soak x3 first) | pref off |
| 6 | Review behind its pref; R06-08, R10, R16, R20, R22, R24 | SuperPane.swift, ReceiptsView.swift, BranchReviewDialog.swift, ReviewsDialog.swift, routes | routes "receipts", "reviewMerge", "reviews", debrief link; empty state | live: review, review-empty, review-decided-expanded | one Review screen | merge path regressions: reuse existing code, do not rewrite | pref off |
| 7 | Fix with an agent + linked rows | BridgeDoc, CommandemDispatch.swift:116 (add verify + origin) | fixture: none, staged, running, failed, resolved; disabled when no verify | live: trouble-with-fix-staged | fix action on check and site rows | ungated enqueue: test forbids it | hide the action behind the Bridge pref |
| 8 | Project scope; R30; bar regroup; saved-order migration | ProjectNavStrip.swift, ProjectTabBar.swift:41-45, ControlPane.swift | saved-order tests (section 1); scope leak test; `tab<RawValue>` shortcuts unchanged | live-15f*, live-15g* re-captured; new live-15-bridge-project | middle button is Bridge; PENDING: sessions under Chat (question 1) | saved orders; ProjectTabBarGroupDragTests | pref off restores the Monitor section and title |
| 9 | "Running on" strip, Settings > Outposts, Squadrons section; delete Fleet window; R03, R14 | FleetArea.swift (deleted), SettingsWindow.swift, HomeFleetNodes.swift, KeyBindings.swift | zero Outposts renders no strip view and schedules no poll; "fleet", "fleet:swarms", `commandem://swarm/` routes; FleetAreaTests/FleetLoadHonestyTests coverage moved | off-screen 0 and 2 Outposts (fixture); live-11 replaced | Fleet window gone | never seen with a real Outpost | keep FleetWindow one release behind a debug flag |
| 10 | G5-G8 and their buttons; Runner settings sheet; R05, R12, R19 | C/runner.go, fleet.go, approve, new branch verb; RunnerDialog.swift | section 6; "runner" opens Bridge + sheet | live: runner sheet | Pause, Try again, Reject plan, Go-owned merge | new verbs touch spend/merge: self-gated | buttons hidden when the CLI lacks the verb |
| 11 | Prefs default on, then delete AgentsView pane body, RunnerPanelView pane, RunMonitorView, HealthView, duplicate loaders | many | routing tests with prefs removed | full `make snapshots` + `make live-snapshots` | nothing new | deleting the fallback | git revert; do it one release after 5-9 are quiet |
| 12 | G9 collectors | C/observe.go | per collector | | links, vulns, code-scan rows | noise | additive |
Per slice: focused Swift hook, `make snapshots`, `make live-snapshots` (CAPTURE SUMMARY must show
composited, no INCOMPLETE), roadmap Mission updated in the same session, built from a pooled workbench.

## 8. Owner questions (the first four are the pending defaults)
1. **Sessions and related sessions.** Recommended: under Chat.
   - Under Chat, as a pull-down like Code: history sits with the conversation; Review holds only run results.
   - Under Overview: no new pull-down, but Overview grows to six entries.
   - A separate History button: nothing moves twice, and the bar becomes eight buttons.
2. **Failed run counts as waiting on you.** Recommended: 48 hours, stated on screen.
   - 48 hours, and the screen says so: matches the existing inbox rule (C/inbox.go:252), no new state.
   - Until I open or dismiss it: nothing ages out unseen; needs a new dismissed-state store.
   - 7 days: matches Review's default period; the count will usually be larger.
3. **When Bridge may add or remove rows while I look.** Recommended: only with the pointer away.
   - Only while the pointer is away, with a line saying what changed: nothing moves under a click.
   - Immediately: simplest and always current; a row can move as you click.
   - Only when I reopen the screen: fully stable; can be minutes stale.
4. **When an Outpost problem alerts.** Recommended: after 3 failed checks in a row.
   - After 3 failed checks in a row: the existing stale rule; one blip stays quiet.
   - Only when work is queued for or running on it: quieter; an idle dead Outpost goes unnoticed.
   - Never alert; show it on the strip and in Settings only.
5. **Two things named Log.** The activity feed becomes "Log", and each project already has a "Log" tab
   (its run command's output).
   - Rename the project tab to "Output": one Log, and the tab says what it holds. Recommended.
   - Keep both as "Log": no migration; two screens share a name again.
   - Call the feed "Ship's log": naval, distinct, longer.

## 9. Not verified
- Nothing was built or run: no `go test`, no Swift tests, no probe, no soak, no snapshot, no CLI call.
  Every render claim and the 2 s / 8-row / 85% values are judgements.
- The groundwork diff was read, not tested; I did not check that it rebases cleanly on f30ffea7f or
  that its Swift half compiles.
- CARRIED line cites from 04-06 that I did not re-read: FleetArea.swift:320-347 poll, HomeFleetNodes
  kill-through :127-133, DebriefView.swift:88/:188, ControlPane.swift:810/:852, UsageDashboard,
  UsageTokens.swift:608-623, SwarmListDoc deep-link handling, and that RunMonitorView and HealthView have
  no call site.
- Whether a stale Outpost already reaches the inbox (G4 assumes it does not), and whether a Managed
  session's approval is answerable from any app surface.
- Whether Home's classic Fleet section renders beside Working now (decides if :1406 is a second brake).
- Whether `reviews --json` rows carry what the Pull requests row needs, and whether the receipts JSON
  already carries a diffstat (G3 says "if absent").
- No Outpost is registered and nothing was running: the strip, Outpost rows, busy and trouble states
  have never been seen with real data.
- The label count is by string site found with word-boundary greps for Fleet, Swarm, Team, Monitor,
  Activity, Node and the brake labels; lower-case prose inside longer help strings and any label built
  by interpolation outside those words may be missed. Tests/ fixtures and docs/ were not inventoried.
- web/src and ios/Sources were grepped for labels only; their routing and tests were not read.
- 01 and 02 were read at heading level only; their problems are represented through 04-06.
