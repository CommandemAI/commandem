import XCTest
@testable import CommandemMenuBar

// AUTHORED ONLY; does not qualify native intent admission or geometry.
@MainActor
final class ChatHistoryPresentationRetryTests: XCTestCase {
    func testViewFacingRetryEligibilityReadsPublishedStateOnly() {
        var ownerQueries = 0, executableQueries = 0
        let presentation = ChatHistoryPresentation(currentOwner: {
            ownerQueries += 1
            return nil
        }, validateExecutable: {
            executableQueries += 1
            return true
        })
        for _ in 0..<100 { XCTAssertFalse(presentation.canRetryOlder) }
        XCTAssertEqual(ownerQueries, 0, "View getter must not query owner")
        XCTAssertEqual(executableQueries, 0, "View getter must not stat executable")
        presentation.retryOlder() // false affordance refuses before native intent
        XCTAssertEqual(ownerQueries, 0)
        XCTAssertEqual(executableQueries, 0)
        XCTAssertFalse(presentation.isBrowsing)
    }
}
