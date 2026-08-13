// Real rows from the owner's own commandem-chat transcript, matching the
// recurring wedge shape (2026-08-13 12:56Z and 15:39Z, IDENTICAL top3
// 724/483/457 to the digit): the exact content classes the wedging window
// painted, pulled from disk like MonsterRowFixture -- light conversational
// rows, not monsters. The class's cost is the SEQUENCE, not the content.
enum Wedge26Rows {
    static let top724: String = #"""
This is a real, well-scoped feature and it's squarely on-thesis — the fleet policy you already have (`internal/policy`: allow/ask/deny/unsafe_allow tiers) currently only reaches Commandem's *own* dispatched agents via `--disallowedTools`. It does **not** reach your interactive Claude Code sessions, which is exactly why this one silently blocked you. The fix is to project that same policy down into `.claude/settings.json` — one policy, both surfaces.

Given how much I've assumed wrong this session, let me design it properly and get your sign-off before writing across several files rather than guessing at the decisions that matter:
"""#
    static let top483: String = #"""
Two real ways, both starting from the same fact: the fix is a single, well-defined refactor with its playbook already written into the roadmap (phase 146: flatten the chat row's ~14-container chain the way the Diff pane was fixed; phase 147: find the roadmap residual with the fat-title gate; verify 3/3 against the soak before install). What it needs is a worker with fresh context — this session has none left, and starting it here half-done is how my title regression happened.
"""#
    static let top457: String = #"""
Because the app never declared it accepts anything — a Dock icon only accepts drops when `Info.plist` advertises document types (`CFBundleDocumentTypes`), and ours declares none, so macOS won't even highlight the icon. The right behavior for a command center is obvious: **drop a project folder on the Dock → registered (if new) and opened**. The plumbing mostly exists (the delegate, the model hook, `pendingNavigation`). Checking the plist and wiring it:
"""#
    static let light: [String] = [
        #"""
Now build and verify the fix end-to-end against the same scenarios that deadlocked:
"""#,
        #"""
Now verify the previously-deadlocking path — a **fresh session** turn — actually completes:
"""#,
        #"""
polaris is marking projects as rate limited when they aren't yet
"""#,
        #"""
Let me find where rate-limit status gets computed and surfaced into the attention/status view.
"""#,
        #"""
Let me check for existing tests on this logic, then build the menubar.
"""#,
        #"""
Now add a test covering all four statuses. Let me see the test file structure:
"""#,
        #"""
I'll add a test right after `testDecodeRateLimitEvent` covering the severity classification:
"""#,
        #"""
All 327 tests pass; app rebuilt and installed. Let me commit (Swift-only change):
"""#,
        #"""
Let me check for an actual crash report this time — a real crash should log an `.ips`.
"""#,
        #"""
what quota limit? that behavior is stupid? who decided on doing that?
"""#,
        #"""
the upper apple tray icon is still the old grizzly bear instead of our new icon
"""#,
        #"""
Base64 swapped. Let me build, run tests, and install:
"""#,
        #"""
Now update the three picker render sites to show the friendly label:
"""#,
        #"""
Now add a test for the `label()` helper. Let me see the existing model test block:
"""#,
        #"""
Now build/test both sides and verify the Go CLI passes Fable through end-to-end:
"""#,
        #"""
let's try fable in this project to see if it can make any improvements
"""#,
        #"""
Fable finished (exit 0). Let me read its proposed plan:
"""#,
        #"""
`f64363bf` is Fable's scoped plan run (63 lines, 17:24). Let me extract its findings:
"""#,
        #"""
Let me read the files I'll be editing. Starting with the ones for F5, F2, F4, F6, F7:
"""#,
        #"""
Now a test for F5. Let me check the existing ratelimit test structure:
"""#,
        #"""
F5 passes. Let me commit it (atomic commits per the plan), then continue:
"""#,
        #"""
Now read the end of `classifyInput` to add the `sc.Err()` check before the closing brace:
"""#,
        #"""
I need to define `maxUserTurnBytes`. Let me add it near the other constants:
"""#,
        #"""
Now the F1 test. Let me check how `classifyInput` is tested currently:
"""#,
        #"""
Let me read the rest of `runClaude` and `pumpOutput`'s tail to wire the error through:
"""#,
        #"""
Now update the `return` at line 526 (add drain) and the caller at 564:
"""#,
        #"""
Now the `pumpOutput` drain in chat.go. Let me find its current tail:
"""#,
        #"""
`errors` and `strings` are available. Let me append the F2 test:
"""#,
        #"""
F1+F2 pass. Let me commit the scanner-failure pair, then mark them done:
"""#,
        #"""
F4 passes (including the new regression test under `-race`). Let me commit it:
"""#,
        #"""
All 5 subagent reports recovered (44.8KB of findings). Let me read them:
"""#,
        #"""
Now let me model `store.WithLock` on the existing `agents.withFileLock`:
"""#,
        #"""
Now add `mutateState` to state.go and refactor the two verbs. First the helper:
"""#,
        #"""
My clear-path message handling got muddy. Let me redo it cleanly with a captured outcome flag:
"""#,
        #"""
Now build/vet and add a test for `store.WithLock` (concurrent RMW must not lose updates):
"""#,
        #"""
`time` is imported. Let me append the eviction test (avoiding new imports):
"""#,
        #"""
Now E (escAttr). Let me confirm how the JS is embedded (raw string vs escaped) before editing:
"""#,
        #"""
Raw Go string (backticks), so the JS is literal. Let me add backslash-first escaping:
"""#,
        #"""
Now G (claude.go `summarize` sc.Err). Let me read the end of `summarize` to place the check:
"""#,
        #"""
Let me extract the check into a testable helper:
"""#,
        #"""
Let me add the `withinDir` helper. Let me find a spot near the restore function:
"""#,
        #"""
Now a test for `withinDir`, covering the sibling-prefix escape that was the bug:
"""#,
        #"""
Let me confirm everything compiles (digest.go needs `time`) and the affected packages pass:
"""#,
        #"""
Let me check PolarisLog's reader before deciding on H:
"""#,
        #"""
Now I have the full picture for H. Let me build the Swift side (for C) and run tests:
"""#,
        #"""
Now the watcher to stop it on completion (and a sanity check that it started in plan mode):
"""#,
        #"""
Started cleanly in plan mode, Fable reading the tree. Let me start the completion watcher:
"""#,
        #"""
F1 done. Now **F4** — let me see the `tick` signature to wire ctx into the acquire:
"""#,
        #"""
F4 — make the acquire ctx-aware (and move `wg.Add` after it so the bail path is clean):
"""#,
        #"""
F1+F4 pass (the hung-check test returns bounded). Let me commit the daemon-liveness pair:
"""#,
        #"""
F3 — wrap both RMWs under `store.WithLock`. First health.go (move the load inside the lock):
"""#,
        #"""
Now add `monitor.MutateState` and use it at both call sites:
"""#,
        #"""
The watch loop uses `state` later (line 281). Let me see how, so I keep it available:
"""#,
        #"""
Let me build/vet and run the monitor + health tests:
"""#,
        #"""
Let me read the goroutine-launch block to place `senderDone`:
"""#,
        #"""
Now update the two function signatures and bodies:
"""#,
        #"""
The chat test I added earlier calls `classifyInput` — let me find and update test call sites:
"""#,
    ]
}
