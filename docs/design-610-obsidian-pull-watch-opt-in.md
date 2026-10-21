---
mission_id: m-2fc6d03d
---

# Explicit Obsidian vault Pull/watch admission

Status: DESIGN PROPOSAL ONLY, 2026-10-21. The coordinator approved this document,
not implementation, runtime controls, or a change to existing authorizations.
Task `t-a1fcbeeb` and its parent remain open. All criteria below are preregistered
requirements for a later approved unit; none was executed for this document.

## Trigger, evidence, mechanism and boundary

The ancestry-first Notes & Comments audit found that recursive ordinary-directory
watching has already landed, while durable Obsidian setup deliberately remains
push-only. `markdown_file_binding.go` defines the distinct `obsidian_vault_files`
provider and `obsidian-vault-files/v1` evidence; its watcher feature is unsupported.
`PrepareLocalMarkdownBindingSetup` and `ApplyLocalMarkdownBindingSetup` disclose
no import/watch and persist `PushEnabled=true`, `PullEnabled=false`.

The watch manager selects only ordinary `local_markdown` pull bindings and builds
an ordinary directory adapter. Its health projection has the same selection.
This is a coherent authorization boundary, not a selector bug. Simply adding
the vault provider would erase a meaningful distinction without owner consent.
Existing configured-vault delivery, retry, stable IDs, Markdown bodies and
attachment references already work; this proposal must preserve them.

Three source edges require more than selector changes:

- `StartLocalMarkdownWatcher` calls `adapter.ensureRoot()` before initial typed
  Pull. It can create the managed namespace and kind directories. Starting a
  watcher is therefore neither metadata-only nor guaranteed to leave a vault
  unchanged.
- Its cancellation path performs a bounded final Pull. Revocation must fence
  that pass and any in-flight page; cancelling a context alone is insufficient.
- Saved Comment validation explicitly requires push-only local-primary
  configuration. Turning a saved binding bidirectional breaks that workflow
  unless the new mode is deliberately supported and independently qualified.

The existing namespace is `vault/Commandem/{notes,comments}`. Inspection must
check real vault/config/namespace directories without reading `.obsidian`
settings or unrelated notes. Background Pull feeds the existing typed inbox
and checkpoint, not a new native merge engine, queue or synchronization store.
This does not enable Obsidian Sync, cloud replication, Properties rewriting,
binary attachment copying, external account authentication or live editor
certification. WebDAV, CloudKit, peer and private-auth work stays parked.

## Proposed consent and compatibility contract

The first implementation should offer one explicit combined Pull-and-watch
opt-in; it must not infer watch consent from `PullEnabled`. Existing setup,
legacy evidence, push-only delivery/retry and default startup remain unchanged.
A future manual-only Pull mode needs its own review; do not silently add it to
this first unit.

Preserve the existing binding ID and managed artifact identities. A second
binding for the same files is not a transparent workaround: managed metadata,
remote IDs and index reconciliation are binding-scoped (`local_markdown.go`).
Likewise, replacing the provider or global evidence constant without explicit
legacy dispatch would strand saved configuration and retry.

Recommended representation, subject to implementation approval:

- Add an optional versioned watch-admission record to the existing capability
  binding, not a second store. It contains an exact nonempty consent generation,
  grant state, reviewed contract digest and accepted watch evidence revision.
  Absence, unknown version or unsupported evidence means no watch permission.
- A reviewed promotion keeps the binding ID, logical account/Profile/project,
  exact namespace and mapping identity, and explicitly selects bidirectional
  local-primary semantics. Capability/watch evidence dispatch distinguishes
  the new reviewed mode from legacy `obsidian-vault-files/v1`; old v1 bindings
  never gain watcher support merely because a newer daemon exists.
- Strict configured-adapter reconstruction must accept both explicitly supported
  legacy and new profiles. Do not replace the v1 constant or generally loosen
  strict decoding. New saved Comment operations must recognize only the exact
  new reviewed mode while old v1 operations retain their original contract.
- Promotion is refused while a pending capability review or nonterminal outbound
  operation depends on the old contract. Completed records stay immutable.
  The review states whether an existing Pull cursor is retained or a new initial
  scan is required; no implicit cursor reset is permitted. Proposed first rule:
  preserve the cursor for an identical binding/container/mapping and prove replay
  deduplication; refuse ambiguous prior configuration rather than guessing.

State evolution follows CLAUDE.md's Contract resilience doctrine: add optional
fields, advance the store's supported schema ceiling if older read-modify-write
could discard admission, and test that older writers refuse rather than strip
it. Unknown admission cannot authorize I/O. Raw contract preservation, strict
old/new evidence dispatch and safe read degradation require explicit version
fixtures; they are not certified by this design. No new wire enum, flag, JSON
producer or current capability claim is installed here.

## Admission helper shape

Proposed helpers (names illustrative, no functions are added):

1. `PrepareObsidianWatchAdmission(store, request)` inspects the saved binding and
   vault scope read-only. The request selects one exact binding/current contract
   digest, expected evidence, and the combined enable or revoke action. Derive
   account/Profile/project/path from saved state, not caller substitution.
2. The returned plan includes before/after configuration, exact scope, disclosure
   of initial/background reads and possible managed-directory/index writes,
   cursor treatment, fixed denials, and a digest binding the whole review.
   Preview performs no reconciliation, watcher registration, namespace creation,
   settings reads, outbox mutation or provider call.
3. `ApplyObsidianWatchAdmission` recomputes the plan, validates exact approval,
   and rechecks inside the store lock. Promotion writes configuration only.
   The subsequent daemon phase may create the disclosed namespace and perform
   initial Pull. Exact repeated apply is idempotent; changed state requires a
   new review. Incognito refuses persistent admission.
4. A shared admission predicate is used before startup side effects, before every
   watch-triggered Pull and before any index/inbox/cursor mutation. It checks the
   current grant generation, binding, direction, evidence and scoped adapter.
   The typed page's atomic captured-state comparison must also include consent
   generation. Merely checking before asynchronous I/O is insufficient.

Do not reuse `SaveCapabilityBinding` unchanged for admission/revocation: current
contract updates reject pending reviews/outbox and reset checkpoints. A dedicated
atomic mutation must preserve unrelated operations and cursors and meet the
reviewed promotion rules. This is a proposed implementation requirement, not a
new generic binding API or permission to bypass existing checks.

## Watch lifecycle, revocation and truthful health

Use `NewConfiguredMarkdownAdapter` with strict vault mode; never fall back to
`NewLocalMarkdownAdapter` after a vault refusal. Admission precedes `ensureRoot`
and registration, including an event or scope change racing startup. Only the
managed namespace/kind directories may be watched. Existing recursive limits
and error handling remain the transport baseline, not permission to watch the
whole vault or `.obsidian` settings.

Revalidate scope before the unchanged-binding heartbeat, not just when creating
a watcher. Removing `.obsidian` need not emit a managed-directory event; the
manager must periodically detect that condition, suspend work and report a
fixed degraded code. Detection is bounded by reconciliation scheduling, not
instantaneous or a kernel access guarantee. Each actual Pull still rechecks.

Revoke persists a new disabled consent generation before handle retirement and
must remain possible despite outbound backlog. No new watch-triggered read,
index update, inbox event or cursor commit may use the revoked generation.
An already-started OS read cannot be undone; discard its result and require
pre-write checks for the adapter's local index, which can otherwise change
before a later shared-inbox refusal. Admission validation and local index mutation
must serialize with revocation under one defined lock/lease ordering or an
equivalent atomic generation protocol; a check immediately before a write still
leaves a check/revoke/write race. Lock acquisition order, cancellation and crash
recovery must be specified and tested before activation. The cancellation/final-Pull path needs an
explicit authorization-aware stop, not the current unconditional shutdown pass.

Revoking automatic watch does not erase prior content, conflicts, cursors,
receipts, reviews or queued operations. If general Pull permission is separately
removed, the same predicate rejects it too. This proposal adds no manual-only
Pull command and makes no claim that watch revocation deletes all pre-existing
permissions. Returning to push-only mode is a separate reviewed transition with
saved-operation compatibility; do not silently rewrite it during shutdown.
Re-enabling requires a fresh approved generation, never resurrection of a revoked
one. Unknown future generation/state cannot be treated as enabled.

Configuration removal keeps the existing unused-binding rules: watched bindings
usually have checkpoints/history and cannot simply be deleted. Stop/disable is
not delete. Failed startup closes only resources it created; retiring a changed
watcher cannot finalize an import under its old grant.

Health must identify binding plus active contract/consent generation, not recycle
BindingID-only running evidence. Distinguish enabled-not-started, running,
degraded, stale, stopped and disabled with content-free codes. Missing/corrupt
health cannot imply success. Legacy push-only bindings receive no invented
watch failure. Reads of catalog/health never enable, migrate or start a watcher.

## Criteria before any later implementation sample

| ID | Required observation and opposite |
| --- | --- |
| V1 | Current-source legacy vault setup is push-only and remains unwatched across daemon reconciliation/restart and catalog/health reads. Ordinary Local Markdown Pull watching is the healthy positive. This mandatory negative must stay green after treatment. |
| V2 | A new exact approved admission reaches the real manager/strict vault constructor and initial typed Pull; an independent nested write enters the exact durable inbox before manual Pull or Close, with the edited fixture's exact source ID, body, revision and attachment references, stable remote identity and deduplicated replay. Instrument startup and request delivery, not just a helper result. |
| V3 | Missing consent, wrong/stale digest, substituted binding/account/Profile/project/path/mapping/evidence/direction, unknown version and Incognito refuse before namespace/index/content mutation. Assert exact pre/post bytes and zero watcher starts. |
| V4 | Missing or symlinked vault/`.obsidian`, symlinked or invalid managed namespace, scope loss without a managed event, and retargeted paths refuse with no directory fallback/import. An absent managed namespace may be created only by admitted startup under its explicit disclosure. Still-authorized restored scope may recover; revoked scope cannot. |
| V5 | Revoke before startup, during controlled Pull and immediately before Close. No revoked-generation index/inbox/cursor commit or shutdown import; preserve prior history/backlog and close the owned handle. Deliberately omit the admission fence in a test-only counterfactual and observe the exact forbidden effect. |
| V6 | Existing v1 saved Comment delivery/retry/replay still works; push-only vaults stay unwatched. Explicit new-mode operations are separately qualified. Pending old reviews/outbound operations block promotion without mutation; completed history and cursor policy remain exact. |
| V7 | Restart, failed startup, binding removal/retarget, stale health and generation change cannot show old running health. Unchanged valid bindings do not repeatedly restart. Version fixtures prove old-writer ceiling refusal and no loss of admission or old fields. |
| V8 | Unrelated vault notes/settings and attachment bytes remain unread by scoped test instrumentation and byte-identical. Errors/health/receipts omit paths, account/Profile/project values and canary content; binding ID and opaque contract/consent identifiers remain permitted. References alone are preserved. |

A new helper that does not compile on old code is INVALID, not a behavioral RED.
Before treatment, a test must deliver supported configuration to the actual
selection path and independently witness the old permission/selection boundary;
report unsupported new admission honestly. The central push-only negative is
not expected to fail: an unsafe selector expansion must make it fail as the
instrument's counterfactual. A later frozen candidate must also show the new
explicit mode succeeds; a gate seen only green does not certify either side.
Stop on unexpected failure and retain the original result; do not widen timeouts
or use final shutdown/manual Pull to rescue event-delivery claims.

## Later file scope and approval gate

If approved, propose small ordered units: (1) versioned admission/promotion and
compatibility fixtures; (2) shared predicate, strict manager startup and health;
(3) index/page/Close revocation fences plus deterministic delivery controls;
(4) narrow CLI preview/apply and real-binary private-fixture acceptance. Candidate
files are `markdown_file_binding.go`, `local_markdown_binding_setup.go` only for
shared validation without changing old setup, new admission helpers/tests,
`local_markdown_watch_manager.go`, the narrowly necessary watcher lifecycle and
adapter index paths, `surface.go`, saved Comment validation, and typed capability
capture/commit comparison. Runtime admission must remain disabled until all
startup, index, page and Close fences are qualified together; intermediate
ordered units must not enable the manager or advertise watcher support. Store-schema work is conditional on the chosen field
representation. None is approved or changed by this document; the final exact
path partition must be coordinated before code.

All later controls must use private synthetic vaults, scoped fake starters and
bounded filesystem samples; focused nice/jobs-2 Go tests only under the current
coordinator rules. No Swift/native build, live app/editor, provider, installation,
WebDAV/CloudKit/peer/private-auth work, or publication is part of this proposal.
Schema/evidence representation, promotion compatibility and cursor policy need
explicit coordinator/owner approval before implementation. Design quality does
not close `t-a1fcbeeb` or any other adapter task.
