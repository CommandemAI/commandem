---
mission_id: m-59b6972f
---

# Bounded Week JSON coverage for Owner's-eye

## Trigger and source evidence

The broad render-sentinel task `t-37448c23` asks for every JSON surface the
apps read. A source inventory at `cb768075` found a concrete, smaller omission:
`CommandemWeek.fetch` in `menubar/Sources/CommandemMenuBar/WeekView.swift`
invokes exactly `week --json` and decodes its snapshot. The doctor's existing
`gatherOwnerEyeSurfaces` asked for five other JSON inputs, never Week. No Week
bytes could therefore reach its otherwise generic sentinel scorer.

This is a coverage omission, not evidence that the current Week producer emits
bad data. The proof does not invoke the owner's registry, app or Week command.

## Finite inventory and change

`internal/ownereye/coverage.go` holds the finite read-command catalog used by
the real gatherer. It preserves the original arguments and order and adds one
input, `week --json`. Returned slices are caller-owned. There is no new wire
schema, CLI flag, scorer predicate, count claim or permission grant.

| Input | Catalog selection and source relationship |
|---|---|
| status | Existing `status --json`; shared snapshot model also feeds stream. This does not certify future stream-only fields. |
| inbox | Existing `inbox --no-prs --json`; preserves the no-PR semantics used by the review-total comparison. |
| queue | Existing `queue --json`; also directly consumed by `ProgressWatch.swift` and `RunnerDialog.swift`. Receipt/grouping variants are distinct, not implicitly certified. |
| activity | Existing `activity -n 500 --json`; a bounded sample of the activity shape. `CommandemActivity.swift` chooses its own limit; project news is a distinct wire mode. |
| roadmap | Existing cross-project `roadmap --json`; project-specific and board consumers have additional selection/shape considerations, not a new completeness claim here. |
| week | Newly included exact `week --json` read used by `CommandemWeek.fetch`. Its decoded display keys include `generated_at`, candidate `project`/`title`, commitments and finished receipts. |

This inventory is deliberately finite. Known additional app reads include
Research's `experiment --list --json --manifest <selected manifest>` in
`ExperimentsView.swift`, project-scoped agents and workbench lists, health and
session-graph variants. They are not added by substituting a different default
selector or by assuming one shape covers all variants. No universal endpoint
coverage or mounted bell/sidebar parity follows from this addition.

## Criteria, delivery and actual negative control

The existing-API fixture runs the production gatherer, which self-executes the
test binary with its real command arguments. A test-only child branch is armed
by a private marker and exact known argv; it emits pinned synthetic response
bytes and writes command-identity witnesses inside the fixture directory. It
does not invoke any real data verb. The parent then calls the existing raw-JSON
scorer and count-claim builder. No proposed catalog API is needed to compile or
execute the baseline.

Criteria were written before execution under the private
`cm-owners-eye-coverage-20261020` packet. The exact eight baseline test identities
produced two healthy passes and six failures in 104.022 seconds: five intended
missing-Week leaves plus their parent, with no skips or invalid instrument.
Original five-command witnesses and healthy scorer findings passed. A separate
existing status/inbox review-count mismatch produced its exact named failure,
proving that aggregate FAIL alone is not evidence that Week was inspected.
All five Week controls failed because the actual gatherer never requested the
app-consumed endpoint: healthy Week, seeded zero `generated_at`, blank candidate
title, malformed JSON, and a named nonzero gather failure. The raw JSONL hash is
`a2178fe7e7d64fc3579f50fc199503c6f7faa9d36d4c2b8efb2ead9dc2dbe501`.

The matching criteria preserve those assertions: exact Week delivery; healthy
Week PASS; actual seeded field paths in failure findings; malformed JSON refused;
failed gather retained as a named, coherently rolled-up warning; and unchanged
healthy original five inputs and independent count opposite. Child startup,
unexpected argv, missing old-input witnesses, timeout or forced termination is
an invalid instrument, not a passing refusal. Matching and affected qualification
are separate receipts; this baseline record does not claim their outcomes.

## Focused matching and affected qualification

The unchanged eight-identity fixture passed after the catalog/gather change in
59.148 seconds, with no failures, skips or invalid instrument. Its raw JSONL
hash is `0e42cfaa4972356de31f3f46038e0fef0857ed83fca85d0b3a5e3d70c49560ee`.
The original discriminator source remained byte-identical. A redundant literal
catalog table in the new unit test was then removed: the retained catalog test
checks fresh slices against a deep snapshot taken before caller mutation,
while the actual self-exec fixture independently checks the command protocol.
No runtime or original discriminator assertion changed.

On that final test source, affected normal and race selections passed the same
59 identities across 25 top-level tests, with no failures, skips or invalid
instrument, in 10.758 and 163.504 seconds respectively. They include the
original eight delivery cases, existing notification eligibility/unknown-flag
controls, gather-warning roll-up, review-total count consistency, trace
failure-kind presentation, and the complete pure Owner's-eye scorer/persona
package. The race run reported no race. Scoped vet passed in 26.027 seconds;
the separate private CLI build passed in 27.718 seconds. No installed binary
was changed. Each bounded phase joined its child normally, recorded its group
absent with no signals, and retained exact frozen source hashes.

These are focused source-branch results, not a full Go-suite or delivery claim.
The normal commit, whole-main adoption and exact stable-design-ID gate have
separate receipts. At the source-stage commit the bounded new child remained
pending that final-base gate; it is not one of the six original broad tasks.

## Final-base qualification

The ordinary source commit `bb7823ec` passed all six applicable hooks; the two
native hooks legitimately had no matching files. No install ran. Normal rebase
onto whole main `22598157` replayed the product unit as `995b4419`. All five
owned non-roadmap file hashes remained exact, and the roadmap equaled that
main plus only the pending new child. All 881 foreign Missions, non-Mission
keys, existing Owner's-eye tasks and comments were preserved. No native or
build-file change belongs to this unit.

The first rebase stopped while trying to replay already-integrated C0 docs.
Both doc files and the selected comment text/time were proved byte/semantic
duplicates before skipping only that duplicate commit; C1 replayed normally.
An adoption-receipt helper attempted to hash the not-yet-replayed new files
before checking that stopped rebase, so it raised FileNotFoundError. That
receipt-capture error and original Git logs are retained as an invalid
instrument event, not a product failure or an invented successful adoption.

On the rebased source, the exact nonempty
`TestNumberedDesignDocsCarryStableMissionID` selection passed its one actual
test in 57.175 seconds. Changed-dependency scoped vet and the separate private
CLI build passed in 11.532 and 6.083 seconds. The base change included Agents,
Matrix, E2E and build/native files; it was not assumed docs-only. The existing
Owner's-eye, health, brief, main, Cobra and module files had no base delta.

The outer test and explicit final vet/build used the cached Go 1.27.2 SDK.
E2E TestMain also builds an unused CLI via unqualified `go`: its recorded PATH
resolved to Homebrew's Go 1.27.1 symlink when observed. The data-only design-ID
test never invokes that CLI. This is not a claim that every nested child used
the pinned SDK. The route is disclosed, the original environment and raw
results are preserved, and no product failure is inferred from it.

These final bounded gates justify closing only child `t-047d726a`. The original
eight delivery assertions remain unchanged, and all six original broad tasks
remain open with the parent `now`. There is no full-suite, real Week-state,
installed-binary, rendered-UI, OS-notification, provider or agent-run claim.

## Limits

The existing per-child bound, concurrent gathering, warning policy and scanner
remain unchanged. No new Week digest-count relationship is invented. The source
fix gives the scorer one previously omitted input; it does not repair or certify
all producers, every app-read endpoint, atomic cross-process counts, rendered UI,
OS notifications, a model or agent run, or an installed application. All six
original broad tasks remain open and Mission `m-59b6972f` stays `now`.
