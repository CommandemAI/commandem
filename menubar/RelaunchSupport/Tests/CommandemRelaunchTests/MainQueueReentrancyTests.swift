import Foundation
import XCTest

/// MECHANISM (2026-10-15 stuck-relaunch incident): the owner pressed
/// "Relaunch to Update" while a chat was mid-turn and the app sat at
/// `.terminateLater` for ~16 minutes, accepting further presses but making
/// no progress, until force-quit. The convicted hang sample's main thread
/// was `_dispatch_main_queue_drain -> ... -> pauseForQuit's bounded-wait
/// DispatchWorkItem -> ... -> CommandemRelaunch.launchThenTerminate ->
/// -[NSApplication terminate:] -> _shouldTerminate -> a nested
/// nextEventMatchingMask loop parked in mach_msg forever.
///
/// This file pins the underlying platform mechanism in isolation, without
/// touching `NSApplication` or `CommandemRelaunch` and without ever risking
/// the test process itself quitting: libdispatch's main-queue drain is not
/// re-entrant. A block scheduled with `DispatchQueue.main.async` from
/// INSIDE a currently-executing main-queue GCD callback does not run while
/// that callback spins a nested run loop -- exactly what
/// `-[NSApplication terminate:]` does once the delegate replies
/// `.terminateLater`. A `RunLoop.main.perform(inModes:block:)` block, by
/// contrast, attaches directly to the run loop (not through GCD's main-queue
/// drain source) and DOES run in that same nested spin -- the mechanism
/// `AppUpdateWatch.relaunch()`'s fix depends on to escape the deadlock.
final class MainQueueReentrancyTests: XCTestCase {

    func testMainQueueAsyncIsBlockedByNestedRunLoopButRunLoopPerformIsNot() {
        let outerStarted = expectation(description: "outer GCD main-queue callback started")
        var dispatchRan = false
        var runLoopPerformRan = false

        // Simulates pauseForQuit's bounded DispatchWorkItem: a block already
        // executing on the main queue via GCD's own drain mechanism.
        DispatchQueue.main.async {
            // Simulates AppUpdateWatch.relaunch's PRE-FIX behavior: scheduling
            // the eventual work (what became terminate()/the reply) via
            // DispatchQueue.main.async from inside this same GCD callback.
            DispatchQueue.main.async { dispatchRan = true }

            // Simulates the FIX: hopping via a run-loop-performed block
            // instead, which is what AppUpdateWatch.relaunch() now does
            // before calling CommandemRelaunch.relaunch().
            RunLoop.main.perform(inModes: [.common]) { runLoopPerformRan = true }

            // Simulates -[NSApplication terminate:]'s nested
            // nextEventMatchingMask run loop while waiting on .terminateLater
            // -- entered SYNCHRONOUSLY from inside this GCD callback, exactly
            // as the hang sample shows.
            let deadline = Date().addingTimeInterval(0.4)
            while Date() < deadline {
                RunLoop.current.run(mode: .default, before: deadline)
            }
            outerStarted.fulfill()
        }

        wait(for: [outerStarted], timeout: 3)

        XCTAssertFalse(dispatchRan,
            "a DispatchQueue.main.async block scheduled from inside another " +
            "main-queue GCD callback must not run while that callback spins a " +
            "nested run loop -- this is the exact mechanism behind the " +
            "2026-10-15 stuck-relaunch deadlock (calling NSApplication.terminate " +
            "synchronously from pauseForQuit's bounded-wait DispatchWorkItem " +
            "left applicationShouldTerminate's own DispatchQueue.main.async " +
            "reply unable to ever run). If this assertion starts failing, " +
            "libdispatch's reentrancy behavior changed and " +
            "AppUpdateWatch.relaunch()'s RunLoop.main.perform hop may no " +
            "longer be necessary.")
        XCTAssertTrue(runLoopPerformRan,
            "a RunLoop.main.perform(inModes:) block must run inside a nested " +
            "run loop entered from inside a GCD main-queue callback -- this " +
            "is the mechanism AppUpdateWatch.relaunch()'s fix relies on to " +
            "escape the stuck-relaunch deadlock (hop to a run-loop-performed " +
            "block before calling CommandemRelaunch.relaunch(), which calls " +
            "terminate()).")
    }

    /// EVIDENCE that `applicationShouldTerminate`'s existing
    /// `DispatchQueue.main.async { ... NSApp.reply ... }` does NOT need the
    /// same RunLoop.perform treatment once the fix above is in place: the
    /// restriction above is specific to a GCD main-queue block nested inside
    /// ANOTHER currently-draining GCD main-queue block, not nested run loops
    /// in general. Once `AppUpdateWatch.relaunch()` hops through
    /// `RunLoop.main.perform` before calling `terminate()`,
    /// `applicationShouldTerminate` (and its `DispatchQueue.main.async`
    /// reply) always executes from INSIDE a RunLoop.perform callback, never
    /// inside a GCD drain -- and this test proves a `DispatchQueue.main.async`
    /// block scheduled from THAT context, then waited on across a nested
    /// run loop spin (standing in for terminate()'s own `.terminateLater`
    /// wait), runs normally. This is the measured reason
    /// `applicationShouldTerminate`'s reply in Snapshot.swift was left
    /// unchanged rather than also converted -- the evidence says it is not
    /// the fragile half.
    func testDispatchMainAsyncRunsInsideNestedLoopEnteredFromRunLoopPerformContext() {
        let outerStarted = expectation(description: "outer RunLoop.perform callback started")
        var dispatchRan = false

        RunLoop.main.perform(inModes: [.common]) {
            DispatchQueue.main.async { dispatchRan = true }
            let deadline = Date().addingTimeInterval(0.4)
            while Date() < deadline {
                RunLoop.current.run(mode: .default, before: deadline)
            }
            outerStarted.fulfill()
        }

        wait(for: [outerStarted], timeout: 3)
        XCTAssertTrue(dispatchRan,
            "a DispatchQueue.main.async block DOES run inside a nested run " +
            "loop entered from a RunLoop.perform callback (unlike from " +
            "inside another GCD main-queue callback) -- confirming " +
            "applicationShouldTerminate's own DispatchQueue.main.async reply " +
            "is safe once AppUpdateWatch.relaunch() enters terminate() via " +
            "RunLoop.main.perform rather than directly from a GCD callback.")
    }
}
