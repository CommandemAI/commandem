---
mission_id: m-7aaf3a41
---

# Sibling runner post-Wait observation

## Trigger and eligibility

The source-bound investigation in
[the original lifecycle record](swarmmerge-gate-lifecycle-investigation-2026-10-23.md)
observed transient EPERM followed by explicit ESRCH after Wait. Its first fix
changed only realExecuteRunner. The required other-caller inventory identified
two production siblings: guardGit (committed verifier object inspection) and
branchGit (branch inventory). Both cache the first strict group classification
and keep unknown classified as a refusal even if a later explicit absence could
be observed. Neither sibling needs skipping: their post-Wait observation, owned
cleanup and command-context boundaries match the approved helper contract.

Their exit interpretation differs and must remain different:

| Runner | Existing nonzero behavior |
| --- | --- |
| guardGit | A Wait error returns command_failed, withholding metadata. |
| branchGit | A known nonzero exit remains available to the caller; branchObserver maps it to git_observation_failed. |

No new physical sibling EPERM occurrence is claimed. The historical kernel
reason and exact historical gate state remain unknown. The transfer is supported
by matching source logic plus deterministic callback controls through actual
process bodies, not by assuming every refusal has the same cause.

## Instrument and discriminating baseline

Each unchanged run entry delegates to a private runWithGroupProbe body, supplying
the real guardGroupState in production. This is per-call, not a package-global
hook or mutable struct field. Before treatment, reversing only the wrapper,
method signature and initial probe expression restores the exact landed source
bytes. No helper call was present in that instrument-only baseline.

The new tests use real finite private executables, actual Start/Wait/capture,
PID receipts and callback-to-started-PID binding. Only post-Wait classifications
are fake. Cleanup uses the unchanged real owned-group helpers. Synthetic present
therefore tests refusal policy; it is not evidence of a physical surviving child.

The baseline completed with eight intended failing leaves and three failing
parents, while ten healthy leaves passed. Unknown-to-absence was refused by
both runners. Other red assertions establish missing second-probe/cancellation
or nonzero-path delivery; they are not eight distinct unsafe-admission bugs.
Immediate absence, presence refusal, persistent uncertainty, output overflow and
ordinary nonzero interpretations stayed healthy. Before any execution, source
review removed an unused import and replaced irrelevant tight fixture deadlines
with existing production command budgets; the original author draft is retained.

## Narrow change

Only initial unknown now invokes the already-landed guardGroupAfterWait with the
same command context and maximum 100 ms observation budget. Only a later explicit
absence admits the group. Initial absent and present do not enter the new observation helper; their
existing cleanup behavior stays unchanged. A later
present, persistent unknown, cancellation or deadline cannot admit. The shared
helper checks both explicit deadline and cancellation delivery; its bound is on
observation checkpoints, not hard OS scheduling or syscall duration.

Capture limits, command grammar, environment, deadlines, process setup, cleanup
and error precedence are unchanged. A canceled or failed command never becomes
successful merely because a group is absent. In particular the two nonzero
interpretations above are preserved. Unsupported platforms still refuse before
starting or probing. The original execution runner and shared OS classifier/
cleanup implementations remain byte-identical in this follow-through.

## Qualification and limits

The same test bytes then passed along with the existing foreground, timeout,
cancellation, pipe-holder, exact-group cleanup and capture controls: 59 exact
matching identities, zero failures or skips. Full package normal and race runs each passed all 422 exact test identities
with no failures or skips, including all six opt-in original guard-pair children.
Normal completed in 166.798 seconds, race in 177.831 seconds, and vet passed in
1.655 seconds. These are run observations, not performance guarantees; the
source-ready packet retains exact raw output and source hashes.

Evidence is retained under codex-swarmmerge-sibling-postwait-20261023: base source,
normalized seam parity, original/reviewed author test, red baseline, matching
raw output and final source pins. No existing process test or tolerance was
weakened. Other independent absence probes in capbroker/tests/build scripts are
still inventoried only. Signals are restricted to synthetic established owned
groups. No provider, owner repository, native build, install, main mutation,
push, training or serving activation is part of this source qualification.
