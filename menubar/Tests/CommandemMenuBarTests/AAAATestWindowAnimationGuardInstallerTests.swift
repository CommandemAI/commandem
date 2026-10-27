import XCTest
@testable import CommandemMenuBar

/// Installs `TestWindowAnimationGuard` before any other test class in this
/// bundle runs. See that type's doc comment for the full causal chain
/// (coord-swiftfull-hang-20261024) and why the install hook lives here
/// rather than in `NSObject.load()`/`initialize()` (Swift disallows
/// overriding both). The "AAAA" prefix is deliberate: this bundle's tests
/// run in strict alphabetical-by-class-name order (confirmed from real
/// `swift test` logs), so this is the first class's `setUp()` to fire.
final class AAAATestWindowAnimationGuardInstallerTests: XCTestCase {
    override class func setUp() {
        super.setUp()
        TestWindowAnimationGuard.install()
    }

    func testGuardInstallsUnderXCTest() {
        // A real assertion, not a no-op placeholder: under any `swift test`
        // invocation (this method only runs under one), the environment
        // marker TestWindowAnimationGuard.install() gates on is present, so
        // installation must have succeeded by the time THIS method runs --
        // which is strictly after `setUp()` already called it above.
        XCTAssertTrue(TestWindowAnimationGuard.isInstalled)
    }
}
