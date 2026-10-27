import AppKit
import XCTest
@testable import CommandemMenuBar

/// Reproduces and guards the mechanism behind the `make swift-test-full`
/// hang diagnosed in coord-swiftfull-hang-20261024 -- see
/// `TestWindowAnimationGuard`'s doc comment for the full causal chain. This
/// test is the RED-FIRST evidence: before `TestWindowAnimationGuard`
/// existed, 30 create/close cycles of a real, titled `NSWindow` (the same
/// shape dozens of this suite's fixtures use) leaked a measured +6 GCD
/// worker threads that never got reclaimed, even after 0.5s of idle run-loop
/// time -- each one parked in `-[NSAnimation _runBlocking]`. With the guard
/// installed (it loads automatically for every test in this bundle), the
/// same cycle must not leak -- a bounded, generous tolerance (not an exact
/// 0) because the process legitimately grows a few threads for unrelated
/// bookkeeping during any test.
@MainActor
final class WindowCloseAnimationThreadLeakTests: XCTestCase {
    override class func setUp() {
        super.setUp()
        // Self-sufficient under `swift test --filter
        // WindowCloseAnimationThreadLeakTests` alone, not just as part of
        // the full bundle run where AAAATestWindowAnimationGuardInstaller
        // already installed it first (install() is idempotent).
        TestWindowAnimationGuard.install()
    }

    private func liveThreadCount() -> Int {
        var count: UInt32 = 0
        var threadList: thread_act_array_t?
        let task = mach_task_self_
        let kr = task_threads(task, &threadList, &count)
        if kr == KERN_SUCCESS, let list = threadList {
            vm_deallocate(task, vm_address_t(UInt(bitPattern: list)), vm_size_t(Int(count) * MemoryLayout<thread_t>.size))
        }
        return Int(count)
    }

    func testRepeatedWindowCloseDoesNotLeakAnimationWorkerThreads() throws {
        _ = NSApplication.shared
        // Warm up: the FIRST window of a run pulls in lazy AppKit/window-
        // server machinery that itself spins up a few one-time threads,
        // which would otherwise be misread as a per-cycle leak.
        do {
            let warm = NSWindow(contentRect: NSRect(x: -10_000, y: -10_000, width: 10, height: 10),
                                 styleMask: [.titled, .closable], backing: .buffered, defer: false)
            warm.isReleasedWhenClosed = false
            warm.makeKeyAndOrderFront(nil)
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            warm.close()
            RunLoop.main.run(until: Date().addingTimeInterval(0.2))
        }

        let before = liveThreadCount()
        for _ in 0..<30 {
            let w = NSWindow(contentRect: NSRect(x: -10_000, y: -10_000, width: 400, height: 300),
                              styleMask: [.titled, .closable], backing: .buffered, defer: false)
            // Deliberately NOT disabling animationBehavior here -- this
            // fixture intentionally matches the many existing test files
            // that create a plain NSWindow and rely on the process-wide
            // TestWindowAnimationGuard rather than a per-file opt-out.
            w.isReleasedWhenClosed = false
            w.makeKeyAndOrderFront(nil)
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            w.close()
        }
        RunLoop.main.run(until: Date().addingTimeInterval(0.5))
        let after = liveThreadCount()

        // Pre-fix measured delta was +6 for this exact cycle count. Allow
        // real slack (ordinary GCD/XCTest bookkeeping threads can come and
        // go) without re-permitting the leak class: a genuine regression
        // here would show the delta climbing with iteration count, not
        // sitting at a small constant.
        XCTAssertLessThanOrEqual(after - before, 3,
            "closing \(30) real windows leaked \(after - before) threads " +
            "(before=\(before) after=\(after)) -- TestWindowAnimationGuard " +
            "may not be installed/active in this process")
    }
}
