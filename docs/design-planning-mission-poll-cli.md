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
