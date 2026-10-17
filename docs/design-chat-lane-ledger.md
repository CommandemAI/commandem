---
mission_id: m-62902978
---
# Chat-lane ledger: reader and transition writer

## Trigger, evidence, and boundary

The coordinator currently discovers exact lane addresses by inspecting
COMMANDEM_CHAT_ADDRESS in process environments. Addresses change on relaunch,
and board START/DONE notes are used to guess busy/idle. Neither is a durable
state contract. Source inspection on 2026-10-15 confirms ChatProcessLedger.Entry
already persists a flat array in chat_processes.json with pid, lstart, project,
agent and additive ownerPid, ownerLstart, preferenceKey. It records spawn/stop
identity for crash cleanup; it does not persist addresses, sessions or turn
state. These are observed code boundaries, not a new live desktop sample.

The original prerequisite built only a Go reader and `announce --lanes`
(with --json). At that time the full product Mission was not approved. That unit authorized no Swift writer,
cleanup policy, routing, environment scraping, process signaling, polling
service, live-state inference or provider work. Legacy
rows necessarily report unknown metadata until a later writer exists.

## Original reader-unit proposed writer contract (historical)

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
| Swift writer/live lane state (original reader unit) | NOT IMPLEMENTED | Writer was outside that unit; no live ledger or UI sampled |

Counts are Go test nodes including parents, not unique leaves. Independent
source reviews found no remaining blocker in this bounded reader/CLI scope.
No real app, process environment discovery, process signal, API/provider,
spend, full suite, native build, installation or publication ran in this unit.
File Stat/Open and bounded reads are not an OS-level I/O race/deadline
guarantee; recorded identity is not proof of liveness or reachability.


## Owner-approved Swift writer: frozen criteria (2026-10-15)

The owner subsequently approved Mission m-62902978: "Fine, keep the lane-ledger
groundwork going" (coordinator relay, 2026-10-15). The reader landed as
911bc80c and the coordinator observed seven live rows with honest unknowns.
This unit fills those unknowns from the existing CommandemChat transitions;
it changes neither lane addressing nor orphan cleanup authority.

The exact address is the value assigned to the proxy's COMMANDEM_CHAT_ADDRESS,
not the parent app's inherited environment. Register one writer binding per
spawn. The additive Entry keys are address, session_id, state, last_turn_end,
and preview. Dates encode RFC3339 strings. Legacy rows still decode with nil
metadata. Process/owner birth identity remains authoritative for cleanup.

A private serial background queue performs birth lookup, read/modify/atomic
write and removal. A binding is cancelled before stop clears observable state;
queued updates cannot append a removed row, or mutate a replacement receipt.
Identical snapshots are deduplicated; queued snapshots coalesce. Existing
synchronous fixture/cleanup APIs keep their contracts and share the ledger
lock. Transition writes do not change cleanup predicates or signal processes.

Only busy edges, live approval changes, observed session changes and negotiated
privacy strengthening feed the projection. Token deltas, transcript flushes and keystrokes do not. A normal
streamed turn without approval/privacy transitions has at most two durable
transition writes, after the once-per-spawn bootstrap registration: busy and idle/end. Session changes during busy are folded into the
next state boundary (at latest turn end); idle session changes publish once.
Approval state takes priority over busy, including a plan waiting after result.
last_turn_end records an observed busy-to-not-busy edge, not successful work.
New process bindings start with no session, avoiding a previous process's ID.

Preview is a bounded single-line state description (for example, "Turn in
progress"), not a transcript excerpt. This provides a useful honest summary
without adding a durable copy of prompts, responses, tool arguments or secrets.
Incognito/strict additionally omit provider session IDs. No polling, defaults
writes, body reads or new privacy opt-outs are introduced.

Address stability is deferred: the current instance UUID distinguishes two
panes sharing a provider session; session IDs can arrive late, change on fork,
or be provisional. Deriving an address from that ID would change destination
identity and needs independent RED/GREEN coverage. This unit retains the
existing UUID and assignment unchanged.

Frozen discriminators and acceptance:

1. Decode and re-encode an old ledger without losing pid/birth/owner/tab fields;
   observe new named fields and RFC3339 dates on the wire. Current Entry fails
   the additive round-trip oracle semantically, rather than by a missing symbol.
2. Exercise the real CommandemChat busy/NDJSON event path with an injected private
   ledger. A streamed turn with many deltas must finish idle, have the observed
   session and end timestamp, and perform no more than two transition writes.
   No helper-only simulated loop qualifies this criterion.
3. Pending/resolved tool and plan approvals produce awaiting-approval then the
   appropriate busy/idle state. Duplicate assignments and deltas do not write.
4. Session changes while idle publish; busy session changes coalesce into the
   next boundary. A fresh binding never inherits a previous process session.
   Incognito/strict never persist session IDs or transcript text.
5. All injected persistence callbacks execute off main. Deterministic queued
   stop/update/replacement controls prove no resurrection or stale overwrite.
   Unrelated rows survive. Fixture-only tests never inspect the owner's ledger.
6. Focused native tests and normal commit hooks must pass; the coordinator runs
   the full native suite at integration. No live provider, owner UI, external
   application, installation, launch or push is part of local acceptance.

Results will distinguish source/fixture behavior from unobserved installed
runtime behavior. A persisted state is the last observed transition, not a
fresh liveness or successful-message-delivery guarantee.


### Candidate source review before matching native controls

Independent review found two concrete interactions to discriminate before
acceptance: synthesized full Entry equality would make mutable metadata part
of three existing cleanup receipt comparisons, and a duplicate against the
last persisted snapshot could discard a revert while a different write was
in flight. The proposed controls hold the write callback or change only the
new metadata, preserving opposite healthy identities. No cleanup signal scope
will change: immutable identity must retain exactly the pre-existing seven
pid/birth/project/agent/owner/tab fields. The binding's replacement protection
additionally checks its assigned address.

Registration is best effort, as before. Failed or malformed bootstrap reads
never become an append on a later update; this deliberately avoids resurrecting
an externally removed row. An already-running write can finish after close,
then exact queued removal follows. Queueing removes main-thread disk/process
work but leaves a short crash window before initial registration is durable.
The shared lock is process-local, not a cross-process file transaction or a
filesystem deadline guarantee.


Before the next controls, review also identified the enlarged queued-birth
window and future-row erasure through Codable RMW. The added child-validity
and explicit-URL read seams first retain current behavior (witness accepted
but ignored; ordinary Codable read). Synthetic child-exit and future-field
controls must go RED there before the guards are enabled. The production
witness captures the exact launched Process, not a recycled PID or self.process.
A writer-only known-field ceiling refuses unknown flat-row keys/future object
roots without rewriting; the read-only Go reader remains tolerant. Existing
synchronous cleanup APIs retain their prior format contract, so this is not
a whole-app future-field-preservation claim or ledger format migration.


The three new state values are pinned as chat_lane_states in the shared wire
vocabulary, with typed Swift values, Go constants and both parity tests.
Source review also found a pre-existing routing limit: valid mixed-case or
dotted API profile names produce exact addresses the existing Go address
regex rejects. This writer preserves those exact assigned strings; changing
profile identity/routing grammar is outside this unit. Built-in lower-case
provider interoperability is qualified; those profile addresses remain a
separate follow-up, and the reader discloses them as unknown/invalid_value.


## Swift writer local results

The original Entry compiled and passed four legacy/null/future-read controls;
three additive round trips failed with 15 expected assertions. The first
candidate then passed the real 96-delta busy/result probe, all ten chat
transition/privacy/stop methods, seven codec and ten storage methods. Two
cleanup identity cases and the held-write reversion case failed as predicted
(three failed methods, four assertions; zero unexpected failures).

The narrow treatment restores precisely the seven pre-existing immutable
receipt fields at the three cleanup checks and retains a latest snapshot even
when it equals a prior persisted value while another write is in flight.
Separate seam-only controls then failed all four synthetic child-exit arms and
two future-row erasure arms; five opposite controls passed. Those seams first
accepted but ignored the witness and retained the old Codable loader, so these
are semantic failures, not missing-symbol or compiler failures. Enabling the
child witness and known-field ceiling repaired those paths.

Final focused native acceptance passed 70 methods with zero failures/skips:
43 new writer controls, six shared vocabulary checks, and 21 existing orphan
reconciliation methods. The last group includes existing real owned-helper
cleanup controls; it signals/reaps only its own fixture children. New writer
controls use explicit private storage and synthetic births, with no owner
ledger, provider, app UI or real PID-reuse sample. Two race-enabled Go focused
commands passed: internal/chatlanes and the actual Go vocabulary contract test.
An intentional idle -> idle-drift-control vocabulary mutation made both Swift
and Go parity guards fail; the fixture was restored byte-for-byte afterwards.

| Criterion | Local verdict | Boundary |
| --- | --- | --- |
| Legacy/new wire compatibility | PASS | Four healthy old controls; three semantic feature REDs then seven codec PASS |
| Real streamed turn write bound | PASS | Actual busy/96 delta/result path, exactly two transition writes after bootstrap, callbacks off main |
| Approvals, session and private retention | PASS | Real confirm/plan/hello/result paths; session property observer; generic previews and omitted ephemeral IDs |
| Cancellation and immutable cleanup identity | PASS | Queue/write-held opposites and negative regressions repaired; 21 existing cleanup methods pass |
| Original-child/future-field guards | PASS | Six intended seam negatives then repaired controls; actual OS PID recycling not sampled |
| Shared state vocabulary | PASS | Typed values on both sides, race checks, actual drift mutation RED on each guard |
| Installed/live writer and full suite | PENDING INTEGRATION | Exact spawn env mapping is source-reviewed; full native suite and installed observation belong to coordinator |

A normal no-approval/no-privacy-change turn bound excludes its once-per-spawn
registration. Approval/privacy transitions can legitimately write more. A
session observed mid-turn is durable by the next state boundary, not at token
rate. Birth observation/Process checks are not an atomic OS reuse proof;
recorded metadata is not current liveness. Writer-only future-field refusal,
process-local locking, best-effort bootstrap/removal, and the API-profile
address grammar limitation above remain explicit limits. The additional
first-spawn missing-ledger control and normal commit hooks are reported in the
private READY receipt; no full-suite pass is inferred from the focused run.


## Owner's-eye follow-up: criteria before grammar treatment (2026-10-15)

Trigger: coordinator observed both Codex rows as unknown immediately after an
owner relaunch, while Claude was busy. Root's subsequent read-only installed
`announce --lanes --json` observed both Codex rows busy and Claude idle. These
are separate snapshots, not a continuously observed transition sequence.

Source audit19042e6f finds no convicted Codex lifecycle defect: a new
ChatLaneLifecycle deliberately has no completed/observed turn; ready/session/
history are not turn-start evidence. A submitted UI turn sets busy; both watched
app-server and exec normalize terminal events into the shared result handler;
serialized confirmations feed the same approval projection. The earlier unknown
snapshot is consistent with no observed transition yet; its exact timing/cause
is UNKNOWN. Do not mark a fresh lane idle merely from process existence or
session restoration. Existing Go Codex-wire tests and Swift normalized-handler
ledger tests cover separate boundaries, not one vendor-wire-to-disk oracle.

Frozen grammar criteria: (G1) legitimate mixed-case/dotted API profile addresses
must survive the real observational reader/CLI byte-for-byte; (G2) bare and exact
addresses round-trip through both Go and Swift receipt validation; (G3) malformed
addresses, uppercase UUIDs, non-API dotted providers and receipt-ID/path rules
remain rejected; (G4) exact recipient/exact sender exclusion and missing-live
no-draft behavior remain unchanged. Tests must fail semantically on current
validators before their API-specific grammar union. No new profile lookup,
permission decision, address assignment or cleanup authority is introduced.
Profile names remain case-sensitive in their provider store; do not normalize
the observation to hide invalid grammar. Existing announce routing case-folding
is a distinct, unchanged behavior, not proof that two case-distinct API profiles
are separately addressable; qualify that identity issue separately before any
routing semantic change.

### PROPOSAL ONLY: stable addresses across relaunch

Retain current instance UUID addressing in this unit. A later opt-in design may
derive a UUID from a versioned, domain-separated digest of the existing opaque
provider session ID plus canonical provider/profile identity and a persisted
pane discriminator. A session alone is insufficient: two panes can intentionally
share it. Use a stable project identity rather than a mutable filesystem path;
if such an identity or pane key is unavailable, retain the current random UUID.
The output stays provider@UUID, not a raw session ID. A digest is not permission
to persist private session identity: incognito/strict stay ephemeral and exclude
this proposal. No credential/account secret participates.

Late session arrival must not silently redirect an address already advertised;
propose a persisted binding established at a reviewed boundary. A fork/session
replacement creates a new binding and leaves the old destination expired, never
an automatic alias to a different conversation. Avoid a background polling or
per-token write path; state transitions are the only writer triggers. A stable
address still says nothing about current liveness or delivery.

Required future RED/GREEN: same session+pane relaunch stable; two panes sharing a
session distinct; profile/project isolation (case-sensitive suffix preserved);
fork refuses old-address retarget; absent/provisional session falls back without
claiming stability; incognito/strict leave no stable binding; no raw session in
address/logs; stale/duplicate destination refuses safely. Owner approval and
independent routing/migration/privacy qualification precede implementation.
Nothing here changes address generation or resolution.


### Owner's-eye qualification results

The current Go validators failed three parent controls: API profile spellings
were rejected by address validation, bare API receipt routing identity was
rejected, and the actual read-only CLI replaced a valid stored address with
null plus a warning. The current Swift receipt control compiled and failed
one method with eight expected assertions (four legitimate spellings rejected
and missing replay receipts). These are semantic source negatives.

The minimal treatment adds the API-profile suffix grammar as an alternative to
the existing legacy provider grammar, reuses it for Go receipt validation, and
mirrors it in Swift receipt validation. It preserves stored spelling, UUID rules,
receipt filename/bounds restrictions, exact-destination/draft guards, provider
lookup and existing routing comparisons. No lifecycle production change was
made. The known case-folded routing limitation remains the separate task above.

Final focused Swift selection:38 methods PASS/0FAIL/0SKIP, including actual
private receipt persistence, routing/no-fallback opposites, and a new healthy
Codex hello/resume-session/history/ready control that stays unknown before any
observed turn, then records busy and idle with exactly two transition writes.
That control uses the normalized desktop event boundary; it is not a joined
raw-vendor-to-ledger end-to-end claim. Existing actual Go Codex exec-map and
fake-app-server approval/registry controls also pass (no real provider).

Focused Go race selection: 109 test nodes PASS/0FAIL; existing Codex fixture selection:
7 nodes PASS/0FAIL. Counts include parent tests. Source and fixture evidence
support the initial-unknown contract and the grammar repair; the earlier live
snapshot's exact timing remains unobserved. Full native/Go suites, installed
product behavior after this candidate, real API profile delivery and stable
addresses across relaunch are not certified here. Normal focused commit hooks
and coordinator integration are recorded in the private READY receipt.

## Case-distinct API profile routing: criteria before treatment

Task `t-90e8d343` follows the grammar repair. The provider store accepts
`TeamCase.v2` and `teamcase.v2` as different keys, while the announce CLI folds
the entire destination, sender and inherited address. The watcher also folds
the entire live address before matching. The hypothesis is an actual changed
IPC identity or wrong live recipient, not another grammar rejection.

The qualification uses private synthetic provider configurations and actual
Cobra staging records. Native controls use real registry lanes and
`CommandemChat.send` through local NDJSON executable fixtures; the receiving
stdin records identify the lanes reached. No API credential, provider or
network is involved. An explicit available-agent dependency isolates reply
and draft tests from the owner's catalog. Its default retains the production
catalog; that seam alone preserves the original routing algorithm before RED.

Frozen criteria require bare and exact API suffix spelling to survive, two
case-distinct profiles to remain distinct, and inherited sender proof to match
the same profile. Ordinary provider case folding remains compatible. Actual
live controls must distinguish recipient selection, sender exclusion and a
case-only provider switch whose old exact address must stop matching. Received
reply guidance must preserve the sender's identity without borrowing a
case-distinct available profile. An unknown profile draft must not fall back
into a preferred provider; repair that adjacent branch only if actual delivery
convicts it. A still-live lane remains addressable without a current catalog
entry. Legacy records and exact-missing-target behavior retain their contracts.

Compile/setup failures are instrument refusals, never functional RED. The same
assertions must execute before and after the minimal treatment, with ordinary
and legacy opposite controls passing. This does not change persisted lane
identity, address generation, ledger state, receipt grammar, permissions or
cleanup authority. Real installed-app/provider delivery remains unobserved.

### Routing qualification results

The actual CLI sample failed six of seven cases on unchanged production:
distinct profiles became self-addresses, inherited identities lost their case,
and opposite-case inherited addresses vouched for a different sender. The
ordinary-provider control passed. Preserving only the API profile suffix and
requiring normalized exact sender equality makes all seven cases pass.

The native watcher baseline then compiled and executed the actual IPC controls.
A bare note reached both profiles (`[1,1,0]` for upper/lower/ordinary), a bare
sender excluded both profiles (`[0,0,1]`), and a case-only live switch accepted
both old and current exact destinations. A distinct unavailable sender borrowed
its sibling profile's reply command. An unknown API draft created a pending
card in the preferred provider. The qualified baseline has five failing methods,
13 expected assertions and zero unexpected errors; ordinary/legacy delivery
passes. Per-lane synthetic receive records retain these observations.

The treatment preserves API suffix case in watcher matching and reply-profile
admission. An unavailable API draft now skips before registry fallback; an
already-live lane still matches its exact identity without a catalog lookup.
The identical six native methods pass with zero failures/skips: bare delivery
is `[1,0,0]`, sender exclusion is `[0,1,1]`, and the case-only switch accepts
only its current exact destination. The focused Go race selections pass 122
test nodes, including reader, receipt, grammar and store boundaries; these
counts include parent tests, not only leaves.

Two earlier instrument results remain separate. Default Xcode lacked its Metal
compiler, so that attempt executed no tests; the existing Xcode 27.1 toolchain
was selected only for the child process. The first executing native sample
also had a reply probe blocked by the already-convicted bare sender exclusion
and an oracle that omitted existing shell quoting. Correcting only the fixture
sender UUID and quote-aware expectation produced the qualified unchanged-source
RED above. Inherited compiler warnings remain; no zero-warning claim is made.

This proves source and synthetic local IPC behavior. It does not recover profile
case already lost by older staged records, add an address alias, stabilize UUIDs
across relaunch, or certify a real provider or installed app.

### Complete native gate and integration qualification

The source commit passed its applicable normal commit hooks. The first hook
attempt retained a Go toolchain-verification refusal under the private home;
using the already-cached selected toolchain with automatic downloads disabled
made the unmodified hook chain pass. No hook was bypassed.

The first unfiltered Swift package run remains a failed run: 3,579 methods,
3,531 passed, 47 skipped and one failed. Its sole failure was
`CommandemChatTests.testKillSentinelPathContract`: the explicit private support
directory ended in `support`, while that existing assertion requires a suffix
of `commandem/agents.runner.stop`. The sentinel and test were byte-identical to
main; this is an environment-contract failure, not evidence for a product or
test repair. No routing method failed.

Before repeating the full gate, the identical path-contract method passed with
only the private support basename corrected to `support/commandem` in a fresh
private root. The authorized complete rerun used the same frozen source,
existing local dependencies, child Xcode 27.1 toolchain and unfiltered
`./swiftpm.sh test --jobs 2 --skip-update --disable-automatic-resolution`
command. It terminated naturally within its 900-second driver budget:
3,579 methods, 3,532 passed, the same 47 skipped, zero failures and zero
unexpected errors. Mechanical comparison confirms the same method identities,
every original passing result retained, and only the path-contract outcome
changed from fail to pass. All 4,836 tracked source-file hashes remained fixed
through both runs. The original failed receipt remains separately graded.

Normal rebase onto main `9f648257` preserved the routing source commit as a
separate commit. Its Go announce source/test and both Swift routing source/test
match the qualified hashes. All 1,124 tracked `menubar/` files also retain exact
membership and bytes, including sources, tests, resources, package manifests
and runners. The accepted full native result therefore applies to these
unchanged native inputs without another full run. Adopted Go resume-ownership
and privacy changes require the coordinator's combined Go gates; this native
result makes no claim about those gates. Coordinator integration, installed-app
behavior and real-provider delivery remain separate from this source evidence.
