# Mission 711 window reuse criteria

Trigger: external URL delivery created duplicate main windows in the recorded
demo. The base already contains the WindowGroup external-event claim. The
remaining activation path orders windows out when minimizing to the tray, but
`raiseOrOpen` searches only visible or miniaturized registry entries.

Before correcting behavior, extract only the existing activation side effects
into injectable closures and run fixtures through that production seam.

Pass/fail criteria:

1. A registered window hidden by the tray path is raised, with zero calls to
   create a window. Two summons still reuse that same window. The unchanged
   baseline must fail this criterion; otherwise the fixture does not reproduce
   the suspected mechanism and no correction is justified.
2. With no registered window, summon calls the window creator exactly once.
   This complementary control must pass both before and after the correction.
3. A visible registered window is reused. Multiple registered windows remain
   registered, and the current or most recently keyed main window is selected.
4. A closed window retained by the fixture cannot be reused. A close
   notification removes only that window from the registry.
5. The real main WindowGroup keeps its external-event claim and URL handler;
   Dock project actions and the Open Project intent retain that URL path;
   explicit New Window keeps its independent creator. A deliberately removed
   external-event claim must be rejected by the wiring guard.

Design boundaries: fixture windows never appear on screen. Injectable side
effects avoid app activation, user preferences, subprocesses, and owner data.
The test invokes the same registry and activation choice used by production.
Source wiring guards establish wiring only. Native Apple Event delivery,
WindowServer counts, and project/pane state in an assembled app are separate
criteria and remain unverified unless an authorized isolated live run occurs.

No release build, install, app restart, full suite, or cloud spend is part of
this focused validation.

## Continuation: actual off-screen AppKit window criteria

The eight original fixtures and their authentic baseline remain unchanged.
Before the continuation test run, add these checks using ordinary `NSWindow`
instances, without overriding visibility, key state, ordering, or close:

6. Register an ordinary window, explicitly `orderOut` it, then invoke the
   production activation decision twice. Require zero window creations and
   the same window identity both times; require the frame and existing content
   view to remain exact. These checks must not bring a window on screen or
   activate the app. They qualify selection and state preservation, not the
   actual `makeKeyAndOrderFront` side effect or external Apple Event dispatch.
7. Actually close a retained ordinary hidden window. Require one real
   `willClose` notification, no reusable registry entry, and one replacement
   request on subsequent summon. Posting a synthetic notification is not an
   acceptable substitute for this added check.
8. A key notification from an unregistered ordinary window cannot replace the
   last key choice from the registered main windows. This complementary
   control must return the registered choice without creating a window.

The focused continuation must pass every original and added case. Any missing
native notification or unexpected visibility is a failed criterion; do not
weaken the assertions or run live owner-app URLs to make it pass. The Mission's
external-delivery acceptance remains open separately.

## Focused validation verdict

Command for both behavior runs:

```sh
nice -n 15 ./menubar/swiftpm.sh test --package-path menubar --jobs 2 --filter WindowReuseTests
```

The wrapper selected XcodeDefault and its existing native build-engine
workaround. Only the eight selected tests executed. The debug app and test
targets compiled; no release bundle was built or installed.

The first compilation failed because the fixture's stored `visible` property
collided with NSWindow's imported property. That fixture was corrected to
`fixtureVisible`, and its activation recorder was explicitly marked MainActor.
This compile failure is retained separately and is not regression evidence.

The unchanged-behavior rerun exited 1: eight tests executed, with six assertion
failures in two cases. The hidden-window repeated-summon case called the creator
twice and raised no existing window. The hidden multiple-window case called the
creator once, failed to return to the last keyed window, and also selected the
wrong current key window after visibility returned on this run. The other six
control cases passed.

Correction: activation now chooses among weakly registered windows, preferring
the current or last keyed window. Close notifications remove only the closed
entry, even when another owner retains it. `liveWindows()` and `first()` keep
their visibility-only lifecycle/diagnostic meaning. No project or pane state,
external-event modifier, or explicit New Window action was changed.

The corrected run exited 0: eight tests, zero failures.

| Criterion | Verdict | Evidence |
| --- | --- | --- |
| Hidden-window repeated summon | Pass | Baseline requested two new windows; corrected run issued two raises for the same retained window with zero creator calls. |
| Empty registry | Pass | Both runs called the creator exactly once and raised none. |
| Existing and intentionally distinct windows | Pass | Visible reuse passed in both runs; corrected run selected the last keyed hidden window, then the current key window, while retaining both siblings. |
| Closed window and surviving sibling | Pass | Corrected run created a replacement only when the closed window was the sole entry; closing one of two left the other reusable. |
| External URL and explicit New Window wiring | Pass, wiring only | Both source guards passed; deliberately removing the actual external-event claim was rejected. |
| Native external Apple Event, window count, assembled project/pane state | Unverified | No live URL delivery, native app interaction, or owner-data run was performed. |

Local diagnostic logs (not committed or published):

- `/tmp/m711-window-reuse-baseline.log`: initial fixture compile failure.
- `/tmp/m711-window-reuse-baseline-rerun.log`: authentic negative behavior run.
- `/tmp/m711-window-reuse-corrected.log`: corrected eight-test run.

No claim from the reference partial branch's live-verification comment was
copied or adopted. The root agent owns the roadmap, full commit gate, commit,
and immediate workbench land.

## Continuation verdict

On current main `76c95223`, the same focused command exited 0 on 2026-10-09:
11 unique tests PASS, zero failures. The original eight method bodies and
assertions are unchanged. The three additional checks delivered these results:

| Criterion | Verdict | Actual treatment and observation |
| --- | --- | --- |
| Ordinary AppKit hidden window | Pass | A real `NSWindow` was explicitly ordered out. Two production-seam summons selected that same identity, never called the creator, and preserved its frame and existing content-view identity. Visibility remained false. |
| Real retained-window close | Pass | `NSWindow.close()` delivered exactly one native `willClose` notification. The retained object was no longer reusable and the next summon requested exactly one replacement. |
| Unregistered-window opposite | Pass | A key notification from an unregistered ordinary window did not replace the registered main-window choice. Both windows remained off screen. |
| Owner app or external delivery | Not run | No owner window was opened, activated, minimized, or closed. No URL, Dock, Shortcuts, provider launch, preference write, install, or restart was invoked. |

Actual raw log: `/private/tmp/m711-window-reuse-continuation.log`. The debug
compile completed in 24.83 seconds; selected tests completed in 0.154 seconds.
Existing dependency object/debug-symbol warnings and the wrapper's deprecated
native-build-system warning remain in the log; there is no warning-free claim.
These results qualify native window objects and production selection, not
WindowServer delivery, the actual raise side effect, or assembled pane state.
