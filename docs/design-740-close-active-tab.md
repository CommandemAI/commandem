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

## Accepted runtime and handbook delta

Normal commit307b70275e0a204a66a7327e707d40088d2d1bc7 passed the full
unfiltered Swift hook, secret scan, roadmap guard and workbench gate; commit
outer364.360 seconds. Its post-commit installer was DRYRUN
(`go_changed=0 swift_changed=1`). Immediate normal land returned0 in0.101
seconds; primary and own workbench were clean at that exact revision. No
filter, hook bypass or installed-app action was used. The read-only process
sample while waiting observed an existing TabSwitchAccountPickTests fixture,
not a failing close-shortcut test; no foreign process was changed.

The real handbook freshness gate then returned1 and named exactly
FindShortcut.swift and CommandemWindow.swift. That is a truthful refusal of
stale code evidence. Review of the accepted source delta found the shared
focus extraction preserves Cmd+F's existing click/responder/pointer order,
while the mounted close endpoint and root fallback implement the verified
Command+W route. Existing guide statements do not promise the removed
pane-first behavior. All115 untouched bindings matched their prior digests.

Bind only those two reviewed runtime digests,32 primary source notices and
the reference-coverage source field to accepted307b7027; rehash only those
authored metadata deltas. The150-file manifest schema, date, coverage and
all historical evidence paragraphs remain intact. The real source/freshness
gate now passes, including ancestor membership and committed contract bytes.
Full site/package controls and final CLI/e2e on this documentation delta are
pending below; native runtime acceptance is already closed.

The initial site build returned2 before site generation because the process
inherited an external recipe-registry override. The existing build guard
correctly requires the website's `/api/registry` path; no external request was
made. Retain that failed receipt and pin both registry aliases to the canonical
local path for the restored documentation build. This is test-environment
admission, not a runtime regression or a weakened endpoint guard.

## Final bounded acceptance

Restored `make site-verify` passed in13.288 seconds with the canonical registry
path:57 site controls,10 freshness controls,8 package controls,39-page local
reference verification, declared-reference search/coverage and exact tracked
input packaging. The actual handbook freshness gate binds all150 files to
accepted307b7027. The subsequent complete uncached CLI suite passed in35.920
seconds outer/35.490 package; complete e2e passed in58.498 outer/58.239 package.
Both failed initial samples (inactive key-window admission and inherited
registry setting) remain retained and explicitly excluded from production
regression evidence.

C1-C5 remain PASS within the resolved off-screen native dispatch/mounted-view
scope above. C6 is now PASS: full normal unfiltered Swift acceptance plus
current exact-source handbook and final CLI/e2e acceptance. C7 has actual
runtime normal commit/DRYRUN land receipts; the documentation packet records
the finished bounded roadmap and proceeds through normal hooks/immediate
DRYRUN land. Its actual terminal receipt is posted to the scoped board rather
than amending accepted source merely to copy a receipt.

No further Swift source was changed after its full acceptance. This metadata
delta changes only eight-character source notices and exact evidence bindings,
so the inherited browser task/keyboard/assistive-semantics study is not replayed
or promoted to physical keyboard/menu/installed-app certification. The running
application and provider/session data remain untouched; the owner receives
the shortcut change with a subsequent app build.
