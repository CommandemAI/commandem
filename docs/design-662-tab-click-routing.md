---
mission_id: m-fe2d8395
---
# Chat tab click routing investigation

Trigger: the owner reports that clicking the first Claude tab in mids-capstone
does nothing. Live inspection reproduced an unchanged Codex selection. The File
menu's Previous Chat Tab command selected Claude, and a click selected Codex
again. Stored IDs were [0, 2], selected 2: no corrupt/missing root ID was found.
Right-click opened Claude's menu. Further live actions were refused by the CUA
app-change guard; that is an inspection limitation, not a tab diagnosis.

Hypothesis: ChatTabPill's equality omits callback scope. Reusing visually equal
root pills across projects may retain a callback for the previous pane. Another
candidate is the root pill's gesture/accessibility action (it lacks the child
close Button that non-root pills contain). Neither mechanism is certified yet.

## Criteria written before the mounted controls

1. A mounted root pill must deliver a press to its current pane exactly once,
   with no close or move callback. The other tab is a positive control.
2. Changing only pane identity while labels, IDs and selection stay identical
   must deliver to the new pane; the old pane receives no selection.
3. Changing the selected tab must remain visible in the mounted strip. Test
   source controls directly through AppKit accessibility on the hosted view,
   without invoking providers, sessions, or the owner's live app.
4. A production fix is justified only by a reproduced failing criterion.
   Windows remain at (-10000,-10000), fixture state is memory-only, and full
   normal Swift hooks are required before landing. No install/restart/push.

Claims stay limited to the route actually exercised. Synthetic hosted presses
do not certify OS drag recognition or the inaccessible live target's final
behavior. Retain invalid controls and infrastructure failures separately.

## Instrument calibration

The first compiled run executed both tests, but neither located the Claude
control using only AXRole=button plus accessibilityLabel. It failed at the
target lookup, before any press or callback assertion. This is INVALID for
either mechanism, not a qualifying red control. The fixture now accepts the
title/value representation used by existing mounted tests and emits synthetic
AX roles/labels if lookup still fails. Production bytes remain unchanged.
Before attempting either pill, the revised fixture presses the strip's native
New chat tab Button and requires exactly one add callback and no selection.
This calibrates the traversal/press path independently of the pill gesture.

The inspected installed build (3482, c25758d5) and workbench base (4caa78c6)
have byte-identical ChatTabStrip.swift and ChatTabs.swift. The automation
"app changed" refusal alone does not establish that an install happened.

Further AX lookup variants (title/value, navigation children, legacy children,
and contents) still find the add Button but no pill targets, both with and
without drop wrappers. A synthetic snapshot confirms the pills are laid out.
These runs remain INVALID for the callback hypothesis. The next fixture uses
local NSEvents dispatched ONLY to its offscreen NSWindow, not desktop input.
Before testing a pill it must deliver a local mouse press to the independently
located native add Button exactly once. The constant synthetic pill points
must hit the laid-out scroll document, and root/non-root and drop/no-drop
outcomes are graded separately. A native add press failure invalidates the
local event instrument; it does not convict production. No physical live-click
or OS drag certificate is implied by these events.

## Reproduced mechanism and bounded treatment

The local-event baseline compiled and executed three controls: fresh root
press PASS, root without drop wrappers PASS, identical pill after pane switch
FAIL at the intended callback assertion (`fixture-a` instead of `fixture-b`).
Both independent add-Button calibrations passed in each test, as did root ID,
selection, later non-root callback, and absence of close/move side effects.
This is the first qualifying RED: production ChatTabPill equality preserves a
callback from the previous pane when visual metadata stays equal. The earlier
AX-only failures remain instrument limitations, not evidence for this cause.

Change: pass the strip's existing paneKey into ChatTabPill and include it in
equality. Production callers already supply their ProjectViewState prefKey;
no namespace, persistence, tab ID, provider/session, drag, or flush policy is
changed. A current-pane callback cannot be skipped merely because another
pane's pill has the same title/ID/selection. This certifies the reproduced pane
switch mechanism; it does not equate arbitrary callback changes within a
single pane or recertify the owner's live app after installation.

## Verification verdicts

| Criterion | Verdict and evidence |
| --- | --- |
| Current root selection with no extra close/move | PASS: `testRootPillPressDeliversSelection`, native add AX/mouse calibration and later Codex selection; no-drop opposite also PASS. |
| Current callback after visually identical pane switch | Baseline RED (`fixture-a` instead of `fixture-b`); paneKey treatment PASS in `testIdenticalPillAfterPaneSwitchUsesCurrentCallback`. |
| Mounted selected state | PASS: observed model selection and personally inspected synthetic root/Codex PNGs after the pane switch, each highlighting the clicked tab. |
| Isolation and bounded change | PASS: memory-only driver, offscreen frame assertions, synthetic window-local events; no ChatRegistry, provider/session, store, host, namespace, flush or drag policy change. |
| Complete normal Swift acceptance | Mandatory final commit hook; its actual outcome belongs to the commit/board receipt, not an anticipated result in this document. |
| Installed/live first-tab click | PASS on a real ASSEMBLED window (task 9, `ChatTabClickLiveProbe`): two seeded projects whose primary pane renders an IDENTICAL root pill (ids [0,1], tab 0 unselected in both), a real `CommandemWindowView.selection` switch (the production sidebar-click path, not a backdoor mutation), one real `NSEvent` mouse click delivered via `NSWindow.sendEvent` at the rendered pill, graded against `ChatTabStore`'s real persisted state (never pixels): the currently-displayed pane's root tab became selected and the OTHER pane's own selection stayed untouched. Reproduced 2/2 (`scripts/verify-tab-click.sh`). DISCRIMINATION PROVEN, not assumed: reverting the paneKey-equality line and rerunning the SAME harness fails EARLIER than the click itself -- the reverted build never even re-registers pane B's pill under its own key, i.e. SwiftUI visibly keeps treating it as pane A's reused view. See "Installed-app honesty" below for what this run is NOT. |

Final affected run: 45 tests, zero failures, zero skips (three mounted mouse
controls plus ChatTabCaptionTests and ChatTabsTests). The first four AX-only
calibration variants remain invalid for the callback hypothesis; their lookup
failures were never counted as the qualifying RED. Saved local receipts use
the `/tmp/commandem-tab-click-` prefix; they are not committed private captures.

## Installed-app honesty (task 9)

Two separate pieces of evidence, kept distinct on purpose:

1. **The fix is in the currently-running installed bundle.** `git merge-base
   --is-ancestor e2dfc9171 HEAD` holds; `/Applications/Commandem.app`'s
   codesign timestamp (2026-10-12 15:52:11) postdates the fix commit
   (2026-10-10), and the process actually running at verification time
   started at 16:20:42 -- AFTER that build -- so by this project's own
   `AppUpdateWatch` stale-build logic the live binary is not running
   pre-fix code. This is build/commit provenance, not behavior.
2. **Behavior was verified live, but on an ISOLATED copy, not the literal
   shared process.** At verification time `/Applications/Commandem.app` was
   the real, actively-in-use instance (`ps` showed dozens of concurrently
   attached live chat/agent sessions). Scripting input into its real panes
   risked disrupting work genuinely in progress, and there is no
   stream/control API exposing a GUI pane's chat-tab selection to assert
   against non-destructively -- `ChatTabStore`'s selected-tab state is
   client-side UserDefaults, never part of the Go core's wire contract.
   `ChatTabClickLiveProbe` (gated `COMMANDEM_TABCLICK_ONLY=1`) runs the SAME
   doctrine `verify-chat-autoscroll.sh`/`verify-saved-views.sh` already use
   for this class of check: an ad-hoc-signed THROWAWAY copy of the identical
   fixed source, its own support dir/defaults domain/bundle id, so it never
   touches the shared instance or its live sessions. It is real production
   code in a real on-screen assembled window taking a real click -- strictly
   more than task 8's off-screen mounted `ChatTabClickRoutingTests` fixture
   -- just never the one single process the owner has open.
