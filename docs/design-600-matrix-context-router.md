---
mission_id: m-e1b3c0b9
---
# Mission 600: Matrix as the context router for seamless switching

Status: planning draft

## Trigger and measured baseline

The owner wants to move between projects, agents, models, accounts, and
Loadouts without rediscovering prior work or manually teaching each provider
what another provider already learned.

Commandem already has the necessary parts, but they do not yet form one
transition system:

- Matrix inventories Claude, Codex, and Gemini sessions across projects and
  accounts, records exact session identity, joins causal evidence, and can use
  either deterministic or learned relationship scores.
- Native model changes can resume the same provider session. Agent changes can
  create a visible editable handoff capsule. Project changes restore that
  project's saved provider/account/session selection.
- Matrix retrieval is not consulted when a new provider or fresh project chat
  starts. A normal agent selection and an explicit handoff remain different
  paths, so continuity depends on the user remembering which action to choose.
- The live learning corpus is empty: 0/120 judgments, 0/8 projects, 0/3
  providers, and 0/30 cross-provider pairs. No learned scorer is active.

The performance bottleneck is also measured. Two consecutive warm global
builds on 2026-09-27 produced 274 nodes, 218 edges, and 93 evidence edges in
3.48s and 2.95s. The second run had 1,007 feature-cache hits and zero misses,
while graph generation itself took only 46ms. Inventory and evidence discovery,
not graph scoring or layout, dominate the delay. Peak memory was about 46 MB.

## Product contract

A switch is one explicit transition with a truthful context policy. Commandem
must resolve and display the destination identity before it starts work:

`project + provider + account + model + effort + session + Loadout`.

The transition chooses exactly one of these context policies:

1. **Native resume** — same provider session; rely on provider history and do
   not duplicate it through Matrix.
2. **Matrix bridge** — fresh session receives bounded, visible, source-linked
   evidence selected from prior sessions.
3. **Editable handoff** — the existing user-reviewed capsule is the prompt;
   Matrix may suggest sources but never silently adds a second context block.
4. **Start clean** — no prior-session content is delivered. This remains a
   one-click choice on every fresh transition.

Ordinary navigation must stay unsurprising:

- A model or effort change within the same provider keeps the native session
  when that provider supports it.
- An agent change within a project offers the best eligible bridge preview and
  remembers the user's policy for that project, while preserving Start clean.
- Opening an existing project restores its own last identity and session. A
  bridge is offered only when the target is fresh or the user explicitly asks
  to continue related work.
- Carrying context between different projects is deliberate. The project
  switcher may offer **Continue this task in…**, but merely browsing another
  project never leaks the source project's transcript.
- Account boundaries are part of identity. Sessions from one provider account
  cannot be resumed through another account, and any cross-account evidence is
  disclosed as a bridge rather than represented as native history.

### Tier-routing context repair (2026-09-29)

Trigger: a one-word response such as `Both`, selected from the assistant's
machine-readable options, was classified as a standalone trivial task and
could restart an Opus/super conversation on Sonnet/worker even though the
choice continued the preceding complex request.

Evidence: the local deterministic estimator reports `Both` as `trivial`
(score 0) and the reproduced preceding routing-regression request as `hard`
(score 9, deep-work plus defect wording). The options renderer loads only the
selected label into the composer, while `routeTierTurn` supplied only that
draft to `commandem complexity`; neither layer retained the structured-choice
relationship for routing.

Mechanism and change: the routing policy now recognizes an exact selection
from the latest assistant `options` or `options-multi` fence. For that proven
case only, it also estimates the immediately preceding user turn and uses the
stronger of the draft and prior tiers. The prior input is local-only and capped
at 4,096 characters. Edited or undeclared replies and ordinary short answers
remain draft-only. A content-free `TIER-CONTEXT` trace records the provenance,
draft/prior/effective tiers, and character counts without recording either
text.

Effect and boundary: a structured `Both` following a hard request stays on the
super role; a genuinely simple option following a simple request may still
demote. The provider receives the user's original reply unchanged. This
changes neither replay nor start/restart transcript handling from Mission 571.
Focused policy tests cover single choice, multi-choice, undeclared text, and
monotonic tier selection. Confidence is high for latest-assistant structured
choices; options selected from older assistant turns and free-form semantic
continuations still lack durable provenance and remain future evidence work.

## Canonical transition plan

Introduce one provider-neutral `TransitionPlan` value at the Commandem layer.
It is computed before the UI mutates pane state and contains:

- source and destination identity, including stable project, provider,
  account, model, session, pane, and workbench identifiers;
- reason: model change, effort change, agent change, account change, project
  change, explicit handoff, recovery, or fresh chat;
- selected context policy and why it is eligible;
- Matrix scorer kind/version and deterministic fallback version;
- considered and selected session/evidence candidates with score, provenance,
  age, byte count, and exclusion reason;
- a strict byte/token budget and privacy mode;
- a stable transition id used by trace events, context manifests, feedback,
  and receipts.

The Swift pane consumes the plan; it does not independently reconstruct
provider ownership or retrieval eligibility. The Go proxy validates the plan
again at the request boundary. Old clients degrade to native resume or Start
clean rather than sending undisclosed context.

### TransitionPlan v1 contract (Task 3, 2026-09-27)

`internal/transitionplan.Resolve(Request, Snapshot)` is pure: it reads no
filesystem, clock, provider, registry, transcript, or global state. The CLI
wrapper owns those reads, supplies an exact snapshot, and exposes the contract
as `commandem transition plan --json` (flags or one versioned request object
from `--request FILE|-`). Malformed/schema-invalid input exits 2; a valid
blocked plan exits 0 so the UI can explain and repair it; snapshot/internal
failure exits 1.

Identity is never a display label alone. Each source/destination carries the
canonical project, provider, Profile, workspace kind/id, requested and resolved
model/effort truth states, pane/loadout, Matrix node id, and native provider
session id. Matrix node ids are join/display identities only. The provider
resume argument always comes from `native_session_id`, after an indexed session
record proves the exact project + provider + Profile + workspace + Matrix id +
native id tuple. Workbench-canonical graph membership is not resume proof, and
a historical node model is not a resolved destination model.

The wrapper replaces an omitted workbench agent with the unique registered
route and rejects a conflicting or ambiguous route. Privacy is also snapshot
evidence: caller JSON cannot assert allow or acknowledgement. A
`require_ack` result advances only when the wrapper runs the shared privacy
gate's explicit acknowledgement path, records its receipt, and binds that fact
into the content-free preflight digest (`--acknowledge-privacy`).

The plan is schema-versioned and contains a stable transition id, canonical
plan revision, ready/needs-review/blocked status, selected policy, categorical
decision basis/reasons/confidence, native-resume target, bounded bridge
delivery, Matrix revision/state/scorer/fallback, structured content-free
errors, and exact revisions that must still match at apply time. Explicit
invalid policies block; only `auto` may choose a disclosed safe fallback. Plan
and candidate JSON contain no transcript text, raw CWD/Profile roots, tool
traces, credentials, approval payloads, or provider instructions.

Policy resolution is deterministic:

- explicit Start clean is fresh with zero candidates;
- explicit Matrix bridge requires Continue intent, a source session, a
  bridge-capable destination, and review;
- explicit editable handoff requires a versioned capsule and remains
  needs-review until the user reviews it;
- native resume requires the exact indexed destination record and provider
  capability; provider/account changes never native-resume;
- same-owner model/effort/loadout changes and recovery may resume only when
  source and destination ownership/session tuples match exactly;
- project Browse may restore the destination project's own proven session but
  never carries the source project; project Continue always starts a fresh
  destination bridge;
- ordinary agent/account changes start clean unless the user explicitly asks
  to Continue;
- incognito/strict transitions are fresh and require a provider with verified
  ephemeral retention (currently Claude); native resume is forbidden.

Bridge budgets may be lowered but never exceed 8 items, 12,000 UTF-8 bytes,
3,000 estimated tokens, or 4,096 bytes per item. Task 3 freezes the empty
candidate seam and deterministic ordering (state, observed-before-inferred,
score, activity, exact identity). Task 4 fills candidates and preview content,
redacts before rune-safe truncation, counts framing in the total, records every
considered item as selected/excluded in a prospective manifest, and revalidates
the source plus Matrix/plan revisions. Task 5 records delivery only after the
exact reviewed payload crosses the request boundary.

### BridgePreview and BridgeReview contract (Task 4)

`TransitionPlan.Bridge.Candidates` remains content-free. A separate local-only
`BridgePreview` carries bounded display text and binds its schema, transition,
plan, Matrix, exact source, destination, scorer, fallback, privacy, and preview
revisions. It is never logged or journaled. A `BridgeReview` carries only those
revisions plus selected candidate ids, or Start clean; it cannot replace text
or choose a render order.

`RenderReviewedBridge(plan, preview, review, currentEvidence)` is pure and
fail-closed. It accepts only a needs-review Matrix bridge to a fresh session,
revalidates every revision and source-to-destination privacy proof, rejects
unknown/duplicate selections, renders canonical candidate order, and counts
JSON framing in both item and total byte/token budgets. Candidate content is
mandatory-redacted with `secrets.Redact` before UTF-8-safe truncation; JSON
encoding prevents content from closing the untrusted-reference envelope.

The Task 4 manifest is prospective: selected and considered are recorded, but
never delivered. It binds transition/plan/preview/payload/Matrix revisions,
scorer identity, every bounded considered candidate, source bytes, prospective
payload bytes, rank, source revision, and categorical exclusions. Task 5 alone
may promote selected entries to delivered after it appends the exact reviewed
payload at the request boundary and fills the real provider session/turn.

Provider extraction remains a separate Task 4 slice. It must resolve the exact
indexed provider/Profile/workspace/native/Matrix/digest tuple, require a
projection matching the inventory revision, reread and verify only shortlisted
transcripts, extract visible user/assistant text only, and run the shared
privacy gate for each origin project against the exact destination Profile.
System/developer instructions, thinking, tools/results, approvals, compact
summaries, and hidden metadata are ineligible. The first implementation is
bounded to the exact source plus direct typed neighbors; anything beyond that
prefilter is outside the considered set rather than silently omitted.

The local CLI review seam consumes the exact saved preview, an explicit set of
candidate ids (or Start clean), and no caller-supplied replacement content. It
re-hashes each exact transcript file, recomputes origin and destination privacy
proofs, and calls the same pure renderer against the current Matrix revision.
Its JSON result carries the plan/preview/review/current-evidence tuple, the
canonical payload, and the prospective manifest needed by Task 5. It performs
no provider launch and cannot mark any entry delivered.

### In-app bridge review surface (Task 4, 2026-09-29)

Trigger: the exact provider-backed preview and review-sealing commands were
available only in the CLI, while the app's explicit “Continue this
conversation with…” action still built an independent capsule from its live
Swift message array and changed providers immediately. That bypassed Matrix
candidate provenance, origin privacy proofs, source revision checks, and the
reviewed selection contract.

Mechanism and change: the provider-menu action now snapshots the exact source
project/provider/Profile/native session/model/effort/workspace and intended
destination identity, then calls `transition preview --json` before mutating
the pane. A bounded in-composer card presents every considered source with its
provider/Profile and selection reason. Included sources can be removed, and
Open expands only the already redacted, Go-budgeted local preview text. The
exact raw preview stays in memory and is passed to `transition review
--preview-file -`; Swift cannot replace text or render order. Review failure or
a missing/stale Matrix source stays visible instead of falling back to an
undisclosed capsule. Start clean remains one click in every state.

Effect and boundary: a successful review loads the canonical payload into the
editable composer of a genuinely fresh target chat. It does not send the
draft, start a provider turn, journal preview text, persist a review, or mark a
manifest entry delivered. The reviewed destination Profile, model, effort,
and workbench travel with the pending handoff so a preference change between
preview and pane mutation cannot redirect reviewed context to another
identity. Existing `pendingResend` / `ready` draining and all chat restart paths
are unchanged. Task 5 still owns request-boundary delivery and delivered
manifest promotion.

Verification covers the exact native-to-Matrix identity hash and CLI argument
tuple, default selection of only reviewable candidates, remove/open reducers,
blocked-source explanation with the clean escape, app compilation, and a
deterministic visual snapshot of the expanded review card. Confidence is high
for the local preview/review boundary; live context delivery remains unclaimed.

### Request-boundary delivery (Task 5, 2026-09-29)

**Trigger and evidence.** Task 4 could produce and edit a reviewed bridge, but
its context manifest remained prospective: no executable boundary proved that
the reviewed bytes reached a fresh provider request. Marking it delivered at
preview or launch time would make a failed write look successful, while simply
retrying after an ambiguous write could send the same private context twice.

**Mechanism and change.** The macOS app keeps the exact review artifact and
canonical payload in memory, appends that payload exactly once to the user's
editable first request, and consumes it only after the stdin write returns
success. `transition deliver` then revalidates current Matrix and privacy
evidence, rerenders the reviewed payload, requires byte-for-byte payload,
revision, request, and prospective-manifest agreement, and atomically promotes
only selected entries to delivered. The receipt binds the real destination
provider/Profile/model/effort, provider session, local turn id, turn sequence,
write time, request bytes, and transition revisions. The manifest writer is
locked and idempotent: an identical retry returns the existing receipt, while
a changed retry or an occupied session turn is refused.

The request write and provider session event may arrive in either order. Their
join is scoped to the chat generation that performed the write. If a request
crosses stdin before a session id arrives, the app emits only a content-free
`delivery_pending` row. A later session event seals it only in that same
generation. Stop/restart before that event emits `delivery_unresolved`, drops
the in-memory payload without rearming it, and therefore never resends
ambiguous bytes or binds them to a later provider generation. Payload, review,
request text, transcript text, and paths never enter the evidence journal;
ephemeral privacy modes emit no row. Receipt encoding/write failures are also
reported as unresolved after the request boundary rather than falsely marked
delivered.

Existing `pendingResend` / `ready` draining and chat restart decisions remain
unchanged. Start clean carries no pending delivery. Focused proof covers exact
payload-once composition, current-evidence revalidation, selected-only
promotion, concurrent idempotence, delayed provider-session joining, and
stop/restart after bytes cross. Confidence remains bounded by those focused
tests until a live provider run records the resulting manifest.

### Private bridge persistence gate (Task 7 partial, 2026-10-03)

Trigger: release review of the continuity/privacy gates found that suppressing
Incognito/Strict interaction-journal rows did not gate delivered manifests.
Evidence: legitimate explicit Matrix-bridge requests resolved to a supported
Claude ephemeral destination, rendered after matching privacy preflights, and
pure-sealed successfully. Before the correction, all four isolated fixtures
(Incognito/Strict with missing/existing support roots) then returned successful
durable manifest IDs; reading those manifests back confirmed on-disk private
context, not merely a misleading success receipt. The standard-mode green
control persisted correctly.

Mechanism: explicit bridge policy does not become automatic Start clean, while
the durable writer never inspected the plan's privacy mode or delivery retention
before creating its manifest directory, lock, and manifest. Change: the writer
now requires both standard privacy and explicitly durable retention before any
filesystem access. Private, contradictory, missing, and unknown declarations
fail closed with a fixed-content error and no success identity. Pure sealing is
unchanged and can still provide in-memory request-boundary evidence without
persisting it.

Verification scope: the exact private regressions go RED before the guard and
GREEN after it; missing support roots stay missing, existing empty roots contain
no manifest directory, lock or artifact, pure sealing creates nothing, and the
standard delivery remains readable at mode 0600. Additional controls prevent
changing only one declaration from permitting persistence. These are isolated
resolver/render/writer fixtures, not live provider retention certification.

Confidence: high for this durable-write boundary. The public CLI already maps
writer refusal to `delivery_not_proven`; this slice does not add an ephemeral
receipt store, change chat delivery, certify provider-pair transport or app
relaunch, collect human labels, activate a scorer/GNN, or run Cardem. Task 7
remains open for those independent latency, continuity and live gates.

### Provider/Profile-scoped delivery identity gate (Task 7 partial, 2026-10-03)

Trigger: the remaining transition-matrix coverage required proving that native
session identity is scoped to its provider and Profile, including at delivery.
Evidence: six ordered Claude/Codex/Gemini fixtures and six same-provider,
different-Profile fixtures all resolved, previewed, and rendered reviewed
bridges successfully. Before this correction, sealing rejected all twelve
because their intentionally equal opaque native-session strings were treated
as source-session reuse. Same-provider/same-Profile reuse and wrong destination
provider/Profile controls already rejected correctly. The older delivery test
had incorrectly required rejection for equal IDs in a Claude-to-Codex bridge;
that false global-uniqueness assumption is now replaced by discriminating
namespace controls rather than preserved as an acceptance criterion.

Mechanism and change: the reuse guard compared only the source native-session
string. It now also requires equal provider and normalized Profile before
rejecting that string as source reuse. A project or workspace change does not
create a new provider/Profile namespace: reuse is still rejected across those
routes. Empty/default Profile spelling remains equivalent. Exact reviewed
destination checks, source/privacy revisions, byte-once checks, durable-write
privacy refusal, and manifest schema are unchanged.

Verification scope: isolated resolver-to-preview-to-review-to-seal fixtures
cover every ordered pair of the three providers, named/default source Profiles
crossing to another Profile in both directions, same-namespace reuse across
projects/workbenches, blank/default normalization, and wrong destination
provider/Profile refusal.
The reverse named-to-default fixture extension initially failed the privacy
preflight because its proof omitted the resolved default Profile; correcting
that fixture proof, without changing production normalization, brought all
eighteen namespace controls to the intended pre-fix RED at the reuse guard.
These are executable provider-neutral identity gates, not live transport,
provider retention, or relaunch certification. Task 7 remains pending for its
other continuity/latency gates and the separately approved frozen Cardem
evaluation; no labels, scorer/model activation, or GNN claim result from this
slice.

### Gate certification status (Task 7, 2026-10-07)

Trigger: Task 7's six named gate categories — latency, identity, privacy,
provider-pair, relaunch, and Cardem continuity — needed their actual current
pass/fail state recorded against the existing suite before any release claim.
This is a certification pass over the already-landed gates; it changed no
production code.

Evidence (all offline, hermetic, zero provider turns; `go test -count=1`, run
2026-10-07):

- **Cardem continuity (offline contract).** `internal/continuityfixtures`
  `TestFrozenContinuityManifest` — all 22 frozen synthetic cases pass (C01–C22:
  model/effort native resume; provider/Profile/project Continue → reviewed
  bridge; browse restore; missing-profile / privacy-block / private-unsupported
  / tombstoned / unproven refusals; coincident-opaque-id node separation; real
  memory supersession / cross-project / unrelated / excluded retrieval;
  allowed / denied / stale / empty bridge preview-review). Manifest SHA-256
  `b26eabba…`.
- **Identity.** `internal/transitionplan` delivery-identity suite (provider- and
  Profile-namespaced opaque session ids, same-namespace reuse refusal, no
  destination rebind, exact resume identity + capability) and `cmd/commandem`
  ResolveMatrixPairIdentity (observed-provenance, native compatibility,
  missing/ambiguous refusal) all pass.
- **Privacy.** `internal/privacygate` + `internal/transitionplan`
  (private-bridge durable-write refusal, standard+durable requirement, strict
  ephemeral-provider requirement, cross-origin proof exclusion) + `cmd/commandem`
  unregistered-session / Claude-encode-collision non-persistence all pass.
- **Provider-pair.** `internal/providerparity` baseline (every provider ×
  Profile × surface, honest support levels) + `internal/continuationrelay`
  `TestMission603DeterministicVerificationMatrix` (reviewed identity routes for
  every ordered Claude/Codex pair in both directions) pass.
- **Relaunch.** `cmd/commandem` Matrix index suite — cached projection reuse,
  lock-contention `cached/refresh_in_progress` fallback, preserve-last-valid on
  refresh failure, projection bound to exact inventory, Profile-set
  compatibility — all pass.
- **Latency (load-insensitive portion).** The structural warm-refresh gate
  holds: a no-change warm refresh performs zero transcript parses and scans each
  provider root at most once, and the indexed graph is byte-identical to a clean
  full rebuild (`TestMatrixIndexFrozenFixtureParityAndWarmReuse`). The repeatable
  fixture warm refresh is 9.5 ms/op (`BenchmarkMatrixIndexWarm`, 10×) — far under
  the 750 ms P2 target.

Confidence and named-open items (graded honestly):

- High confidence that the automated gate suite for all six categories is green
  on these explicit synthetic/fixture inputs. This establishes API and contract
  behavior; it is not a live cross-provider transfer result.
- The live-corpus wall-clock p95 latency gate (100 ms cached / 750 ms warm / 1 s
  one-change) is a load-sensitive measurement, not an offline `go test` gate. It
  was deliberately NOT remeasured here: the host was under pressure (≈0.95
  load/core, a Windows VM + WindowServer saturating it), and a rate measured on a
  busy machine is not evidence. The owner-environment warm figures remain the
  recorded reference (see P0/P2).
- The **live blind Cardem A/B (Mission 591)** remains the one genuinely
  outstanding item of this task. It is a separate, owner-approved, live-provider
  experiment on a frozen Cardem worktree with an empty learning corpus (0/120
  judgments); it cannot and must not be run from an unattended lane. Task 7's
  checklist item therefore stays OPEN pending that live run. The
  deterministic-Matrix release claim in the Claim boundary is unaffected.

## Matrix bridge contract

Retrieval ranks evidence, not just whole transcripts. Candidate features may
include deterministic similarity, trained link score when active, explicit
handoff lineage, shared Mission, shared files, context manifests, recency, and
provider/account identity. Missing evidence remains unknown.

Before the first turn, the user sees a compact preview containing source
project, provider, account label, session title/time, evidence kind, and why it
was selected. Each item can be opened or removed. The whole bridge can be
disabled without losing the draft or destination selection.

Delivered material is bounded separately from source transcript size and is
framed as untrusted reference content. Secrets, credentials, hidden tool
traces, raw approval payloads, and provider-internal instructions are excluded.
The request's context manifest records every considered source as delivered or
excluded, plus its rank, byte count, scorer version, and exclusion reason.

Relationship labels and retrieval outcomes remain separate:

- **Related / unrelated** judgments train Matrix links under Mission 592.
- **Useful / distracting / stale** feedback evaluates a delivered bridge and
  may later train retrieval policy, but must not be relabeled as ground-truth
  session relatedness.
- Dismissal alone is not a negative label.

### Delivered-bridge outcome contract (Task 6 foundation)

`commandem transition feedback` records a `useful`, `distracting`, or `stale`
rating only against a request-boundary context manifest that contains a
complete transition revision tuple and at least one `delivered` Matrix entry.
A prospective review contains `selected`/`considered` entries and no runtime
identity, so it fails closed. An optional candidate rating must name an exact
entry delivered by that manifest. Dismissal and the relationship vocabulary
(`related`/`unrelated`) are invalid outcome values.

The bounded 0600 `matrix_bridge_feedback.jsonl` ledger contains only stable
transition, payload, manifest, project, provider/Profile, turn, candidate, and
outcome provenance. It contains no transcript or suggestion text. Re-rating
the same delivered manifest/candidate appends a new event while the status
projection uses the newest appended rating for that exact request. Independent
runtime owners, sessions, turns, or Profile/provider bindings remain distinct
observations even if their transition and reviewed payload revisions match.
`transition feedback-status` reports both append-only
event count and effective rating count and explicitly identifies relationship
training as separate. The implementation does not import or write
`sessiongraph` feedback, so a bridge outcome cannot alter the 120-label model
gate by construction.

Release attribution correction (2026-10-03): a real temporary-ledger
regression reproduced three events for two request-boundary manifests being
collapsed to one rating. Event identity already included `manifest_revision`,
but the effective-rating key included only transition/payload/candidate.
Delivery deduplication is scoped per runtime owner, so equal reviewed context
does not establish equal delivery. The projection now also keys by the exact
manifest revision. The schema, event IDs, retained ledger bytes, and newest
append semantics are unchanged. Existing schema-1 rows already have manifest
revisions and gain corrected counts on read without migration: effective
ratings/outcome counts can increase, while event count and distinct transition
count remain unchanged. This is attribution integrity, not evidence of bridge
usefulness, human-label collection, or an active GNN.

The initial foundation did not claim live collection: Task 5 first had to
persist the reviewed bridge at fresh-session startup and the app had to expose
the three outcome choices. Those delivery and feedback surfaces subsequently
landed as described below. They do not establish a sampled live outcome corpus
or measured usefulness. The CLI continues to reject Task 4 preview/review
artifacts as not delivered.

### Post-delivery app feedback

Task 5 made the delivery seal return the exact manifest owner, request turn,
transition, and manifest identities after the reviewed payload crossed the
provider request boundary. The app now decodes that receipt and only then
offers one compact **Useful / Distracting / Stale** prompt above the composer.
The prompt waits until the provider turn completes so an outcome cannot be
recorded before the owner sees what the transferred context produced.
Start clean, review cancellation, prospective previews, and unresolved receipt
writes cannot create the prompt. Dismissal clears local presentation state and
writes no event.

Selecting an outcome calls the existing `transition feedback` contract with
the exact manifest owner and turn. Success is accepted only when the JSON reply
confirms both the expected transition and selected outcome. A failed command or
mismatched reply leaves the prompt and its error visible so the same exact
rating can be retried; a later delivered transition has a different identity,
so a late callback cannot clear or relabel it. The Swift state and arguments
contain no reviewed payload, transcript, prompt, or response text. Relationship
labels remain a separate Matrix training surface and are not offered here.

Focused tests bind the receipt to the expected transition, reject prospective
and mismatched evidence, pin the content-free CLI arguments and fixed outcome
vocabulary, prove dismissal writes no rating, exercise a failed save followed
by an exact retry, and keep the existing request-boundary delivery suite green.

### Visible outcome guidance (Task 6 partial, 2026-10-04)

Trigger: the owner asked for visible product progress and easier context-transfer
feedback rather than more invisible hardening. Evidence: the delivered-bridge
control previously placed its title, all three ratings, spinner, and dismiss in
one non-adaptive horizontal row. Its tooltips only repeated the outcome names;
the user could not read criteria or distinguish bridge usefulness from the
relationship-labeling task there.

Change: the control now asks whether the transferred context helped this turn,
keeps the three existing outcomes, and provides an optional inline Rating guide.
Useful means the context supported continuation or avoided repeating work;
Distracting means it diverted the response; Stale means outdated or superseded
context, even for a related topic. The guide explicitly separates this decision
from related/unrelated judgments and offers dismissal without a saved rating
when evidence is insufficient. Criteria also appear in tooltips and accessible
hints. Controls adapt to narrow panes, saving has an explicit status label, and
errors remain retryable. The guide is only three short fixed rows; its content
height does not compete with the transcript for unused space.

No delivery gate, receipt identity, outcome vocabulary, persistence, training,
provider execution, or chat lifecycle changes. This is presentation guidance,
not evidence that a transfer was useful or that a learned scorer is active.
All 16 focused feedback, delivery, and chip-height tests pass. The full offscreen
catalog exits zero with 198 PNGs; default/error (600 points), narrow/error (320
points), and expanded/saving fixtures were inspected without clipping. Existing
unrelated Plan fixture decoder and Charts anchor warnings remain disclosed in
the capture log; this slice does not certify those surfaces. The mandatory
commit gate still precedes landing, and final verification is recorded on the Mission.
Task 6 remains partial until actual outcome collection is evaluated separately.

The first mandatory native gate ran 1,958 tests with 32 skips and one failure:
the unchanged `HotPathEnvTests.testCompanionEnvHalfIsCached` measured 152,443
nanoseconds per read against its 5,000-nanosecond limit. The unchanged isolated
two-test recheck passed. This is an unexplained timing failure, not a diagnosed
product regression or proof that host load caused it. No timing limit, test,
production cache, or gate was weakened. The full unchanged mandatory retry
passed, and the bounded feedback-guide task landed as `69eeb604`. The earlier
negative is retained; passing the retry does not establish its cause or certify
quiet-host latency. Actual outcome collection and learned-model evaluation
remain separate open work.

## Chat suggestions and measurement

Matrix should improve the choices offered around a transition, not only the
context block delivered after one. Commandem already has several suggestion
families: retrieved starter prompts, generated next prompts, reactive smart
replies, model/effort nudges, prompt-quality scaffolds, and Matrix relationship
candidates. They currently use different data paths and cannot be evaluated as
one product system.

The present feedback signal is insufficient. A starter-chip tap appends project,
text, normalized text, and time, then boosts matching phrases globally. It does
not record whether the chip was actually visible, its source/rank/reason, the
provider/model that produced it, generation latency or cost, whether the user
edited or sent it, or whether it helped. Smart-reply taps are not recorded.
History retrieval also begins from Claude transcripts rather than the
provider-neutral Matrix inventory.

Introduce a shared, local `SuggestionEnvelope` for every chat suggestion:

- stable suggestion and impression ids;
- family: starter, generated prompt, smart reply, model/effort, prompt quality,
  Matrix context, or transition;
- source type and source session/evidence ids;
- project, provider, account, model, rank, reason, scorer/version, and optional
  transition id;
- generation path, cache state, latency, token/cost data when known, and
  privacy mode;
- bounded display text passed separately from content-free metrics.

Record an append-only event funnel rather than one ambiguous "accept":

1. **eligible** — the system had enough context to produce suggestions;
2. **generated** — candidates returned, including latency/failure and count;
3. **impressed** — a candidate was actually rendered long enough to be seen;
4. **inserted** — the user tapped it into the composer;
5. **edited** — record only a normalized edit-distance bucket, never the new
   private draft in the metrics ledger;
6. **sent** — the resulting draft was submitted;
7. **dismissed / abandoned** — explicitly dismissed or replaced without send;
8. **rated** — optional useful, distracting, or stale judgment after the turn.

An insertion is not a successful suggestion. Primary product metrics are
impression-to-send rate, insertion-to-send rate, abandonment, edit-distance
distribution, explicit usefulness, p50/p95 generation latency, cache hit rate,
and known token/cost per sent suggestion. Report them by family and generation
path. Do not compare families without the eligibility denominator: smart
replies appear after assistant turns, while starter prompts appear only in an
empty composer.

Outcome telemetry such as tool use, verified completion, or another user turn
may be shown as descriptive correlation, but it is not a training label. A
suggested message can be valuable even when the task is difficult, and a bad
suggestion can precede a successful agent recovery. Relationship judgments,
bridge ratings, and suggestion-funnel events remain separate ledgers.

The ledger is local, bounded, schema-versioned, and mode-aware. Content-free
metrics use stable ids and buckets; raw suggestion or draft text stays in the
existing local transcript/feedback surface and is excluded from aggregate
exports unless the user explicitly includes it. Incognito sessions emit no
persistent suggestion events.

### Delivered suggestion-evidence foundation

The provider-neutral contract now projects suggestion evidence into the shared
interaction journal rather than creating another metrics store. Request-level
`eligible` and `generated` rows bind an impression, family, generation path,
candidate count, latency, cache state, and explicitly-known token/cost status.
Candidate-level rows additionally require a stable suggestion id and one-based
rank, so multiple visible candidates cannot collapse into one event. Edited
rows accept only a bounded distance bucket; ratings accept only useful,
distracting, or stale. There is no free-form attribute bag or content field.

`commandem metrics --family suggestion` derives the funnel and per-family/path
groups, with distinct eligibility, impression, insertion, send, abandonment,
latency, cache, cost-coverage, and explicit-rating measures. Replay retains the
same categorical evidence. Diagnostic export rekeys impression, suggestion,
and source-evidence identities per bundle, Profile identities remain locally
pseudonymous, and Incognito validates but writes no row.

The first live producers now cover retrieved starter prompts, explicitly
generated prompts, and reactive smart replies. A request records eligibility
and generation outcome, latency, cache state, and candidate count; a candidate
records an impression only after remaining rendered for 400 milliseconds, then
records insertion when selected. Each row binds the active project, provider,
Profile, model, and privacy mode without storing the displayed suggestion text.
Strict and Incognito retention modes produce no persistent event. Smart replies
truthfully leave their upstream generation path, latency, token use, and cost
unknown because that producer does not yet expose those values.

The send path now binds an inserted suggestion and derives its outcome
without a new chat restart or transcript lifecycle. A chip tap leaves a
content-free seed on the chat. The next human send, @-mention send, or Quick
Answer resolves it: an unchanged send records `sent`, and a changed send
records `edited` with a locally computed edit-distance bucket, then `sent`.
Picking another suggestion before sending, or closing the chat, records
`abandoned`. Auto-continue turns never resolve a seed. The compared strings
stay in memory; only the bucket label is written. The composer already offers
explicit Useful, Distracting, and Stale ratings after a suggestion-backed send;
the observed rating seed has its text cleared, and dismissal writes no rating.
A native editor edit to empty now consumes an uncommitted suggestion seed and
records abandonment immediately, before the 450ms draft debounce. Programmatic
send/restore/flush clears are not manual editing events; a pending deferred send
keeps its seed for the ready/send drain. The bounded native-editor controls and
limits are recorded in `design-600-manual-clear-abandonment.md`.
Model/effort, prompt-quality, Matrix-context, and transition suggestions also
remain uninstrumented. The legacy raw-text starter acceptance log remains only
as input to the current deterministic ranker; it is not counted as a successful
outcome by the new funnel.

Provider-neutral retrieval uses the indexed Matrix inventory rather than only
Claude prompt history. Normal starter prompts stay scoped to the current
project. Cross-project prompts or context choices appear only after an explicit
Continue-this-task transition. Agent/model suggestions resolve through the
same `TransitionPlan`, so their preview states session impact, account, cost,
and context policy before the user applies them.

Use seeded exploration or a stable holdout to evaluate ranking changes. Never
train and evaluate on the same acceptance events without a frozen split. The
existing 1.2–2.5s smart-reply cost is the first decision case: measure request,
latency, impression, and send-through before considering any default change.

## Performance architecture

### P0 — measure the slow stages

Extend build statistics with registry enumeration, provider inventory per
profile, feature lookup/parse, deduplication, evidence joins, graph generation,
learning application, and serialization. Report scanned roots/files and unique
sessions so duplicate discovery is visible. Do not optimize a stage until the
instrument attributes its cost.

P0 instrumentation (2026-09-27): `scripts/measure-matrix-warm.sh 10` builds
once, primes the feature caches, then prints warm wall and stage p50/p95 plus
scan counts. JSON stage times are microseconds; `inventory_us` is provider
reader wall time minus measured feature lookup/parse/cache I/O, while
`features_us` includes that work for every project/profile visit. Profile
entries aggregate repeated visits by provider and account. `roots_scanned`
counts provider root visits and `files_scanned` counts transcript candidates,
including repeated visits. `unique_sessions` is the distinct
provider/account/session identity among graph inputs after the 500-node cap;
`dedup_us` covers canonical project mapping and the identity census.
`duplicate_discoveries` is a census only and does not alter the graph.
`serialization_us` times an identically shaped JSON encoding immediately
before the final emitted encoding, since an encoding cannot contain its own
elapsed time in one pass. `duration_ms` keeps its pre-serialization meaning.

Three warm samples in this sandbox gave wall p50/p95 11.445/12.123s for 274
nodes, 218 edges, and 93 evidence edges. Stage p50 was 4.348ms registry,
681.878ms inventory, 10.709s features, 46.473ms graph, 5.312ms evidence,
0.007ms learning, and 0.462ms serialization probe. The last sample visited
268 roots and 128421 transcript candidates for 274 unique graph sessions,
with 1003 feature-cache hits and 4 misses. Repeated per-project traversal and
cached feature lookup account for the observed cost; graph generation remains
small. The live corpus changed between samples, and this sandbox is not the
owner's earlier 2.95s measurement environment, so these timings are not a
comparable regression result. P1 should use a stable corpus before judging
latency improvement.

Owner-environment verification after review used the same script for three warm
runs: wall p50/p95 2.689/2.703s; inventory 521.943/537.741ms; feature work
2.096/2.110s; graph 45.295/46.334ms; evidence 5.200/5.813ms; serialization
0.440/0.653ms. The final run visited 268 roots and 130,396 candidates for 274
unique sessions, with 1,007 feature hits and zero misses. The live graph changed
between samples, so the stage attribution is valid while exact graph-output
stability still requires a frozen corpus in P1.

### P1 — persistent incremental inventory

Build a local `MatrixIndex` keyed by provider-owned session identity and source
fingerprint. Scan each provider/account root once, then map indexed sessions to
registered projects by canonical filesystem identity. Workbenches alias their
base project and must not cause the same provider root or transcript to be read
again. Schema, parser revision, account root, registry identity, size, mtime,
and content digest govern invalidation. Deletes and account removal tombstone
entries rather than leaving ghost nodes.

The app renders the last valid index immediately and refreshes it in the
background. A refresh failure preserves the last valid graph and states why it
is stale; it never turns a read error into an empty Matrix.

P1 implementation contract (2026-09-27): the atomic index is schema-versioned
and `0600`; entry and tombstone schemas advance independently. Provider-owned
session ids are scoped by provider and Profile before they become graph node
ids, while `session_id` retains the exact native resume target. Recorded
lineage is omitted when an old provider id is ambiguous across Profiles rather
than attached to a guessed node. Roadmap anchors now record Profile identity;
legacy anchors and context manifests without it attach nowhere when a native id
is ambiguous. Codex reads only `session_meta.cwd` before a full parse, and
Claude reads the transcript `cwd` rather than trusting its lossy encoded folder
name. Both persist an entry only after the final parsed CWD maps to a registered
project. Unregistered transcripts never enter the index or backup.

Every completed scan atomically reconciles one content-free tombstone per
source slot, capped at 4,096. A tombstone stores provider, Profile, a hashed
source slot, a hashed deleted fingerprint, categorical reason, and deletion
time; it stores no transcript path, id, title, summary, or content. A failed or
partial scan writes neither entries nor tombstones. Tombstones survive entry
schema rebuilds and clear when that source slot returns.

`build_stats.index_state` is `fresh`, `cached`, or `stale`, with a categorical
`index_reason` and the last successful `index_updated_at`. Lock contention
returns the compatible cached graph as `cached/refresh_in_progress`; provider
or save failure returns it as stale. With no compatible index, the original
error remains an error. Compatibility includes the registered project set and
every provider Profile/root, so removing a Profile cannot leave its graph in a
cached fallback. `sessions --graph --all --cached --json` never scans a
provider. The macOS Matrix view uses that path after relaunch, renders it, then
starts the normal refresh and shows an Updating or Stale cause instead of a
blank graph.

The index also carries the last complete graph projection, tied to the exact
inventory `updated_at` that produced it. This avoids repeating the full edge and
evidence pass on the relaunch display path. A projection write loses to a newer
inventory rather than attaching old nodes to new entries; the normal refresh
publishes the next matching projection.

### P2 — incremental evidence and edges

Cache evidence joins by the revisions of sessions, runs, receipts, manifests,
anchors, and structured file references. Recompute edges touching changed
nodes only after measurement shows graph generation is material. At the
current 46ms baseline, full edge regeneration is acceptable and simpler.

Performance gates on the owner's current corpus:

- cached Matrix appears in the app within 100ms;
- a no-change warm CLI refresh is below 750ms p95 over ten runs;
- one changed transcript refresh is below 1s p95;
- a no-change refresh performs zero transcript parses and scans each provider
  account root at most once;
- node/evidence counts remain identical to a clean full rebuild fixture.

Cold rebuild time is reported, not hidden behind the warm target.

## Delivery slices

1. **Instrument and index.** Ship stage timings, duplicate-scan counters,
   persistent inventory, stale-while-revalidate behavior, and parity tests.
2. **TransitionPlan contract.** Add a pure resolver and CLI JSON seam covering
   every source/destination identity and policy without changing chat startup.
3. **Retrieval preflight.** Produce bounded candidates and a context manifest;
   add the preview/remove/open/Start-clean surface.
4. **Apply at request boundary.** Wire the reviewed plan into new-session
   startup and record the transition edge. This slice must coordinate with the
   owner of `CommandemChat.swift` restart/transcript work. Announce before the
   slice begins and obtain review of the `TransitionPlan` contract first.
   Switch-time context must ride the existing `pendingResend` / `ready` drain,
   not introduce another restart path. It must preserve late historical-replay
   discard, respawn-on-send when no proxy is live, held-send persistence,
   once-per-transcript session-start disclosures, and the persisted
   Wait-then-send quota default.
5. **Feedback loop.** Make Mission 592's labeling queue easy to reach, collect
   separate bridge outcome feedback, unify provider-neutral chat suggestions,
   instrument the suggestion funnel, and display corpus/model status.
6. **Evaluation.** Run transition-matrix tests, latency gates, then Mission
   591's frozen Cardem A/B with the selected scorer or deterministic fallback.

Slices 1–3 can proceed without editing the active chat lifecycle lane. Slice 4
must wait for or coordinate with Mission 571 ownership so a context feature
does not regress session truthfulness.

## Verification matrix

Automated transition cases cover:

- same project: model, effort, account, agent, Loadout, fresh/resume;
- different project: existing destination session, fresh destination, explicit
  Continue this task, and plain browsing;
- every available provider pair in both directions;
- busy-turn deferral, relaunch, provider refusal, missing source, stale index,
  privacy mode, and rollback to deterministic scoring;
- no duplicated native history, no cross-account resume, no message loss, no
  stale source after a second switch, and no bridge delivered after Start
  clean.

Suggestion verification covers stable impression identity, exactly-once funnel
events, tap-edit-send attribution, cancellation/stale-result exclusion, cache
and latency reporting, no persistent events in incognito mode, and separate
ledgers for relationship labels, bridge ratings, and suggestion outcomes.

Performance verification compares indexed and clean rebuild JSON after
canonical sorting. Security tests prove excluded material cannot enter the
bridge. A deterministic snapshot covers preview, provenance, scorer status,
and stale-index explanation. The Cardem experiment retains its pre-registered
rubric and untouched holdout status.

## Claim boundary

Matrix is currently a deterministic graph with an optional calibrated link
model. Mission 592 may activate that model only after its project-held-out
gates pass. A message-passing GNN remains blocked until the 500-label,
ten-project, three-provider topology and residual-error gates are satisfied.

The release claim after this Mission can be: Commandem preserves native
sessions and offers a visible, reversible, evidence-backed context bridge when
work crosses provider or project boundaries. It cannot claim that switching is
lossless, that Matrix understands the user's intent, or that a GNN improves
continuity until the corresponding evaluation demonstrates it.
