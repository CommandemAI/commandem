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

## Performance architecture

### P0 — measure the slow stages

Extend build statistics with registry enumeration, provider inventory per
profile, feature lookup/parse, deduplication, evidence joins, graph generation,
learning application, and serialization. Report scanned roots/files and unique
sessions so duplicate discovery is visible. Do not optimize a stage until the
instrument attributes its cost.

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
   owner of `CommandemChat.swift` restart/transcript work.
5. **Feedback loop.** Make Mission 592's labeling queue easy to reach, collect
   separate bridge outcome feedback, and display corpus/model status.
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
