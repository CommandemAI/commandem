# Proposal 05: where nodes belong once Swarms leaves the Fleet window

Draft only; nothing in the repo was changed. Paths are under `menubar/Sources/CommandemMenuBar/`
unless stated. Read at main 770ba4185, 2026-11-12. Grades: PROVEN (line or output read),
SUGGESTIVE, UNVERIFIED.

## 1. What the Fleet window is today (PROVEN unless marked)

| Part | Code | Data | Actions |
|---|---|---|---|
| Own NSWindow, title "Fleet", tabs Overview / Swarms | FleetArea.swift:23-67, :93-97 | | no frame autosave, so no saved window state |
| Overview > "Active swarms" strip | :199-232 | `fleet --json` `active_swarms[]` (:347) | click jumps to Swarms tab |
| Overview > "Nodes & surfaces" | :234-279 | `fleet --json` `nodes[]`, polled every 3s with a 30s timeout (:320-347) | NONE. Dot, name, kind, run count, raw error, and a line of CLI text to copy (:288-293) |
| Swarms tab | :297-316; SwarmsModel.swift | `swarm ls/show/report --json` | stop, steer, budget, add, kill worker |

Corrections to the brief:
- **The window configures nothing.** There is no add, remove, token or budget control anywhere
  in the app. "Move configuration to Settings" is NEW UI, not a move.
- **It drops most of what the CLI already returns.** `fleet --json` carries `stale`, `readiness`,
  `slots`, `max_budget_usd`, `environment_id`, `agent_id` (cmd/commandem/fleet.go:194-212); the
  Swift decoder keeps name, kind, url, reachable, runs, error (FleetArea.swift:395-403).
- **Runs do not show where they ran.** Go puts `node` on every run (internal/agents/runs.go:290);
  Swift's `AgentRunJSON` does not decode it (RunMonitorDialog.swift:231-253). Only the
  `<node>:<id>` prefix inside the run id reveals it.
- **No `commandem://fleet` link exists.** App-level hosts are roadmap, experiments, replay, usage,
  debrief, context, open, diagnostics (CommandemApp.swift:1211-1307). `commandem://swarm/<id>` is
  handled inside the swarm list view only (SwarmListDoc.swift:9-27).
- Not in the app at all: `deployment` verbs, `op start --node`, `fleet add/rm`. Whether
  `approve --run <surface>:<id>` is reachable from a needs-you row is UNVERIFIED.

Node information outside the window:
- Home feed chips headed "Fleet nodes" (HomeFleetNodes.swift:53-82), from the stream's
  `fleet_attention`; context menu "Stop this run" = `kill --run <node>:<id>` (:127-133).
  This is the only kill-through in the app.
- Notification centre kind `.fleet`, tag "FLEET", pref label "Fleet runs"
  (NotificationCenterView.swift:1193-1199, :1388; NotificationPreferences.swift:224).
- Monitor scope "Fleet nodes" (MonitorDialog.swift:395), fed by `observe`'s fleet collector, which
  emits one signal per node and per node run (cmd/commandem/observe.go:617-631). The scope button
  is unconditional, so it shows "Fleet nodes 0" today.
- Go inbox already folds node and managed runs that need you (cmd/commandem/inbox.go:793-811).
  SUGGESTIVE: an unreachable or stale node is NOT an inbox row; it surfaces only in Monitor,
  `doctor`, and the `status` banner (fleet.go:631).

Entry points that open the window: Tools menu "Fleet..." (CommandemApp.swift:2371); palette
"Fleet (nodes, swarms)" (CommandemWindow.swift:1137); commands "fleet", "fleet:swarms" (:4456-4457);
key action id "fleet" (KeyBindings.swift:193); Home "Fleet..." buttons (HomeVitals.swift:547,
HomeCommandCenter.swift:1402); "+N more in Fleet" (HomeVitals.swift:563).

Empty states (captures live-11, live-12; live `fleet --json` returned `{"nodes": []}`): two
headings with a zero and a sentence each, then a blank window. The nodes sentence names
"autopilot/conduct/orchestrate" and offers no way to add anything. The Swarms empty state is CLI
prose in monospace. live-13 was not opened (fixture data per proposal 04).

## 2. The word "Fleet" means at least six things

| Meaning | Where the user reads it |
|---|---|
| Remote machines and hosted surfaces | Fleet window "Nodes & surfaces"; "Fleet nodes" (MonitorDialog.swift:395, HomeFleetNodes.swift:63); notification "Fleet runs", "FLEET" |
| Nodes plus swarms (two things) | window title; palette "Fleet (nodes, swarms)"; ProductLanguage.swift:39 "Capacity across nodes, and bounded fan-outs you launched" |
| Local runs in the queue | Home "Fleet" section and widget title (HomeCommandCenter.swift:1386; HomeWidget.swift:37); "+N more in Fleet"; "fleet run(s) in flight" (ProgressWatch.swift:128) |
| One fan-out of workers (a swarm) | "Plan fleet", "Dispatch fleet (N)", "fleet in flight", "Fleet dispatched" (HomeCommandCenter.swift:222, :311, :341, :543) |
| All registered projects | "Fleet terminal" (SuperPane.swift:100); "Agent rules (fleet-wide)" (SettingsWindow.swift:1044); "the fleet" as board recipient (BoardPaneView.swift:166); "the full fleet" (WeekView.swift:879); "what your fleet should follow" (DirectivesSettingsPane.swift:81) |
| All agents under Commander | "fleet orchestrator" (SettingsWindow.swift:489; MentionSuggestions.swift:45) |
| All provider accounts | `usage --fleet` (HomeCommandCenter.swift:1733); "Waiting for local fleet data" (UsageWidget.swift:76) |
| Global policy | "fleet policy" check (AgentBuilderModel.swift:196); "fleet-wide kill sentinel" (MonitorActions.swift:97) |

No. The Home "Fleet..." button sits on a list of LOCAL runs and opens a window about REMOTE
machines. That is the worst collision: same word, adjacent, different objects.

## 3. Options against the criteria

A. Keep a small Fleet window (nodes only).
B. Nodes inside Monitor ("Fleet nodes" scope becomes the home).
C. Split by job: configure in Settings, live state as a "Running on" strip in Runs, problems in
   needs-you. Remove the window.
D. A "Capacity" pane: this Mac's slots, nodes, managed surfaces, provider accounts and headroom.
E. C now, with the strip's row model shared by a later "Runs on" chooser in the launch card
   (D as a component, not a room).

| Criterion | A | B | C | D | E |
|---|---|---|---|---|---|
| Zero nodes | empty window (today, live-11) | "Fleet nodes 0" scope (today) | strip hidden; Settings shows This Mac + Add | not empty: accounts and slots fill it | as C |
| 1-3 nodes | 1-3 rows in a 920x640 window | rows as signals, no config | strip chips + filter; full rows in Settings | rows beside accounts | as C |
| Finding "add a node" | poor: must open an empty window, then read CLI text | none: Monitor has no add affordance | Settings search + one row in Runs' empty strip menu | good, but only if the pane is found | as C |
| One needs-you count | unchanged (problems stay in the window) | Monitor count is a second number | problems are needs-you rows | pane would grow its own "limited" count | as C |
| Places to answer "what runs where" | 2 (Runs, Fleet) | 2 (Runs, Monitor) | 1 (Runs) | 2 (Runs, Capacity) | 1 |
| UI moved / risk | none | small | medium: new Settings section, strip, 1 decoder field | large: third home for quota after Usage and Monitor > Providers | medium |
| Breaks | nothing | "fleet" command retargets | "fleet", key id, 5 buttons, widget id retarget; snapshots 65*, live-11 | same as C plus Usage/Monitor overlap | as C |
| Launch card / op plan | no help | no help | filter only | natural chooser | chooser later, same rows |

Findings that decide it:
- D's premise ("the launch card and op plan choose where work runs") is false in the app today.
  The launch card's `who` is agent, model, effort, account (MissionLaunch.swift:152-189, :569-573)
  and it only queues locally (:358); `launch --max-budget-usd` refuses fleet and managed targets
  (CLAUDE.md, launch entry). The plan sheet shells `op plan --json` only
  (OperationPlanContract.swift:25); `op start --node` is CLI-only and has never run against real
  hardware. A Capacity pane would be a chooser with nothing to choose for.
- D also duplicates: provider headroom already has the Usage pane and Monitor > Providers
  (`observe` capacity collector, observe.go:640-652). A third quota screen repeats the "eleven
  surfaces list runs" problem from proposal 04.
- A and B are the two options the owner already rejected, and the code confirms why: A is the
  live-11 capture; B has no configuration affordance and adds a second count.
- C's hypothesis holds in the core (internal/execsurface/execsurface.go:1-29, merge.go:23, :54)
  but is not yet true in the client: Swift discards `node`. That is a one-field additive fix.

## 4. Recommendation: E (C now, chooser later)

Runs pane, zero nodes (today). No strip, no "This Mac" chip, no mention of nodes:

```
Runs                                   [ Now | Finished | Swarms ]      Runner settings
Waiting on you (0)   Running (0)   Queued (0)
No runs right now.
```

Runs pane, two nodes registered:

```
Runs                                   [ Now | Finished | Swarms ]      Runner settings
Running on:  (All 5)  (This Mac 3)  (studio 2)  (cloud-agents 0, not reachable)   Manage...
Waiting on you (1)
  ! cloud-agents has not answered 3 checks in a row                 [Open settings]
Running (4)
  Commandem   executing   add --json to pair         This Mac
  Pathem      executing   bump registry lockfile     studio       [Stop]
Queued (1)
```

- Chips filter all three segments. A chip shows name, live run count, and reachability in words.
- Each run row gains a trailing location only when a non-local surface exists.
- "Manage..." opens Settings > Run locations. The strip never hosts add or remove.

Settings > Run locations (new section in the "App & Devices" group, beside Mobile: both hold
credentials for another device; Profiles is already the longest page, capture live-05).

```
Zero nodes                                   Two nodes
Run locations                                Run locations
  This Mac                                     This Mac        heavy builds at once: 2
    heavy builds at once: 2  (automatic)       studio          Outpost node   reachable   2 runs
  Runs can also execute on a machine you         workers: 4    added 2026-11-02   [Remove]
  own, or on Anthropic's hosted agents.        cloud-agents    Managed Agents   not reachable
  [Add a machine...]  [Add hosted agents...]     budget per session: $2   agent: linked
                                                 "token expired"  [Re-register...]  [Remove]
                                               [Add a machine...]  [Add hosted agents...]
```

- This Mac's row is real content with zero nodes (`slot status --json` returned 2, source
  "default (128 GB RAM, 12 performance cores)"), so the section is never an empty room.
- First build of "Add..." is a sheet that composes the exact `commandem fleet add` command and
  copies it. Do not build a token text field first: tokens are secrets and the CLI takes
  `--token-file`. A real form is a later step with its own review.
- Show what the CLI already returns and the window discards: stale, readiness, slots, budget.

Naming afterwards. "Fleet" stops being a place or a noun for runs. The `fleet` verb, the
"fleet" command string, the key action id and JSON keys stay (frozen contracts).

| Now | Proposed |
|---|---|
| Fleet window; palette "Fleet (nodes, swarms)"; Tools "Fleet..." | removed; palette "Run locations (Settings)" |
| "Nodes & surfaces"; "Fleet nodes" | Run locations; kinds "This Mac", "Outpost node", "Managed Agents" |
| Home "Fleet" section and widget; "+N more in Fleet"; "Fleet..." button | "Runs"; "+N more in Runs"; "Runs..." |
| "Plan fleet", "Dispatch fleet (N)", "fleet in flight" | "Plan swarm", "Start swarm (N workers)", "swarm running" |
| notification kind "Fleet runs", tag "FLEET" | "Runs on other machines", "REMOTE" |
| "Fleet terminal" | "All-projects terminal" |
| "fleet-wide", "your fleet", "the full fleet" | "all projects" |
| "fleet orchestrator" | "the orchestrator" |

Migration, in order (each lands alone; 1-2 change no behaviour):
1. Guard: a test listing every user-visible "Fleet" string with its meaning; RED today.
2. Decode `node` in `AgentRunJSON` (additive, optional). Test with a namespaced fixture run.
3. Renames from the table (strings only). Keep `ProductWorkspace.fleet` until step 8.
4. Settings > Run locations, read-only plus command sheets. New `SettingsSection` id
   "run-locations"; ResetCompletenessTests if it adds any @AppStorage key. Snapshot zero and two.
5. "Running on" strip in Runs > Now. One `fleet --json` read on pane open; poll (30s, not the
   window's 3s) only while nodes exist. Probe test that zero nodes renders no strip view.
6. Needs-you rows for node problems (after decision 1). Go change in inbox, with a fixture
   where a node has 3 consecutive failures. Then remove Home's "Fleet nodes" chips only after
   confirming the same runs appear in needs-you with "Stop this run" available.
7. Swarms segment lands (proposal 04 step 9). "Active swarms" strip moves with it.
8. Retarget "fleet" and key id "fleet" to Runs; "fleet:swarms" to Runs > Swarms; Home widget
   id "fleet" keeps its stored id. Delete FleetWindow and FleetAreaView's Overview; move
   FleetAreaTests and FleetLoadHonestyTests coverage to the strip and the Settings section.
   Drop Monitor's "Fleet nodes" scope button when its count is zero.
9. `make snapshots`, `make live-snapshots`, and `make soak` three times on a quiet machine.
10. Later, separately: a "Runs on" row in the launch card reusing the strip's row model, once
    `launch` accepts a node or managed target.

## 5. Not verified

- No node or managed surface is registered, so every 1-3 node layout here is a drawing. Real
  reachability errors, stale flags, and managed sessions waiting on approval were never seen.
- Whether a stale node reaches the Go inbox today: I read inbox.go's run fold-in only.
- Whether a managed session's approval can be answered from any app surface.
- `fleet --json` cost with unreachable nodes on the pane-open path (30s timeout in today's code).
- live-13 was not opened. Web and iOS "Fleet" screens were not inventoried.
- The strip's render cost is a HYPOTHESIS until step 5's probe and step 9's soak exist.
- "Beside Mobile" versus "inside Profiles" is a judgement, not a measurement.

## 6. Owner decisions

1. When does a node problem count as needing you?
```options
After 3 failed checks in a row (recommended: the existing stale rule, no noise from one blip)
Only when work is queued for or running on that node
Never; show it on the strip and in Settings only
```
2. The word "Fleet" in the app.
```options
Remove it everywhere; say Runs, Swarm, Run locations, all projects (recommended)
Keep it for one meaning only: all registered projects
Keep it as the name for remote machines
```
