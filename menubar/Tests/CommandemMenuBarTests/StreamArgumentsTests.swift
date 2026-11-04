import XCTest
@testable import CommandemMenuBar

/// Pins the 2026-10-14 revert: the app's always-on stream must NOT ask for
/// agent-workbench lanes. Including them made every 3s snapshot carry 261
/// projects instead of 53 and lagged the owner's app.
final class StreamArgumentsTests: XCTestCase {
    func testStreamExcludesWorkbenchLanes() {
        XCTAssertFalse(CommandemStream.streamArguments.contains("--include-workbenches"))
    }

    func testStreamKeepsItsCadenceAndMonitor() {
        XCTAssertEqual(CommandemStream.streamArguments, ["stream", "--interval", "3s", "--monitor", "--deploy-alerts"])
    }
}
