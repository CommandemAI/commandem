---
mission_id: m-62902978
---
# Chat-lane ledger: read-only Go groundwork

## Trigger, evidence, and boundary

The coordinator currently discovers exact lane addresses by inspecting
COMMANDEM_CHAT_ADDRESS in process environments. Addresses change on relaunch,
and board START/DONE notes are used to guess busy/idle. Neither is a durable
state contract. Source inspection on 2026-10-15 confirms ChatProcessLedger.Entry
already persists a flat array in chat_processes.json with pid, lstart, project,
agent and additive ownerPid, ownerLstart, preferenceKey. It records spawn/stop
identity for crash cleanup; it does not persist addresses, sessions or turn
state. These are observed code boundaries, not a new live desktop sample.

This approved prerequisite builds only a Go reader and `announce --lanes`
(with --json). The full product Mission is not approved. No Swift writer,
cleanup policy, routing, environment scraping, process signaling, polling
service, live-state inference or provider work is authorized here. Legacy
rows necessarily report unknown metadata until a later writer exists.

## Proposed additive writer contract (later, not implemented)

Keep the existing flat array and exact legacy field meanings. Add optional
address (provider@UUID for the current chat instance), session_id (the provider
session identifier, distinct from the address), state (busy, idle or
awaiting-approval), last_turn_end (RFC3339 timestamp), and preview (one bounded
line). Owner pid and process birth remain process identity; none of the new
metadata replaces them or authorizes cleanup/adoption. An address can expire
without ending a provider session. Missing values remain unknown.

A later Swift writer must update on STATE CHANGES only: spawn/address binding,
session identity change, turn start, approval wait, turn end and stop/removal.
It must snapshot/coalesce outside rendering, retain atomic writing, and never
write per token, view body evaluation or transcript row. Idle applies to a
completed known turn; no inactivity timer guesses it. Older Swift Codable
writers may erase additions on their next save: the Go reader does no RMW and
claims no preservation it cannot provide. Any later versioned-envelope/RMW
writer needs its own backward-compatibility and schema-ceiling design.

Preview storage requires a later explicit privacy decision; this reader only
bounds/sanitizes what a fixture/file already contains and never extracts chat
text. No credential, prompt or transcript discovery is added.

## Go read contract

Use internal/chatlanes.Read(path) returning Snapshot plus a read/shape error.
Snapshot JSON has schema_version=1, source_status (available, missing, invalid),
a named lanes array, warnings array and limits describing observed-only state.
Entry preserves the legacy JSON keys; new keys use the spelling above.
Unknown optional strings/numbers encode null, state is explicitly unknown.
Valid state values are the three proposed values only. A legacy row never
becomes idle/busy from its pid, agent, lstart or board posts.

Read the existing file from support.InspectionPath("chat_processes.json") without
creating directories/files or calling environment/PID inspection commands.
Missing file is source_status=missing with an empty lanes array, not proof of
no live chats. Corrupt/wrong-root/oversize/unreadable file yields invalid and
a nonzero CLI result with a fixed stderr diagnostic and empty stdout (also
under --json), preserving original bytes. Reader errors may return an invalid
Snapshot for library inspection; the CLI never emits it as successful JSON. This deliberately does not
quarantine or self-heal: the owner's explicit read-only constraint takes
precedence over the state-owner quarantine guidance.

Bound input to 4 MiB and 4096 rows. Ignore unknown fields; malformed rows do
not blank valid siblings and produce index/field-only diagnostics. Missing or
wrong-typed known fields become unknown, with wrong types diagnosed. Optional
address must satisfy the existing lane-address grammar; absent/invalid/session
metadata is never synthesized from the process environment. Timestamp strings
must parse RFC3339. Human output replaces line/control characters and bounds
preview to 240 runes; no raw JSON or input values appear in diagnostics.
Repeated addresses/rows are observations, not deduplicated or ranked as live.
No process-liveness or successful-delivery claim follows from an available
ledger. Output explicitly labels the ledger snapshot and its limits.

`announce --lanes` accepts --json only. Message/project/broadcast/delivery/
history flags are incompatible and refuse before any staging. The read mode
branches before inherited sender validation, so a stale sender environment
cannot prevent inspection. Default announce staging and --history behavior
remain unchanged. This mode never sends messages or creates receipts.

## Frozen discrimination criteria before implementation

1. Current CLI must fail the missing read-mode contract on private old/new
   fixture ledgers (semantic unknown-flag/dispatch RED, not a missing Go symbol
   compile failure). Matching controls after wiring must pass.
2. Old shape: process/tab identity retained; address/session/state/last-turn/
   preview unknown. No pid->busy inference. New shape: all three explicit
   states and exact addresses/session/times retained. Future keys tolerated.
3. Mixed malformed fields/rows retain good siblings and disclose unknowns.
   Missing source differs from healthy empty. Invalid/oversize input is visible
   and never repaired or silently presented as a healthy empty ledger.
4. Actual Cobra execution with isolated support roots proves JSON named-key
   shape and human unknown/state/preview output; stale inherited sender is
   ignored only for the read mode. Contradictory flags must refuse.
5. Before/after fixture/support trees are byte-identical (or still absent),
   with no announce records/receipts. No external command/API/native action.

Reader unit and focused announce/flag/CLI fixture tests run locally, including
race where useful. Generated CLI docs use the documented generator; JSON/
summary references are regenerated only if their actual inputs change. Report
root Go acceptance separately from unimplemented Swift/live behavior.


### Source-caught path decision before controls

The initial draft named support.Path, but source inspection shows Dir calls
resolveDir(true), which can rename a legacy Polaris directory. The existing
InspectionPath deliberately inspects legacy state in place. Use that seam for
this read-only command and include a legacy-only private-root preservation
control. This correction happened before controls or implementation; it is
not a measured current-verb regression or a new support-layer change.


### Source-caught startup decision before controls

The normal execute path initializes logs, loads dotenv/preferences and locale
before Cobra dispatch. Existing strict inspection verbs already branch ahead
of that startup. Add the same narrow boundary for an explicitly true --lanes
request, after strict parsing; invoke only the read-only handler. Ordinary
announce (including --lanes=false) retains its normal startup and self/plugin
gates. Invalid read-mode combinations can refuse but must never stage.
Private-root controls must cover actual execute(), not only newRootCmd.Execute,
and verify that a legacy-only directory stays in place. This changes no shared
support or permission implementation.


## Observed discrimination, treatment and verdicts

The preimplementation legacy and additive CLI controls both reached the
existing Cobra command and failed with unknown --lanes (two semantic feature
negatives, not missing-symbol compile errors). After wiring, both passed under
race. The reader's nine focused tests also passed under race, covering all
three states, unknown/null fields, wrong types, future fields, duplicates,
byte/row boundaries and source preservation.

An expanded first run had two diagnostic-oracle mistakes: it rejected the
clear wording "takes no project or message", and required echoing an unknown
flag despite the fixed-diagnostic contract. Those two leaves/parent failures
remain INSTRUMENT results. Minimal assertion corrections accept the actual
cause and fixed invalid-mode text; no production behavior was changed for
them.

Independent review then found installed main() cleans abandoned incognito
roots before execute(), and a leading --all-workspaces can evade ordinary
Cobra resolution until startup strips it and mutates the environment. Actual
private fixtures convicted both: the compiled binary moved a legacy-only
directory, and the global-prefix command returned success while changing
COMMANDEM_ALL_WORKSPACES from 0 to 1 and moving that directory. The original
pre-verb override fixture passed without discriminating startup, so its actual
execute arm was strengthened to a fresh legacy-only root; it then went RED
while the direct Cobra opposite stayed healthy. The original pass is retained.

The bounded treatment adds early inspection hooks in main and execute, uses
actual nonexecuting Cobra resolution for accepted pre-verb forms, and resolves
the global workspace switch on an argument copy only so the selected read
can refuse it before startup. Known string operands and -- remain operands,
malformed booleans refuse, and valid final false retains ordinary gates. A
cheap candidate-negative scan leaves unrelated CLI startup alone. The shared
startup, cleanup, permissions and support implementations are unchanged.

Matching startup/binary controls passed all 11 test nodes (zero failures/skips).
The final focused command race run had 80 passing nodes and one documentation
failure because it read the preserved, unrelated stale CLAUDE.md preimage.
The proposed canonical guide was temporarily mounted for the exact doc checks:
both passed and the protected preimage was restored. This does not turn the
raw failing run into a passing one. All announce compatibility/fixture/flag/
JSON-tree nodes in it passed. Existing announce-store race tests passed 11
nodes and root help verified two nodes. make cli-docs regenerated exactly the
announce --json description and new --lanes row; no summary/source-pin restamp.

| Frozen criterion | Local verdict | Evidence boundary |
| --- | --- | --- |
| Missing read feature discriminates | PASS | Two current-source CLI negatives, matching two race passes |
| Legacy unknown/new explicit metadata | PASS | Reader9 race and actual Cobra old/new fixtures |
| Tolerant fields/rows and visible source/limit errors | PASS | Reader9 and focused command fixtures; no repair |
| Full CLI startup read-only and strict flags | PASS | Private execute/global/pre-verb/binary negatives then matching11 PASS |
| No staging/state mutation in read mode | PASS | Private HOME trees compare bytes, modes, membership and mtimes; workspace env preserved after treatment |
| Swift writer/live lane state | NOT IMPLEMENTED | Full Mission and writer remain unapproved; no live ledger or UI sampled |

Counts are Go test nodes including parents, not unique leaves. Independent
source reviews found no remaining blocker in this bounded reader/CLI scope.
No real app, process environment discovery, process signal, API/provider,
spend, full suite, native build, installation or publication ran in this unit.
File Stat/Open and bounded reads are not an OS-level I/O race/deadline
guarantee; recorded identity is not proof of liveness or reachability.
