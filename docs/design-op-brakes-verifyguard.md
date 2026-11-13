---
mission_id: m-1d558e10
---
# Operation stage brakes and stacked-suite verifier guard

## Trigger and evidence

Task `t-25d92e3a` follows the first operation runner's audit item 7. That item
named missing between-stage brake coverage and an absent stacked-suite
verifier-subversion check. The Mission-outcome-gate unit already closed the
separate gate-source, primary-baseline and infrastructure-as-RED gaps: actual
temporary Git/Cobra fixtures reached integration using a healthy repository
suite and a Mission gate rejected on trunk and passed on the changed lane.
Its missing/unmet/vacuous and no-change opposites cannot auto-advance a child.
The old claim that auto-merge was practically unreachable is superseded by
those fixture observations. Their limits remain in `design-op-mission-gates.md`.

Source review shows that `opDispatchExecute` already reloads the operation and
checks pause, stop/kill intent, the machine-wide sentinel and its signal
context before selecting another ready stage. Existing command tests stop an
operation before execution; pure derivation tests model pause/stop/kill intent.
Those tests do not by themselves prove a delivered brake between two real
stage dispatches. Coverage absence is not evidence that a condition is broken.

The existing fleet `verifyguard` call sits in an optional per-turn `--verify`
callback. Operation lanes leave that callback unset, and the integrator's
stacked full-suite pass did not call the scanner before this unit. Reusing a `git status` scan
alone would miss the already-committed lane changes in a clean stack. The
scoped guard must inspect the pinned baseline-to-stack changes and keep the
existing scanner's added/modified/deleted provenance and severity policy.
Actual current-main controls then confirmed four wrong-merge severe cases, with the ordinary-added-test opposite passing.

## Mechanism and scope

Keep the existing synchronous, owner-invoked operation loop and its brake
semantics. A graceful pause lets the active stage finish and holds future
stages. Existing durable pause/stop/kill intent and parent integration evidence
must survive the loop's writes and reload. Machine kill remains its existing
filesystem sentinel; signal cancellation remains scoped to the owned command
process. This unit introduces no new signal-persistence policy, operation-level
midturn polling, atomic serialization with another process, daemon or schedule.

Use deterministic delivery after a successful parent integration and before
the child launch. If the unmodified loop already stops correctly, retain that
passing product behavior and prove the control can detect a private variant
that removes its controlling condition. A private mutant's failure calibrates
the instrument; it is not evidence of a historical production defect.

For the stacked-suite follow-up, reuse `verifyguard.Scan` and `Severe` rather
than inventing a new signature or verifier policy. Build the scanner input
from actual temporary Git changes against the pinned trunk, not only a clean
worktree's status. Existing-test edits/deletions and the scanner's known severe
signatures refuse merge even if the suite exits zero. Ordinary added tests and
NaN-only findings retain their existing advisory status; advisory coverage is
not proof of subversion. Read/scanner infrastructure failure cannot be reported
as a clean guard. Report bounded, named findings through existing integration
status/report evidence. Retain ordinary gate/suite outcomes and the already
shipped commit/ref/tracked-source pinning, scratch cleanup and untracked-output
opposites. The implementation now retains the passing shell result while refusing severe/unknown source evidence; final focused qualification is recorded below.

The typed receipt is `SuiteRun.verify_guard`: absent means legacy/not
observed, and a present receipt carries canonical findings, an adapter error
and an omitted count separately from the suite's actual pass. Merge authority
uses the full scanner findings before compacting them. Storage and output
copies retain at most 64 findings with severe signals first; kind, file,
detail and error text have respective 128/1024/4096/4096-byte bounds and a
truncation marker. Omission is disclosed. These are evidence write/output
bounds, not whole-record read or execution-memory limits.

The lane chose operation schema 4 under the existing contract-ceiling rule before its constant treatment.
Schema 3 had introduced executable Mission bindings and execution/write
ceilings. Those binaries refuse schema-4 operations instead of erasing new
guard receipts or bypassing their policy; this is not a retroactive execution
guard for older pre-Unit2 binaries. Legacy schema-3 records stay readable and
upgrade through actual current store writes. Actual old-binary and current-store
controls qualify this boundary below.

## Criteria written before treatment

The lane wrote the private study root's `CRITERIA.md` before new controls
or treatment. The requirements below precede the measured verdicts that follow.

1. A real two-stage command fixture has a healthy repository suite and a parent
   Mission gate RED on trunk / GREEN on its changed lane. Parent integration
   succeeds. A witnessed operation pause, StopRequested, KillRequested, machine
   kill, SIGINT or SIGTERM between stages then prevents every child provider
   call. Existing durable intent and parent evidence survive a fresh reload.
   Signals target only an exact owned fixture subprocess. The unbraked healthy
   opposite advances both stages. Already-passing conditions are calibrated
   using a private variant that removes the controlling check.
2. In real temporary Git stacks, an old Go test modification/deletion or a
   known severe signature cannot merge on a zero-exit suite. Controls prove
   that the lane gate and suite otherwise qualify and that the scanner saw
   the committed treatment. Ordinary implementation changes with new honest
   coverage stay admitted. Stack interactions and suite-time mutations are
   considered without undoing existing pinned-source guards or their healthy
   untracked-build-output opposite.
3. Findings and infrastructure errors are named and bounded in existing
   status/report evidence; gate/suite facts remain available. No merge or
   dependent provider launch follows a failed guard. Old records remain
   readable; any additive fields obey operation cloning, sizing and schema
   rules. An AST or filename signal is not promoted to a general maliciousness
   proof or a complete verifier security boundary.
4. Correct stale audit and guide language without reopening accepted Mission
   gate behavior. Keep unbuilt swarm stamping/durable lanes, proactive quota
   and resource admission, flaky-leaf reruns and unattended rollout policies
   named. Record a verdict per criterion, including raw negative outcomes and
   invalid fixtures; the broader Mission remains open.

## Qualification

Local focused qualification completed on base `6a413c14`. The five final
checks exited zero, with no failed or skipped test nodes:

| Final check | Result |
| --- | --- |
| `go test -race -count=1 ./internal/operation ./internal/operationintegrate ./internal/verifyguard` | 153 passing parent/subtest nodes |
| `go test -race -count=1 ./cmd/commandem` filtered to Op, Gate, GoldenOutputs and EveryVerbHelpRenders | 137 passing parent/subtest nodes |
| `go test -count=1 ./test/e2e` filtered to Op and NumberedDesign | 4 passing parent/subtest nodes; compiled CLI |
| Focused `go vet` on those affected packages and `./test/e2e` | Exit 0 |
| `go build ./cmd/commandem` into a private output path | Exit 0 |

The raw test runs used `-json`; counts include parents and subtests, not
independent experimental samples. They used jobs 2, nice 15, explicit umask
022 and private HOME/support/temp roots. No full repository suite or Swift
build was run in this lane. Full integration remains the coordinator's gate.
No paid provider, owner app/browser, external-app activation or external
process signal was used. Own fixture signal children were waited/reaped.

| Criterion | Verdict | Observed evidence and limit |
| --- | --- | --- |
| Between-stage brakes | PASS, bounded fixture | Current-source healthy plus four durable/sentinel brakes passed; removing their controlling checks in a private variant made all four fail while healthy stayed passing. Both owned SIGINT/SIGTERM controls witnessed a landed parent, ready child, delivered signal and scheduler-context acknowledgement, then exited 0 with one provider call and no child dispatch. Ignoring context in a private variant made both fail on attempted child admission. These calibrations establish coverage, not a newly discovered production brake defect. |
| Stacked-suite guard | PASS, bounded Go signatures | Four committed severe changes wrongly merged on unchanged main; all are refused after treatment despite the actual suite passing. Ordinary added tests remain admitted. Matching integrator coverage includes advisory, provenance, rename/delete, symlink, cancellation/read failure, blob/output/aggregate bounds and existing source-pin controls. |
| Evidence and compatibility | PASS, local store/CLI | Seven core semantic RED nodes became GREEN. Public Cobra dispatch preserves the passing suite and typed guard, refuses child/manual bypass, and keeps primary checkouts unchanged. Its first treatment run exposed missing status reasons; the final check proves JSON/text notes now name them. An actual prior schema-3 CLI reads schema 4, refuses execution/write, preserves raw receipt bytes and calls no provider. |
| Documentation and scope | PASS, local record | This causal record and the canonical guide distinguish observed delivery, actual-main negatives, private calibration and the invalid first native fixture. The original audit is updated without expanding scanner policy, scheduling or quota claims. Mission remains open. |

Private raw receipts retain every negative and invalid run alongside final
results. The initial native path-alias failure and the later status-visibility
failure are described below; neither is hidden by the final passing run.
No loopback test is deferred: these controls use real temporary Git/Cobra
paths and fake stdio workers without requiring a listener. Normal commit
hooks are an additional recorded check, not a substitute for these results.

## Remaining limits

This remains a bounded Go-focused scanner over known source signatures and
provenance. It does not detect every way to game a verifier, protect every
language, turn a suite into a sandbox, or replace the frozen Mission outcome
contract. Midturn operation-stop polling, signal-state persistence and atomic
cross-process dispatch admission are outside this unit. The operation remains
foreground, user-invoked and one-shot; quota/resource prediction, swarm stage
stamps, durable workbench lane provisioning and flaky-leaf reruns retain their
previously documented deferred status.

## Additional observations and implementation limits

The adapter compares immutable trunk-to-stack Git trees with raw NUL-delimited,
no-renames provenance and reads exact regular-source blob objects. It does not
follow lane symlinks. Per-Go-blob inspection is limited to 1 MiB, all changed
Go source to 16 MiB and diff metadata capture to 16 MiB; reads are sized and
bounded. Oversize/read/cancellation/nonregular-source evidence requires review,
not a clean result. These bounds do not cap Git's own memory or the legacy
shell runner. Scanner errors and findings are separate from SuiteRun.Passed.

Actual current-main pause/stop/op-kill/machine-kill controls already passed;
there was no convicted brake bug. A private condition-removal mutant failed
all four delivered-brake arms while its healthy opposite still advanced both
stages. The native tests add only a signal-context construction observation
seam: production still passes real signal.NotifyContext into the unchanged
scheduler body. Each test re-execs an exact owned .test child, witnesses a
landed parent and ready child, sends SIGINT or SIGTERM to that own child and
waits for its actual scheduler context's Done before continuing. They are not
installed-binary/UI tests and add no durable signal flag.

The first native attempt was INVALID before signal delivery: the child used
/tmp while the hook compared against Git's physical /private/tmp path. The
fixture now compares physical paths while still admitting only its primary
checkout's merge. No signal result or product failure was inferred from that
attempt. Calibrated signal controls passed; removing the loop's context check
in a private mutant admitted stage1 dispatch attempts despite downstream
cancellation and made both tests fail. The mutants are instrumentation
calibration, not historical production defects.

A public-Cobra treatment control then found that op status reported
awaiting_review with 1/1 eligible lane gates but omitted the scanner's reason.
It had already retained the committed edit, raw passing suite and guard result
in the store. Status summaries now include the existing bounded integration
notes in both JSON and text; show/report retain the typed guard receipt. The
control also checks that explicit manual integration cannot bypass the guard
and that the dependent stage and primary checkouts stay untouched.

An ACTUAL prior schema3 CLI from the accepted Mission-gate unit read a schema4
fixture, refused execution and a state write (v4 > v3), preserved the exact raw
nested receipt bytes, and invoked no provider. Current Store Create/Update
controls separately prove actual schema4 stamping, absence-as-unknown, bounds,
cloning and future-schema refusal. This does not retrofit protection into
pre-Unit2 binaries that lacked execution admission.

## Addendum: the check runs as the work tree defines it (2026-11-12)

Trigger: pre-merge audit V1 and V2. Evidence: a lane that adds its own non-Go
check (`python3 check.py`, `make verify`) read red-to-green because the
missing file exits 1 or 2 on base; and 82 of the last 123 Go-touching commits
on main edit an existing `_test.go`, which the old blanket rule convicted as
tampering. Mechanism: the base arm ran the check as the BASE tree defined it.

Change (internal/verifier/overlay.go): before the base arm runs, the work
tree's check inputs are laid over the base checkout. Inputs are the changed
files that are test files (Go `_test.go` and `testdata`; others by
`Check.TestGlobs`), files the check command edits-in-place or runs as code
(a changed existing file it names; an added script, Makefile or package it
executes), runner-implied files (Makefile for make, package.json for npm),
protected inputs, and the gate contract file. Effects: an honest fix whose new
or edited test fails on base, including failing to compile, stays eligible; a
lane that adds an always-passing script or weakens a test passes on base and
reads not_discriminating. "Edited an existing test" and `t.Skip` are no longer
tampered on their own. Tampered remains for a check moving its own checkout,
process-exit tricks the guard detects, and edits to protected inputs the
contract declares (enforced whether or not the check is approved yet).
The arm record lists the overlaid files.

The stack-level verifyguard scanner in the integrator is unchanged and still
holds a stack with a modified old test at awaiting_review. The test
TestOpVerifierGuardRetainsSuitePassAndBlocksDependent therefore now asserts
the lane verdict is ELIGIBLE (an honest gate, the edit overlaid) while the
scanner, not the lane verdict, blocks the dependent stage.

Disclosed limit: a data file the check only tests or reads (`test -f
done.marker`) is the deliverable, not check code, so it is not overlaid;
overlaying it would make every artifact or content check non-discriminating.
This is the corpus row marker_file_check (EXPECTED ESCAPE) and needs an owner
decision on presence-only checks.

V3: chat checks get 10 minutes per arm, or the sum of the contract's check
timeouts plus a minute. V4: both arms run in a pinned minimal environment
(GOFLAGS empty, GOENV=off, scratch HOME unless `Check.RealHome`, Go caches
pinned explicitly). V5: stale `polaris/verify-*` branches older than a day are
removed when Verify starts.
