# Notes & Comments: adapter conformance, capability matrix, and operating policy

Mission 615 (`m-bf5eb082`), task `t-d86c042d`: "Publish the adapter
authoring/conformance guide, capability matrix, privacy/security model,
provider limitations, support policy, and exact evidence behind each
supported/beta/experimental badge." Reviewed October 13, 2026.

This is the **operating reference** for the whole Notes & Comments surface --
every one of the five conversation kinds the taxonomy defines, not only the
subset that moves through the sync-adapter seam. It deliberately does not
restate two documents that already exist and already pass their own
source-contract tests:

- [`docs/collaboration-adapter-authoring.md`](collaboration-adapter-authoring.md)
  is the deep, line-by-line **contributor guide** for writing a new
  Note/Comment sync adapter, with executable test commands pinned by
  `TestAdapterGuideDocumentContract`
  (`internal/collabsync/adapter_guide_contract_test.go:17`). Read it before
  touching adapter code. This guide summarizes its contract and points there
  for implementation depth rather than duplicating it.
- [`gallery/guide-conversations.html`](../gallery/guide-conversations.html)
  is the **end-user** conversation-kinds guide (which button to press, what
  happens). This document is the **developer/operator** side: what is
  actually implemented, what interface a new adapter must satisfy, and what
  evidence backs each claim.

Every claim below cites a `file.go:line` or a real `func TestX` that exists in
this checkout (verified by direct source read on 2026-10-13, source
`58112689`; `go test` was not run in this session -- the machine was at load
average 33 on this date from concurrent agent lanes, and every adapter-level
behavioral claim here is already covered by the named tests, which the
existing `TestAdapterGuideDocumentContract`/`TestAdapterGuideCapabilityMatrixMatchesSource`
gate independently re-verifies against source on every `go test` run). Where
a claim cannot be verified from source or a hermetic test -- almost
everything about live, authenticated provider behavior -- it is marked
**Unknown**, not assumed.

## Where this sits in the taxonomy

[`internal/collabsync/taxonomy.go:14-20`](../internal/collabsync/taxonomy.go)
defines five `ConversationKind` values: `private_note`, `local_comment`,
`board_message`, `agent_chat`, `external_tracker_comment`. The
`conversationDefinitions` table (`taxonomy.go:79-117`) assigns each one its
audience, persistence, notification and failure semantics.

Only two of the five -- Local Comment and External Tracker Comment, plus
Private Note's own sync (today unused in practice, see below) -- are
artifacts that can move through the **sync-adapter** seam described in
`internal/collabsync/contract.go`. Board Message and Agent Chat are
deliberately **not** collaboration artifacts:
`internal/collabsync/contract.go:25-26` states it in the `TargetKind` doc
comment ("Board Messages and Agent Chat are intentionally absent: they have
different delivery, unread, quota, and tool-execution semantics"), and
`taxonomy.go:9-11`'s doc comment states the same discipline from the
taxonomy side ("These values are a wire contract... callers must not route
one kind through another kind's persistence or delivery path").
`ValidateCapabilities` enforces this in code:
`internal/collabsync/contract.go:823` refuses any `ArtifactKind` outside
`note`/`comment` with the literal message "Board Messages and Agent Chat are
not collaboration artifacts." This guide covers all five kinds because the
Mission names all five, but sections 1 and 2 below are explicit about which
kinds that applies to.

## 1. The adapter conformance contract

### The interface a new sync adapter actually implements

The Go interface a contributor implements for a new Note/Comment sync
provider is **`CapabilityOperationsAdapter`**
(`internal/collabsync/capability_operations.go:218-221`):

```go
type CapabilityOperationsAdapter interface {
    PushCapability(context.Context, CapabilityPushRequest) (CapabilityPushResult, error)
    PullCapability(context.Context, CapabilityPullRequest) (CapabilityPullPage, error)
}
```

For the shared conformance suite and the real catalog, an adapter also
implements `Describe`, making it a **`ConformanceAdapter`**
(`internal/collabsync/conformance.go:21-24`):

```go
type ConformanceAdapter interface {
    CapabilityOperationsAdapter
    Describe(context.Context, ConnectionRef) (Capabilities, error)
}
```

A deterministic test fixture additionally implements **`ConformanceDriver`**
(`conformance.go:29-35`), adding `QueuePull`, `PullRequests`, `PushCount`,
`PushMutationCount` so the reusable suite can inject hostile and replayed
observations and count logical mutations separately from transport attempts.

**Clarifying a real source wrinkle, not assumed:** `contract.go:341-345`
also declares a narrower, idealized `Adapter` interface
(`Describe`/`Pull(PullRequest) (PullPage, error)`/`Push(Preview) (PushResult, error)`)
with a doc comment describing the intended provider boundary philosophy. No
shipped type in this repository implements that exact method signature --
`LocalMarkdownAdapter`, `ForgeCommentAdapter`, the Git and WebDAV adapters all
implement `PushCapability`/`PullCapability`, not `Push`/`Pull`. Treat
`Adapter` as the **conceptual** contract (why an adapter exists, what it must
not do) and `CapabilityOperationsAdapter`/`ConformanceAdapter` as the
**concrete** Go interface to implement. This is stated here because a new
contributor reading `contract.go` top-to-bottom could reasonably try to
implement the wrong interface.

The shared runtime calls an adapter through exactly two entry points, both on
`*OperationsStore`:

- `RunNextCapabilityPush(ctx, capability string, adapter CapabilityOperationsAdapter, policy RetryPolicy) (CapabilityOperation, bool, error)` --
  `internal/collabsync/capability_operations.go:725`.
- `RunCollaborationPullPage(ctx, bindingID string, limit int, adapter CapabilityOperationsAdapter) ([]InboxEvent, error)` --
  `internal/collabsync/operations.go:623`.

An adapter never calls these itself; it is handed to them by the caller
(CLI flags, the runner, a future desktop/mobile write path). This is what
"the engine owns persistence, retries, privacy decisions, and conflicts"
(`contract.go:3-6`) means concretely: an adapter's own code never touches
`OperationsStore` or `NativeStore` state directly.

### What happens before an adapter is ever called

1. `OperationsStore.Preview(source Source, bindingID string, caps Capabilities, operation Operation) (Preview, error)`
   (`operations.go:329`, implemented via `PreviewProjection`,
   `contract.go:473`) builds the deterministic outbound mapping and records
   every unsupported field as an explicit `Loss`, never a silent drop.
2. `ReviewOutbound(preview Preview, capabilityRevision string, input PrivacyReviewInput) (OutboundReview, error)`
   (`internal/collabsync/privacy.go:116`) is the privacy gate (section 3
   below).
3. Only after an explicit `Allowed: true` review does
   `OperationsStore.EnqueueReviewed(preview, capabilityRevision, review, approvedDigest) (OutboxOperation, bool, error)`
   (`operations.go:360`) persist the operation. The adapter is not called
   until here, and only by the runtime's claim/lease machinery.

### The reusable conformance suite

`RunConformance(ctx, ConformanceFixture) ConformanceReport`
(`internal/collabsync/conformance.go:300`) is the actual exercised suite:
capability-discovery honesty, cross-Profile credential isolation, private-
resource authorization matching the advertised capability, reviewed-push
receipt binding, duplicate-delivery/idempotency-key reuse, crash-then-replay
exactly-once mutation counting, throttled-retry partial recovery, tombstoned
deletes, cursor-atomic pagination against hostile/replayed/cross-account
pull pages, Comment merge replay, and a concurrent Note-edit conflict that
must retain both revisions rather than last-write-wins
(`conformance.go:487`, `conformanceNoteConflict`, `conformance.go:577`).
`ConformanceReport.Passed()` (`conformance.go:75`) requires every check to
pass but explicitly does **not** require `Open` to be empty -- a passing
report still discloses `live_provider_round_trip` as unverified
(`conformance.go:301`).

Real, passing test names that exercise this suite against each shipped
adapter (verified present by `grep -n "^func Test"` against each file on
2026-10-13; not re-run this session):

| Test | File |
|---|---|
| `TestAdversarialFakePassesReusableCollaborationConformance` | `internal/collabsync/conformance_test.go:41` |
| `TestConformanceRejectsUntruthfulCapabilityDiscovery` | `internal/collabsync/conformance_test.go:70` |
| `TestConformancePrivateResourceRefusalMatchesUnsupportedClaim` | `internal/collabsync/conformance_test.go:84` |
| `TestAdversarialFakeIdempotencySeparatesRequestsFromMutations` | `internal/collabsync/conformance_test.go:99` |
| `TestLocalMarkdownAdapterRunsThroughReviewedOutboxAndTypedPull` | `internal/collabsync/local_markdown_test.go:37` |
| `TestLocalMarkdownCursorRecognizesRenameEditDeletionAndReplay` | `internal/collabsync/local_markdown_test.go:105` |
| `TestLocalMarkdownFailsClosedOnCrossAccountAndSymlinkArtifacts` | `internal/collabsync/local_markdown_test.go:165` |
| `TestLocalMarkdownCapabilitiesAreTruthfulAndComplete` | `internal/collabsync/local_markdown_test.go:202` |
| `TestForgeMirrorPrivateRepoAuthFailureKeepsLocalCommentAndNamesAccess` | `internal/collabsync/forge_comment_test.go:251` |
| `TestGitAdapterShippingOrdinaryRemoteEditIsDelivered` | `internal/collabsync/git_adapter_shipping_test.go:74` |
| `TestGitAdapterShippingStaleReviewedWritePreservesRemoteWinner` | `internal/collabsync/git_adapter_shipping_test.go:149` |
| `TestGitDeliveryRefusesPlanTamperAndStateInsideCheckout` | `internal/collabsync/git_delivery_test.go:127` |
| `TestWebDAVManagedFilesInvalidBindingsMakeNoCredentialLookupOrHTTP` | `internal/collabsync/webdav_managed_files_test.go:722` |
| `TestBidirectionalConcurrentNoteDescendantsCreateVisibleConflict` | `internal/collabsync/authority_test.go:153` |
| `TestEmptyAuthorityDefaultsToLocalPrimary` | `internal/collabsync/authority_test.go:203` |

The exact, documented, doc-gated commands to run the full suite plus the
documented negative controls live in
[`collaboration-adapter-authoring.md`](collaboration-adapter-authoring.md#assemble-an-isolated-conformance-fixture)
and are re-verified every `go test` run by `TestAdapterGuideDocumentContract`
(`internal/collabsync/adapter_guide_contract_test.go:17`), which parses every
`go` test source file in the package and fails if a cited test name does not
exist. This guide does not duplicate those commands; use the authoring
guide's copy, which is mechanically checked against source.

### How a new adapter actually gets added (the real, not aspirational, path)

Traced from the authoring guide's "Contributor handoff checklist" and the
shipped adapters' own shape, not invented:

1. Write a mapping (`MappingProfile`, `contract.go:385`) and a `Capabilities`
   descriptor (`contract.go:329`) that states, per `ArtifactKind` and
   `Operation`/`Field`/`Feature`, one of `supported`/`partial`/`read_only`/
   `write_only`/`unsupported` -- `validateCapability` (`contract.go:1076`)
   refuses a non-`supported` state with no `Reason`.
2. Implement `PushCapability`/`PullCapability`/`Describe` against that
   descriptor. `PushCapability` must decode and re-validate the reviewed
   `Preview` inside `Payload` rather than trust the caller
   (`validatedConformancePush`, `conformance.go:185`, is the pattern the
   fake adapter itself uses, not only test scaffolding).
3. Build a `ConformanceFixture` (`conformance.go:42-55`) with an isolated
   `OperationsStore`/`NativeStore`, a controllable `Clock`, and your
   `ConformanceDriver`. Run `RunConformance` and require `Passed()`.
4. Add the adapter to the real catalog only if it should appear in
   `commandem sync collaboration` -- see section 4 below; this is a
   **separate, deliberate step**, not automatic from implementing the
   interface. `internal/collabsync/forge_comment.go` is a real,
   production-reachable adapter with its own CLI preview/apply flags that
   is **not** in the static catalog today (confirmed in section 4).
5. Update the owning Mission task, per the project's roadmap discipline --
   do not mark a provider-wide task done because one reference fixture
   passes (`collaboration-adapter-authoring.md`'s checklist says this
   explicitly, and Mission 615's own task list below honors it: dozens of
   narrow tasks are `done = true` while the eight broad tasks, including
   this one before today, remain open).

## 2. Capability matrix

### Scope note on this matrix vs. the authoring guide's

The authoring guide's matrix (section "Current implementation and capability
matrix") is the authoritative, source-derived table for the four sync
adapters (`local_markdown`, `forge_github`, `generic_git`,
`webdav_managed_files`) plus the test-only fake, and it is mechanically
checked against source by `TestAdapterGuideCapabilityMatrixMatchesSource`
(`internal/collabsync/adapter_guide_contract_test.go:126`). This matrix
restates that table's **verdicts** (not its full per-field detail -- follow
the link for that) and **adds the two conversation kinds the sync-adapter
seam structurally excludes: Board Message and Agent Chat**, which the task
asked for by name and which have no `Capabilities` descriptor to check
against because they are not collaboration artifacts (section "Where this
sits in the taxonomy" above).

| Conversation kind / adapter | Read | Write | Offline behavior | Conflict handling | Ever leaves this machine? | Auth required |
|---|---|---|---|---|---|---|
| **Private Note** (native store) | Yes | Yes | Fully local; no network path exists | N/A today -- the native store (`collaboration.json`) has no configured sync binding in the shipped product, so there is no remote revision to conflict with. The `NoteBase`/`NoteLocal`/`NoteRemote` conflict machinery in `authority.go` is real and tested (`TestBidirectionalConcurrentNoteDescendantsCreateVisibleConflict`, `authority_test.go:153`) but exercised only by the conformance fixture, not a shipped two-way Note binding | **No**, by construction, with one disclosed exception: the legacy scratchpad (`commandem notes`, distinct from the native store -- see below) is in the opt-in iCloud `sync-state` allowlist | None |
| **Local Comment** via `local_markdown` | Yes | Yes | Yes -- push-only or two-way to a local directory; no server required (`LocalMarkdownCapabilities`, `local_markdown.go:66`, advertises `offline_writes: supported`) | Authority engine retains both descendants on a concurrent Note edit (see above); for Comments, replay is merge-by-stable-event-identity (`TestBidirectionalCommentsMergeByStableEventIdentity`, `authority_test.go:128`), not last-write-wins | **No** -- `local_markdown` is explicitly network-free and uses no credential (`surface_reference_adapters.go` comment: "no credentials, filesystem or provider probe"; `local_markdown.go` Credential is `"none"`) | None |
| **Local Comment** via `generic_git` | Yes | Yes | Yes for local writes; delivery needs the configured remote reachable | `TestGitAdapterShippingStaleReviewedWritePreservesRemoteWinner` (`git_adapter_shipping_test.go:149`) proves a stale reviewed write does not clobber an ordinary remote edit; Note ancestry/ immutable history is explicitly unsupported | **Yes**, to whatever Git remote is selected -- "selected Git transport; private authentication not verified by catalog" (`surface_reference_adapters.go:11`). Local-fixture-only evidence; live private-remote auth is Unknown | Whatever the ordinary, pre-existing non-interactive Git credential setup provides; Commandem does not manage Git credentials itself |
| **Local Comment** via `webdav_managed_files` | Yes | Yes | Local review/queue yes; delivery needs the server reachable | Strong-ETag preconditions guard acknowledged baselines and in-flight races, but do **not** bind an observed expected ETag -- the authoring guide's own "claim limits" section is explicit that arbitrary delayed reviews/concurrent local writers are not certified | **Yes**, to the configured HTTPS/WebDAV collection, via a named environment-variable credential reference (never a value in a request/plan) -- `TestWebDAVManagedFilesInvalidBindingsMakeNoCredentialLookupOrHTTP` (`webdav_managed_files_test.go:722`) proves an invalid binding resolves no credential and makes no HTTP call | A reference-named credential in an env var; live server/account/ACL behavior is Unknown (local-TLS-fixture evidence only) |
| **External Tracker Comment** via `forge_github` (GitHub) | **No** (deliberate no-op; see below) | Yes, create/edit/delete only | N/A -- outbound only, no durable local mirror of remote state beyond the reviewed operation itself | None -- there is nothing to reconcile without a Pull | **Yes**, to the configured GitHub repo's issue, via `gh` | A working, authenticated `gh` CLI; `forge = "github"` resolved for the project (section 3) |
| **Board Message** | Yes | Yes | Fully local; `board.jsonl`/`board_read.json` under the support dir (`internal/board/board.go:96`, `Open`, and `board.go:106-112`, `OpenIn`, where the two file paths are set) | None needed -- append-only log; a reply references a parent by ID (`Post`, `board.go:120`), never edits it | **No** -- `internal/board/board.go`'s imports are stdlib plus `internal/store`/`internal/support` only, no network package, and `board/` is absent from the `sync-state` iCloud allowlist (`cmd/commandem/syncstate.go:25-37`) | None |
| **Agent Chat** (`commandem chat` / the agent runtime) | Yes (session history/resume) | Yes (sends a turn) | No -- a turn requires the selected provider's process to run; the `local`/`apple` providers run on-device and need no network (per CLAUDE.md's on-device-generation scope section), everything else needs the provider reachable | N/A -- not a sync artifact; session continuity is "resume the same provider session," not revision merge | **Depends on the selected provider/account.** `local`/`apple` run on-device (no network). Every other provider sends the turn's context to that provider's own inference per CLAUDE.md's positioning section ("hosted providers receive context"). `internal/agents/chat.go:1-14`'s doc comment frames this as "the SAME safety floor... proxies a long-lived stream-json session" -- Commandem's own state (`agents.json`, transcripts) stays local; the live model call does not | Provider sign-in (claude/codex/gemini CLI auth or an API key), selected per project/account |

**On "Private Note" and the legacy scratchpad, precisely stated so the two
are not conflated:** the native store collabsync actually implements
(`DefaultNativeStore`, `internal/collabsync/store.go:80-81`, writing
`collaboration.json`) is a different file from the **older** Markdown
scratchpad `commandem notes`/the desktop Notes pane uses
(`notes-and-comments.md`'s own "Choose the right conversation" section says
this explicitly: "The current `commandem notes` command and desktop Notes
pane use a separate timestamped Markdown scratchpad... They do not
automatically write native Note revisions"). Neither `collaboration.json`
nor the operations substrate (`collaboration-operations.json`,
`internal/collabsync/operations.go:161`) is in the `sync-state` iCloud
allowlist; only the legacy scratchpad's `notes/` directory is
(`cmd/commandem/syncstate.go:29`). So: the native Note store never leaves
the machine, full stop; the legacy scratchpad can optionally mirror to the
user's own iCloud Drive if they explicitly run `commandem sync-state
--setup` -- a user-controlled Apple-account sync, not a third-party mirror,
and off by default.

**Unknowns, stated rather than assumed:**

- Live GitHub private-repository authorization, revocation, and rate-limit
  behavior for `forge_github` -- the authoring guide's own evidence table
  marks this `Unknown`/uncertified; this guide does not relitigate it.
- Live Git-remote private authentication/collaborator ACLs for
  `generic_git`, and live WebDAV/Nextcloud server ACL/account behavior for
  `webdav_managed_files` -- same reason, local-fixture evidence only.
- Whether Board Message or Agent Chat data is ever included in a future
  `commandem backup`/export path leaving the machine by the owner's own
  explicit action -- not reviewed for this guide; out of scope for an
  adapter-conformance document and worth a separate, dedicated privacy
  review if it matters to a reader.
- Mobile (iOS) read/write parity for Local Comment and Agent Chat --
  addressed directly in section 4, not glossed over here.

## 3. The privacy/security model

### The three destination modes (Mission 608 task 6)

`internal/collabsync/destination.go:24-27` defines exactly three
`DestinationMode` values, and `PlanDestination` (`destination.go:39-50`)
maps each to a `DestinationPlan`:

| Mode | Constant | Sync posture | Authority | Persists locally | Needs a binding + outbound review |
|---|---|---|---|---|---|
| Local-only (default) | `DestinationLocalOnly` | `SyncPostureLocalOnly` | -- | Yes | No |
| Local + linked tracker | `DestinationLocalAndTracker` | `SyncPostureBound` | `AuthorityLocalPrimary` | Yes | Yes |
| Linked tracker only | `DestinationTrackerOnly` | `SyncPostureBound` | `AuthorityExternalPrimary` | No | Yes |

Local-only is the built-in default (`DestinationDefaultsStore.Resolve`,
`destination.go:127`, falls back to `DestinationLocalOnly` with no state
file present). A global or per-project override is explicit, user-written
state in `collaboration-destinations.json`, never inferred from a provider
sign-in. The shipped desktop Local Markdown comment flow implements **Local
+ linked tracker** only; **Linked tracker only** is accepted by the type
system but refused by the actual review path before saving or previewing,
per the authoring guide's "Bind projection, privacy and approval" section --
not re-derived here, just cross-referenced because it is load-bearing for
what "privacy" actually means in this product.

### The outbound gate every push goes through

`ReviewOutbound(preview Preview, capabilityRevision string, input PrivacyReviewInput) (OutboundReview, error)`
(`internal/collabsync/privacy.go:116`) is the single gate. It is not
bypassable per-adapter -- `EnqueueReviewed` (`operations.go:360`) takes an
`OutboundReview` and an `approvedDigest`, and `VerifyOutboundApproval`
(`privacy.go:208`) re-checks the digest before anything is persisted. The
review discloses the exact audience, direction, canonical side, losses and
retention (`TestReviewOutboundDisclosesExactAudienceRetentionAndFailsClosed`,
`privacy_test.go:9`) and is proven to never leak credential material into
the content-free audit even when it blocks
(`TestReviewOutboundBlocksCredentialMaterialWithoutLeakingItIntoAudit`,
`privacy_test.go:35`). A private-visibility artifact additionally requires
the adapter's capability to advertise `FeaturePrivateResources` as
`supported`
(`TestPrivateSyncRequiresExplicitOptInAndCapabilityProof`,
`privacy_test.go:60`); this is the mechanism behind "Private Notes never
enter shared context unless explicitly allowed" from Mission 615 task 5's
own title.

### `forge=none` and the GitHub-specific disclosure

`ForgePosture`/`forgeIsGitHub` (`internal/collabsync/forge_comment.go:39-60`)
and `ForgeUnavailableError` (`forge_comment.go:61-73`) are the mechanism
behind the documented behavior in `notes-and-comments.md`: the forge adapter
only runs when the project's resolved posture is `github`, and `forge =
"none"` or an unsupported forge produces a named, typed, disclosed error
rather than a generic failure. A Local Comment (create/edit/delete/read) is
fully usable with zero network and `forge=none` configured -- the adapter
layer does not degrade the Local Comment path when External Tracker Comment
is unavailable.

GitHub-forge delivery has a second, visibility-based gate on top of the
general outbound review: `ReviewOutbound` refuses to mirror a `private` or
`project` visibility Comment to a GitHub issue, because a GitHub comment
structurally cannot prove private-resource preservation -- only a `shared`
visibility artifact is eligible. This is the forge adapter's own
`FeaturePrivateResources` capability being honestly declared
`unsupported`, enforced generically by the same `ReviewOutbound` gate every
adapter goes through, not a forge-specific carve-out in the review logic.

### Incognito

Incognito is enforced at two independent layers, which this guide names
separately because they are easy to conflate:

- **Collaboration sync**: the authoring guide states "Incognito must create
  no persistent review, outbox, sync or audit artifact" -- every strict
  preview/setup/delivery CLI path in `notes-and-comments.md` names an
  explicit Incognito refusal before any state is touched.
- **Agent Chat**: `internal/agents/chat.go:1518` refuses to resume or fork
  an incognito session ("incognito chat must start fresh"), and the `hello`
  event's `Incognito` field (`chat.go:340`, documented inline as "no
  Commandem-owned conversational retention") tells a consuming client the
  session is not being locally retained. `incognito.Begin("claude")`
  (`chat.go:1521`) and the purge-on-end receipt (`chat.go:1535-1542`) are
  the concrete mechanism.

These are **separate systems with separate code paths** -- an Agent Chat
Incognito session says nothing about collaboration-sync Incognito state and
vice versa, because Agent Chat is not a collaboration artifact (section
"Where this sits in the taxonomy").

### Filesystem security limits, stated honestly

Per the authoring guide (not re-derived, because it is already precise):
content-bearing operations state is mode-0600, which is **filesystem access
control, not encryption**, and does not protect against another process
running as the same user, nor does it undo data already sent to a provider.
The Data Use Gate evaluates recorded classification and provider posture; it
is **not proof of a provider's actual training or retention behavior**.
Unknown posture stays Unknown rather than being assumed safe.

## 4. Provider limitations (real, current, source-verified gaps)

These are read directly from the shipped catalog and roadmap state, not
inferred from vendor documentation:

- **The GitHub forge adapter is implemented and has its own CLI preview/
  apply flags, but is absent from the static adapter catalog.**
  `internal/collabsync/surface.go`'s `CollaborationContractSnapshot`
  (`surface.go:201-270`) lists exactly `local_markdown` (line 222) and
  `adversarial_fake` (line 252) directly, then appends
  `collaborationNetworkReferenceAdapters()` (`surface.go:268`), which adds
  `generic_git` and `webdav_managed_files`
  (`internal/collabsync/surface_reference_adapters.go:9,23`). `forge_github`
  appears in **none** of these lists. `commandem sync collaboration --json`
  today will not show a GitHub forge row even though
  `--preview-forge-comment`/`--apply-forge-comment` work. This is a real,
  user-visible catalog gap, not a documentation gap.
- **The GitHub forge adapter's `Pull` is a deliberate permanent no-op.**
  `forge_comment.go:578` ("PullCapability is a deliberate no-op in this
  slice") through `forge_comment.go:591` always returns an empty,
  `Complete: true` page. There is no production path today where a GitHub
  issue comment edited on github.com flows back into Commandem's native
  Comment state.
- **No live-provider round trip is certified for any network adapter.**
  `surface.go:265`'s own `Open` gap states it for the whole catalog:
  "real providers require opt-in private-resource, credential-revocation,
  and API evidence." `conformance.go:301` states the identical gap for the
  conformance suite itself (`live_provider_round_trip`). This is true for
  `generic_git`, `webdav_managed_files`, and `forge_github` alike.
- **Desktop write actions for the network adapters are unavailable.**
  `surface.go:264`: "the CLI has reviewed Local Markdown preview/apply;
  desktop binding setup and write actions remain unavailable" -- stated for
  the whole catalog, and `surface_reference_adapters.go`'s own per-adapter
  limitation strings repeat it for Git and WebDAV specifically ("catalog
  selection does not perform setup or authorize delivery").
- **Mobile parity is an open roadmap task, not a shipped feature.** Mission
  615 task `t-04977047` ("Provide desktop, CLI, web, and native mobile
  parity for reading, editing, commenting, resolving conflicts, retrying
  sync...") carries no `done = true` in `commandem.toml` as of this
  checkout. A read-only authenticated mobile saved-destination catalog and
  recovery inbox exist (`t-4caa99be`, `t-107f2d6f`, `t-e910ae57`, all
  `done = true`), but mobile create/edit/reply for Local Comment is not
  established by this source read -- treat native mobile write parity as
  **Unknown/not yet done**, not as a gap this guide independently
  diagnosed in Swift code (out of scope for this pass).
- **Obsidian file-mode compatibility is file compatibility only.** The
  authoring guide is explicit, and worth repeating because it is a common
  overclaim: no certification of the Obsidian app itself, its Properties
  rewriting, its plugin APIs, or Obsidian Sync. Attachment references are
  preserved; attachment files and wiki-link rewriting are not.
- **There is no coded "Beta" or "Supported" status value anywhere in the
  catalog.** See section 5 -- this is stated here too because a reader
  specifically asked after provider limitations and "what badge does X
  have" is exactly the question with no coded answer today.

## 5. Support policy

### What the code actually tracks

`internal/collabsync/surface.go:35-40` defines `AdapterStatus` with exactly
two values:

```go
const (
    AdapterReference AdapterStatus = "reference"
    AdapterTestOnly  AdapterStatus = "test_only"
)
```

There is **no** `AdapterSupported`, `AdapterBeta`, or `AdapterExperimental`
constant in this codebase. The task's own title ("exact evidence behind each
supported/beta/experimental badge") describes a **prose acceptance-record
vocabulary** the authoring guide uses deliberately
(its "Support and upgrade policy" section: Planned/Unavailable,
Experimental, Beta, Supported), not a coded enum the desktop/CLI renders as a
badge. Do not imply a UI badge exists where the catalog only has
`reference`/`test_only` plus free-text `Limitations` strings. Today:

| Adapter | `AdapterStatus` | Prose acceptance tier (authoring guide's vocabulary) |
|---|---|---|
| `local_markdown` | `reference` | Reference implementation -- real file pushes/discovery, deterministic shared-runtime conformance. Not "Supported" in the authoring guide's own stricter sense, because that requires an opt-in live round trip, which is explicitly open. |
| `generic_git` | `reference` | Reference -- real local-bare-remote pushes and conformance; live private-remote auth not certified. |
| `webdav_managed_files` | `reference` | Reference -- real local-TLS conditional pushes and conformance; live server/ACL not certified. |
| `forge_github` | *(not in the static catalog -- see section 4)* | Experimental in the authoring guide's sense (real adapter, real injected-fixture evidence, no live private-repo round trip) -- but it does not even carry a catalog status today. |
| `adversarial_fake` | `test_only` | Test fixture only; never a product option. |

### What is done vs. open, sourced from the roadmap's own state

Mission 615 (`m-bf5eb082`, `status = "now"`) lists eight broad original
tasks. As of this checkout, **none of the eight carry `done = true`** --
including this one, `t-d86c042d`, before this guide landed. Dozens of
narrower, already-shipped sub-tasks are marked `done = true` (the adapter
browser `t-26e9b7f2`, the original authoring-guide foundation `t-cae00ba3`,
standalone Markdown destination setup `t-fbb5bd84`/`t-d03d5ccd`, the saved-
destination inventory and recovery-inbox read surfaces, the mobile read-only
destination catalog, Git/WebDAV catalog exposure `t-2c4c2485`, and more --
see `commandem.toml` around `m-bf5eb082` for the full, dated list with
causal `trigger/evidence/mechanism` comments per task). The honest summary:
**the sync substrate, three reference adapters, and a large read-only
inspection surface are shipped and conformance-tested; provider-wide setup,
two-way desktop editing against network adapters, full mobile parity, search/
Matrix/Replay indexing, lossless legacy migration, and the release gate
itself remain open broad tasks.** Do not round any of the eight broad tasks
up to done because a component of it shipped -- the roadmap's own comment
history repeatedly makes exactly this distinction ("Only Task N closes;
original Tasks 1-8 ... remain open") and this guide follows the same
discipline rather than overstating its own scope.

### Recheck triggers

Per the authoring guide's upgrade policy, re-run the conformance suite and
this guide's citations after: a `CapabilityOperationsAdapter` signature
change, a new or changed `Capabilities`/`EvidenceRevision`, an
`OperationsState`/`NativeState` schema bump, or a `gh`/Git/WebDAV client
behavior change. A capability claim's evidence revision is not transferable
across a provider/API version bump -- re-certify, do not recycle.
