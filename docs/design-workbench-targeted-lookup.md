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
