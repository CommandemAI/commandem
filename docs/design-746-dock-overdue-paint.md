---
mission_id: m-7349efdf
---

# Keep an overdue Dock callback from replacing a newer icon

Trigger: the owner reported that the Dock icon stopped following app activity.

Evidence: an isolated test used the real MascotDock.apply, application icon,
and existing reset seam, without a provider or live owner app. Quiet painted
immediately; attention queued; a bounded owned main-thread pause let its deadline
expire without servicing it; working then painted immediately. When the main
queue resumed, the old callback painted alert over working. All readiness and
sentinel checks passed, and exactly the final expression and actual TIFF-byte
retention assertions failed. The original run was natural exit 1, 27.0068 seconds,
with stable source pins, no signals and no owned process group remaining.

Mechanism: the immediate branch had left pending and its old callback armed.
The callback consumed that old target after a newer immediate assignment.

Change: give queued callbacks generation ownership, invalidating it
when applying immediately, cancelling to the current expression, or resetting
test state. Check ownership before touching pending. Preserve one queued write
for an ordinary burst, latest-target replacement, and the production 3-second
minimum assignment gap. Do not change the existing DockTile badge state machine.

Measured effect: the same actual-icon regression now passes, along with all 13 existing mood-selection, hosted-label, burst and flap checks. Production badge code remains byte-identical. Full native integration and installation are separate gates; no live-owner Dock-pixel claim follows from these fixture results.

Confidence: the isolated stale-repaint defect is convicted. The present owner's
symptom has not been attributed to it. Standing mood priority can intentionally
keep a failed mood above working; live MenuBarExtra observation and the external
Dock compositor are not qualified by an isolated application-icon test.

Release: the complete 3,704-method native gate passed (3,653 passed, 51 expected skips). The fix was normally integrated and installed from 66fd3da3 with verified package/signature/source identity and preserved app-process lifetime. The broader Mission remains open for live-state attribution and the owner’s mood-priority preference.
