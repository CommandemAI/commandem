---
mission_id: m-2fc6d03d
---

# Mission 610 spike: capability/auth/conflict for the remaining sovereign/offline adapters

## Causal contract

Trigger: Mission 610's first task asks for a capability/auth/conflict spike
covering Local Markdown, Obsidian, generic Git, WebDAV, Nextcloud,
CloudKit/iCloud, and Commandem peer/Tailscale sync, with unsupported
semantics kept explicit rather than emulated invisibly.

Evidence: Local Markdown and Obsidian are already shipped reference/file-mode
adapters against the real `collabsync.Adapter` interface (`internal/collabsync/
local_markdown.go`, `obsidian_vault.go`, both passing the reusable conformance
suite per Mission 609's adversarial-fake work). A read-only Git
local-workspace prerequisite (`InspectGitWorkspace`) already exists
(`docs/design-610-git-workspace-readiness.md`) but deliberately stops before
remote auth or sync. The five remaining targets named in this task have no
adapter code and no written capability analysis yet.

Mechanism: before writing a sixth/seventh/eighth adapter, the project's own
collaboration-adapter-authoring guide and `contract.go` already fix the shape
every adapter must answer (`Describe`/`Pull`/`Push`, the `Capabilities`/
`Support` vocabulary, `ConnectionRef`, `AuthorityMode`, and the ancestry-based
conflict model in `authority.go`). Scoring each target against that existing
bar - rather than inventing per-target vocabulary - is what lets "unsupported
semantics stay explicit" actually be checkable later, and it surfaces one
structural gap (below) that applies to every target, not just one.

Change: this document. It is a written spike, not new adapter code shipped
against the catalog. One optional, deliberately unwired skeleton (Generic
Git) is added as a bonus compile-time proof that the interface fits; see
"Skeleton adapter."

## Scope and method

Read-only investigation. No live credential, account, or network write was
used against any of the five targets below. Method:

- Re-read the actual Go contract: `internal/collabsync/contract.go`
  (`Adapter`, `Capabilities`, `ConnectionRef`, `Binding`, `Preview`),
  `authority.go` (conflict/authority engine), `local_markdown.go` and
  `forge_comment.go` (the two shipped transport shapes), and
  `git_workspace_inspect.go` (the existing Git local-prerequisite).
- Re-read `docs/collaboration-adapter-authoring.md` and
  `docs/design-608-notes-comments-adapter-platform.md` for the catalog,
  decisions already fixed, and what remains explicitly open.
- Fetched each remaining protocol's own public documentation where
  reachable: RFC 4918 (WebDAV), Nextcloud's WebDAV developer docs, Tailscale's
  `tsnet` and ACL/grants docs. Two Apple Developer Documentation URLs for
  CloudKit returned HTTP 404 in this session; the CloudKit section below
  relies on the framework's long-public, well-established contract
  (`CKServerChangeToken`, `recordChangeTag`, `CKError.serverRecordChanged`)
  rather than a successful fetch this session, and is flagged accordingly in
  "What is not claimed."

## What the existing contract already fixes

So each target is scored against one bar, not reinvented per adapter:

- **`Adapter` interface** (`contract.go:341`): `Describe(ctx, ConnectionRef)
  Capabilities`, `Pull(ctx, PullRequest) PullPage`, `Push(ctx, Preview)
  PushResult`. Narrow by design: the engine owns persistence, retries,
  privacy, and conflicts; the adapter only describes capability and moves
  bytes.
- **`Capabilities`/`Support` vocabulary**: `supported | partial | read_only |
  write_only | unsupported`, with a required `Reason` on anything short of
  `supported`. `LocalMarkdownCapabilities()` is the existing worked example
  of how to state "the file protocol has no remote compare-and-swap
  primitive" honestly instead of claiming a precondition that does not
  exist.
- **`ConnectionRef{Provider, Account, Profile, Endpoint}`**: deliberately
  carries no credential. Two credential shapes already exist in shipped
  code: (a) delegate entirely to an external, already-authenticated CLI
  (`forge_comment.go`'s `gh` via `ExecGHRunner` - "Authentication is `gh`'s
  own concern"), or (b) a named `credential_ref` (env var name or
  `keychain:item`, `internal/provider`'s `Profile.CredentialRef`) resolved at
  request time, never stored as a secret value.
- **`AuthorityMode`**: `local_primary | external_primary | bidirectional`.
- **Conflict model**: `authority.go`'s `applyInboundNote` walks
  `NoteRevision.ParentRevision` via `isAncestor`/`commonAncestor` against the
  native revision graph. A remote change that is a descendant of the current
  local revision merges; one that is not raises a `NoteConflict` carrying
  `BaseRevision`/`LocalRevision`/`RemoteRevision` for later resolution. This
  is Commandem's own ancestry graph, not any backend's native signal -
  important for every target below.

## Cross-cutting finding: the conflict model needs ancestry the pull path doesn't carry yet

Traced before scoring individual targets, because it changes what "conflict
support" can honestly mean for all five:

`authority.go`'s divergent-conflict detection (`isAncestor`/`commonAncestor`)
requires a `CanonicalChange{NoteRevision: &NoteRevision{ParentRevision:
...}}` with a real parent pointer. `grep` across the package for every
non-test production constructor of that shape finds exactly one:
`note_resolution.go:309`, which applies an already-chosen conflict
*resolution* locally. No shipped adapter's `Pull` path - not Local Markdown,
not the GitHub forge, not the shared `capability_operations.go` decode used
by every capability-driven adapter - builds a `NoteRevision` with
`ParentRevision` from an external pull today. The wire shape it actually
produces (`Source`, `contract.go:177`) has no parent-revision field at all;
`ParentID` on `Source` is the Comment reply-parent, a different concept.

By contrast, `NativeStore` genuinely tracks ancestry for *local* edits:
`store.go:712` sets `revision.ParentRevision = state.Notes[i].CurrentRevision`
on every new local revision. The ancestry graph exists and the engine that
consumes it is real and tested (`authority_test.go`); what's missing is a
production pull path that *feeds* it from an external source.

This matters here because it draws a line through all five remaining
targets:

- **Generic Git** and **Commandem peer** can supply real ancestry natively
  (a commit parent chain; another Commandem instance's own `NativeStore`
  ancestry) - once a pull path is built to carry it, these two can light up
  `isAncestor`/`commonAncestor` for real, not just pass it through tests.
- **WebDAV, Nextcloud, and CloudKit's record layer** cannot supply ancestry
  natively (ETag/change-token mean "this changed since X," never "this
  descends from X"). Pretending otherwise - inferring a fast-forward from a
  mere "changed" signal - is exactly the "emulated invisibly" failure mode
  this task was written to avoid. The honest answer for this group is: route
  every remote change through `ConflictPending` under
  `AuthorityLocalPrimary` (already shipped, already tested) rather than
  claiming `AuthorityBidirectional`'s silent-merge path works.

Each per-target section below states which side of this line it falls on
explicitly, instead of leaving it implicit per capability field.

## Per-target analysis

### Generic Git

**Capability.** Git-as-a-files-backend is structurally the Local Markdown
shape with commits standing in for revisions: `read`/`create`/`edit`/
`delete` map onto working-tree writes plus a commit, exactly like Local
Markdown's directory writes. `reply`/`react`/`resolve` have no Git-native
primitive and would need the same frontmatter emulation Local Markdown
already uses for Comments - an honest `partial`/`unsupported` claim, not a
new problem. Webhooks are unsupported for a bare repository (a forge sitting
on top of Git, e.g. GitHub, is Mission 611's separate, already-distinct
adapter). `git push --force-with-lease` is a real, usable analog to an ETag
precondition (it fails if the remote tip moved since the last fetch),
something Local Markdown explicitly cannot offer
(`FeaturePreconditions: unsupported`, "the file protocol has no remote
compare-and-swap primitive").

**Auth.** Delegate to the user's already-configured `git`/SSH/credential
helper, the same `ExecGHRunner`-style shelled-CLI pattern the GitHub forge
adapter already uses rather than reimplementing Git transport auth in Go.
`ConnectionRef{Provider: "generic_git", Account: <remote name or host>,
Profile: ...}` needs no stored secret in the common case; a private
HTTPS remote still routes through `credential_ref` only if the user has no
local credential helper configured, mirroring the two existing credential
shapes rather than adding a third.

**Conflict.** The one target (with Commandem peer) that can feed the
*existing* ancestry-based conflict model real data: a commit SHA chain is a
genuine parent-revision graph, and `git fetch` + `git merge-base` is the
native equivalent of `isAncestor`/`commonAncestor`. Generic Git is the
cleanest mapping onto Commandem's existing conflict machinery, not a
degraded one - once a pull path translates commit ancestry into
`NoteRevision.ParentRevision` (the gap named above, not specific to Git).

**Prior art already shipped.** `InspectGitWorkspace`
(`git_workspace_inspect.go`, `docs/design-610-git-workspace-readiness.md`)
is a real, tested, read-only local-prerequisite check: canonical absolute
checkout, correct branch, clean managed namespace, no active merge/rebase.
It deliberately reports `Authentication: "unknown"` and `Synchronization:
"unsupported"` even on a passing result, and implements no `Adapter` method.
A real Generic Git adapter's `Describe`/`Pull`/`Push` would sit *behind* that
existing gate, not duplicate it.

### WebDAV and Nextcloud

Treated together because the baseline surface for both is the same
protocol; Nextcloud's own richer Comments/Activity REST API is named as a
distinct opportunity, not assumed as the baseline.

**Capability.** `PUT`/`GET`/`DELETE`/`MKCOL`/`MOVE` map directly onto
`create`/`read`/`delete` exactly like Local Markdown, just over HTTP instead
of a local path - the ceiling is "Local Markdown mounted over WebDAV" for
Notes. `reply`/`react`/`resolved` again need frontmatter emulation (same
loss class, same honest `partial` disclosure Local Markdown already makes).
Nextcloud specifically also exposes a native, OCS-based Comments API,
independent of its WebDAV endpoint, that could map Commandem Comments onto
Nextcloud's own comment threads in a materially richer *second* binding -
this spike does not assume it, because every other WebDAV server lacks it
and a generic-WebDAV adapter must not quietly depend on a Nextcloud-only
extension.

**Auth.** Nextcloud's WebDAV docs confirm HTTP Basic auth against
`/remote.php/dav`, with an explicitly recommended **app password** (a
scoped, revocable credential distinct from the account password, generated
in personal security settings) rather than the primary account password.
This maps cleanly onto the existing `credential_ref` shape (an env var or
`keychain:item` holding `user:app-password`); no OAuth flow is required for
the WebDAV surface itself. Generic WebDAV servers vary (Basic or Digest per
RFC 4918, which does not mandate a scheme), so the adapter's `Describe`
should report its actual negotiated scheme rather than assume Nextcloud's.

**Conflict.** RFC 4918 confirms the real native precondition: an `If-Match`
header on `PUT` compared against the resource's current ETag, and "a WebDAV
server SHOULD NOT change the ETag... for a resource that has an unchanged
body." That is a genuine compare-and-swap - strictly *better* than Local
Markdown's current state, which can upgrade `FeaturePreconditions` from
`unsupported` to `supported` for a WebDAV-backed adapter. But an ETag
mismatch only proves "something changed," never "here is the common
ancestor" - so per the cross-cutting finding, `FeatureRevisionHistory` stays
honestly `unsupported` and a real divergent edit must route to
`ConflictPending`, not an inferred fast-forward. RFC 6578's
`sync-collection` REPORT (incremental changes-since-token for a whole
collection, used heavily by CalDAV/CardDAV) is a plausible efficiency
upgrade for the `Pull` cursor on servers that advertise it, but this spike
did not verify Nextcloud's current support live and does not assume it as a
baseline requirement.

### CloudKit and iCloud (kept separate per the task's own framing)

**iCloud Drive (file-level sync).** Structurally identical to Local
Markdown: a folder (e.g. under `~/Library/Mobile Documents`) that the OS
happens to sync. Commandem already has real, shipped prior art for its one
distinctive failure mode: iCloud's conflict behavior is to write a *second*
file (`<name> 2.md`) rather than offer any compare-and-swap, and
`internal/icloud` already finds exactly this pattern (`commandem doctor`'s
conflicted-copy sweep). A Notes adapter over an iCloud-synced folder is
close to Local Markdown plus one addition: treat an `icloud.ConflictedCopy`
hit as a `NoteConflict`/`ConflictPending` record instead of a doctor-only
hygiene finding. No new auth model - it's a local path, same as Local
Markdown's `ConnectionRef`.

**CloudKit (the actual Apple record-sync service).** A materially different,
heavier thing from iCloud Drive, and the task is right to separate them:

- *Capability*: `CKRecord`/`CKRecordZone`/`CKShare` map naturally onto
  `create`/`read`/`edit`/`delete` plus real sharing permissions
  (`FeaturePermissions` could genuinely be `supported`, not `partial`, via
  `CKShare` participant roles - something none of the file-based targets
  can claim).
- *Auth*: does not fit either of the two existing credential shapes.
  `CKContainer` authorization is tied to a provisioned, code-signed
  application with an iCloud container entitlement, not a bearer token or
  env-var secret a Go binary can hold - there is no `gh`-style CLI to shell
  and no portable credential reference to store. The project's own prior
  pattern for exactly this class of Apple-platform-only capability is the
  signed Swift helper seam (`commandem-generate`, `commandem-embed`): a
  thin, codesigned executable the Go core shells. That is explicitly
  Swift/menubar work, out of scope for this Go-only spike task; this
  section records the finding and defers the helper itself rather than
  touching `menubar/`.
- *Conflict*: from the CloudKit framework's well-established public
  contract (not verified via a live fetch this session - see "What is not
  claimed"), a racing save fails with `CKError.serverRecordChanged`, which
  hands back `ancestorRecord`/`clientRecord`/`serverRecord` together - a
  genuine three-way-merge-shaped signal, richer than WebDAV's bare ETag.
  `recordChangeTag` is CloudKit's own optimistic-concurrency precondition on
  save, analogous to an ETag. If a future Swift helper surfaces that triple
  to Go unmodified, CloudKit could be the one target whose *native* conflict
  signal is richer than what the cross-cutting ancestry gap currently wires
  up Go-side - worth recording as a genuine tension (hardest auth, best
  conflict fidelity) rather than smoothing it into "CloudKit is just another
  hard case."

### Commandem peer/Tailscale

**Capability.** The highest ceiling of the five, because the remote end is
another Commandem process speaking the *same* typed contract, not a
third-party protocol requiring lossy projection. A peer adapter can in
principle push/pull actual `Source` values with real revision ancestry
intact, because `NativeStore` already carries `NoteRevision.ParentRevision`
internally (`store.go:712`) - no frontmatter emulation, no digest-only
approximation.

**Auth.** `internal/fleet` already has exactly this shape shipped for the
existing Outpost queue/kill/enqueue surface: `nodes.json` (name + URL +
bearer token, mode 0600, explicitly excluded from the iCloud sync set) plus
`Authorization: Bearer <token>` over HTTP (`fleet.go:397`). A Notes/Comments
peer adapter should reuse that exact registration (`commandem fleet add`)
and transport rather than inventing a second credential store -
`ConnectionRef{Provider: "commandem_peer", Account: <node-name>, Profile:
...}`. Tailscale itself is the *transport* this already assumes (the
project's own docs describe `commandem web`/`control` as "Tailscale/TLS
front"-able) - Commandem does not need to embed `tsnet` to get a working
peer adapter; it can keep treating "the node's URL is reachable" as
`internal/fleet` already does, letting Tailscale's ACLs/grants (deny-by-
default, per-tag/per-port scoping, confirmed via Tailscale's own docs) do
least-authority network-layer scoping for free, outside Commandem's own
bearer check - genuine defense in depth with zero new code. Embedding
`tsnet` directly (so the tailnet itself *is* the authentication, no bearer
token needed) is a real, fetched-and-confirmed option, but it is a new Go
dependency against this project's stdlib-first doctrine ("a dep is added
only when stdlib genuinely doesn't fit") and a materially bigger decision
than this spike should make unilaterally - named as a deliberate follow-up
question, not assumed.

**Conflict.** Real ancestry is available end-to-end (see Capability), so
`AuthorityBidirectional` is actually viable here in a way it structurally
is not for WebDAV or CloudKit's record layer - once the same pull-path gap
named in the cross-cutting finding is closed. "No public relay requirement"
(an explicit task constraint) is trivially satisfied by construction: the
whole point of a peer/Tailscale transport is direct node-to-node
reachability, with Mission 614's separate optional relay staying exactly
that - optional, and never required for this mode (already a decision
`design-608-notes-comments-adapter-platform.md` fixes: "An optional relay
may improve reachability but can never be required for local, file, Git,
WebDAV, database, or peer modes").

**Revocation.** Least-authority and revocation (explicit task requirements)
map onto two already-shipped primitives rather than needing anything new:
Tailscale's own ACL/tag revocation at the network layer, and `commandem
fleet rm <name>` plus bearer-token rotation at the application layer. The
Notes/Comments binding would simply depend on the same node-registration
lifecycle `internal/fleet` already owns.

## Cross-cutting findings, summarized

1. **The ancestry gap applies to WebDAV, Nextcloud, and CloudKit's record
   layer, not to Generic Git or Commandem peer.** The latter two have native
   parent-revision data; the former three only ever prove "changed," never
   "descends from." A target in the second group must route every real
   ambiguity through the existing, tested `ConflictPending` path rather than
   inferring a merge the backend never promised. This is a property of the
   backend, not a shortcoming to engineer around per-adapter.
2. **Every credential need maps onto one of two shapes already shipped**,
   and none of the five new targets requires inventing a third except
   CloudKit: (a) delegate to an already-authenticated external CLI (`gh` for
   forge comments; `git`/SSH for Generic Git), trusting the environment and
   storing nothing; (b) a named `credential_ref` resolved at request time
   (WebDAV/Nextcloud app password; the Commandem-peer bearer token, reusing
   `internal/fleet`'s `nodes.json`). CloudKit's signed-app-entitlement model
   fits neither and needs the Swift-helper pattern already used elsewhere in
   this project - flagged, not solved, here.
3. **No change to `contract.go`, `authority.go`, or the `Capabilities`
   vocabulary is required to add any of these five adapters.** Every
   capability/auth/conflict shape found above expresses cleanly in the
   existing `Support`/`Feature`/`AuthorityMode` types. What's missing is
   adapters and (for Generic Git and Commandem peer to realize their real
   advantage) a pull path that actually carries ancestry into
   `NoteRevision.ParentRevision` - not new contract surface.

## Skeleton adapter

Built one, for Generic Git: `internal/collabsync/git_adapter_skeleton.go`.
It is a deliberately non-functional type that satisfies `collabsync.Adapter`
at compile time (`var _ Adapter = (*GitAdapterSkeleton)(nil)`) with
`Describe`/`Pull`/`Push` each returning a fixed "not implemented" error. It
is **not** registered in `surface.go`'s catalog, has no CLI entry point, and
is exercised by no conformance fixture - it proves only that the interface
shape fits a Git-shaped adapter's constructor arguments (a repository root,
branch, and namespace, mirroring `GitWorkspaceRequest`), nothing about
behavior. Chosen over the other four because it has the most existing prior
art to anchor against (`InspectGitWorkspace`'s already-accepted local-
prerequisite checks) and the clearest, least-speculative mapping onto the
shipped contract (see "Generic Git" above).

## What is not claimed

- No live credential, account, or provider round trip was run against any
  of the five targets. Nothing here is a conformance result or a Supported/
  Beta/Experimental badge per the authoring guide's acceptance vocabulary.
- The CloudKit section is informed by the framework's long-public, generally
  well-established contract, not a successful documentation fetch this
  session - two Apple Developer Documentation URLs returned HTTP 404.
  Re-verify against current Apple docs before implementation.
- Nextcloud's native Comments/Activity API and RFC 6578 `sync-collection`
  support are named as opportunities this spike did not verify against a
  live server, not confirmed capabilities.
- The ancestry-gap finding is a `grep`-level trace of production
  `CanonicalChange{NoteRevision: ...}` construction in this source tree as
  of this commit. It is a structural observation about currently shipped
  code, not a claim that external Note pull-and-apply is permanently
  unreachable or that today's Comment-pull path (which does not need
  revision ancestry) has the same gap.
- The Generic Git skeleton is a compile-time interface-shape check only. It
  implements no Git command, resolves no credential, and detects no
  conflict - none of the "Generic Git" capability/auth/conflict analysis
  above is proven by its existence.
- This task is explicitly a spike. No adapter discussed here is capability-
  registered, catalog-listed, or conformance-tested, with the sole exception
  of the Git skeleton's bare interface satisfaction.
