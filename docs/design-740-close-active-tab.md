---
mission_id: m-7eabc698
---

# Command+W targets the current tab

## Trigger, evidence and mechanism

The owner reports Command+W closes the right pane instead of the current tab.
CommandemCommands labels the command Close Pane or Window and broadcasts
commandemCloseTab. Every mounted CommandemWindow receives it; when a second
pane is showing, it unconditionally calls hideSecondPane. No tab, focus or
window identity participates. The split layout predates the current chat/file
tab strip and this shortcut was never retargeted when real tabs were added.

Own codex-740-close-active-tab: app command, window close binding, shared
pane-focus resolver, one native mounted close endpoint/controller and tests,
this ledger, selected740 roadmap and only affected handbook source pins.
No registry topology, tab identities, provider/session policy or installed
application action. Fixture windows remain at (-10000,-10000).

## Criteria before treatment

| ID | Required behavior | Failure that rejects the change |
| --- | --- | --- |
| C1 | Command+W in a chat/file pane reaches its selected tab-close callback once, in either pane, and leaves the split/window present. | Unconditionally dismissing the right pane or closing both panes. |
| C2 | Resolve the current window's last-focused pane, then responder/pointer fallback; app menu and native key share the same action. | A callback from a different window/project or a visually stale tab. |
| C3 | Use the existing requestCloseChatTab path: busy removable chat asks first, sole/protected root uses the configured fallback without deleting its conversation or siblings. | Bypassing confirmation, emptying a pane or killing the protected root. |
| C4 | Non-chat destinations keep ordinary window close. Modified chords, other windows and sheets pass through the local monitor. | Capturing Command+Shift+W, closing a parent with a sheet or an app-wide broadcast. |
| C5 | An off-screen mounted native event control fails on the old routing at its tab callback/consumption assertion, then passes with the treatment. Include another pane/window, selected file tab and live selection update. | Source-string assertions alone, failed event construction/target admission treated as production RED. |
| C6 | A real ProjectDetailView exposes the close action only for its Chat destination and calls its existing close handler. Complete affected suites and normal full unfiltered Swift hook pass; applicable CLI/e2e and handbook freshness stay green. | A helper-only wiring claim, filter-only acceptance or weakened mandatory hook. |
| C7 | Coherent Mission740 commit immediately lands normally with DRYRUN, selected roadmap updated; no owner tab/app/install/restart/push. | Unverified done claim or changing the live owner's state to test it. |

The first/root conversation remains deliberately protected by existing tab
topology. Its shortcut follows the same configured Roadmap/stay-on-Chat
fallback as a sole tab; it is not a delete-history action. Explicit pane close
buttons remain separate. No physical keyboard/installed-build verification
is inferred from off-screen events in a test process.

## Results

Initial control is INVALID: XCTest's inactive off-screen window did not
become NSApp.keyWindow. Mounted endpoints existed, but its key admission
assertion failed before any qualifying route. The revised instrument supplies
its own window to the same handler used by the local monitor; production
resolves NSApp.keyWindow before calling it. The fixture never activates a
second application. This checks native NSEvent dispatch and mounted callback
identity with an explicit window context, not physical focus/menu activation.
Old Command+W/menu/right-pane routing was unchanged for the revised control.

The revised control compiled and ran in 39.710 seconds: one test, three
intended failures, zero unexpected failures. Its native window visibility and
two mounted endpoints passed admission; Command+W was not consumed, selected
tab2 remained present and the left callback count stayed zero. This is the
qualifying before-treatment RED. Both control receipts remain in the private
`commandem-740-close-tab-4h9v8fn1` temporary receipt directory; the initial
invalid sample is retained separately, not counted as route evidence.

Treatment replaces the broadcast with a shared current-window action and
dispatches Command+W through the existing local event monitor. The active
pane marker selects a mounted ProjectDetailView close endpoint, which reads
its current selected tab and invokes requestCloseChatTab. No second pane is
dismissed. Busy-tab confirmation is retained; the protected root uses the
existing configured fallback without stopping or deleting it.

Handbook code pins include the two changed source files. Their exact-source
gate requires a committed ancestor, so the runtime unit must first pass its
normal gates and land; a follow-on documentation-only Mission740 commit will
bind those reviewed source deltas to the accepted runtime revision. Until
that follow-on passes, handbook source freshness is pending rather than
certified against uncommitted bytes. Other handbook contracts are unchanged.

## Runtime acceptance before the normal commit hook

Affected native suites passed:57 tests, zero failures/unexpected failures,
40.086 seconds including compilation. The10 new close controls mount native
off-screen windows. Three mount the production ProjectDetailView: selected
file close changes its persisted topology; a synthetic busy chat renders the
actual attached confirmation sheet while preserving its tab; protected root0
with a sibling switches to the configured Roadmap fallback while preserving
both tabs and the busy root. The other controls exercise both pane endpoints,
latest selection, another window, foreign-window events, modified chords,
unregistered windows, sheets and ordinary non-chat window close.

Full unfiltered uncached CLI and e2e suites passed on these runtime bytes:
CLI39.022 seconds outer/34.700 package, e2e59.650 outer/59.064 package. No
provider call or owner application action was used; mounted project fixtures
use the soak exclusion and `/usr/bin/true` CLI. Its empty responses produce
fixture decode warnings, not provider execution.

| Criterion | Current verdict |
| --- | --- |
| C1 | PASS: qualifying RED becomes GREEN; primary and secondary selected tabs close once with sibling/window retained. |
| C2 | PASS within resolved native-window dispatch: latest selection/foreign-window guards and shared menu action; physical focus/menu activation remains untested. |
| C3 | PASS: mounted production file/busy-sheet/protected-root paths above; existing busy confirmation is retained. |
| C4 | PASS: sheet/modifier/unregistered/foreign-event controls and non-chat ordinary close. |
| C5 | PASS: retained valid RED and57 affected GREEN; inactive-key-window initial sample remains INVALID. |
| C6 | PARTIAL: production integration and full CLI/e2e pass; normal unfiltered Swift commit hook and committed handbook rebind pending. |
| C7 | PENDING: normal commit/DRYRUN land receipts will be recorded in the follow-on documentation closeout. |

The fixture calls the same resolved action used by the menu, rather than
activating the owner's application or physically clicking a menu. There is
no installed-build, physical-keyboard, live provider or release certification.
