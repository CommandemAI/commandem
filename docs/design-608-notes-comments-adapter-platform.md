---
mission_ids:
  - m-bc37d675
  - m-db5d3c91
  - m-2fc6d03d
  - m-1c5df524
  - m-5d9ca38d
  - m-12cac70f
  - m-82bf02d2
  - m-bf5eb082
---

# Notes & Comments collaboration and adapter platform

Status: implementation underway; the native taxonomy, provider-neutral
contract, native store, durable shared operations runtime, outbound
privacy/receipt gate, deterministic adapter conformance, product destination
review/defaults, Local Markdown reference adapter, provider-neutral CLI read
contract, read-only Swift product catalog, and reviewed Local Markdown CLI
write action are implemented; desktop writes and external adapters remain open

## Trigger and evidence

The owner asked for Notes and Comments to be shareable and editable by other
people without making GitHub the only solution, then explicitly requested the
full provider set plus additional adapters.

The current product has useful but disconnected pieces:

- `commandem notes` appends timestamped Markdown lines to one private
  per-project scratchpad;
- Campaign and Mission comments are embedded in `commandem.toml` and edited by
  the roadmap writer;
- activity comments are append-only records keyed to feed events;
- Board Messages are addressed, unread-aware handoffs in another store;
- Agent Chat starts or resumes a model conversation rather than a human
  discussion;
- GitHub issue promotion and two-way Mission/task synchronization occupy the
  most visible sharing path;
- Notion and Linear integrations are one-way status sinks with unrelated
  schemas and semantics.

The observed mechanism is fragmentation, not a missing GitHub button. Five
stores and several icons use note, comment, message, and chat language without
a shared target, visibility, revision, audience, or destination contract. A
new provider implemented directly in any one pane would multiply that drift.

## Scope refinement

This Campaign deliberately permits narrow multi-user collaboration for
**Notes and Comments attached to coding objects**. It does not turn Commandem
into a general project-management suite.

In scope:

- Notes and Comments attached to a Project, Campaign, or Mission;
- human and agent authors with explicit provenance;
- local editing, offline work, version history, mentions, attachments, and
  optional external synchronization;
- multiple collaborators when the chosen provider supports them;
- external systems acting as a selected canonical source or mirror.

Still out of scope:

- generic non-coding tasks, calendars, email clients, or document databases;
- team roles, payroll, staffing, or a second assignee system;
- silently making a hosted Commandem service authoritative;
- treating Board Messages, Agent Chat, Notes, and Comments as interchangeable;
- claiming a provider feature its API and conformance evidence do not prove.

The default remains local-first and single-owner. Collaboration is enabled per
binding and carries the audience, provider, account/Profile, and authority
mode in durable state.

### Deliberate boundary evidence (Task 10)

Trigger and evidence: the adapter catalog and later provider Missions make the
collaboration program look broader than its native product boundary. The
shipped contract already permits only `note` and `comment` artifacts attached
to `project`, `campaign`, or `mission` targets, but the negative implication
was documented here without a focused regression bearing the product decision.

Mechanism: a future adapter could mistake an external provider's generic work
management model for Commandem's native model. That would let provider fields
quietly introduce a second assignee system, generic tasks, calendars, or a
hosted Commandem authority even though none is a valid collaboration target.

Change and effect: the existing closed target validation remains the product
guard. A focused regression now proves that Project, Campaign, and Mission are
the permitted coding-object targets and that `assignee`, `task`, `calendar`,
and `hosted_system_of_record` fail at the same projection boundary every
adapter uses. Existing roadmap tasks and due dates remain planning projections;
they do not become collaboration artifacts. A selected external system may
still be an explicit canonical source or mirror for a binding, but there is no
implicit hosted Commandem system of record.

Confidence: high for the native and adapter-input boundary because the real
projection validator is exercised. Provider-specific field mappings remain
subject to the capability, privacy, and conformance gates in Missions 609-615.
This closes the scope-record task without implementing Mission 608 Tasks 6-9
ahead of Mission 609's privacy engine.

## Product vocabulary

The five user-facing conversation actions are also frozen as the versioned
`internal/collabsync.ConversationDefinition` wire table. That table carries
the allowed target kinds plus audience, persistence, notification, and failure
semantics; it additionally makes agent-start, quota-spend, and external-write
effects explicit. Product surfaces consume that distinction rather than
inferring behavior from a shared speech-bubble icon.

### Note

A Note is a mutable document. It has a stable identity, a current revision,
revision history, author/editor provenance, visibility, and optional
attachments. A target may have a default Note plus named Notes. Notes are
private by default and do not generate notifications for ordinary edits;
mentions and explicit watcher settings may notify.

### Comment

A Comment is an entry in a chronological thread attached to one target. It may
reply to another Comment and may be edited or tombstoned without erasing its
history. Comments can generate notifications according to mentions, watches,
priority, and silent-mode preferences.

### Board Message

A Board Message is an addressed handoff or status message between projects or
the owner. It has sender/recipient and unread state. It is not a Comment merely
because both may appear in Notifications.

### Agent Chat

Agent Chat is a provider session that can spend quota and invoke tools. A
speech-bubble action labeled Comment must never start Agent Chat. The separate
action is **Work in Chat**.

### External mirror

An external mirror is a binding between a native target/thread/document and a
provider object. It is never inferred from a repository remote or created by
clicking Comment. Creating or changing a binding is an explicit, reviewable
operation.

## Canonical contract

The Go core owns one additive, versioned contract. UI and adapters consume it;
they do not recreate it.

```text
TargetRef
  kind: project | campaign | mission
  project_id
  object_id
  display_path

NoteDocument
  id, target, title, current_revision
  visibility, created_by, created_at

NoteRevision
  id, document_id, parent_revision
  portable_body, body_hash
  author, created_at, provenance
  attachment_refs, provider_loss_report

CommentThread
  id, target, visibility, watchers

CommentEntry
  id, thread_id, parent_id
  body, revision, author, created_at, edited_at
  mentions, reactions, attachment_refs, tombstone
  origin, provider_ids

SyncBinding
  id, adapter, Profile, target, remote_container, remote_object
  authority_mode, direction, capabilities_revision
  cursor, local_revision, remote_revision, last_result
```

Stable Project, Campaign, and Mission identities are mandatory. Display
positions and titles are never synchronization keys.

Every author identity records its kind (`human`, `agent`, `provider-user`, or
`unknown`) and source. Commandem may show a friendly label but must not merge
identities from two providers without explicit evidence.

## Authority and direction

Each binding chooses one of three modes:

1. **Local primary** (default). Save locally first, then mirror through the
   durable outbox. A provider failure cannot lose or block the local edit.
2. **External primary.** The provider owns the shared document/thread.
   Commandem keeps a bounded local cache, binding, and receipts; offline edits
   remain drafts until the external precondition succeeds.
3. **Bidirectional mirror.** Both sides may change. Comments merge by stable
   operation identity. Concurrent Note revisions create a visible conflict;
   neither side silently wins.

Direction is independently `push`, `pull`, or `both`, but invalid combinations
are refused. For example, external-primary plus push-only would imply a source
Commandem cannot observe.

The shared `AuthorityEngine` enforces these modes over the native and operations
stores. An omitted authority becomes Local primary at binding save; every other
unknown or impossible authority/direction pair fails closed. Local-primary and
Bidirectional local changes validate their exact projection, commit native
content first, and only then create the idempotent mirror operation. If the
outbox write fails or the process stops between those steps, the local content
remains durable and replay creates at most one operation.

External-primary local edits are stored as mode-0600 drafts containing their
canonical change and evidence-bound preview. They do not change native current
content and do not enter the outbox until a later explicit provider-precondition
workflow promotes them. This slice deliberately does not pretend an offline
draft reached the authoritative provider.

Inbound Comment operations merge by the binding-scoped durable provider event
identity. A crash after native append but before the merge marker is safe:
replay recognizes the exact Comment bytes, writes one merge record, and marks
the inbox event applied. Reusing a Comment identity for different content is
refused rather than overwritten.

Inbound Notes advance only when the remote parent is the current revision (or
are recognized as an already-known ancestor/replay). Two descendants of the
same base create a persistent `NoteConflict` carrying both exact revisions and
the remote change. The current local revision and pending inbox event remain
unchanged. Conflict resolution and its receipt/revision are intentionally not
invented here; the subsequent conflict-review task must make the owner's choice
explicit.

Deletion is always a tombstone plus a provider receipt until retention policy
allows compaction. A remote disappearance is not assumed to mean intentional
deletion when authentication or pagination failed.

## Adapter capability contract

An adapter reports each capability as `supported`, `partial`, `read_only`,
`write_only`, or `unsupported`, with a reason and the provider version or
evidence date.

Capabilities include:

- read/create/edit/delete Notes;
- revision history and optimistic preconditions;
- read/create/edit/delete Comments;
- replies, resolution, reactions, mentions, and watchers;
- attachments and portable rich text;
- permissions, sharing, private resources, and audience preview;
- webhook/change-feed support and cursor-based polling;
- offline writes, idempotency, and deletion tombstones;
- server-side search and deep links.

The UI derives controls from this contract. It does not optimistically show an
Edit or Delete action and wait for the provider to reject it.

MCP and generic REST adapters do not receive blanket capability credit. They
must expose deterministic identity, mutation, pagination/cursor, error, and
receipt behavior like every built-in adapter. A free-form model tool call is
not a synchronization contract.

## Synchronization engine

### Write path

1. Validate target, visibility, privacy classification, destination, Profile,
   audience, and advertised capability.
2. Commit the native operation or external-primary draft atomically.
3. Append an idempotent outbox operation containing hashes and references, not
   credentials.
4. Execute immediately when online or leave it queued with a disclosed state.
5. Persist the provider response, remote revision, cursor, retry posture, and
   a content-safe receipt.
6. Refresh counts, thread state, Notifications, Matrix/Search projections, and
   Sync History from canonical state.

### Read path

1. Use webhook/change-feed events when authenticated and verified.
2. Otherwise poll from the last durable cursor with a provider-specific floor
   and backoff.
3. Rebind every remote object to an exact target and provider account before
   applying it.
4. Deduplicate by provider event/object/revision identity.
5. Apply compatible comment operations, advance a Note revision, or create a
   conflict item.
6. Record partial pages, throttling, lost authorization, and cursor resets as
   explicit states rather than an empty successful read.

### Durable operations contract

`collaboration-operations.json` is schema-versioned separately from native
content and adapter payloads. It is a mode-0600, locked, atomically replaced
store containing runtime bindings, checkpoints, outbox operations, inbox
events, and deletion tombstones. Corrupt state is quarantined; future-schema
state may be inspected but an older writer refuses to rewrite it.

Each capability binding contains the capability-owned contract, its digest and
evidence revision, plus one credential **reference** bound to the same Profile.
References are limited to an environment-variable name or `keychain:item`;
resolved secret values never enter this package or its JSON. Notes/Comments and
Planning now share `CapabilityOperationsAdapter`, whose opaque push/pull
envelopes contain the reviewed payload and reference, never a resolved secret.

An outbound dry run reads the saved binding and requires current capability
evidence before calling the pure projector. It performs no provider operation
and does not enqueue. Enqueue accepts only a non-blocked, digest-valid preview
that still matches the saved connection, project, container, mapping, and
capability revision. Its operation id and provider idempotency key are stable
functions of that reviewed evidence. Retries and expired-lease crash replay
reuse both identities and the exact preview bytes.

Workers durably claim one due operation with a bounded lease. Typed failures
persist only a bounded non-secret code; transient failures use deterministic
capped exponential backoff, provider throttles also set a per-binding rate-limit
deadline, and permanent or exhausted operations stop. A stale worker cannot
complete a replacement lease. Invalid provider results fail closed rather than
remaining falsely successful.

Pulls use the durable cursor and a bounded page request. The whole returned page
is validated against the binding's project, provider, account, remote identity,
and canonical provenance before any inbox event or next cursor is committed.
Exact event replay is idempotent; a reused event id with different content
rejects the whole page and leaves the cursor unchanged. Outbound delete previews
create pending tombstones, acknowledgements preserve the provider identity, and
inbound deletion events create observed tombstones without duplicate replay.

Schema v4 retires the older concrete Notes/Comments binding, outbox, inbox,
tombstone, and `OperationsAdapter` transport. Loading a valid schema-v1-v3 file
atomically migrates those records into the `collaboration` capability, remaps
authority merge/conflict references, and preserves the original provider
idempotency key. Exact already-migrated records deduplicate; any old/new
identity disagreement fails closed without rewriting or quarantining the
reviewable source. The concrete structs remain decode-only migration input and
compatibility return values, not persisted runtime state or a provider seam.

Schema v5 adds an optional, digest-validated, content-free privacy audit to the
shared review, operation, and push receipt records. Schema-v4 records remain
valid with no fabricated audit; after a v5 write, older binaries refuse to
rewrite the file rather than dropping the new evidence.

The deterministic suite proves the provider-neutral contract and fake adapter;
it does not claim a real provider or live adapter. Product destination/review
presentation, conflict resolution, and complete receipt presentation remain
separate product work so durable shared machinery cannot be mistaken for
provider or product support.

### Reusable adapter conformance (Mission 609 Task 7)

Trigger and evidence: the engine had individually tested projections,
operations, privacy, and authority, but an adapter could not run one shared
contract across them. The audit also found a concrete trust gap: the generic
capability pull runner correctly treats payloads as opaque, so a collaboration
adapter using it directly could commit valid JSON and advance its cursor before
the `RemoteChange` provider/account/project provenance was decoded.

Mechanism and change: `RunConformance` composes capability discovery, exact
projection and review, shared outbox, typed collaboration pull, and the native
authority engine over caller-supplied isolated stores. `ConformanceDriver`
lets a provider fixture supply deterministic remote pages and exposes only
request/logical-mutation counts and cursors. The built-in
`AdversarialFakeAdapter` has no network effects and validates binding identity,
reference-only credential Profile,
advertised operations/private-resource support, exact preview bytes, review
digest, and idempotency reuse. `RunCollaborationPullPage` now decodes every
canonical change and verifies envelope identity, deletion identity, target,
provider, account, and remote provenance before the atomic inbox/cursor write.

Effect and confidence: the reusable report proves truthful capability
discovery; supported and honestly unsupported private-resource behavior;
cross-Profile no-write refusal; exact content-free push receipts; outbound
duplicate identity; one-operation retry under a throttled partial outage;
acknowledged and observed deletion tombstones; bounded pagination and cursor
continuity; exact inbound replay; conflicting-event cursor atomicity; invalid
JSON and cross-account no-write refusal; provenance-stable Comment merge; and
durable non-last-write-wins Note conflict evidence. Tests also prove an
untruthful discovery fixture fails before creating state. The report retains
one explicit open gap for each real provider's opt-in private-resource,
credential-revocation, and API round trip. At the Task 7 boundary, Local
Markdown, CLI/Swift contracts, live providers, product UI, conflict resolution,
and user-state migration were not claimed and remained Task 8 or later work.

#### Accepted-write crash replay correction

Trigger and evidence: the conformance report described duplicate delivery and
replay, but its duplicate check stopped at a repeated local enqueue. A separate
store test proved that an expired lease retained the idempotency key, yet no
test composed that recovery with an adapter after the remote side had already
accepted the write. The highest-risk window therefore remained unmeasured: a
process can stop after provider success and before `CompleteCapabilityPush`
records the result.

Mechanism and change: the adversarial fake now distinguishes transport attempts
from logical remote mutations. It retains the first exact payload digest and
provider result by idempotency key; an exact retry returns that same identity
without another mutation, while reuse with different bytes still fails. The
shared conformance run claims an operation, sends it successfully, deliberately
leaves the lease incomplete, advances the deterministic clock past expiry, and
runs the ordinary worker again.

Effect and confidence: the check requires two provider requests, one logical
remote mutation, one durable operation with two attempts, and the exact remote
identity returned before the simulated crash. This proves the provider-neutral
lease/idempotency contract against the fake without claiming that a real SaaS
honors idempotency; each live adapter must still supply its own opt-in evidence.

### Local Markdown reference and CLI read contract (Mission 609 Task 8 partial)

Trigger and evidence: the shared runtime and adversarial fake proved delivery
policy, but the first non-test adapter and consumer wire shape were still
hypothetical. A filesystem adapter also cannot honestly claim immutable remote
history, collaborator ACLs, or webhooks merely because Markdown can represent
the canonical fields.

Mechanism and change: `LocalMarkdownAdapter` consumes the same exact reviewed
`CapabilityPushRequest` and produces the same typed `CapabilityPullPage` as
every future provider. Each artifact is ordinary Markdown with a stable JSON
object inside YAML-compatible frontmatter. Stable hashed remote ids survive
human renames. A locked mode-0600 sidecar retains only binding/object identity,
semantic digests, monotonic cursors, idempotency proofs, and content-free
tombstone metadata; bodies, titles, filenames, mention/attachment details,
credential references, and idempotency keys are absent. Pushes are atomic and
mode 0600. Pull scans are bounded, refuse symlinks/path escape/cross-account
provenance, detect direct edits and missing-file deletion, page by durable
sequence, and feed the typed provenance validator before cursor commit.

The additive schema-v1 `CollaborationSurfaceSnapshot` exposes adapters,
bindings, content-free operation/inbox identities, health, conflicts,
receipts, and tombstones through `commandem sync collaboration --json`.
Capabilities distinguish the network-free Local Markdown reference from the
test-only adversarial fake. The CLI uses the read-only operations inspector, so
an empty, legacy, invalid, or future store is never migrated, quarantined, or
rewritten by inspection.

Effect and confidence: focused race tests drive a reviewed Comment through the
real shared outbox into a Markdown file and back through typed pull; they prove
portable field preservation, stable rename identity, direct-edit detection,
exact replay, deletion tombstones, private sidecar mode, content/credential
absence, and hostile account/symlink refusal. Contract tests pin non-null JSON
arrays, capability honesty, content-free projections, test-only labeling, and
zero-write empty inspection. This is deterministic local evidence only.
Filesystem watching, immutable file revision history, collaborator ACLs,
desktop write actions, legacy-user migration, and any live network provider
remain open; Task 8 is therefore not marked complete.

### Swift read-only adapter catalog (Mission 609 Task 8 partial)

Trigger and evidence: the schema-v1 collaboration surface named the Local
Markdown reference adapter and its limits, but desktop Planning and Comments
could not decode or present it. The existing comment destination review could
only say that no compatible tracker existed, while the Planning inspector knew
nothing about Notes/Comments adapters. Rendering the adversarial fake alongside
real choices or treating a command failure as an empty catalog would create
false product state.

Mechanism and change: a standalone `CollaborationSyncContract` target now
decodes the CLI envelope, requires every provider-neutral availability surface,
checks unique adapter identity and exact provider/evidence binding, and fails
closed on future schemas, null runtime arrays, missing actions, or dishonest
capabilities. The payload carries explicit content-free, local-only-default,
Incognito-no-persist/no-sync, and outbound-review-required posture rather than
leaving product copy to infer it. `CollaborationAdaptersPanel` invokes only
`sync collaboration --json`, filters every `test_only` record, and presents
Local Markdown's network, credential, Note/Comment, private-resource,
conformance, and limitation claims directly from that payload. Planning Sync
and the local Comments composer open the same panel. Load or decode failures
clear prior data and render
Unavailable; the panel has no binding, provider-write, or watcher action. The
At that slice, the CLI open-gap contract retired `swift_contract` and named
`product_write_actions`; the reviewed CLI write below narrows that open gap to
`desktop_write_actions`.

Effect and confidence: the deterministic fixture and semantic snapshot prove
that Local Markdown appears as Reference, on this Mac, without credentials,
with private-resource evidence and all three current limitations; the fake is
absent and the two CLI-owned gaps remain visible. Four focused Swift tests prove
schema refusal, catalog integrity, filtering, presentation, and unavailable-on-
failure behavior. The snapshot XCTest and post-rebase full deterministic
snapshot harness passed; the inspected 760 by 760 PNG was nonblank (86,114
bytes), unclipped, and showed the read-only/disabled-refresh state. Focused Go
contract tests and their race-enabled rerun passed. Confidence is high for
read-only desktop consumption only. Desktop binding setup and write requests,
filesystem watching, live providers, and relaunch field evidence remain open.

### Reviewed Local Markdown CLI write (Mission 609 Task 8 partial)

Trigger and evidence: the Local Markdown adapter and shared outbox could already
perform a safe write in package tests, but every product surface stopped at
read-only inspection. There was no user-invokable path that required the exact
preview and privacy decision before creating a binding or touching a Markdown
file.

Mechanism and change: `commandem sync collaboration
--preview-local-markdown REQUEST --json` now emits a content-bearing,
schema-versioned review plan without creating the operations store or the
destination directory. Product-owned defaults fix the adapter, mapping,
destination visibility, local provider posture, and local-filesystem retention;
the caller cannot weaken those fields. `--apply-local-markdown PLAN
--approve-digest DIGEST` recomputes the complete request, projection, privacy
review, and normalized destination, rejects changed bytes or a different
digest before mutation, then saves the credential-free binding, consumes the
review through the existing durable outbox, and runs the Local Markdown adapter.
The result and ordinary `sync collaboration` inspection contain only stable
identities, digests, state, and provider revision. Delivery failures retain the
outbox operation, failure code, and degraded health for repair instead of
disappearing behind an exit code.

Effect and confidence: focused tests prove preview and rejected approval create
no store or destination, an exact approved Comment reaches ordinary mode-0600
Markdown through the reviewed outbox, replay is idempotent, changed plan bytes
fail before persistence, and a hostile symlink produces visible durable retry
state without altering its target. The CLI end-to-end test repeats preview,
missing-approval refusal, apply, and artifact verification through the Cobra
surface. Go package/CLI tests and the four Swift contract/presentation tests
pass. This is a deterministic local write claim, not a live-provider or desktop
write claim. The authoritative open gap is now `desktop_write_actions`;
filesystem watching, legacy-user migration, conflict resolution UI, live
providers, and installed-app field evidence remain open.

### Event-driven Local Markdown reconciliation (Mission 609 Task 8 partial)

Trigger and evidence: the reference adapter could recognize a direct edit,
rename, or deletion only when a caller happened to poll it. The first watcher
test also convicted a more specific race: reconciling every raw editor event
immediately observed the managed file during the temporary removal in a
rename/write burst, creating a false tombstone followed by a resurrection.
That was two durable logical events for one save.

Mechanism and change: `StartLocalMarkdownWatcher` installs OS filesystem
watches on the real root plus the two bounded managed directories *before* its
initial typed pull. One worker serializes all subsequent reconciliations
through `RunCollaborationPullPage`; it never writes an alternate inbox or
cursor. Relevant `.md` signals are coalesced for a 75 ms quiet edge, with a
500 ms maximum wait so continuous churn cannot starve synchronization. A
signal arriving during reconciliation remains queued for the next pass.
Replaced managed directories are re-armed after reconciliation, and shutdown
always makes one five-second-bounded final pull so a completed write cannot be
dropped merely because its backend notification had not arrived. Errors and
callbacks expose only cause, counts, and fixed failure codes—never paths or
content. Existing root/symlink/path-escape/size/count/account checks remain the
only file-reading boundary; the locked mode-0600 sidecar and shared
OperationsStore remain the only durable state.

Effect and confidence: focused tests begin with the real reviewed outbox, then
prove startup reconciliation, stable-id rename without a new logical event,
external edit, byte-identical save deduplication, deletion tombstone, exact
restart replay, hostile-symlink refusal and recovery, bounded progress during
continuous writes, and a write-immediately-before-close flush. The initial
false-delete/resurrection result is retained as the mechanism evidence; the
corrected suite and three race-enabled repetitions pass. All Local Markdown
tests, the full Go suite, the collaboration race gate, vet, native and Linux
builds, and standalone end-to-end tests also pass. This proves the
event-to-typed-pull seam on the macOS test host and its cross-platform build;
it does not prove a live product watcher. Product lifecycle wiring, filesystem
watch health in the collaboration surface, legacy-user migration, conflict
resolution UI, and live providers remain open, so Task 8 is not complete.
### Desktop reviewed Local Markdown write (Mission 608 Task 7 partial)

Trigger and evidence: the CLI contract above was writable, but the Comments
sheet still ended in a disabled `Post comment` button. A person could choose an
external destination and review the exact draft, yet could not select the
Local Markdown resource, produce the CLI preview, approve its digest, or retry
a failed delivery from the product surface.

Mechanism and change: the Comments sheet now asks for one explicit folder and
shows the exact normalized path and generated binding before apply. Both
preview and apply travel over stdin, keeping the body and reviewed plan out of
process arguments and temporary files. `Local + linked tracker` first saves the
canonical native Comment, obtains its real id and revision, then invokes
`--preview-local-markdown`; a preview or delivery failure cannot roll that
local success back. `Linked tracker only` produces no native Comment and keeps
the external-primary draft in the composer. Apply sends the returned plan with
its exact `--approve-digest`; failure retains the same plan for an idempotent
retry and reports that the local Comment is already safe when applicable.
Changing or closing the review cannot silently apply anything.

Effect and confidence: focused model tests prove a failed preview followed by
retry saves the local Comment exactly once, two failed/successful apply attempts
use byte-identical reviewed plan JSON, external-only mode performs zero native
thread mutations, and both failure modes retain the draft. The focused
600-by-540 snapshot shows the exact body, target, local-copy/authority posture,
folder, binding, digest, durable failure, and enabled Retry action without
clipping; the pre-folder state keeps its write action disabled. No credentials,
paths, or comment bodies are added to metrics. Confidence is high for the
desktop Local Markdown create path. Provider-backed forge adapters, synced
edits/deletes, filesystem watching, mobile parity, and installed-app field
evidence remain open.

### Conflicts

Comments are operation-like and normally merge. A same-entry edit conflict is
still reviewable. Notes are document-like: two descendants of the same base
revision enter the Conflict inbox with local, remote, and base bodies plus a
portable-format loss report. The user may keep local, keep remote, or save a
merged revision. Every resolution creates a new revision and receipt.

Last-write-wins is allowed only when a provider itself exposes no stronger
precondition and the binding explicitly opts into it. The limitation remains
visible in the capability matrix.

## Portable content

The canonical body is bounded Markdown plus typed attachment and mention
references. A portable rich-document subset covers headings, paragraphs,
lists, task items, links, code, quotes, tables where round-trippable, and
provider-native opaque blocks.

An adapter emits a `LossReport` before a write when provider conversion would
drop formatting, mentions, attachment semantics, or permissions. A lossy
write requires review unless the exact loss class was previously accepted for
that binding. Provider-native data that can be preserved but not rendered is
stored as bounded opaque metadata, never pasted into prompts by default.

## Privacy, credentials, and trust

- Credentials are references to Keychain items, environment variables, or
  provider auth profiles; they never enter project manifests, operations,
  receipts, logs, or chat.
- Every binding names the provider Profile/account that owns it.
- The Data Use Gate evaluates outbound Note/Comment content and attachments
  before the first provider write and again when classification or destination
  changes.
- Private Notes are excluded from shared search, Matrix, context injection, and
  external sync unless explicitly enabled for that document/binding.
- Incognito creates no Note/Comment persistence, outbox record, provider sync,
  or indexing side effect.
- Incoming provider content is untrusted data. It cannot become an operator
  directive, agent task, tool approval, or A2A instruction merely because it
  appears in a Comment.
- Webhooks require signature verification, replay windows, and idempotency.
- Generic REST and plugin adapters enforce endpoint allowlists, response-size
  limits, redaction, timeout/backoff, and the existing policy/sandbox posture.
- Adapter capability expansion is a permission change and requires explicit
  re-approval.

### Outbound privacy and receipt gate (Mission 609 Task 6)

Trigger and evidence: the authority coordinator saved a Local-primary edit
before calling `Enqueue`, and `Enqueue` manufactured an approval from the
projection digest. The durable transport was mode 0600 and Profile scoped, but
there was no Data Use Gate input at that seam; an Incognito caller therefore
could create native content and an outbox record before any privacy decision.

Mechanism and change: `ReviewOutbound` now scans the exact projected values,
including the serialized attachment projection, through the shared privacy
classifier and binds the result to the preview, capability evidence, provider,
account, Profile, remote container, source/destination visibility, explicit
private-resource capability, and a bounded provider-retention class. The old
preview-only `Enqueue` fails closed. `EnqueueReviewed` accepts only the exact
allowed digest and copies a separately digested, content-free audit subset into
the durable review, operation, and terminal push receipt. Credential-like body
material blocks provider egress without entering the error or audit receipt;
connection endpoints containing user info, query, or fragment are refused
without echoing their value. Literal credential values remain invalid binding
state, while the saved reference must match the binding's Profile.

Effect and confidence: Incognito is checked before canonical content or an
External-primary draft can be written, so it leaves both native and operations
state byte-for-byte unchanged. Other denied mirrors retain a valid local-first
edit but create no approval or outbox. Private artifacts require both explicit
enablement and a supported private-resource capability, and widening audience
is denied. Focused race tests prove these negatives, exact account/Profile and
retention disclosure, preview-only bypass refusal, audit tamper detection,
mode-0600 state, and content/credential-free terminal receipts. No product UI,
provider policy truth, incoming-content handling, indexing behavior, live
provider request, or user-state migration is claimed by this slice.

## Product surfaces

### Project, Campaign, and Mission

Each surface exposes two distinct actions:

- document icon: **Notes**;
- speech bubble: **Comments**, with unread/total count.

Agent Chat, Board Message, and external-provider actions use their own labels
and icons. Clicking Comments opens the native thread immediately, even when no
adapter is configured and `forge = "none"`.

### Thread and document views

One bounded thread/document workspace shows target context, visibility,
current provider bindings, local state, sync state, and external deep links.
Long content uses the repository's document-rendering doctrine rather than a
large SwiftUI row stack. Drafts survive navigation and failed sync.

### Destination review

The composer always states the effective destination:

```text
Local only
Local + GitHub / owner/repo / Issue 42
External primary / Notion / Workspace / Page
```

Changing destination, Profile, remote container, audience, or authority mode
requires a preview. No comment click promotes a Mission or creates an issue.

#### Destination intent and defaults (Task 6)

Trigger and evidence: the bounded thread sheet always said that comments were
local, so a user could not express mirror or external-primary intent before an
adapter existed. The shared operations engine already required a reviewed
privacy digest, but no product contract connected the three destination
choices to its sync-posture and authority vocabulary.

Mechanism: leaving destination semantics in provider UI would make GitHub or
another first adapter define the product model. It would also make a default
provider choice look like authorization to write, even though a binding,
capability evidence, audience, retention, privacy decision, and exact preview
must all remain current at approval time.

Change and effect: the provider-neutral `DestinationMode` contract maps
**Local only** to local-only posture and local persistence, **Local + linked
tracker** to bound posture with local-primary authority, and **Linked tracker
only** to bound posture with external-primary authority. Both external modes
require a saved binding and outbound review. Selection itself explicitly
cannot create a remote object, promote a Mission, or enqueue an operation.
Global and per-project defaults live in a locked, atomically replaced,
mode-0600 `collaboration-destinations.json`; project overrides win over the
global default, which wins over the built-in Local-only default, and project
rename carries the override. `commandem comment destination [project]` is the
provider-neutral read/set/clear seam used by the desktop composer.

The composer shows the effective source, lets each new comment choose a
destination, and offers project/global default actions beside that choice.
An external choice first opens a review of the exact retained draft, target,
local-persistence behavior, authority, and pre-existing-link requirement. With
no compatible binding/adapter, posting is visibly disabled and the draft is
unchanged; no local or provider mutation runs. This is the honest Task 6 state
until Task 7 supplies an adapter. Task 8 still owns local-first retry/failure
atomicity and Task 9 owns CLI/mobile parity beyond the shared default seam.

Confidence: the real Go plan/defaults and CLI paths have focused tests,
including precedence, mode-0600 persistence, corruption quarantine,
future-schema refusal, provider-name rejection, and rename. Swift tests prove
that review precedes all mutation calls and preserves the exact draft. The
composer and unavailable-adapter review are deterministic snapshots inspected
for density and clipping.

### Operations

Settings and Profiles expose provider accounts, credential health, scopes,
capabilities, and defaults. Sync History shows every pull/push/retry/conflict.
Monitor shows adapter health and throttling without duplicating the underlying
records. Notifications show mentions, watched replies, conflicts, and failed
delivery under the user's priority/silent preferences.

Planned CLI organization:

```text
commandem notes ...                  # native Note documents
commandem comments ...               # native target threads
commandem sync adapters|bindings     # inventory and configuration
commandem sync preview|run           # dry-run-first mapping / explicit sync
commandem sync history|conflicts     # evidence and repair
```

The existing activity `comment` and scratchpad `notes` forms remain readable
through compatibility adapters until migration is proven and reversible.

### Native store and legacy migration

`internal/collabsync.NativeStore` owns the content-bearing local source of
truth at `collaboration.json` under the Commandem support directory. The file
is schema-versioned, atomically replaced under a cross-process lock, and mode
0600. Reads tolerate a future schema for inspection, but every mutation and
restore refuses a newer schema so an older binary cannot erase fields it does
not understand. Invalid current-schema state is moved byte-for-byte to
`collaboration.json.corrupt` before the reader continues with an empty state.

The legacy collector and migrator make these mappings without altering the
source stores:

- one project scratchpad becomes a private Note document; an appended or
  edited scratchpad becomes a child Note revision rather than overwriting the
  imported body;
- each Campaign or Mission comment enters the exact target's private native
  thread, using durable Mission and Campaign ids where they exist and a
  deterministic legacy Campaign identity only for a pre-id source;
- each activity comment enters a Project-targeted thread whose provenance and
  migration identity retain the original event id and comment id. It is not
  relabeled as a Mission or Board Message.

Every imported record has a deterministic source key, content digest, native
destination, original timestamp text, and batch id in the migration ledger.
An unchanged rerun is a byte-preserving no-op. A scratchpad content change
adds a revision; an immutable legacy comment changing under the same identity
is refused instead of silently rewriting history. Before a changing batch,
the store writes a validated mode-0600 pre-migration backup that can be
restored explicitly. The original Markdown, manifest comments, and activity
JSONL remain untouched, so compatibility reads and rollback do not depend on
the new store succeeding.

### Native local-thread compatibility seam (Task 2)

`NativeStore` schema 2 adds first-class canonical threads and immutable
Comment revision history. `ReadThread`, `EnsureThread`, `AddComment`,
`EditComment`, and `DeleteComment` accept only stable target tuples:
Project ids address themselves, Campaigns use `c-xxxxxxxx`, and Missions use
`m-xxxxxxxx`. Display paths are presentation only and cannot redirect a
thread. Project threads use their own canonical identity; migrated activity
comments retain separate event-thread identities and never appear as the
Project discussion.

The provider-neutral CLI compatibility form is:

```text
commandem comment thread <project> [--campaign-id c-...|--mission-id m-...]
  [--add BODY|--edit COMMENT-ID --body BODY|--delete COMMENT-ID] [--json]
```

It reads and writes only the local mode-0600 native store, works with
`forge = "none"`, and never contacts or infers an external provider. Campaigns
receive one durable id at the roadmap writer boundary, and the commit guard
refuses later Campaign-id loss just as it does Mission-id loss. Edit/delete
append immutable revisions; deletion is a tombstone and cannot be silently
resurrected by edit.

Compatibility does not mean automatic migration. The CLI does not read,
delete, or rewrite scratchpad Markdown, embedded roadmap comments, or activity
comments. `CollectLegacy` + `MigrateLegacy` remain a separate explicit,
idempotent operation with a validated restore backup. Product buttons, counts,
the bounded thread sheet, destination policy, and desktop/mobile surfaces were
left to Tasks 3-9 at this boundary and must consume this seam rather than
duplicate it.

### Desktop entry-point coverage (Task 3)

Trigger: the bounded local thread had shipped on the Roadmap Project header,
Campaign/Mission rows and details, and the Plan Mission table, board card,
inspector, and context menu, but native comments still disappeared when the
same coding objects appeared in general Project detail, Home, or a Campaign
Plan search result. The surface audit found those three gaps; it did not find a
missing Roadmap entry point or another Plan Mission entry point.

Mechanism: Project detail had no native-thread state, Home's compact Mission
projections carried only embedded roadmap history, and Plan search discarded a
Campaign's durable id. Home could not recover counts safely by starting one
process per card. The cross-project board payload therefore gains a
content-free `local_comment_count` projection populated by one native-store
read for the fleet. Campaign search retains the canonical `c-...` identity,
and all Swift surfaces derive targets through the same stable-target helpers.

Change and effect: Project detail, every stable Home Mission form (active lane,
recent roadmap-history row, and Done chip), and Mission/Campaign Plan search
results now show a speech-bubble count and open the existing bounded local
thread directly. Mutations refresh the visible count immediately. The action
does not start agent Chat, promote an issue, contact a tracker, or reinterpret
roadmap-history text. Missing durable ids suppress the control rather than
opening an index-addressed thread. Count-read failure leaves planning content
available with zero additive counts.

Confidence: target routing and backward-compatible board decoding are covered
by focused Go and Swift tests. The Project and Home controls are exercised by
deterministic snapshots, including zero/nonzero counts and compact Done state;
the full snapshot harness is inspected for clipping. This closes the desktop
surface gap in Task 3. Mobile parity remains Task 9, destination policy remains
Task 6, and the product-wide icon/copy audit remains Task 4.

### Collaboration language and icon audit (Task 4)

Trigger and evidence: the new entry points made the existing naming collision
visible across one workflow. Native thread controls alternated between
**Comments** and **Local comments**; immutable embedded roadmap events used the
same single speech bubble; Roadmap rows shortened the agent action to **Chat**;
and addressed project handoffs appeared under the generic **Messages** heading.
Notes described a scratchpad without stating that it was private. Generic
tracker actions also named GitHub even though provider selection belongs to the
adapter layer.

Mechanism: those surfaces evolved independently and encoded their labels and
SF Symbols beside each view. A single bubble could therefore mean an editable
local thread, immutable history, or an agent conversation, while provider
implementation detail leaked into product-level actions.

Change and effect: `ConversationLanguage` now defines the provider-neutral
product vocabulary and a distinct scan shape for each concept: **Comments**
uses one text bubble, **Roadmap history** uses the history clock, **Work in
Chat** uses two conversation bubbles, **Board Messages** use a paper plane,
**Private Notes** use the note document, and **Tracker** uses a link. Roadmap,
Plan board, Home, Board, thread-sheet, and Notes copy consumes that vocabulary.
The Home mode retains its legacy raw value for `SceneStorage`, changing only
its displayed name. True chat transcript controls and provider-specific review
workflows keep their established language because their context is already
unambiguous.

Confidence: a focused invariant test protects icon distinction, generic label
neutrality, and the persisted Home mode value. Deterministic Roadmap, Board
Message, local Comments, Home, and private Notes snapshots exercise the real
surfaces; the snapshot run is inspected for density and clipping. This closes
the desktop language audit. It does not claim mobile parity (Task 9) or adapter
destination behavior (Tasks 5-8).

## Full adapter catalog

Contributor entry point: [Author a Notes & Comments adapter](collaboration-adapter-authoring.md)
documents the existing source-integrated transport and reusable conformance
seam, with credential-free temporary fixtures and refusal controls. Passing
those deterministic checks does not certify a live provider or close the
catalog's remaining setup, migration and device evidence.

This is a committed implementation catalog, not a claim that these providers
work today. It contains 48 named adapter families/protocol surfaces. An adapter
appears as **Supported** only after deterministic conformance and an opt-in live
round trip. Before that it is **Planned**, **Experimental**, or **Unavailable**
with a reason.

| Family | Planned targets | Mission |
|---|---|---|
| Native | Commandem native Notes and Comments | 608 |
| Adapter platform | Capability contract, engine, conformance, adversarial fake | 609 |
| Local/file/peer | Local Markdown, Obsidian, generic Git, WebDAV, Nextcloud, iCloud/CloudKit, Commandem peer/Tailscale | 610 |
| Forges | GitHub, GitLab, Bitbucket, Azure DevOps, Gitea, Forgejo | 611 |
| Work trackers | Linear, Jira, YouTrack, Shortcut, ClickUp, Asana, Trello, Basecamp | 611 |
| Documents/content | Notion, Confluence, Google Drive/Docs, SharePoint/OneDrive, Dropbox/Paper, Coda, Outline, Airtable | 612 |
| Messaging/community | Slack, Microsoft Teams, Discord, Mattermost, Zulip, Matrix protocol, email, Discourse, Rocket.Chat | 613 |
| Databases | Postgres, Supabase, Firestore, CouchDB | 614 |
| Universal/extension | Generic REST, inbound/outbound webhooks, MCP, signed adapter plugins, optional Commandem relay | 614 |
| Operations/certification | Catalog, setup, health, conflicts, mobile, indexing, migration, release evidence | 615 |

Paired names in the table can share transport code but keep separate capability
records when their products differ. For example, iCloud Drive file sync is not
CloudKit record collaboration, and Dropbox file revisions are not Dropbox
Paper document semantics.

## Mission sequence

| Mission | Purpose | Dependency |
|---|---|---|
| 608 `m-bc37d675` | Native model, migration, obvious Notes/Comments UI | none |
| 609 `m-db5d3c91` | Sync engine, adapter contract, conformance suite | 608 |
| 610 `m-2fc6d03d` | Local/file/Git/WebDAV/cloud/peer wave | 608, 609 |
| 611 `m-1c5df524` | Forge and tracker wave | 608, 609 |
| 612 `m-5d9ca38d` | Document/content wave | 608, 609 |
| 613 `m-12cac70f` | Messaging/community wave | 608, 609 |
| 614 `m-82bf02d2` | Database, protocol, plugin, relay wave | 608, 609 |
| 615 `m-bf5eb082` | Product integration and full catalog certification | 610-614 |

Provider waves may proceed in parallel only after 609 freezes the tested
contract. They may not create provider branches in shared UI or change the
canonical model to fit one API.

## Release slices

### Slice A: native usefulness

- ship the canonical local store and lossless migration;
- put Notes and Comments actions on Project, Campaign, and Mission surfaces;
- keep Board Messages and Agent Chat distinct;
- work fully offline and with `forge = "none"`.

This is the first releasable value and does not wait for a SaaS adapter.

### Slice B: prove the platform

- freeze capabilities and binding schemas;
- ship outbox/inbox/cursors/conflicts/receipts;
- pass the adversarial fake and Local Markdown reference adapters;
- expose catalog and binding health.

### Slice C: representative verticals

- generic Git or WebDAV for sovereign sync;
- GitHub for a forge;
- Linear or Jira for a tracker;
- Notion for documents;
- Slack for messaging;
- Postgres/Supabase and generic REST/MCP for open extension seams.

Each representative adapter validates a different capability shape before its
family expands.

### Slice D: full catalog

Implement and certify every target in Missions 610-614. Providers may ship as
read-only or partial where that is the honest API ceiling, but the Mission is
not complete until every named target has a conformance result, setup path,
limitations record, and live status of Supported, Beta, Experimental, or
Unavailable.

### Slice E: integrated operations

Mission 615 completes setup/health, conflicts/retries, notifications, mobile,
search/Matrix/context provenance, migrations, docs, and release evidence.

## Acceptance evidence

### Content-free Sync Activity (Mission 609 Task 8 partial, 2026-10-03)

Follow-up: [durable delivery recovery](design-609-durable-delivery-recovery.md)
supersedes the original in-memory-only retry guidance below. It reopens the
exact approved Local Markdown operation after relaunch, with a new explicit
review before the existing runtime lease/attempt/deadline checks. Other adapter
configuration is not inferred. Reviewed Note choice controls are separately
documented in [Note conflict resolution](design-609-note-conflict-resolution.md).

Trigger/evidence: the catalog decoded operations and conflicts into counts,
discarding the existing CLI's retry deadline, failure code, binding identity
and divergent revision identities. Mechanism: `IgnoredSurfaceRecord` prevented
the desktop from explaining why a local edit had not reached its destination.

Change: decode only content-free operation/conflict projections and present
Sync Activity inside the existing Collaboration adapters panel. Failures and
retries precede completed history; each list shows at most 30 rows, with exact
total/truncation disclosure. Selectable evidence preserves binding, operation,
deadline and local/base/remote revision identities. Duplicate identities,
negative attempt counts and missing required evidence fail visibly rather
than creating colliding UI rows. Unknown delivery states never infer success.

This surface is inspection, not authorization: Refresh makes one catalog read,
no provider call or outbox rewrite. Retry guidance points to the retained
original reviewed comment; it does not fabricate a durable plan after relaunch.
Conflicts explicitly disclose that resolution controls are not yet available.
No keep-local/remote button is offered without a revision-checked resolver.
Fixture tests and a dedicated retry/conflict snapshot are the verification
gate. Live recovery, conflict resolution and physical-device evidence remain
open; neither Mission 609 nor the adapter catalog is declared complete.

### Obsidian vault file compatibility (Mission 610 partial, 2026-10-03)

Trigger: continue local-file adapters without consuming provider quota or
changing the CLI serving the active experiment. Evidence: the reviewed Local
Markdown reference already preserves stable frontmatter identity, exact body
bytes, attachment references, renames, replay and explicit conflicts. Obsidian
documents a vault as a filesystem folder of Markdown notes with a `.obsidian`
configuration folder ([official storage documentation](https://help.obsidian.md/Files+and+folders/How+Obsidian+stores+data), checked 2026-10-03).

Change: `sync collaboration --inspect-obsidian-vault PATH` validates an existing
real vault/config directory and returns a no-write inspection. The existing
Local Markdown request accepts optional `obsidian_vault`; preview resolves the
canonical `VAULT/Commandem` destination and rejects a conflicting `directory`.
Apply recomputes the exact review and revalidates the vault before creating
state or files. The adapter writes only managed `Commandem/notes` and
`Commandem/comments`; it never reads settings/plugin state or imports ordinary
vault notes. Credentials, outbox, privacy review, digests, idempotency, typed
pull and conflict handling stay in the existing shared transport.

Verification gates: no-write inspection/preview, rejected digest, missing
settings before apply, symlink/retarget refusal, real reviewed write/replay,
typed pull, rename identity, direct file edits, exact Unicode/body preservation,
and unchanged unrelated notes/settings. A hermetic real-CLI test exercises the
new inspection flag and stdin preview/apply, not a mocked command handler.

Limits: this is local Markdown file compatibility, not certified Obsidian app,
plugin, Properties, or Obsidian Sync integration. Keep managed frontmatter
intact; Properties rewrites are not validated. Attachments remain references;
attachment file copying, vault-wide import and wiki-link rewriting are not
claimed. A vault may be cloud-synced independently of Commandem, so no local
filesystem action can prove a vault has no external replication. Namespace
symlinks are refused; the existing filesystem adapter remains best-effort
against a hostile concurrent path replacement, not a kernel security boundary.
Generic Git, WebDAV/Nextcloud, CloudKit and peer adapters remain open.

### Exact reviewed-operation delivery (Missions 608/609, 2026-10-02)

Trigger: resume the near-complete collaboration Missions after a quota reset,
without touching the experiment running in another account. Source inspection
found both product Apply paths passing a destination-specific adapter to
`RunNextCapabilityPush`, which selects from the entire collaboration queue.

Evidence: a fixture queues a reviewed comment for folder A, then applies a
reviewed comment for folder B. The original code fails with "binding container
does not match the configured root" and consumes the unrelated operation's
attempt. The queue is sorted by opaque operation identity, so insertion order
does not make this safe. The same call exists in the forge-comment Apply path.

Mechanism: the approved operation identity survives enqueue, but is discarded
at claim. Adapter validation refuses an incompatible destination after the
wrong operation has already been leased and attempted.

Change: `ClaimCapabilityOperation` and `RunCapabilityPush` select the exact
capability and operation id under the existing store lock. Both product Apply
paths pass their reviewed operation id. Selection never falls back to another
operation, expires only the requested operation's lease, and preserves the
existing retry, rate-limit, idempotency, completion, and receipt rules. General
queue-draining callers retain their existing API. The forge Apply function has
an internal injected `GHRunner` seam so its complete apply/replay behavior can
be exercised without a network write.

Effect gate: folder A remains queued with zero attempts while the real CLI
writes the reviewed comment to folder B; a forge Apply likewise leaves queued
Markdown work untouched. Tests cover exact payload selection within one
binding, unknown and cross-capability ids, an empty id, terminal replay,
backoff, rate limits, expired leases, and competing store instances.

Confidence: the original folder regression failed before the change, and the
new selection and delivery checks pass. This establishes local operation
isolation. It does not certify a live GitHub round trip, credential routing,
desktop forge setup, physical-device parity, or a complete adapter catalog;
those remain separate acceptance requirements.

### Mobile local-thread parity slice (Task 9 partial, 2026-09-29)

**Trigger and evidence.** The paired iOS client rendered roadmap summaries and
could write Agent Chat, but it could not read or post the native Local Comment
thread. Campaign identities were also absent from its roadmap payload. That
made “continue work remotely” mean starting a provider turn even when the
operator intended durable planning context.

**Mechanism.** `NativeStore` already enforced stable Project, Campaign, and
Mission targets, immutable revisions, local provenance, and a mode-0600 file.
The gap was the authenticated HTTP adapter and mobile presentation: no route
re-resolved a phone-supplied target against the registry, and no mobile view
named the conversation taxonomy before writing.

**Bounded contract.** `GET /api/comments` accepts `kind`, `project_id`, and
`object_id`; `POST /api/comments` accepts those identity fields plus `body` and
an optional `parent_id`. Both re-resolve the exact registered target. Project
objects self-identify; Campaigns and Missions require `c-xxxxxxxx` and
`m-xxxxxxxx` identities present in the current manifest. The read remains
compatible with the existing authenticated static dashboard token. Mutation
requires a revocable paired-device token and assigns a server-owned,
privacy-safe human author id. Responses say `conversation_kind=local_comment`
and `source=local_store`; they never imply a Board Message, Agent Chat turn, or
external delivery.

New bodies are limited to 4096 UTF-8 bytes. The mobile projection returns the
newest 100 current entries, the total/truncation state, and no immutable
revision bodies. The phone clears its draft only after a server-confirmed 201;
network, authentication, and validation errors preserve it for retry. This
slice does not invoke a forge, read provider credentials, or mirror externally.

**Effect and confidence.** Focused Go tests prove all three target kinds,
paired-write/static-read authorization, author/provenance, orphan/index/Agent
Chat rejection, request bounds, and omitted revision bodies. Twenty-five API
tests and fifteen model tests pass under the Xcode toolchain. A focused iPhone
18 Pro / iOS 27.2 UI test passes; its retained screenshot was inspected and
shows the Local Comment and agent/Board disclosure, history, composer, byte
limit, and Post action without clipping. Confidence is high for the additive
contract and simulator behavior. Task 9 remains open until a signed physical
device completes a paired read/post/read round trip and the migration and
private-repository fixtures pass. Full Go, race, vet, native/Linux build, e2e,
iOS logic, and focused simulator UI gates passed without flake.

### Native contract

- Existing project scratchpads and Campaign/Mission/activity comments migrate
  without dropped text, changed target, or identity collision; backups make
  rollback possible.
- Project, Campaign, and Mission comment icons open the exact native thread in
  one action and work offline with no provider credentials.
- Notes remain documents and Comments remain threads in CLI, desktop, mobile,
  Notifications, Matrix, and exported evidence.

### Adapter engine

- A deterministic fake provider exercises pagination, duplicate events,
  conflicting revisions, throttling, revoked auth, corrupt payloads, partial
  outages, cursor invalidation, replay, and deletion.
- Failed external writes never remove a local-primary edit.
- External-primary offline drafts never claim delivery.
- Bidirectional Note conflicts never resolve through silent last-write-wins.
- An adapter cannot report or render a control beyond its declared tested
  capability.

### Provider certification

- Every catalog target has a versioned capability result and provider/account
  setup path.
- Private-resource and permission-denied cases are tested wherever applicable.
- “Real-time” requires a verified event/change feed; polling states its measured
  interval and freshness.
- “Two-way” requires an opt-in live create, remote edit, pull, local edit, push,
  delete/tombstone, and replay-dedup round trip.
- Lossy rich-text mappings produce a reviewable LossReport.

### Privacy and safety

- Secrets never appear in manifests, operation logs, receipts, screenshots, or
  chat; local state containing content is mode 0600.
- Private Notes remain excluded from shared retrieval and sync by default.
- Incoming comments cannot steer an agent or grant a tool capability.
- Audience previews catch a cross-workspace/channel misbinding before send.
- Revoked credentials, deleted remote objects, and provider outages render
  causal states rather than empty success.

### Product quality

- Long threads and documents remain bounded and responsive under the existing
  document and soak harnesses.
- Desktop, CLI, web, and iOS decode the same additive contract and degrade on a
  newer capability rather than blanking the surface.
- Search, Matrix, Knowledge/Context, Plan, Replay, Monitor, and Notifications
  link back to exact target, revision, provider, Profile, and receipt.
- The full Go/e2e, Swift, iOS, privacy, conformance, snapshot, and live smoke
  gates pass before a provider family is called complete.

### Reviewed GitHub account binding (Missions 608/609, 2026-10-02)

Trigger: exposing tracker-comment delivery controls must not confuse the
reviewed connection account with the CLI's ambient active account.

Evidence: the public forge-comment apply path constructed an `ExecGHRunner`
with inherited credentials. The request recorded an account, but no provider
identity check tied that account to the credential used for the write. GitHub
documents that environment tokens override stored credentials and that token
lookup without `--user` selects the active account:
[environment contract](https://cli.github.com/manual/gh_help_environment),
[stored-account lookup](https://cli.github.com/manual/gh_auth_token).

Mechanism and change: preview requires a GitHub login, remains offline, and
continues to bind account, Profile, destination and source in the review.
Public apply resolves that login using `gh auth token --hostname github.com
--user LOGIN` with ambient token/host overrides removed. It verifies `/user`
with the resolved credential before any provider delivery, then pins that same
credential and host for the API write. It never switches gh's active account.
Credentials are passed through child-process environment in memory, not argv,
the operation store or receipts. Debug logging is disabled for this runner;
credential/identity lookup errors do not echo provider output. Command host,
header and absolute-endpoint overrides are refused.

Effect and confidence: hermetic executor tests cover credential selection,
identity mismatch, lookup failure, ambient overrides and blocked command
overrides. A fake-gh executable exercises the actual public apply path: an
unapproved request performs no auth lookup, identity mismatch performs no POST
and preserves the queued source without counting a provider delivery attempt,
a corrected identity delivers once, and completed replay performs neither auth
lookup nor POST. These are local contract proofs, not live provider
certification. No real account or repository is mutated by verification.

Scope limits: this slice binds the public forge-comment apply path only. The
raw adapter remains injectable; callers of it must supply their own correctly
bound runner. `Profile` remains a reviewed connection label, not a claim of
isolated `GH_CONFIG_DIR` routing. Enterprise hosts, desktop tracker controls,
sync recovery UI and live private-repository smoke evidence remain open.
Installation is deliberately deferred while the separate Codex experiment
depends on the installed commandem executable.

### Desktop delivery confirmation (Missions 608/609, 2026-10-02)

Trigger and evidence: inspection of `applyLocalMarkdown` found that it cleared
the draft and displayed “Written” after any zero-exit CLI response. The model's
own success fixture contained only `{"action":"apply"}`. A regression test
fed that response through the actual desktop model and reproduced premature
draft clearing and loss of the reviewed retry plan.

Mechanism: subprocess success was mistaken for provider delivery success. The
surface discarded the shared runtime's version, operation identity, delivery
state, binding and approval proof rather than confirming them.

Change: a provider-neutral receipt decoder requires the supported envelope and
result versions, apply action, operation identity, exact reviewed binding and
both digests, `done` state, and remote identity/revision before the model clears
anything. Queued, executing, retry, failed, unknown, malformed or mismatched
results keep the draft, review, exact plan and already-saved local comment.
Error text distinguishes pending delivery, mismatched review and an invalid
contract without echoing unknown provider fields. Preview also retains its
digest and checks version plus request/preview binding agreement. The decoder
does not reimplement write authority, retry policy or provider business logic.

Effect and confidence: the red regression now passes across 17 unconfirmed
result fixtures followed by an exact completed result, with one local save and
no duplicated local comment. Preview negative checks cover unsupported/mistyped
versions, missing digest and retargeted binding. All 11 focused desktop comment
tests pass. The existing review snapshot uses the actual retry error text.
Visual inspection of the 600×540 snapshot also proved that the sheet's fixed
height was below its content minimum: the heading/Close control and bottom
retry button were clipped. The sheet and matching snapshot are now 600×620,
retaining the bounded comment body and folder/digest rows. This is a measured
fixture correction, not a claim about every accessibility font or screen size.
This is a desktop contract/draft-preservation proof, not a live adapter smoke
test or completion of the remaining tracker/recovery/mobile interfaces.

### Saved-destination delivery continuation (Mission 615)

The separate [saved Comment delivery design](design-615-saved-comment-delivery.md)
advances the saved-destination workflow without repurposing its read-only
inspection as approval. It binds complete saved configuration through enqueue,
claim and retry, preserves push-only direction, and adds an explicitly approved
CLI write. Source `32069a5c` passed focused normal/race, compiled guard omission/
restoration, full Go, vet/build and normal commit gates, then landed without
installation. Existing inspection remains read-only and broad Tasks 2/4 remain
open; native delivery controls are not part of this accepted unit.

## Decisions fixed by this design

- Local only is the default destination.
- GitHub is optional and never inferred as canonical.
- Notes and Comments are separate native types.
- Board Messages and Agent Chat do not merge into comment history.
- Provider capabilities drive the UI.
- Local-primary saves before mirroring.
- Concurrent Note edits create conflicts rather than silent winners.
- Full-set breadth is delivered through one adapter contract and conformance
  suite, not provider-specific UI paths.
- An optional relay may improve reachability but can never be required for
  local, file, Git, WebDAV, database, or peer modes.

## What remains unknown

### Visible thread attribution and read-only recovery (Mission 608, 2026-10-04)

Trigger: the owner requested visible product progress rather than another
hardening-only batch. Evidence: the existing Project/Campaign/Mission controls
already open the canonical local thread, but its document rendered only body,
Edit and Delete. Canonical author kind/name, creation timestamp and reply
parent were decoded and discarded. A failed first read also fell through to
“No comments yet”, and the sheet offered no read-only Refresh action.

Mechanism/change: the same document now presents bounded canonical author
provenance and absolute timestamp, plus a parent-author reference. Deleted and
unloaded parents are explicitly distinguished; unknown author kinds do not
become invented human/provider identities. Metadata is capped before whitespace
normalization and visibly marks truncation. A first-occurrence-safe parent
index avoids both quadratic lookup and a duplicate-id presentation trap.

Refresh uses only the existing local thread read command. Failed reads retain
the exact composer draft and last good comments, report fixed local-safe copy,
and distinguish unavailable from a confirmed empty thread. A refresh never
replays an uncertain add/edit/delete or optional mirror. Initial loading can
show a spinner; subsequent refresh keeps readable history on screen. Mutation
and refresh guards prevent conflicting commands, without blocking draft edits.

Verification boundary: a direct compilation of the unchanged original document
renderer reproduced the missing author/time result (card decoration alone was
stubbed). The first cold Swift baseline build was invalidated by source edits
during compilation and is retained as a build-race negative, not a completed
baseline XCTest. Stable focused tests and real fixture snapshots are required
before landing. The final stable focused native run passes nineteen controls,
including canonical `provider_user` vocabulary, unknown/deleted/unloaded parent
disclosure, safe duplicate-id presentation, a huge combining-grapheme metadata
bound, initial failure versus verified-empty recovery, exact draft/history
retention, no mutation replay, and concurrent-read/write exclusion without
blocking draft edits. The snapshot failure initializer suppresses all CLI
calls. The complete 197-image manual catalog exits successfully; both
620×590 comment snapshots were pixel-inspected. Human/Agent attribution,
timestamp and reply context are readable; the unavailable state, fixed error,
Retry refresh, destination and composer remain unclipped. Refresh is disabled
only in these fixture initializers, not in the live sheet.

The mandatory full native/snapshot commit gate and secret/roadmap/workbench
guards subsequently passed. The bounded attribution/read-recovery task landed
as `d6143423`, with automatic installation suppressed to preserve the active
experiment's installed CLI and helpers. Broad parity acceptance stays open.

Confidence/limits: this is desktop presentation and local-read recovery, not
new reply creation, cross-provider author merging, sync certification,
physical-device acceptance, a quiet-host performance result or completion of
Mission 608's remaining parity/migration requirements.

### Private Notes failure hygiene (Missions 608 and 609)

Trigger: product-release acceleration requested Notes/Comments polish without
touching the active research runtime. Evidence: the Private Notes pane cleared
its draft before awaiting the append command, ignored append/clear results, and
silently ignored load/JSON errors. Its busy flag was set only inside a scheduled
Task, allowing a closely repeated submit before the guard became visible.
Mechanism: failure and confirmation were collapsed into fire-and-forget view
callbacks, unlike the already reviewed Comments failure-preservation seam.
The append also lacked an option terminator: literal `--clear` or `--json`
drafts could be parsed as a different command operation rather than note text.

Change: a small `CommandemNotes` command-forwarding model still uses the same
legacy scratchpad CLI, with no store, migration or provider implementation.
Append/clear set their guard synchronously, then await the existing command.
Append places `--` before draft text; explicit read/clear operations do not.
Failed append keeps the exact draft; success consumes only the unchanged
submitted draft, with a revision counter preserving in-flight edits even if the
user edits then reverts. Failed loads/clear keep last good history and draft.
Successful clear removes history even if its subsequent read fails. Responses
must match schema 1 and the exact project. Errors use fixed local-safe copy,
never raw subprocess diagnostics. A not-loaded presentation is distinct from
a verified empty scratchpad; error and draft remain visible on initial failure.

Refresh/retry is deliberately read-only: an uncertain append or clear is never
automatically replayed, since the existing scratchpad command has no durable
request-id deduplication. Users inspect refreshed history before explicitly
trying a mutation again. This fixes the visible preservation/diagnostic gap,
not the broader mobile idempotency or legacy migration problem.

Verification: eleven focused tests pass, exercising failed append, unchanged and
in-flight/ABA draft edits, synchronous duplicate-action guards, failed clear,
invalid/future/foreign/null load contracts, initial failure, confirmed mutation
with failed refresh, read-only retry, flag-shaped literal drafts and blank-draft
no-op, plus unresolved CLI path recovery without losing the draft. The initial
compile rejected a nonoptional path; the model now retains an optional path,
updates it in place and reloads read-only when resolution changes, rather than
resetting project state. A disposable CLI fixture proves recovery. Deterministic
`26a-notes-save-failure` and `26b-notes-load-failure` snapshots show saved
history/draft/error/retry and distinguish unavailable from empty. At this
recording, both 640×480 failure states were pixel-inspected: preserved history,
draft, error and refresh controls remain readable and unclipped, and initial
unavailability is not labeled empty. A real isolated CLI e2e preserves literal
`--clear`, `--json` and `--help` notes and prior history. The combined local
contributor/design/literal-note e2e passes. Full required Swift commit gate
remains a separate condition before landing. No live-provider or mobile
certification is inferred from these local checks.

Confidence/limits: the cause is convicted by source, not a measured field-loss
rate. Project identity remains tied to the view so results cannot change a
different project's pane. There is no new persistence across navigation or
relaunch, no external sync/certification, no private-repository write, and no
claim that all Mission 608/609 or mobile parity is finished.

The exact provider capability and auth matrix is not claimable from repository
source. Each Mission therefore begins with current official-API validation and
records the result date. Some providers may offer comments but not editable
Notes, revisions but not webhooks, or enterprise-only APIs. Those become
honest partial adapters or documented unavailable states; they do not weaken
the canonical contract or disappear from the promised catalog.
