import XCTest
@testable import CommandemMenuBar

final class MainWindowSelectionTests: XCTestCase {
    func testPrefersTheServerOnScreenCandidateOverTheFirst() {
        // Candidate 1 is first but off screen; candidate 2 is on screen.
        let picked = MainWindowSelection.pick([1, 2], serverOnScreen: { $0 == 2 })
        XCTAssertEqual(picked, 2)
    }

    func testFallsBackToTheFirstCandidateWhenNoneIsOnScreen() {
        XCTAssertEqual(MainWindowSelection.pick([1, 2], serverOnScreen: { _ in false }), 1)
        XCTAssertNil(MainWindowSelection.pick([Int](), serverOnScreen: { _ in true }))
    }
}
