---
mission_id: m-ad137ec2
---

# Bounded Owner's Eye doctor reporter

This is a narrow slice of Agent Builder task `t-33230cfa`. It adds a
discoverable, instantiable declaration; it does not complete the team-personas
task or authorize an auditor run.

The preserved Mission 801 draft, `docs/owners-eye-persona.toml`, deliberately
was not embedded. Its SHA-256 remains
`cb10f26056f8bc637d7630552d0a6e4508f9806372c3c58da4dbe5099ad9e079`.
That draft calls for live desktop snapshots and filing an artifact while
declaring plan mode without write tools. Promoting it unchanged would conceal
those readiness questions. The separate `owners-eye` team draft also has a
broader edit/bash/write policy; this unit does not merge either policy into a
new permission grant.

The new `owners-eye-doctor` declaration keeps plan mode and the fleet policy
floor. Its only declared capability is scoped to
`commandem doctor --owner-eye --json`. It emits a JSON report on stdout, has no
artifact-file or scheduling property, and forbids fixes, desktop capture and
other commands. The existing create consumer already stamps template name and
version provenance; no new create or permission logic was needed. The model
and engine declarations come from the existing research draft, without a claim
that the model is currently available.

## Evidence and discrimination

Criteria were frozen before the sample under the private
`cm-owners-eye-template-prereg-20261018/implementation` evidence root.
On base `467cba2e823691d2488172f7ae42925268293632`, test-only real CLI
consumers failed in two intended ways: the list lacked the new slug, and
create refused the unknown template. The existing Blank template both listed
and created successfully in the same synthetic environment; the refused new
instance left neither a portable definition nor a Claude target. This was a
missing optional addition, not a regression against a previously promised
contract.

The first baseline also contained an author fixture error:
`COMMANDEM_PLUGIN=synthetic` did not arm the existing exact `=1` guard. That
run is retained. The corrected baseline used `COMMANDEM_PLUGIN=1` and ended
with exactly the two intended consumer failures; both agent/plugin refusal
controls passed. Its raw JSONL SHA-256 is
`70c3f7f327ea93446b252760f789c200c1f1b48a382235809adb25aeca11a939`.

The first matching focused run passed all 46 test/subtest nodes, with no skips,
in 16.722 seconds. It covered actual list/create, declared policy and template
provenance, emitted Claude plan/tools, unknown-template and duplicate-instance
refusals, the closed all-template inventory, and existing self-gates. The
direct checker tests were then tightened to launch Python as the owned child,
so a cancellation cannot kill only a wrapper shell while leaving that checker
behind. A race-focused run passed before the final omission calibration.

The outcome gate has an explicit opposite: a coherent doctor report containing
FAIL is valid evidence and passes; a PASS headline hiding a failing check is
invalid and fails. A healthy report with all three check families and no
findings also passes. The actual `gatecontract.Preflight` evaluator runs the
negative/positive pair, including from the closed every-template gate table.
Temporarily making the checker accept all input made the discriminating test
fail: the real evaluator observed **negative=green, positive=green**. That
1.502-second control changed only the owned checker, then restored its exact
preimage (`1752fe2750d8cafc2341b2a0ae7f53e4a73ee9acbbb0012cc4812f5d4b10c36f`).
After restoring that exact checker, final matching passed all 46 nodes
(42 leaves and 4 parents), with no skips, in 12.095 seconds; the same focused
selection under `-race` passed all 46 nodes in 11.487 seconds. No full-suite
run is claimed. Boundary tests launch Python directly; the E2E harness builds
its usual separate CLI, so its `-race` selection does not imply that CLI was
also built with race instrumentation.

The checker requires nonzero RFC3339 generation time and coherent check/report
roll-up and exit status. A no-follow, nonblocking, regular-file byte-bounded
reader rejects a final-component symlink, FIFO, directory and oversized
input. This is **not ancestor containment**, immutable-file capture, or a
wall-clock performance guarantee. Special-file reader tests invoke the same
checker directly, rather than feeding a FIFO to the evaluator's own fixture
hashing. A timeout/start failure is an invalid test instrument, not a passing
refusal. The existing shell/Python gate path requires POSIX no-follow and
nonblocking primitives and refuses if unavailable.

## What this does and does not qualify

`OwnerEyeDoctorGateScript` shares the embedded checker with the cross-package
all-template tests. It does not provision a reviewed gate contract into an
adopter's `.commandem/gates`, persist stdout, or grant that caller a write.
An explicitly authorized caller must capture stdout and supply a separately
reviewed contract before claiming operational gate readiness.

This gate checks current report shape and internal consistency. It cannot
prove that the doctor ran, compare the report with the real registry, detect
an internally consistent fabricated report, or certify rendered UI. Those
remain separate delivery/sample questions. In particular, source inspection
found that the current doctor appends gather warnings after its sentinel
check is rolled up; an actual partial gather may therefore produce internally
inconsistent evidence that this gate refuses. This unit does not reproduce or
repair that doctor boundary, which has its own private preregistration.

The scoped tool declaration is not independent proof of runtime sandbox
enforcement. No agent, doctor, desktop snapshot, provider or paid call was run
to qualify this addition. Focused Go tests used synthetic projects, private
HOME/TMP/cache, offline dependencies, jobs 2 and nice 15. No full-suite,
installed-app, scheduling, broader persona or team-status claim follows.


## 2026-10-20 accepted descendant note

The original gather-warning limitation above records the source inspected
when this template was qualified. Accepted descendant `7a5e4eb6` now rolls
appended doctor gather warnings into the sentinel check status and summary;
its causal qualification remains in Mission `m-59b6972f` child `t-7e029f20`.
The earlier limitation and negative controls are retained as history, rather
than evidence that the current descendant still has that known defect.

This note reviews accepted ancestry/source at
`cb7680756d6e8f64c6f8259a883efc43f147408f`; it runs no new doctor, model or tests.
The narrow embedded template (`e6831881`) is distinct from the preserved broad
Owner's Eye draft. Its stdout-only declaration and report-shape gate still do
not prove delivery, a real registry match, agent/model availability, scheduling,
artifact capture or rendered-UI correctness. All six broad Owner's-eye tasks
remain open and their parent stays `now`. See the accepted-capability
reconciliation in [Owner's-eye checks](owners-eye.md).
