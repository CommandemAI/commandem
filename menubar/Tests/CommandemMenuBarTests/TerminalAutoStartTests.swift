import XCTest
@testable import CommandemMenuBar

@MainActor
final class TerminalAutoStartTests: XCTestCase {
    private func suite() -> UserDefaults {
        let name = "terminal-autostart-\(UUID().uuidString)"
        let d = ScratchDefaults(suiteName: name)!
        addTeardownBlock { d.removePersistentDomain(forName: name) }
        return d
    }

    func testDefaultIsOnAndStartsWhenNothingIsLive() async {
        let d = suite()
        XCTAssertTrue(TerminalAutoStart.isOn(d))
        var starts = 0
        let ran = await TerminalAutoStart.startIfNeeded(defaults: d, liveCount: 0) { starts += 1 }
        XCTAssertTrue(ran); XCTAssertEqual(starts, 1)
    }

    func testResumedSessionsAreNotDuplicated() async {
        var starts = 0
        let ran = await TerminalAutoStart.startIfNeeded(defaults: suite(), liveCount: 2) { starts += 1 }
        XCTAssertFalse(ran); XCTAssertEqual(starts, 0)
    }

    func testOffLeavesThePaneEmptyForTheStartButton() async {
        let d = suite(); d.set(false, forKey: TerminalAutoStart.key)
        XCTAssertFalse(TerminalAutoStart.isOn(d))
        var starts = 0
        let ran = await TerminalAutoStart.startIfNeeded(defaults: d, liveCount: 0) { starts += 1 }
        XCTAssertFalse(ran); XCTAssertEqual(starts, 0)
    }
}
