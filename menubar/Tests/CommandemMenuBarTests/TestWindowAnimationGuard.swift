import AppKit
import ObjectiveC

/// TEST-ONLY mitigation for the `make swift-test-full` hang diagnosed in
/// coord-swiftfull-hang-20261024 (2026-10-24, main 4da07db7): the suite ran
/// 2,111 tests cleanly, then the xctest process sat at 0% CPU for 1h40m with
/// its main thread parked in `XCTWaiter._synchronouslyWaitForTimeInterval`
/// (a `wait(for:timeout:)`/`waitForExpectations` call) and never progressed.
///
/// MECHANISM (named, not guessed -- see `WindowCloseAnimationThreadLeakTests`
/// for the reproduction that convicts it): the auto-captured `sample` showed
/// roughly EIGHTY separate GCD worker threads on
/// `DispatchQueue_19: com.apple.root.user-interactive-qos (concurrent)`, all
/// parked identically in `-[NSAnimation _runBlocking]` ->
/// `-[NSRunLoop runMode:beforeDate:]` -> idle `mach_msg` -- exactly
/// `sample`'s own "Dispatch Thread Soft Limit: 80 reached ... too many
/// dispatch threads blocked in synchronous operations" diagnostic. A
/// REAL, titled `NSWindow` whose `animationBehavior` is left at its AppKit
/// default animates its own close/order transitions via that same
/// `-[NSAnimation _runBlocking]` path, dispatched onto a GCD global
/// concurrent queue so the caller's thread isn't blocked -- but under this
/// host's sustained heavy load (ambient load average ~40 while this hang
/// was diagnosed and reproduced), the animation's completion round-trip
/// through the window server does not reliably arrive, and the worker
/// thread it was dispatched onto never returns. 85 of this suite's test
/// files create a real `NSWindow` without disabling that default (`grep -rL
/// 'animationBehavior = .none' $(grep -rl 'NSWindow(' Tests/
/// CommandemMenuBarTests/*.swift)`); across a ~3,300-test run, each
/// window-creating test that does not opt out leaks roughly one such
/// thread, and the cumulative count crosses GCD's soft worker-pool limit
/// partway through the run -- which test happens to be executing at that
/// moment is incidental to WHICH tests ran before it, not a property of
/// that test's own code (confirmed: a narrow, bounded re-run of the ~260
/// tests immediately following the position where the hang was observed
/// completed cleanly in 48s with the xctest process's thread count staying
/// under 20 throughout -- see the commit body for the full re-run record).
/// Once the pool is exhausted, XCTest's own internal bookkeeping (which
/// also dispatches work onto the global concurrent queues) can no longer
/// obtain a worker thread either, so even an ordinary bounded
/// `wait(for:timeout:)` call -- whose timeout is tracked by the run loop's
/// own mach timer, not by a GCD worker -- never gets to finish reporting,
/// and the run sits idle indefinitely.
///
/// THE FIX: rather than editing every one of those 85 files (a far larger,
/// higher-risk diff with no single shared call-through point -- most build
/// their own `NSWindow(...)` inline), this swizzles `NSWindow`'s
/// `animationBehavior` GETTER, process-wide, to always report `.none`. This
/// type lives in the `CommandemMenuBarTests` TEST target (this file's own
/// directory), which SwiftPM only ever links into the `swift test` binary --
/// it is structurally absent from the shipped `CommandemMenuBar` app target,
/// so the real app's window animations can never be affected by it, with no
/// runtime environment check needed to enforce that boundary. (An earlier
/// version of this guard gated `install()` on
/// `XCTestConfigurationFilePath` in the environment on the theory that this
/// was the same signal XCTest itself uses to detect a test run; that marker
/// is set by Xcode/`xcodebuild test`, but is NOT set when `swift test`
/// launches the bundle directly -- confirmed by `install()` silently
/// returning `false` under a real `swift test --filter` run, caught by
/// `AAAATestWindowAnimationGuardInstallerTests`'s own assertion. Removed
/// rather than patched to probe a second, invocation-specific marker,
/// since the target-membership boundary above is already sufficient and
/// does not depend on guessing at any particular test runner's env vars.)
/// `animationBehavior` governs ONLY a window's own default
/// order-in/order-out/zoom transitions; it does NOT affect an EXPLICIT
/// property animation driven through `NSAnimationContext.runAnimationGroup`
/// + `.animator()` (SidebarHoverCard's real hover-card fade, which
/// `SidebarHoverCardControllerTests` deliberately exercises at real
/// durations to pin fade timing) -- that is a separate AppKit mechanism
/// keyed off the ambient `NSAnimationContext`'s `duration`, not off
/// `animationBehavior`. So this guard is orthogonal to, and does not loosen
/// coverage of, that already-known, separately-documented host-load
/// sensitivity.
///
/// INSTALLATION: Swift forbids overriding `NSObject.load()`/`initialize()`
/// (the usual Objective-C "run at image load" hooks), so this is installed
/// idempotently via `AAAATestWindowAnimationGuardInstallerTests.setUp()` --
/// named to sort alphabetically first among this bundle's test classes
/// (confirmed twice from real `swift test` run logs: XCTest executes this
/// suite's classes in strict alphabetical-by-name order), so the swizzle is
/// active before any OTHER class's first test -- including its first
/// `NSWindow(...)` call -- can run. `WindowCloseAnimationThreadLeakTests`
/// also calls `install()` directly in its own `setUp`, so it is provably
/// self-sufficient even when run alone via `--filter`.
enum TestWindowAnimationGuard {
    private static var didInstall = false

    static var isInstalled: Bool { didInstall }

    @discardableResult
    static func install() -> Bool {
        guard !didInstall else { return true }
        let selector = #selector(getter: NSWindow.animationBehavior)
        guard let method = class_getInstanceMethod(NSWindow.self, selector) else { return false }
        let forcedNone: @convention(block) (AnyObject) -> NSWindow.AnimationBehavior = { _ in .none }
        method_setImplementation(method, imp_implementationWithBlock(forcedNone))
        didInstall = true
        return true
    }
}
