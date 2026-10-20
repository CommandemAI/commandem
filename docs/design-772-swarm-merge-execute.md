---
mission_id: m-7aaf3a41
---

# Guarded scratch merge engine prerequisite

Trigger: S10 has a pure candidate planner and a real committed-blob guard, but
no effectful executor. Criteria were frozen before authoring. A real private-Git
source-rebase negative, stale guard-base negative and stale gate-tree negative
must be observed through the public engine before their respective fixes. A
compile/setup refusal is not semantic RED. Healthy opposites must pass.

This unit is not a CLI, automatic merge trigger or caller-approval mechanism.
It selects one explicit project/common directory, snapshots bounded planning
inputs, re-observes exact source/primary refs/heads/clean status, reserves only
against this same engine, and rebases a detached owned scratch. It must guard
current trunk versus actual rebased head BEFORE the once-only gate and merge
only that exact tested object with normal primary hooks. Results must preserve
partial lands, unknown hook outcomes and incomplete nonforce cleanup.

Budgets: Git30s, gate120s, whole context15min; drain/post-kill observation1s;
structured stdout metadata 1 MiB/command and 16 MiB shared across engine and
public guard observations; human output 64 KiB retained across the engine;
256 selected/bindings,
raw runs/receipts/facts4096 each; request projection1MiB and gate32KiB. Limits
request cancellation, not a hard wall-clock promise for Start/AST/OS scheduling.
Other platforms refuse before Start/reservation/scratch. Cross-builds alone do
not qualify runtime. Existing guard budgets and canonical policy are unchanged.

Gates/hooks/helpers are arbitrary code, not sandboxed. Read-only/scratch config
is hardened separately from normal primary merge hooks/signing policy. No
provider credentials or inherited Git redirects are forwarded. Normal hooks
that leave persistent owned-group children/pipes are invalid under the bounded
runner and can be cancelled; compatibility with arbitrary background installers
is not certified. No real installation or owner gate is run in this unit.

Strict scratch cleanliness includes nonignored untracked outputs (the earlier
proposal's permissive hypothesis was rejected). Actual Dirty must reach pure
DecideLand, never a fabricated clean flag. Ignored/transient/external changes
cannot be ruled out. Identity checks are not namespace CAS: arbitrary same-UID
writers can race check→unlink/remove or final head-check→merge. Foreign/stale
locks are never removed; normal cleanup retains dirty/changed/uncertain scratch.
Reservation nonce is read through the retained regular owned FD, never by
reopening a pathname that could have become a FIFO or symlink.

## Causal evidence and measured boundary

All observations below use synthetic local repositories and finite fake helpers,
not the owner's worktrees, hooks, settings, providers or installed application.
Before implementation, the criteria fixed three distinct hazards:

| Control | Actual wrong behavior | Matching result |
| --- | --- | --- |
| R1 original-source rebase | Divergent original worker HEAD/index changed and the gate bound the wrong checkout; healthy nondiverged opposite remained | 4 nodes PASS with original-source preimages unchanged |
| R2 stale original-trunk guard | Candidate 1 added a test, then candidate 2 weakened that now-old test and landed because its provenance was misclassified as new | 3 nodes PASS; current-trunk guard blocks candidate 2 before its gate, preserving candidate 1's actual land |
| R3 gate before final rebase | Candidate 2 passed on its old tree, then integrated an untested incompatible combined tree | 3 nodes PASS; its rebased combined-tree gate fails, while the compatible opposite lands both |

Each intentionally unsafe engine variant produced a semantic exit 1, with the
healthy opposite retained; no timeout, setup/compile refusal or outer signal
was counted as the negative. Wrong variants and original output are retained
in the private `cm-s10-engine-author-20261018` evidence directory.

Review then convicted two identity omissions through the public engine. Three
real gate-driven replacements (source directory, primary working directory,
common directory) preserved canonical paths, refs and object IDs but changed
the directory identities; the old engine actually merged in all three cases
(3 failing leaves plus parent). Matching identity pins yielded 4 PASS nodes.
A separate same-inode source `.git` pointer rewrite to a copied administrative
directory also actually merged on the old engine (1 FAIL); retaining the
initial worktree-to-administrative-path binding yielded 1 PASS. These are
observed replacement/rebinding refusals, not an atomic namespace guarantee.
Trusted fixture gates deliberately made these external mutations; the engine
neither prevented nor rolled them back.

The first enlarged run after adding identity pins exposed a conservative product
regression: four R2/R3 leaves plus their parents failed because Git reused the
removed first scratch's administrative basename for the second scratch. Its old
inode pin incorrectly treated the new, legitimately owned scratch as a foreign
replacement. That run is also NONACCEPTING because the author updated this doc
while its five-file controller was running; the exact source postcheck correctly
rejected the run. Both facts remain recorded. Pins for a completed owned scratch
are now forgotten ONLY after successful nonforce removal and observation that
its administrative entry is absent. Original repository pins remain retained.
The same R2 three-node matching control then passed; final package gates include
both R2 and R3 again on the restored final source.

The first conflict-cleanup run had 26 PASS / 1 FAIL: the engine rejected its OWN
failed rebase marker as though it were foreign and therefore could not abort.
Only a failed, waited, known-nonzero engine-started scratch rebase may now admit
its own `rebase-merge` marker while checking the retained scratch identity and
aborting normally. Ordinary observation, source/primary checks, guard, gate and
land still reject all operation markers. The exact matching run was 27 PASS.
Foreign operations, dirty scratch and replaced paths stay refused.

A finite private post-merge hook proves invocation and output relay even though
it exits 7. Git itself may still exit 0; the result correctly retains UNKNOWN
for individual hook success. A hook-mutated primary/source is reported as an
actual partial land with error, leaving the remaining candidates unattempted;
there is no rollback or automatic retry. An initial hook fixture run was
INVALID because its inherited fixture configuration disabled hooks; enabling
only that private hook path repaired the instrument, not the product.

## Resource and interpretation limits

The shared 16 MiB metadata ledger charges observed structured stdout bytes,
including each real public guard's `MetadataBytes`. A guard is admitted only
when its full fixed 1 MiB metadata allowance remains; actual consumed bytes are
debited afterward. Metadata stderr has a separate 8 KiB per-command capture
bound and is not charged to this ledger. An over-limit read can observe the
chunk that crossed the cap, invalidates the observation, and never becomes a
complete response. These are capture/admission limits, not hard heap limits.
Each public guard retains its existing 16 MiB aggregate Go-blob input limit;
with up to 256 selected candidates this is PER GUARD, not a 16 MiB whole-engine
blob, filesystem, disk or total pipe-read limit. Human output continues draining
after the engine-wide 64 KiB retained prefix and records truncation honestly.

Actual process controls distinguish a process started/waited from its shell
body being observed. Timeout-before-body does not require a receipt that the
scheduler might never deliver. Parent-cancel and pipe-holder controls use an
actual bounded FIFO handshake first; the exact started owned group is then
cancelled/joined and observed absent. Public gate cancellation retains scratch
when the parent context has expired, rather than launching cleanup outside its
budget. Escaped descendants and arbitrary long-lived background hooks are not
qualified.

Request count checks precede projection/copying. The 1 MiB projection bounds
fields this planner actually reads, not every unused caller-owned log/event
allocation. Callers must not concurrently mutate Go inputs or process env.
Reservations use an exclusive 0600 file and retain its original descriptor;
post-create stat/random/short-write errors retain that ticket and disclose
whether normal release succeeded. Replacement or changed nonces are retained,
never silently unlinked. The engine reservation coordinates ONLY this engine;
other Git/workbench commands do not honor it.

No public CLI, automatic merge trigger, multi-project transaction, provider
execution, owner approval mechanism, installation, push or full-repository
acceptance is built by this unit. The existing planner remains pure; the
package also now contains this separately explicit effectful `Execute` API.
Final source-bound focused validation and review are recorded in the READY
packet; a package PASS is not an owner-worktree integration or OS sandbox proof.

## Root integration coverage reconciliation, 2026-10-18

This API requires an existing, clean source checkout with a symbolic HEAD
on the exact selected branch, in the bound common Git directory. Its private
fixtures qualify that live-checkout mode. A completed foreground Swarm does
not guarantee such a directory exists: `commitWorktreeQuiet` grades a changed
worker and calls `w.Remove()`, preserving the branch while attempting to
remove the checkout. The returned branch must not be converted into an
invented `SourceBinding.Directory`.

That source-audited coverage gap needs a separate branch-only observation
and reviewed source-materialization or API-mode design before public merge
wiring. It is not a regression of the stated live-binding contract, and this
unit does not claim a real completed-Swarm-to-owner-trunk merge. Public merge
execution remains unavailable; no owner repository was integrated by these
private engine tests.

## Effective Git-filter compatibility boundary, 2026-10-20

The current scratch engine conservatively refuses a repository when its
effective Git configuration contains any key matching
`filter.*.clean`, `.smudge`, `.process` or `.required`. The observation in
[`git_exec.go`](../internal/swarmmerge/git_exec.go) uses normal configuration
discovery and returns `executable_filter_unsupported` when any matching name
is present; it does not first ask whether an attribute applies that filter to
a path involved in this merge. This is a name-presence refusal, not proof that
the configured command would execute or that every matching value is active.
Unknown config observation separately refuses as `filter_config_unknown`.

Consequently an otherwise clean repository can be refused merely because
the user's global configuration contains Git LFS filter settings, even if
the selected repository does not use LFS attributes. The accepted
[`TestMain` fixture isolation](../internal/swarmmerge/testmain_test.go)
explicitly records that a developer's global Git LFS configuration made the
Mac fixtures return `executable_filter_unsupported`; it gives fixtures a
private HOME, while filter controls configure their own repository. That
is fixture isolation, not a product compatibility repair. This source review
runs no engine against an owner repository and changes no Git configuration.

The narrower pattern in
[`guidance_write.go`](../internal/brief/guidance_write.go) observes
`git check-attr -z filter` for exactly its three canonical guidance targets.
It refuses an applied or unknown filter rather than rejecting unrelated
configured filter names. That pattern is a **candidate refinement only** for
the scratch engine. Its three-file scope cannot simply be transplanted into
a merge which may check out and rebase other paths. Any future refinement
needs a reviewed definition of the relevant paths and attribute state at
each effect boundary, plus current-source refusal/healthy controls and a
control proving an actually applied helper is not executed. It must retain
unknown-state refusal and the existing source/identity/hook boundaries.

No filter admission policy or engine code changes in this addendum. The
current conservative refusal remains in force. Configured-filter usability,
including Git LFS on a real owner checkout, is not newly qualified; existing
private tests and their historical outcomes remain the evidence for their
original scopes. Normal documentation hooks and coordinator integration are
separate receipts, with no runtime, installation or public merge claim here.
