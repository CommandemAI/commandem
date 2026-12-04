---
mission_id: m-8b34bb13
---

# Provider parity: one history, intelligence, privacy, and continuity layer

Status: implementation complete. The 2026-10-03 full Go/e2e and required
Swift test/snapshot commit gates passed; Mission 607 is closed on the roadmap.
Installation is deliberately deferred while the account experiment runs.
The provider-neutral contract includes explicit degraded/unavailable behavior;
completion does not mean every provider supports every Claude-native action.

## Causal chain

Trigger: Message History looked Claude-only even though Commandem can already
read Claude, Codex, Gemini, and local archives. The product also contains a mix
of newer provider-neutral seams and older direct Claude transcript consumers.

Evidence:

- `HistoryPaneView` inherited the currently selected Chat provider. It had no
  All agents state, so changing Chat silently changed what history existed.
- `CommandemSessions` already lists and views all four provider archives and
  preserves named Claude, Codex, and Gemini Profile ownership.
- Trace, Stats, Memory import, rich actions, Incognito, continuity, and usage
  have different provider coverage. Missing telemetry is not equivalent to
  zero and a native session id is not portable between providers or Profiles.

Mechanism: a provider-neutral transport was added beside older call sites that
still accept a missing provider or use the live Chat selection as an implicit
Claude/provider default. UI similarity therefore exceeded contract parity.

Change: freeze an evidence-graded contract keyed by explicit
provider/Profile/surface identity; drive a deterministic four-provider,
default-plus-named-Profile fixture; migrate each surface onto that contract;
and expose supported, degraded, unavailable, and unknown separately.

Effect gate: every shared surface either performs the requested operation for
the row's exact provider/Profile/session identity or explains the verified
limit before mutation. No provider omission becomes Claude, no failed archive
becomes an empty archive, no unknown count becomes zero, and no resume becomes
a fresh session silently.

Confidence: high for the History coupling and existing provider readers. Tool
trace fidelity, provider-native ephemeral guarantees, rich actions, quota
telemetry, and unattended continuity remain capability investigations until
their later slices produce evidence.

## Relationship to shipped Missions

This Mission composes with, but does not reopen or take credit for:

- Mission 564: its evaluator is an independent stateless provider call. It
  proves evaluator identity and receipts, not chat-history parity.
- Mission 600: its TransitionPlan and reviewed Matrix bridge decide native
  resume versus explicit cross-provider context transfer. Mission 607 consumes
  that seam; it does not add another handoff or chat restart path.
- Mission 603: its quota relay records context loss and handback eligibility.
  Mission 607 supplies capability truth and common presentation; relay
  delivery and handback lifecycle stay in Mission 603.

Mission 577's Matrix inventory is also evidence, not a substitute for parity:
discovering a graph node does not prove that Trace, Stats, privacy, or resume
can act on it.

## Contract

`internal/providerparity` owns a versioned baseline with these invariants:

1. Identity is `(provider, Profile)`. Both fields are mandatory; callers write
   `default` explicitly.
2. Every declared surface has one claim for Claude, Codex, Gemini, and local,
   under both default and named-Profile conditions.
3. A result is exactly `supported`, `degraded`, `unavailable`, or `unknown`.
   Supported and degraded claims require a named evidence seam.
4. Antigravity and Grok are not parity providers yet; their reasons live in
   `providerparity.UnmodeledProviders` (adding one changes the trace and stats
   verbs and needs a full audited claim set). Local default Usage is degraded
   since 2026-12-04: saved turn tokens feed the all-agents archive.
5. The baseline describes shipped behavior, not desired behavior. A later
   slice promotes a claim only with deterministic adapter evidence.
6. Named local Profile rows remain in the fixture even though local chat
   storage has no named-Profile namespace; the honest result is unavailable,
   not omission.

The first contract covers History list/view/resume, Trace, Replay, Stats,
Memory, images, compact, fork/rewind, Quick Answer, Incognito, continuity, and
usage. It is intentionally internal in Slice 1. A later UI/CLI capability
surface can serialize the same contract after product copy and migration rules
stabilize.

## Deterministic parity fixture

The fixture is the Cartesian product of:

- providers: Claude, Codex, Gemini, local;
- Profiles: `default`, `named-fixture`;
- every declared surface.

Validation fails on a missing/duplicate claim, an invalid state, a supported
or degraded claim without evidence, a missing provider, or a missing Profile.
The wire encoding is stable across repeated construction. Provider adapters
add real transcript fixtures in the surface slice that promotes their claim;
this umbrella fixture prevents a provider from disappearing meanwhile.

## History slice

History defaults to All agents and reads all four provider inventories in
parallel. Rows are keyed by provider + Profile + native session id, sorted by
activity, and display provider and Profile. A provider failure is retained as
a partial-error banner beside successful rows. Selecting, viewing, or resuming
a row uses that row's identity, never the current Chat provider.

Filters are presentation-only: All agents remains the default; Claude, Codex,
Gemini, and Local narrow the already provider-qualified inventory. Refresh
invalidates all four provider caches. An empty successful inventory and a
failed inventory have different copy.

## Remaining slices

The Trace foundation is `internal/providertrace`. It normalizes common user and
assistant events for all four provider identities and carries independent
message, tool, and result fidelity plus explicit gaps. Claude's richer parser
records whether a tool result was actually observed, so a missing result cannot
be serialized as a successful one. `commandem trace --agent --account` now
resolves a native session id only inside that exact provider + Profile archive.
Codex, Gemini, and local traces expose observed message turns while naming tool
and result evidence unavailable; Claude retains observed tools and degraded
result detail. Storage Profile resolution is independent of the account that
launched Commandem, so `--account default` cannot inherit a named `CODEX_HOME`.
Replay now uses the same exact-owner reader and maps normalized events into its
existing causal timeline. Its additive `transcript_trace` JSON field preserves
provider/Profile/session identity and the three fidelity grades; explicit
Replay limits render every degraded or unavailable area. A receipt row is only
a join request: when its archive session cannot be opened, Replay emits no
transcript events and records the failed source. The native Replay decoder is
the only native event model: it renders the projected prompt, assistant, tool,
and observed-result events while its bounded Transcript Trace inspector consumes
the same envelope's provider/Profile/session identity, message/tool/result
fidelity, gaps, and lookup limits. Archive failures render `TRACE UNAVAILABLE`
without converting receipt metadata into transcript evidence. This closes the
Trace/Replay presentation slice without adding a parallel transcript model.

Causal record: the trigger was Replay's Claude-only archive reader and its
implicit successful result for some unpaired tool calls. Four-provider fixtures
and a duplicate Codex session id across Profiles convicted the mechanism: Replay
was selecting through provider-specific paths and representing absence too
optimistically. The shared exact-owner loader now binds every archive lookup to
the persisted provider/Profile/session tuple, projects only opened transcript
evidence, and emits explicit message/tool/result fidelity limits. Focused and
full Go tests, race, vet, native/Linux builds, six native decoder and bounded-
inspector tests, and the inspected 1040-by-680 Replay snapshot establish the
reader, compatibility, and presentation claims. The remaining Mission work
does not reopen Trace/Replay.

The accounting slice makes `commandem stats`, standalone `tokens` and `cost`,
the native Stats pane, and Home Spend provider/Profile-aware. Archive inventory
and finished-run economics remain
separate evidence: Claude, Codex, Gemini, and local readers own session/message
counts, while the existing receipt economics seam owns reported token and cost
totals. A missing or historical zero-valued receipt stays `unknown` because it
does not prove an observed zero; mixed coverage is visibly partial. Codex and
Gemini bounded readers propagate truncated archive counts as partial. The
legacy Claude JSON field remains additive compatibility for older app/CLI
pairs, and the frozen `tokens`/`cost` fields remain additive compatibility for
scripts and the Home widget.

One shared receipt seam now supplies exact provider/Profile run measurements to
all three commands. Reported token and cost totals are never mixed with the
Claude archive analysis: archive tokens are labelled provider-reported evidence
and their cache-aware list-price projection is labelled `estimated`, not an
invoice. Claude archive scans enumerate default and named Profiles explicitly,
so a launching `CLAUDE_CONFIG_DIR` cannot silently reassign ownership; duplicate
native session ids remain distinct. An unreadable source makes the aggregate
partial or unknown, and a structurally absent analysis is `unavailable`. The
native Spend widget consumes the new provider rows first, including partial and
unknown cost, then labels its historical by-model rows as Claude archive
list-price estimates. Non-Claude prices are never synthesized.

### Memory and prompt-suggestion slice

`gatherConversationInventory` is now the shared, bounded transcript inventory
for chat search, `remember --import`, generated recent-context prompts, and the
starter suggestions shown by the desktop. It reads Claude, Codex, Gemini, and
local archives; binds every session to its explicit provider and Profile; and
keeps identical provider-native ids distinct across Profiles. Interactive
suggestions cap sessions and per-session turns before decoding large archives;
the bounded sampler admits each readable provider/Profile's newest session
before filling remaining slots by global recency, so a large Claude archive
cannot crowd every Codex or Gemini candidate out.

Prompt harvesting drops `.polarisignore` path references and recognized
credential-bearing turns before ranking or embedding. Memory import applies
the same filter before model egress and rejects credential-bearing extracted
lessons before persistence. Retrieved prompts deduplicate across providers but
retain the newest candidate's provider/Profile/session provenance in JSON and
visible reason text. Imported lessons persist the same structured provenance,
and repeated normalized lesson text is not re-added across sessions or
providers.

This closes the live-consumer gap rather than adding a parallel abstraction:
the existing desktop suggestion bar still invokes `commandem suggest`, which
now consumes the neutral inventory, while `commandem remember --import` mines
the same inventory. Local supports only its real default storage namespace;
named-local remains explicitly unavailable in the parity contract.

### Provider retention and Strict preflight slice

The composer now previews the same selected privacy mode and workspace scope
that launch enforces. Its decision keeps provider data-use posture separate
from adapter retention capability, names unresolved provider/workspace
unknowns, and fails closed before a user submits text. The CLI returns exit 3
when either dimension blocks; the mode menu disables unsupported nonstandard
modes while preserving the evidence in help text.

Claude is the only adapter with verified multi-turn Incognito retention: its
native `--no-session-persistence` flag is combined with Commandem's isolated
state and purge lifecycle. Codex `exec --ephemeral` does not establish the same
contract because Commandem's adapter resumes a provider thread on each turn,
and an ephemeral single turn cannot provide a resumable thread. Gemini has no
verified no-history multi-turn mode. Local maintains Commandem JSONL history to
provide multi-turn context. Those three adapters therefore report Incognito
and Strict retention as unavailable instead of silently degrading. Strict also
requires a verified no-training or local-provider posture; retention support
alone never satisfies it.

The evidence is deliberately capability-specific. It proves preview/launch
decision parity and fail-closed behavior, but it does not claim that an
unsupported provider gained an ephemeral implementation.

### Negotiated rich-action slice

The chat `hello` event is the runtime source of truth for rich actions. Claude
now advertises its verified `images`, `compact`, `fork`, and `quick_answer`
actions explicitly alongside interrupt. Resume-per-turn adapters continue to
advertise only interrupt and, when their verified tool loop is active,
approvals. Older app/backend pairs retain the legacy Claude fallback, but a
present capability list is authoritative and unknown actions fail closed.

The first presentation gap was Quick Answer: its button appeared during every
provider's running turn even though the non-Claude input classifier rejects a
sidecar control line. Image attachment had a second path-specific gap: the
command menu named the limitation, while the always-visible composer button
still invited a click before explaining it. Both composer controls now consult
the negotiated list before interaction. Unsupported Quick Answer explains that
plain Send queues the question for the running agent; unsupported image input
offers switching to an agent that accepts images. The send and drag/paste
guards remain as defense in depth, so a stale view cannot submit an unsupported
payload.

This slice proves explicit hello negotiation and pre-action composer behavior.
The document action now says Edit (resend) when branching is unavailable.
The 2026-10-03 completion audit found its click banner and ephemeral send guard
still contradicted that label. One shared edit decision now governs document
copy, mouse selection, keyboard recall and send. Unsupported or ephemeral
conversations resend without changing earlier history or creating a retained
branch; capable standard conversations retain exact rewind behavior. Future
native-action adapter additions are not prerequisites for this negotiated-
capability task: unavailable actions already have an explicit alternative.

### Profile-scoped usage slice

Usage identity is the same `(provider, Profile)` tuple used by History and
Stats. The desktop Usage sheet exposes that Profile directly for Claude,
Codex, and Gemini. Claude's local report and exact refresh run with the
selected Profile root; Codex's read-only account RPC uses the same selected
Profile. Gemini remains visibly unavailable because its adapter has no
trustworthy subscription-window source. Local has no subscription quota and
Antigravity has no registered multi-Profile contract, so neither is presented
as a measured zero.

The trigger was the named-Claude composer deliberately hiding exact quota even
though the CLI already cached exact values per Profile. Review then found a
more serious attribution mismatch: the report could pair a named Profile's
quota cache with transcript totals and `stats-cache.json` from the inherited
default Claude root. Global live-window observations could cross the same
boundary. The mechanism was a Profile-aware quota resolver feeding legacy
default-root accounting readers.

The accounting readers now accept the resolved Profile root explicitly.
Default-process live windows and their empirical estimate are never copied
into a named report; only that Profile's harvested exact windows are shown.
The desktop cache is keyed by Profile, identity changes trigger a fresh read,
and the manual refresh names and charges the selected Profile. The global
fleet widget remains the deliberately aggregated view across Profiles.

Deterministic fixtures keep two Claude roots with different transcripts and
activity totals and assert that they never cross. Swift tests pin the exact
CLI account arguments and named-Profile unavailable presentation. The visual
catalog includes a named Profile state so the identity control and disclosure
remain reviewable. This proves local routing and presentation; it does not
claim telemetry a provider does not expose or perform unapproved live refresh
turns.

### Queued relaunch recovery slice

The runner now verifies a quota-queued native session against its exact
provider, Profile root, project path, and session id before resuming. Claude,
Codex, Gemini, and local archives use their existing exact-owner readers. A
verified session resumes in its owning project path even when the runner was
asked to create a worktree; a missing or cross-owned archive clears the stale
id and restarts from the durable task instead of presenting a fresh provider
thread as a resume. Stateless API profiles are also restarted because their
adapter cannot own a resumable native id.

Providers such as Antigravity that expose a native conversation id but no
readable local archive remain explicitly adopt-only. The runner retains and
attempts that id, logs that recovery is unverified, and persists the content-
free `session_recovery` decision on the run. The three durable decisions are
`resume_in_place`, `restart_missing_archive`, and
`adopt_only_unverified_archive`.

Causal record: the trigger was Task 8's Claude-only queued recovery guard.
Source inspection proved that every non-Claude queued session bypassed archive
ownership validation and that only Claude disabled worktree creation for a
resume. The mechanism was a provider-name condition around an otherwise
provider-neutral execution path. Exact-owner fixtures now cover Claude, Codex,
Gemini, and local, including cross-project and cross-Profile negatives; an
Antigravity fixture pins the adopt-only result and an API-profile negative pins
the stateless restart. This proves queued resume-in-place and relaunch recovery
decisions. Interactive owned-session continuation and provider-neutral stalled
detection remain open parts of Task 8.

### Profile-aware stalled-session slice

The stalled-session view now enumerates every configured Codex and Gemini
storage Profile rather than only the process's inherited default root. Each
row preserves the non-secret Profile name and its adoption command carries
the exact `--account` when it is named. Commandem-owned local-model history is
also included as an adopt-only `local/default` row. Claude's existing owned
session path remains the only nudge-capable path; archive discovery alone never
claims a live stdin handle.

The trigger was Task 8's remaining provider-neutral stalled-detection gap.
Source inspection showed the cross-agent index had hard-coded exactly one
`CODEX_HOME` and one `GEMINI_CLI_HOME`, even though History, Matrix, Trace, and
Stats already enumerate all configured storage Profiles. It also omitted the
local adapter despite Commandem owning that history. The mechanism was a
two-root helper that discarded Profile identity before classification.

The change reuses the same deduplicated storage-Profile inventory as the other
provider-neutral readers, builds one bounded index per provider/Profile, and
keeps the existing idle-age and mute gates. Local history uses its bounded
newest-first metadata reader per registered project. Deterministic fixtures
cover multiple Profiles for the same project, exact Profile adoption, local
adopt-only behavior, and both sides of the idle window. Antigravity remains
honestly unavailable to background detection because it exposes neither a
readable archive nor a Commandem-owned activity record. Interactive owned-
session continuation remains open in Task 8.

The desktop consumer carries that identity through as well. The trigger was a
field review of the new wire: both Home stalled surfaces decoded only project,
ownership, idle time, and suggestion, and the detail list used project alone as
its SwiftUI identity. Two stalled Profiles for one project therefore collided
as duplicate rows, while Adopt merely opened whichever provider and Profile the
pane already held. The widgets now decode provider, Profile, and native session
id; show the non-secret provider/Profile label; use a provider-scoped stable row
identity; and load the exact session through `selectSession` before navigation.
Legacy rows without the additive identity fields keep their former open-project
behavior. Tests pin missing-field compatibility, duplicate-project identity,
and the exact provider/Profile/session wire. This proves routing state and
rendered document content; it does not prove that an archive still has a live
provider process.

1. Negotiate rich actions rather than hiding or silently ignoring them.
2. Generalize queued continuity and owned-session recovery without adding a
   second restart path.
3. Run the multi-account release gate, including negative privacy and
continuity cases.

## Completion audit, 2026-10-03

Task 8's queued and interactive ownership paths are implemented in the landed
runner, resume-per-turn session recording and provider-aware nudge. Archive
ownership is checked against provider, Profile, project and native session.
Stalled rows preserve that identity through desktop adoption. Stateless API
providers restart explicitly; unreadable archives are not silently resumed;
archive-less native providers remain adopt-only with unverified evidence.
Non-Claude turn-state and tool-work classification remain unknown, not an
invented Claude-shaped inference.

The audited baseline had fallen behind these slices: it still described
non-Claude Trace as Claude-only and continuity as missing queued ownership.
A regression test convicted the stale claims. It now points to the actual
Trace/Replay and ownership tests, retains fidelity limits and refuses named
local Profiles for surfaces without a local named-archive namespace.

The unrelated Notes/Comments migration, conflict UI and mobile certification
sentence copied into the 2026-09-29 Task 8 roadmap comment is not a provider-
continuity acceptance criterion. Those requirements remain on 608/609 and
are not claimed complete here. This correction preserves the old comment.

Verification is recorded on the Mission only after local gates pass. No live
provider turns, installed CLI replacement or research-run changes are needed
to prove the deterministic capability and exact-owner contracts.

### Fleet usage evidence audit

Task 9's provider-specific Usage sheet already states that Gemini and
Antigravity do not expose subscription quota and that local models have no
subscription meter. The shared `usage --fleet` feed and Home Usage widget did
not preserve that contract: they omitted Local and Antigravity, and serialized
the same null measurement for a signed-out Codex Profile and for a provider
that never reports quota. A real reported `0%` was distinguishable only by
inspecting the nullable number, while the UI rendered every absent value as
`unknown`.

The mechanism was a fleet row with measurements and human prose but no
machine-readable evidence state, plus a provider inventory that stopped after
Claude, Codex, and Gemini. Consumers therefore could not distinguish a failed
read from an unreported field, and absence could be mistaken for unsupported
integration.

The additive `evidence` field now carries `reported`, `observed`, `estimated`,
`unreported`, `unavailable`, or `not_applicable`. Local and Antigravity have
explicit rows without invented percentages or reset times. The CLI and Home
document render that state when no numeric measurement exists; a reported zero
remains `0%`. Claude and Codex named Profile rows keep their identity and
sources, Gemini remains unreported unless a Profile-attributable exhaustion
observation exists, and no provider turn or refresh probe is added.

Deterministic Go fixtures separate reported zero, unavailable Codex quota,
unreported Gemini and Antigravity quota, and local non-applicability. Native
document tests pin the same visible distinction. This proves the local wire
and presentation contract; it does not claim new telemetry from Antigravity or
Gemini, and local server capacity remains operator-controlled.

## Non-goals

- A lowest-common-denominator adapter that hides useful provider features.
- Claiming identical sandbox, retention, trace, or quota semantics.
- Portable native session ids.
- A new Matrix bridge, quota relay, chat restart path, or evaluator runtime.
