# Proposal 06: Plan, Run, Review. One Runs screen you can act from, and a Review screen

Draft only; nothing in the repo was changed. Paths are under `menubar/Sources/CommandemMenuBar/`
unless stated. Read at main 770ba4185, 2026-11-12 ~16:50, plus read-only `observe --json`,
`inbox --next --json --no-prs`, `monitor --json`, `fleet --json` and `-h` of each verb named below.
Grades: PROVEN (line or output read), SUGGESTIVE, UNVERIFIED.

## 1. What the monitoring screens hold today (PROVEN)
Global Monitor (MonitorView, MonitorDialog.swift:7): one loader, `observe --json`
(CommandemMonitor.swift:555), also pushed by the stream (`model.monitorSnapshot`, :136, :166); 30s
poll (:144); nine Go collectors (cmd/commandem/observe.go:53, :214-223). Live snapshot, 510 signals:

| Scope / source | Live | What it is | Owner needs it |
|---|---|---|---|
| Projects / health (:397; observe.go:712) | 411 (353 fail, 58 skip) | hygiene per project (git_clean 51, roadmap_push_binding 52, ticket_stamp_hook 48, claudemd_quality 48...) over 54 projects; not uptime | rarely, per project |
| Receipts | 50 | finished runs, a second copy | not here |
| Runs (:392) | 19 | the queue, a third copy; approve, kill, retry, reroute (MonitorActions.swift:86-101) | daily, in Runs |
| Notifications | 16 | the sidebar's attention and unread board again | not here |
| Providers (:393; observe.go:640) | 11 (7 "unknown" painted as warning) | quota rows; 709 of the snapshot's 725 ms | daily: 4 rows |
| Services (:396; observe.go:684) | 3, all up | HTTP checks from monitor.json | when red |
| Approvals, Fleet nodes, Privacy | 0, 0, 0 | scopes drawn regardless | never today |
| Stat strip (:307), inspector (:495-670) | six zeros, "10 Failed"; cause/freshness text | filters, evidence | debugging |

480 of 510 signals (94%) are hygiene or a copy of runs. Monitor's own content for this owner is 3
site rows and 4 quota rows. Hygiene `fail` is emitted as "critical" (observe.go:757-760), the grade
of a failed run: that is the mechanism of the big number. Layout is a three-column HStack with a
900px minimum and a sideways scroller (:25, :115), the 900x560 breakage in review 02. Monitor does
NOT collect links, vulnerabilities, code-scan, stalled sessions or git state (no collector).

Project "Monitor" button (ProjectNavStrip.swift:49, :58): Control, Messages, Checks, Log, Config;
the place "why is X red" is answered today (ControlPane.swift:810, :852). Usage pane
(UsageDashboard.swift:43; 120s poll :126): tokens, cost, per-project table. Quota shows in three
places (HomeVitals.swift:405, Monitor > Providers, Usage). `HealthView` (HealthDialog.swift:8) has
no call site: dead code. One capture set shows sidebar "Attn (8)", Home "Needs you 10", Monitor
"Needs action 82": three counts for one question.

## 2. Tasks and the screens they touch today
| Task | Screens today |
|---|---|
| Is anything running? | Home Working now, sidebar rail, Agent runs, Monitor > Runs, Runner (5) |
| What finished overnight, was it good? | Run Reports, Agent runs, Monitor > Runs, Usage tile, Agent branches (5) |
| Stop everything | Home, Agent runs, Runner, three labels (3) |
| Why is X red, and fix it | sidebar, project Control/Checks, Monitor; the fix starts in a fourth place, chat or Start work (4) |
| How much quota is left? | Home header, Monitor > Providers, Usage (3) |
| Is my site up? | Home sites widget, Monitor > Services, project Checks (3) |

## 3. Options (pane is about 1140 wide in a 1400 window, about 640 at 900x560)
```
A two screens   Runs [Now|Finished|Swarms] ...        Monitor [Sites|Quota|Hygiene] rows | inspector
                640: Monitor's groups become a menu, inspector a sheet
B fixed block   Runs: Waiting / Running / Queued ...   then "Health": Sites | Quota | Hygiene, always
                640: the health block wraps to three lines
C by question   [Now | Finished | Health | Capacity]   one list per tab, same at 640
D no Monitor    Runs only; health in project Status, Needs you, and Home's quota and sites lines
E dynamic       one document; sections ordered by state; every row carries its action (section 4)
```
| Criterion | A split | B fixed | C tabs | D none | E dynamic + act |
|---|---|---|---|---|---|
| Screens per task | 1-2, two rooms | 1 | 1, 2-4 tabs | 1-3 | 1, including the fix |
| Nothing to show | Monitor is an empty room | idle block | two idle tabs | fine | 4-5 lines |
| Noise at 57 projects | needs severity fix | same | same | hidden | same fix; hygiene cannot rise |
| One needs-you count | Monitor grows its own | ok | Health tab wants a badge | ok | ok: inbox count only |
| Home | links to two places | one | one | one | one; Home summarises its top |
| Names | two Monitors remain | one | one | one | one |
| Render risk | today's 3 columns stay | low | low | none | medium: one document, a reducer |
| Migration | small | medium | medium | small | large, but two pure units first |

A is honest as a concept, and right again at dozens of sites or nodes. At this scale its second room
holds seven rows. B never moves, which is its merit, but a down site sits under 20 run rows. C is A
with the door moved. D is cheapest and loses "is everything fine" in one look. Making Home
this screen was rejected: Home is a widget grid with its own layout editing (2,368 lines).

## 4. Design (owner decided: screens follow Plan, Run, Review; finished work goes to Review)
Merging beats splitting here for two reasons the code shows. The Monitor snapshot is already the
merged model (runs, approvals, nodes, quota, sites in one read with named transitions,
CommandemMonitor.swift:69, :222). And a health signal is only interesting if the fix starts next
to it and its result returns to the same row. Monitoring is a source of work, not a stage.
The other variant (finished runs stay on Runs, project Review renamed History) would have cost less
and kept today's path to a merge: 4 clicks through two sheets (DebriefView.swift:88, :188).

### Runs: sections and the ordering rule, `plan(state, scope) -> [(section, form)]`, pure
Base order: 1 Waiting on you, 2 Trouble, 3 Running, 4 Queued, 5 Swarms, 6 To review (always one
line, links to Review), 7 Quota (with "Running on"), 8 Sites, 9 Checks (project scope only),
10 Project hygiene. Each section gets a tier from state alone:
- T0 waits on you: approvals, context decisions, staged fixes. The count is the Go inbox list.
- T1 broken: a failed or blocked run inside the inbox window; a failing check; a site down (the
  existing 3-in-a-row rule); a quota window at 85% or "limited"; a node with 3 failed pulls.
  Listed inside Trouble, each with its actions.
- T2 live: running, queued, a swarm running. T3 quiet: exists and is fine.
- Absent: the thing does not exist (0 nodes, 0 sites, 0 swarms, 0 queued).
Sort by (tier, base order). T0-T2 open, 8 rows then "N more"; T3 one line. No exceptions, no
segments. Unknown quota is T3 and never coloured. Hygiene is T3 or absent; it cannot rise.

### No jumping: `settle(shown, planned, pointerInside, now) -> shown`, pure
- A change that keeps every section's tier and form moves nothing; new rows append in their section.
- A different plan applies at once only when the pointer is outside the document and nothing is
  selected. Otherwise the layout is frozen and a fixed-height line above the document says what
  changed ("1 approval waiting. Show"). A click, or 2 seconds with the pointer away, applies it.
- An opened section stays open at least 60 seconds. Demotions apply on open or by the 2-second rule.
Tests: a state-to-plan table; determinism; a counts-only change gives the same plan; frozen under
the pointer; the 60-second hold; scope `.project` never shows another project's row.

### Act in place: signal, action, existing verb
Rule: an action that spends or changes code stages or confirms once, exactly as its CLI verb does.
Nothing auto-runs from this screen. "Fix with an agent" only stages; the staged run then appears
under Waiting on you, and approving it there is the one spend decision.

| Signal | In-place actions | Verb (verified by `-h`) | Cost / confirm | In the app today |
|---|---|---|---|---|
| Failing check | Run check again; Fix with an agent; Open in chat | `check <p>`; `enqueue <p> "<task + failing output>" --verify "<check_command>"`; pendingDraft | free; staging free, approval spends; free | re-run ControlPane.swift:852; enqueue CommandemDispatch.swift:116 without --verify: NEW row UI |
| Site down | Check now; Open project log; Hand to an agent | `monitor <p> --json`; Log tab; `enqueue` as above with a curl check | free; free; staged | re-check MonitorActions.swift:107; others NEW |
| Broken links, vulnerabilities, code-scan | Stage a fix; Mute | `enqueue`; `ack <p> --check <name>` or `snooze` | staged; free | not on Monitor at all; `links`/`vulns`/`codescan` have no app caller (grep). NEW collector + UI |
| Quota near limit | Use another account for new runs; Stop the runner; What is using it | `roles set <role> <agent/model@effort>`; `kill` (a full stop, there is no pause verb); Usage pane | free, confirm once (changes future spend); confirm; free | roles WorkModes.swift:429; kill AgentsDialog.swift:88; Usage link MonitorDialog.swift:270 |
| Node unreachable | Try again; Show last error | re-read `fleet --json` (no retry verb exists) | free | error text FleetArea.swift:288; NEW |
| Failed run | Retry; Retry on another account; Debrief; Open branch | `retry --run`; `retry --run --account`; `debrief`; Agent branches | staged; staged; free; free | MonitorActions.swift:101; MonitorDialog.swift:894; ReceiptsView.swift:272 |
| Awaiting approval | Approve; Stop this run | `approve --run <id>` (+ `--context`); `kill --run <id>`. `--deny` exists for Managed sessions only | spends, the click is the confirmation; free | AgentsDialog.swift:208-231 |
| Stalled session | Nudge; Open chat | `nudge <p> --yes` (owned sessions only; cap $5, 1 turn) | spends; confirm once in the row | HomeStuckSessionsPanel.swift:135 |
| Dirty, unpushed, behind | Open diff; Pull | Diff tab; `pull <p>` (`--dry-run` first) | free; changes the tree, confirm | pull-all only, GitRollupDialog.swift:170; per-project NEW |

`launch` is not the fix path for a failing check: it requires `--mission` (verified). Use it only
when the failing thing is a Mission's gate.

### The link between a signal and its run
A staged fix carries the signal's id; the Trouble row then reads from that run's phase:
"fix staged, waiting on you" / "being fixed by run r-41, 2 min, Stop" / on finish, the row
disappears if the same check now passes, or reads "fix attempt failed 3:40 PM. Debrief. Try again".
The run's own row under Running shows "for: site api down". This needs one additive Go field
(an origin signal id on the run, set by `enqueue`): NEW. Without it the match would be a guess.

### Wireframes (1140 wide; at 640 the right-hand actions drop to a second line per row)
```
IDLE
Runs                                                                      Runner settings
Nothing running or waiting.
To review   6 finished since yesterday, 2 left a branch                            Review
Quota   codex 53% of week   claude 41% of week                                        Usage
Sites   3 of 3 up, checked 2 min ago
Project hygiene   54 projects have findings                                     All signals

BUSY (3 runs, 1 approval, 2 nodes)
Runs                                                                        Stop all runs
Waiting on you (1)
  Cardem   fix staged for: check "Standard patches" failing        Approve   Stop   Open
Trouble (1)
  Site down   api.example.com since 3:02 PM   being fixed by run r-41, 2 min        Stop
Running (3)
  McBotem    executing   for: site api down          studio      2 min              Stop
  Commandem  executing   add --json to pair          This Mac   12 min              Stop
  Textem     planning    README cleanup              This Mac    1 min              Stop
To review  6 finished since yesterday                                             Review
Quota   codex 53%   claude 41%      Running on   This Mac 2   studio 1            Manage
Sites   2 of 3 up

TROUBLE (failed run, site down, quota near limit, nothing running)
Runs                                                                      Runner settings
Trouble (3)
  Site down    api.example.com, no answer for 3 checks   Check now   Hand to an agent   Log
  Quota        claude week at 91%, resets Thu 9 AM       Use codex for new runs   Usage
  Run failed   Textem: fix attempt for "tests" was rejected by its check, 40 min ago
                                                         Debrief   Retry   Retry on another account
To review   6 finished since yesterday, 1 failed                                   Review
Quota   codex 53%   claude 91%                                                        Usage
Sites   2 of 3 up
Project hygiene   54 projects have findings                                     All signals
```

### Review: what it holds and what the owner does there
One list, fixed order (no reordering: this is a queue to work through, top to bottom):
1. To decide: finished runs whose branch is neither merged nor discarded. Row: project, task, the
   Debrief verdict line ("done, check passed" / "done, not verified"), diffstat, age.
   Actions: Diff, Merge, Reject (discard the branch, confirm), Debrief, Retry.
   Existing: BranchReviewDialog.swift:200-204, merge confirm :453-456; Debrief ReceiptsView.swift:272.
2. Failed or stopped: no usable branch. Actions: Debrief, Retry, Retry on another account
   (MonitorDialog.swift:894). Leaves the list after the inbox window (04 decision 5), no new state.
3. Pull requests waiting on you: Diff, Approve, Request changes, Open on GitHub
   (`reviews --json`, `pr --number`; CommandemReviews.swift:59-102).
4. Decided: one line with the period picker and the cost summary; opens today's Run Reports list.
A section with nothing in it is absent. Nothing to review: one line and the Decided line.
```
Review                                                     7 days v      Refresh
To decide (2)
  Textem   remove stale roadmap range   done, check passed    +12 -40   2:14 AM
                                                     Diff   Merge   Reject   Debrief
  Pathem   bump registry lockfile       done, not verified     +3 -3    1:40 AM
                                                     Diff   Merge   Reject   Debrief   Retry
Failed or stopped (1)
  Cardem   fix "Standard patches"       check still failing             40 min ago
                                                     Debrief   Retry   Retry on another account
Pull requests (1)
  McBotem  #41 rate limit headers       waiting 2 days       Diff   Approve   Request changes
Decided   11 in the last 7 days: 8 merged, 3 rejected, $41 at list price            Show

NOTHING TO REVIEW
Review
Nothing to review. Last decided: Textem, merged yesterday 4:10 PM.
Decided   11 in the last 7 days                                                     Show
```
Replaces three panes and their names: Run Reports, Review & Merge, Peer review. The Inbox "Review"
tab becomes this screen's needs-you subset: same word, same meaning. Path from "run finished" to
"merged or rejected": the Needs you row opens Review on that run, then Merge. Two or three clicks.

### Global and per-project: one implementation, two scopes
`RunsBoard(scope: .all | .project(name))` and `ReviewList(scope:)`. Every signal already carries
`project` (CommandemMonitor.swift:270) and ReceiptsView already takes a filter (:31, :50). Global
opens from the toolbar; the project bar's buttons open the same views scoped to that project.
Project scope adds the Checks section and a "Process" line (the run command, Start or Stop), which
is today's Control tab (ControlPane.swift:810, :852), and drops Quota, Sites and hygiene of others.

### Project bar: Chat, Overview, Plan, Runs, Review, Code, Terminal
It now reads as the loop. I earlier argued for "Status" in the middle; with one shared view the
same word for the same thing at two scopes is the smaller confusion (Plan already works this way).
| Button | Entries | Came from |
|---|---|---|
| Chat (pull-down, like Code) | Chat, Sessions, Related sessions, Messages | History and Matrix from Review; Messages from Monitor |
| Overview | Overview, News, Stats, Config | News and Stats from Review; Config from Monitor |
| Plan | Missions, Campaigns, Notes, Links | unchanged |
| Runs | Runs (this project), Log | Control and Checks fold into the scoped board; Log stays |
| Review | this project's Review list | new content under the old name |
Sessions are chat history, so they sit with Chat; News and Stats describe the project, so Overview.
The placements are a judgement, not a measurement. Global Matrix keeps its name.

### Name of the Run-stage screen: "Runs"
Every row is a run or becomes one through its action. "Run" is the project verb (`run` starts
run_command); "Operations" is the `op` noun; "Now" is a roadmap status; "Work" sits beside Home's
"Working now" and "Start work"; "Control" is a project tab and the `control` server.

### Inside the render rules (a HYPOTHESIS until probed)
- Each screen's scrolled region is one text document, the `SignalsDoc` pattern Monitor already uses
  (MonitorDialog.swift:450-475); headings, rows and actions are link runs (the `DiffDoc` precedent).
- Fixed-height header outside it. One column, no split, no GeometryReader; Debrief, Diff and the
  signal inspector are sheets. Caps: 8 rows per section on Runs, 120 characters per task.
- A document rebuilds only when `(plan, row values)` changes; loaders in `.task`; no pref writes.

### Demoted from Monitor, and what merging loses
The 510-signal browser stays as "All signals" (last line, palette) with no toolbar slot and no
count. Hygiene goes to the project's Checks section; receipt and notification signals are not
shown; Providers becomes the Quota line plus the Usage pane, which stays the only home of token
and cost history. The Fleet window goes (05). Lost: a layout that never moves; three-column triage
as the default; a room for health on quiet days; headroom past about ten sites or nodes.

### Migration (each step lands alone)
1. Go: hygiene `fail` to warning, capacity "unknown" to info; re-capture the count.
2. `plan` and `settle` with their tests. No UI.
3. Document builder with caps; matched-scroll probe against today's Agent runs pane.
4. Global Runs behind a preference, fed by `model.monitorSnapshot`, Waiting on you from the inbox
   list, existing actions only (re-check, retry, approve, stop, nudge, debrief). Live-snapshot
   idle, busy, trouble via the `previewSnapshot` seam (:124). Soak three times on a quiet machine.
5. Review v1: host ReceiptsView under the title "Review" with the sections above; rows that left a
   branch gain Diff, Merge, Reject from BranchReviewView. Keep "receipts", "branchReview",
   "reviews" and `commandem://debrief/` working; add the empty state. Live-snapshot both states.
6. Fold Pull requests in; retire the three old titles (04's duplicate-title guard, red first).
7. One brake and 04's labels; retarget the Monitor icon, "monitor", "agents" and Home's buttons to
   Runs; MonitorView becomes All signals.
8. Go: origin signal id on `enqueue`; then "Fix with an agent" and the linked row, with a fixture
   for staged, running, resolved, reopened.
9. Project scope for both views; Control and Checks fold into project Runs.
10. Project bar regroup. RISK: saved order is stored by title (ProjectTabBar.swift:16-18, :42-58);
    migrate "Monitor" and every retired title, test a saved order survives; tab raw values and
    `tab<RawValue>` shortcuts do not change. Chat gains a pull-down (new UI).
11. Quota actions, per-project pull, "Running on" chips (05 steps 2, 5, 6).
12. Collectors for links, vulnerabilities, code-scan. 13. Swarms section, Runner sheet.
14. Delete HealthView, RunMonitorView, the Fleet window.

## 5. Not verified
- Why the pane shows "Needs action 82": my recount of the same rule on a live snapshot gives 379.
  The Swift projection excludes something I did not trace, so step 1's effect is unmeasured.
- Every render claim; no probe or soak was run. The 85%, 60s and 2s values are judgements.
- No action was executed. Verbs and flags were read from `-h` and call sites only.
- Whether `enqueue --verify` output gives the row enough to say "resolved", and whether observe's
  run signals carry enough for the "To review" line.
- Busy and trouble were never seen live (0 running, 0 nodes, 0 sites down, no links or vulns data).
- Home's 10 against the sidebar's 8; five of the nine captures (I relied on review 02); web and iOS.
- The 2-3 clicks to merge is a design count; today's 4 was read from code, not clicked through.
- What BranchReviewView's "Review" button runs, and whether `reviews --json` rows carry a project.

## 6. Owner decisions
1. The project bar's middle button.
```options
Runs: the same screen, scoped to the project (recommended)
Status: keep it a separate project page of checks, log and config
```
2. Where sessions and the related-sessions graph go.
```options
Under Chat, as a pull-down like Code (recommended)
Under Overview, with News and Stats
A separate History button, making eight
```
3. When the Runs layout may change while I am looking.
```options
Only when the pointer is away; a line at the top tells me (recommended)
Immediately, always
Only when I reopen the screen
```
