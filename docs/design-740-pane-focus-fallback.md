---
mission_id: m-7eabc698
---

# Pane focus after an outside click

The owner reported that Command+W behaved poorly on a tab. The precise
physical incident is unknown. Source review found a separate reproducible
routing defect: a remembered same-window click outside every pane prevented
the resolver from considering a valid first responder. Close routing then
fell through to ordinary window close.

The finite native control mounts two production pane markers and close
endpoints in an owned off-screen window, with actual editable text focus in
the first pane. It delivers an outside click through the local handler, then
Command+W. Before treatment, delivery assertions passed but the selected tab
callback stayed at zero and the window-close callback ran once. The opposite
control retained valid second-pane click priority over old first-pane text
focus. Two ordinary close controls also passed: four identities, three pass
and one test with exactly the two intended behavior failures. The run exited
naturally with unchanged source and no remaining owned process group.

The resolver now uses the smallest marker containing a remembered click;
if none resolves, it tries the current first responder, then the pointer.
All routes sharing this resolver retain valid click precedence. No tab
topology, root-tab policy, busy-close confirmation or window admission changes.

The same four native controls pass after treatment. The 31 affected Find,
Close, Undo and pane-target tests also pass. Both runs exited naturally with
source pins unchanged and their owned groups absent. Full integration,
normal commit and the union handbook source binding are still pending.

These are synthetic local-handler checks against a real native fixture.
They do not establish physical keyboard/menu behavior or attribute the
owner's incident to this mechanism. First-tab behavioral parity belongs to
the separate Mission878 change and is not implemented by this repair.

## Union acceptance on 2026-10-20

The later union at `ed844ab7` passed the unfiltered native suite on an unchanged
rerun: **3,730 passed, 54 skipped, zero failures**, across the same 3,784 unique
identities as its first full run. All 1,161 frozen native/package/generated
source pins remained exact. The process exited naturally in 706.624 seconds;
no supervisor signals were sent. The 54 skips include three existing opt-in
appearance-capture cases, which were not exercised by this run.

The first full run failed the pending-option scroll assertion (offset 636 to
401). A subsequent unchanged class run passed that case but failed another
case's initial-bottom assertion. Both negatives are retained. A clean-main
working-source class control passed, and a separate three-arm readiness
instrument passed healthy-follow, scrolled-up and pending controls, but neither
reproduced the original geometry or established its cause. This is not a claim
that those failures were inherited or repaired. Readiness diagnosis remains
open separately; no production scroll logic, assertion tolerance or test
exclusion changed to obtain the passing full run.

The handbook is source-reviewed against the tested union. Its existing 187-file
review coverage is preserved; four existing native contract hashes changed.
The tab-cycle and project-switcher handlers are additionally reviewed here,
but are not claimed as mechanically pinned handbook contracts. Offscreen
native event and mounted-control delivery do not establish the owner's physical
keyboard incident, HID behavior, or live provider behavior. Normal main
integration and no-kill installation are separate stages; their scoped terminal
receipts are required before claiming either complete.

Durable raw evidence, failed attempts, source freezes, exact identity/skip
comparison and post-terminal recorded-PID checks live under
`orchestration/evidence/codex-native-shortcut-union-20261020/`.
The two recorded rerun process identities were absent; the rerun did not record
its Snapshot child, so this is not whole-tree or unobserved-orphan closure proof.
