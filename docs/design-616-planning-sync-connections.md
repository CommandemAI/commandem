---
mission_ids:
  - m-fdfba2a1
  - m-8feb9153
  - m-afb52f79
  - m-e309b3d4
  - m-98d91737
  - m-43e96b22
  - m-cc0174ee
  - m-ab507997
  - m-653f3681
---

# Planning Sync through Connections

Status: foundation slice in progress; no new provider adapter is claimed shipped

## Trigger and evidence

The owner asked whether Campaigns and Missions work with Jira, Notion, and
equivalent planning systems, then clarified that a new program must still feel
integrated. The product currently has four incompatible paths:

- Commandem owns a rich local Campaign, Mission, and task model;
- GitHub has a bespoke Mission-to-Issue and task-to-checklist bridge;
- Notion receives a one-way row per project, not planning objects;
- Linear receives a one-way attention issue per project;
- Jira and the other requested planning systems have no implementation.

The Notes & Comments adapter design covers conversations attached to planning
objects. It deliberately does not pretend that a comment contract can represent
hierarchy, workflow, dates, estimates, or dependencies.

The mechanism is a missing planning capability inside Connections. Adding more
provider-specific commands would multiply identity, conflict, privacy, and UI
semantics. Planning Sync therefore gets its own data contract while sharing the
same Connection, account/Profile, transport, privacy gate, receipt, retry,
health, and conflict operations as Notes & Comments.

## Product boundary

Planning Sync is not a separate app, service, or settings island.

One Connection may advertise multiple independently negotiated capabilities:

- Planning Sync;
- Notes & Comments;
- notifications or messaging;
- files or knowledge;
- provider-specific automations.

The user authorizes the provider account once, then enables capabilities per
workspace, project, or binding. Roadmap and Plan expose planning bindings;
Notes and Comments expose collaboration bindings; Connections owns setup,
scope, health, revocation, and capability disclosure.

The contracts stay separate because a Jira Epic is not a comment thread and a
Notion page body is not a workflow transition. They compose through stable
target identities rather than by collapsing meanings.

## Canonical planning model

### Object kinds

The versioned contract begins with four kinds:

1. Project: the Commandem project/workspace boundary.
2. Campaign: an outcome grouping Missions.
3. Mission: a durable unit of coding work.
4. Task: a checklist item within a Mission.

Providers may expose additional kinds, but a mapping must choose which remote
kind represents each enabled Commandem kind. No provider name appears in the
canonical objects.

Representation is explicit and provider-neutral. `object` means an independent
remote object, `property` means structured state inside a parent property, and
`managed_block` means an adapter-owned region inside a writable parent field.
The latter models existing GitHub task checklists honestly: the Mission is an
Issue, but each task is currently a checklist row inside the managed issue-body
block, not an independent GitHub field or object. Embedded mappings name the
exact parent container field, and that representation plus parent identity is
bound into the approval digest. Rendering and migrating GitHub's marker format
remain Mission 617 work; Mission 616 does not add provider-specific syntax.

### Identity and revisions

Every object carries:

- a stable Commandem object reference, never a display position;
- project identity and kind;
- parent identity where applicable;
- a local revision/fingerprint;
- optional remote identity and remote revision inside a binding;
- provenance for the last accepted local and remote mutations.

The existing durable Mission ID is authoritative for a Mission. Campaigns and
tasks need durable IDs before they can participate in bidirectional sync;
display numbers and titles are not identities.

### Canonical fields

The initial field vocabulary is:

- title and description/rationale;
- status and completion;
- parent and ordering;
- due, planned start, and planned end;
- priority and estimate;
- dependencies and other typed relations;
- labels/tags;
- assignee identity where explicitly enabled;
- design/reference links;
- provider custom fields through reviewed mappings.

Comments, replies, mentions, reactions, and attachments use the collaboration
capability, linked by the same planning object reference. A planning adapter
must not implement a second comment store.

## Connection, binding, and authority

A Connection identifies provider, endpoint/tenant, account, and Profile. It
owns credentials, approved scopes, health, privacy posture, and provider
capabilities. A Planning Binding adds:

- local project and optional subtree;
- remote container;
- kind and field mappings;
- status and relation mappings;
- sync direction;
- authority mode;
- required fields whose loss blocks apply;
- last accepted local/remote revisions and cursors.

Authority modes are shared vocabulary with collaboration:

- Local primary: Commandem authors planning; accepted remote changes are
  reviewed or merged under the binding policy. This is the default.
- External primary: the external system authors mapped planning state; local
  mutations preview as remote requests and may be refused.
- Bidirectional: both sides author; revision mismatches become explicit field
  conflicts rather than last-writer-wins overwrites.

Export-only and import-only are directions, not euphemisms for incomplete
bidirectional support.

## Capability contract

Each adapter declares, per remote object kind:

- create, read, update, delete/archive, and transition operations;
- object, structured-property, and managed-block representation modes plus the
  writable container field required by embedded representations;
- writable and readable fields;
- hierarchy depth, parent changes, ordering, and child semantics;
- typed dependencies/relations;
- status/workflow discovery and transition restrictions;
- custom-field discovery and value types;
- member/assignee resolution;
- comments and attachments through collaboration capability references;
- private-resource support;
- webhooks, cursors, polling, rate limits, and latency class;
- revision/precondition support and deletion signals.

Capabilities are data returned by an adapter and pinned in conformance tests.
Core Roadmap and Plan code branches on capability, never on provider name.

## Mapping and preflight projection

A saved mapping profile binds each enabled Commandem kind to one advertised
remote kind and each canonical field to one writable remote field/property.
Status, priority, estimate, relation, and identity mappings may require value
tables. Mapping changes are versioned and reviewed like schema migrations.

Before any outbound mutation, the pure projection planner returns a stable
preview containing:

- binding, connection, source identity/revision, and remote kind;
- ordered remote field writes;
- omitted fields and why;
- coerced values and their exact before/after representations;
- blocking losses for required identity, hierarchy, or configured fields;
- provider operations that will run;
- expected audience/container and authority mode.

The planner never silently drops a populated field. An unsupported optional
field is an explicit omission. An unsupported required field blocks apply.
Provider code consumes an approved projection; it does not reinterpret the
source object after review.

## Pure behavioral conformance

`internal/planningsync.RunConformance` is the reusable pre-transport gate for
an adapter's discovered capabilities and saved mapping fixture. Its adversarial
fake proves the boundaries the current pure layer can actually enforce:

- internally contradictory capability descriptors are refused, and removing
  an advertised operation or writable field changes projection behavior;
- projections are deterministic, fully representable baseline fixtures are
  lossless, and unsupported parent/relation shapes become explicit loss;
- import-only direction and external-primary authority refuse direct outbound
  mutation rather than silently changing who is canonical;
- exact duplicate structural relations and self-cycles are refused;
- a pure three-way fake classifies same-field edits, delete-versus-edit, and
  divergent reparenting as conflicts while allowing independent-field and
  identical-value changes;
- a bounded multi-object graph detects closed cycles across hierarchy and
  dependency edges before any mutation is eligible to apply;
- duplicate identities within one fetched event batch are reported in stable
  order, and partial provider results produce an exact retry set containing no
  successful operation;
- a saved mapping migration validates its source/target versions and is
  idempotent when the exact target mapping is already present;
- identical revisions produce the same replay identity while a revision,
  account, Profile, audience, or payload change changes the approval digest;
- approval verification recomputes the digest and refuses blocked, stale,
  malformed, or differently approved previews;
- endpoint references containing user info, query parameters, or fragments are
  refused without echoing their contents into errors.

A green pure report is deliberately not a provider-support badge. The fake can
prove classification and deterministic planning, but not operational effects.
Every report therefore keeps the remaining boundaries visible: live capability
truthfulness; duplicate suppression across batches, cursors, and restarts;
atomic revision re-check plus conflict persistence; actual provider retry,
backoff, and receipts; and durable migration history, legacy data, rollback,
and live fixtures. Those require Mission 609's durable substrate and opt-in
provider evidence; this package does not invent a temporary queue, cursor,
transport, or conflict store.

### Shared-runtime conformance

`RunRuntimeConformance` composes that pure report with Mission 609's actual
schema-v4 `OperationsStore` and sole `CapabilityOperationsAdapter`; it does not
create a Planning-only queue. A reusable provider fixture must expose capability
discovery plus the production transport envelope. The built-in adversarial fake
has no network effects and validates the exact reviewed payload, durable
provider/account/Profile binding, and stable idempotency key at its boundary.

The operational battery proves capability discovery matches the reviewed
fixture; rejected local-only, Incognito, and cross-Profile setup writes nothing;
successful pushes create exact receipts; an injected partial throttle retains
successful work and retries only the failed operation with the same identity;
outbound and inbound deletion create acknowledged/observed shared tombstones;
duplicate pull events remain deduplicated across cursor advances while a reused
event id with different bytes fails atomically; edit, reparent, and delete
conflict evidence survives reload; and schema-v3 state upgrades through the
same schema-v4 migration boundary. The composed report clears the pure-only
operational gaps only when every durable check passes.

One boundary remains explicit: a fake cannot prove a real provider's advertised
API, private-resource behavior, revocation, or retention. Each provider Mission
must run an opt-in live round trip before its capability becomes supported; this
does not keep the shared adversarial fake/conformance task open.

## Shared synchronization machinery

Mission 609 owns the generic adapter transport and operational substrate:

- account/Profile credential resolution;
- privacy classification and Data Use Gate;
- durable inbox/outbox, idempotency, retries, and backoff;
- cursors, webhooks, and bounded polling;
- receipts, Sync History, conflict/retry inbox, and health;
- Incognito no-persist/no-sync behavior;
- signed extension/adversarial conformance boundary.

Mission 616 adds planning operations and merge semantics to that substrate. If
Mission 616 lands before Mission 609, its package remains a pure contract and
planner. It must not create a second durable queue that will later need
migration.

### Write path

1. Resolve Connection, Profile/account, binding, and current capabilities.
2. Read one immutable local planning revision.
3. Build and display the projection/loss preview when required.
4. Bind approval to the exact preview hash and mapping version.
5. Enqueue provider-neutral planning operations in the shared outbox.
6. The adapter applies with remote revision/idempotency preconditions.
7. Persist remote identity/revision and a causal receipt.
8. Notify only on configured priority, failure, conflict, or mention policy.

### Read path

1. Receive a webhook or bounded cursor/poll result.
2. Verify connection, provider identity, cursor, and replay/idempotency state.
3. Decode into canonical proposed planning mutations.
4. Compare local, remote, and last-accepted revisions.
5. Apply non-conflicting mutations permitted by direction/authority.
6. Put field-level conflicts and lossy imports in the review inbox.
7. Persist cursor and receipt only after durable local handling.

### Conflict semantics

- Different fields may merge when revisions prove they are independent.
- The same field changed on both sides becomes a conflict.
- Concurrent reparenting, hierarchy deletion, dependency cycles, identity
  changes, and mapping/schema changes always require review.
- Deletes are tombstones until both sides acknowledge them.
- Provider archive/close/cancel states map through reviewed status tables; they
  are never assumed equivalent to Commandem done.
- A conflict never overwrites the local roadmap file as a side effect of
  merely opening Roadmap or Plan.

## Provider waves and intended mappings

Mappings below are hypotheses until official API inspection and opt-in live
evidence prove them. The adapter must present the discovered choices rather
than hard-code these labels.

| Mission | Provider wave | Intended planning projection |
|---|---|---|
| 617 | GitHub | Campaign to configured Milestone and/or Project; Mission to Issue; task to checklist or child issue when supported |
| 618 | Jira | Campaign/Mission/task to configured hierarchy and issue types; workflow/status and link types discovered per project |
| 619 | Linear | Campaign to configured Initiative/Project; Mission to Issue; task to sub-issue or checklist-equivalent when exposed |
| 620 | Notion | Campaign/Mission/task to configured databases/pages/relations; no assumed universal schema |
| 621 | GitLab, Azure DevOps, Bitbucket, Gitea, Forgejo | Provider-specific project/milestone/epic/work-item/issue choices through the common contract |
| 622 | YouTrack, Shortcut, ClickUp, Asana, Trello, Basecamp, Coda, Airtable | Explicit selected coding-planning schemas with loss reports |

GitHub migration is first because it proves the common contract can preserve a
working existing path rather than only support greenfield adapters. Jira,
Linear, and Notion then exercise different hierarchy and schema shapes before
the wider catalog.

## Product surfaces

### Connections

Each provider/account page shows:

- authorization and endpoint/tenant;
- enabled capabilities, including separate Planning and Notes & Comments rows;
- exact scopes, private-resource support, privacy/retention posture;
- workspaces/containers visible to that account;
- webhook/poll latency and last successful health check;
- bindings using the connection;
- revoke, reconnect, test, and capability refresh actions.

### Roadmap and Plan

Campaign and Mission detail surfaces show:

- local-only or bound destination badge;
- authority and direction;
- remote object link and last accepted sync;
- Preview, Sync now, Pause, Change mapping, Open remote, and Unbind actions;
- a field-level conflict/retry row when attention is required.

Bulk binding begins from Campaign scope but previews every affected object and
never creates remote objects on selection alone.

### Operations

Sync History combines planning and collaboration events while retaining their
capability/type. Conflicts show local value, remote value, base revision,
mapping version, proposed resolutions, and the consequence of each choice.
Receipts link to Replay and exact provider operations without storing secrets.

### Provider-neutral command and wire contract

`commandem sync planning --json` is the versioned consumer boundary for CLI,
desktop, web, and mobile. Its snapshot uses non-null arrays for bindings,
previews, operations, health, conflicts, and receipts, and carries an explicit
availability record for every operation. The first pure slice exposes:

- `--preview <file|->`, which validates a schema-versioned source, binding,
  capability descriptor, and operation and emits the deterministic projection;
- `--prepare-apply <file|->`, which recomputes and verifies a separately
  supplied approval digest before emitting an immutable prepared operation;
- `--prepare-pull <file|->`, which validates the binding, inbound direction,
  mapping version, and resolved Profile before emitting a prepared operation.

The preflight flags remain no-write operations. The shared Mission 609 runtime
is now attached for durable operations: `--save-binding` persists an explicit
provider/account/Profile binding and reference-only credential setup,
`--save-review` persists the exact allowed `OutboundReview`, and
`--enqueue-review` atomically consumes that proof into the common outbox.
The default JSON snapshot reads the same shared store for bindings, operation
state, health, conflicts, and receipts. Provider adapters still arrive in
Missions 617-623; the runtime contract being available does not claim any live
provider is installed or healthy.

### Search, Matrix, and context

Permitted synchronized planning objects are indexed with local and remote
provenance. Matrix may relate equivalent objects across systems but never uses
similarity to declare identity or apply a sync. Private remote data follows the
binding audience and context policy.

## Privacy and safety

- Local-only is the default for every project and object.
- Enabling a Connection does not enable Planning Sync automatically.
- The send preview names provider, account/Profile, tenant/container, audience,
  fields, attachments, authority, and retention posture.
- Credentials are references to account-scoped secret storage, never roadmap
  fields or receipts.
- Private repositories/projects are never published or mirrored to a less
  restrictive destination without explicit approval.
- Incognito disables durable sync, indexing, outbox, and receipts except the
  minimal local safety signal required by policy.
- Import payloads are untrusted external data and pass injection/secret/path
  controls before becoming agent context.

### Pure outbound privacy and authority proof

The pure planner now exposes one provider-neutral `OutboundReview` seam before
Mission 609 transport. It does not enqueue or persist anything. It proves the
parts that can be proven without a provider request:

- the zero-value sync posture is `local_only`; only an explicit `bound`
  posture can authorize an outbound review;
- every binding requires both an account and a Profile, and both identities
  remain inside the projection digest;
- provider capabilities require an evidence revision and reuse Connections'
  graded capability vocabulary for private-resource support rather than an
  optimistic planning-only boolean;
- the review names the exact provider, account, Profile, remote container,
  destination visibility, authority, direction, field writes, and relation
  writes and binds them into a second approval digest;
- the existing privacy scanner and project/posture decision evaluate the
  exact outbound field values locally; Strict uses the same strengthened
  posture rule as the launch gate;
- private or confidential/restricted sources require a private destination
  with fully supported private-resource capability evidence, and any
  visibility downgrade is refused;
- Incognito always refuses durable synchronization, import-only and fabricated
  external-primary direct writes cannot become outbound authority, and unsafe
  credential/query/fragment endpoints remain rejected without echo;
- the review omits endpoint and credential material. Its exact field values
  are visible only because this is the interactive send preview, not a durable
  receipt.

The shared Mission 609 store now persists the validated binding contract and
reference-only credential, saves the exact allowed review envelope, and
atomically rechecks binding and capability revisions while consuming approval
into the common outbox. Local-only and Incognito setup write nothing; denied
private-resource or visibility reviews cannot be saved. The stable review,
operation, idempotency, lease, cursor, conflict, health, and receipt identities
survive crash/replay. Task 8 can close on this proof; provider-specific privacy
truth still belongs to each adapter's opt-in conformance evidence.

### Shared operations composition

Planning uses the schema-versioned, mode-0600 Connections operations file; it
does not own a second queue or cursor. Capability-owned binding, preview, and
review contracts are stored as digest-bound JSON envelopes, while the shared
runtime owns credential references, atomic review consumption, leases, retry
classification/backoff, rate limits, inbox deduplication, cursors, causal
receipts, conflict indices, and health summaries. The generic adapter envelope
carries only the saved binding, reviewed payload, proof digests, and stable
idempotency key. It has no provider switch and never receives credential
values.

Inbound provider payloads commit with their cursor only after the entire page
passes identity and duplicate-event checks. Applying one creates an inbound
receipt; concurrent planning semantics can persist a field-level conflict
without moving the canonical roadmap. An expired delivery lease replays the
same operation and idempotency key, while stale workers and stale approval
proofs are refused.

## Release sequence

### Slice A: contract and loss preview (Mission 616)

- Freeze the canonical contract and existing-path audit.
- Implement pure capability/mapping validation and deterministic projection.
- Prove unsupported populated fields appear as omissions and configured
  required losses block apply.
- Add the adversarial fake and pure conformance contract. Keep transport,
  concurrency, migration, and live-truthfulness checks visibly open until the
  shared Mission 609 substrate and provider fixtures exist.

### Slice B: GitHub migration (Mission 617)

- Describe existing behavior as capabilities and mappings.
- Migrate issue identities/stamps without duplication.
- Add Campaign choices and field-level preview/conflicts.
- Retire the bespoke path only after parity and live private-repo evidence.

The shipped bridge stores `issue`, `sync_hash`, and `synced_at` beside each
Mission. Because an Issue number is unique only inside a repository, migration
requires an explicit `owner/repo` container and never guesses from a remote.
The migration inventory is deterministic and ordered: unlinked Missions are
explicit skips; linked Missions require durable ids; exact existing bindings
are reuse; duplicate Issue ownership, one Mission id naming two Issues, source
or remote drift, and opaque legacy contracts block the entire plan.

Preview is the default. Its operations-state reader upgrades older schemas
only in memory and creates no lock, quarantine, or state file. A separate apply
action atomically imports only local binding state and performs no GitHub
request, creates no Issue, changes no roadmap field, and persists only a
credential reference. The imported contract
preserves the legacy sync stamp, timestamp, current local fingerprint, task
markers, remote identity, and `commandem_app_wins` policy. Exact replay is
byte-stable; stamp, account, Profile, source, or remote drift fails closed
instead of overwriting a binding. This migration-specific CLI is a temporary
compatibility entry into the shared Planning runtime, not a GitHub-only queue
or projection path.

GitHub discovery is read-only and evidence graded. The repository GraphQL
query reports whether Issues are enabled and returns only Projects V2 linked
to that repository with at least read permission; the REST query returns at
most 100 open or closed repository Milestones. Read success marks only `read`
supported. Create, update, delete, transition, and link operations remain
`unknown` until a write-scoped adapter fixture proves them. A failed Projects
query therefore produces no Project destination instead of treating
Milestones as evidence that Projects exist.

The current adapter resolves authentication through the active `gh` CLI
identity and records both that authenticated login and the selected Commandem
account/Profile label. It refuses discovery when the login cannot be resolved,
rather than attributing private repository evidence to an arbitrary requested
Profile. Per-Profile credential routing remains a later Connections slice; this
read seam does not silently claim that it switched `gh` accounts.

#### Account-specific read discovery (Mission 617, 2026-10-02)

Trigger: Campaign destination discovery must be attributable to the GitHub
account the user selected, not whichever CLI login is active. The existing
read-only seam disclosed `gh_cli_current` correctly but offered no account
selector; a Connection account/Profile label was not credential routing.

Change: `sync planning --discover-github PROJECT --github-repository OWNER/REPO
--github-login LOGIN` explicitly selects a stored github.com account. It reuses
the shared verified-account runner from Missions 608/609: stored-login token
lookup with ambient overrides removed, `/user` verification, and the same
credential/host pinned for every read. It does not switch gh's active account.
The discovery facade admits only its known user, fixed repository GraphQL query
and Milestones GET shapes; arbitrary GraphQL mutations or REST writes are
refused before gh runs. The report records `gh_cli_stored_account` and the
verified login, which participate in the existing discovery evidence digest.

Compatibility and limits: omitting the flag preserves explicitly disclosed
`gh_cli_current` behavior. A supplied empty/invalid/mismatched login does not
fall back. The flag is refused outside Planning discovery, including migration,
so it cannot silently imply account routing for a different operation.
Connection account/Profile remain non-secret labels; no automatic label-to-gh
configuration mapping or Enterprise-host support is claimed. Successful reads
still leave every write capability unknown. This does not enable the concrete
mutation runner, retire the bespoke bridge or prove a live private write.

#### Atomic Campaign destination evidence (Mission 617 partial, 2026-10-03)

Trigger: continue GitHub planning using offline fixtures while the frozen Codex
experiment is running. Evidence: three new regression tests fail on the prior
source. A valid Project followed by an invalid row still becomes a selectable
Campaign destination; a GraphQL `errors` response with partial data becomes
fully readable; a malformed Milestone page retains earlier rows. Mechanism:
decoders publish capabilities and append rows before complete validation, and
missing booleans/pagination evidence silently become false defaults.

Change: validate each entire selected response before publishing any of its
rows or capability evidence. Refuse GraphQL errors, absent/null selected
privacy/Issues/Projects/pagination fields, missing Project owner/public data,
duplicate identities and pages exceeding the requested 100-row bound. Reject
null or invalid Milestone pages atomically. Verified Milestone reads remain
available when Projects are unavailable; they never imply Projects support.
Canonical identity ordering makes equivalent response ordering byte-stable
for the discovery digest and existing mapping review.

GitHub documents that GraphQL can produce partial results with errors under
resource limits ([official limits](https://docs.github.com/en/graphql/overview/rate-limits-and-query-limits-for-the-graphql-api), checked 2026-10-03).
The report exposes only fixed reason codes, not provider error bodies. Tests
cover malformed trailing rows, duplicates, nulls/missing evidence, GraphQL
errors, reorder-invariant digests and mapping validation. A real-binary fake-gh
fixture verifies safe Campaign destinations and independent Milestone fallback
with no provider mutation or operations-state creation.

This fixes discovery evidence, not live write permission: create/update/delete
remain unknown, the mutation runner remains disabled and the bespoke bridge
remains in place. Field-level conflicts, Campaign binding controls and live
private-repository certification remain open. No experiment/account state or
installed CLI/helper is changed.

Evidence: focused command tests plus the real-binary e2e fixture select the
stored account despite ambient tokens, report its truthful authentication source
and unchanged unknown-write posture, and reject a mismatched credential before
repository queries. The command fixture proves no durable operations file is
created. Facade negatives reject writes, arbitrary GraphQL and host overrides;
provider errors do not echo raw output. All verification uses a fake gh and
synthetic credentials, not a live account. Installation is deferred while the
other account's experiment depends on the installed executable.

Official account-selection contracts checked 2026-10-02:
[stored-account token lookup](https://cli.github.com/manual/gh_auth_token),
[environment precedence](https://cli.github.com/manual/gh_help_environment).

#### Task 3 source-projection audit and first slice

Trigger: the shared Planning preview accepted a provider-neutral
`PlanningObject`, but every executable fixture constructed that object by hand.
A real roadmap Mission therefore could not reach the common preview even though
the bespoke GitHub bridge continued to write a narrower subset directly.

Evidence from the shipped paths:

| Authored Mission state | Bespoke GitHub issue/checklist bridge | Shared Planning state before this slice |
|---|---|---|
| title, status, due | issue title, status footer, close state, and sync fingerprint | canonical fields existed, but no Mission source adapter populated them |
| tasks | managed issue-body checklist with pending/done/ask/skip markers | Task kind existed, but `MissionTask` had no durable id |
| note/description | deliberately not reconciled | field existed, but only hand-built fixtures populated it |
| planned start/end, priority, estimate, design | not reconciled | fields existed, but only hand-built fixtures populated them |
| dependencies | not reconciled | typed relations existed, but only hand-built fixtures populated them |
| Campaign parent | not reconciled | parent existed, but no title-to-durable-Campaign resolution path populated it |
| linked GitHub Issue | repository-local number plus `sync_hash`/`synced_at` | the reviewed `githublegacy` binding migration preserved it; the common projection preview did not surface the per-object remote id |

Mechanism: the canonical schema and the roadmap schema had no conversion
boundary. Reusing the old GitHub fingerprint would also have been incorrect:
that fingerprint intentionally excludes note, planning dates, priority,
estimate, design, and dependencies. Converting a Mission's display number or a
task's title/position into an object id would make insert, reorder, or rename
silently retarget remote state.

Change: `internal/planningsync/roadmapsource` now creates an immutable Mission
source revision from its durable `m-xxxxxxxx` identity; title, note, status,
due, planned dates, priority, estimate, and design; an exactly resolved durable
Campaign parent; and sorted typed dependency relations. Its content revision is
canonical and independent of map insertion or dependency order. Deferred task
titles/order/states participate in that revision without appearing in omission
metadata, so a reviewed preview becomes stale when its hidden checklist changes.
It refuses a
missing Mission id, `Project#N` dependency, missing/ambiguous Campaign, duplicate
dependency, and self-dependency. Authored tasks and an existing Issue link are
returned as content-free named omissions: tasks need real durable identities,
while the Issue stays owned by the repository-scoped reviewed binding migration.
The existing GitHub reconciler and its app-wins fingerprint are unchanged.

Effect and evidence: deterministic tests project all representable fields into
the ordinary provider-neutral preview with no losses, retain source identity and
revision, sort dependency relations, round-trip the source envelope through
JSON, bind a deferred task-state change into a new source revision, disclose
task/remote-binding omissions without task text or Issue number,
and prove that neither a 1-based Mission position nor `Project#N` can become a
durable common identity. This is an additive source seam; it performs no provider
request and makes no roadmap write.

Confidence and remaining Task 3 work: high for the pure Mission field and
dependency projection. Task 3 remains partial. Roadmap tasks still need durable
ids and a reviewed managed-block/child-object mapping; the common review surface
still needs the migrated per-object remote identity; and the live GitHub adapter
must consume this source through discovered write capabilities before the
bespoke issue/checklist path can be retired. No claim is made about GitHub write
parity or a live remote round trip.

#### Task 3 executable authored-Mission preview, 2026-10-03

Trigger: continue unfinished release Missions without disturbing research.
Evidence: `ProjectMission` and `PreviewProjection` were connected only inside
fixtures; the CLI's `--preview` still required hand-authored source JSON.
Mechanism: a complete pure conversion is not an executable read boundary.

Change: `commandem sync planning --preview-mission FILE --json` (or `-` for
stdin) accepts schema 1, `local_project`, `mission_id`, `binding`, `capabilities`
and `operation`. It resolves one exact registered project, loads its authored
manifest, finds exactly one durable Mission and invokes the existing
`ProjectMission` then `PreviewProjection`. The additive `mission_source` result
contains the immutable Mission, identified Tasks and content-free omissions;
the ordinary `preview` carries the same source revision, remote target, loss
report and approval digest as the existing pure command. Text output explicitly
discloses omissions and the no-write boundary. Display positions, fuzzy project
matches, unknown/missing/duplicate identity, corrupt source, wrong binding/remote
owner, unsupported operations and conflicting flags fail closed.

Verification: focused CLI/source tests and full Go/e2e passed. The real binary
accepts stdin, produces the same digest as the existing `--preview`, preserves
the exact authored manifest and Task omissions, and invokes none of the fixture
provider executables. No shared operations file is created. Changing even a
deferred legacy Task changes the source revision and digest. The generated CLI
reference was regenerated from the current tree, including previously stale
entries, rather than hand-edited. Initial fixtures used a nonexistent read
operation enum, the old Campaign-field assumption and a missing private-resource
support declaration; the tests refused them and the fixtures were corrected
before the green runs. No validator was weakened.

Confidence: high for this local read/projection boundary. Supplied capability
descriptors are caller evidence, not a live permission probe. Identified Tasks
are sources for their separately reviewed mappings, not implicitly queued
checklist writes. Legacy Issue identity remains owned by explicit migration;
it is not guessed from a repository-local number. This does not approve a send,
persist a binding, enqueue work, refresh credentials, enable the disabled GitHub
writer or retire the bespoke path. Task 3 remains partial until those separate
write/concurrency/private-provider gates pass.

#### Task 3 durable Task identity prerequisite

Trigger: the first source slice had to report every checklist row as an
identity omission. A read-only inventory of Commandem on 2026-09-29 found 618
legacy tasks across 129 Missions and zero task ids. Automatically adding all 618
ids on the next unrelated roadmap comment would be technically durable but
operationally noisy, and a read-side backfill would make merely opening Roadmap
rewrite committed project state.

Evidence and mechanism: `[[mission.task]]` decodes directly into
`MissionTask`; add/toggle/cycle/state/remove edit the loaded slice and the writer
round-trips it. There is no task reorder verb, while a direct authored reorder
also carries the whole task struct. The GitHub compatibility path renders only
title/state into its managed checklist, then merges a remote state change into a
copy of the local tasks. Thus a local additive id can survive every current
mutation without entering the Issue body or changing the app-wins fingerprint.
The only unsafe step was initial identity creation: a 1-based task position or
title alone is mutable and cannot be treated as the durable id.

Change: `MissionTask.id` is an optional `t-xxxxxxxx` field. Existing files and
JSON remain compatible through `omitempty`; reads and unrelated roadmap writes
leave a missing id missing. `commandem roadmap EXACT_PROJECT
--migrate-task-ids` is a content-free dry-run by default, naming only Mission
id/index, task index, proposed id, counts, and an exact digest. `--apply` writes
that deterministic plan locally and performs no provider request; fuzzy project
patterns and combinations with another roadmap mutation are refused. A direct
task edit backfills only that Mission. Initial ids derive from the durable
Mission id plus task title occurrence with deterministic collision handling;
once written, rename, state change, and reorder retain the stored id. The write
boundary accepts legacy omissions but refuses malformed or duplicate ids.

Effect and evidence: fixtures prove an old manifest is byte-identical after a
read and keeps its omission through an unrelated write; preview is content-free
and does not write; a second invocation applies the exact same assignments; a
repeat preview reports zero work; JSON/TOML round-trip the additive id; task
state, rename, and reorder preserve identity; and the GitHub checklist neither
publishes nor invents ids while its merge retains the local ones. No migration
was run on Commandem: the live 618-task roadmap remains unchanged until an owner
reviews and applies that separate repository diff.

Confidence: high for local identity assignment and compatibility fixtures.
Task 3 remains open for surfacing migrated remote object identity in the common
review and consuming the source through a live write-capable GitHub adapter.

#### Task 3 reviewed Task projection

Trigger: durable `t-xxxxxxxx` identities existed, but `ProjectMission` still
reported every identified task as a `task_mapping` omission. A caller therefore
could not present the task through the same reviewed `PreviewProjection` used by
Missions, even when a saved mapping and evidence-bound capability descriptor
had already selected an issue-body checklist or child object.

Evidence and mechanism: the common contract already modeled both shapes.
`managed_block` binds the parent Mission and exact container field into its
approval digest; an `object` mapping projects the parent as an ordinary reviewed
field when the provider advertises child support. The missing data was the
immutable Task source: durable Task ref, Mission parent, title, effective
pending/done/ask/skip state, authored order, and a revision that changes with
any of those values. Keeping that data only inside the Mission revision made a
Task mapping impossible to review or approve independently.

Change: the roadmap source projection now emits an ordered, non-null `tasks`
array containing one canonical `PlanningObject` for each identified task.
Legacy tasks without ids remain content-free `task_identity` omissions and are
never assigned an identity during projection. Each Task uses its stored durable
id, its durable Mission parent, title, effective state, one-based authored
order, and its own canonical revision. The common planner can then review the
same source through a saved `managed_block` mapping targeting an issue body or
through an `object` mapping whose reviewed parent field creates a child object.
The representation, container, container field, writes, source revision,
account/Profile, and capability evidence remain covered by the existing
approval digest.

Effect and evidence: focused tests prove mixed legacy/identified roadmaps emit
only the real identity omission; identified task sources survive JSON shape,
retain Mission parent and order, and represent ask/done state honestly. A
GitHub-shaped managed-block fixture produces three reviewed writes inside the
Mission issue body, while a child-object fixture produces a reviewed parent
write. Their approval digests differ, and changing task state changes both the
source revision and digest. This slice makes no provider request, advertises no
GitHub write capability, and does not migrate Commandem's live roadmap.

Confidence: high for the pure Task source and representation review because it
reuses the already conformance-tested common projection contract. Task 3
remains partial: the migrated per-Mission Issue identity still needs to appear
in the common review, GitHub needs write-scoped capability evidence and a live
private-repository round trip, and the bespoke checklist reconciler remains the
only executable remote path until those gates pass.

#### Task 3 migrated remote identity in common review

Trigger: the lossless GitHub migration stored the repository-scoped Issue
number and owning Mission in a provider extension, but the common Planning
runtime decoded only the embedded `Binding`. A review could therefore show the
repository, source Mission, fields, account, and Profile while omitting the
exact existing Issue it would update.

Evidence and mechanism: the bytes were not lost in storage. `StoredContract`
retained `remote_object`, while unmarshalling the same JSON into the generic
`Binding` ignored that provider-only field. `PreviewProjection`, privacy review,
operation drafts, and runtime snapshots consequently had no target identity to
display or digest. Allowing an adapter to recover the Issue after approval
would let provider code retarget a reviewed operation without changing its
approval proof.

Change: `RemoteObjectRef` is now an optional part of the provider-neutral
binding. It binds the full durable local source to an opaque remote kind/id
inside the already-selected remote container. The migrated GitHub JSON shape is
unchanged: prior `remote_object` bytes decode into the common field, and new
migration writes use the same top-level key. Projection requires an update
source to match that exact local owner and mapped remote kind, refuses `create`
when a remote object is already owned, copies the identity into the preview and
privacy review, and includes it in both digests. Prepared/queued operations and
binding snapshots expose the same content-safe target. The existing
`BindingRecord.remote_id` compatibility field is populated from it.

Effect and evidence: an offline end-to-end fixture migrates Mission
`m-1234abcd` to Issue `42`, decodes it through the common binding, projects the
roadmap source, saves and consumes the exact reviewed envelope, and observes
Issue `42` in both binding and operation snapshots. Separate cases refuse a
different Mission and a duplicate create before adapter execution. Existing
migration replay and collision tests remain green, including the opaque legacy
contract refusal. No GitHub command, credential, network request, or provider
write is used by this slice.

Confidence and remaining work: high for preserving and approval-binding an
already migrated remote identity through the common runtime. Task 3 remains
open because GitHub write capability is still `unknown`; no real adapter push
or private-repository round trip has been claimed, and the bespoke reconciler
remains the only executable GitHub write path until that explicit gate passes.

#### Task 3 reviewed adapter consumption fixture

Trigger: the common runtime could persist, approve, enqueue, lease, and receipt
an exact Planning envelope, but GitHub stopped at read-only discovery. No
GitHub adapter consumed the durable envelope, so the provider boundary had not
proved that it could preserve the reviewed Mission/Task target, account,
Profile, mapped writes, and idempotency identity.

Evidence and mechanism: the shared `CapabilityPushRequest` already contains
the durable binding, opaque reviewed payload, preview/review digests, and stable
idempotency key. The missing seam was intentionally below that runtime. A
second targeting gap appeared for managed Task rows: an object projection owns
its remote object, while a managed-block projection writes inside its parent's
remote object. Treating both as source-owned made the migrated Mission Issue
unusable as a Task container and invited a post-review parent lookup.

Change: `githubadapter.Adapter` now revalidates the exact reviewed envelope and
durable GitHub binding before handing one typed `MutationRequest` to an injected
runner. Object projections target their own reviewed `RemoteObjectRef`;
property/managed-block projections target the exact reviewed parent remote
object. The runner receives only provider/account/Profile labels, repository,
remote identity, reviewed writes/relations, proof digests, and idempotency key;
it receives no credential value or credential reference. Results contain only
remote id/revision. The adapter requires explicit write-capable evidence,
preserves `local_primary` app-wins authority, classifies retryable versus
permanent failures, rejects a reused idempotency key with different reviewed
bytes before transport, and rejects a result that changes the bound remote id.

Effect and evidence: deterministic fixtures execute one reviewed Mission
update and one reviewed Task managed-block update through an inert runner. They
also prove that Mission retargeting, Task parent retargeting, duplicate object
create, read-only/unknown write evidence, idempotency collisions, mapping drift,
and result retargeting never become provider mutations. Receipts retain only
digests, status, remote id/revision, and content-free failure codes. Focused
tests and race tests, full Go tests, full vet, native and Linux builds, and the
uncached e2e suite pass.

Confidence and limit: high for consumption of the exact shared envelope by an
injected GitHub-shaped transport. Production discovery still advertises write
operations as `unknown`; no concrete `gh` mutation runner, credential change,
network write, or live private-repository round trip exists. The bespoke
app-wins bridge therefore remains the only production GitHub write path and is
not retired by this slice.

#### Task 3 concrete GitHub CLI runner behind the disabled gate

Trigger: the reviewed adapter stopped at an inert `MutationRunner`. That proved
the shared envelope but not the exact `gh` argv/stdin boundary which would
eventually update the already-owned private Issue. Enabling discovery at that
point would still have left the active login, private repository, Issue node
identity, managed-block surgery, and provider failure classification implicit.

Evidence and mechanism: the command boundary could otherwise inherit whichever
`gh` account happened to be active, accept a public or retargeted repository,
or return a different Issue after the reviewed bytes were approved. A crash
after GitHub accepted a PATCH but before the shared receipt was saved also
needed a provider-visible replay marker. Managed Tasks add a distinct risk: a
single reviewed Task operation cannot reconstruct the bespoke whole-Mission
task list without reading unreviewed sibling state.

Change: `CLIMutationRunner` accepts an injected argv/stdin executor and one
non-secret Connection identity: account label, Profile label, and expected
GitHub login. It supports `update` only. Before mutation it verifies the active
login, the exact private repository with Issues enabled, and the exact existing
Issue number/node id; Pull Requests, public repositories, create/delete,
relations, malformed markers, target drift, and unsupported fields fail closed.
Mission title/state and Task fields become deterministic JSON sent to `gh api
--method PATCH ... --input -`. Task writes replace one opaque-identity bounded
managed block while preserving all surrounding body bytes; they do not touch
the shipped whole-Mission task block. A source-bound hash of the stable
idempotency key lets crash replay observe prior acceptance without a second
PATCH. Results expose only Issue id plus node/revision identity, and CLI stderr
is reduced to content-free transient, rate-limit, authentication, permission,
missing-target, validation, or server failure codes.

Effect and evidence: injected fixtures pin every argv and exact stdin JSON for
an existing private Mission Issue and a managed Task block, verify that prose
survives block replacement, and prove an accepted replay performs no PATCH.
Negative fixtures stop wrong Connection/Profile/login, public repositories,
create/delete, parent retargeting, and invalid CLI outcomes without leaking
provider output. Focused package tests, focused race, focused vet, and diff
checks pass, as do full Go tests and vet, native arm64 and linux/amd64 builds,
and the uncached end-to-end suite with one expected environment-dependent
route skip. The first compile exposed two unused imports in the new file; they
were removed before the green runs.

Confidence and limit: high for the offline command contract and content-free
classification. No constructor references this runner in production, ordinary
discovery still reports GitHub writes as `unknown`, no credential or live
network call was used, and the bespoke app-wins path is unchanged. A real
private-repository write-scope probe, concurrent remote-edit policy (GitHub's
Issue PATCH has no reviewed revision precondition here), per-Profile `gh`
configuration routing, and migration from the bespoke whole-Mission task block
remain gates before this runner can be enabled or that path retired.

Campaign mapping is an explicit choice among Local only, one discovered
Milestone, or one discovered linked Project. The choice binds the Campaign id,
remote kind/id, account/Profile, repository, private posture, capability
limits, and exact discovery digest. A changed or invented destination is
refused before any binding or provider mutation. The first live private-repo
probe on 2026-09-29 observed Issues, Milestones, and linked-Projects read
surfaces, with zero Milestones and zero linked Projects; Local only was the
only honest destination. It did not test write scope.

Official contract sources checked 2026-09-29:

- [GitHub REST Milestones](https://docs.github.com/en/rest/issues/milestones)
- [GitHub GraphQL Projects schema](https://docs.github.com/en/graphql/reference/projects)
- [GitHub repository `projectsV2`](https://docs.github.com/en/graphql/reference/repos)
- [Using the API to manage Projects](https://docs.github.com/en/issues/planning-and-tracking-with-projects/automating-your-project/using-the-api-to-manage-projects)

#### Bounded imported-preview loss integrity (Mission 617, 2026-10-06)

Trigger: the common `sync planning --prepare-apply` wire accepts an imported
preview rather than regenerating its source projection. The existing contract
says configured required losses block apply. Source inspection found that
`PreviewProjection` derives `Blocked` from `LossBlocking`, while
`ValidatePreviewIntegrity` checks the supplied boolean and self-digest without
independently examining the loss severity. At pre-edit review this was a
consistency hypothesis; the original-code witnesses below reproduced it.

The discriminating fixture is a genuine canonical Project projection with a
populated estimate that its mapping cannot represent. Marking that estimate
required must produce a blocking loss and `Blocked=true`; removing the required
marker produces the advisory control, and omitting the estimate produces the
loss-free control. The treatment changes only the blocked projection's
`Blocked` value to false and recomputes its documented SHA-256 self-digest, then
supplies that exact digest as the separate approval value. A changed payload
with an old digest is a separate already-refused control and cannot convict
this hypothesis.

Criteria written before execution:

- The unmodified planner must emit the actual Project blocking loss; no test
  manufactures the severity or substitutes a malformed digest.
- Loss-free and advisory previews must remain deterministic and accepted by
  the existing preflight and outbound-review paths. An ordinarily blocked
  preview, a stale self-digest, and a mismatched approval must still refuse.
- The resealed blocking-loss treatment must refuse at integrity, approval,
  prepared-operation, outbound-review, reviewed-envelope, and saved-review
  boundaries. The original-code witness must include the real temporary-built
  CLI, whose refusal emits no prepared-operation stdout.
- Read-only CLI checks preserve fixture source, operations, HOME and vault
  bytes, modes, modification times and entries. Provider tripwires execute a
  known positive control during fixture setup and must remain untouched by
  preview or preparation. Refused review persistence must preserve the exact
  existing operations bytes and directory entries.
- Only a successfully compiled original-code acceptance of the resealed
  blocking-loss treatment convicts the missing semantic check. Infrastructure
  failure or a refusal for a different invariant does not. Production remained
  unchanged through all three original-code witnesses.

Measured evidence: the original module selection compiled and failed the
intended refusal controls in 2.188 seconds. Its integrity, approval,
prepared-operation, outbound-review, reviewed-envelope and saved-review paths
accepted the resealed blocker; the isolated saved-review path also created a
review and changed its state snapshot. The original Cobra selection failed in
12.743 seconds and the temporary-built CLI selection in 5.927 seconds: each
prepared the contradictory preview, and the real CLI emitted operation JSON
with exit zero for both the single blocker and mixed advisory-before-blocking
case. Loss-free, advisory, ordinary blocked, unresealed and wrong-approval
controls passed on original code. All three test-file hashes remained fixed.

Change and effect: a five-line scan in the existing shared integrity validator
now refuses any retained `blocking` loss after successful self-digest
verification. The earlier `Blocked=true` and stale-digest diagnostic order is
preserved; the new refusal is fixed text without field values or loss reasons.
The exact unchanged tests passed with this change: five module methods in
1.000 seconds, two Cobra methods in 7.635 seconds and two real-CLI methods in
6.499 seconds. Focused race selections passed in 3.706, 19.727 and 6.480 seconds
respectively, with zero skips or failures. The end-to-end race run instruments
the test harness; its existing `TestMain` still builds the child CLI normally.
The passing refusal checks preserved fixture bytes, modes, modification times,
directory entries and calibrated provider-tripwire markers. All nine owned
process groups closed, and input hashes stayed fixed through their runs.

Accepted source `ac34703ed702f870683ef0cf41457e7b3ae5b3c7` retains all five
reviewed hashes on tested parent `92098c87`. Corrected full uncached Go testing
passed in 141.962 seconds: 133 packages passed, six had no tests, and nineteen
tests explicitly skipped. All 5828 test/subtest starts and ends matched, with
zero failures and all nine new methods passing. Full vet and build passed in
3.060 and 1.966 seconds. Normal mandatory formatting, vet, module, secret and
workbench hooks passed in 1.495 seconds; immediate workbench land passed in
7.266 seconds. Installer hooks were dry-run, without installed-runtime claims.
Independent source, fixture, helper and raw-runtime reviews found no blocker.
Only new bounded Task 10 closes; original Tasks 3–6 and the Mission remain open.

The first full-suite run failed in 151.271 seconds on two unchanged permission
assertions. The private runner's evidence mask `077` was inherited by the test
child: fixtures requesting `0640` and `0755` became `0600` and `0700`. The same two
tests under explicit `077` failed in 2.602 seconds; under explicit `022` both
passed in 1.245 seconds, without source changes. Corrected helper `b476f9d7`
preserves private parent logging while passing the child mask explicitly. Its
ambient-preservation default is source-backed; these runtime controls delivered
explicit masks. Original raw log `bd8cf809`, helper and configuration remain
retained alongside corrected full log `bcb50c54`. All owned groups closed and
source hashes matched. No production permission change was made.

The first normal commit attempt stopped at pre-commit's `git write-tree` because
an index lock existed, before individual checks ran. The lock cleared naturally;
none was removed and no competing owner is attributed. A quiet normal retry
passed all required hooks. Neither failure was bypassed or represented as GREEN.
The e2e forbidden string `LOSS_INTEGRITY_FIXTURE_KEY` was not planted, so it
supplies no credential-canary suppression proof. Actual private HOME/vault/state
canaries and calibrated process tripwires remain the executed controls. Fixed
new refusal text is source-backed, without a separate reason-echo falsifier.

Confidence and limits: high for this retained declared-loss consistency check
at the exercised shared boundaries. This does not add a signature, establish the approving person's
authority, prove freshness against current source/provider state, classify
unknown severity values, detect removed or downgraded losses, deliver an
operation, enable a provider, or change
the native UI. Mission 616's accepted contract and Mission 617's broader
projection, reconciliation, and provider-certification work retain their
existing scope and status.

### Slice C: hierarchy/schema contrasts (Missions 618-620)

- Jira proves configurable workflow and hierarchy.
- Linear proves opinionated cloud planning hierarchy.
- Notion proves user-defined database schema and lossy rich content.

### Slice D: provider breadth (Missions 621-622)

- Add forge/enterprise and work-management/database waves.
- Provider badges remain experimental until conformance and live evidence.

### Slice E: integrated operations and release (Missions 623-624)

- Finish Roadmap, Plan, Connections, operations, mobile, context, and docs.
- Migrate compatibility paths.
- Publish the evidence-backed provider capability matrix.

## Acceptance evidence

The Campaign is not complete until:

- the same connection/account can enable Planning plus Notes & Comments without
  duplicate credentials or settings;
- the core planner produces byte-stable previews independent of map order;
- every populated source field is written, explicitly omitted/coerced, or
  blocks apply;
- local/external/bidirectional authority modes are distinct and tested;
- GitHub migration preserves existing links/stamps and creates no duplicates;
- Jira, Linear, and Notion each pass provider-specific private live round trips;
- every catalog adapter passes deterministic conformance before availability;
- Roadmap, Plan, Connections, desktop, CLI, web, and mobile agree on binding,
  health, conflicts, and remote identity;
- privacy, Incognito, account switching, revoked auth, offline replay,
  concurrent edits, reparenting, deletion, cycles, schema changes, upgrades,
  rollback, accessibility, and performance gates pass;
- documentation states exact provider capabilities and known loss without
  describing export/polling/partial mappings as bidirectional real time.

## Fixed decisions

- Planning Sync is a Connection capability, not a separate product.
- Planning and collaboration share operations but not schemas.
- Local-only and Local primary are defaults.
- Mapping and loss are reviewed before outbound writes.
- Durable IDs, not titles or positions, bind objects.
- Provider capability, not provider-name branches, drives core UI.
- Existing one-way Notion/Linear modes remain compatibility automations until
  explicitly migrated.
- No provider support claim is made by this design alone.
## Mission 617: fixed injected-runner failure codes

Trigger: continue a separate local Planning phase after the owner reassigned
pane-tab transfer. The GitHub adapter promises content-free failure receipts.
Source inspection found that `classifyMutationError` forwards any trimmed
`MutationError.Code`; the shared store checks code syntax rather than membership
in a fixed vocabulary. A lowercase private payload can therefore satisfy that
syntax. This is a hypothesis until the actual shared runtime reproduces it.

Acceptance criteria, written before new tests or implementation:

- An injected runner returns a synthetic lowercase, syntax-valid private marker
  as its code. The original adapter must fail the intended no-marker assertions
  for its typed error and real temporary operations outbox/receipt. Existing
  recognized-code controls must succeed; compilation or setup failure is invalid.
- Restrict runner codes to the adapter-owned fixed vocabulary used by the
  concrete CLI runner, plus existing `network_unavailable` and `mutation_failed`.
  Unknown, blank and malformed codes become `mutation_failed`, including
  private markers that satisfy the shared store's syntax guard.
- Preserve valid failure kind, retry delay and retry scheduling. Retain existing
  invalid-class refusal precedence and fixed cause text. Known CLI codes and
  existing compatibility codes remain unchanged.
- Verify durable outbox, terminal receipts and runtime snapshots contain neither
  unknown marker nor raw cause. Exercise actual retry and terminal paths through
  the shared runtime rather than only testing a normalization helper.
- Run focused and race controls, independent review and coordinated full Go,
  vet/build and mandatory normal hooks before source commit and immediate land.

The bounded change belongs at the GitHub adapter's injected runner boundary;
the shared operations store, schemas, discovery and live runner stay unchanged.
It certifies a local deterministic failure boundary, not provider authorization,
private-repository delivery, remote freshness, UI behavior or a general content
filter. Mission 617's original Tasks 3-6 and whole Mission remain open. No provider
execution, installation, restart, publication or research is part of this slice.

## Failure-code reproduction and bounded correction

The original compiled adapter reproduced the hypothesis through the actual
reviewed Save -> Enqueue -> RunNext pipeline. A synthetic lowercase code,
absent from the pre-delivery operations bytes, reached the typed error and
durable outbox; permanent and exhausted attempts also retained it in their
terminal receipts. Exactly one injected runner call was observed per treatment.
Malformed codes separately reached the existing shared `adapter_error` syntax
fallback; they are not the evidence for the syntax-valid durable exposure.

The adapter now permits the 16 fixed codes emitted by its concrete CLI runner,
plus existing `network_unavailable` and generic `mutation_failed`. All other
runner codes normalize to `mutation_failed`. Surrounding whitespace is still
trimmed before recognition. Failure kind, supplied retry delay, retry scheduling,
rate-limit checkpoint and invalid-class precedence remain unchanged. Raw causes
retain the existing fixed-message boundary. New runner classifications require
an explicit vocabulary review rather than merely valid identifier syntax.

The initial frozen tests delivered 43 test/subtest events: 30 passed and 13
failed, comprising 12 intended unknown-code failures and their parent. All 18
known-code and eight classification controls passed. The corrected package
delivered 84 passing events. The public runtime snapshot was then added to the
same tests, without weakening earlier assertions. An exact original-source Go
overlay reproduced the same 30-pass/13-fail result. Original and extended logs
remain separate; compilation, setup, scheduling and treatment-delivery checks
did not produce those failures.

The public Planning receipt intentionally omits `FailureCode`; this slice does
not claim earlier public-snapshot code exposure or add a schema field. Tests
read the actual runtime snapshot to verify the same operation, failure state
and terminal receipt identity, while exact normalized-code assertions remain on
the durable outbox/receipt and typed error. Whole-tree verification and normal
commit/land gates remain required before acceptance.

With the extended tests frozen unchanged, the corrected entire adapter package
passed all 84 test/subtest events without skips in 3.040 seconds; the same
package under the race detector passed all 84 in 10.461 seconds. The 43 new
events include all known-code, privacy and classification controls. The
original-source overlay failed in 4.147 seconds, preserving the intended causal
pair. Raw logs, source hashes and owned-process closure receipts are retained;
these are deterministic local fixtures, not a live provider certification.

Accepted source: `18b86eccaf49679cac7a013c6044d9232ddf0eac`.
The uncached full Go/e2e run passed 133 packages in 202.834 seconds: 5,871
matching test/subtest events, comprising 5,852 passes and 19 named skips; six
additional packages had no tests. All 43 new events passed. Whole-tree vet and
build passed in 7.862 and 1.483 seconds. Normal mandatory fmt, vet, tidy, secret
and workbench hooks passed, followed immediately by a successful dry-run land.
The commit's owned process group required cleanup and was observed empty;
the leftover child's origin is unclassified. Source hashes remained exact and
the installed CLI hash was unchanged. Installer hooks were suppressed; no
native, live provider, remote-write or installed-runtime certification is added.
Only bounded Mission 617 Task 11 closes, preserving original Tasks 3-6 and the
broader Mission as open.
