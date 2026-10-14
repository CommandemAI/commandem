---
mission_id: m-8feb9153
---

# Mission 617 snapshot-scoped one-shot pruning discriminator

At initial preregistration: preparation only; no compilation, execution or acceptance claim.
The bounded control verdict below records subsequent actual results; full acceptance remains pending.

Trigger: the queued four-commit roadmap-sync follow-up prunes clean-pass decisions.
Observed source: runRoadmapSyncSummary captures LoadRules once before gh GET. Its
new clean-pass ClearMissionOneShotRules reloads current rule state and deletes
every matching mission prefix. Conflict resolution does not take the sync lock.
Hypothesis: a decision inserted or changed after the captured snapshot can be
removed even though that pass never observed the decision.

Criteria written before the draft control:
C1: Previously observed, unchanged same-mission one-shot is removed on a clean
    pass. This positive control must remain green.
C2: A same-mission key inserted after LoadRules remains present and unchanged.
    Existing prefix-only pruning is predicted RED; actual result is NOT RUN.
C3: A captured same-key choice changed from app to github after LoadRules remains
    github. Existing prefix-only pruning is predicted RED; actual is NOT RUN.
C4: Other-mission one-shots, another project's same key, and by-kind policy survive
    every case. Existing isolation behavior must stay green.
C5: The captured map remains detached from subsequent persisted mutations; tests
    assert delivery/order instead of inferring a snapshot from output.
C6: No real gh/API, provider, native action, project scan, or real support-root
    mutation: use existing isolate(t) and the real state-store API only.

The draft is a deterministic sequential schedule representing operations that
can interleave during gh GET. It convicts store behavior only if actually run and
seen red. It does NOT prove the production CLI interleaving, a full race schedule,
or the complete old sync path. A subsequent fake-gh blocked-GET integration
control would prove the actual callsite receives the captured snapshot.

A minimal fix is proposed conditionally if C2/C3 are observed red: pass captured
ByConflict decisions to pruning; under the existing rules file lock, delete only
snapshot keys under the selected prefix whose CURRENT choice still equals the
captured choice. Do not prune newly inserted keys or changed choices. Retain
schema-ceiling refusal and current project/kind/prefix isolation.

Explicit limits: matching key+side cannot distinguish a same-value replacement
or app->github->app ABA since rules carry no generation identity. Solving that
requires a revision/generation token or a stronger resolution/sync lock protocol,
not a claim that value comparison solves it. File locking serializes each store
operation; it does not serialize LoadRules + remote read + later prune. Existing
consumed-key ClearOneShotRules has a related identity limitation and is outside
this narrow draft. An accepted source guard must not be described as all-races
safe without covering those cases.

## Initial source readiness and baseline (before controls)

The complete original four-commit unit (04a78df1, 65d50936, d43b3515,
04140b62) is replayed byte-exact onto whole accepted beb231f4 in the isolated
`codex-617-snapshot-prune` workbench. This preserves its original local-uncheck,
migration, fresh-comment and poll-health behavior. Its original branch is
untouched. The newly authored store discriminator is not run, no snapshot-aware
production treatment is applied, and no acceptance or landing is granted.

The baseline is the existing prefix-only `ClearMissionOneShotRules` after replay.
Run only the named new control after the root releases a bounded compiler slot;
retain actual exits and per-case output. Require the unchanged captured key
positive plus unrelated mission/project/kind controls to pass; expected negative
cases are the newly inserted same-mission key and changed captured side.
Do not infer production CLI scheduling from the direct store control. Final
current-base CLI/e2e, affected race, vet/build and normal hooks remain pending.

## Conditional treatment and limits

If actual C2/C3 controls convict deletion, pass the captured ByConflict map into
clean-pass pruning. Within the existing schema-ceiling-guarded rules lock, delete
only captured prefix keys whose current side still equals the observed side.
This preserves newly inserted and differently overwritten decisions. Same-value
replacement/ABA still cannot be distinguished by the current schema; stronger
generation or coordination evidence is needed before claiming that limit fixed.
No shared executor, read-only preview, field-stamp owner or GitHub transport
changes are included. Future local roadmap records set
`COMMANDEM_NO_ROADMAP_AUTOSYNC=1` and do not launch provider calls.

## Caller criteria, before execution

C7: The actual gh Issue-view subprocess, not a mocked pruning helper, persists
a new same-mission choice or a changed captured-side choice DURING its response.
The caller must remove only the original unchanged choice and preserve the new
choice. A fresh LoadRules reload at the clean-pass call would fail this control.
C8: The subprocess witness must contain exactly `issue view 7 --json
state,title,body`; fixture output is OPEN/title T/empty body. Any edit, close,
additional command or missing witness fails. No hosted transport is invoked.
C9: The manifest remains byte-identical on the quiet baseline-known pass. Other
project, mission-prefix and persistent-kind choices must remain unchanged.

The fixture copies the current Go test executable as a private `gh` binary and
uses a test-only, basename-and-environment gated initializer. It mutates only
the explicit throwaway COMMANDEM_HOME, emits fixed issue JSON, records argv and
exits; it launches no shell/provider. Native platform differences are not
certified by running this on one host. Every sample uses private HOME/child022,
jobs2 and one named focused selection; original author full gates are historical.

C10 (before counter-control): a private Go overlay that changes ONLY the caller
argument from the original remembered.ByConflict to a fresh LoadRules reload
must fail the same two real-subprocess preservation cases. This distinguishes
original-snapshot delivery from an apparently working current-state prune. The
workbench production bytes remain restored throughout; overlay is never landed.

## Actual bounded verdict, 2026-10-14

The prefix-only store baseline ended exit1 at 14:39:23Z: unchanged captured
choice PASS, newly inserted key FAIL and changed-side choice FAIL, precisely at
the lost-decision assertions (fg-537d3b66). The real Issue-view caller baseline
also ended exit1 at 14:43:41Z: both new/changed cases lost their choice
(fg-d4961231). No unrelated scope, manifest, command-witness or outcome assertion
failed. These are behavioral negatives, not compilation/selector refusals.

Treatment passes the original remembered.ByConflict map into the clean-pass
pruner; under the existing rule-store lock/schema ceiling it deletes only
captured prefix keys whose current side still matches. It adds no GitHub call,
executor or stamp-owner behavior. Matching restoration ended exit0: both test
parents and all five subcases PASS (fg-2edc08ee). The workbench keeps that
production treatment. A PRIVATE Go overlay substituted a fresh LoadRules
argument and ended exit1 with the same two caller preservation failures
(fg-dde6d635); the restored workbench production bytes were unchanged.

| Criterion | Verdict | Evidence and limit |
|---|---|---|
| C1 observed unchanged stale choice prunes | PASS | Store positive and caller new-key case |
| C2 later inserted same-prefix choice survives | PASS | Qualified store/caller negatives, matching restoration |
| C3 later differently replaced choice survives | PASS | Qualified app-to-github negatives, matching restoration |
| C4 other project/prefix and by-kind policy survive | PASS | Every store case and both actual caller cases |
| C5 detached snapshot delivery | PASS within tested schedule | Earlier snapshot stays detached through later writes; post-call nonmutation follows the reviewed read-only observed-map loop |
| C6 private roots/no provider | PASS within fixture | Private HOME/child022; real store API under isolated COMMANDEM_HOME; copied test executable used as gh |
| C7 original snapshot reaches actual caller | PASS | Actual Issue-view child writes choice during response; restoration preserves it and removes old unchanged choice |
| C8 exact one view command/no remote write | PASS | One parsed argv witness; fixture refuses every edit/close/additional command |
| C9 quiet manifest/scope preservation | PASS | Byte-identical known-baseline manifest and scoped-rule assertions |
| C10 fresh-reload counter-control differs | PASS | Private overlay fails both cases at the intended assertions; no mutant in workbench |

Complete affected packages then ended exit0 (fg-9dc14e84): internal/roadmap
54 test nodes/26 parents and internal/roadmapsyncstate 13 nodes/10 parents,
zero FAIL/SKIP. These were unfiltered affected-package tests, not a replacement
for full CLI/e2e or mandatory hooks. Launchers recorded natural Go leader exit
and join; escaped descendants were not established, so this is not whole-machine
quiet certification. All runs were jobs2/parallel1/nice10/private HOME/child022.

Same-value replacement/ABA remains unresolved. Existing consumed-key cleanup,
actual UI conflict-resolution timing, all-platform execution and live GitHub
acceptance are not certified. Original four-author commits/private baseline
packets remain preserved; full final-base CLI/e2e/race/vet/build and normal
commit/land remain pending. No original broad Mission objective closes here.


## Final accepted-base full chain, 2026-10-14 (raw FAILED)

After the explicit coordinator no-integrate3-activity fallback released the
compiler slot, the own WIP was normally rebased onto whole accepted
e19096d2118fc7863fa8b34cf9ee933d986970b1, yielding clean own head
2a88012fc8d2f1342654c2514aa42e6e7dd9d297. All ten non-manifest reviewed
source hashes remained exact; the manifest preserved every foreign mission and
all earlier Mission617 tasks/comments. The unrelated integrate3 terminal and
acceptance remain unknown; no unlanded integrate3 branch was adopted.

The private frozen chain rg-e7ecff2a ran from 15:24:40.600679Z to
15:35:38.183959Z with a predeclared total 2400-second deadline, private HOME/TMP
and GOPATH, credential-stripped environment, child umask022, jobs2/parallel1,
and nice15. Complete unfiltered go test ./... ended naturally exit1:
166 package terminals, 13250 PASS/5 FAIL/22 SKIP test nodes (5716 PASS/3 FAIL/
22 SKIP parent tests). This full run is FAILED, not green or silently filtered.

| Final criterion | Actual verdict | Evidence |
|---|---|---|
| Complete CLI package | FAIL | 4051 PASS/3 FAIL/0 SKIP nodes; startup preservation legacy child and parent, plus WebStatus background refresh |
| Complete e2e package | PASS with six explicit skips | 1185 PASS/0 FAIL/6 SKIP nodes; browser opt-in and provider-availability controls remain skipped |
| Required new617 store/caller discrimination | PASS | Both named parents and all five new subcases pass in the full CLI/store run |
| Complete affected roadmap/store packages | PASS | 54+13 nodes, zero FAIL/SKIP |
| Affected race packages | PASS | 67 nodes/36 parents, zero FAIL/SKIP, natural exit0 |
| Unfiltered vet/build | PASS | Each natural exit0 |
| Frozen source/head/index/status | PASS | All before/after pins and guards exact; no executable changes during the chain |
| Provider/live/UI/ABA acceptance | NOT ESTABLISHED | No real provider/UI run; same-value replacement and ABA limits remain |

The three failing parents were
TestCollaborationRecoveryInboxMainPreservesStartupState (legacy child),
TestWebStatusBackgroundRefreshWarmsCacheForNextCall, and
TestArchiveSetupUnsafeObjectsRemainUnchanged (parent_setgid child). Their test
source hashes are byte-identical to accepted e190. The first two are already
assigned to the coordinator's isolation unit; setgid is previously documented
as inherited. These facts do not prove failure causation or grant acceptance.
No repair or automatic clean-control replay was performed here.

Private receipts are rg-e7ecff2a/result.json and full/race/vet/build process
receipts; the compact final summary is cm-617-full-chain-ux07ncin/
ACTUAL_CLOSEOUT.json. The earlier behavioral negatives and fresh-reload overlay
remain in cm-617-prune-discriminator-80ctxp9g and the fg packets above. Each
chain leader was naturally joined; a named-PID check found all owned step PIDs
absent. Escaped descendants were not established, so this is own resource
closure rather than whole-machine quiet certification.

Final integration still requires coordinator grading and explicit landing ACK.
Task t-14433ad4 stays pending and no broad Mission617 objective closes. Normal
commit hooks are a separate requirement, not a substitute for this retained raw
FAILED full-run record.
