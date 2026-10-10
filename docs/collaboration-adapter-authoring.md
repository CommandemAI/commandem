# Author a Notes & Comments adapter

This contributor guide covers Commandem's existing, source-integrated adapter
seam. It is **not a dynamic plugin** installation format, a public SDK stability
promise, or a claim that every planned provider works. Reviewed October 9, 2026, against source 086a846f.

Trigger and evidence: the shared runtime, real Local Markdown reference and
reusable adversarial suite exist, but their authoring instructions were spread
across the implementation and a long design record. This guide joins those
contracts and links each claim to executable evidence. The October 9 refresh
adds shipped Git/WebDAV descriptors and delivery seams that the original guide
omitted; see the [criteria and verdict record](design-615-authoring-evidence-refresh.md).
It changes no delivery policy, credentials, catalog availability or installed runtime.

## What an adapter owns

The [canonical contract](../internal/collabsync/contract.go) distinguishes
mutable Note documents and their revisions from threaded Comments. Targets are
durable Project, Campaign or Mission identities. Board Messages and Agent Chat
are different systems and do not become collaboration artifacts.

An adapter translates one capability-owned, reviewed request into a provider
operation, and translates provider observations back into typed events. It
does not make a second queue, decide privacy policy, regenerate the approved
mapping or choose another account after approval.

## Current implementation and capability matrix

This is a compact source snapshot, not the planned-provider list. The exact
descriptors remain authoritative; a declared operation is not live acceptance.

| Provider/resource | Declared operations | Capability evidence revision |
|---|---|---|
| `local_markdown/note` | `read`, `create`, `edit`, `delete` | `local-markdown/v1` |
| `local_markdown/comment` | `read`, `create`, `edit`, `delete`, `reply`, `react`, `resolve` | `local-markdown/v1` |
| `forge_github/comment` | `create`, `edit`, `delete` | `forge-github/gh-cli/v1` |
| `generic_git/note` | `read`, `create`, `edit`, `delete` | `generic-git/v2` |
| `generic_git/comment` | `read`, `create`, `edit`, `delete`, `reply`, `react`, `resolve` | `generic-git/v2` |
| `webdav_managed_files/note` | `read`, `create`, `edit`, `delete` | `webdav-managed-files/v1` |
| `webdav_managed_files/comment` | `read`, `create`, `edit`, `delete`, `reply`, `react`, `resolve` | `webdav-managed-files/v1` |
| `adversarial_fake/note` | `read`, `create`, `edit`, `delete` | `adversarial-fake/v1` |
| `adversarial_fake/comment` | `read`, `create`, `edit`, `delete`, `reply`, `react`, `resolve` | `adversarial-fake/v1` |

- **Local Markdown:** reference implementation, network-free, no credential.
  Supports private filesystem resources, portable metadata, offline writes,
  idempotency and tombstones. Permissions and rich text are partial. Immutable
  remote history, optimistic remote preconditions, webhooks and provider deep
  links are unsupported. Attachments/mentions/reactions describe portable
  references, not collaborator notification or binary upload services.
- **GitHub forge comments:** optional source-integrated outbound adapter, not a
  universal two-way tracker. Notes are absent from its capability descriptor.
  Visibility, structured mentions, permissions, rich text and cursors are
  partial. Attachments, reactions, watchers, webhooks, revision history and
  optimistic preconditions are unsupported. The production pull is an
  outbound-only no-op, unlike the queue-driven conformance driver. `forge=none`
  makes this adapter unavailable. Account/permission behavior still needs
  explicit live certification, even though the descriptor declares private
  resources. See [forge source](../internal/collabsync/forge_comment.go) and
  [deterministic evidence](../internal/collabsync/conformance_forge_comment_test.go).
- **Generic Git:** managed Markdown in an explicitly selected ordinary
  repository/remote/branch/namespace, with mutations in a private owned clone.
  Preconditions include the reviewed artifact revision and ordinary non-force
  push; current-state Pull observes ordinary remote edits and deletions.
  Revision-history/Note ancestry, daemon watchers, webhooks and deep links are
  unsupported. Permissions, rich text and private resources are partial;
  selected local filesystem remotes have deterministic evidence, while network
  privacy/authentication remain uncertified. Attachment/mention/reaction fields
  preserve portable metadata, not uploads or notifications. See
  [descriptor and transport](../internal/collabsync/git_adapter.go),
  [reviewed delivery](../internal/collabsync/git_delivery.go) and
  [bounded source acceptance](design-610-git-shipping.md).
- **Managed WebDAV files:** managed Markdown in one existing canonical HTTPS
  collection, with per-request reference-based Basic credentials and private
  revision/delivery sidecars. Strong ETag preconditions are partial: they protect
  acknowledged baselines and in-flight remote races, but the review does not
  bind an observed expected ETag. These fixtures do not certify arbitrary
  delayed local reviews or concurrent local writers; retain the accepted
  [claim limits](design-610-webdav-managed-files.md#claim-limits).
  Current-file/tombstone polling and bounded
  snapshot pagination provide partial cursors, not immutable Note ancestry or
  server synchronization tokens. Server ACLs/private resources, watchers,
  webhooks, deep links and revision history are unsupported; offline delivery
  still requires a server, with offline queuing owned by the shared outbox.
  Portable metadata is not binary attachment delivery or Nextcloud OCS/native
  Comments. See [descriptor and transport](../internal/collabsync/webdav_managed_files.go),
  [reviewed delivery](../internal/collabsync/webdav_delivery.go),
  [adapter acceptance](design-610-webdav-managed-files.md) and
  [product-delivery evidence](design-610-webdav-delivery.md).
- **Adversarial fake:** test-only, no network or real authorization. Its declared
  operations/features are controlled fixture inputs; they never justify enabling
  an external integration.

`CollaborationContractSnapshot` exposes Local Markdown, generic Git and managed
WebDAV (`status=reference`, `test_only=false`) plus the fake (`status=test_only`,
`test_only=true`), not the whole planned catalog. Network-capable Git/WebDAV
records use the existing descriptor functions and disclose their local-fixture
evidence and setup/live/private-access limitations. Inspecting the catalog does
not resolve credentials, probe a provider or create configuration. Its
`Availability` entries
say that the shared adapters/bindings/preview/apply/pull/health/conflicts/receipts/
conformance surfaces exist. They do not certify every operation for every
provider or guarantee an installed client has the same source version.
`ValidateCollaborationSurface` checks descriptor honesty and required actions;
[surface tests](../internal/collabsync/surface_test.go) pin missing-action,
content-free and test-only behavior. Consumers must preserve `Open` reasons and
must not promote a reference or test-only record to a Supported product badge.
Git and managed WebDAV have explicit reviewed delivery APIs/CLI paths; their
static rows do not add a setup action, configured destination, health
certification, Supported/Beta badge or installed-client parity. The bounded
[catalog acceptance](design-615-network-reference-catalog.md) preserves the
existing schema, Local Markdown/fake rows and runtime projection. Original
catalog/setup and live-release tasks remain open.

### File modes in the catalog

Read the static catalog without creating a destination or starting delivery:

```sh
commandem sync collaboration
commandem sync collaboration --json
```

The optional `file_modes` list describes file namespaces beneath an existing
transport. Local Markdown declares `directory` for its managed `notes/` and
`comments/` directories, and `obsidian_vault` for the existing vault's
`Commandem/notes` and `Commandem/comments` directories. These are not new
providers, configured bindings or healthy connections. Unrelated vault files
and settings are outside that namespace.

Each mode has an identity, label, parent transport, scope, conformance text and
limitations. Plain CLI output exposes these fields. The desktop Collaboration
adapters browser consumes the same optional metadata for search and selected
detail inspection; it does not discover or open a vault. Older CLI responses
without the list keep their existing adapter display. Malformed optional mode
metadata is explicitly unavailable while unrelated adapter evidence remains
readable. Test-only records are not product choices.

The browser bounds both individual fields and the whole document, escapes
control/format characters in mode text, and discloses truncated evidence. The
complete CLI catalog remains the source for omitted declarations. Source and
installed-client versions may differ; an old installed client can ignore the
new optional field without gaining these affordances.

Obsidian evidence is file compatibility only. It does not certify the app,
Properties rewriting, plugin APIs or Obsidian Sync. Attachment references are
preserved, but attachment files and wiki-link rewriting are not provided.
Cloud/file replication outside Commandem requires separate review. See the
[native inspection design](design-collaboration-native-file-modes.md) and
[exact namespace and evidence limits](../internal/collabsync/surface.go).

| Boundary | Existing owner | Adapter obligation |
|---|---|---|
| Content and identity | `NoteDocument`, `NoteRevision`, `CommentThread`, `CommentEntry`, `TargetRef` | Preserve object, revision, parent, author and provenance identities |
| Projection and loss | `Capabilities`, `Binding`, `Preview` | State narrow support; do not silently discard unsupported fields |
| Audience and privacy | `ReviewOutbound`, `OutboundReview`, `CapabilityAudit` | Consume the exact reviewed destination and payload; never bypass the gate |
| Delivery and recovery | Shared operations store, leases, outbox/inbox, receipts | Preserve `IdempotencyKey`, classify failures and return exact remote identity |
| Conflicts | Authority engine and revision graph | Keep conflicting Note branches reviewable; do not quietly pick the last writer |
| Provider transport | `CapabilityOperationsAdapter` | Implement push/pull using reference-only credentials and the selected account |

See the [design and planned catalog](design-608-notes-comments-adapter-platform.md)
for the product boundaries and provider waves. Planning Sync shares the
[operations substrate](../internal/collabsync/capability_operations.go), but has
its own payload contract. A Notes/Comments adapter must not interpret Planning
JSON as a collaboration preview.

## Implement the transport seam

The exact interfaces are in
[capability_operations.go](../internal/collabsync/capability_operations.go)
and [conformance.go](../internal/collabsync/conformance.go):

- `CapabilityOperationsAdapter.PushCapability(context.Context, CapabilityPushRequest) (CapabilityPushResult, error)`
- `CapabilityOperationsAdapter.PullCapability(context.Context, CapabilityPullRequest) (CapabilityPullPage, error)`
- `ConformanceAdapter` embeds the transport interface and adds
  `Describe(context.Context, ConnectionRef) (Capabilities, error)`.
- `ConformanceDriver` embeds `ConformanceAdapter` and adds
  `QueuePull(string, CapabilityPullPage, error)`,
  `PullRequests() []CapabilityPullRequest`, `PushCount() int`, and
  `PushMutationCount() int` for deterministic tests.

`Describe` returns schema-versioned capabilities with the exact provider and a
non-empty `EvidenceRevision`. Resource kinds separately declare operations,
fields and features. Use `supported`, `partial`, `read_only`, `write_only`, or
`unsupported`; every non-full declaration needs a reason. A capability is an
evidence-backed claim, not a control to turn on optimistically.

`CapabilityPushRequest` carries the durable `CapabilityBinding`, opaque
`Payload`, `PreviewDigest`, `ReviewDigest`, and `IdempotencyKey`. The shared
runtime owns review validation. The capability-specific adapter still validates
the decoded payload and exact provider/account/Profile/container tuple before
using it. Do not replace the payload with a fresh projection of current local
state. A changed source revision, mapping, audience or capability revision needs
a new review.

`CapabilityPullRequest` carries the same binding, current cursor and limit.
Return a `CapabilityPullPage` containing typed `CapabilityRemoteEvent` values,
the next cursor and completion flag. Events retain stable event identity, remote
object/revision identity, capability-owned JSON and optional deletion metadata.
The collaboration layer validates provenance before committing the page. A
hostile, cross-account or inconsistent replay must not advance the cursor.

Start with the [Local Markdown implementation](../internal/collabsync/local_markdown.go)
for a real narrow adapter, or the [forge adapter](../internal/collabsync/forge_comment.go)
for an injected command transport. Provider-specific code stays at this
boundary, not in Notes, Comments, Roadmap, Plan or mobile views.

### Provider-owned reviewed delivery extensions

The generic transport interface is not sufficient to construct every product
request. Git retains `git_selection` in its binding and the reviewed artifact
precondition/selection digest in its payload. Use `PrepareGitDelivery` and
`ApplyGitDelivery` with the exact plan digest; `PullGitDelivery` records typed
inbox events through the existing shared runtime. Preparation may read the
selected remote into temporary files, while preserving the ordinary checkout
and creating no durable outbox/binding state. Account names the configured Git
remote; Profile is a logical identity, not certified credential isolation.
Existing noninteractive Git configuration owns transport authentication.
The [Git workflow](design-610-git-shipping.md) names the exact selection,
privacy refusals and CLI flags. A generic plain Preview is not a replacement for
that retained provider-owned request.

WebDAV similarly uses `PrepareWebDAVDelivery`, `ApplyWebDAVDelivery`,
`RetryWebDAVDelivery` and `PullWebDAVDelivery` through the common queue and
approval engine. Its provider-owned contract/payload bind the exact collection,
Profile and credential reference. Preparation is pure: no credential lookup,
HTTP or durable state. Apply requires the exact outer plan digest, not merely a
privacy or preview digest. A trusted resolver supplies credentials only for
actual requests; the CLI reference names an environment variable containing a strict credential
object, never values in requests/plans or committed examples. Selecting logical
account/Profile does not prove server account ownership or private authorization.
The [WebDAV workflow](design-610-webdav-delivery.md) documents retry deadlines,
private sidecar scope and completed replay without credential resolution.

Both saved Pull paths record/deduplicate bounded inbox observations; these calls
do not import native Notes/Comments or grant new write authority. These delivery
seams add no second queue. Remote stale-write refusals are not themselves native
NoteConflict objects, and the constructors do not register a catalog adapter.

## Bind projection, privacy and approval

The existing desktop Local Markdown comment flow implements **Local + linked
tracker** using a local-primary, two-way binding. It does not implement **Linked
tracker only**, which needs external-primary semantics; that intent is refused
before saving or previewing. The approval sheet matches the returned request
and operation evidence to the captured source and destination rather than
using the generic intent label as evidence of actual authority.

Review the actual logical account, Profile, folder, visibility, authority,
direction and retention. Applying this operation saves a binding and delivers
content. It is not a standalone, content-free “Add destination” command. An
enabled collaboration daemon can poll/import that two-way binding. The project
visibility label does not create filesystem collaborator ACLs. Closing a sheet
cannot roll back an approved write already dispatched to the CLI.

See the [exact desktop review design](design-collaboration-exact-markdown-review.md)
and the synthetic [request](../testdata/local-markdown-review-request-v1.json)
and [actual Go preview](../testdata/local-markdown-review-preview-v1.json)
fixtures. The latter is a read-only preview, not proof of live delivery or
installed-client parity. Native tests also cover cancellation, mismatches,
unconfirmed receipts and preserving a newer composer draft.

1. Identify the already-authorized `ConnectionRef`: provider, account and
   Profile, with no token value. Bind its local project, remote container,
   direction, authority mode and mapping version explicitly.
2. Build the immutable source through `SourceFromNote`, `SourceFromComment`, or
   `CanonicalChange.Source()`. Note projection must name its current revision.
   Preserve parent revision/Comment reply identity, tombstones and provenance.
3. Create the shared preview with `OperationsStore.Preview`. Read its writes,
   losses and blocked status. Unsupported private-resource access, rich text or
   attachments are not permission to invent substitute semantics. In particular,
   storing attachment references is not uploading attachment bytes.
4. Call `ReviewOutbound(preview, capabilityRevision, input)` and present the
   exact audience, direction, canonical side, losses and retention disclosure.
   Local-only is the default. Being logged in does not opt a target into sync.
5. Only after explicit acceptance, call
   `EnqueueReviewed(preview, capabilityRevision, review, approvedDigest)` with
   that review's digest. The runtime rechecks the proofs before enqueueing.
6. Let the shared runtime claim and deliver the operation. Persist its receipt;
   preserve the same reviewed bytes and idempotency key on a retry. Return
   content-free failure codes rather than raw provider stderr or response bodies.

The [privacy implementation](../internal/collabsync/privacy.go) binds the
classification, Data Use Gate decision, account/Profile/container audience and
retention to the exact preview. `CapabilityAudit` is the content-free durable
receipt subset; it is not the content-bearing review.

Content-bearing local operations state is mode-0600. Do not log preview bodies,
credential values or opaque provider errors. `CredentialReference` names a
non-secret reference and exact Profile; the configured adapter resolves it at
request time. Local Markdown deliberately uses no credential reference. A
provider credential cannot be inferred from another Profile's ambient login.
Incognito must create no persistent review, outbox, sync or audit artifact;
do not treat it as an invitation to bypass the outbound gate.

### Security limits

mode-0600 is filesystem access control, **not encryption** or protection from
another process running as the same user. It does not undo data already sent to
a provider. The Data Use Gate evaluates recorded classification and provider
posture; it is **not proof of a provider's training settings**, retention policy
or contractual behavior. Unknown posture remains unknown. A conforming adapter
does not turn provider authentication into permission for a different account,
container or audience, nor does it make unsupported optimistic preconditions
real. Plain files and the current GitHub mutation path do not offer a universal
remote compare-and-swap guarantee. Reconstruct conflicts from retained evidence
instead of describing every concurrent edit as safely resolved.

For the enforced outbound checks, inspect
[privacy tests](../internal/collabsync/privacy_test.go); for recorded policy and
honest limitations, retain the owning design's acceptance evidence. No token
values, personal identities or private test content belong in published examples.

## Assemble an isolated conformance fixture

`RunConformance(context.Context, ConformanceFixture) ConformanceReport` runs the
real projection/privacy/shared-runtime/authority chain. The caller supplies:

- `Name`, `Binding`, `Capabilities`, and the exact `Credential` Profile;
- isolated `Store *OperationsStore` and `Native *NativeStore` paths;
- a `Clock` implementing both `Now() time.Time` and `Advance(time.Duration)`;
- an `Adapter ConformanceDriver` with deterministic queued observations;
- a valid `Comment CanonicalChange` and three Note changes: `NoteBase`,
  `NoteLocal`, `NoteRemote`. Both descendants name the same base revision.

Every source target must belong to the binding's local project. The first check
compares `Describe` with the supplied behavioral capabilities, not just a
provider name. This means copying optimistic claims into a fixture is not enough
to certify them; its operations must also exhibit those behaviors.

The [exported-API example](../internal/collabsync/adapter_guide_example_test.go)
constructs fictional Project, Comment and divergent Note revisions with a
controllable clock. It roots the real Local Markdown driver and both stores in
one temporary directory and supplies the adapter's own mapping/capabilities.
It creates no real project or account, uses no credentials and cleans up after
the run. The same file contains the complete `adapterGuideFixture` helper;
that helper is test code, not an exported production constructor.

From the repository root, run the example and all five adapter fixtures:

```sh
unset GEMINI_API_KEY OPENAI_API_KEY ANTHROPIC_API_KEY
GOMAXPROCS=2 go test -p 2 -count=1 ./internal/collabsync -run '^(ExampleRunConformance_adapterGuide|TestAdversarialFakePassesReusableCollaborationConformance|TestLocalMarkdownPassesReusableCollaborationConformance|TestForgeCommentPassesReusableCollaborationConformance|TestGitAdapterPassesReusableCollaborationConformance|TestWebDAVManagedFilesPassesReusableCollaborationConformance)$'
```

Expected result: the selected Go tests pass. The example asserts both
`checks passed: true` **and** `uncertified: live_provider_round_trip`. The forge
fixture injects `GHRunner` responses; it does not run an authenticated `gh`
command or contact GitHub. The fake does not contact any provider. These runs
use Go and the source checkout, not the installed Commandem CLI or any model.

The Local Markdown driver's push and discovery delegate to the real file
adapter. Its pull is deliberately **queue-driven** to test the shared engine's
handling of malicious remote observations. That is not proof of filesystem
scanning, rename handling or watcher delivery. Those have separate evidence in
[local_markdown_test.go](../internal/collabsync/local_markdown_test.go) and
[local_markdown_watch_test.go](../internal/collabsync/local_markdown_watch_test.go).

The [Git driver](../internal/collabsync/conformance_git_adapter.go) delegates
real Git pushes to a throwaway local bare remote. It captures a precondition for
the generic suite's requests; exact product review and ordinary-writer Pull
have separate [delivery](../internal/collabsync/git_delivery_test.go) and
[shipping tests](../internal/collabsync/git_adapter_shipping_test.go). Its queued
hostile Pull pages test the shared engine, not real remote reconciliation.

The [managed WebDAV conformance driver](../internal/collabsync/conformance_webdav_managed_files_test.go)
delegates real conditional HTTP pushes to a temporary local TLS server and
counts accepted PUT mutations. Its hostile Pull pages are also queue-driven.
Separate [managed-file tests](../internal/collabsync/webdav_managed_files_test.go),
[HTTP tests](../internal/collabsync/webdav_managed_files_http_test.go) and
[delivery-preservation tests](../internal/collabsync/webdav_delivery_preservation_test.go)
cover actual listing/GET pagination, ETag races, lost responses and
separate-store replay without write-baseline adoption. Local TLS evidence is
not live Nextcloud/server ACL/account/revocation certification.

## Prove that the gate can fail

Run the documented negative controls, not only successful fixtures:

```sh
unset GEMINI_API_KEY OPENAI_API_KEY ANTHROPIC_API_KEY
GOMAXPROCS=2 go test -p 2 -count=1 ./internal/collabsync -run '^(TestAdapterGuideDocumentContract|TestAdapterGuideCapabilityMatrixMatchesSource|TestAdapterGuideSelectorRejectsVacuousEvidence|TestAdapterGuideReviewControls|TestConformanceRejectsUntruthfulCapabilityDiscovery|TestAdversarialFakeIdempotencySeparatesRequestsFromMutations|TestGitAdapterShippingStaleReviewedWritePreservesRemoteWinner|TestGitDeliveryRefusesPlanTamperAndStateInsideCheckout|TestWebDAVManagedFilesRaceInstrumentDiscriminatesOmittedPrecondition|TestWebDAVDeliverySeparateStorePullAndReplayCannotGrantWriteBaseline|TestWebDAVDeliveryRefusalsBeforeStateOrTransport)$'
```

The expected outer test result is PASS because each test asserts a refusal:

- Dishonest discovery fails conformance before creating operations state.
- A changed approval digest or source revision leaves durable bytes unchanged.
- Exact approved replay reuses operation identity and idempotency key.
- A provider accepting a write before a process crash receives the same retry
  request, but records one logical mutation. Reusing that key for different
  reviewed bytes is refused, not counted as a new accepted write.

The Git controls preserve an ordinary remote winner after a stale reviewed
write and refuse modified plans or unsafe state paths. The WebDAV race control
runs both a real conditional adapter and a deliberately stripped-precondition
adapter: only the unsafe control overwrites the racing canary. Separate-store
Pull/replay refuses a new write without granting a baseline; approval/privacy
refusals resolve no credentials and send no HTTP. These are local fixtures,
not external provider writes. The document gate rejects nonexistent/duplicate
selectors and broken repository-local evidence links rather than counting a
zero-test run as validation.

The reusable suite also checks cross-Profile setup, private-resource refusal,
receipt binding, throttling, deletion tombstones, cursor-atomic pagination,
malformed payloads, cross-account provenance, Comment merge replay and Note
conflicts. Keep request counts separate from logical mutation counts: two
requests can be the correct crash recovery for one mutation.

## Report what remains unverified

`ConformanceReport.Passed()` requires a non-empty `Checks` array with every check
passing. It does **not** require `Open` to be empty. Always preserve and report
both. The current suite leaves `live_provider_round_trip` open, including
private-resource authorization, credential revocation and real API behavior.
Do not delete that gap to obtain a stronger badge.

| Evidence tier | What it proves | What it does not prove |
|---|---|---|
| Adversarial fake | Shared policy/recovery discrimination against injected observations | A working external provider or real authorization |
| Local Markdown reference | Actual file pushes/discovery plus deterministic shared-runtime conformance | Immutable remote history, collaborator ACLs, or universal watcher/device support |
| Forge injected fixture | Adapter command boundary and recovery with synthetic `GHRunner` responses | A live private-repository/account/revocation round trip |
| Generic Git source/local-remote fixture | Actual Git pushes, reviewed artifact preconditions, current-tree Pull and shared-runtime conformance | Network private authentication, collaborator ACLs, immutable Note ancestry, daemon watchers or catalog availability |
| Managed WebDAV source/local TLS fixture | Conditional managed-file operations, acknowledged ETag/race protection, recovery/polling and shared-runtime conformance | Arbitrary stale reviews or concurrent local writers, live synchronization tokens/server/Nextcloud behavior, ACL/private-access certification, immutable Note ancestry or catalog availability |
| Opt-in live certification | Precisely recorded operations on a declared provider/version/account/resource | Other operations, provider families or future versions |

The [current catalog projection](../internal/collabsync/surface.go) distinguishes
`reference` from `test_only`; the desktop filters test-only records. These are
not the same vocabulary as per-field capability support. The design names
**48 planned** families/protocol surfaces, not 48 operational integrations.
Use Planned, Experimental or Unavailable with reasons until capability-specific
conformance and opt-in live evidence justify a support claim.

### Support and upgrade policy

This source-integrated seam has **no SDK stability promise** and **no runtime
plugin loader**. Plugin installation and MCP registration do not register a
Notes/Comments adapter. New transports are reviewed source changes with tests,
catalog truthfulness and their own acceptance record.

Keep the wire `SchemaVersion`, capability `EvidenceRevision`, mapping version,
operations-store schema and native-store schema separate. New optional fields
must not erase old state; readers can inspect a newer schema where supported,
but an older writer must refuse an unsafe rewrite. Preserve quarantine files
and migration backups rather than replacing unreadable state with successful
emptiness. See [operations-store tests](../internal/collabsync/operations_test.go)
and [native-store tests](../internal/collabsync/store_test.go). Re-run source,
contract, conformance, migration/recovery and applicable client tests after a
schema or adapter upgrade. Recheck live behavior when provider/API or
authentication semantics change; do not recycle an old evidence revision as a
new certification.

Use an acceptance record rather than inventing universal badge thresholds:

- **Planned/Unavailable:** name the missing implementation, setup or permission.
- **Experimental:** name the actual implemented operation and deterministic
  tests, with live/device gaps still visible.
- **Beta:** state its exact bounded acceptance record, tested versions, remaining
  gaps and supported audience. There is no automatic Beta badge in the current
  `AdapterStatus` enum or general promotion algorithm.
- **Supported:** only the scope justified by deterministic conformance and an
  opt-in live round trip under the design's rule. Link the original evidence,
  failures and limitation list. Do not infer support from an available button.

Report failures with exact adapter/evidence/schema versions, operation and
content-free error class. Keep raw sensitive payloads local. A report or guide
cannot close pending migration, provider, revocation or physical-device gates.

Before proposing a live certification, write criteria and a bounded sample,
declare the account, private test resource, scopes, API/version, exact supported
operations, conflict policy, deletion/revocation/retry controls and cost. Get the
owner's go-ahead before external writes or quota-spending batches. Preserve
failed controls and limitations. Never create a public repository or publish
private material as a shortcut to passing a private-resource test.

## Contributor handoff checklist

- Link the source mapping, capability evidence and transport constructor.
- Keep immutable source/review/binding identities and original failure evidence.
- Run the existing reusable suite plus the adapter's actual file/transport tests.
- Add meaningful refusal and interrupted-delivery controls, not a no-op gate.
- Record `Checks`, `Open`, supported operations, tested version and confidence.
- Add no provider branches or independent outbox in shared UI/runtime.
- Keep live certification, migration and physical-device evidence separate.
- Update the owning Mission after verification; do not close a provider wave
  merely because a reference fixture passes.
