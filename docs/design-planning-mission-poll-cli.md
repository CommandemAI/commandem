---
mission_ids:
  - m-8feb9153
---

# Mission polling CLI and accepted field baselines

Trigger: Mission 617 task 5's e1db4414 preview lacks a real read transport,
strict CLI boundary and an accepted-success baseline writer. The existing
roadmap sync owner already accepts pushes/pulls and guards fresh local state;
the shared binding store supports exact identities but its ordinary save can
overwrite a concurrently changed contract. A read must not become acceptance.

## Criteria written before implementation

- `sync planning --preview-mission-poll FILE --dry-run --json` takes only a
  schema-1 exact registered project, ordered durable binding IDs, limit and
  expected GitHub login. It joins saved bindings to authored Mission sources.
  Explicit empty/false or unrelated flags refuse before input or provider I/O.
  This mode bypasses normal startup cleanup, support migration and plugins.
- Limit defaults to 20, maximum 100. An unprocessed suffix is explicit. Every
  selected target is validated before transport. Missing baselines stay unknown.
- The production reader verifies the expected active login, exact private,
  non-fork Issues repository, canonical Issue number/node and non-PR response.
  It emits fixed GET argv only, no stdin, writes, account switch or pagination.
  A stamped target costs at most three GETs under the pass's context deadline.
  Remote field values, credentials and provider errors never enter diagnostics.
- Dry-run leaves manifest, registry, operations, legacy support and incognito
  bytes/directory entries unchanged. It never advances an existing stamp.
- Only the existing roadmap sync owner persists a field stamp, after an
  accepted outcome and successful local write-back, fresh exact source checks
  and read-back title/state agreement. Failed writes/closes, mismatched remote
  fields, PRs, node retargeting, account/mapping/binding drift and concurrent
  local edits must not advance the field baseline.
- Baseline capture requires Account to name the verified gh login; arbitrary
  legacy account aliases have no inferred login. Profile stays an exact saved
  identity. Legacy bindings without explicit title/status mappings remain
  unstampable. This restriction must be disclosed rather than silently filled.
- An exact contract update preserves other extension values byte-for-byte,
  rejects pending reviews/deliveries and refuses concurrent contract changes.
  It does not reset checkpoints or overwrite unrelated store state.
- Negative controls must discriminate: divergent title edits report conflict;
  accepted local/remote mismatch cannot stamp; a transport tripwire rejects
  any command other than the three fixed GET shapes. No live GitHub calls are
  needed. Run full `go test ./cmd/commandem` and `go test ./test/e2e`, plus
  relevant Planning and shared-store tests, before landing.

These are explicit observations and baseline recording for the two implemented
fields. Scheduled polling, remote writes from preview, conflict application,
remaining fields and fork/public-repository support remain outside this unit.
There is no atomic transaction across the manifest and shared store: capture
checks the authored source after its read-back and stores the accepted revision;
later edits compare against that revision rather than being overwritten.

## Operator contract

```json
{
  "schema_version": 1,
  "local_project": "Exact registered project",
  "binding_ids": ["saved-binding-id"],
  "limit": 20,
  "expected_github_login": "configured-login"
}
```

Save the request privately, then use
`commandem sync planning --preview-mission-poll REQUEST.json --dry-run --json`
(or `-` for stdin). Request size is limited to 2 MiB and 1,000 binding IDs;
only the selected prefix is processed, with `has_more` for the remainder. The
preview reports field dispositions and revision/identity metadata, never titles
or field values. It may become stale after either local projection or remote
read; it is not a merge or apply approval. Missing stamps produce
`baseline_needed`, no field verdict and no GitHub read.

Every GET explicitly names `github.com`, so inherited `GH_HOST` cannot change
the saved target. Account verification observes the active gh login; it does
not switch accounts or claim that independently running account switches are
an atomic transaction with this pass. A named Profile remains binding identity.

Existing `roadmap PROJECT --sync`/`--pull` owns accepted baseline capture.
Only accepted outcomes actually written back are candidates, not quiet reads
or failed pushes. Capture also checks the legacy owner's `gh repo view` result
against the exact saved repository so equal Issue numbers cannot retarget it.
Profiles are named saved Connection identities, not independently selected gh
configuration directories; the active gh login must match Account. Existing
legacy account aliases and mappings are not silently converted. There are no
new remote writes, auto repair, polling loop or retry in the preview path.

## Validation evidence

Focused controls passed for read classification, strict flags, saved identity
and bounds, accepted stamp capture and exact-store concurrency. The real-binary
fixture delivered the existing sync-owner write and read-back path, recorded
the stamp, then proved a failed write left it unchanged. Its subsequent dry-run
logged exactly three GETs, detected divergent title changes, emitted no title
values and preserved the complete home tree (bytes, entries, modes and mtimes).
Every irrelevant flag from the real help inventory refused before stdin or gh
access. The abandoned incognito sentinel survived preview and was then removed
by ordinary startup, proving the cleanup control could discriminate.

The fake transport was first given a PATCH and rejected it with exit 99 and a
marker. Disabling the conflict predicate made the new transport classification
test fail with `has_conflicts:false` and `converged`. Disabling accepted-field
agreement made both the owner mismatch/failed-close tests and extension helper
test fail by recording an unaccepted baseline. Both predicates were restored.
The first agreement mutant removed its only use of a variable and failed to
compile; that was not counted as discrimination. Its replacement compiled and
reached the intended assertions.

Full unfiltered CLI/e2e and relevant Planning/shared-store gates are required
before landing. These are local deterministic fixtures, not live private-repo
certification. Public/fork repositories are refused; advanced lifecycle,
rate-limit policy, remaining fields and background polling remain open.

The first full CLI run failed two existing tests: early polling dispatch
changed the exact refusal causes owned by standalone Git workspace and saved
Comment inspection. An explicitly empty polling flag now reaches those
readers' existing pre-input refusal checks; it cannot invoke an action. Their
controls and the subsequent full CLI gate pass. A prefix-flag control initially
assumed supported syntax, but the binary rejected it after purging an abandoned
incognito sentinel. The corrected criterion is safe refusal of that invalid
syntax. Detection now locates the sync verb after leading known flag values;
Cobra still rejects the syntax, through the no-startup wrapper.

Final verdicts: all criteria above passed in local fixtures. Full
`go test ./cmd/commandem -count=1` passed (32.470s), full
`go test ./test/e2e -count=1` passed (59.242s), all four Planning packages
passed, and the full shared-store package passed (67.956s). After six incoming
main commits, including order-independent recovery-inbox routing and new e2e
contracts, the workbench was advanced to fdde4c39 with all owned changes
preserved. Both complete gates passed again on that combined tree (36.868s CLI,
62.035s e2e). Installed `gh` help also confirms the hostname/method flags and
repository name/URL fields; no live provider query was run. Commit hooks still
gate formatting, vet, secret scanning, roadmap consistency and workbench use.

Proven: the source integration observes and classifies the exact bounded
fixtures without preview writes; the existing sync owner records the two
accepted fields and refuses the tested disagreements/drift. Not claimed:
installed-binary support, live permission/privacy certification or completion
of Mission 617 task 5's remaining scheduling/lifecycle/reconciliation scope.

## Addendum 2026-10-12: public-repository reads; disclosed fork refusal

Trigger: Mission 617 task 5 ("...field-level conflicts, deletion/closure
semantics, fork/private-repo handling, and account/Profile-scoped health")
names fork/public-repository support as the concrete, previously-deferred
gap this unit left open ("Public/fork repositories are refused ... remain
open" above). Investigated what of task 5 was
already shipped by the sibling tasks before writing new code: field-level
conflict detection, the closed/open lifecycle label, and the distinct
read-unavailable ("deletion_or_access_unknown") refusal were ALL already
built and tested by t-55a93648/t-3ca187ba/t-03f46253 -- this addendum scopes
narrowly to the one piece those left undone.

Evidence: `CLIIssueReader.ReadIssue` required `private == true` for every
Mission poll, copied from the mutation path's eligibility check
(`github_cli_runner.go`) without re-deriving whether the restriction's
rationale -- the privacy doctrine's "private source must not downgrade to a
less-restrictive public destination" ("Privacy and safety" above) -- actually
applies to a pure READ. It does not: a poll only GETs already-remote-visible
title/state fields back for local comparison, so a public repository carries
no visibility-downgrade risk the way an outbound WRITE would. The mutation
path is intentionally unchanged by this addendum and still requires private.

Change: `ReadIssue` no longer requires `private == true` (both private and
public repositories are eligible once Issues are enabled and the identity
checks pass). A FORK remains refused -- GitHub disables Issues on most forks
by default, and even an enabled fork tracker is not the canonical upstream
every other collaborator sees, so reconciling against one risks silently
diverging from the tracker the binding's owner actually intends. That
refusal is now a distinct, request-bound, exported sentinel
(`ErrMissionRepositoryIsFork`, mirroring `ErrMissionIssueReadUnavailable`'s
`*issueReadUnavailableError`/request-binding pattern exactly) instead of
being folded into the generic "wrong repository" refusal, and
`sync planning --preview-mission-poll` surfaces it on stderr as
`repository_is_fork` distinctly from `read_unavailable`.

Effect (measured): `TestCLIIssueReaderOnlyGETAndIdentityRefusals/public` now
asserts success (previously a refusal); a new
`TestMissionPollForkRequiresExactTargetEvidence` mirrors
`TestMissionPollUnavailableRequiresPrivateExactTargetEvidence`'s untrusted-
evidence negative controls (public sentinel, matching string, wrapped error,
nil-typed error, and every foreign-request mismatch must all fall back to
the generic opaque refusal; only the reader's own exact-request fork
determination may advance). Full `go test ./...` and `go vet ./...` pass (see
the landing commit).

Not claimed: live GitHub round-trip against a real public or fork repository
(local deterministic fixtures only, same honesty line as the rest of this
doc). Explicitly still open, deferred further than this addendum reaches:
scheduled/webhook-triggered polling (the preview is still invoked, never
backgrounded); applying a detected conflict's resolution (PreviewMissionPoll
stays observe-only; nothing acts on `FieldConflict` yet); remaining fields
beyond title/status; rate-limit policy; and wiring Mission-poll's own
failures (login mismatch, read-unavailable, fork) into the general
account/Profile-scoped health rollup that already exists for other
Planning Sync capabilities (`internal/planningsync/runtime_health.go`'s
`healthConnections`, which groups `CapabilityHealth`/`CapabilityOperation`
records by provider+account+profile into auth_failed/degraded/rate-limited
state) -- that rollup is fed by capabilities that persist operations;
Mission polling is a strict no-write preview by design (`previewSavedMissionPoll`
leaves `collaboration-operations.json` untouched), so feeding it would need a
new, separate read-only health view rather than a write into that store.

## Addendum 2026-10-12 (follow-up): account/Profile-scoped poll health

Trigger: Mission 617 task 5's own text names the destination explicitly
("account/Profile-scoped health") and the previous addendum left it the one
unclosed item, with the design question already answered in prose (a
separate read-only view, not a write into `collaboration-operations.json`)
but not implemented.

Investigated first whether anything had closed this since: `read_unavailable`
and `repository_is_fork` existed as distinct, request-bound sentinels
(`ErrMissionIssueReadUnavailable` / `ErrMissionRepositoryIsFork`), but
`login_mismatch` was still a plain, untyped error at the reader's "user" GET
(no sentinel to classify), and nothing in `CLIIssueReader` distinguished a
GitHub rate limit from any other process failure at any of the three bounded
GETs. So "auth/revoked, rate-limit" -- the task's own phrasing for the
remaining classes -- was not yet even detectable, before any health plumbing
could exist to carry it.

Mechanism (why a new store, not an extension of the existing one):
`collabsync.OperationsStore`'s `CapabilityHealth`/`CapabilityOutbox` are fed
by capabilities that PERSIST a push/pull operation; `healthConnections`
(`internal/planningsync/runtime_health.go`) derives `ConnectionHealthRecord`
entirely from that persisted state. Mission polling (`PreviewMissionPoll`)
persists nothing by design -- bolting a write onto it to feed that store
would be exactly the side effect `TestMissionPollOwnerAcceptedStampAndNoWritePreview`
exists to forbid. So the mechanism closing the gap could not be "write poll
outcomes into the existing store from the preview path"; it had to be
"write them from a SEPARATE, explicitly-invoked surface, into a SEPARATE
ledger, that the health rollup additionally reads."

Change:

1. Two new disclosed, request-bound sentinels joined the existing two,
   following their exact pattern (a private struct carrying only the
   `IssueReadRequest`, admitted into the public sentinel only by
   `PreviewMissionPoll`'s own type-assertion + exact-request check, never by
   `errors.Is`/`errors.As` on untrusted evidence): `ErrMissionLoginMismatch`
   (the reader's "user" GET SUCCEEDED and reported a login that disagrees
   with the saved account -- distinct from that GET simply failing, which
   stays the generic opaque refusal) and `ErrMissionRateLimited` (mirroring
   `classifyCLIResult`'s rate-limit substrings from the mutation path,
   `github_cli_runner.go`, applied uniformly to all three bounded GETs via
   `get()`, not only the final one). `githubadapter.MissionPollFailureCode`
   classifies the four public sentinels (and only those) into
   `planningsync.KnownFailureCodes` strings; everything else, including
   every validation refusal that never reached GitHub, returns `ok=false`.
   `read_unavailable` and `repository_is_fork` joined that canonical code
   list as a deliberate, reviewed addition (its own doc comment invites
   exactly this).
2. `internal/planningsync/missionpollhealth.go` is the separate ledger
   (`mission-poll-health.json`, schema-versioned, corruption-quarantined,
   `store.WithLock`-guarded -- the same doctrine as `links.json`/`monitor.json`):
   latest-observation-PER-BINDING, not an append-only log, so a later "ok"
   overwrites an earlier failure for that binding. `RecordMissionPollObservation`
   refuses any result that is not `"ok"` or a known failure code.
3. `healthConnections` gained a fourth parameter (`pollObservations
   []MissionPollHealthObservation`) and folds it in exactly like the
   existing outbox loop: `login_mismatch` -> `auth_failed` (the same
   promotion rule the push path already uses for that code), 
   `repository_is_fork`/`read_unavailable` -> `attention` (disclosed,
   actionable misconfiguration/uncertainty, not self-healing), `rate_limited`
   -> `degraded` (transient, no fabricated `RateLimitedUntil` since polling
   has no retry-after evidence). `Runtime` gained an optional `PollHealth
   func() []MissionPollHealthObservation` field, left `nil` by `NewRuntime`
   (so every existing test building a `Runtime` over an injected store stays
   hermetic) and set only by `DefaultRuntime` -- the same pattern
   `collabsync.DefaultOperationsStore` already uses to keep `support.Path`
   out of `NewRuntime`'s signature.
4. The write path is a NEW, separate CLI surface, `sync planning
   --observe-mission-poll-health FILE`, sharing the preview's exact request
   shape and going through NORMAL startup (unlike `--preview-mission-poll`,
   which deliberately bypasses it to guarantee zero side effects) -- because
   this surface's entire point IS a side effect, just a narrowly-scoped,
   disclosed one. It polls each binding ONE AT A TIME
   (`observeMissionPollHealth`, `cmd/commandem/planning_sync_mission_poll_health.go`)
   rather than handing the whole batch to `PreviewMissionPoll` in one call,
   because that function's batch loop returns a FULLY ZEROED preview on the
   first erroring target -- a per-binding classification could not otherwise
   be attributed. `previewSavedMissionPoll` itself is NOT modified by this
   change; `observeMissionPollHealth` calls it unchanged, once per binding.

Effect (measured): `TestObserveMissionPollHealthRecordsEachFailureClassAndClearsOnSuccess`
drives all four failure classes plus a clean poll through the real pipeline
(`observeMissionPollHealth` -> the durable ledger ->
`planningsync.DefaultRuntime().Snapshot()`'s `connection_health`), asserting
each lands in its right state and that a subsequent successful poll clears
it. `TestHealthConnectionsFoldsMissionPollObservations` is the narrower unit
gate on `healthConnections` itself (each code's state, "ok" never elevating,
an absent binding skipped, an unrecognized code ignored, and a lower-severity
poll observation never downgrading a worse push-side state).
`TestPreviewMissionPollNeverWritesMissionPollHealthLedger` asserts the
ORIGINAL `--preview-mission-poll` path -- both the bare function and the real
CLI verb -- still creates no `mission-poll-health.json`, including on a
FAILING (conflicting) poll, the case most likely to tempt a persisted side
effect. `TestMissionPollLoginMismatchRequiresExactTargetEvidence` /
`TestMissionPollRateLimitedRequiresExactTargetEvidence` mirror the existing
fork/unavailable untrusted-evidence negative controls for the two new
sentinels. Full `go test ./...` and `go vet ./...` pass (see the landing
commit).

Confidence: the four-class mapping and the no-write contract are proven by
the tests above against local deterministic fixtures, not a live GitHub
account. Not claimed and still explicitly open: scheduled/webhook-triggered
polling (`--observe-mission-poll-health` is still invoked by hand, never
backgrounded) and applying a detected conflict's resolution -- Mission 617
task 5 remains open on those two axes; this addendum closes only the
account/Profile-scoped health rollup gap the previous addendum named.

## Addendum 2026-10-13: deletion-vs-closure is closed (not a gap); scheduling scoped precisely

Trigger: a re-audit of Mission 617 task 5's own text ("...field-level
conflicts, deletion/closure semantics, fork/private-repo handling, and
account/Profile-scoped health") asked whether an explicit DELETED
classification was still missing next to the shipped `read_unavailable`
("deletion_or_access_unknown") and `remote_closed_local_open` lifecycle
label, and whether "webhook or bounded polling reconciliation" meant the
reconciliation mechanics (shipped) or also required something to actually
TRIGGER a poll (not shipped).

**Deletion-vs-closure: re-confirmed as permanently indistinguishable
through this transport, not an open gap.** Closure is already distinctly
labeled (`LifecycleRemoteClosedLocalOpen`, `reconciliation.go`). A true
deletion has no separate code because GitHub's REST and GraphQL APIs
deliberately return the SAME 404/null for "the Issue (or repository) was
deleted" and "it exists but you don't have access" -- documented GitHub
behavior (a private resource reads 404, not 403, specifically so an
unauthorized caller cannot use the response to infer existence; see
"Troubleshooting the REST API" and the linked community reports at
<https://docs.github.com/en/rest/using-the-rest-api/troubleshooting-the-rest-api>).
Fabricating a `deleted` code on top of a 404 would therefore assert
something `gh api`'s response cannot prove -- e.g. a repository made
private, a revoked installation token, or a transferred/renamed repository
would all read identically to a true deletion. `read_unavailable;
deletion_or_access_unknown` is the accurate statement of what the evidence
supports; this was re-verified by re-reading `CLIIssueReader.ReadIssue` and
`TestMissionPollUnavailableFinalStageAndExclusions` (which already pins
404, 410, auth and network failures as indistinguishable `read_unavailable`
cases by table-driven design) rather than guessed. No code change. Closing
this explicitly so a future session does not re-open it without new
evidence (e.g. a GitHub API change that starts distinguishing the two
cases, which is not expected).

One adjacent asymmetry was investigated and confirmed INTENTIONAL, not a
related bug: `errMissionGETProcessFailed` only advances to the disclosed
`ErrMissionIssueReadUnavailable` sentinel at the FINAL (Issue-level) GET.
A non-rate-limited failure of the earlier `user` or `repository` GETs stays
the generic, unclassified refusal -- pinned by
`TestMissionPollUnavailableFinalStageAndExclusions`'s `{"user","404",...,
false,...}` / `{"repository","404",...,false,...}` cases and by
`observeMissionPollHealth`'s disclosed `"unclassified refusal; nothing
recorded"` skip reason. This is correct as shipped: `read_unavailable` is
specifically about the bound ISSUE's own ambiguity, and a repository- or
identity-level failure is a different (and arguably more fundamental)
problem that an unattended caller should see as an honest "could not
classify" rather than have folded into the Issue-specific label. Verified
by reading the test and the CLI's disclosed-skip path before concluding
this was sound; it was not changed.

**Fork/private-repo handling: re-confirmed sufficient, no Mission note
calls for more.** The 2026-10-12 addendum above already made both private
and public repositories pollable and gave fork refusal its own disclosed
sentinel (`ErrMissionRepositoryIsFork`) rather than folding it into "wrong
repository". Re-read every Mission 617 comment for a request to support
syncing FROM a fork (e.g. a contributor polling upstream through their own
fork) -- none exists; the stated rationale (a fork's Issues tracker, even
when enabled, is not the canonical upstream every other collaborator sees,
so reconciling against one risks silent divergence from the tracker the
binding owner actually intends) is sound as a permanent policy. No change.

**Scheduling: genuinely still missing; too large for this pass, scoped
precisely so a future session does not have to re-derive the options.**
Nothing in the tree currently triggers a Mission poll on any cadence --
confirmed by grep: no `internal/launchd`/systemd unit references Mission
polling, and `cmd/commandem/daemon.go`'s check-runner loop does not call
`previewSavedMissionPoll`/`observeMissionPollHealth`. Both routes the task
text names are viable, and neither is a small addition:

- *Bounded periodic polling*, mirroring `links --install`/`vulns --install`
  (`internal/launchd`, launchd on macOS / a systemd user timer on Linux,
  default interval, `--uninstall`). The missing piece is NOT the launchd
  plumbing (that pattern is proven) but ENUMERATING every Mission-poll
  binding across every registered project to build the per-invocation
  `missionPollRequest` (today's two CLI surfaces take an explicit
  `BindingIDs` list from a caller-supplied file; nothing walks the full
  registry + each project's `collaboration-operations.json` to discover
  "every binding that should be polled"), deciding a sane default
  interval given `gh` rate limits across however many accounts/Profiles
  are configured, and deciding what a newly-detected `FieldConflict` or
  `remote_closed_local_open` should DO unattended (surface in `status`/
  attention? board note? nothing beyond the health ledger already built?)
  -- that last question is "applying a detected conflict's resolution",
  which task 5's own text and every prior addendum already name as a
  separate, still-open axis. Building the cron trigger without first
  deciding that would either poll silently into a ledger nobody looks at,
  or invent a notification policy nobody asked for.
- *Webhook-triggered polling*, extending `commandem webhook`
  (`cmd/commandem/webhook.go`). That handler already does the ONE piece
  this route would reuse: HMAC-verified GitHub POSTs matched to a
  registered project by git remote (`webhookHandler` + `buildRemoteMap`).
  Everything past that is new: decoding an `issues` event's action/number
  instead of only the repo's `full_name`, resolving which Mission-poll
  binding(s) in THAT project's operations store target that exact
  repository+Issue, invoking `previewSavedMissionPoll`/
  `observeMissionPollHealth` from inside an HTTP handler under a bounded
  timeout (the existing handler never shells `gh`), and the same
  conflict-resolution-policy question the polling route raises.

Both routes are real, scoped options for the next session -- neither is
started. Mission 617 task 5 (`t-915fbc65`) stays open for this reason
alone; every other clause in its own text (bounded polling reconciliation,
field-level conflicts, deletion/closure semantics, fork/private-repo
handling, account/Profile-scoped health) is shipped and re-verified above.
No code changed in this addendum; `go test ./...`/`go vet ./...` are
unaffected and were not re-run as a correctness gate for a docs-only change
(see the landing commit for the actual verification run).

## Addendum 2026-10-13 (decision memo): scheduling's conflict policy

Trigger: the previous addendum scoped both scheduling routes (periodic
polling, webhook-triggered polling) and named "deciding what a newly
detected `FieldConflict` or `remote_closed_local_open` should DO
unattended" as the one open question blocking either route, because both
routes widen the window in which both sides can change between syncs from
minutes (today, a human is at the keyboard when opportunistic sync fires)
to hours or days (background). This memo exists to turn that into one
tappable owner decision instead of a new session re-deriving it. No code
changes in this memo; it is docs-only, same as the prior addendum.

### 1. What happens today, from the code

The conflict policy lives entirely in `internal/roadmap/sync.go`'s
`Reconcile` (sync.go:314-355), gated by one per-mission stamp:
`registry.Mission.SyncHash` (registry.go:121, doc comment registry.go:111-120)
plus a display-only `SyncedAt` (registry.go:122-124, "SyncHash is the
load-bearing half of the stamp"). `Reconcile` computes
`local := MissionFingerprint(mission)` (sync.go:315, hashing title/status/
due/task-titles+states per `Fingerprint`, sync.go:223-234) and
`touched := mission.SyncHash != "" && local != mission.SyncHash`
(sync.go:316) -- "touched" means ANY local field changed since the last
accepted sync; there is no per-field tracking.

- **Issue open, `touched` true (or never synced):** sync.go:341-343
  returns `Push: true` unconditionally. The push (cmd/commandem/
  roadmapsync.go:116-130) rewrites the issue's title, managed checklist
  block and status footer wholesale from local state via `ghIssueEdit`
  (roadmapsync.go:286-292) -- it never diffs against what GitHub currently
  holds first. So if a GitHub-side checkbox toggle landed in the window
  between syncs, it is silently overwritten the moment the mission is also
  "touched" locally for any reason (title, status, due, or any task edit).
  This is the common case, not an edge case: scheduling makes the window
  wide enough that "both changed" becomes routine rather than rare.
- **Issue open, `touched` false:** sync.go:345-354 merges GitHub checkbox
  states into local tasks via `MergeGitHubTasks` (sync.go:247-266) --
  the only branch where the remote side's edits actually land. No
  conflict is possible here by construction (local didn't change).
- **Issue closed, `touched` true:** sync.go:318-321, `return SyncAction{}`
  -- a true no-op. Nothing pushes (writes never target a closed issue,
  sync never reopens one, per the policy doc sync.go:306-310), nothing
  pulls, the stamp is untouched. This is the actual "both sides changed"
  case and it is **silent and permanent**: the mission and the issue
  diverge with no record anywhere that it happened, no attention signal,
  no board note -- until a human notices and either reopens the issue or
  marks the mission done by hand. This is deliberate, not a bug: it is
  pinned by `TestReconcileConflictPolicy` ("diverged closed issue must be
  a no-op", internal/roadmap/sync_test.go:295) and documented as the
  chosen behavior (sync.go:306-310). But it was designed and tested
  against the OPPORTUNISTIC trigger's short window; nothing about it was
  evaluated against a background poll leaving it diverged for hours.
- **Write-back concurrency note** (cmd/commandem/roadmapsync.go:152-200):
  after all GETs/pushes finish, sync re-reads a FRESH manifest
  (roadmapsync.go:155) and re-fingerprints each mission before applying a
  stamp (roadmapsync.go:169, 171-177 for pushes, 178-197 for pulls) --
  this guards against a local edit landing mid-sync-run clobbering itself,
  it does **not** compare against what GitHub now holds. There is no
  local-vs-remote conflict detection anywhere in the codebase today;
  "touched" is the entire signal, and it only ever looks one direction.

In short: the existing policy is unconditional app-wins when the issue is
open (remote edits silently lost), and silent permanent divergence when
the issue is closed (neither side's edit is lost, but nothing is visible
either). Both are fine under a human-paced, opportunistic trigger. Neither
is designed for a background cadence.

### 2. Policy options

| # | Option | Data that can be lost | Reuses | Size |
|---|--------|------------------------|--------|------|
| 1 | **App-wins (status quo, unchanged)** | Every GitHub-only edit made while the local mission is independently touched (open-issue case, sync.go:341-343); closed-issue conflicts stay silently diverged forever (sync.go:318-321). | Nothing new -- `Reconcile` is untouched. | **S** -- only the trigger (poll/webhook) is new work. |
| 2 | **GitHub-wins for checkbox/close only** | Still loses local title/status/due edits if GitHub's own fields somehow diverged (low risk -- GitHub only writes checklist text, not the footer/title fields the app owns); closed+touched still has no merge path unless extended. | `MergeGitHubTasks` (sync.go:247-266) and `ParseTaskList` (sync.go:83-114) already exist and already do title-matched checkbox merging; the open+touched branch would call the merge before setting `Push:true` instead of pushing a stale task list over a remote toggle. | **M** -- isolated to `Reconcile`, covered by extending `TestReconcileConflictPolicy`'s existing table; no new storage, no new verb. |
| 3 | **Field-level last-writer-wins by timestamp** | In principle nothing, if both sides' per-field edit times are trustworthy. In practice: GitHub's Issue API only exposes one `updated_at` for the WHOLE issue (title+body+labels+our own checklist rewrites all bump it identically), so true field attribution needs the app to track ITS OWN per-field edit times too -- `registry.Mission` has none today (one hash across the whole syncable slice, `Fingerprint`, sync.go:223-234). Note: adding `updatedAt` to the existing `gh issue view --json state,title,body` call (roadmapsync.go:263) is free (same GET, one more field) -- the real cost is new local per-field mtimes, not an extra API call. | Little. Effectively replaces the one-hash-per-mission design (`SyncHash`/`Fingerprint`) and the documented "app wins" doctrine (sync.go:9-14), which `roadmap -h`'s own `--sync`/`--pull` flag text currently advertises to users. | **L** -- new additive schema fields (registry.Mission + manifest writer `WriteMissions`), new comparison logic, new tests across registry/roadmap/roadmapsync, and a doctrine change that contradicts what the CLI help text promises today. |
| 4 | **Surface a conflict card in the inbox; resolve manually** | None at write time -- when `Reconcile` would otherwise silently push-over-remote (open+touched with a concurrent remote checkbox delta) or silently diverge (closed+touched), it instead records the conflict and skips the write. The mission stays stale until a human picks a side, but *visibly* stale instead of silently. | The inbox's existing urgency-ranked producer shape (`inboxItem`, cmd/commandem/inbox.go:60-71; `sortInboxItems`, inbox.go:99; `inboxApprovals`, inbox.go:271, as the precedent for a new `inboxRoadmapConflicts` producer); the just-shipped `mission-poll-health.json` ledger pattern (internal/planningsync/missionpollhealth.go) as the precedent for "a separate, schema-versioned, corruption-quarantined, `store.WithLock`-guarded ledger fed only by an explicit observe-style write path, never by a no-write preview" -- a sibling `roadmap-sync-conflicts.json` is the natural new store, same doctrine. | **M** -- one new small store + one new inbox producer + `Reconcile` gains a `Conflict bool` outcome for the two "both sides changed" branches; every already-unambiguous branch (open+untouched, closed+untouched) is unchanged. |

### 3. Scheduling route pairing and API cost

Both routes feed the exact same `Reconcile` call per linked Mission, so
options 1, 2 and 4 pair with EITHER route unchanged. Option 3 pairs with
neither cleanly yet: it needs the new local per-field timestamps before
either route can use it (the extra GitHub field is free, as noted above,
but the local half is the same size-L lift regardless of trigger).

- **Periodic polling** (`internal/launchd`, the `links --install`/
  `vulns --install` pattern -- launchd on macOS, a systemd user timer on
  Linux). Cost is driven by the design doc's own measured bound: "a
  stamped target costs at most three GETs" per binding per pass (the
  2026-10-12 follow-up addendum's three-GET contract: user/login,
  repository, issue). Cost = `3 x N_bindings x (60 / interval_minutes)`
  GETs/hour, where `N_bindings` is every linked Mission across EVERY
  registered project sharing one `gh` login -- not just this project's
  Missions, because one authenticated token's hourly budget is shared
  across all of commandem's GitHub usage (opportunistic `--sync`/`--pull`,
  `commandem reviews`, `commandem pr`, etc.). At a 15-minute interval (4
  polls/hour): 20 bindings = 240 GETs/hour; 100 bindings = 1,200
  GETs/hour; 500 bindings = 6,000 GETs/hour. GitHub's documented standard
  authenticated REST limit is 5,000 requests/hour per token -- comfortable
  at tens to a couple hundred bindings on a 15-minute cadence, a real risk
  past that or at a shorter interval, and a 1-minute interval multiplies
  all of the above by 15x. A stale/unreachable/revoked binding still pays
  the full 3 GETs every single poll before it can be classified as a
  failure (`ErrMissionLoginMismatch`/`ErrMissionRateLimited`, the
  2026-10-12 follow-up addendum) -- an abandoned binding costs forever
  unless something prunes it. Infra cost: none beyond what `links
  --install` already requires; works on a laptop that sleeps most of the
  day (next wake just resumes the timer).
- **Webhook-triggered polling** (extending `commandem webhook`,
  cmd/commandem/webhook.go). Steady-state cost is near zero: GitHub only
  POSTs when an `issues` event actually fires on a repository with the
  webhook configured, so an idle binding costs nothing, and cost scales
  with real GitHub activity rather than `N x interval`. Each matched
  event still costs the same <=3 GETs to re-run the poll for the one
  affected binding. The tradeoff is infra, not API budget:
  `commandem webhook` binds loopback (`127.0.0.1:7376` default,
  webhook.go:40) and needs "a reverse proxy or Tailscale for remote
  GitHub delivery" (webhook.go:12-13) -- i.e. it needs an inbound-
  reachable endpoint, which a laptop that closes its lid is a poor fit
  for, while an always-on `commandem node` (Outpost) is a good one.

### 4. Recommendation

**Option 4 (surface a conflict card in the inbox) + periodic polling as
the first-shipped route, webhook as a later addition for always-on nodes.**

Reasoning:

- Scheduling is precisely what turns "both sides changed" from a rare,
  human-adjacent event into a routine background one. Option 1's existing
  tradeoffs (silent overwrite when open, silent permanent divergence when
  closed) were designed and tested (`TestReconcileConflictPolicy`,
  sync_test.go:295) against a short, human-paced window; shipping
  scheduling on top of option 1 unchanged quietly widens an accepted
  risk without anyone deciding to widen it.
- Option 4 is the only option that never silently discards either side
  for the specific cases that only scheduling newly makes routine -- open
  issue with a concurrent remote checkbox delta, and closed issue with a
  concurrent local edit. It does so with the SMALLEST net-new mechanism:
  both halves it reuses (inbox.go's urgency-ranked producer shape,
  missionpollhealth.go's separate-ledger-fed-by-an-explicit-observe-path
  doctrine) already shipped for an adjacent reason, so option 4 is Size M
  with no new doctrine, matching this repo's own "causal design: no
  silent escalation" bar (CLAUDE.md) applied to a background sync the
  same way it is already applied to agent execution.
- Option 3 is the "most correct" answer on paper but is Size L, needs new
  local per-field mtimes threaded through the manifest writer, and
  actively contradicts the shipped, advertised "app wins, single-user"
  doctrine (sync.go:9-14, and `roadmap -h`'s own flag text) -- that is a
  second decision bundled into a scheduling ticket, not a technical
  slam-dunk, and shouldn't be smuggled in here.
- Option 2 is a reasonable middle ground and markedly better than option
  1, but it still silently discards the remote side whenever title/status
  diverges (just not checkbox state) -- strictly less honest than option 4
  for the same Size-M cost.
- Periodic polling over webhook for the FIRST route: it reuses a proven,
  already-shipped pattern (`internal/launchd`) with zero new inbound
  exposure, and it tolerates a laptop that sleeps -- the realistic
  deployment shape for most registered projects today, since no real
  Outpost node is yet registered in this installation (CLAUDE.md,
  "Local-first" section). Webhook-triggered polling is real and cheaper
  per-event, but its infra requirement (a reachable endpoint) fits an
  always-on `commandem node` far better than the common case; it is a
  good phase-2 addition once nodes are in wider use, not a reason to
  block phase 1. The exact default interval (this memo suggests a
  conservative starting point, e.g. 30-60 minutes, pending the owner's
  own tolerance for API budget vs. staleness) is a smaller, separate
  follow-up decision, not this memo's gate.

```options
Surface conflicts in the inbox, resolve manually (recommended)
Keep app-wins everywhere (current behavior, unchanged)
GitHub wins for checkboxes and closes only
Field-level last-writer-wins by timestamp
```

Not claimed: no code implements any of this. The next session still needs
to build the chosen policy into `Reconcile`, then wire the chosen
scheduling route (binding enumeration across the registry for periodic,
or the `issues`-event decode + binding resolution for webhook) on top of
it -- both remain exactly as scoped in the 2026-10-12 addendum above.
