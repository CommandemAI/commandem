---
mission_id: m-92053509
---

# Inspect only the selected workbench during target resolution

## Trigger and observed evidence

The owner asked for faster parallel Mission completion. Normal workbench landing
also appeared slow. A read-only trace of the actual latest-source private CLI
at `77a32900` ran `workbench ls Commandem --json` with `GIT_TRACE2_EVENT` and
`GIT_OPTIONAL_LOCKS=0`. It returned 151 workbenches and launched 304 Git
processes: one worktree listing, one trunk lookup, 151 status scans and 151
divergence counts. The trace span was 82.398 seconds on the busy host. Status
scans accounted for 50.019 seconds of child execution; divergence counts
accounted for 6.622 seconds. All Git exits were successful. Private retained
evidence is in `/private/tmp/commandem-workbench-lookup-audit.zyEabv`.

That observation measures listing, not a complete landing or a stable latency
benchmark. The mechanism connecting it to target resolution is checked-in
source: both `workbenchState` and `agentWorkbenchConfig` call `workbench.List`,
then search its result. `List` calls `Observe` on every agent worktree before
either caller knows which workbench it needs. `Observe` launches `git status`
and `git rev-list`. Landing and removal therefore pay for every unrelated
workbench before applying the selected workbench's safety decisions.

## Exact implementation boundary

The durable `codex-workbench-targeted-lookup` workbench is the implementation
lane. The complete canonical guide was previously read and its unchanged hash
was checked again before this unit. A fresh registered workbench listing and
an exact-path audit across all 159 current Git worktrees found no dirty overlap.
The root posted the proposed partition before implementation.

Only these five paths are owned:

- New `internal/workbench/lookup.go`.
- New `internal/workbench/lookup_test.go`.
- Existing `cmd/commandem/workbench.go`, only `workbenchState` and
  `agentWorkbenchConfig`. The root owns these two substitutions in its isolated
  workbench; their exact reviewed patch is migrated here for the coherent
  implementation gate and commit. This lane does not edit them independently.
- New `cmd/commandem/workbench_lookup_test.go`.
- This design.

The root separately owns the new Mission record. A later explicit reservation
may permit only that new Mission's bookkeeping in this registered workbench;
it does not grant standing roadmap ownership. This unit owns no native build,
installation, research or provider action.

## Contract and mechanism

Add `workbench.Lookup(repo, agent) (*State, error)`. Resolve the same agent slug
as the existing callers and match only its exact Git branch reference,
`refs/heads/agent/<slug>`, from `git worktree list --porcelain`. Never infer a
directory from its basename, the project registry, another repository, or a
cache. Derive trunk using the existing `TrunkBranch(repo)`. Invoke the existing
`Observe` only for the selected Git-recorded directory, branch and trunk.
Return a nil state for a missing target; return Git metadata, trunk or selected
observation errors without pretending the target is absent.

The CLI helpers retain their existing missing-target diagnostics and return
codes. `agentWorkbenchConfig` preserves the base project's settings while
setting its workbench name, selected directory and original agent identity.
The actual list command still calls `List`. `List`, `Observe`, `DecideLand`,
`DecideRemove`, `Land`, Git hooks, fast-forward/rebase and dirty-worktree
refusals are not weakened or bypassed.

One intentional semantic change is target isolation: a broken or unreadable
*unrelated* workbench no longer prevents target resolution. Metadata/trunk
failure and a broken selected target still fail. This is not byte-for-byte
equivalence with every full-`List` failure. A selected locked worktree retains
the existing observation behavior; a selected prunable/missing directory
cannot produce a successful state. Detached and non-agent records are not
targets. Enumeration belongs to the explicitly supplied repository even when
another repository has the same agent branch name.

For an existing valid target the structural cost becomes four Git calls:
metadata listing, trunk lookup, selected status and selected divergence. For a
missing target it is two. There is no wall-clock threshold, cached state or
claim that a four-call lookup accelerates compilation, hooks or the merge
itself. Git still enumerates worktree metadata once.

## Acceptance criteria written before production edits

1. Reproduce the original CLI helper fanout with unchanged production source.
   Create several actual temporary Git worktrees and use Git's own trace
   events to count launched commands. A target-only four-call expectation
   must be RED against the original helper. A real full-list positive control
   must see all fixture workbenches and its expected per-workbench scans.
2. The new lookup must return the same selected `State` as `List` on healthy
   fixtures, including exact normalized agent/branch, Git-recorded path,
   trunk, dirty state, ahead and behind counts. Actual listing must remain
   complete and keep its current fanout; the production list source is not
   edited.
3. The actual CLI helpers must resolve one target with four Git calls while
   preserving missing-target diagnostics, base-project identity and every
   selected safety decision. Dirty targets still fail `DecideLand`; genuinely
   diverged clean targets still require the existing rebase/fast-forward plan.
4. Exercise exact versus similarly named branches, agent slug normalization,
   non-agent and detached worktrees, selected locked and selected prunable
   records, absent targets, selected Git errors and metadata/trunk errors.
   A separate actual repository with the same agent name must not affect
   selection or observation.
5. A broken unrelated worktree must distinguish target isolation from the
   legacy behavior: full `List` fails, but selecting the healthy target
   succeeds without invoking status/divergence for the broken directory.
   Selecting that broken directory must still fail.
6. Focused normal and race checks use temporary local fixtures only. No
   actual registered workbench is landed, removed, stashed or modified by
   these controls. No installed CLI is replaced and no source is edited in
   the primary checkout.
7. Independent complete-file review and a fresh root-coordinated full-Go slot
   precede the normal mandatory commit hook and immediate dry-run landing.
   Until that grant, only focused Go checks are authorized. Full native,
   roadmap, install/restart, provider, deployment and study actions are absent.

## Planned focused checks

```sh
GOMAXPROCS=2 go test -p 2 ./internal/workbench ./cmd/commandem \
  -run 'TestTargetedWorkbench|TestWorkbenchLookup' -count=1
GOMAXPROCS=2 go test -race -p 2 ./internal/workbench ./cmd/commandem \
  -run 'TestTargetedWorkbench|TestWorkbenchLookup' -count=1
```

## Original-source calibration

The first private Go-overlay run used an uncanonicalized macOS temporary path.
Git reports `/private/var` for the `/var` alias, so target and cross-repository
path assertions failed before the fanout assertion. Full-list and selected
dirty/diverged controls passed. This was a fixture error, not evidence for the
production mechanism. Only the temporary fixture root was corrected with
`EvalSymlinks`; production source remained unchanged.

The corrected run reached the real target-call assertion and was RED: the
existing `workbenchState` launched ten Git processes instead of four for four
actual fixture workbenches. The unchanged ten-call complete-list positive
control, real dirty/diverged target safety and two separate repositories with
the same agent name all passed. Four top-level test groups, including two
safety subcases, finished in 16.306 seconds with only the expected fanout
failure. Source `workbench.go` remained at SHA256
`ff8a7aa61033ca5eaa7916645f09da599c36e7a2c82e6acf45a0ea4e0c9e5e16`; private retained
logs are `original-red.log` and `original-calibrated-red.log` under
`/private/tmp/commandem-workbench-target-red.gnmQf3`. The overlay inserted only
test code and modified no tracked production source or actual workbench.

Criterion 1 PASS: the instrument detects the original full-inventory cost and
its safety controls discriminate. Implementation, corrected target-call
controls, normal/race and full-Go acceptance remain pending. No optimized
runtime, installed artifact or wall-clock improvement is claimed.

## Implementation controls

The first internal test run attempted to create case-only colliding Git branches
on this case-insensitive host. Git refused the fixture before lookup ran. Other
controls passed. The fixture was changed to a noncolliding `CoDeX-Other` branch;
the exact normalized lower-case target must remain absent. The production
lookup was not relaxed. The corrected eight internal groups and three error
subcases passed in 16.574 seconds; the original failed log remains retained.

The root-authored two-helper patch was reviewed and migrated byte-for-byte.
`workbench.go` SHA256 is
`076e78886e939950c4f1d48023ac30dbdfe54c5535ed7622bd76e764fec482d4`.
Only `workbenchState` and `agentWorkbenchConfig` changed. Complete `List`,
`Observe` and land/remove decisions and execution remain untouched.

The combined normal focused command passed all fifteen top-level groups and
five additional subcases: internal package 13.480 seconds, CLI package 19.417
seconds. The original four-call test now passes without changing its call-count
criterion. Both actual CLI helper paths launch four Git calls for an existing
target, absence launches two, and complete listing still launches ten for its
four fixture workbenches. Original missing-target messages, return codes and
base-project fields remain intact. Selected state, errors and safety controls
pass; full-list failure versus healthy-target success proves the intentionally
changed unrelated-prunable behavior. Two repositories and explicit cwd controls
prove no global directory cache or basename selection was substituted.

The same fifteen top-level groups and five additional subcases passed under the
race detector: internal package 25.692 seconds, CLI package 16.139 seconds, with
no race failure. The retained logs are `focused-normal.log` and
`focused-race.log` in the private calibration directory above. Independent
frozen review and full-Go acceptance remain pending. These controls prove call
counts and selected behavior in real temporary Git fixtures,
not an installed artifact, a wall-clock latency promise, a concurrent Git
metadata attestation or whole-handbook freshness. No live workbench, account,
provider, study or installed tool was changed by the controls.

## Full-Go acceptance and retained failure

The first uncached `GOMAXPROCS=2 go test -p 2 ./... -count=1` finished with
exit 1. Its only failure was `TestPermGateRegistryAndSocketDecision`:
`TempDir RemoveAll cleanup` reported `directory not empty` under that fixture's
application-support directory. Every other package passed, including CLI
37.413 seconds, workbench 6.218 seconds and e2e 76.575 seconds. The retained
`full-go.log` is in `/private/tmp/commandem-workbench-lookup-gate.lKg4Ph`.

The unchanged approval test then passed fifty normal repeats in 0.776 seconds
and twenty race repeats in 1.396 seconds. Those are non-reproductions, not a
repair or proof that the cleanup race is absent. Read-only inspection identified
an unjoined asynchronous approval-journal writer as a plausible mechanism;
the original failing inode was not captured, so that explanation remains
unconfirmed. No approval source, fixture, timeout or threshold was changed.

The root explicitly authorized one second complete uncached run. It passed
every package, including CLI 39.881 seconds, agents 34.907 seconds, workbench
6.366 seconds and e2e 79.435 seconds, with exit 0. `full-go-second.log` retains
that separate verdict. Vet and all-package macOS and Linux/amd64 builds passed.
This is a second-run acceptance, not a first-pass-green claim. Normal mandatory
commit hooks and coordinated source landing remain pending. The actual Go
test hook runs at pre-push, not ordinary pre-commit; a successful commit alone
cannot substitute for the complete test run.

## Private executable calibration

The private macOS CLI built from the reviewed uncommitted source is
`/private/tmp/commandem-workbench-lookup-gate.lKg4Ph/commandem`, SHA256
`4609863bc573e499b00e7be9d1d27d77ff31d90844996a0cf5606cdc9dcd09ba`.
Its build metadata correctly names base `1501f175` with `vcs.modified=true`;
it is not an installed clean-source artifact. The Linux/amd64 private CLI also
built, SHA256
`6420aaf6414e34d4d8254cc85adc5ce08c9cfa0a0f037efd0552163b4238ecc8`.

After the second full-Go PASS, an explicitly authorized fresh temporary Git
repository and private synthetic registry exercised the actual macOS CLI.
The selected target and three peers were all at the same commit. Real
`workbench land` returned its existing no-op message and launched five Git
calls: four selected-lookup calls plus the unchanged `PrimaryDir` metadata
listing. Real `workbench ls --json` still returned all four workbenches with
ten Git calls. No refs or target files changed. The inspection's first Python
assertion mistakenly treated the documented listing envelope as a bare array;
only that inspection was corrected to read `workbenches`, and the same retained
output and traces passed without rerunning the CLI.

The synthetic registry, outputs and Git traces remain under
`/private/tmp/commandem-workbench-lookup-runtime.UVrLr6`. This proves the private
executable's no-op command and complete-list behavior, not a real-workbench
landing latency guarantee. The installed CLI hash stayed
`ae2098f18804d9a6915c6d3c686d786960223dc791cc2c0388e98c439efe7b2e`.
No installer, application restart, provider, deployment, push or study ran.
