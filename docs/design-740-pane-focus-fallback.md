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
