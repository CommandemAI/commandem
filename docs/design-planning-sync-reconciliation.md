---
mission_id: m-8feb9153
---

# Mission 617 task 5: bounded Mission reconciliation preview

## Trigger, inventory and mechanism

Task 5 includes reconciliation, conflicts, lifecycle and identity policy. This
change takes only the bounded, read-only Mission Issue reconciliation slice.
Inventory at the start of this run:

- `internal/planningsync` provides mappings, projection/review digests, privacy
  checks, shared runtime persistence and synthetic conformance conflicts.
  `adversarialConflicts` is an unexported conformance model, not a GitHub poller.
- `roadmapsource` projects authored Missions, Campaigns and identified Tasks.
  `cmd/commandem/planning_sync*.go` provides source previews, whole-Mission
  routing, binding/review saves, enqueue, migration and discovery.
- `githubadapter` has bounded discovery, account selection, Campaign binding
  preparation, reviewed mutation consumption and a gated CLI mutation runner.
  `Adapter.PullCapability` still returns `pull_unimplemented`.
- `githublegacy` preserves Issue links and legacy stamps in shared bindings.
  `internal/roadmap/sync.go:Reconcile` remains the shipped app-wins sync path.
  Its one `SyncHash` detects any local Mission edit, not remote field edits;
  remote checkbox/closure pull is limited to locally untouched Missions.
- Recent history includes `a6edba744` (whole-Mission preview), `18b86ecca`
  (fixed runner failure vocabulary), `ddf98410d` (gated mutation runner), and
  `dd08a49a63` (reviewed operation consumption). None supplies a GitHub field
  baseline and bounded polling preview.

A whole-Mission fingerprint cannot reconstruct the prior remote title/state.
Three-way detection needs accepted local and remote evidence for each field.
Missing field evidence must remain unknown rather than becoming "no conflict".

## Acceptance criteria (written before validation)

- An injected Issue reader receives exact repository, Account, Profile and
  Issue identity, with a context deadline. One pass handles at most 100 targets
  (default 20), one read per stamped target, and explicitly reports more input.
- A stamp survives the real shared store's binding serialization. Dry-run
  consumes that contract without modifying store bytes or caller-owned input.
- Different concurrent title changes produce a title conflict. Removing the
  conflict predicate or always returning no conflict must fail this control.
- Unchanged, local-only, remote-only, independent-field and identical projected
  concurrent changes do not become conflicts. Status uses explicit value maps.
- Missing legacy field stamps require a baseline; invalid/foreign stamps,
  mapping drift, duplicate owners, response retargeting, PRs and incomplete
  responses refuse. Transport errors disclose no provider text.
- Go formatting, vet, all Planning package tests and CLI Planning tests pass
  locally without network or socket-binding fixtures.

## Slice and remaining scope

`githubadapter.PreviewMissionPoll` is an injected-client API for one pass over
durable binding snapshots and freshly authored `roadmapsource.ProjectMission`
sources. It is not wired to a CLI flag, daemon or live GitHub transport. The
caller selects targets; input order is preserved. Limit zero means 20 targets;
limits outside 1..100 refuse. `HasMore` reports an unprocessed suffix, which
the caller can pass in a later explicit invocation. There is no hidden loop,
automatic retry, pagination request or persistent cursor. Every selected
target is validated before the first read. Each stamped target costs one
`IssueReader.ReadIssue` call, under a 30-second context deadline (or an earlier
caller deadline). Readers must honor that context; the API does not forcibly
terminate a reader that ignores it.

The supported fields are direct Mission title -> Issue title and Mission
status -> Issue state, with an explicit `ValueMappings` entry for each used
status. No inverse open -> now/next mapping is inferred. Other authored fields,
parent and dependencies are listed in `DeferredFields`, not merged. Tasks and
comments remain outside this comparison; their edits can change the whole
source revision without falsely marking title/status as edited.

`MissionSyncStamp` stores local and remote per-field hashes, revision evidence,
Issue node identity, exact Account/Profile/repository/source target and the
complete mapping digest. The additive `mission_sync_stamp` binding-contract
extension coexists with existing `legacy` metadata. `NewMissionSyncStamp`
prepares it only when the accepted local projection matches the observation.
It does not prove delivery or write state. An eventual sync owner must persist
it after a verified, accepted sync and preserve other contract extensions.
No existing stamp is advanced by this preview. Legacy `SyncHash` cannot be
converted into this baseline. Missing stamps produce `BaselineNeeded` with
no field verdict and no remote read. Legacy bindings with no explicit
title/status mapping require configuration first; they refuse rather than
claiming a conflict-free result.

For each field the preview reports `unchanged`, `local_changed`,
`remote_changed`, `converged` or `conflict`. A conflict means both sides changed
since their accepted field hashes and the current projected values differ.
Identical current projections converge, including local done and remote
closed. Local now -> next still counts as a local status edit even though both
project to open. Combined with remote closed, that is a status conflict.
Open/closed is only an observed field here, not permission to close/reopen an
Issue or mark a Mission done.

Binding envelope drift, foreign/future/incomplete stamps, same-version mapping
edits and duplicate ownership in a selected batch refuse before reads.
Observations must return the exact Account/Profile, repository and bound Issue,
the stamped node ID, a revision, title and valid state. PRs refuse. Missing or
inaccessible Issues remain read failures, not tombstones. Read errors use fixed
text and discard the transport cause, which can contain private provider data.
The diagnostic contains field names, dispositions, identities and revisions;
title/status values and credential references are not emitted. Stamp hashes
are comparison evidence, not encryption or signed authorization.

## Validation evidence and confidence

All acceptance criteria above passed locally:

- `TestMissionPollBoundsReadsAndContext` observed exactly 1, 20 and 100 reads
  for their respective limits, `HasMore`, a deadline on every read, invalid
  limit refusals, cancellation before/during reads and an empty stable page.
- `TestMissionPollPreservesDurableStampAndCallerState` imported the stamped
  binding through the real `OperationsStore`, read it with the no-write
  inspector, then checked repeated previews, byte-identical store/input,
  unchanged directory entries and absence of content/credential canaries.
- `TestMissionPollDetectsConcurrentTitleConflictNegativeControl` passed with
  the implementation. Temporarily replacing its conflict predicate with
  `false` made this exact test fail (exit 1): both change flags were true but
  `HasConflicts:false` and title disposition `converged`. Restoring the
  predicate returned it to green. This demonstrates that an always-clear
  detector cannot satisfy the gate. No test was weakened.
- Positive controls covered unchanged, one-sided, independent-field and
  converged title/status edits; a separate status conflict control retained
  local distinctions that the open/closed projection cannot represent.
- Refusal controls covered missing baseline, baseline acceptance mismatch,
  Account/Profile/repository/Issue/source drift, future or malformed stamps,
  mapping drift, duplicate ownership across accounts, PRs, incomplete
  responses and private transport-error canaries. Deferred authored fields
  remained explicit without exposing their contents.
- `go vet ./...` passed. `go test ./internal/planningsync/...` passed all four
  packages. `go test ./cmd/commandem -run '^(TestPlanning|TestGitHubPlanning)'
  -count=1` passed. The new files are gofmt-clean. These checks used injected
  client fakes and local temporary files, with no network/socket fixtures.
  A local `go build` of `./cmd/commandem` to a temporary output directory also
  passed; the built CLI was not installed or invoked.

Proven: the bounded API classifies these fixtures against durable field
evidence without writing the source, store or provider. Not claimed: live
GitHub reconciliation, automatic stamp capture, authenticated reader execution,
fresh permission checks, atomic cross-provider consistency or private-resource
certification. A preview is a diagnostic observation, not an apply approval;
it can become stale after the local snapshot or remote read.

Remaining task 5 scope: production read transport and explicit CLI/worker
integration; accepted-success baseline persistence/refresh and migration UX;
scheduled polling/webhooks, checkpoints and retry/rate-limit policy; durable
conflict recording, review/resolution and apply-time revision checks; remaining
fields, Task/checklist and Campaign reconciliation; deletion/closure/reopening
semantics and tombstones; fork/private-repository eligibility and live privacy
certification; full authenticated Account/Profile-scoped lifecycle behavior.
The existing bespoke app-wins bridge and `PullCapability` refusal remain in
place. Mission 617 task 5 as a whole remains unfinished.
