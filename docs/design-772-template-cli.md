---
mission_id: m-7aaf3a41
---

# S8a: explicit template management and a zero-spend swarm preview

## Trigger, evidence, and boundary

Mission 772's S8 library is shipped, but at source `74ab4d22` the public
`swarmActions` table contains neither `template` nor `run`, despite Cobra's
help advertising both. A private build of that exact source exited 0; real
`swarm template ls --json` and `swarm run owned-missing --json` each exited 2
with an unknown-action error, empty stdout, and an unchanged synthetic home.
This is evidence of feature absence, not a semantic regression.

The initial bounded task is `t-0896f405`; exact-source capture is the separate
follow-up `t-9be6304a`. Broad S8 `t-dddc04b3` remains open. S8a
adds four files only: the CLI action unit, its focused tests, real-binary
focused tests, and this document. It does not change dispatch, detach,
Cobra flags, the existing store/parser/renderer, agent policy, or receipts.
The root lane owns roadmap and generated reference updates.

Existing `swarmtemplate.Store.Load/History/List` intentionally quarantine
malformed template versions. Reusing those operations in a preview would
write on an error path. The prerequisite additive read-only store APIs keep
that historical behavior intact while offering a separate non-mutating
contract. Run/show call the read-only loader directly; a list summary's
latest *usable* revision is never a fallback for an invalid latest version.

A second source audit found that workspace selection called through
`selectExecProjectsList` reaches a workspace reader that quarantines corrupt
`workspaces.json`. Tag/group preview uses the separately reviewed additive
read-only workspace prerequisite (root commit `6f0a6c0a`). No copied workspace parser, silent scope
bypass, or forced-all fallback is acceptable. A corrupt workspace must yield
a named error while preserving the original file and private tree exactly.

## Public behavior

`swarm template ls`, `show NAME [--version N]`, and `history NAME` inspect the
store without creating, renaming, deleting, or repairing files. List/history
retain usable revisions and identify unreadable revisions separately. Run
and show select the highest active numbered version when version is zero;
an unsupported latest version causes an error, not an older successful plan.
An absent store remains absent.

`swarm template save NAME --file F` reads only an explicitly selected regular
file, with `MaxFileBytes+1` limiting before parse/allocation. It validates the
source name, preserves the exact admitted bytes, and uses the shipped
immutable `Store.Save` publication. No stdin or device/FIFO source is
implicit. `swarm template rm NAME --yes` uses the shipped remove operation
and affects only that named template. Save/remove refuse under either
`COMMANDEM_AGENT_RUN=1` or `COMMANDEM_PLUGIN=1`; inspection remains allowed.
These environment markers are best-effort boundaries, not a security sandbox.

`swarm run NAME [--version N] [--param k=v ...]` produces a preview only.
Parameter values split at the first equals, preserve empty/later-equals and
opaque quotes/newlines, and pass through the shipped typed renderer.
Duplicate/undeclared/unresolved parameters refuse. A destination is an exact
case-insensitive unique registry match: unknown or ambiguous names refuse
the whole preview, never a silently reduced roster. Explicit workers retain
order and duplicate projects. Shared recipes receive each destination's
project/cwd through `TaskForReadOnly`; explicit workers use `WorkerTaskReadOnly`. No target
fallback selects all projects.

The preview JSON has one named `swarm_plan` object: source
`{name, version, revision}`, declared description/parameters/caps/routing and
Loadout provenance, and ordered worker project/task/declared routing/verify.
Each worker says `routing_status: "unvalidated"`; the plan says
`execution_available: false`. Declared zero caps remain zero, not a promise
of hard enforcement. No role/account/provider readiness, cost, permission,
health, or actual execution is inferred. Show intentionally exposes the
selected authored template, never unselected settings or environment data.

Other named envelopes are `templates`, `template`, `template_history`,
`template_saved`, and `template_removed`. Empty arrays are non-null. Errors
leave stdout clean and use a `commandem:` stderr prefix with nonzero status.
The action validates arity and explicitly changed flags, including irrelevant
shared flags. A default `n=20` is not an explicit count request.

Explicit `--execute` or `--detach` (even explicitly false) and `decompose=true`
remain refused as deferred boundaries. Launch flags refuse before source
lookup; decomposition necessarily refuses after typed parse. The initial S8a
unit deferred `save --from` because the existing swarm resolver can quarantine
malformed records. The separate capture follow-up below uses the reviewed
exact-ID read-only reader. The handlers invoke no provider/model, health/check,
queue/swarm/receipt writer, worktree, or board post. This is a handler boundary; ordinary CLI
startup behavior has the separate qualification limit below.

## Criteria frozen before implementation

The private original preregistration is `S8A_CRITERIA.md`, SHA256
`81c2b83ceae637f6cd346e2d71530af924fbd64fb619a479969097a40a641447`.
Its explicit-project and management criteria are approved. The corrupt
workspace criterion above is an additive root-requested amendment; tag/group
implementation uses that reviewed prerequisite and the public error controls.

1. Real public preview, both text and JSON, preserves synthetic support and
   project tree membership, bytes, modes, and mtimes for valid, pinned,
   malformed, future, and absent sources. Reading/access times are not claimed
   unchanged. An existing `.corrupt` file and older healthy revision survive.
2. A deliberately unsound new-feature variant delegates the preview loader
   to legacy `Load`. The malformed-file assertion must fail on the actual
   rename while a healthy preview passes. Restoring the read-only loader must
   make the identical test green. This convicts the instrument, not a shipped
   public defect.
3. A mutation-guard omission variant must actually publish/remove an owned
   template under unattended/plugin markers and fail the public assertion;
   normal explicit owner save/remove stay healthy. Restore the guard, rerun
   the identical controls, and retain both receipts.
4. Exact JSON delivery covers source revision, shared text, a local recipe,
   destination cwd, ordered duplicate-project workers, distinct declared
   routing/verify/Loadout, and an opaque hyphenated recipe parameter. No
   dispatched record is invented; execution pin/detach remains S8b.
5. Strict targets, parameters, arity and flag-action combinations refuse
   without partial plan, write, or fake provider/check invocation. Future or
   malformed workspace selection also refuses without quarantine.
6. Save is bounded, regular-file-only, name-consistent, and immutable over
   v1/v2. Explicit remove preserves another template. Invalid/oversized/source
   mismatch/missing confirmation/self-call paths preserve the private tree.
7. Real-binary end-to-end tests prove action registration, parsing, envelopes,
   exits and the above effects, with fake provider/check canaries remaining
   uninvoked. All fixtures and homes are synthetic.

Focused normal/race package, command, real-binary E2E, documentation/flag/help,
vet, and private build results are recorded separately. They do not stand for
an unfiltered full suite, real provider delivery, native UI, installation,
activation, or an owner-data incident. No real provider or paid call belongs
to this unit.

## Additional task-delivery mechanism and amended criterion

Source review found a second boundary in the shipped library: `Render`
substitutes parameters into inline/shared text and worker text, then the legacy
`TaskFor`/`WorkerTask` renderer processes that text again. An inserted reserved
placeholder such as `{{project}}` is therefore expanded on the second pass.
The same path can turn an inserted `{{status}}` into a Git invocation.
The recipe/custom-parameter path has a different single-pass behavior.

The first public instrument actually observed both inline/worker values
`{{project}}=tail` becoming `Alpha=tail`, plus four direct/inserted Git-token
arms invoking an OWNED fake Git helper. Its healthy recipe opaque parameter
remained literal. That initial test expected inserted Git-looking parameters
to refuse. Root then approved the more precise requirement: raw active Git
SOURCE tokens refuse, while custom parameter values remain opaque and are
admitted literally. The initial expectation is retained as historical evidence,
not misreported as the identical final assertion.

The amended, frozen public control was run before the library treatment: nine
bad leaf outcomes (two second-pass expansions, five raw Git-source variants,
two inserted-parameter fake-Git effects), two parent failures, and one healthy
recipe-parameter pass. Only fake Git ran in synthetic project directories;
there was no real Git context, provider call, or owner-tree observation.

The separately reviewed additive `TaskForReadOnly`/`WorkerTaskReadOnly`
prerequisite (`2d6bb732`) supplies an original-source single-pass path and
rejects active Git source tokens without changing legacy helper behavior. C's CLI must use
that seam; it does not copy the renderer, rewrite the library, or broadly
refuse all Git-looking parameter values. The exact amended public control then passed all 12 nodes, preserving literal
inline/worker custom values and refusing active source Git tokens before the
owned helper. Reconstructing the amended negative test file by removing only
later appended healthy parameter assertions reproduces its original SHA-256
exactly; the selected amended assertions were not weakened.

Other public controls have reached a partial matching checkpoint: 80 PASS,
zero failures/skips for read-only errors, mutation guards, exact targets,
flags, immutable selected revision and workspace selection. The intentional
legacy-loader instrument first failed exactly the two malformed text/JSON
leaves on actual quarantine; the intentional mutation-guard omission first
failed four unattended/plugin leaves on actual v2 publication or v1 removal.
Their unmodified healthy opposites passed. This partial checkpoint is not
whole-unit acceptance.

## Static group selection amendment and final focused result

A final source review found that the old shared tag/group selector uses a
group's explicit Members even when its Filter is nonempty, while the typed
Group contract says smart-filter membership ignores Members. The old lookup
also chooses the first case-insensitive group name. S8a now loads typed group
definitions once, requires exactly one EqualFold name, refuses **any** nonempty
Filter with a named unsupported-smart-group error, and derives static member
and tag membership from the admitted snapshot before the read-only workspace
intersection. It adds no parser, facts/health evaluation or global group fix.
Registry/workspace reads are not a concurrent multi-store transaction.

Criteria were amended before the new test ran. On the pre-amendment CLI,
smart-filter stale Members, a whitespace-only nonempty Filter, and duplicate
case-fold group names each actually produced a successful false plan and
failed their assertion; the unique static group remained healthy. The same
five-node control passed after the narrow new-file selector treatment. The
prior 137-library / 196-command / 11-E2E checkpoints are retained as historical
pre-amendment results rather than restamped as final.

Final source-frozen qualification is:

- 108 new command test nodes pass. The broader affected command/flag/help/docs
  filter passes 201 nodes normally and the same 201 under race; these counts
  overlap and are not added together.
- 15 real-binary E2E nodes pass, including static/smart/duplicate group
  opposites, named envelopes, exact selected source revision, save/remove,
  preview and no-effect refusal paths.
- The complete affected template/workspace packages passed 137 nodes normally
  and the same 137 under race. Their qualified dependency bytes did not change
  during the later CLI-only group amendment, so that unchanged package-only
  run was not repeated.
- Scoped vet and private binary build exit zero. Every final phase has zero
  skips/failures, unchanged 13 source/dependency pins, joined owned controllers,
  absent owned process groups and no emergency signals.

The no-write result is bounded to the new handler/store projection and the
specific private fixtures. Command tests enter the real Cobra tree without
`main` startup; binary tests use explicitly hermetic, fresh support roots
(`COMMANDEM_NO_DOTENV=1`, `COMMANDEM_NO_ROADMAP_AUTOSYNC=1`). They do not prove
that ordinary startup preference/log/dotenv or abandoned-incognito recovery
paths leave an arbitrary preexisting owner support tree untouched. A separate
root source audit/control is pending; no command-global read-only guarantee
is claimed here.

These are focused qualification results, not an unfiltered full suite or a
real provider, account, native UI, installation or execution result. Normal
commit/integration receipts are separate final gates. All earlier negative
and intermediate successful receipts remain preserved with their actual
source/criterion distinctions.

## Stop conditions and remaining work

A read-only API write, implicit project superset, invalid-latest fallback,
collapsed duplicate worker, unsupported execution success, or inability to
observe the semantic negative stops qualification rather than widening
scope. Source differences outside the four paths require separate review.

S8b must separately qualify reviewed role/account binding, per-worker caps
and verifier delivery, a pinned template ref before dispatch/detach, privacy
and health gates, confirmation, queue-before-spawn, brakes, and receipts over
the existing launch engine. S10 merge and Agent Builder T2 bug-hunter remain
dependent work. Neither is implemented or claimed by this preview.


## Exact-source capture follow-up (t-9be6304a)

The approved criteria were frozen before implementation as
`FROM_CRITERIA_FROZEN.md`, SHA256
`da9ca3723e84478899cf07f4b3a20c35e2d6cefc2e76dce3bf73d3dedb9c9ee9`.
Source review then amended only destination-name ordering, before controls,
in `FROM_NAME_ORDER_AMENDMENT.md`, SHA256
`d2567fcb19847b2935c25284d2bd9d408841f30303bd08443ee56f9d86e97be1`.
No duplicated validator or synthetic parsing envelope was added: arity,
source exclusivity, changed flags and owner markers precede observation;
the shipped converter validates the destination name after the bounded
selected read, before any publication. An invalid destination may therefore
observe the selected record; it creates no template version.

`swarm template save NAME --from FULL_ID` is an explicit owner publication.
It requires exactly one nonempty `--file` or `--from` source. The handler
uses `swarm.Store.LoadReadOnly` once: exact full ID, selected regular file,
16 MiB bounded observation, no name/prefix resolution, scan, quarantine,
repair, source mutation or observation of unselected records. Invalid IDs
refuse before source IO. Selected identity errors remain named and
content-free. Schema 0 and the current schema 1 are supported only with the
required known roster shape; negative and future schemas refuse before
conversion or `Save`. Unknown additive fields under a known schema remain
unchanged in the original record, but are not a round-trip promise.

All source rows, including removed rows, count toward the 256-worker input
bound and must have a known pending/launched/removed state. Removed rows are
omitted. Surviving rows require nonblank project/task and at most 8 KiB per
task; at least one must survive. Duplicate projects, order, exact authored
task strings, role/agent/model/effort/account/verify, current caps and swarm
verify are preserved in the reusable projection. Surface must be empty
(legacy local) or exactly `local`; other surfaces refuse. Per-worker Loadout
is not representable by the current template worker wire, so a nonempty
surviving label refuses rather than being silently lost. Unsupported fields
on a removed row do not enter the projection.

Conversion uses the shipped `FromSwarm`, then immutable `Store.Save`. The
existing 64 KiB final TOML bound and parser refusals remain in force. The
saved first-line comment identifies the selected full ID; `template_saved`
reports the immutable version and actual-byte revision. Existing v1 remains
exact when v2 is published. No project/health/account lookup, Git context,
model/provider call or live-run control is performed. Unattended/plugin
markers refuse before observing the source. These markers remain a
best-effort owner-action boundary, not a sandbox.

This is a declared template projection for owner editing. Runtime state,
worker IDs, run/branch/outcome, launcher identity, events/timestamps,
source goal/synthesis, old template/plan pointers and AuthorizedCaps are
intentionally excluded. Current caps are a declaration, not transferred
launch authorization. Tasks retain authored placeholders without escaping
or interpolation; a later template renderer may interpret them. Saving is
not a promise of literal future delivery, replay/resume, execution readiness,
or budget enforcement. Existing preview raw-Git refusal remains independent.

### Actual discriminating evidence

The current-main binary first refused `--from` as unsupported with empty
stdout and exact private tree. That is FEATURE_ABSENCE, not a defect RED.
New-feature overlay controls then exposed the unsafe alternatives before
production treatment:

- Legacy resolver: selected malformed and oversized records were actually
  quarantined; mismatched internal ID, partial ID and name references
  actually published templates. Healthy exact-ID schema-0/1 captures passed.
  Missing/nonregular cases also failed named-error assertions, which are
  vocabulary differences and are not extra mutation convictions.
- Omitted schema admission: negative and future schema records actually
  published templates. Both known-schema healthy captures passed.
- Omitted roster admission: nonlocal surface, per-worker Loadout, unknown
  state, missing state, and a total roster above 256 with removed rows each
  actually published. The converter already refused oversized/blank task,
  blank project and encoded output overflow. Empty/all-removed rosters
  already refused too; only their error-reason assertions differed. Those
  are conserved refusals, not newly convicted publication defects.
- Omitted owner guard: both agent and plugin markers actually published;
  the malformed-reference opposite also demonstrated ordering. Healthy
  owner captures and source/flag refusals remained distinct.

Restoring exact-ID observation and the approved guards made the matching
new public control set pass: 39 test nodes, zero failures/skips. These
include exact field delivery, immutable versions, unselected corrupt
record preservation, 8 KiB task and 256-row healthy boundaries, invalid
name refusal, and clean named errors. The controls used only synthetic
private homes and owned fake provider/check canaries. Unsafe overlays,
original test/source pins, stdout/stderr, tree effects and actual process
closures remain in the private evidence ledger. Broader focused gates are
reported separately at READY; no full-suite, OS or owner-data verdict is
implied. Ordinary startup retains the qualification limit above.

## Completion verification disclosure, 2026-10-20

The foreground template launcher sets `verifyGuard: true` when calling
`runAcrossProjects` in
[`swarm_template.go`](../cmd/commandem/swarm_template.go). That flag does not
install a completion verifier by itself. The shared worker path in
[`orchestrate.go`](../cmd/commandem/orchestrate.go) creates `hooks.Verify` only
when the resolved worker `verifyCmd` is nonempty. It first executes that
verifier; after a successful result, the enabled guard can reject severe
verifier-subversion findings. With no verifier there is no such after-PASS
guard invocation.

An empty Claude verifier is currently permitted by the separate
[`validateAgentFlags`](../cmd/commandem/autopilot_agent.go) policy, and
[`preflightVerifyCommand`](../cmd/commandem/verify_preflight.go) accepts an
empty command. Thus Claude template completion can be accepted without an
explicit completion verifier. Other agents' existing verifier requirement is
a separate admission check; this disclosure does not remove or generalize it.
The worker still later calls `commitWorktreeQuiet` with the project's
`check_command` for branch grading. Absence of an explicit completion verifier
must not be described as absence of every check, and branch grading must not
be presented as the missing completion hook.

The prior `swarm --help` described foreground execution, confirmation and caps
without these verification conditions. Criteria were frozen before a new test
rendered the existing pure command constructor's real help. The unchanged
source run returned naturally in 101.724 seconds: the existing dispatch-bound
control passed, the three missing-disclosure controls failed, and their parent
failed (five identities). These were actual help-text assertions, not a
missing API, compilation failure, timeout or live ungated-worker experiment.
The raw negative is retained in `cm-swarm-template-verify-help-20261020`.

The bounded treatment adds only the truthful Long-help paragraph and this
documentation. It leaves template `verifyGuard: true`, worker dispatch,
provider admission, verifiers, branch grading and all budgets unchanged.
Requiring an explicit verifier for every template worker is **PROPOSED ONLY**:
that policy needs separate owner review and current-source runtime controls
before implementation. No such refusal is installed by this unit.

The unchanged five-identity matching fixture passed in 46.750 seconds.
The approved nine-top-level affected selection then passed the same 41 test
identities normally (6.311 seconds) and under race (83.876 seconds), with no
failures or skips and the original five identities retained. It includes
Swarm flag registration, command help/documentation, man JSON/Markdown and
golden-output checks. Scoped command-package vet passed in 11.092 seconds;
a private CLI build passed in 19.958 seconds. Recorded children were waited,
their groups were absent with no signals, and frozen source pins stayed exact.
The original help omission remains recorded; these are scoped checks, not a
full repository suite or provider-runtime qualification.

The Markdown/JSON reference emitters in `man.go` use command Short/Use/flags,
not Long; a Long-only change is not a reason to hand-edit or broadly regenerate
unrelated references. Source commit `f93772fb` passed all six applicable normal
hooks (the two native hooks had no relevant files). A standard rebase adopted
main snapshot `b1653a8a`, preserving both adjacent Mission comments and all
tested non-manifest bytes, as source head `68b7ef34`. No reset, stash, force
or foreign source repair was used.

On that clean adopted source, the exact `TestSiteReferenceCLIContract` and
`TestNumberedDesignDocsCarryStableMissionID` E2E leaves both passed, naturally
in 37.081 seconds with all 314 frozen source/document/reference pins unchanged.
The neighboring opt-in browser test was not selected. The CLI contract check
built and ran a private CLI; the review JSON remained equal, so no reference
regeneration was needed. The direct outer Go and PATH-resolved TestMain builder
were pinned to Go 1.27.2, with local toolchain selection and jobs 2. This is
source/PATH resolution evidence, not a separately sampled child-binary hash.

The final prose and roadmap closeout changes no tested Go source. Its normal
metadata hook and coordinator integration are separate receipts. No provider,
worker, live gate, native app, installation or publication was exercised.
