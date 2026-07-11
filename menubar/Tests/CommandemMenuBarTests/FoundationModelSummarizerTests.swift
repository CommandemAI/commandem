import XCTest
@testable import CommandemMenuBar

final class FoundationModelSummarizerTests: XCTestCase {

    // Empty / whitespace input short-circuits to nil WITHOUT invoking the model
    // (fast, deterministic -- no on-device call in the test suite).
    func testEmptyInputReturnsNil() async {
        let a = await FoundationModelSummarizer.summarize("")
        XCTAssertNil(a)
        let b = await FoundationModelSummarizer.summarize("   \n  ")
        XCTAssertNil(b)
    }

    // isAvailable tracks the support gate exactly.
    func testAvailabilityMirrorsSupport() {
        XCTAssertEqual(FoundationModelSummarizer.isAvailable, FoundationModelSupport.isAvailable)
    }
}
