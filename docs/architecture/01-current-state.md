# 01 — Current-state map (facts only)

Repo `/Users/scarcrux/Code/Commandem`, main at `f30ffea7f`; installed binary `v1.1.0-5867-g91b0edc1c`. Measured 2026-11-12 ~18:45-19:00.
Abbreviations: `C/` = `cmd/commandem/`, `I/` = `internal/`, `M/` = `menubar/Sources/CommandemMenuBar/`, `S/` = `~/Library/Application Support/commandem/`.

**Grades.** MEASURED = read off this machine today. CODE = read in source at the cited line. NOT TRACED = named but not followed to the end. Every timing below was taken with load average 16 on 16 cores (parallel Swift builds and test runs were live), n=1 or 2. Treat timings as SOFT; byte counts, row counts and exit codes are load-proof.

---

## 1. State inventory

### 1a. Core entity stores

| Store | Format / schema | Writer(s) | Reader(s) | Lock | Cap / retention | Size today (MEASURED) | Identity key | References out |
|---|---|---|---|---|---|---|---|---|
| Registry `S/projects/*.toml` | TOML, one file per project | `I/registry` (add/rename/workbench new) | everything via `I/registry`, `I/snapshot` | `store.WriteAtomic` | none | 76 files, 304 KB; 1 duplicate name, 1 duplicate working_dir | project **name** (file name) + `working_dir` | manifest by path |
| Manifest `<repo>/commandem.toml` (roadmap: `[[mission]]`, `[[mission.task]]`, `[[mission.comment]]`, `[[campaign]]`, `[[experiment]]`, `[op]`, `[policy]`) | TOML in the git tree; no schema version | `roadmap`, `manifest --write`, `policy add`, `experiment`; **agents edit it directly** (standing directive) | `I/registry`, `I/roadmap`; Swift reads it directly in `M/ExperimentsView.swift:270` | `S/roadmap_locks/` (1,062 lock files) | none | Commandem: **4.33 MB**, 1,005 Missions, 1,730 tasks, 2,623 comments, 26 experiments. All 67 readable manifests: **49.0 MB**, 11,576 Missions, 19,616 tasks, 29,920 comments, 286 experiments, 206 campaigns. 9 registered projects have no manifest | `m-<hex>` (manifest.go:344), `t-<hex>` (14,146 of 19,616 tasks carry one) | GitHub issue number; gate by Mission ref |
| `S/agents.json` | JSON, schema 2 (agents.go:162) | `I/agents.Store.mutate` from runner, autopilot, orchestrate, approve, kill, chat | `queue`, inbox, observe, triggers, activity; **Swift directly** (`M/MissionDoneEvidence.swift:36-60`) | flock `.lck`, reload under lock | terminal runs capped at 200 (runs.go:700); in-flight never dropped | 450 KB; **19 runs** (11 failed, 6 done, 2 killed); `agents` map **681 entries** vs 76 projects | run `<unix>-<12hex>` (runs.go:401); State keyed by project name | `project` (name), `session_id`, `mission_ref`, `swarm_id`, `gate_contract_id` |
| `S/runs_archive.jsonl` | JSONL | `I/agents/archive.go` | queue history; Swift directly (same file as above) | `.lck` | 5,000 (archive.go:46) | 960 KB, 228 rows, last write Nov 5 | run id | project name, session |
| `S/receipts.jsonl` + `receipts.jsonl.archive-*` | JSONL, no version field | `agents.AppendReceipt` from **5 files only**: runner.go (6 sites), autopilot.go:1031, orchestrate.go:640 and :1695, agentq.go:378 and :395 | `queue --receipts`, inbox (`RecentReceipts(200)`, inbox.go:172), observe, debrief, activity, week; Swift directly | `.lck` | active file rotates at 500 lines into a new archive segment (receipt.go:266-270); segments are **never deleted**; readers glob all segments (receipt.go:317) | active 3 rows / 9.7 KB; one archive 500 rows / 883 KB spanning Sep 9 - Nov 7 | **none of its own**; optional `run_id` | project name, `run_id`, `session_id`, `mission_ref`, `swarm_id`, `branch` |
| Gates `<repo>/.commandem/gates/*.json` | JSON, schema 1 (`I/gatecontract/types.go:10`) | `gate` verb, agents | `gate`, runner, approve, `I/operationintegrate`, `I/chatchecks`, launch | file | none | 254 files across 12 registered projects (24 in Commandem; the rest are worktree copies) | gate id + authored revision | Mission ref |
| Evidence `<repo>/.commandem/evidence/` | hashed files | `gate preflight` | gate, debrief | — | none | **0 files in every registered project** | — | gate |
| `S/operations/` | JSON, schema 5 (operation.go:66) | `op` | `op`, week | flock | none | **directory absent**: no Operation has ever been staged here | `op-<unix>-<hex>` | Missions, lanes, gate revisions |
| `S/swarms/` + templates | JSON, schema 1 (swarm.go:35) | `swarm`, orchestrate | `swarm`, queue | flock | none | **directory absent** | `sw-<unix>-<hex>` | run ids |
| `S/chat-checks/` | per-attempt records (`I/chatchecks/scope.go:47`) | chat proxy on explicit owner action | `I/projectdashboard` | reserved sequence | none | **absent** | reserved sequence | Mission check, session |
| `S/session_anchors.jsonl` | JSONL (`I/sessiongraph/sessiongraph.go:58`) | sessions/roadmap ref paths | `I/missionstep`, sessiongraph | — | — | **absent** | session id | Mission |
| `S/session_lineage.jsonl`, `session_graph_*_features.json` | JSONL / JSON | `I/sessiongraph` | chatsearch, Matrix | — | — | 36 rows; feature caches 1.7 MB + 3.0 MB + 27 KB, last written Sep 26 - Oct 13 | session id | cwd |
| Provider transcripts `~/.claude/projects/<encoded-cwd>/`, `~/.codex`, `~/.gemini` | vendor-owned | vendor CLIs | `I/sources/{claude,codex,gemini}` | — | vendor | not measured | session id; **keyed by cwd** | — |

### 1b. Attention, health and signals

| Store | Schema | Writer | Reader | Cap | Size today | Key |
|---|---|---|---|---|---|---|
| `S/state.json` (ack, snooze, attention timestamps) | 1 | ack/snooze verbs | status, stream, inbox | — | 4.4 KB; 14 acked, 4 snoozed, 10 timestamps | project **name** |
| `S/health.json` | 1 (health.go:107) | `health` | health, observe | **none; rewritten whole** | **7.26 MB; 1,209 project entries vs 76 registry files** | project name |
| `S/monitor.json` | file stamped 1; code constant is 2 (monitor/state.go:30) | `monitor`, stream `--monitor` | observe, rules | — | 27 KB, 3 projects | project name |
| `S/check_state.json` + `history.jsonl` | 1 | daemon, `check` | status, activity | — | 13 KB / 23 reports; 497 rows | project name |
| `S/snapshot-cache.json` | 1 | `I/snapshot` via stream | every `status`-shaped read | 5 s TTL | 72 KB | — |
| `S/approvals/` | files | chat gate | stream, inbox, observe | 256 files (readonly.go:15) | 0 | approval id + socket |
| `S/policy.toml`, `permissions.json` (grants), `settings.toml`, `run_caps.json` | TOML / JSON | policy, prefs, approval cards | policy, agents | — | 4.6 KB, 15 KB, 510 B, 193 B | pattern; grant id |
| `S/policy_audit.jsonl` | JSONL | every gate decision | `policy audit`, evidence | **no cap found** | 607 KB, 2,403 rows | none (joined to runs by time window) |
| `S/privacy_receipts.jsonl` | 1 | privacy gate | observe (`privacy:<decision>`) | 500 | 244 KB, 500 rows (at cap) | decision id |
| `S/ratelimit.jsonl`, `claude_usage.json`, `usage_fleet_tokens.json`, `claude_window_shape.json`, `codex_activity_cache.json` (1.16 MB) | mixed | chat/agents, usage | usage, observe capacity, runner pause | ratelimit 1,000 | 201 KB / 1,000 rows (at cap) | provider + account |
| `S/interaction_go.jsonl`, `interaction_events.jsonl`, `interaction_notifications.jsonl` | 1 (events.go:28) | Go approval path; Swift app; notifier | `metrics` | 20,000 lines (events.go:29) | 11.5 MB / 22,361 rows (**over its 20,000 cap**), every row `family=approval`; 1,174; 3,841 | event id; project_id, session_id, approval_id |
| `S/triggers.toml`, `notification_outbox.jsonl`, `deploy_alerts.json` | TOML / JSONL | user; triggers | triggers, notify | — | 868 B; 98 rows | rule name |
| Reminders (`I/agentreminders/store.go:28`) | 1 | `reminders` | notify, inbox | — | store file not located in `S/` | `owned:<id>` |

### 1c. Messaging

| Store | Schema | Writer | Reader | Cap | Size today | Key |
|---|---|---|---|---|---|---|
| `S/announce/` (mailbox) | — | `announce` | **Swift app drains it** | TTL | 0 files | note id |
| `S/announce_named/` | 1 | `announce --to` | **Swift directly** (`M/NamedAnnounceStore.swift`) | 512 stored, 7 d | 513 files, 2 MB (at cap) | note id + idempotency key |
| `S/announce_receipts/` | 1 | **Swift app writes** delivery outcomes | `announce --history`; Swift (`M/AnnounceReceiptStore.swift`, `M/MessagingHistory.swift`) | 500 (receipt.go:23) | 500 files, 2 MB (at cap) | correlation id; lane; project |
| `S/announce_deferred/`, `announce_names.json` | 1 / 2 | announce | announce, app | 256 / 128 | 6 files; 6.5 KB | name and durable lane key |
| `S/board/board.jsonl` + `board_read.json` | JSONL | `tell`, handoff, assist | `board`; **Swift directly** (`M/MessagingHistory.swift`) | **none found** | 2.97 MB, 3,100 rows | none per note found; project name |
| `S/a2a_ledger.jsonl`, `S/a2a/` | JSONL | `a2a` | `a2a log`, evidence | — | 2 rows; 2 files | correlation |
| `S/steer/` | files | `steer` | autopilot | 2 h expiry | 6 files | project or run id |
| `S/memory.jsonl` | JSONL | `remember`, post-commit hook | recall, brief, seed | **none found** | 5.08 MB, 3,739 rows | `mem-<hex>`; project name; `commit:<sha>` |
| `S/context_manifests/` | 1 | chat request boundary | `context-inspect` | — | 12,737 files, 93 MB | run or session id + turn |
| `S/audits.jsonl`, `structured_reviews/` | JSONL / JSON | `audit`, `review --structured` | review card | — | 13 rows; 3 files | HEAD sha + diff hash. **No Mission or run field** |
| `comments.jsonl`, `deploys.jsonl` (activity sources) | JSONL | `comment`, `deploy` | `activity` | — | neither file exists in `S/` today | activity event id |

### 1d. Experiments (owner addition)

| Store | Format | Writer | Reader | Size today | Key | Links |
|---|---|---|---|---|---|---|
| `[[experiment]]` in each manifest (+ `[[experiment.criteria]]`, `[experiment.owner_approval]`) | TOML; "sole experiment store" per CLAUDE.md | hand / agents | `experiment --list/--show` (`I/experiment`, 5 non-test files, ~1.7k LOC; index schema 1), week, roadmap, board, `op plan`; Swift reads the manifest itself (`M/ExperimentsView.swift:270`) | Commandem: 26 experiments, 69 criteria, 16 with an approval table. 286 across the registry, **all of them the same 26 copied into 10 worktree manifests** | experiment **name**, or `Project::name` | Mission/Campaign links are **derived by projection**, not stored as ids. No `ExperimentID`/`ExperimentRef` field exists on `AgentRun`, `Receipt` or any Go struct (grep: none) |
| `S/measurements.jsonl` (`measure`) | JSONL (`I/ctxeval/ctxeval.go:113-121`) | `measure --execute` | `measure --history`; snapshot in `docs/data-measure-history.jsonl` | 274 KB, 1,064 rows, last write Oct 15; plus a `.bak` | `run_id` (a measure run; whether it ever equals an `AgentRun` id is NOT TRACED), artifact, model | none to Mission, experiment or receipt |
| `S/measure-runs/` | files | measure | — | 10 files | — | — |
| `S/research-archive/` | free-form study trees | scripts and agents, outside any Go writer found | none in Go found | **4,040,186 files, 140 GB**, 92 top-level studies | directory name | none |
| `S/orchestration/` | free-form (handoff JSON/MD, scripts, per-lane dirs, `push*` locks) | agents | none in Go found | **1,045,299 files, 167 GB**, 198 top-level entries | directory name with date suffix | none |
| `S/private-evidence/` | files | — | — | 17,311 files, 1.0 GB | — | — |
| `docs/data-*`, preregistrations | committed files | agents | humans; `scripts/context_audit.py` | 112 `data-*` files (94 jsonl, 9 json, 8 md, 1 txt); 10 prereg docs; `docs/` is 850 files, 17 MB | file name | referenced from manifest by path |
| Labelled corpora + accuracy gates | Go test fixtures; `contract/*corpus*.json` (2) | hand | `go test` | 31 test files; 20 distinct `Test*Precision/Accuracy/EscapeRate` functions | test name | none |

Spend and approval for an experiment are **manifest text** (`owner_approval` date/quote/scope/source, a cap). CLAUDE.md states the cap "is not actual spend enforcement". Nothing joins an experiment's actual runs to `receipts.jsonl`.

### 1e. Swift-side state (not preferences)

`~/Library/Preferences/com.scarcrux.commandem.menubar.plist`: **614 keys**, 55 KB. Per-entity state families (MEASURED key counts): `chatMode.<p>` 85, `tab.<k>` 63, `chatModel` 59, `chatEffort` 57, `chatWorkbench` 53, `chatAgent` 39, `chatLiveSessionByPane` 31, `agentAccount` 30, `chatLiveSessionByProvider` 23, `chatLastRead` 21, `chatPickByProvider` 19, `chatLiveSession` 15, `chatPick` 13, `chatDraft` 3 (12 KB), `chatInterrupted` 3, `newsLastRead` 2. All keyed by project **name** or pane. Source has 287 `@AppStorage` declarations and 276 distinct literal key names.

Swift-owned files in `S/`: `chat_processes.json` (+6 stray `.sb-*` temp copies), `chat_open_tabs/` (8), `chat_relaunch/` (1), `app_lifecycle_state.json`, `autocontinue_outcomes.jsonl` (190 rows), `chat_events.log` (3.6 MB), `interaction_events.jsonl`, `render_storms.log`, `switch_timings.log`, `update_watch.log`, `mood_updates.log`, `hang_samples/`.

### 1f. Debris (MEASURED)

- `S/` is **318 GB**; 307 GB of that is `research-archive` + `orchestration`. `codex-accounts/` is 10.4 GB.
- ~110 MB of loose July diagnostics at top level (`before_switch.txt` 45 MB, `after_switch.txt` 41 MB, a 47 MB git bundle).
- `~/Library/Preferences` holds 148,953 entries; **66,914** match `commandem|polaris` (test and harness domains: `commandem.debug.raw-driver.*` 1,229, plus per-test suites).
- `~/.commandem-perf.log` is **107 MB** and is being appended by test binaries (`fake-commandem`, `fixture-cli` lines) as well as the real app.

---

## 2. Identity and links

### 2a. Ids

| Entity | Format | Minted at | Stable under rename? |
|---|---|---|---|
| Project | **name** (registry file name); `working_dir` is the second key (snapshot merges sources by it) | registry | No. `registry.RenameProject` (rename.go:26) migrates the registry entry, groups and ack/snooze. NOT migrated by that function as far as traced: `agents.json` State map and run `project`, receipts, `health.json`, board, memory, announce receipts, signal ids, and every per-project UserDefaults key. Evidence of the drift: 681 State entries and 1,209 health entries against 76 projects |
| Workbench | its own registered project (`Commandem-claude-1`) with its own manifest copy | `workbench new` | n/a; a run in a workbench carries the workbench's name, not the base project's |
| Mission | `m-<hex>` | manifest.go:344 | Yes within a manifest. Legacy `#n` refs still exist (spec 16) |
| Task | `t-<hex>` | roadmap writer | 72% of tasks carry one (14,146 / 19,616) |
| Campaign / theater | name | manifest | name |
| Run | `<unix>-<12hex>`; remote `<node>:<id>` | runs.go:401 | Yes |
| Session | provider-issued; namespaced per agent by `ChatSessionStoreKey` | vendor CLI | Breaks on folder move (transcripts keyed by cwd) |
| Receipt | **no id** | — | — |
| Signal | composed at read time: `run:<id>`, `receipt:<id>`, `approval:<id>`, `service:<project>`, `attention:<project>:<reason>`, `stableSignalID("health", project, check)` (observe.go:262-897) | `C/observe.go` | project-name based; not persisted anywhere |
| Gate | contract id + revision | gate file | Yes |
| Swarm / Operation | `sw-<unix>-<hex>` / `op-<unix>-<hex>` | swarm.go:283, operation.go:381 | Yes; zero instances exist |
| Announce note / lane | correlation id; lane address re-issued on app relaunch (CLAUDE.md lanes directive) | announce; app | lane address: No |
| Memory | `mem-<hex>` | memory | Yes |
| Experiment | name | manifest | No |
| Activity event | "stable id" per event | `I/activity` | NOT TRACED |

There is no run-id environment variable for children (`COMMANDEM_AGENT_RUN=1` only, agents.go:1598), so a child process cannot stamp what it writes with the run that wrote it.

### 2b. Link coverage (MEASURED)

| Link | Field | Coverage |
|---|---|---|
| live run -> Mission | `mission_ref` | 5 / 19 (26%) |
| live run -> session | `session_id` | 10 / 19 (53%) |
| live run -> gate | `gate_contract_id` | 3 / 19 |
| live run -> budget ledger | `max_budget_usd` + `spent_usd` | 1 / 19 |
| archived run -> Mission | — | **0 / 228** |
| archived run -> session | | 127 / 228 (56%) |
| receipt -> run | `run_id` | active 3 / 3; archive **166 / 500 (33%)** |
| receipt -> Mission | `mission_ref` | active 0 / 3; archive **4 / 500 (0.8%)** |
| receipt -> session | `session_id` | archive 433 / 500 (87%) |
| receipt -> check result | `check_kind` | archive 15 / 500 (3%): 11 command, 3 gate, 1 none. Outcomes: 11 `not_run`, 2 passed, 1 failed |
| receipt -> cost | `cost_usd` | archive 344 / 500 (69%); active 0 / 3 |
| receipt -> branch | `branch` | archive 62 / 500 (12%) |
| receipt / run -> swarm | `swarm_id` | 0 |
| Mission -> gate | gate files | 24 gates for 1,005 Missions in Commandem |
| Mission -> issue | `issue` | 11,619 `issue =` lines registry-wide |
| Mission -> Mission | depends | 398 lines registry-wide |
| task -> run / actor / time | — | field does not exist |
| experiment -> run / receipt | — | field does not exist |
| audit / structured review -> Mission or run | — | field does not exist |
| policy decision -> run | — | joined by time window (`evidence` verb) |

### 2c. Reachability (hops; "name" = joined on project name; "—" = no path)

| from \ to | Project | Mission | Run | Session | Receipt | Gate result | Experiment |
|---|---|---|---|---|---|---|---|
| Project | — | 1 (manifest) | 1 name | 1 cwd | 1 name | 2 | 1 (manifest) |
| Mission | 1 | — | reverse scan on `mission_ref` (26% / 0%) | via run, or anchors (file absent) | reverse scan (0.8%) | 1 if a gate is bound (2%) | text only |
| Run | 1 name | 1 if set | — | 1 if set | reverse scan on `run_id` (33% historically) | embedded when gated | — |
| Receipt | 1 name | 1 (0.8%) | 1 (33%) | 1 (87%) | — | embedded (3 of 500) | — |
| Session | cwd | anchors (absent) | reverse scan | — | reverse scan | — | — |
| Signal | name | — unless it is a run signal | 1 for `run:` | — | 1 for `receipt:` | — | — |
| Experiment | 1 | derived | — | — | — | — | — |

---

## 3. Data flows for the six questions

Timings n=1-2 at load 16. The app's status feed is a stream; everything else is a subprocess per poll.

| Question | Computed by | From | How the Mac app gets it | Swift call sites | Cadence (CODE) | Payload / wall (MEASURED) | Cache | On partial failure |
|---|---|---|---|---|---|---|---|---|
| Status / attention | `I/snapshot` + `I/rules` in the `stream` child | registry, git, gh, claude/codex/gemini, vscode, agents.json, approvals, monitor, board | **stream event** (`stream --interval 3s --monitor --deploy-alerts`, `M/CommandemStream.swift:51`) | 1 stream; plus 10 `["status"...]` literals in 8 files | 3 s | `status --json` 100 KB, 0.07 s warm | `snapshot-cache.json` 5 s; stale-while-revalidate | per-source error event; Swift decodes projects lossily |
| Run list | `C/agentq.go` `queueOnce` + `I/execsurface` | agents.json, receipts, fleet nodes | subprocess `queue --json` | **18 literals in 13 files** (queue, `--run`, `--receipts`, `--timeline`) | 2 s (RunMonitor), 2-20 s (Home `pollFast`), 30/60 s (ProgressWatch), 3 s (Receipts) | 53 KB, 0.06-0.08 s; `--receipts` 61 KB | 3 s live-activity cache (agentq.go:1182) | Home keeps last runs and marks the read failed (HomeCommandCenter.swift:1638) |
| Needs you / inbox | `C/inbox.go` (1,100 LOC, in cmd) + `I/nextitem` | approvals, agents.json, receipts (last 200), fleet, roadmap sync conflicts, reminders, gh | subprocess `inbox --next --json --no-prs` | 5 literals in 4 files | 60 s (NeedsYouStore.swift:138) + on demand | 4.1 KB, 0.17 s; `inbox --json` 156 B | none | per-source status in the payload |
| Roadmap / board | `I/roadmap` over every manifest | all `commandem.toml` | subprocess | **43 literals in 8 files** | 5 s (RoadmapBoardView), manifest-watch interval (RoadmapView) | `roadmap --json` 50 KB, **exit 1**, 1.27 s; `roadmap --board --json` **3.09 MB, exit 1**, 0.58 s; `roadmap Commandem --json` **4.75 MB**, 0.53 s | none | one unparseable manifest (`scar-axr-mechanical`) makes the fleet-wide reads exit 1 with a full payload on stdout. What the Swift decoder does with exit 1 was NOT TRACED here; report 03 says it shows an empty board |
| Observe / signals | `C/observe.go` (943 LOC, in cmd; no `internal` package) | runs, approvals, fleet, usage, monitor, health.json, board, receipts, privacy receipts | subprocess `observe --json` | 2 literals in 2 files | 30 s (MonitorDialog) | **414 KB**, 0.88 s | per-source TTL (observe.go:228) | per-source error and freshness in the payload |
| Activity | `I/activity` | git log, receipts, check history, deploys, comments, fleet receipts | subprocess `activity --json`; per project `activity <p> --news-json` | 3 + the news transport | 10 s (SidebarActivity) | 11.8 KB, 0.24 s | none | stderr note |

Other heavy reads: `week --json` 566 KB, **6.58 s**. `projects --json` emits Go field names in PascalCase (`WorkingDir`, `CheckCommand`): the struct has no JSON tags.

---

## 4. Process model (MEASURED by `ps` and `launchctl`)

| Process | Count now | Parent | Owns | Coordinates through |
|---|---|---|---|---|
| Commandem.app | 1 | launchd | windows; UserDefaults; announce drain and delivery receipts; chat process ledger; relaunch journal | `.app-running.lock`, `.singleton.lock` |
| `commandem stream` | 1 | app | snapshot, monitor checks, deploy alerts | snapshot cache; binwatch self-exit |
| `commandem chat` proxies | 4 (each with a vendor CLI child) | app | one live session each | per-project agent lock; quota flock; approvals socket |
| `commandem daemon` | 1 | launchd KeepAlive | periodic checks; deployment cap enforcement | `daemon.lck`; `check_state.json` |
| `commandem web` | 1, bound `0.0.0.0:7375` | launchd | HTTP API, push | token file; devices.json |
| `commandem runner` | **0** | — | queue drain | stop sentinel; quota flock |
| `commandem notify` | 0 (not installed) | — | — | — |
| `commandem slot run` | 5 | hooks / agents | build slots | flock under `S/slots/` |
| launchd one-shots | `clis`, `announce-release-deferred` | launchd | — | — |

Coordination is by per-file flock (`*.lck` beside each store), sentinels (kill, `ui.lock`), one approvals unix socket per pending gate, and files the app polls. There is no process that owns state in memory; every reader re-parses files.

**Subprocess spawns.** `M/CommandemExec` is the choke point: 361 `capture` + 33 `captureRaw` call sites = 394; 34 `Process()` sites in 27 files; 15 files spawn `git`. Live sample from `~/.commandem-perf.log`, 90 s window: **146 spawns = 97 per minute**, children summing 16.5 s of wall (18% of one core). This is an UPPER BOUND and confounded: test binaries were writing to the same log during the window (`fake-commandem*` lines). The real-binary floor inside it: `activity <project> --news-json` 42 times (28 per minute). Over the last ~42,000 logged spawns that one verb is 52% (22,151). Slow tails in the same log: `health --json` p50 1.3 s, max 105 s; `tokens --all-agents` p50 1.7 s, max 41 s; `roadmap --json` p50 0.48 s, max 12 s.

---

## 5. Policy placement (domain logic outside the Go core)

Verified in source:

| # | Where | What the shell decides | Go owner that exists |
|---|---|---|---|
| 1 | `M/MissionDoneEvidence.swift:30-62` | Decodes `agents.json`, `runs_archive.jsonl`, `receipts.jsonl` itself, picks the newest run for a Mission, maps check outcome to a verdict (`"passed","vacuous" -> .unverified`), and enforces its own schema ceiling (`<= 2`). It reads `receipts.jsonl` only, **not the archive segments**, so today it sees 3 receipts of 503 | `I/debrief/verdict.go`, `I/missionstep` |
| 2 | `M/BranchReviewDialog.swift:364, :403`; `M/ConflictResolveSheet.swift:146, :241` | Runs `git merge --no-edit`, `git branch -D`, `git checkout <side> --`, `git merge --abort`: the review verdict is executed by the shell and recorded nowhere | `I/workbench` land; `I/operationintegrate` |
| 3 | `M/CommandemStream.swift:783-800` `attentionReasonFromSnapshot` | Re-derives the attention reason with its own precedence (PR review first, then agent phase) | `rules.AttentionReason` / `rules.Urgency` |
| 4 | `M/NeedsYouStore.swift:105-127` | Merges recovery rows into the inbox list by urgency, filters hidden ids, owns the "48 hours" wording | `C/inbox.go:252`, `I/nextitem` |
| 5 | `M/PolicySettingsPane.swift:97-140, :196-205` | Hard-coded command catalogue with `hardFloor: true` flags, and an effective-tier precedence (ask > allow or lift > deny) | `policy.HardFloor()`, `policy test` |
| 6 | `M/AnnounceReceiptStore.swift`, `M/NamedAnnounceStore.swift`, `M/MessagingHistory.swift` | The app is the **writer of record** for delivery outcomes and reads `announce_named/`, `announce_receipts/`, `board.jsonl` directly | `I/announce`, `I/board` |
| 7 | `M/ExperimentsView.swift:270` | Reads `commandem.toml` directly | `experiment --list --json` |
| 8 | `M/PlanMissionsDocument.swift:340` | Mission progress fraction | `I/roadmap.Progress` |

Carried from the designs, not re-read: `wipSoftLimit = 5` as a Swift constant (spec 16); Runner liveness cannot be stated because no Go fact exists (spec 12 R1).

Candidates found by grep, NOT read: 6 non-fixture Swift files branch on `vacuous`/`check_outcome` (ChangeReviewCard, DebriefDoc, ReceiptsView, SwarmsModel, CommandemMonitor, MissionDoneEvidence); 25 files switch on run-phase string literals; 21 files do usage/headroom arithmetic.

**Same mapping implemented more than once.** `web/src/format/labels.ts` (432 lines, 28 exported formatters) maps attention reason, run phase, inbox kind and action, Mission status and due, swarm status and verdict to words. The Mac app maps the same vocabularies across the 25 phase-switch files; iOS has its own in 4 files; `rules.Suggest` emits 13 sentences in Go (spec 12 T1). Four copies of one label table, none generated from another.

---

## 6. Verification and budget paths

| Path | Verify mechanism | Where the check runs | Receipt written? | Turn / budget cap | Ledger |
|---|---|---|---|---|---|
| chat (app, web, CLI) | none by default; `I/chatchecks` on explicit owner action | a frozen checkout (check.go:238) | **No** (`AppendReceipt` is never called from a chat path) | none per chat found; quota flock; rate-limit events | `ratelimit.jsonl`; `chat-checks/` (absent) |
| ask / approve (`C/agentq.go`) | `VerifyCmd` (agentq.go:354-355); outcome gate when bound | **the run's own dir** (`gateCommand(ctx, runDir, ...)`) | Yes (:378, :395) with `check_kind` | per-run `max_budget_usd`, fail closed (`I/agents/runbudget.go`) | `spent_usd` on the run in `agents.json`; `cumulative_usd` on the receipt |
| runner | same as approve, plus gate contract | run dir | Yes (6 sites) | per-run cap; `--budget-runs`; `RunnerShouldPause` on quota | same; `run_caps.json` |
| autopilot | `--verify`, `--until`, `--verify-guard`, `--pristine-tests` | run dir or its throwaway worktree | Yes (autopilot.go:1031) | `--max-turns` 25, `--max-budget-usd` 10, cumulative in the loop (`C/autopilot_budget.go`) | in-process sum, then the receipt |
| orchestrate / conduct / recipe fan-out / `swarm run` | `--verify` (+ `--verify-guard`) through `runAcrossProjects` (orchestrate.go:1170) | each worker's throwaway worktree | Yes (orchestrate.go:640, :1695) | per worker; **no aggregate bound** (CLAUDE.md) | receipts; swarm record (none exist) |
| op | dispatch has no verify by design (op_dispatch.go:120-121); the integrator runs the Mission gate **base must fail, branch must pass** | detached scratch checkouts at pinned commits (`I/operationintegrate/gates.go`); stacked suite + verifyguard | via `runAcrossProjects` for the lane; `LaneVerdicts` on the Operation | `Caps.MaxTurns`, `Caps.MaxBudgetUSD` per lane | Operation record (schema 5; none exist) |
| nudge | none | — | **No** (no receipt call in `C/nudge.go`) | turn and budget flags | none found |
| managed agents | none local | Anthropic-hosted | No local receipt found | required session budget, $2 default (`C/managed_fleet.go:33-36`) | not persisted locally ("ManagedSurface runs are never persisted") |

Divergence in one line each: five different answers to "where does the check run" (nowhere, the agent's own dir, a throwaway worktree, a frozen checkout, a detached pinned checkout); base-fails/branch-passes exists on exactly one path, which has never run on this machine; three paths leave no receipt; four separate budget ledgers (run field, in-process sum, Operation record, hosted), none aggregated.

What the data shows about use: of 503 receipts, 18 record any check; 5 passed (2 archived + 3 today), all but 3 by plain command.

---

## 7. Module shape (MEASURED)

| Unit | Files (non-test) | LOC |
|---|---|---|
| `cmd/commandem` | 415 (+659 test files, 132k test LOC) | 121,124 |
| `internal/*` | 903 across 217 packages | 214,553 |
| `M/` Swift target | 595 | 213,793 |
| `web/src` | — | 8,397 |

- `cmd/commandem` is one package that imports **189 of 217** internal packages.
- Largest internal packages: `agents` 25,122; `collabsync` 18,204; `agentdef` 5,036; `platformimport` 4,329; `llm` 3,816; `registry` 3,382; `announce` 3,275.
- `I/agents` imports 47 internal packages and is imported by 17. It holds the run store, receipts, budget, chat proxies and every engine adapter. `I/rules` imports `I/agents`.
- `I/snapshot` imports 29 internal packages.
- Fan-in: `support` 84, `store` 71, `registry` 27, `secrets` 26, `privacy` 18, `agents` 17, `roadmap` 10.
- Fattest cmd files: cobracmd 2,437; verbs 2,288; mcp 2,158; agentq 1,999; web_chat 1,976; web 1,902; orchestrate 1,872; roadmap 1,736; status 1,551; sessions 1,519; runner 1,327; inbox 1,100; observe 943.
- Domain logic with no internal owner: signals (`C/observe.go`), needs-you (`C/inbox.go`), queue assembly and approve execution (`C/agentq.go`), the fan-out core `runAcrossProjects` (`C/orchestrate.go`), runner loop (`C/runner.go`), every receipt construction site (all five are in cmd), fleet attention (`C/fleet.go`).
- Not imported by cmd at all: `swarmmerge` (3,248 LOC), `receiptstudy`, `simulation`, `telemetry`, `longrun`, `claudemdaudit`, among 29.
- Largest Swift files: Snapshot 9,944; CommandemChat 8,236; CommandemWindow 7,342; RoadmapView 5,721; ChatTranscriptDoc 4,769; RoadmapBoardView 3,526. CLAUDE.md's layout block still says CommandemWindow is 1,250 LOC.

---

## 8. Contracts

**Versioned and tested across the boundary:** `contract/vocab.json` (Go and Swift tests); stream `SchemaVersion = 2` (stream.go:53); `ChatSchemaVersion = 7` (chat.go:89); `contract/tokens.json` with generated `DesignTokens.{cs,kt}` and `tokens.css`; `agent_display.json`; `continuation_corpus.json`; `refusal_markers.json`; 32 files in `contract/schema`; generated clients under `contract/gen/{swift,kotlin,typescript}` (`web/src/api/types.ts` is generated); 47 CLI golden files.

**Untyped across the boundary:**
- The Mac app decodes **69 distinct `--json` verbs** through 340 `JSONDecoder`/`decodeJSON` sites and 127 `JSONSerialization` sites, against ~796 hand-written Decodable/Codable declarations (regex count; includes app-local types).
- `projects --json` exposes Go struct field names.
- The app reads eight Go-owned stores as files (section 5), each with a private decoder.
- Signal ids, activity event ids, `fix` and `tier` are not in vocab.
- State-file schema ceilings exist per store (about 95 separate `SchemaVersion` constants); `receipts.jsonl`, `board.jsonl`, `memory.jsonl`, `policy_audit.jsonl` and the manifest carry none.

---

## 9. Fault lines (ranked; no solutions)

1. **Work is recorded, but not linked.** Receipts have no id; 33% carry a run id and 0.8% a Mission. 0 of 228 archived runs carry a Mission. Tasks, audits, reviews and experiments have no run, actor or time field. Every designed feature (dossier, timeline, Review, accountability) is a join over these keys.
2. **The roadmap is one large, git-tracked, agent-edited file, copied per worktree.** 4.33 MB per copy, 11 diverging copies (1,004 to 1,006 Missions), 49 MB parsed fleet-wide. Which copy is true depends on the caller's directory. Single-project read is 4.75 MB of JSON; one bad manifest elsewhere turns the fleet read into exit 1.
3. **Project identity is a mutable name.** Runs, receipts, health, board, memory, signals and ~500 UserDefaults keys join on it. Residue is visible: 1,209 health entries and 681 agent State entries for 76 projects. A workbench is a different "project" from its base, so work done in a lane does not attach to the base project's Missions.
4. **There is no event history; state is overwritten or capped.** Mission status is a bare string with no when or who. Terminal runs cap at 200; receipts roll into segments that at least one reader ignores; announce, privacy and rate-limit logs sit exactly at their caps (500, 500, 1,000). "Failed runs stay until dismissed" has no store to live in; inbox uses a 48 h window instead.
5. **Each feature brought its own store and its own schema constant.** ~95 schema-version constants; ~40 JSONL/JSON stores in `S/`; five designed-and-built stores have zero instances here (`operations/`, `swarms/`, `chat-checks/`, `session_anchors.jsonl`, per-repo `evidence/`). The strictest verification path has never executed on the owner's machine.
6. **Verification and budget differ by entry point.** Five places a check can run, one path with base-fails/branch-passes, three paths with no receipt, four budget ledgers and no aggregate. In the data, 18 of 503 receipts record any check.
7. **The shell holds policy and writes state.** Swift reads eight Go-owned stores directly, decides the done-evidence verdict, executes merges, re-derives attention reasons, hard-codes the floor catalogue and is the writer of record for announce delivery. The label table exists four times.
8. **Reads are subprocess polls of whole documents.** 394 exec call sites; the run list alone is fetched from 13 files on 2-60 s timers; observed up to 97 spawns per minute (confounded upward). 414 KB for signals and 3-4.7 MB for the roadmap are re-encoded and re-decoded per poll. Nothing but status is pushed.
9. **Domain logic lives in `cmd`.** Signals, needs-you, queue assembly, the fan-out core, the runner and all receipt construction are in one 121k-line package that imports 189 packages. `I/agents` is a 25k-line hub with 47 imports that the attention rules depend on.
10. **Experiments sit outside the system.** Lifecycle is manifest text keyed by name; results are 307 GB and 5.1 million files in two free-form trees with no index, no Go reader and no link to runs, receipts or spend. Approval and cap are recorded prose, not enforced facts.
11. **Hygiene is itself a signal of missing ownership.** 318 GB support dir; 66,914 leaked preference domains; a 107 MB perf log that tests write into; `interaction_go.jsonl` over its own cap; `health.json` rewritten whole at 7.26 MB.

---

## 10. Checks against 02 and 03

| Claim | Source | My measurement | Verdict |
|---|---|---|---|
| 5 of 19 live runs carry `mission_ref` | 02:31 | 5 / 19 | CONFIRMED |
| 4 of 500 archived receipts carry `mission_ref` | 02:31 | 4 / 500 | CONFIRMED |
| Manifest 4.3 MB, 1,005 Missions, 1,732 tasks, 2,623 comments | 02:127 | 4.33 MB, 1,005, **1,730**, 2,623 | CONFIRMED (tasks differ by 2; mine is a line-anchored regex) |
| "terminal runs capped at 200 then archived" | 02:145 | Cap is CODE (runs.go:700). On this machine 19 live and 228 archived, so the archive was not filled by the cap; what wrote it was not traced | PARTLY: the "then archived" causal link is unverified |
| Read timings (`roadmap Commandem` 0.60 s / 4.75 MB, board 0.72 s / 3.1 MB, observe 0.68 s) | 02:171-173 | 0.53 s / 4.75 MB; 0.58 s / 3.09 MB; 0.88 s | Sizes CONFIRMED. Timings agree within load noise |
| 29 Swift files name a state file or the manifest | 02:156 | 8 non-harness files actually open a Go-owned store (section 5) | NARROWED |
| "Storage speed is not the convicted problem; stores are small" | 03:10 | True for runs and receipts. NOT true for the manifest (49 MB parsed fleet-wide), `health.json` (7.26 MB rewritten whole) or the experiment trees | PARTLY CONTRADICTED |
| 394 `CommandemExec` call sites | 03:14 | 361 + 33 = 394 | CONFIRMED |
| ~66 `--json` verbs | 03:15 | 69 | CONFIRMED |
| 340 `JSONDecoder` and 127 `JSONSerialization` uses | 03:18 | 340 and 127 | CONFIRMED |
| `queue --json` 0.21-0.23 s; board 1.44 s | 03:32-36 | 0.06-0.08 s; 0.58 s | CONTRADICTED on time (2.5-3x), same bytes (52,882; 3,092,314). Both sets were taken under load; neither is a clean number |
| queue: 13 files, 22 call sites | 03:32 | 13 files, 18 literals | Files CONFIRMED; site count depends on the regex |
| board exits 1 with a complete payload | 03:36 | exit 1, 3.09 MB, one named bad manifest | CONFIRMED. The "app then shows an empty board" half I did not trace |
| health.json 7.26 MB, 1,209 entries vs 76 | 03:41 | 7.26 MB, 1,209, 76 | CONFIRMED |
| `du` of the support dir did not complete | 03:46 | **318 GB** | FILLED IN |
| research-archive: 552,581 files as a floor | 03:48 | **4,040,186 files, 140 GB**; `orchestration/` another 1,045,299 files, 167 GB (not mentioned in 03) | FLOOR WAS 7x LOW; second tree missed |
| `~/Library/Preferences` 148,828 entries | 03:49 | 148,953; 66,914 match commandem/polaris | CONFIRMED |
| "run-receipt rotation rule was not located" | 03:266 | receipt.go:266-270: rotate at 500 lines into a fresh `archive-*` segment; segments never deleted; readers glob them (receipt.go:317) | FILLED IN. Consequence 03 could not see: receipts are unbounded, and the Swift reader skips the segments |
| cmd 415 files / 121k; internal 215k | 03:53 | 415 / 121,124; 214,553 | CONFIRMED. I count **217** internal packages by `go list`, not 197 |
| Sub-10 ms cold start is unmet | 03:24 | Not measured in isolation; the fastest full read was 0.04 s (`projects --json`) | CONSISTENT, not independently confirmed |

---

## 11. Not determined

- A clean subprocess rate for the app alone. The perf log has no timestamps and tests write into it; 97 per minute is an upper bound.
- Clean timings. Every number was taken at load 16.
- Whether `RenameProject` migrates anything beyond the registry entry, groups and ack/snooze (the function body past line 26 was not read; the residue counts are the evidence).
- What the Swift roadmap decoder does on exit 1.
- Which process wrote `runs_archive.jsonl`, and why `S/receipts.jsonl` rotated at 12:19 today with only one prior segment back to Sep 9 (earlier receipts were lost to an older capped writer, per the comment at receipt.go:306, or never existed).
- The `[[experiment]]` field list (my struct grep missed), and whether a `measurements.jsonl` `run_id` ever equals an `AgentRun` id.
- Where owned reminders persist (no file found in `S/`).
- Board note identity, activity event id format and stability.
- Chat budget and cap behavior; managed-agents local receipts; nudge's ledger. Marked in the matrix.
- iOS and Android shells were listed, not read. `web/src` was read for `labels.ts` exports only.
- The candidate policy sites in section 5 (phase switches, usage arithmetic) were counted, not read.
- The uncommitted `origin_signal` work mentioned in spec 10.
