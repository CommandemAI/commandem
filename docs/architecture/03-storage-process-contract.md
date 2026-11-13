# 03. Storage, process model and the shell contract (draft; the repo was not edited)

Repo at f30ffea7f; installed binary v1.1.0-5867-g91b0edc1c (one commit behind HEAD, docs-only gap).
Grades: PROVEN (measured or read here), SUGGESTIVE (one sample, or read but not exercised), UNKNOWN.
All timings were taken at load average ~16 on 16 cores (a busy machine). Treat every wall time as an upper bound
and no timing here as a benchmark. Counts and byte sizes are load-proof.

## 0. The unflattering summary

1. **Storage speed is not the convicted problem.** The stores are small: 19 live runs, 228 archived, 3 receipts,
   3,739 memory lines, 22,255 interaction events. `queue --json` is 0.2 s. No measurement here shows the file
   stores being slow. A database is justified by QUERY SHAPE (dossier, timeline, cross-study results, retention caps
   that delete history), not by latency. Selling it as a performance fix would be overclaiming.
2. **The convicted problem is the read path**: 394 `CommandemExec` call sites, 289 `"--json"` literals in 134 Swift
   files across ~66 verbs, 163 sleep/timer sites, each shell re-reading and re-decoding whole documents.
3. **The 2026-10-14 contract decision is about 0% realised on the flagship.** "No client hand-writes a payload
   type" (docs/design-client-architecture.md). The Mac app has 788 hand-written Decodable/Codable types, 291
   `JSONDecoder()` and 127 `JSONSerialization` uses; 0 files import CommandemKit; `contract/gen/swift` holds 3
   files against 32 schemas (TypeScript 26, Kotlin 30). The platforms with no shipped client have better
   generated coverage than the one that ships.
4. **A long-lived core already exists, three times over, unowned.** Running now: `commandem daemon`,
   `commandem stream --interval 3s`, `commandem web --listen 0.0.0.0:7375`. Option (b) is not a new process;
   it is deciding which of the three is the core and making the app use it.
5. **CLAUDE.md's "sub-10ms cold-start" is not what the binary does today**: `commandem version` measured 20 ms
   real x5 (44.7 MB binary). Under load, so SOFT, but nobody should design against a 10 ms budget that is unmet.

## 1. Measurements (PROVEN unless marked)

| Read | Wall | Bytes | Note |
|---|---|---|---|
| `version` | 0.02 s | 57 | cold-start floor; 2x the documented figure |
| `queue --json` | 0.21-0.23 s | 52,882 | 13 Swift files call it (22 call sites incl. flags variants) |
| `status --json` | 0.28 s | 99,886 | WARM: snapshot-cache.json was 0 s old, kept hot by the app's stream child. Cold not measured |
| `inbox --json --no-prs` | 0.28 s | 156 | empty inbox at the time |
| `observe --json` | 1.49 s | 413,807 | |
| `roadmap --board --json` | 1.44 s | 3,092,314 | **exit 1** with a complete payload (1,600 missions, 70 campaigns, `source_errors:1`) |

- Board failure mode PROVEN: one unreadable manifest (`scar-axr-mechanical`) sets exit 1; the app does
  `guard r.ok ... else { return nil }` (CommandemRoadmapBoard.swift:747-749) and `loadSnapshot` then returns an
  EMPTY board. 1,600 good Missions are dropped for one bad file. The payload already carries `source_errors`.
- Stores: health.json 7.26 MB with 1,209 project entries against 76 registry files (stale entries never pruned;
  whole file rewritten per update); memory.jsonl 5.08 MB; interaction_go.jsonl 11.4 MB; agents.json 450 KB for
  19 runs; runs_archive.jsonl 960 KB / 228 lines; receipts.jsonl 3 lines (rotated today, 883 KB archive);
  policy_audit.jsonl 607 KB / 2,403; measurements.jsonl 274 KB / 1,064; history.jsonl 497 lines.
- Support dir top level: 207 entries, 47 of them `.bak`/`archive-`/`.lck` debris, plus ~110 MB of loose
  diagnostics (`before_switch.txt` 45 MB, `after_switch.txt` 41 MB, a 47 MB git bundle). `du` of the dir did not
  finish in 120 s.
- research-archive: 92 top-level studies; `find` counted 552,581 files before a 20 s cut-off (a FLOOR, not a total).
- ~/Library/Preferences: 148,828 entries. Top leakers by prefix: LocalMarkdownReviewModelTests 18,235,
  LoadoutWorkerPolicyTests 7,790, NotificationCenterTests 6,361, LoadoutWorkerDispatchTests 6,032.
- Caps PROVEN: `maxTerminalRuns = 200` (agents/runs.go:700), `maxArchivedRuns = 5000` (agents/archive.go:46),
  announce receipts 500, several ledgers 2,000-5,000 via `AppendLineCapped`.
- Code mass: cmd/commandem 415 non-test files, 121k lines; internal 197 packages, 215k lines. 343 `--json` flags.
- Contract: 39 `/api/*` routes; 9 stream event types, SchemaVersion 2; vocab.json has 46 enum families.
- Process gates: 65 `Getenv("COMMANDEM_AGENT_RUN"|"COMMANDEM_PLUGIN")` sites. Five packages already listen on
  unix sockets; peer-credential checks exist (chattransport/identity_darwin.go:23, capbroker/peer_linux.go:35).

### SQLite pure-Go spike (/tmp/arch-spike, modernc.org/sqlite v1.62.0, WAL, busy_timeout 5 s, synchronous NORMAL)

| Question | Result |
|---|---|
| Binary size | 10.0 MB vs 1.8 MB empty program: **about +8.2 MB** (about +18% on today's 44.7 MB). 26 modules in the graph |
| Cross-compile, CGO_ENABLED=0 | linux/amd64, linux/arm64, windows/amd64, windows/arm64 all build (9.7-10.4 MB) |
| Cold start: process + open + indexed count + top-50, 100k-row table | ~0.9-1.0 ms in-process (6 of 8 reps); outliers 2.6 and 12.6 ms |
| 8 writer PROCESSES x 500 single-row transactions | 4,000 commits in 0.30 s, 0 failures, 0 busy errors |
| Bulk insert 100k events (600-byte body) | 1.0 s; file 70 MB (the body dominates; a pointer-only row would be ~10x smaller) |
| kill -9 mid-write | `integrity_check` ok; committed rows intact |

SUGGESTIVE, not proven: one run each, one machine, no reader-during-writer mix, no 100-process herd, no
power-loss test (NORMAL can lose the last commits on power loss, never corrupt), APFS only. The cgo driver was not
built: it would break `CGO_ENABLED=0` cross-compiles and `go install ...@latest` on machines without a C
toolchain, which disqualifies it on distribution grounds before speed matters.

## 2. Storage

| Option | Multi-process | Crash / corruption | Migration + older-binary rule | iCloud / backup | Inspect | 10x scale | Cold start |
|---|---|---|---|---|---|---|---|
| (a) files + flock (today) | Works; whole-file RMW under one lock per store; `WithLock` is best-effort | fsync+rename is sound; quarantine to `.corrupt` works | additive + ceiling, proven in use | file copy; sync-state allowlist | jq/cat | Joins are O(all files); caps delete history | none |
| (b) SQLite as system of record | Best (WAL; measured above) | Strong; but one bad page risks ALL state, and "quarantine one store" is lost | `user_version` + refuse-if-newer is easy; additive columns | **No iCloud**; needs `VACUUM INTO` snapshots | `sqlite3` only; loses jq | Excellent | ~+1 ms open, +8 MB |
| (c) bbolt / pebble | bbolt: ONE process holds the file lock, readers included. pebble: single process | fine | hand-rolled | no | no tooling at all | fine | n/a |
| (d) hybrid: files stay primary, SQLite is a REBUILDABLE index | Journal append under lock; index writes via WAL | Corrupt index = delete and rebuild; primary files keep today's quarantine | Index has no compatibility burden: version mismatch = rebuild | Sync and backup ignore the index entirely | jq on primaries; SQL for joins | Good to ~1M events/yr, then promote | ~+1 ms only on verbs that query |

**(c) is eliminated on a fact, not a preference**: the CLI, app-spawned CLIs, daemon, runner and agent children all
open the stores concurrently; bbolt's exclusive file lock makes every second process block or fail. It only
works behind a single service, which would make the service mandatory and break "the CLI needs no server".

**(b) is the wrong first move.** It puts hand-recoverable state in one opaque file, breaks the sync-state story
with no replacement built, and solves a latency problem that was not measured.

**Recommend (d), in this exact form** (it matches 02-core-model's journal-plus-projections recommendation):
- PRIMARY, unchanged, files: `commandem.toml` (roadmap, experiments, gates), policy.toml, settings.toml,
  state.json, agents.json for CURRENT run state.
- PRIMARY, new, files: the append-only journal (`journal/<machine>/<yyyy-mm>.jsonl`). Human-readable, syncable
  as immutable monthly segments, quarantinable per segment.
- DERIVED, new: one `index.db` (modernc) under `<support>/cache/`, holding projections (mission dossier,
  timeline, run history without the 200/5,000 cap, signals, experiment units) with a per-source high-water mark.
  Rule: **nothing may exist only in index.db.** `rm index.db` must be a supported, tested operation.
- Older-binary rule: the index stores the writer's schema number; a binary seeing a NEWER number opens it
  read-only or ignores it and falls back to file scans. It never rewrites. Because it is derived, no migration
  code is ever written: bump the number, rebuild.
- iCloud: unchanged for the allowlisted files; journal segments from closed months are immutable and safe to sync;
  the current month's segment and index.db are never synced. `backup` snapshots primaries only.
- Hermetic tests: unchanged (a temp HOME gets its own index); add one test that deletes the index mid-suite.
- Expected numbers at 10x (600 projects, 16k Missions, thousands of runs): dossier/timeline queries ~1-5 ms
  indexed (extrapolated from the spike, SUGGESTIVE); the same from files means parsing ~40 MB of TOML per call.

What does NOT need the database and should be fixed regardless: health.json's stale entries (1,209 against 76 registry files); the
support-dir debris; the test-suite Preferences leak; the board's exit-1-discards-everything.

### Experiments (owner addition)

- **Pre-registrations stay files in the study root, made immutable by hash, not by storage engine.** The journal
  records `preregistered{sha}` before the first unit. PROVEN gap: no prereg hash exists in internal/experiment,
  internal/operation or cmd today (grep: no match); `prereg_path` is a bare path, so an edited prereg is
  currently undetectable. This is the first experiment change and needs no database.
- **Bulk evidence stays files.** 552k+ files must never enter SQLite or the journal. Each study gets a
  `MANIFEST.jsonl` (relative path, sha256, bytes) written at phase end; the index stores one row per unit with
  pointers and hashes. Verification is "re-hash against the manifest", cheap and scriptable.
- **Cross-study queries are the one place the index clearly earns its place**: unit rows (study, phase, arm,
  control flag, model, outcome, cost, binary, commit) across 92 studies is a SQL join and a hopeless jq pipeline.
  Exports for write-ups are `SELECT ... ` to CSV/JSONL with the journal segment hashes and index schema number
  stamped in the header, so a figure cites exactly what produced it.
- **Reproducibility has a live hazard**: the post-commit hook hot-swaps `~/go/bin/commandem` on every Go commit.
  A battery running for hours therefore runs under several binaries unless pinned. No binary/commit/env stamp
  was found on run or receipt records (grep of runs.go, receipt*.go, experiment/*.go: no match; SUGGESTIVE,
  the stamp could live elsewhere). Needed: batteries exec a COPIED, hashed binary from the study root; every
  unit row records binary sha, repo commit, and an environment hash.
- **Not starving interactive use.** Build slots and the quota flock exist. Missing: (1) a batch priority class,
  so a battery yields its provider slot to an interactive chat turn rather than queueing ahead of it; (2) per-study
  spend as journal reserve/settle events against the cap, fail-closed on unknown cost (the launch ledger does this
  per run; nothing does it per study); (3) index writes for batch units batched into one transaction per N units;
  (4) research-archive excluded from every status/health fan-out, Spotlight and iCloud; (5) a soak-style gate:
  run a 200-unit synthetic battery while timing `queue --json`, fail if p95 moves more than 2x.

## 3. Process model

| Option | Latency / CPU | Count consistency | Crash isolation | Stale binary | Security | Run gates (env markers) | Effort |
|---|---|---|---|---|---|---|---|
| (a) subprocess per read (today) | 0.2-1.5 s per read, N times; full re-decode | Poor: each pane polls at its own time | Best | Self-healing: next exec is new code | Process boundary only | Work as-is | none |
| (b) long-lived core over a unix socket, CLI falls back in-process | Sub-ms reads, push updates | Best: one projection | Good; app must tolerate absence | Needs binwatch + version handshake | 0600 socket + peer cred; same-uid agent can connect | **Break for mutations**: a server cannot see the caller's env | Medium; mostly exists |
| (c) link Go as c-archive | Fastest | Good | **Worst**: a Go panic kills the app | **Worst**: every Go change needs an app relaunch | No boundary | Meaningless in-process | High; cgo; kills hot-swap |
| (d) subprocess + shared cache + multiplexed stream of read models | Push for hot models; one child | Good for streamed models | Best | Stream child already self-exits on swap | Same as today | Work as-is | Low |

- **(c) rejected.** It destroys two properties the project paid for: "Go changes hot-swap the binary the app
  execs" (dev-workflow) and crash isolation. It also drags cgo into the flagship build.
- **(d) first, converging on (b) for READS ONLY.** The read-model layer built for (d) is exactly what (b) serves;
  only the transport changes. Nothing is thrown away.
- **Mutations stay CLI subprocesses, deliberately.** 65 call sites gate on `COMMANDEM_AGENT_RUN` /
  `COMMANDEM_PLUGIN` in the process environment. Across a socket the server sees its OWN env, so every gate would
  silently read "attended". Porting them to peer-pid lineage is real security work (capbroker's audit shows how
  that goes wrong). So: the socket serves reads and subscriptions; `approve`, `kill`, `enqueue`, `roadmap --set`
  remain argv. This is the single most important constraint in this document.
- **Same-uid honesty.** A local socket adds no secrecy: an agent running as the owner can already read every
  file. It must add no AUTHORITY either, which reads-only guarantees. Peer-cred check = defence against other
  users, nothing more. Do not describe it as a boundary against agents.
- **Stale binary.** The core self-exits via binwatch (launchd restarts it). Add the build commit to `hello`; the
  app shows "core is newer/older than app" instead of mis-decoding. Clients reconnect with backoff and fall
  back to subprocess reads while the socket is absent, so absence is a slowdown, never an outage.
- **Same API as web/iOS?** Yes for reads: the 39 `/api/*` routes already serve status, queue, inbox, roadmap,
  sessions, swarms, health. Serving the identical handlers on a unix socket (no bearer token, peer-cred instead)
  gives the Mac app the web/iOS contract and deletes the parallel decoder set. What the app keeps that HTTP lacks:
  ~66 verbs, most with no route. Those stay subprocess until a read model exists; do not port verb-by-verb.
- **What exists toward (b)**: `daemon --web` runs the web server in the always-on process; snapshot has a
  stale-while-revalidate cache; binwatch covers daemon/web/stream; launchd KeepAlive is wired. Missing: a unix
  listener, a subscription channel over HTTP (the stream is stdout-only), and read models beyond status.

## 4. The shell contract

- **Unit of contract = the read model, not the verb.** Four to start: `needs_you`, `bridge` (live runs, Crews,
  signals), `review` (finished work + verdict basis), `plan` (stage + per-Mission dossier and timeline). Each is a
  Go struct in `internal/contract`, a checked-in schema, generated Swift/TS/Kotlin, fixtures including degraded
  inputs, and a `policy_version`.
- **Every read model carries its own partial-failure field** (`sources:[{name, ok, error}]`) and exits 0 when
  it has data. The board bug is the template for the rule: **exit status reports whether the command ran, not
  whether every source was healthy.** This is a behaviour change to a frozen shape, so do it in the new read
  model and leave `roadmap --board --json` alone except for the app no longer discarding on `source_errors`.
- **Labels and counts ship in the payload.** A shell that computes a count, a label, a sort order or "which
  actions does this row offer" has re-derived policy. vocab.json covers 46 enum families; it does not cover
  copy. Add `label`, `detail`, `actions[]` to read-model rows and a lint that fails on Swift string-switches
  over wire enums outside the generated module.
- **Conformance.** One fixture set under contract/fixtures (25 exist); each shell's test target decodes every
  fixture with GENERATED types and renders a text view-model compared to a golden produced by Go. A shell that
  needs a hand-written decoder for a read model fails review.
- **Frozen `--json` shapes stay frozen.** They are the script API. Rule: additive only; a shape is never removed
  while the app or docs reference it; new work goes to read models; `commandem read <model> --json` is the CLI
  face of the same struct so scripts get the read models with no server.
- **Should the Mac app move to the HTTP/stream API?** For the four read models, yes. Cost, honestly: the app
  gains a dependency on a running core for its fast path (mitigated by subprocess fallback); two transports to
  test for a while; and 788 hand-written types do not disappear, they shrink only as panes are converted. The
  CLI loses nothing: it never needs the server.

## 5. Go module boundaries

Rule for cmd: **a file in cmd/commandem may parse flags, call one function in internal, and print.** No
struct with a `json:` tag consumed by a shell, no policy branch, no store path. A second caller, or any shell
consuming the output, forces extraction (the existing internal/health precedent, applied as a gate not a habit).
Enforce mechanically: a test that fails when cmd declares a json-tagged type reachable from a `--json` path that
a shell reads, starting with a baseline count that may only fall.

| Seam | Holds | Today's home |
|---|---|---|
| `internal/domain` | ids and types: Project, Mission, Task, Run, Check, Verdict, Signal, Crew, Experiment | scattered: registry, agents, operation, experiment |
| `internal/journal` | envelope, locked append, tolerant reader, ceiling | new (interactionevents is the precedent) |
| `internal/projection` | pure folds from primaries + journal to read models; optional index.db behind one interface | snapshot, roadmap, inbox logic in cmd, nextitem |
| `internal/verify` | gates, CheckRun, verdict basis | gate code in cmd + operationintegrate |
| `internal/budget` | reserve/settle ledger, quota, slots | agents (quota), launch ledger, slot |
| `internal/engine/*` | per-agent adapters | agents, agentcli, acpengine |
| `internal/surface` | execution surfaces | execsurface, fleet, managedagents |
| `internal/api` | read-model handlers shared by HTTP, unix socket, stream, `commandem read` | cmd/commandem/web*.go (1,902 lines in web.go alone) |
| `internal/contract` | wire types + generators | exists; extend, do not fork |

Do not reorganise 197 packages. Create seams only as a read model needs them; move code when touched.

## 6. Staged migration

| # | Stage | Ships | Gate to move on | Rollback |
|---|---|---|---|---|
| 0 | Hygiene, no architecture | Board no longer discarded on `source_errors`; prune health.json dead entries; fix the 4 leaking test suites; prereg sha recorded | Board renders with one bad manifest (red-first test); Preferences count stops growing over a full Swift run | revert commits |
| 1 | One read path in the app | A single `RunStore`/`ReadModelStore` in Swift; the 13 queue callers read it; no pane execs `queue` | grep count of `"queue"` exec sites = 1; `make soak` passes 3x; counts identical across Home/Agents/Run monitor in a live-snapshot | feature flag per pane |
| 2 | Go-owned read models | `needs_you` and `bridge` structs, schema, generated Swift, fixtures, `commandem read` | Swift conformance test decodes fixtures with generated types only; zero hand-written decoder for these models | old verbs untouched |
| 3 | Multiplexed stream | Existing stream child carries `needs_you`/`bridge` deltas; panes stop polling | 163 timer sites falls by a stated number; idle app CPU measured before/after on a quiet machine | env flag back to polling |
| 4 | Journal | `internal/journal`, first writer family (02's step 1) | two processes x 1,000 appends lose none; unattended child cannot write `owner.*` | stop writing; readers tolerate absence |
| 5 | index.db | dossier, timeline, uncapped run history, experiment units | rebuild from primaries < 1 s at today's scale and measured at 10x synthetic; delete-index test green; cold start regression < 2 ms on non-query verbs | delete the file; file-scan fallback |
| 6 | Core on a unix socket, reads only | daemon serves `internal/api`; app prefers socket, falls back | kill the daemon mid-session: app degrades, never blanks; binary swap: reconnect + version line | env flag disables socket |
| 7 | Web/iOS on the same read models | delete parallel decoders | conformance suite green on all shells | per-client |

What can proceed now: Bridge and needs-you (stages 1-3, no storage change); experiment prereg hashing and
binary pinning (stage 0); uniform verification's gate logic. What must wait: the per-Mission dossier and timeline
need stage 4 (there is no who/when record to render) and are only fast at 10x with stage 5; cross-study
experiment queries need stage 5; Crews with background sessions need stage 3 (push) and 4 (session receipts).
Building the dossier UI before stage 4 produces a screen with nothing true to show.

## 7. Recommendation

Hybrid storage (d) with a rebuildable pure-Go SQLite index; process model (d) converging on a reads-only local
core (b); read models as the contract; mutations stay argv. Do stages 0-3 before any storage work.

Confidence: read models + single read path first, HIGH (every measured fact points there). Reads-only socket,
MEDIUM-HIGH (the env-gate constraint is decisive; the latency win is unmeasured). SQLite as index, MEDIUM (the
spike is clean but single-run; today's scale does not need it yet). SQLite never as primary, MEDIUM: I would
revisit if the journal passes ~1M events/year or a rebuild exceeds ~1 s.

Would change it: cold `status` dominated by store parsing rather than git/gh fan-out (then index earlier);
modernc showing busy errors or >5 ms opens under a real 20-process agent herd (then keep files, write a
purpose-built Mission index file); stage 3 not reducing idle CPU (then the cost is SwiftUI invalidation, not
polling, and the socket buys nothing); iCloud mangling journal segments.

Cheapest de-risking experiments:
1. **Index spike, half a day.** Extend /tmp/arch-spike: 20 processes mixing readers and writers for 60 s, one
   `kill -9` per second, run on a QUIET machine, 5 reps; plus link modernc into a scratch copy of commandem and
   time `version` 50x before/after. Pass: 0 lost commits, 0 busy errors, p99 open < 5 ms, `version` delta < 2 ms.
   Include a control that MUST fail (busy_timeout 0) to prove the harness can see contention.
2. **Bridge over the stream, one day.** Add one `bridge` event to the existing stream behind an env flag; point
   ONE pane at it; compare idle CPU and exec count over 10 minutes against polling, interleaved A/B, quiet
   machine. Pass: exec count for that pane 0, counts match `queue --json` at every sample.

## 8. Not verified

- Cold `status` time (cache was warm throughout); CLAUDE.md's 26 s -> 13 s is the only figure and was not reproduced.
- "Policies re-derived in Swift", "orphaned test processes" and "50%+ CPU from a pruning loop": taken from the
  brief. Commit 4a6b0c923's title corroborates the prune-CPU fix; I did not read the code or reproduce any of them.
- "About seven" queue call sites: I count 13 files / 22 literals by grep; some may be tests-in-Sources or
  different flag variants. The direction holds; the exact number is grep-grade.
- 788 Decodable types is a regex count over CommandemMenuBar; it includes app-local, non-wire types. The wire
  subset is unknown. "0 files import CommandemKit" is exact for that module name only.
- Receipts cap "about 500": the 500 I found is announce receipts; the run-receipt rotation rule was not located.
- The 148,828 Preferences entries are attributed to tests by filename prefix only.
- Total support-dir and research-archive size (du timed out); the 552,581 file count is a floor.
- No stamp of binary/commit on runs: absence by grep in three places, not proof of absence.
- All SQLite numbers: single run, loaded machine, APFS, no cgo comparison, no Windows/Linux runtime test (builds only).
- Whether iCloud preserves appended JSONL segments intact across two machines.
- /tmp/architecture/01-current-state.md did not exist when this was written; 02-core-model.md was read in part.
