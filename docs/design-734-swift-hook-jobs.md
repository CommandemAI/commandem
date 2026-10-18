---
mission_id: m-a7d858c5
---

# Focused Swift hook: explicit jobs ceiling

Preparing M801's ordinary Swift source commit exposed a source-level gap in
normal pre-commit validation: the standing native policy uses bounded worker
concurrency, but the focused hook's build and test commands supplied no jobs
option. The historical hookfix2 worktree-install override addresses a different
installation topology and does not control compiler concurrency.

The actual non-DRYRUN hook now supplies literal `--jobs 2` to its four build/test
calls: focused build, focused test, explicit FULL build and explicit FULL test.
The change retains `build --build-tests`, focused stem/smoke selection, the
unfiltered FULL escape path, DRYRUN behavior and exit propagation. No jobs flag
is inserted into the installed compiler or a user's configuration. Nice remains
a caller policy; SwiftPM's worker request is not a total process, CPU or memory
ceiling and no scheduler-performance improvement was measured.

## Criteria, delivery and causal control

Criteria were frozen before execution. The new Go E2E control executes the
tracked `scripts/git-hooks/swift-test-focused.sh`, with its documented private
ROOT override and DRYRUN explicitly off. A recording `menubar/swiftpm.sh` exists
ONLY inside the owned fixture tree. It records NUL-framed argv and returns
configured statuses; it never invokes a Swift compiler or Swift tests. The real
`/usr/bin/xcrun --find swift` prerequisite is probed, with the explicit selected
DEVELOPER_DIR retained for the hook. Missing Xcode is an honest SKIP with no
argv qualification. The actual recorded runs had zero skips and delivered the
recording runner, so the real hook's skip path did not supply their result.

On the original hook, both focused and FULL invoked build and test successfully
but all four recorded calls lacked `--jobs`. Exactly four intended call leaves
and their three aggregate parents failed; five healthy failure-propagation
nodes passed. This was the actual source omission, not a fake missing compiler,
unsupported script or an inferred load failure.

The separately saved four-call patch was then applied. Matching recorded:

- focused build: `build --build-tests --jobs 2`;
- focused test: `test --jobs 2 --filter (...)`, retaining RoadmapDoneDocTests,
  RoadmapSearchTests, WireVocabTests, StreamArgumentsTests and RenderStormGuardTests;
- FULL build: `build --build-tests --jobs 2`;
- FULL test: `test --jobs 2`, without a filter.

Each jobs assertion requires exactly one explicit `--jobs 2` pair. In both
branches, a recording build failure exits nonzero before any test call; a
recording test failure exits nonzero after build and test. Actual build failures
returned1; actual test failures propagated61. These opposites remained healthy
before and after treatment.

## Actual qualification

Receipts are retained under
`/private/var/tmp/cm-findings-cli-consumer-20261018/`:

| Phase | Actual observation | Grade |
| --- | --- | --- |
| hook-jobs-baseline | exit1/11.148s; four intended leaves plus three parents FAIL, five failure-propagation nodes PASS, zero SKIP | Qualified delivered-argv omission RED |
| hook-jobs-matching | exit0/7.295s;17 PASS, zero FAIL/SKIP, including all five selected existing dry-run selection tests | Matching argv/selection PASS |
| hook-jobs-race | exit0/20.976s;12 focused jobs-control nodes PASS, zero FAIL/SKIP | Go race-filter PASS |

The five existing selection methods cover source-stem selection, changed-test
classes, unmatched fallback, no-changes smoke-only and FULL escape behavior.
No broad full-repository or real Swift compilation claim follows from these
Go recording controls. Every listed runner waited its direct outer process,
observed its original group absent, and recorded no timeout or owned signals;
that is not a whole-machine or all-descendant closure claim.

The original hook SHA-256 was
`be814fa520cf5be531cd18f2f08e93d0f2ed74dd86e4d0f36ff1138c7448255b`;
the proposed/current four-call result is
`0c4d22872f0c6350eb6ea5f08c8826f52541e2cd778b4720c475671d5126f786`.
Independent source comparison confirms reversing only those four additions
exactly reconstructs the baseline hash. The recording test hash is
`fcb189411a305aa8e144e003dd590ef06daf57a09e7ede67a477e2acb284aed8`.
The reused receipt runner's `source_exact_after` guard covers its older
command/findings pin set and DOES NOT include this hook or new test. It must not
be cited as a per-phase hook/test byte guard. Source hashes, the minimal diff,
root's controlled application and actual delivered argv are the evidence; no
complete mutation history during those runs is invented.

A subsequent ordinary Swift source commit must still execute its real package
build and focused Swift tests under normal hooks. Integration's full native
suite remains separate. The fake runner is never copied into the real menubar
package and cannot substitute for those gates. No installation override,
provider spend, install, push, restart or native-UI verdict is part of this unit.

## Follow-up: serialize the framework's filename batches

The first subsequent ordinary M801 commit exposed a second concurrency layer.
Pre-commit launched three `swift-test-focused.sh` processes in the same owned
commit group, each requesting two SwiftPM jobs. Thus a per-invocation jobs
ceiling did not serialize hook invocations. Root recorded their identities,
sent SIGTERM only to that exact owned group, waited for child exit -15 and
verified group absence. HEAD stayed at2a0e3116 and all11 staged paths remained.
That run is ROOT-CONTROLLED INTERRUPTED with no product-test verdict, not a
natural gate failure or PASS. The wrapper's empty signals array does not erase
the separately recorded root signal.

`swift-test-menubar` now sets `require_serial: true`. It still receives the
filenames needed for selection, executes the actual compile/focused-test
script, and preserves its jobs2 requests and ordinary failure handling.
This prevents normal bounded staged-file lists from being split into concurrent
hook invocations. It is not a machine-wide Swift process semaphore; sufficiently
large argument lists may still require sequential argument-length partitions.

The additional Go test executes the installed real pre-commit framework in a
private repository with128 real Swift fixture files. It copies the tracked local
hook's configuration and substitutes ONLY a finite recording entry: no native
compiler or fake framework is involved. `TRAVIS=1` explicitly selects the
framework's two-worker dispatch branch inside this fixture, independent of host
CPU count. Each invocation records its own PID directory, NUL-delimited argv and
configured status. Exact multiset equality requires all128 files once, without
loss or duplication. Entry substitution qualifies framework dispatch, not the
Swift script's compilation, which remains a separate real gate.

Before treatment, the inherited configuration delivered two actual entries and
failed only the single-dispatch leaf and its aggregate parent; three healthy
control leaves passed. The explicit omission arm likewise delivered two
entries. The explicit serial arm delivered one entry with all128 files. A
recorded entry exit23 caused the real framework to fail. After treatment, the
same four arms passed (five Go nodes including the parent), with no skips.
Baseline exit1/2.681s and matching exit0/1.861s receipts are under
`/private/var/tmp/cm-swift-hook-serial-20261018/`; these durations are observations,
not performance claims. The dedicated runner pins the tracked YAML, recording
test and actual Swift hook before and after each phase. Missing real pre-commit
is an honest nonqualifying SKIP; a controller deadline is INVALID, not a causal
dispatch RED or a complete descendant-closure claim.

The race dispatch filter also passed all five nodes (exit0/4.070s, zero skips).
A separate existing-hook regression filter passed19 nodes (exit0/49.010s),
including numbered-doc binding, jobs-argv/failure controls, all five dry-run
selectors, and the existing real tiny SwiftPM smoke discriminator. Unlike the
recording-dispatch phases, that last method DOES compile and run its private
three-class Swift fixture: healthy, one deliberately broken selected class,
then restored healthy. Its one owned jobs2 native chain closed naturally;
this is neither the real menubar full suite nor fake-only validation.
